package telegram

import (
	"context"
	"errors"
	"testing"
	"time"
)

// Each account reads with its own client and keeps its own access hashes; a channel is
// downloaded with the account that has seen it.
func TestAccountsPickTheAccountOfAChannel(t *testing.T) {
	ctx := context.Background()
	personal, work := NewFake(), NewFake()
	personal.Authorize()
	work.Authorize()
	personal.AddChannel(Channel{ID: 10, AccessHash: 1}, "films")
	work.AddChannel(Channel{ID: 20, AccessHash: 2}, "series")
	accs := []Account{{ID: 1, Name: "Personal"}, {ID: 4, Name: "Work"}}
	kv := &MemKV{}
	a := &Accounts{Store: kv, List: func(context.Context) ([]Account, error) { return accs, nil },
		New: func(acc Account) API {
			if acc.ID == 1 {
				return personal
			}
			return work
		}}
	if a.ForAccount(0) != a.ForAccount(1) || a.ForAccount(4) == a.ForAccount(1) {
		t.Fatal("0 is the first account, and each account has its own peers")
	}
	if _, err := a.ForAccount(4).Resolve(ctx, "series"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ForAccount(1).Resolve(ctx, "series"); err == nil {
		t.Fatal("an account resolved a channel it cannot see")
	}
	// The first account keeps the keys of earlier versions; others have a prefix.
	if kv.Setting(ctx, "tg4:tg_peer:series", "") == "" || kv.Setting(ctx, "tg_peer:series", "") != "" {
		t.Fatalf("peer keys %v", kv)
	}
	if a.ForChannel(ctx, 20) != a.ForAccount(4) || a.ForChannel(ctx, 99) != a.ForAccount(1) {
		t.Fatal("ForChannel: the account that saw the channel, else the default one")
	}
	// Push updates of every account arrive together.
	work.Post(20, "", "x.mkv", []byte("x"))
	select {
	case id := <-a.Updates():
		if id != 20 {
			t.Fatalf("update of %d", id)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no update")
	}
	// A source whose account was deleted fails instead of reading with another one.
	if _, err := a.ForAccount(7).API.Self(ctx); !errors.Is(err, ErrNoAccount) {
		t.Fatalf("missing account: %v", err)
	}
	accs = nil
	if _, err := a.ForAccount(0).Resolve(ctx, "films"); !errors.Is(err, ErrNoAccount) {
		t.Fatalf("no accounts: %v", err)
	}
}
