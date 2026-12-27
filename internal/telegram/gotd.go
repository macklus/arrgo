package telegram

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"time"

	gotd "github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/telegram/downloader"
	"github.com/gotd/td/telegram/uploader"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

// GotdAPI is the real API: a user account over MTProto with gotd/td. The session lives in
// /config/telegram/<account>.session. The client connects lazily and stays connected.
type GotdAPI struct {
	Creds       func() (appID int, appHash string)
	SessionPath string
	Log         *slog.Logger

	mu      sync.Mutex
	client  *gotd.Client
	api     *tg.Client
	cancel  context.CancelFunc
	ready   chan struct{}
	runErr  error
	updates chan int64
}

var _ API = (*GotdAPI)(nil)

func (g *GotdAPI) Configured() bool {
	if g.Creds == nil {
		return false
	}
	id, hash := g.Creds()
	return id != 0 && hash != ""
}

// conn returns a connected client, starting it on first use.
func (g *GotdAPI) conn(ctx context.Context) (*gotd.Client, *tg.Client, error) {
	g.mu.Lock()
	if g.client != nil {
		c, api, ready := g.client, g.api, g.ready
		g.mu.Unlock()
		select {
		case <-ready:
			g.mu.Lock()
			err := g.runErr
			g.mu.Unlock()
			if err != nil {
				return nil, nil, err
			}
			return c, api, nil
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		}
	}
	if !g.Configured() {
		g.mu.Unlock()
		return nil, nil, ErrNotConfigured
	}
	if err := os.MkdirAll(filepath.Dir(g.SessionPath), 0o700); err != nil {
		g.mu.Unlock()
		return nil, nil, err
	}
	if g.updates == nil {
		g.updates = make(chan int64, 64)
	}
	id, hash := g.Creds()
	dispatcher := tg.NewUpdateDispatcher()
	dispatcher.OnNewChannelMessage(func(ctx context.Context, e tg.Entities, u *tg.UpdateNewChannelMessage) error {
		if m, ok := u.Message.(*tg.Message); ok {
			if p, ok := m.PeerID.(*tg.PeerChannel); ok {
				select {
				case g.updates <- p.ChannelID:
				default:
				}
			}
		}
		return nil
	})
	c := gotd.NewClient(id, hash, gotd.Options{
		SessionStorage: &gotd.FileSessionStorage{Path: g.SessionPath},
		UpdateHandler:  dispatcher,
		Device:         gotd.DeviceConfig{DeviceModel: "arrgo", SystemVersion: "linux", AppVersion: "arrgo"},
	})
	runCtx, cancel := context.WithCancel(context.Background())
	ready := make(chan struct{})
	g.client, g.api, g.cancel, g.ready, g.runErr = c, c.API(), cancel, ready, nil
	g.mu.Unlock()
	go func() {
		err := c.Run(runCtx, func(ctx context.Context) error {
			close(ready)
			// A saved session: ask for the update state, or Telegram pushes no new messages
			// until the next login (sources would only be read at their interval).
			if st, err := c.Auth().Status(ctx); err == nil && st.Authorized {
				_, _ = c.API().UpdatesGetState(ctx)
			}
			<-ctx.Done()
			return ctx.Err()
		})
		g.mu.Lock()
		defer g.mu.Unlock()
		select {
		case <-ready:
		default:
			g.runErr = fmt.Errorf("telegram connection: %w", err)
			close(ready)
		}
		if g.client == c {
			g.client = nil
		}
		if err != nil && !errors.Is(err, context.Canceled) && g.Log != nil {
			g.Log.Warn("telegram client stopped", "err", err)
		}
	}()
	select {
	case <-ready:
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	case <-time.After(60 * time.Second):
		return nil, nil, errors.New("telegram: connection timed out")
	}
	g.mu.Lock()
	err := g.runErr
	g.mu.Unlock()
	if err != nil {
		return nil, nil, err
	}
	return c, c.API(), nil
}

// Close stops the connection.
func (g *GotdAPI) Close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.cancel != nil {
		g.cancel()
	}
	g.client = nil
}

func flood(err error) error {
	if d, ok := tgerr.AsFloodWait(err); ok {
		return &FloodWaitError{Wait: d}
	}
	return err
}

