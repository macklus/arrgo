package registry

import (
	"github.com/macklus/arrgo/internal/download"
	"github.com/macklus/arrgo/internal/download/direct"
	"github.com/macklus/arrgo/internal/download/qbit"
	tgdownload "github.com/macklus/arrgo/internal/download/telegram"
	"github.com/macklus/arrgo/internal/download/usenet"
	ytdownload "github.com/macklus/arrgo/internal/download/youtube"
	"github.com/macklus/arrgo/internal/source"
	"github.com/macklus/arrgo/internal/source/library"
	"github.com/macklus/arrgo/internal/source/rss"
	"github.com/macklus/arrgo/internal/source/site"
	tgsource "github.com/macklus/arrgo/internal/source/telegram"
	"github.com/macklus/arrgo/internal/source/torznab"
	ytsource "github.com/macklus/arrgo/internal/source/youtube"
)

// The plugins arrgo knows. Each one lives in its own folder and declares its Type (name,
// label, settings and constructor): adding a source or a download module is that folder plus
// one line here.
var (
	// Sources are the content providers indexed into index.db.
	Sources = []source.Type{
		torznab.Torznab,
		torznab.Newznab,
		rss.Type,
		tgsource.Type,
		site.Type,
		library.Type,
		ytsource.Type,
	}
	// Downloads are the download modules. The router picks the first that handles a
	// reference, configured ones (by priority) before the built-in ones.
	Downloads = []download.Type{
		qbit.Type,
		usenet.SABnzbdType,
		usenet.NZBGetType,
		direct.Type,
		tgdownload.Type,
		ytdownload.Type,
	}
)
