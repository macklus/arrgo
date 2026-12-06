// Package quality implementa los perfiles de calidad: lista ordenada + min, max y cutoff.
//
// Regla de upgrade: solo si la calidad candidata es estrictamente mayor que la actual,
// está dentro de [min, max] y la actual no ha llegado al cutoff.
package quality

import (
	"errors"
	"fmt"
)

// Escalas por defecto, de menor a mayor.
var (
	VideoScale = []string{"SDTV", "DVD", "WEBRip-720p", "WEBDL-720p", "Bluray-720p",
		"WEBRip-1080p", "WEBDL-1080p", "Bluray-1080p", "Remux-1080p",
		"WEBRip-2160p", "WEBDL-2160p", "Bluray-2160p", "Remux-2160p"}
	MusicScale = []string{"MP3-192", "MP3-320", "FLAC", "FLAC-24bit"}
	BookScale  = []string{"pdf", "mobi", "azw3", "epub"}
)

// Profile es un perfil de calidad.
type Profile struct {
	Name      string   `yaml:"name" json:"name"`
	Qualities []string `yaml:"qualities" json:"qualities"` // menor → mayor
	Min       string   `yaml:"min" json:"min"`
	Max       string   `yaml:"max" json:"max"`
	Cutoff    string   `yaml:"cutoff" json:"cutoff"` // vacío = Max
	Upgrades  bool     `yaml:"upgrades" json:"upgrades"`
}

// rank devuelve la posición de q en el perfil, o -1.
func (p Profile) rank(q string) int {
	for i, v := range p.Qualities {
		if v == q {
			return i
		}
	}
	return -1
}

func (p Profile) bounds() (lo, hi, cut int) {
	lo, hi = 0, len(p.Qualities)-1
	if p.Min != "" {
		lo = p.rank(p.Min)
	}
	if p.Max != "" {
		hi = p.rank(p.Max)
	}
	cut = hi
	if p.Cutoff != "" {
		cut = p.rank(p.Cutoff)
	}
	return
}

// Validate comprueba que min ≤ cutoff ≤ max y que existen en la lista.
func (p Profile) Validate() error {
	if len(p.Qualities) == 0 {
		return errors.New("perfil sin calidades")
	}
	for _, q := range []string{p.Min, p.Max, p.Cutoff} {
		if q != "" && p.rank(q) < 0 {
			return fmt.Errorf("calidad %q no está en la lista del perfil", q)
		}
	}
	lo, hi, cut := p.bounds()
	if lo > hi {
		return errors.New("min es mayor que max")
	}
	if cut < lo || cut > hi {
		return errors.New("cutoff fuera de [min, max]")
	}
	return nil
}

// Allowed dice si una calidad está dentro de [min, max].
func (p Profile) Allowed(q string) bool {
	r := p.rank(q)
	if r < 0 {
		return false
	}
	lo, hi, _ := p.bounds()
	return r >= lo && r <= hi
}

// CutoffMet dice si la calidad actual ya llegó al cutoff (no se buscan más upgrades).
func (p Profile) CutoffMet(have string) bool {
	r := p.rank(have)
	_, _, cut := p.bounds()
	return r >= cut
}

// Accept decide si descargar cand teniendo have ("" = no hay fichero).
// proper indica PROPER/REPACK de la misma calidad.
func (p Profile) Accept(have, cand string, proper bool) (bool, string) {
	if !p.Allowed(cand) {
		return false, "calidad fuera de [min, max]"
	}
	if have == "" {
		return true, "no hay fichero"
	}
	if !p.Upgrades {
		return false, "upgrades desactivados"
	}
	if p.CutoffMet(have) {
		if proper && cand == have {
			return true, "proper de la misma calidad"
		}
		return false, "cutoff alcanzado"
	}
	rh, rc := p.rank(have), p.rank(cand)
	switch {
	case rc > rh:
		return true, "upgrade"
	case rc == rh && proper:
		return true, "proper de la misma calidad"
	default:
		return false, "no es mejor que la actual"
	}
}