func (g *GotdAPI) SendCode(ctx context.Context, phone string) (string, error) {
	c, _, err := g.conn(ctx)
	if err != nil {
		return "", err
	}
	sent, err := c.Auth().SendCode(ctx, phone, auth.SendCodeOptions{})
	if err != nil {
		return "", flood(err)
	}
	switch s := sent.(type) {
	case *tg.AuthSentCode:
		return s.PhoneCodeHash, nil
	default:
		return "", fmt.Errorf("unexpected answer to send code: %T", sent)
	}
}

func (g *GotdAPI) SignIn(ctx context.Context, phone, code, hash string) error {
	c, api, err := g.conn(ctx)
	if err != nil {
		return err
	}
	if _, err := c.Auth().SignIn(ctx, phone, code, hash); err != nil {
		if errors.Is(err, auth.ErrPasswordAuthNeeded) {
			return ErrPasswordNeeded
		}
		return flood(err)
	}
	_, _ = api.UpdatesGetState(ctx) // start receiving push updates
	return nil
}

func (g *GotdAPI) Password(ctx context.Context, pw string) error {
	c, api, err := g.conn(ctx)
	if err != nil {
		return err
	}
	if _, err := c.Auth().Password(ctx, pw); err != nil {
		return flood(err)
	}
	_, _ = api.UpdatesGetState(ctx)
	return nil
}

func (g *GotdAPI) Self(ctx context.Context) (string, error) {
	c, _, err := g.conn(ctx)
	if err != nil {
		return "", err
	}
	st, err := c.Auth().Status(ctx)
	if err != nil {
		return "", flood(err)
	}
	if !st.Authorized || st.User == nil {
		return "", ErrNotAuthorized
	}
	name := st.User.FirstName
	if st.User.Username != "" {
		name += " (@" + st.User.Username + ")"
	}
	return name, nil
}

func (g *GotdAPI) LogOut(ctx context.Context) error {
	_, api, err := g.conn(ctx)
	if err != nil {
		return err
	}
	_, err = api.AuthLogOut(ctx)
	g.Close()
	_ = os.Remove(g.SessionPath)
	return err
}

func channelOf(chats []tg.ChatClass) (Channel, bool) {
	for _, c := range chats {
		if ch, ok := c.(*tg.Channel); ok {
			return Channel{ID: ch.ID, AccessHash: ch.AccessHash, Title: ch.Title, Username: ch.Username}, true
		}
	}
	return Channel{}, false
}

func (g *GotdAPI) Resolve(ctx context.Context, ref string) (Channel, error) {
	_, api, err := g.conn(ctx)
	if err != nil {
		return Channel{}, err
	}
	kind, v := ParseChannelRef(ref)
	switch kind {
	case RefUsername:
		res, err := api.ContactsResolveUsername(ctx, &tg.ContactsResolveUsernameRequest{Username: v})
		if err != nil {
			return Channel{}, flood(err)
		}
		if ch, ok := channelOf(res.Chats); ok {
			return ch, nil
		}
		return Channel{}, fmt.Errorf("@%s is not a channel", v)
	case RefInvite:
		inv, err := api.MessagesCheckChatInvite(ctx, v)
		if err != nil {
			return Channel{}, flood(err)
		}
		if already, ok := inv.(*tg.ChatInviteAlready); ok {
			if ch, ok := channelOf([]tg.ChatClass{already.Chat}); ok {
				return ch, nil
			}
		}
		res, err := api.MessagesImportChatInvite(ctx, v)
		if err != nil {
			return Channel{}, flood(err)
		}
		if ok, isOK := res.(*tg.MessagesChatInviteJoinResultOk); isOK {
			if u, isUpd := ok.Updates.(*tg.Updates); isUpd {
				if ch, found := channelOf(u.Chats); found {
					return ch, nil
				}
			}
		}
		return Channel{}, errors.New("the invite did not lead to a channel")
	case RefID:
		id, _ := strconv.ParseInt(v, 10, 64)
		return g.fromDialogs(ctx, api, id)
	}
	return Channel{}, fmt.Errorf("cannot understand the channel %q (use @name, a t.me link or an invite link)", ref)
}

