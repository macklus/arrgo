// Package nfo writes Kodi .nfo files (movie.nfo, tvshow.nfo and one per episode) with the
// provider ids, so Kodi matches items without guessing. Off by default.
package nfo

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"strconv"

	"github.com/macklus/arrgo/internal/core"
)

type uniqueID struct {
	Type    string `xml:"type,attr"`
	Default bool   `xml:"default,attr,omitempty"`
	Value   string `xml:",chardata"`
}

type doc struct {
	XMLName  xml.Name
	Title    string     `xml:"title"`
	Show     string     `xml:"showtitle,omitempty"`
	Year     int        `xml:"year,omitempty"`
	Season   string     `xml:"season,omitempty"`
	Episode  string     `xml:"episode,omitempty"`
	Aired    string     `xml:"aired,omitempty"`
	Plot     string     `xml:"plot,omitempty"`
	Runtime  string     `xml:"runtime,omitempty"`
	UniqueID []uniqueID `xml:"uniqueid"`
}

func ids(m map[string]string) []uniqueID {
	var out []uniqueID
	for _, k := range []string{"tmdb", "imdb", "tvdb"} {
		if v := m[k]; v != "" {
			out = append(out, uniqueID{Type: k, Default: len(out) == 0, Value: v})
		}
	}
	return out
}

func write(path string, d doc) error {
	b, err := xml.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append([]byte(xml.Header), b...), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Movie writes movie.nfo in the movie's folder.
func Movie(folder string, e core.Entity) error {
	return write(filepath.Join(folder, "movie.nfo"), doc{XMLName: xml.Name{Local: "movie"}, Title: e.Title, Year: e.Year,
		Plot: e.Overview, Runtime: e.Extra["runtime"], UniqueID: ids(e.IDs)})
}

// Show writes tvshow.nfo in the series folder.
func Show(folder string, s core.Entity) error {
	return write(filepath.Join(folder, "tvshow.nfo"), doc{XMLName: xml.Name{Local: "tvshow"}, Title: s.Title, Year: s.Year,
		Plot: s.Overview, UniqueID: ids(s.IDs)})
}

// Episode writes <video file without extension>.nfo next to the episode file.
func Episode(videoPath string, s, ep core.Entity) error {
	base := videoPath[:len(videoPath)-len(filepath.Ext(videoPath))]
	return write(base+".nfo", doc{XMLName: xml.Name{Local: "episodedetails"}, Title: ep.Title, Show: s.Title,
		Season: strconv.Itoa(ep.Season), Episode: strconv.Itoa(ep.Episode), Aired: ep.Extra["air_date"], Plot: ep.Overview})
}
