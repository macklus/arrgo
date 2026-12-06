package pack

import (
	"crypto/ed25519"
	"testing"
	"time"
)

func TestSignVerify(t *testing.T) {
	_, priv, _ := ed25519.GenerateKey(nil)
	items := []byte(`{"guid":"1","title":"Dune.2021.1080p.WEB-DL","ref":"tg://-100123/1"}` + "\n")
	m := Manifest{Format: FormatVersion, Kind: KindIndex, Source: "tg:-100123", From: "1", To: "1",
		Full: true, Count: 1, ItemsSHA256: HashItems(items), CreatedAt: time.Unix(0, 0)}
	if err := m.Sign(priv); err != nil {
		t.Fatal(err)
	}
	if err := m.Verify(items); err != nil {
		t.Fatal(err)
	}
	if m.Verify(append(items, 'x')) == nil {
		t.Fatal("items alterados deberían fallar")
	}
	m.Count = 2
	if m.Verify(items) == nil {
		t.Fatal("manifest alterado debería fallar")
	}
}
