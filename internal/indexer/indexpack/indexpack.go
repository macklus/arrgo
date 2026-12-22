// Package indexpack exports and imports index packs: what a Telegram channel contains,
// shared between friends so a new instance does not have to walk the whole history.
//
// Import checks, in order: the ed25519 signature and the items hash, the publisher (trust on
// first use: a known name with another key is refused), the local source of the channel,
// and a sample of N messages fetched over MTProto whose names and sizes must match. Only then
// are the items merged into index.db and the source cursor jumps to the pack's last message.
package indexpack

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/kit/fetch"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/indexer"
	"github.com/macklus/arrgo/internal/kit/pack"
	"github.com/macklus/arrgo/internal/media/parse"
	tgsource "github.com/macklus/arrgo/internal/source/telegram"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/telegram"
)

// Trust levels of a publisher.
const (
	TrustAsk     = "ask"
	TrustAuto    = "auto"
	TrustBlocked = "blocked"
)

// Origins of an incoming pack.
const (
	OriginUpload  = "upload"
	OriginURL     = "url"
	OriginChannel = "channel"
)

// Service exports and imports index packs.
type Service struct {
	App       store.App
	Index     store.Index
	Peers     telegram.Picker // the account that reads each channel
	Key       ed25519.PrivateKey
	Publisher func() string // name of this instance as a publisher
	Dir       string        // /config/packs
	Sample    int           // messages checked per import (default 5)
	Fetch     core.Fetcher  // for URL imports
	Log       *slog.Logger
}

const settingExportedTo = "pack_exported_to:" // + source id

func (s *Service) sample() int {
	if s.Sample > 0 {
		return s.Sample
	}
	return 5
}

// telegramSource returns a source row and its channel.
func (s *Service) telegramSource(ctx context.Context, sourceID int64) (store.Component, telegram.Channel, error) {
	c, err := s.App.Component(ctx, store.TableSources, sourceID)
	if err != nil {
		return c, telegram.Channel{}, err
	}
	if c.Type != "telegram" {
		return c, telegram.Channel{}, errors.New("only Telegram channels can be shared as index packs")
	}
	ch, err := s.peersOf(c).Resolve(ctx, c.Get("channel"))
	return c, ch, err
}

// peersOf returns the account that reads a Telegram source.
func (s *Service) peersOf(c store.Component) *telegram.Peers {
	return s.Peers.ForAccount(int64(c.Int("account", 0)))
}

func firstMsg(ref core.SourceRef) int {
	_, ids, err := telegram.ParseMessageRef(string(ref))
	if err != nil || len(ids) == 0 {
		return 0
	}
	return ids[0]
}

// Export writes a pack with the items of a Telegram source: everything (full) or what was
// indexed after the last export (delta). It returns the pack row.
func (s *Service) Export(ctx context.Context, sourceID int64, full bool) (store.PackRow, error) {
	var row store.PackRow
	_, ch, err := s.telegramSource(ctx, sourceID)
	if err != nil {
		return row, err
	}
	items, err := s.Index.BySource(ctx, sourceID)
	if err != nil {
		return row, err
	}
	after := 0
	if !full {
		after, _ = strconv.Atoi(s.App.Setting(ctx, settingExportedTo+strconv.FormatInt(sourceID, 10), "0"))
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	from, to, n := 0, 0, 0
	for _, it := range items {
		id := firstMsg(it.Ref)
		if id <= after {
			continue
		}
		hints := map[string]string{}
		if it.Parsed.Kind != "" {
			hints["kind"] = string(it.Parsed.Kind)
		}
		if err := enc.Encode(pack.IndexItem{GUID: it.GUID, Title: it.Title, Size: it.Size, PublishedAt: it.PublishedAt, Ref: string(it.Ref), Hints: hints}); err != nil {
			return row, err
		}
		if from == 0 || id < from {
			from = id
		}
		to = max(to, id)
		n++
	}
	if n == 0 {
		return row, errors.New("nothing new to export since the last pack")
	}
	m := pack.Manifest{Kind: pack.KindIndex, Source: "tg:" + strconv.FormatInt(ch.ID, 10), From: strconv.Itoa(from), To: strconv.Itoa(to),
		Full: full || after == 0, Count: n, Publisher: s.Publisher()}
	dir := filepath.Join(s.Dir, "outgoing")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return row, err
	}
	path := filepath.Join(dir, fmt.Sprintf("index-%d-%d-%d.tar.zst", ch.ID, from, to))
	f, err := os.Create(path)
	if err != nil {
		return row, err
	}
	if err := pack.Write(f, &m, buf.Bytes(), s.Key); err != nil {
		f.Close()
		return row, err
	}
	if err := f.Close(); err != nil {
		return row, err
	}
	_ = s.App.SetSetting(ctx, settingExportedTo+strconv.FormatInt(sourceID, 10), strconv.Itoa(to))
	row = store.PackRow{File: path, Direction: "outgoing", Kind: m.Kind, Source: m.Source, Publisher: m.Publisher, PubKey: m.PubKey,
		From: m.From, To: m.To, Count: n, Origin: "export", Status: "exported"}
	row.ID, err = s.App.SavePack(ctx, row)
	return row, err
}