// fromDialogs finds a channel by id among the account's chats.
func (g *GotdAPI) fromDialogs(ctx context.Context, api *tg.Client, id int64) (Channel, error) {
	var offsetPeer tg.InputPeerClass = &tg.InputPeerEmpty{}
	offsetID, offsetDate := 0, 0
	for page := 0; page < 20; page++ {
		res, err := api.MessagesGetDialogs(ctx, &tg.MessagesGetDialogsRequest{OffsetPeer: offsetPeer, OffsetID: offsetID, OffsetDate: offsetDate, Limit: 100})
		if err != nil {
			return Channel{}, flood(err)
		}
		var chats []tg.ChatClass
		var msgs []tg.MessageClass
		var dialogs []tg.DialogClass
		switch d := res.(type) {
		case *tg.MessagesDialogs:
			chats, msgs, dialogs = d.Chats, d.Messages, d.Dialogs
		case *tg.MessagesDialogsSlice:
			chats, msgs, dialogs = d.Chats, d.Messages, d.Dialogs
		default:
			return Channel{}, fmt.Errorf("channel %d not found among your chats", id)
		}
		for _, c := range chats {
			if ch, ok := c.(*tg.Channel); ok && ch.ID == id {
				return Channel{ID: ch.ID, AccessHash: ch.AccessHash, Title: ch.Title, Username: ch.Username}, nil
			}
		}
		if len(dialogs) < 100 || len(msgs) == 0 {
			break
		}
		if m, ok := msgs[len(msgs)-1].(*tg.Message); ok {
			offsetID, offsetDate = m.ID, m.Date
		}
		if last, ok := dialogs[len(dialogs)-1].(*tg.Dialog); ok {
			if p, ok := last.Peer.(*tg.PeerChannel); ok {
				for _, c := range chats {
					if ch, ok := c.(*tg.Channel); ok && ch.ID == p.ChannelID {
						offsetPeer = &tg.InputPeerChannel{ChannelID: ch.ID, AccessHash: ch.AccessHash}
					}
				}
			}
		}
	}
	return Channel{}, fmt.Errorf("channel %d not found among your chats: use its @name or invite link", id)
}

func toMessage(mc tg.MessageClass) (Message, bool) {
	m, ok := mc.(*tg.Message)
	if !ok {
		return Message{}, false
	}
	out := Message{ID: m.ID, Date: time.Unix(int64(m.Date), 0), Text: m.Message}
	if md, ok := m.Media.(*tg.MessageMediaDocument); ok {
		if doc, ok := md.Document.(*tg.Document); ok {
			f := &File{Size: doc.Size, MIME: doc.MimeType}
			for _, a := range doc.Attributes {
				if fn, ok := a.(*tg.DocumentAttributeFilename); ok {
					f.Name = fn.FileName
				}
			}
			out.File = f
		}
	}
	return out, true
}

func messagesOf(res tg.MessagesMessagesClass) []tg.MessageClass {
	switch r := res.(type) {
	case *tg.MessagesChannelMessages:
		return r.Messages
	case *tg.MessagesMessages:
		return r.Messages
	case *tg.MessagesMessagesSlice:
		return r.Messages
	}
	return nil
}

