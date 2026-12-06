// Package unpack descomprime descargas antes del import.
// Motor previsto: golift.io/xtractr (rar, 7z, zip, iso, contraseñas; Go puro).
// Aquí viven las reglas de seguridad, independientes del motor.
package unpack

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
)

var (
	ErrPathEscape = errors.New("ruta fuera del destino (zip-slip)")
	ErrSuspicious = errors.New("contenido sospechoso en la release")
	ErrTooBig     = errors.New("tamaño extraído por encima del límite")
)

// Limits protege contra bombas.
type Limits struct {
	MaxTotalBytes int64   // p. ej. 200 GB
	MaxRatio      float64 // extraído / comprimido, p. ej. 50
}

// Extractor es el motor (xtractr en la implementación real).
type Extractor interface {
	// Extract descomprime archive en dst y devuelve los ficheros creados.
	Extract(ctx context.Context, archive, dst, password string) ([]string, error)
}

// SafeJoin une dst y name y rechaza rutas que se salgan de dst.
func SafeJoin(dst, name string) (string, error) {
	p := filepath.Join(dst, name)
	rel, err := filepath.Rel(dst, p)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(name) {
		return "", ErrPathEscape
	}
	return p, nil
}

var badExt = map[string]bool{".exe": true, ".scr": true, ".bat": true, ".cmd": true, ".lnk": true, ".msi": true, ".vbs": true, ".ps1": true, ".js": true}

// Suspicious dice si un fichero de una release de medios es sospechoso.
func Suspicious(name string) bool {
	return badExt[strings.ToLower(filepath.Ext(name))]
}

// archiveExt reconoce comprimidos, incluidos los partidos (.part1.rar, .7z.001, .r00).
func IsArchive(name string) bool {
	n := strings.ToLower(name)
	for _, s := range []string{".rar", ".zip", ".7z", ".iso", ".tar", ".tgz", ".gz", ".bz2", ".7z.001", ".zip.001"} {
		if strings.HasSuffix(n, s) {
			return true
		}
	}
	return false
}

// FirstVolume dice si el fichero es el que hay que abrir en un comprimido multiparte.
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
