package metanode

import (
	"archive/tar"
	"bufio"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/ulikunitz/xz"

	"github.com/macklus/arrgo/internal/catalog/metadb"
	"github.com/macklus/arrgo/internal/catalog/providers/musicbrainz"
	"github.com/macklus/arrgo/internal/core"
)

// DefaultMusicBrainzDumps is where MetaBrainz publishes the JSON dumps (twice a week).
const DefaultMusicBrainzDumps = "https://data.metabrainz.org/pub/musicbrainz/data/json-dumps"

// MusicBrainzSource mirrors MusicBrainz release groups (albums) from the JSON dumps. A new
// dump is imported when LATEST changes; release groups gone from it are removed.
type MusicBrainzSource struct {
	DumpURL  string   // json-dumps base ("" = MetaBrainz)
	Types    []string // primary types kept (Album, EP, Single...); empty = all
	MaxItems int      // most voted release groups kept (0 = no limit)
	Client   *http.Client
	Log      *slog.Logger
}

func (s *MusicBrainzSource) Provider() string        { return "musicbrainz" }
func (s *MusicBrainzSource) Kinds() []core.MediaKind { return []core.MediaKind{core.KindMusic} }

func (s *MusicBrainzSource) base() string {
	if s.DumpURL == "" {
		return DefaultMusicBrainzDumps
	}
	return strings.TrimRight(s.DumpURL, "/")
}

// Sync imports the latest dump when it is newer than the one imported.
func (s *MusicBrainzSource) Sync(ctx context.Context, db *metadb.DB, now time.Time) error {
	resp, err := open(ctx, s.Client, s.base()+"/LATEST")
	if err != nil {
		return err
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 256))
	resp.Body.Close()
	if err != nil {
		return err
	}
	latest := strings.TrimSpace(string(b))
	if latest == "" || strings.ContainsAny(latest, "/ ") {
		return errors.New("musicbrainz: bad LATEST")
	}
	if latest == db.State(ctx, "dump") {
		return nil
	}
	stage(ctx, 1, 1, "release-group.tar.xz")
	resp, err = open(ctx, s.Client, s.base()+"/"+latest+"/release-group.tar.xz")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	xr, err := xz.NewReader(bufio.NewReaderSize(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	tr := tar.NewReader(xr)
	types := map[string]bool{}
	for _, t := range s.Types {
		if t = strings.ToLower(strings.TrimSpace(t)); t != "" {
			types[t] = true
		}
	}
	bt := newBatcher(db, now)
	top := &topN{n: s.MaxItems}
	found := false
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if path.Base(hdr.Name) != "release-group" || hdr.Typeflag != tar.TypeReg {
			continue
		}
		found = true
		sc := bufio.NewScanner(tr)
		sc.Buffer(make([]byte, 1<<20), 64<<20)
		for sc.Scan() {
			e, typ, votes, err := musicbrainz.DumpReleaseGroup(sc.Bytes())
			if err != nil {
				continue
			}
			if len(types) > 0 && !types[strings.ToLower(typ)] {
				continue
			}
			r := metadb.Record{Kind: core.KindMusic, ID: e.IDs["mbid"], Popularity: float64(votes), Entity: &e}
			if s.MaxItems > 0 {
				top.add(r)
				continue
			}
			if err := bt.add(ctx, r); err != nil {
				return err
			}
		}
		if err := sc.Err(); err != nil {
			return err
		}
		break // the only file needed: the rest of the archive is not read
	}
	if !found {
		return errors.New("musicbrainz: the dump has no mbdump/release-group")
	}
	for _, r := range top.recs {
		if err := bt.add(ctx, r); err != nil {
			return err
		}
	}
	finishing(ctx, StepSaving)
	if err := bt.flush(ctx); err != nil {
		return err
	}
	finishing(ctx, StepSweeping)
	removed, err := db.Sweep(ctx, s.Kinds(), now)
	if err != nil {
		return err
	}
	if s.Log != nil {
		s.Log.Info("musicbrainz dump imported", "dump", latest, "release_groups", bt.n, "removed", removed)
	}
	return db.SetState(ctx, "dump", latest)
}
