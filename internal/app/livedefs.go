package app

import (
	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/metadata"
	"github.com/macklus/arrgo/internal/metadata/anidb"
	"github.com/macklus/arrgo/internal/metadata/anilist"
	"github.com/macklus/arrgo/internal/metadata/animelists"
	"github.com/macklus/arrgo/internal/metadata/bookbrainz"
	"github.com/macklus/arrgo/internal/metadata/deezer"
	"github.com/macklus/arrgo/internal/metadata/discogs"
	"github.com/macklus/arrgo/internal/metadata/fanart"
	"github.com/macklus/arrgo/internal/metadata/googlebooks"
	"github.com/macklus/arrgo/internal/metadata/hardcover"
	"github.com/macklus/arrgo/internal/metadata/lastfm"
	"github.com/macklus/arrgo/internal/metadata/listenbrainz"
	"github.com/macklus/arrgo/internal/metadata/mal"
	"github.com/macklus/arrgo/internal/metadata/omdb"
	"github.com/macklus/arrgo/internal/metadata/theaudiodb"
	"github.com/macklus/arrgo/internal/metadata/trakt"
	"github.com/macklus/arrgo/internal/metadata/tvmaze"
	"github.com/macklus/arrgo/internal/metadata/wikidata"
)

// liveDefs lists the live providers in the order they are asked and shown.
var liveDefs = []liveDef{
	{Info: tvmaze.Info, Group: "Movies and series",
		search: func(c metadata.Cache, cr metadata.Creds) core.MetadataProvider { return tvmaze.New("", c, cr) }},
	{Info: omdb.Info, Group: "Movies and series",
		enrich: func(c metadata.Cache, cr metadata.Creds) core.Enricher { return omdb.New("", c, cr) }},
	{Info: trakt.Info, Group: "Movies and series"}, // import lists, wired in New
	{Info: anilist.Info, Group: "Anime",
		search: func(c metadata.Cache, cr metadata.Creds) core.MetadataProvider { return anilist.New("", c, cr) }},
	{Info: mal.Info, Group: "Anime",
		search: func(c metadata.Cache, cr metadata.Creds) core.MetadataProvider { return mal.New("", c, cr) }},
	{Info: anidb.Info, Group: "Anime",
		search: func(c metadata.Cache, cr metadata.Creds) core.MetadataProvider { return anidb.New("", c, cr) }},
	{Info: animelists.Info, Group: "Anime",
		enrich: func(c metadata.Cache, cr metadata.Creds) core.Enricher { return animelists.New("", c, cr) }},
	{Info: discogs.Info, Group: "Music",
		search: func(c metadata.Cache, cr metadata.Creds) core.MetadataProvider { return discogs.New("", c, cr) }},
	{Info: deezer.Info, Group: "Music",
		search: func(c metadata.Cache, cr metadata.Creds) core.MetadataProvider { return deezer.New("", c, cr) }},
	{Info: lastfm.Info, Group: "Music",
		enrich: func(c metadata.Cache, cr metadata.Creds) core.Enricher { return lastfm.New("", c, cr) }},
	{Info: theaudiodb.Info, Group: "Music",
		enrich: func(c metadata.Cache, cr metadata.Creds) core.Enricher { return theaudiodb.New("", c, cr) }},
	{Info: listenbrainz.Info, Group: "Music",
		enrich: func(c metadata.Cache, cr metadata.Creds) core.Enricher { return listenbrainz.New("", c, cr) }},
	{Info: googlebooks.Info, Group: "Books",
		search: func(c metadata.Cache, cr metadata.Creds) core.MetadataProvider { return googlebooks.New("", c, cr) }},
	{Info: hardcover.Info, Group: "Books",
		search: func(c metadata.Cache, cr metadata.Creds) core.MetadataProvider { return hardcover.New("", c, cr) }},
	{Info: bookbrainz.Info, Group: "Books",
		search: func(c metadata.Cache, cr metadata.Creds) core.MetadataProvider { return bookbrainz.New("", c, cr) }},
	{Info: fanart.Info, Group: "Several kinds",
		enrich: func(c metadata.Cache, cr metadata.Creds) core.Enricher { return fanart.New("", c, cr) }},
	{Info: wikidata.Info, Group: "Several kinds",
		enrich: func(c metadata.Cache, cr metadata.Creds) core.Enricher { return wikidata.New("", c, cr) }},
}
