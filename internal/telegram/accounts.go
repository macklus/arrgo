package telegram

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
)

// ErrNoAccount is returned when a channel needs an account that does not exist (any more).
var ErrNoAccount = errors.New("no Telegram account: add one in Settings → Download sources → Telegram")

// Account is a Telegram user account that reads channels. Each one has its own session file,
// its own application credentials (empty: the ones of config.yaml) and its own access hashes.
type Account struct {
	ID      int64
	Name    string
	Phone   string
	APIID   int
	APIHash string
	Session string // file name in the session folder
}

// Picker chooses the account that reads a channel. A *Peers is a Picker of a single account.
type Picker interface {
	// ForAccount returns the account with this id; 0 is the default (first) account.
	ForAccount(id int64) *Peers
	// ForChannel returns the first account that has seen the channel, else the default one.
	ForChannel(ctx context.Context, channelID int64) *Peers
}

var (
	_ Picker = (*Peers)(nil)
	_ Picker = (*Accounts)(nil)
)

// Accounts are the Telegram accounts of this instance. The client of an account connects
// the first time it is used and stays connected until Reset.
type Accounts struct {
	List  func(ctx context.Context) ([]Account, error)
	Dir   string               // session folder (/config/telegram)
	Creds func() (int, string) // application credentials of config.yaml, used by accounts without their own
	Store KV
	Log   *slog.Logger
	// New builds the client of an account; nil uses GotdAPI. Tests return fakes.
	New func(Account) API

	mu      sync.Mutex
	apis    map[int64]API
	peers   map[int64]*Peers
	updates chan int64
}

// PeerPrefix is the app.db key prefix of the channels seen by an account.
func PeerPrefix(id int64) string {
	if id == 1 {
		return ""
	}
	return fmt.Sprintf("tg%d:", id)
}

func (a *Accounts) all(ctx context.Context) []Account {
	if a.List == nil {
		return nil
	}
	accs, err := a.List(ctx)
	if err != nil && a.Log != nil {
		a.Log.Warn("telegram accounts", "err", err)
	}
	return accs
}

// Account returns an account by id; 0 is the default (first) account.
func (a *Accounts) Account(ctx context.Context, id int64) (Account, bool) {
	for _, acc := range a.all(ctx) {
		if id == 0 || acc.ID == id {
			return acc, true
		}
	}
	return Account{}, false
}

// API returns the client of an account; 0 is the default account.
func (a *Accounts) API(ctx context.Context, id int64) (API, error) {
	acc, ok := a.Account(ctx, id)
	if !ok {
		return nil, ErrNoAccount
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if api, ok := a.apis[acc.ID]; ok {
		return api, nil
	}
	var api API
	if a.New != nil {
		api = a.New(acc)
	} else {
		api = &GotdAPI{SessionPath: filepath.Join(a.Dir, acc.Session), Log: a.Log, Creds: a.credsOf(acc)}
	}
	if a.apis == nil {
		a.apis = map[int64]API{}
	}
	a.apis[acc.ID] = api
	a.forward(api)
	return api, nil
}

func (a *Accounts) credsOf(acc Account) func() (int, string) {
	return func() (int, string) {
		if acc.APIID != 0 && acc.APIHash != "" {
			return acc.APIID, acc.APIHash
		}
		if a.Creds != nil {
			return a.Creds()
		}
		return 0, ""
	}
}

// forward copies the push updates of an account into Updates. Called with a.mu held. The
// clients never close their channel, so a client dropped by Reset keeps one idle goroutine.
func (a *Accounts) forward(api API) {
	if a.updates == nil {
		a.updates = make(chan int64, 64)
	}
	src, dst := api.Updates(), a.updates
	if src == nil {
		return
	}
	go func() {
		for id := range src {
			select {
			case dst <- id:
			default: // a poll is already due
			}
		}
	}()
}

// Updates delivers the channel ids with new messages, from every account.
func (a *Accounts) Updates() <-chan int64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.updates == nil {
		a.updates = make(chan int64, 64)
	}
	return a.updates
}

