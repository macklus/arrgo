package app

import (
	"archive/zip"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/macklus/arrgo/internal/media/platform"
)

// maxVerifySize skips hashing files bigger than this (Blu-ray images): reading them would
// hold the import for minutes.
const maxVerifySize = 16 << 30

// verifyGame reports whether a game download is a known No-Intro / Redump dump: every disc
// or cartridge file in it (inside a single-file .zip too) has a hash listed in the retro
// games catalog. Installers and other files are not judged; a download with no such file is
// not verified.
func (a *App) verifyGame(slug string, files []string) bool {
	db := a.MetaDBs["libretro"]
	if db == nil || slug == "pc" || slug == "mac" || slug == "linux" {
		return false // installers are never dumps
	}
	ctx := context.Background()
	checked := 0
	for _, f := range files {
		ext := strings.ToLower(filepath.Ext(f))
		_, own := platform.ByExt(f)
		if ext == ".cue" || ext == ".gdi" || ext == ".m3u" || !own && !platform.ImageExts[ext] && ext != ".zip" {
			continue
		}
		sha, crc, size, err := hashGameFile(f)
		if err != nil {
			return false
		}
		if sha == "" {
			continue // a .zip that is not a single ROM
		}
		id, err := db.ByHash(ctx, sha, crc, size)
		if err != nil || id == "" || slug != "" && !strings.HasPrefix(id, slug+":") {
			return false
		}
		checked++
	}
	return checked > 0
}

// hashGameFile returns the SHA-1, CRC32 and size of a file, or of the only file inside a
// .zip (how ROM sets are kept). Files over maxVerifySize fail.
func hashGameFile(path string) (sha, crc string, size int64, err error) {
	var r io.Reader
	if strings.EqualFold(filepath.Ext(path), ".zip") {
		zr, err := zip.OpenReader(path)
		if err != nil {
			return "", "", 0, err
		}
		defer zr.Close()
		if len(zr.File) != 1 {
			return "", "", 0, nil
		}
		rc, err := zr.File[0].Open()
		if err != nil {
			return "", "", 0, err
		}
		defer rc.Close()
		r, size = rc, int64(zr.File[0].UncompressedSize64)
	} else {
		f, err := os.Open(path)
		if err != nil {
			return "", "", 0, err
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil {
			return "", "", 0, err
		}
		r, size = f, st.Size()
	}
	if size > maxVerifySize {
		return "", "", 0, fmt.Errorf("%s: too big to verify", filepath.Base(path))
	}
	h, c := sha1.New(), crc32.NewIEEE()
	if _, err := io.Copy(io.MultiWriter(h, c), r); err != nil {
		return "", "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), fmt.Sprintf("%08x", c.Sum32()), size, nil
}
