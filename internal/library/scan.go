// Package library escanea las carpetas raíz y calcula qué hay, qué falta y qué cambió.
// El escaneo nunca modifica ficheros.
package library

import (
	"context"
	"io/fs"
	"path/filepath"
	"strings"
	"syscall"
)

// FileStat es lo que guarda library_files para el diff incremental.
type FileStat struct {
	RelPath string
	Size    int64
	MTime   int64
	Inode   uint64
}

var mediaExt = map[string]bool{
	".mkv": true, ".mp4": true, ".avi": true, ".m4v": true, ".ts": true,
	".flac": true, ".mp3": true, ".m4a": true, ".ogg": true, ".opus": true,
	".epub": true, ".mobi": true, ".azw3": true, ".pdf": true, ".m4b": true,
}

// IsMedia dice si el fichero cuenta para la biblioteca.
func IsMedia(name string) bool { return mediaExt[strings.ToLower(filepath.Ext(name))] }

// Walk recorre root y devuelve los ficheros de medios (solo stat).
func Walk(ctx context.Context, root string) ([]FileStat, error) {
	var out []FileStat
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // carpeta ilegible: se ignora y se sigue
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") && p != root {
				return filepath.SkipDir // .recycle, .tmp...
			}
			return nil
		}
		if !IsMedia(d.Name()) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		fsInfo := FileStat{RelPath: rel, Size: info.Size(), MTime: info.ModTime().Unix()}
		if st, ok := info.Sys().(*syscall.Stat_t); ok {
			fsInfo.Inode = st.Ino
		}
		out = append(out, fsInfo)
		return nil
	})
	return out, err
}

// Diff compara lo que hay en disco con lo guardado.
type Diff struct {
	Added, Changed, Removed []FileStat
	Unchanged               int
}

// Compare calcula el diff por ruta relativa (tamaño o mtime distinto = cambiado).
func Compare(disk, stored []FileStat) Diff {
	old := make(map[string]FileStat, len(stored))
	for _, f := range stored {
		old[f.RelPath] = f
	}
	var d Diff
	for _, f := range disk {
		o, ok := old[f.RelPath]
		switch {
		case !ok:
			d.Added = append(d.Added, f)
		case o.Size != f.Size || o.MTime != f.MTime:
			d.Changed = append(d.Changed, f)
		default:
			d.Unchanged++
		}
		delete(old, f.RelPath)
	}
	for _, f := range old {
		d.Removed = append(d.Removed, f)
	}
	return d
}