// ForAccount returns the peers of an account; 0 is the default account. The account is looked
// up when a channel is read, so a source built before its account exists fails with
// ErrNoAccount instead of reading with another account.
func (a *Accounts) ForAccount(id int64) *Peers {
	if id == 0 {
		acc, ok := a.Account(context.Background(), 0)
		if !ok {
			return &Peers{API: &accountAPI{a: a}, Store: a.Store, Prefix: "none:"}
		}
		id = acc.ID
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if p, ok := a.peers[id]; ok {
		return p
	}
	if a.peers == nil {
		a.peers = map[int64]*Peers{}
	}
	p := &Peers{API: &accountAPI{a: a, id: id}, Store: a.Store, Prefix: PeerPrefix(id)}
	a.peers[id] = p
	return p
}

// ForChannel returns the first account that has seen the channel, else the default one.
func (a *Accounts) ForChannel(ctx context.Context, channelID int64) *Peers {
	for _, acc := range a.all(ctx) {
		if p := a.ForAccount(acc.ID); p.Known(ctx, channelID) {
			return p
		}
	}
	return a.ForAccount(0)
}

// Reset drops the client of an account, so the next use connects with its current settings.
func (a *Accounts) Reset(id int64) {
	a.mu.Lock()
	api := a.apis[id]
	delete(a.apis, id)
	a.mu.Unlock()
	if c, ok := api.(interface{ Close() }); ok {
		c.Close()
	}
}

// Remove logs an account out (when it is logged in) and deletes its session file. The row is
// deleted by the caller.
func (a *Accounts) Remove(ctx context.Context, id int64) error {
	acc, ok := a.Account(ctx, id)
	if !ok || id == 0 {
		return ErrNoAccount
	}
	if api, err := a.API(ctx, id); err == nil && api.Configured() {
		if _, err := api.Self(ctx); err == nil {
			if err := api.LogOut(ctx); err != nil && !errors.Is(err, ErrNotAuthorized) {
				return err
			}
		}
	}
	a.Reset(id)
	a.mu.Lock()
	delete(a.peers, id)
	a.mu.Unlock()
	if acc.Session != "" && a.Dir != "" {
		if err := os.Remove(filepath.Join(a.Dir, filepath.Base(acc.Session))); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// accountAPI is the API of one account, looked up on each call.
type accountAPI struct {
	a  *Accounts
	id int64 // 0: no account exists
}

func (x *accountAPI) api(ctx context.Context) (API, error) {
	if x.id == 0 {
		return nil, ErrNoAccount
	}
	return x.a.API(ctx, x.id)
}

func (x *accountAPI) Configured() bool {
	api, err := x.api(context.Background())
	return err == nil && api.Configured()
}

func (x *accountAPI) SendCode(ctx context.Context, phone string) (string, error) {
	api, err := x.api(ctx)
	if err != nil {
		return "", err
	}
	return api.SendCode(ctx, phone)
}

func (x *accountAPI) SignIn(ctx context.Context, phone, code, codeHash string) error {
	api, err := x.api(ctx)
	if err != nil {
		return err
	}
	return api.SignIn(ctx, phone, code, codeHash)
}

func (x *accountAPI) Password(ctx context.Context, password string) error {
	api, err := x.api(ctx)
	if err != nil {
		return err
	}
	return api.Password(ctx, password)
}

func (x *accountAPI) Self(ctx context.Context) (string, error) {
	api, err := x.api(ctx)
	if err != nil {
		return "", err
	}
	return api.Self(ctx)
}

func (x *accountAPI) LogOut(ctx context.Context) error {
	api, err := x.api(ctx)
	if err != nil {
		return err
	}
	return api.LogOut(ctx)
}

func (x *accountAPI) Resolve(ctx context.Context, ref string) (Channel, error) {
	api, err := x.api(ctx)
	if err != nil {
		return Channel{}, err
	}
	return api.Resolve(ctx, ref)
}

func (x *accountAPI) History(ctx context.Context, ch Channel, afterID, limit int) ([]Message, error) {
	api, err := x.api(ctx)
	if err != nil {
		return nil, err
	}
	return api.History(ctx, ch, afterID, limit)
}

func (x *accountAPI) Messages(ctx context.Context, ch Channel, ids []int) ([]Message, error) {
	api, err := x.api(ctx)
	if err != nil {
		return nil, err
	}
	return api.Messages(ctx, ch, ids)
}

func (x *accountAPI) Download(ctx context.Context, ch Channel, msgID int, path string, offset int64, progress func(done int64)) error {
	api, err := x.api(ctx)
	if err != nil {
		return err
	}
	return api.Download(ctx, ch, msgID, path, offset, progress)
}

func (x *accountAPI) SendFile(ctx context.Context, ch Channel, path, caption string) error {
	api, err := x.api(ctx)
	if err != nil {
		return err
	}
	return api.SendFile(ctx, ch, path, caption)
}

// Updates of a single account are not used: Accounts.Updates merges them all.
func (x *accountAPI) Updates() <-chan int64 { return nil }