// Publish posts an exported pack to its channel with the #arrgo-index tag, so the pollers of
// other instances find it.
func (s *Service) Publish(ctx context.Context, packID int64) error {
	p, err := s.App.Pack(ctx, packID)
	if err != nil {
		return err
	}
	id, err := strconv.ParseInt(strings.TrimPrefix(p.Source, "tg:"), 10, 64)
	if err != nil {
		return fmt.Errorf("pack source %q is not a channel", p.Source)
	}
	peers := s.Peers.ForChannel(ctx, id)
	ch, err := peers.ByID(ctx, id)
	if err != nil {
		return err
	}
	caption := fmt.Sprintf("#arrgo-index messages %s-%s (%d items) by %s", p.From, p.To, p.Count, p.Publisher)
	return peers.API.SendFile(ctx, ch, p.File, caption)
}

// Result of an import.
type Result struct {
	Pack     store.PackRow
	Imported int
}

// ImportFile imports a pack file. origin decides the trust given to unknown publishers:
// packs an admin uploads or fetches are trusted on first use, packs found in a channel wait
// for approval.
func (s *Service) ImportFile(ctx context.Context, path, origin string) (Result, error) {
	m, ndjson, err := pack.ReadFile(path)
	row := store.PackRow{File: path, Direction: "incoming", Kind: m.Kind, Source: m.Source, Publisher: m.Publisher, PubKey: m.PubKey,
		From: m.From, To: m.To, Count: m.Count, Origin: origin, Status: "rejected"}
	if err != nil {
		row.Error = err.Error()
		row.ID, _ = s.App.SavePack(ctx, row)
		return Result{Pack: row}, err
	}
	if m.Kind != pack.KindIndex {
		row.Error = "not an index pack"
		row.ID, _ = s.App.SavePack(ctx, row)
		return Result{Pack: row}, errors.New(row.Error)
	}
	trust, err := s.trust(ctx, m, origin)
	if err != nil {
		row.Error = err.Error()
		row.ID, _ = s.App.SavePack(ctx, row)
		return Result{Pack: row}, err
	}
	if trust == TrustAsk {
		row.Status, row.Error = "pending", "waiting for an admin to trust publisher "+m.Publisher+" ("+pack.Fingerprint(m.PubKey)+")"
		row.ID, _ = s.App.SavePack(ctx, row)
		return Result{Pack: row}, nil
	}
	row.ID, _ = s.App.SavePack(ctx, row)
	return s.merge(ctx, row, m, ndjson)
}

// trust applies trust on first use and returns the publisher's trust level.
func (s *Service) trust(ctx context.Context, m pack.Manifest, origin string) (string, error) {
	if m.PubKey == pack.PublicKey(s.Key) {
		return TrustAuto, nil // our own pack
	}
	p, err := s.App.Publisher(ctx, m.PubKey)
	if err == nil {
		if p.Trust == TrustBlocked {
			return "", fmt.Errorf("publisher %s is blocked", p.Name)
		}
		return p.Trust, nil
	}
	name := m.Publisher
	if name == "" {
		name = pack.Fingerprint(m.PubKey)
	}
	if other, err := s.App.PublisherByName(ctx, name); err == nil && other.PubKey != m.PubKey {
		return "", fmt.Errorf("publisher %q is already known with another key: this pack may be an impersonation", name)
	}
	trust := TrustAsk
	if origin == OriginUpload || origin == OriginURL {
		trust = TrustAuto
	}
	if err := s.App.SavePublisher(ctx, store.Publisher{PubKey: m.PubKey, Name: name, Trust: trust}); err != nil {
		return "", err
	}
	return trust, nil
}

