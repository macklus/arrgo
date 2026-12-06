package pack

import (
	"bytes"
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
		t.Fatal("tampered items should fail")
	}
	m.Count = 2
	if m.Verify(items) == nil {
		t.Fatal("tampered manifest should fail")
	}
}

func TestWriteRead(t *testing.T) {
	dir := t.TempDir()
	priv, err := LoadOrCreateKey(dir + "/keys/ed25519")
	if err != nil {
		t.Fatal(err)
	}
	again, _ := LoadOrCreateKey(dir + "/keys/ed25519")
	if PublicKey(again) != PublicKey(priv) {
		t.Fatal("the key must persist")
	}
	items := []byte(`{"guid":"1","title":"A","ref":"tg://1/1"}` + "\n")
	var buf bytes.Buffer
	m := Manifest{Kind: KindIndex, Source: "tg:1", From: "1", To: "1", Full: true, Count: 1, Publisher: "alice"}
	if err := Write(&buf, &m, items, priv); err != nil {
		t.Fatal(err)
	}
	got, gotItems, err := Read(bytes.NewReader(buf.Bytes()))
	if err != nil || got.Publisher != "alice" || string(gotItems) != string(items) || Fingerprint(got.PubKey) == "" {
		t.Fatalf("%+v %v", got, err)
	}
	// Flip a byte inside the compressed stream: reading must fail.
	bad := append([]byte(nil), buf.Bytes()...)
	bad[len(bad)/2] ^= 0xff
	if _, _, err := Read(bytes.NewReader(bad)); err == nil {
		t.Fatal("a damaged pack must fail")
	}
}
