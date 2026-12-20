package telegram

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestParseRefs(t *testing.T) {
	cases := map[string]RefKind{
		"@moviesbin": RefUsername, "moviesbin": RefUsername, "https://t.me/moviesbin": RefUsername,
		"https://t.me/+AbCdEf123": RefInvite, "t.me/joinchat/AbCdEf": RefInvite, "-1001234567890": RefID, "x": RefInvalid,
	}
	for in, want := range cases {
		if k, _ := ParseChannelRef(in); k != want {
			t.Errorf("%s → %v, want %v", in, k, want)
		}
	}
	for in, want := range map[string]string{
		"-1001234567890": "1234567890",
		"https://web.telegram.org/a/#-100224123456": "224123456",
		"https://web.telegram.org/k/#-224123456":    "224123456",
		"https://t.me/c/224123456/42":               "224123456",
	} {
		if k, v := ParseChannelRef(in); k != RefID || v != want {
			t.Errorf("%s → %v %s, want id %s", in, k, v, want)
		}
	}
	if k, v := ParseChannelRef("https://web.telegram.org/a/#@somechannel"); k != RefUsername || v != "somechannel" {
		t.Errorf("web username → %v %s", k, v)
	}
	ch, ids, err := ParseMessageRef(MessageRef(42, 7, 8))
	if err != nil || ch != 42 || len(ids) != 2 || ids[1] != 8 {
		t.Fatalf("%d %v %v", ch, ids, err)
	}
	if _, _, err := ParseMessageRef("magnet:?x"); err == nil {
		t.Fatal("not a tg ref")
	}
}

func TestLoginFlowWith2FA(t *testing.T) {
	f := NewFake()
	f.Password2FA = "secret"
	ctx := context.Background()
	hash, _ := f.SendCode(ctx, "+34600000000")
	if err := f.SignIn(ctx, "+34600000000", "12345", hash); !errors.Is(err, ErrPasswordNeeded) {
		t.Fatalf("expected 2FA: %v", err)
	}
	if err := f.Password(ctx, "secret"); err != nil {
		t.Fatal(err)
	}
	if name, err := f.Self(ctx); err != nil || !strings.Contains(name, "Test") {
		t.Fatalf("self %q %v", name, err)
	}
}