// Approve trusts the publisher of a pending pack and imports it.
func (s *Service) Approve(ctx context.Context, packID int64) (Result, error) {
	p, err := s.App.Pack(ctx, packID)
	if err != nil {
		return Result{}, err
	}
	if pub, err := s.App.Publisher(ctx, p.PubKey); err == nil {
		pub.Trust = TrustAuto
		_ = s.App.SavePublisher(ctx, pub)
	}
	m, ndjson, err := pack.ReadFile(p.File)
	if err != nil {
		p.Status, p.Error = "rejected", err.Error()
		_, _ = s.App.SavePack(ctx, p)
		return Result{Pack: p}, err
	}
	return s.merge(ctx, p, m, ndjson)
}

// Reject drops a pending pack.
func (s *Service) Reject(ctx context.Context, packID int64) error {
	p, err := s.App.Pack(ctx, packID)
	if err != nil {
		return err
	}
	p.Status, p.Error = "rejected", "rejected by an admin"
	_, err = s.App.SavePack(ctx, p)
	return err
}

// localSource finds the enabled Telegram source of a channel id.
func (s *Service) localSource(ctx context.Context, channelID int64) (store.Component, telegram.Channel, error) {
	comps, err := s.App.Components(ctx, store.TableSources)
	if err != nil {
		return store.Component{}, telegram.Channel{}, err
	}
	for _, c := range comps {
		if c.Type != "telegram" {
			continue
		}
		ch, err := s.peersOf(c).Resolve(ctx, c.Get("channel"))
		if err == nil && ch.ID == channelID {
			return c, ch, nil
		}
	}
	return store.Component{}, telegram.Channel{}, fmt.Errorf("add the channel %d as a Telegram source first (you must be able to read it)", channelID)
}

// merge verifies a sample of the items over MTProto and stores them.
func (s *Service) merge(ctx context.Context, row store.PackRow, m pack.Manifest, ndjson []byte) (Result, error) {
	fail := func(err error) (Result, error) {
		row.Status, row.Error = "rejected", err.Error()
		_, _ = s.App.SavePack(ctx, row)
		return Result{Pack: row}, err
	}
	chID, err := strconv.ParseInt(strings.TrimPrefix(m.Source, "tg:"), 10, 64)
	if err != nil || !strings.HasPrefix(m.Source, "tg:") {
		return fail(fmt.Errorf("unsupported pack source %q", m.Source))
	}
	src, ch, err := s.localSource(ctx, chID)
	if err != nil {
		row.Status, row.Error = "pending", err.Error()
		_, _ = s.App.SavePack(ctx, row)
		return Result{Pack: row}, err
	}
	// Staging: parse every line, refusing references to other channels.
	var staged []pack.IndexItem
	sc := bufio.NewScanner(bytes.NewReader(ndjson))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var it pack.IndexItem
		if err := json.Unmarshal(sc.Bytes(), &it); err != nil {
			return fail(fmt.Errorf("bad item line: %w", err))
		}
		c, ids, err := telegram.ParseMessageRef(it.Ref)
		if err != nil || c != chID || len(ids) == 0 {
			return fail(fmt.Errorf("item %q points outside channel %d", it.Title, chID))
		}
		staged = append(staged, it)
	}
	if len(staged) != m.Count {
		return fail(fmt.Errorf("the manifest says %d items, the pack has %d", m.Count, len(staged)))
	}
	if err := s.verifySample(ctx, ch, staged); err != nil {
		return fail(err)
	}
	items := make([]core.Item, 0, len(staged))
	for _, it := range staged {
		item := core.Item{SourceID: src.ID, GUID: it.GUID, Title: it.Title, Size: it.Size, PublishedAt: it.PublishedAt, Ref: core.SourceRef(it.Ref)}
		if p, ok := indexer.DefaultParse(it.Title, 0, core.MediaKind(src.Get("kind"))); ok {
			item.Parsed = p
		}
		items = append(items, item)
	}
	if _, err := s.Index.UpsertParsed(ctx, items, parse.CurrentVersion()); err != nil {
		return fail(err)
	}
	// The source cursor jumps to the end of the pack.
	if to, err := strconv.Atoi(m.To); err == nil {
		cur, _ := s.Index.Cursor(ctx, src.ID)
		if n, _ := strconv.Atoi(cur); to > n {
			_ = s.Index.SetCursor(ctx, src.ID, strconv.Itoa(to))
		}
	}
	row.Status, row.Error = "imported", ""
	_, _ = s.App.SavePack(ctx, row)
	if s.Log != nil {
		s.Log.Info("index pack imported", "source", src.Name, "items", len(items), "publisher", m.Publisher)
	}
	return Result{Pack: row, Imported: len(items)}, nil
}