func (g *GotdAPI) History(ctx context.Context, ch Channel, afterID, limit int) ([]Message, error) {
	_, api, err := g.conn(ctx)
	if err != nil {
		return nil, err
	}
	// offset_id=after+1 with add_offset=-limit returns the messages newer than after.
	res, err := api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{
		Peer: &tg.InputPeerChannel{ChannelID: ch.ID, AccessHash: ch.AccessHash}, OffsetID: afterID + 1, AddOffset: -limit, Limit: limit, MinID: afterID})
	if err != nil {
		return nil, flood(err)
	}
	var out []Message
	for _, mc := range messagesOf(res) {
		if m, ok := toMessage(mc); ok && m.ID > afterID {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (g *GotdAPI) rawMessages(ctx context.Context, api *tg.Client, ch Channel, ids []int) ([]tg.MessageClass, error) {
	in := make([]tg.InputMessageClass, len(ids))
	for i, id := range ids {
		in[i] = &tg.InputMessageID{ID: id}
	}
	res, err := api.ChannelsGetMessages(ctx, &tg.ChannelsGetMessagesRequest{Channel: &tg.InputChannel{ChannelID: ch.ID, AccessHash: ch.AccessHash}, ID: in})
	if err != nil {
		return nil, flood(err)
	}
	return messagesOf(res), nil
}

func (g *GotdAPI) Messages(ctx context.Context, ch Channel, ids []int) ([]Message, error) {
	_, api, err := g.conn(ctx)
	if err != nil {
		return nil, err
	}
	raw, err := g.rawMessages(ctx, api, ch, ids)
	if err != nil {
		return nil, err
	}
	var out []Message
	for _, mc := range raw {
		if m, ok := toMessage(mc); ok {
			out = append(out, m)
		}
	}
	return out, nil
}

func (g *GotdAPI) Download(ctx context.Context, ch Channel, msgID int, path string, offset int64, progress func(int64)) error {
	_, api, err := g.conn(ctx)
	if err != nil {
		return err
	}
	// Fetch the message again: file references expire.
	raw, err := g.rawMessages(ctx, api, ch, []int{msgID})
	if err != nil {
		return err
	}
	for _, mc := range raw {
		m, ok := mc.(*tg.Message)
		if !ok {
			continue
		}
		md, ok := m.Media.(*tg.MessageMediaDocument)
		if !ok {
			break
		}
		doc, ok := md.Document.(*tg.Document)
		if !ok {
			break
		}
		loc := &tg.InputDocumentFileLocation{ID: doc.ID, AccessHash: doc.AccessHash, FileReference: doc.FileReference}
		offset -= offset % PartSize
		f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
		if err != nil {
			return err
		}
		defer f.Close()
		w := &markWriter{f: f, part: path, done: offset, saved: offset}
		b := downloader.NewDownloader().Download(api, loc).WithThreads(4).WithSize(doc.Size)
		if offset > 0 {
			b = b.WithOffset(offset)
		}
		if progress != nil {
			// gotd counts from the start of the file, the offset included.
			b = b.WithProgress(func(done, total int64) { progress(done) })
		}
		_, err = b.Parallel(ctx, w)
		w.flush()
		if err != nil {
			return flood(err)
		}
		if err := f.Truncate(doc.Size); err != nil {
			return err
		}
		return f.Sync()
	}
	return fmt.Errorf("message %d: %w", msgID, ErrNoDocument)
}

// markWriter writes the blocks of a parallel download and keeps, in the .part's mark, how
// much of the file is complete from the start, so a resume never leaves a hole behind.
type markWriter struct {
	f    *os.File
	part string

	mu      sync.Mutex
	done    int64           // complete from the start
	saved   int64           // what the mark says
	pending map[int64]int64 // blocks written past done: start → end
}

func (w *markWriter) WriteAt(p []byte, off int64) (int, error) {
	n, err := w.f.WriteAt(p, off)
	if n > 0 {
		w.wrote(off, off+int64(n))
	}
	return n, err
}

func (w *markWriter) wrote(from, to int64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.pending == nil {
		w.pending = map[int64]int64{}
	}
	if from > w.done {
		w.pending[from] = max(w.pending[from], to)
		return
	}
	w.done = max(w.done, to)
	for moved := true; moved; {
		moved = false
		for s, e := range w.pending {
			if s <= w.done {
				w.done = max(w.done, e)
				delete(w.pending, s)
				moved = true
			}
		}
	}
	if w.done-w.saved >= 32<<20 {
		w.saveLocked()
	}
}

func (w *markWriter) flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.done != w.saved {
		w.saveLocked()
	}
}

// saveLocked syncs the data first: the mark never claims bytes that are not on disk.
func (w *markWriter) saveLocked() {
	if w.f.Sync() == nil && SaveMark(w.part, w.done) == nil {
		w.saved = w.done
	}
}

// SendFile uploads a file and posts it to the channel with a caption.
func (g *GotdAPI) SendFile(ctx context.Context, ch Channel, path, caption string) error {
	_, api, err := g.conn(ctx)
	if err != nil {
		return err
	}
	up, err := uploader.NewUploader(api).FromPath(ctx, path)
	if err != nil {
		return flood(err)
	}
	media := &tg.InputMediaUploadedDocument{File: up, MimeType: "application/zstd",
		Attributes: []tg.DocumentAttributeClass{&tg.DocumentAttributeFilename{FileName: filepath.Base(path)}}}
	_, err = api.MessagesSendMedia(ctx, &tg.MessagesSendMediaRequest{
		Peer: &tg.InputPeerChannel{ChannelID: ch.ID, AccessHash: ch.AccessHash}, Media: media, Message: caption, RandomID: time.Now().UnixNano()})
	return flood(err)
}

func (g *GotdAPI) Updates() <-chan int64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.updates == nil {
		g.updates = make(chan int64, 64)
	}
	return g.updates
}
