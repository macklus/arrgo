package pack

import (
	"archive/tar"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/klauspost/compress/zstd"
)

// MaxPackBytes bounds the uncompressed size read from a pack.
const MaxPackBytes = 512 << 20

// Write builds <name>.tar.zst with manifest.json and items.ndjson. The manifest is filled
// (count, hash, time) and signed with priv.
func Write(w io.Writer, m *Manifest, ndjson []byte, priv ed25519.PrivateKey) error {
	m.Format = FormatVersion
	m.ItemsSHA256 = HashItems(ndjson)
	if m.CreatedAt.IsZero() {
		m.CreatedAt = time.Now().UTC()
	}
	if err := m.Sign(priv); err != nil {
		return err
	}
	mb, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	zw, err := zstd.NewWriter(w)
	if err != nil {
		return err
	}
	tw := tar.NewWriter(zw)
	for _, f := range []struct {
		name string
		data []byte
	}{{"manifest.json", mb}, {"items.ndjson", ndjson}} {
		if err := tw.WriteHeader(&tar.Header{Name: f.name, Mode: 0o644, Size: int64(len(f.data)), ModTime: m.CreatedAt}); err != nil {
			return err
		}
		if _, err := tw.Write(f.data); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return zw.Close()
}

// Read opens a pack and checks its signature and items hash. It does not decide trust.
func Read(r io.Reader) (Manifest, []byte, error) {
	var m Manifest
	zr, err := zstd.NewReader(r)
	if err != nil {
		return m, nil, fmt.Errorf("pack: %w", err)
	}
	defer zr.Close()
	tr := tar.NewReader(io.LimitReader(zr, MaxPackBytes))
	var manifest, items []byte
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return m, nil, fmt.Errorf("pack: %w", err)
		}
		b, err := io.ReadAll(io.LimitReader(tr, MaxPackBytes))
		if err != nil {
			return m, nil, err
		}
		switch filepath.Base(h.Name) {
		case "manifest.json":
			manifest = b
		case "items.ndjson":
			items = b
		}
	}
	if manifest == nil || items == nil {
		return m, nil, errors.New("pack: manifest.json or items.ndjson missing")
	}
	if err := json.Unmarshal(manifest, &m); err != nil {
		return m, nil, fmt.Errorf("pack manifest: %w", err)
	}
	if err := m.Verify(items); err != nil {
		return m, nil, fmt.Errorf("pack: %w", err)
	}
	return m, items, nil
}

// ReadFile reads a pack file.
func ReadFile(path string) (Manifest, []byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return Manifest{}, nil, err
	}
	defer f.Close()
	return Read(f)
}

// Fingerprint is a short, human-comparable form of a public key (first 16 hex chars of its sha256).
func Fingerprint(pubKeyB64 string) string {
	raw, _ := base64.StdEncoding.DecodeString(pubKeyB64)
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:8])
}

// LoadOrCreateKey reads the instance's signing key from path, creating it the first time.
func LoadOrCreateKey(path string) (ed25519.PrivateKey, error) {
	if b, err := os.ReadFile(path); err == nil {
		seed, err := base64.StdEncoding.DecodeString(string(bytes.TrimSpace(b)))
		if err != nil || len(seed) != ed25519.SeedSize {
			return nil, fmt.Errorf("signing key %s is damaged", path)
		}
		return ed25519.NewKeyFromSeed(seed), nil
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, []byte(base64.StdEncoding.EncodeToString(priv.Seed())+"\n"), 0o600); err != nil {
		return nil, err
	}
	return priv, nil
}

// PublicKey returns the base64 public key of priv.
func PublicKey(priv ed25519.PrivateKey) string {
	return base64.StdEncoding.EncodeToString(priv.Public().(ed25519.PublicKey))
}
