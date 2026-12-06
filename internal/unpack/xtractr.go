package unpack

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golift.io/xtractr"
)

// Xtractr extracts archives with golift.io/xtractr (rar, 7z, zip, iso, tar...; pure Go)
// into a temporary folder per job.
type Xtractr struct {
	TmpDir    string // /data/.tmp/unpack
	Limits    Limits
	Passwords func() []string // tried in order for encrypted RAR/7z
}

// Unpack extracts the archives of a job and returns the files created plus a cleanup that
// removes them. Paths escaping the destination and archive bombs are refused.
func (x *Xtractr) Unpack(ctx context.Context, jobID int64, archives []string) ([]string, func(), error) {
	dst := filepath.Join(x.TmpDir, strconv.FormatInt(jobID, 10))
	_ = os.RemoveAll(dst)
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return nil, nil, fmt.Errorf("create %s: %w", dst, err)
	}
	cleanup := func() { _ = os.RemoveAll(dst) }
	var pw []string
	if x.Passwords != nil {
		pw = x.Passwords()
	}
	for i, a := range archives {
		if ctx.Err() != nil {
			return nil, cleanup, ctx.Err()
		}
		out := filepath.Join(dst, strconv.Itoa(i))
		xf := &xtractr.XFile{FilePath: a, OutputDir: out, Passwords: pw, MaxRatio: x.Limits.MaxRatio}
		if x.Limits.MaxTotalBytes > 0 {
			xf.MaxBytes = uint64(x.Limits.MaxTotalBytes)
		}
		if _, _, _, err := xtractr.ExtractFile(xf); err != nil {
			if strings.Contains(err.Error(), "ratio") || strings.Contains(err.Error(), "limit") {
				return nil, cleanup, fmt.Errorf("%w: %v", ErrTooBig, err)
			}
			return nil, cleanup, fmt.Errorf("unpack %s: %w", filepath.Base(a), err)
		}
	}
	var files []string
	var total int64
	err := filepath.WalkDir(dst, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dst, p)
		if _, err := SafeJoin(dst, rel); err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("%w: symlink %s", ErrPathEscape, rel)
		}
		if d.IsDir() {
			return nil
		}
		if Suspicious(p) {
			return fmt.Errorf("%w: %s", ErrSuspicious, d.Name())
		}
		if info, err := d.Info(); err == nil {
			total += info.Size()
		}
		files = append(files, p)
		return nil
	})
	if err != nil {
		return nil, cleanup, err
	}
	if x.Limits.MaxTotalBytes > 0 && total > x.Limits.MaxTotalBytes {
		return nil, cleanup, ErrTooBig
	}
	return files, cleanup, nil
}
