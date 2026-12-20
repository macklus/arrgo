// Package pack defines the signed packs used to share indexes and metadata.
// Format: <name>.tar.zst with manifest.json + items.ndjson. ed25519 signature over the manifest.
package pack

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"
)

const FormatVersion = 1

// Pack kinds.
const (
	KindIndex    = "index"    // items from a source (Telegram, etc.)
	KindMetadata = "metadata" // data from a provider (tmdb, musicbrainz...)
)

// Manifest describes the contents. ItemsSHA256 binds the signature to items.ndjson.
type Manifest struct {
	Format      int       `json:"format"`
	Kind        string    `json:"kind"`
	Source      string    `json:"source"`         // e.g. "tg:-1001234567890" or "tmdb"
	From        string    `json:"from,omitempty"` // first msg_id or date
	To          string    `json:"to,omitempty"`
	Full        bool      `json:"full"`
	Count       int       `json:"count"`
	ItemsSHA256 string    `json:"items_sha256"`
	CreatedAt   time.Time `json:"created_at"`
	Publisher   string    `json:"publisher,omitempty"` // human name of the publisher
	PubKey      string    `json:"pubkey"`              // base64
	Signature   string    `json:"signature,omitempty"` // base64, over the manifest without this field
}

// IndexItem is one line of items.ndjson in an index pack.
// The title is raw: the importer parses it with its own parser.
type IndexItem struct {
	GUID        string            `json:"guid"`
	Title       string            `json:"title"`
	Size        int64             `json:"size"`
	PublishedAt time.Time         `json:"published_at"`
	Ref         string            `json:"ref"`             // tg://<channel_id>/<msg_id>, without access_hash
	Hints       map[string]string `json:"hints,omitempty"` // tmdb_id, SxxEyy... to be verified
}

// HashItems computes the sha256 of items.ndjson.
func HashItems(ndjson []byte) string {
	h := sha256.Sum256(ndjson)
	return hex.EncodeToString(h[:])
}

func (m Manifest) payload() ([]byte, error) {
	m.Signature = ""
	return json.Marshal(m)
}

// Sign fills PubKey and Signature.
func (m *Manifest) Sign(priv ed25519.PrivateKey) error {
	m.PubKey = base64.StdEncoding.EncodeToString(priv.Public().(ed25519.PublicKey))
	p, err := m.payload()
	if err != nil {
		return err
	}
	m.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, p))
	return nil
}

// Verify checks the signature and that items.ndjson matches the manifest.
func (m Manifest) Verify(ndjson []byte) error {
	if m.Format != FormatVersion {
		return errors.New("unsupported format version")
	}
	pub, err := base64.StdEncoding.DecodeString(m.PubKey)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return errors.New("invalid public key")
	}
	sig, err := base64.StdEncoding.DecodeString(m.Signature)
	if err != nil {
		return errors.New("invalid signature encoding")
	}
	p, err := m.payload()
	if err != nil {
		return err
	}
	if !ed25519.Verify(ed25519.PublicKey(pub), p, sig) {
		return errors.New("bad signature")
	}
	if HashItems(ndjson) != m.ItemsSHA256 {
		return errors.New("items.ndjson does not match the manifest")
	}
	return nil
}
