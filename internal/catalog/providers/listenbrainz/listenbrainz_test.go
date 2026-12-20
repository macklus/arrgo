package listenbrainz

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/macklus/arrgo/internal/core"
)

func fake(t *testing.T, calls *int) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*calls++
		if r.Method != http.MethodPost || r.URL.Path != "/1/popularity/release-group" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		var in struct {
			MBIDs []string `json:"release_group_mbids"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || len(in.MBIDs) != 1 {
			t.Errorf("body %v %v", in, err)
		}
		switch in.MBIDs[0] {
		case "b1392450-e666-3926-a536-22c65f834433":
			io.WriteString(w, `[{"release_group_mbid":"b1392450-e666-3926-a536-22c65f834433","total_listen_count":1523311,"total_user_count":48210}]`)
		default:
			io.WriteString(w, `[{"release_group_mbid":"`+in.MBIDs[0]+`","total_listen_count":null,"total_user_count":null}]`)
		}
	}))
}

func TestEnrich(t *testing.T) {
	var calls int
	srv := fake(t, &calls)
	defer srv.Close()
	c := New(srv.URL, nil, nil)
	c.G.Interval = 0
	e := &core.Entity{Kind: core.KindMusic, IDs: map[string]string{"mbid": "b1392450-e666-3926-a536-22c65f834433"}, Extra: map[string]string{"listeners": "7"}}
	if err := c.Enrich(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	if e.Extra["popularity"] != "1523311" || e.Extra["listeners"] != "7" {
		t.Fatalf("entity %+v", e)
	}
	e = &core.Entity{Kind: core.KindMusic, IDs: map[string]string{"mbid": "unknown"}}
	if err := c.Enrich(context.Background(), e); err != nil || len(e.Extra) != 0 {
		t.Fatalf("no data %+v %v", e, err)
	}
	if err := c.Enrich(context.Background(), &core.Entity{Kind: core.KindMusic, Title: "x", Extra: map[string]string{"artist": "y"}}); err != nil || calls != 2 {
		t.Fatalf("skip %v calls %d", err, calls)
	}
}
