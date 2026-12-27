package telegram

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"time"
)

// Fake is an in-memory API for tests: channels, messages with file contents, and a login
// that accepts code "12345" and, when Password2FA is set, that password.
type Fake struct {
	mu          sync.Mutex
	Channels    map[string]Channel // by reference (username, invite hash or id)
	Msgs        map[int64][]Message
	Contents    map[string][]byte // "<channel>/<msg>" → file bytes
	Password2FA string
	FloodAfter  int // History fails with a flood wait after this many calls (0 = never)
	// Creds, when set, decides Configured as the real client does.
	Creds func() (appID int, appHash string)
	// DownloadErr, when set, can fail a Download (network errors in tests).
	DownloadErr func(msgID int) error
	// Offsets are the offsets Download was called with.
	Offsets []int64

	authorized  bool
	pendingPass bool
	calls       int
	updates     chan int64
}

// NewFake returns an empty fake.
func NewFake() *Fake {
	return &Fake{Channels: map[string]Channel{}, Msgs: map[int64][]Message{}, Contents: map[string][]byte{}, updates: make(chan int64, 16)}
}

// AddChannel registers a channel under one or more references.
func (f *Fake) AddChannel(ch Channel, refs ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range refs {
		f.Channels[r] = ch
	}
	f.Channels[strconv.FormatInt(ch.ID, 10)] = ch
}

// Post adds a message with an optional file and announces it as a push update.
func (f *Fake) Post(chID int64, text, fileName string, content []byte) int {
	f.mu.Lock()
	id := len(f.Msgs[chID]) + 1
	m := Message{ID: id, Date: time.Now(), Text: text}
	if fileName != "" {
		m.File = &File{Name: fileName, Size: int64(len(content))}
		f.Contents[fmt.Sprintf("%d/%d", chID, id)] = content
	}
	f.Msgs[chID] = append(f.Msgs[chID], m)
	f.mu.Unlock()
	select {
	case f.updates <- chID:
	default:
	}
	return id
}

// Authorize marks the account as logged in.
func (f *Fake) Authorize() { f.mu.Lock(); f.authorized = true; f.mu.Unlock() }

// Configured reports Creds when set (like GotdAPI), true otherwise.
func (f *Fake) Configured() bool {
	if f.Creds == nil {
		return true
	}
	id, hash := f.Creds()
	return id != 0 && hash != ""
}

func (f *Fake) SendCode(ctx context.Context, phone string) (string, error) {
	return "hash-" + phone, nil
}

func (f *Fake) SignIn(ctx context.Context, phone, code, hash string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if code != "12345" || hash != "hash-"+phone {
		return fmt.Errorf("PHONE_CODE_INVALID")
	}
	if f.Password2FA != "" {
		f.pendingPass = true
		return ErrPasswordNeeded
	}
	f.authorized = true
	return nil
}

func (f *Fake) Password(ctx context.Context, pw string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.pendingPass || pw != f.Password2FA {
		return fmt.Errorf("PASSWORD_HASH_INVALID")
	}
	f.authorized, f.pendingPass = true, false
	return nil
}

func (f *Fake) Self(ctx context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.authorized {
		return "", ErrNotAuthorized
	}
	return "Test User", nil
}

func (f *Fake) LogOut(ctx context.Context) error {
	f.mu.Lock()
	f.authorized = false
	f.mu.Unlock()
	return nil
}

func (f *Fake) Resolve(ctx context.Context, ref string) (Channel, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.authorized {
		return Channel{}, ErrNotAuthorized
	}
	_, v := ParseChannelRef(ref)
	if ch, ok := f.Channels[v]; ok {
		return ch, nil
	}
	return Channel{}, fmt.Errorf("USERNAME_NOT_OCCUPIED: %s", ref)
}

func (f *Fake) History(ctx context.Context, ch Channel, afterID, limit int) ([]Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.FloodAfter > 0 && f.calls > f.FloodAfter {
		f.calls = 0
		return nil, &FloodWaitError{Wait: time.Second}
	}
	var out []Message
	for _, m := range f.Msgs[ch.ID] {
		if m.ID > afterID {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *Fake) Messages(ctx context.Context, ch Channel, ids []int) ([]Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []Message
	for _, m := range f.Msgs[ch.ID] {
		for _, id := range ids {
			if m.ID == id {
				out = append(out, m)
			}
		}
	}
	return out, nil
}

func (f *Fake) Download(ctx context.Context, ch Channel, msgID int, path string, offset int64, progress func(int64)) error {
	f.mu.Lock()
	data, ok := f.Contents[fmt.Sprintf("%d/%d", ch.ID, msgID)]
	f.mu.Unlock()
	if !ok {
		return fmt.Errorf("message %d: %w", msgID, ErrNoDocument)
	}
	if f.DownloadErr != nil {
		if err := f.DownloadErr(msgID); err != nil {
			return err
		}
	}
	fh, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer fh.Close()
	if _, err := fh.WriteAt(data[offset:], offset); err != nil {
		return err
	}
	f.mu.Lock()
	f.Offsets = append(f.Offsets, offset)
	f.mu.Unlock()
	if err := SaveMark(path, int64(len(data))); err != nil {
		return err
	}
	if progress != nil {
		progress(int64(len(data)))
	}
	return nil
}

func (f *Fake) Updates() <-chan int64 { return f.updates }

// SendFile posts the file as a new message of the channel.
func (f *Fake) SendFile(ctx context.Context, ch Channel, path, caption string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	f.Post(ch.ID, caption, filepath.Base(path), data)
	return nil
}

// FloodWaitError is Telegram's FLOOD_WAIT_X.
type FloodWaitError struct{ Wait time.Duration }

func (e *FloodWaitError) Error() string { return "FLOOD_WAIT (" + e.Wait.String() + ")" }

var _ API = (*Fake)(nil)

// MemKV is an in-memory KV for tests.
type MemKV struct {
	mu sync.Mutex
	M  map[string]string
}

func (k *MemKV) Setting(_ context.Context, key, def string) string {
	k.mu.Lock()
	defer k.mu.Unlock()
	if v, ok := k.M[key]; ok {
		return v
	}
	return def
}

func (k *MemKV) SetSetting(_ context.Context, key, v string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.M == nil {
		k.M = map[string]string{}
	}
	k.M[key] = v
	return nil
}

// FakeChannel returns an authorized fake account in one private channel (invite AbCdEf123)
// and the peers over it, for the tests of the source and the downloader.
func FakeChannel() (*Fake, *Peers, Channel) {
	f := NewFake()
	f.Authorize()
	ch := Channel{ID: 1001, AccessHash: 99, Title: "Private movies"}
	f.AddChannel(ch, "AbCdEf123")
	return f, &Peers{API: f, Store: &MemKV{}}, ch
}
