// Package pack define los packs firmados para compartir índices y metadata.
// Formato: <nombre>.tar.zst con manifest.json + items.ndjson. Firma ed25519 sobre el manifest.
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

// Kind del pack.
const (
	KindIndex    = "index"    // items de una fuente (Telegram, etc.)
	KindMetadata = "metadata" // datos de un proveedor (tmdb, musicbrainz...)
)

// Manifest describe el contenido. ItemsSHA256 ata la firma a items.ndjson.
type Manifest struct {
	Format      int       `json:"format"`
	Kind        string    `json:"kind"`
	Source      string    `json:"source"`         // p. ej. "tg:-1001234567890" o "tmdb"
	From        string    `json:"from,omitempty"` // msg_id o fecha inicial
	To          string    `json:"to,omitempty"`
	Full        bool      `json:"full"`
	Count       int       `json:"count"`
	ItemsSHA256 string    `json:"items_sha256"`
	CreatedAt   time.Time `json:"created_at"`
	PubKey      string    `json:"pubkey"`              // base64
	Signature   string    `json:"signature,omitempty"` // base64, sobre el manifest sin este campo
}

// IndexItem es una línea de items.ndjson en un pack de índice.
// El título va en bruto: el importador lo parsea con su propio parser.
type IndexItem struct {
	GUID        string            `json:"guid"`
	Title       string            `json:"title"`
	Size        int64             `json:"size"`
	PublishedAt time.Time         `json:"published_at"`
	Ref         string            `json:"ref"`             // tg://<channel_id>/<msg_id>, sin access_hash
	Hints       map[string]string `json:"hints,omitempty"` // tmdb_id, SxxEyy... a verificar
}

// HashItems calcula el sha256 del fichero items.ndjson.
func HashItems(ndjson []byte) string {
	h := sha256.Sum256(ndjson)
	return hex.EncodeToString(h[:])
}

func (m Manifest) payload() ([]byte, error) {
	m.Signature = ""
	return json.Marshal(m)
}

// Sign rellena PubKey y Signature.
func (m *Manifest) Sign(priv ed25519.PrivateKey) error {
	m.PubKey = base64.StdEncoding.EncodeToString(priv.Public().(ed25519.PublicKey))
	p, err := m.payload()
	if err != nil {
		return err
	}
	m.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, p))
	return nil
}

// Verify comprueba la firma y que items.ndjson coincide con el manifest.
func (m Manifest) Verify(ndjson []byte) error {
	if m.Format != FormatVersion {
		return errors.New("versión de formato no soportada")
	}
	pub, err := base64.StdEncoding.DecodeString(m.PubKey)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return errors.New("clave pública no válida")
	}
	sig, err := base64.StdEncoding.DecodeString(m.Signature)
	if err != nil {
		return errors.New("firma no válida")
	}
	p, err := m.payload()
	if err != nil {
		return err
	}
	if !ed25519.Verify(ed25519.PublicKey(pub), p, sig) {
		return errors.New("firma incorrecta")
	}
	if HashItems(ndjson) != m.ItemsSHA256 {
		return errors.New("items.ndjson no coincide con el manifest")
	}
	return nil
}