// verifySample fetches up to N random items over MTProto and compares name and size.
func (s *Service) verifySample(ctx context.Context, ch telegram.Channel, items []pack.IndexItem) error {
	idx := rand.Perm(len(items))
	if len(idx) > s.sample() {
		idx = idx[:s.sample()]
	}
	for _, i := range idx {
		it := items[i]
		_, ids, _ := telegram.ParseMessageRef(it.Ref)
		msgs, err := s.Peers.ForChannel(ctx, ch.ID).API.Messages(ctx, ch, ids)
		if err != nil {
			return fmt.Errorf("cannot verify the pack against the channel: %w", err)
		}
		got := tgsource.GroupItems(0, ch.ID, msgs)
		if len(got) != 1 {
			return fmt.Errorf("pack item %q does not match the channel (messages %v)", it.Title, ids)
		}
		if got[0].Title != it.Title || got[0].Size != it.Size {
			return fmt.Errorf("pack item %q (%d bytes) differs from the channel: %q (%d bytes)", it.Title, it.Size, got[0].Title, got[0].Size)
		}
	}
	return nil
}

// ImportURL downloads a pack and imports it.
func (s *Service) ImportURL(ctx context.Context, url string) (Result, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Result{}, err
	}
	var resp *http.Response
	if s.Fetch != nil {
		resp, err = s.Fetch.Do(ctx, req)
	} else {
		resp, err = http.DefaultClient.Do(req)
		err = fetch.RedactErr(err)
	}
	if err != nil {
		return Result{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return Result{}, fmt.Errorf("download pack: HTTP %d", resp.StatusCode)
	}
	path, err := s.save(resp.Body, filepath.Base(req.URL.Path))
	if err != nil {
		return Result{}, err
	}
	return s.ImportFile(ctx, path, OriginURL)
}

// ImportUpload stores an uploaded pack and imports it.
func (s *Service) ImportUpload(ctx context.Context, r io.Reader, name string) (Result, error) {
	path, err := s.save(r, name)
	if err != nil {
		return Result{}, err
	}
	return s.ImportFile(ctx, path, OriginUpload)
}

func (s *Service) save(r io.Reader, name string) (string, error) {
	dir := filepath.Join(s.Dir, "incoming")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	name = filepath.Base(name)
	if !strings.HasSuffix(name, ".tar.zst") {
		name += ".tar.zst"
	}
	path := filepath.Join(dir, time.Now().Format("20060102-150405")+"-"+name)
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(f, io.LimitReader(r, pack.MaxPackBytes)); err != nil {
		f.Close()
		return "", err
	}
	return path, f.Close()
}

// HandleChannelPack is the telegram.Source OnPack hook: it downloads a pack posted to a
// channel and imports it (pending until its publisher is trusted).
func (s *Service) HandleChannelPack(ctx context.Context, ch telegram.Channel, m telegram.Message) {
	dir := filepath.Join(s.Dir, "incoming")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return
	}
	path := filepath.Join(dir, fmt.Sprintf("%d-%d-%s", ch.ID, m.ID, filepath.Base(m.File.Name)))
	if _, err := os.Stat(path); err == nil {
		return // already seen
	}
	if err := s.Peers.ForChannel(ctx, ch.ID).API.Download(ctx, ch, m.ID, path, 0, nil); err != nil {
		if s.Log != nil {
			s.Log.Warn("download index pack", "channel", ch.Title, "err", err)
		}
		return
	}
	res, err := s.ImportFile(ctx, path, OriginChannel)
	if s.Log != nil {
		s.Log.Info("index pack found in channel", "channel", ch.Title, "status", res.Pack.Status, "err", err)
	}
}
