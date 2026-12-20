package app

import (
	"github.com/macklus/arrgo/internal/catalog"
	"github.com/macklus/arrgo/internal/catalog/providers/anilist"
	"github.com/macklus/arrgo/internal/catalog/providers/animelists"
	"github.com/macklus/arrgo/internal/catalog/providers/bookbrainz"
	"github.com/macklus/arrgo/internal/catalog/providers/deezer"
	"github.com/macklus/arrgo/internal/catalog/providers/listenbrainz"
	"github.com/macklus/arrgo/internal/catalog/providers/steam"
	"github.com/macklus/arrgo/internal/catalog/providers/tvmaze"
	"github.com/macklus/arrgo/internal/catalog/providers/wikidata"
	"github.com/macklus/arrgo/internal/core"
)

// liveDefs lists the live providers in the order they are asked and shown. All need no
// key, so they are connected from the first start (an admin can disconnect them).
//
// Written but not offered for now (their packages stay under internal/catalog): OMDb,
// Trakt (import lists), MyAnimeList, AniDB, Discogs, Last.fm, TheAudioDB, Google Books,
// Hardcover and Fanart.tv.
var liveDefs = []liveDef{
	{Info: tvmaze.Info, Group: "Movies and series",
		search: func(c catalog.Cache, cr catalog.Creds) core.MetadataProvider {
			return tvmaze.New(liveURL("tvmaze"), c, cr)
		}},
	{Info: anilist.Info, Group: "Anime",
		search: func(c catalog.Cache, cr catalog.Creds) core.MetadataProvider {
			return anilist.New(liveURL("anilist"), c, cr)
		}},
	{Info: animelists.Info, Group: "Anime",
		enrich: func(c catalog.Cache, cr catalog.Creds) core.Enricher {
			return animelists.New(liveURL("animelists"), c, cr)
		}},
	{Info: deezer.Info, Group: "Music",
		search: func(c catalog.Cache, cr catalog.Creds) core.MetadataProvider {
			return deezer.New(liveURL("deezer"), c, cr)
		}},
	{Info: listenbrainz.Info, Group: "Music",
		enrich: func(c catalog.Cache, cr catalog.Creds) core.Enricher {
			return listenbrainz.New(liveURL("listenbrainz"), c, cr)
		}},
	{Info: bookbrainz.Info, Group: "Books",
		search: func(c catalog.Cache, cr catalog.Creds) core.MetadataProvider {
			return bookbrainz.New(liveURL("bookbrainz"), c, cr)
		}},
	{Info: steam.Info, Group: "Games",
		search: func(c catalog.Cache, cr catalog.Creds) core.MetadataProvider {
			return steam.New(liveURL("steam"), c, cr)
		}},
	{Info: wikidata.GamesInfo, Group: "Games",
		search: func(c catalog.Cache, cr catalog.Creds) core.MetadataProvider {
			return wikidata.NewGames(liveURL("wikidata-games"), c, cr)
		}},
	{Info: wikidata.Info, Group: "Several kinds",
		enrich: func(c catalog.Cache, cr catalog.Creds) core.Enricher {
			return wikidata.New(liveURL("wikidata"), c, cr)
		}},
}

// liveBaseURL overrides providers' API base URLs (tests point them at fakes).
var liveBaseURL = map[string]string{}

func liveURL(prov string) string { return liveBaseURL[prov] }
