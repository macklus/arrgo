package app

import (
	"strings"

	"github.com/macklus/arrgo/internal/catalog/metanode"
	"github.com/macklus/arrgo/internal/catalog/providers/anilist"
	"github.com/macklus/arrgo/internal/catalog/providers/libretro"
	"github.com/macklus/arrgo/internal/catalog/providers/openlibrary"
	"github.com/macklus/arrgo/internal/catalog/providers/tvmaze"
)

// metaSource builds the metanode source of a provider from the configuration.
func (a *App) metaSource(prov string, ol *openlibrary.Client) metanode.Source {
	m := a.Cfg.Metanode
	switch prov {
	case "tvmaze": // local copies of live providers: their pages are not cached in cache.db
		return &metanode.TVmazeSource{API: tvmaze.New(liveURL("tvmaze"), nil, nil)}
	case "anilist":
		return &metanode.AniListSource{API: anilist.New(liveURL("anilist"), nil, nil)}
	case "libretro":
		return &metanode.LibretroSource{API: libretro.New(liveURL("libretro")), Log: a.Log}
	case "musicbrainz":
		return &metanode.MusicBrainzSource{DumpURL: m.MusicBrainz.DumpURL, Types: strings.Split(m.MusicBrainz.Types, ","),
			MaxItems: m.MusicBrainz.MaxItems, Log: a.Log}
	case "openlibrary":
		return &metanode.OpenLibrarySource{DumpURL: m.OpenLibrary.DumpURL, APIURL: a.Cfg.OpenLibrary.URL, RequireCover: m.OpenLibrary.RequireCover,
			MaxItems: m.OpenLibrary.MaxItems, MaxChanges: m.OpenLibrary.MaxChanges, API: ol, Log: a.Log}
	case "imdb":
		return &metanode.IMDbSource{DatasetURL: m.IMDb.DatasetURL, WikidataURL: m.IMDb.WikidataURL, MinVotes: m.IMDb.MinVotes,
			MaxItems: m.IMDb.MaxItems, Log: a.Log}
	default:
		return &metanode.TMDBSource{TMDB: a.TMDB, ExportURL: m.TMDB.ExportURL, MinPopularity: m.TMDB.MinPopularity, MaxItems: m.TMDB.MaxItems, Log: a.Log}
	}
}
