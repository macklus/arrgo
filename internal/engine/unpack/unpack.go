// Package unpack extracts downloads before the import.
// Engine: golift.io/xtractr (rar, 7z, zip, iso, passwords; pure Go).
// The safety rules live here, independent of the engine.
package unpack

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
)

var (
	ErrPathEscape = errors.New("path outside the destination (zip-slip)")
	ErrSuspicious = errors.New("suspicious content in the release")
	ErrTooBig     = errors.New("extracted size above the limit")
)

// Limits protect against archive bombs.
type Limits struct {
	MaxTotalBytes int64   // e.g. 200 GB
	MaxRatio      float64 // extracted / compressed, e.g. 50
}

// Extractor is the engine (xtractr in the real implementation).
type Extractor interface {
	// Extract unpacks archive into dst and returns the files created.
	Extract(ctx context.Context, archive, dst, password string) ([]string, error)
}

// SafeJoin joins dst and name and rejects paths that escape dst.
func SafeJoin(dst, name string) (string, error) {
	p := filepath.Join(dst, name)
	rel, err := filepath.Rel(dst, p)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(name) {
		return "", ErrPathEscape
	}
	return p, nil
}

var badExt = map[string]bool{".exe": true, ".scr": true, ".bat": true, ".cmd": true, ".lnk": true, ".msi": true, ".vbs": true, ".ps1": true, ".js": true}

// Suspicious reports whether a file inside a media release is suspicious.
func Suspicious(name string) bool {
	return badExt[strings.ToLower(filepath.Ext(name))]
}

// IsArchive recognises archives, split ones included (.part1.rar, .7z.001, .r00).
func IsArchive(name string) bool {
	n := strings.ToLower(name)
	for _, s := range []string{".rar", ".zip", ".7z", ".iso", ".tar", ".tgz", ".gz", ".bz2", ".7z.001", ".zip.001"} {
		if strings.HasSuffix(n, s) {
			return true
		}
	}
	return false
}

// FirstVolume reports whether the file is the one to open in a multi-volume archive.
func FirstVolume(name string) bool {
	n := strings.ToLower(name)
	switch {
	case strings.Contains(n, ".part") && strings.HasSuffix(n, ".rar"):
		return strings.HasSuffix(n, ".part1.rar") || strings.HasSuffix(n, ".part01.rar") || strings.HasSuffix(n, ".part001.rar")
	case strings.HasSuffix(n, ".001"):
		return true
	default:
		return IsArchive(n)
	}
}
