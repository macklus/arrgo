package torznab

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const jackettIndexers = `<?xml version="1.0" encoding="UTF-8"?>
<indexers>
  <indexer id="1337x" configured="true"><title>1337x</title><type>public</type></indexer>
  <indexer id="dontorrent" configured="true"><title>DonTorrent</title><type>public</type></indexer>
  <indexer id="old" configured="false"><title>Old</title></indexer>
</indexers>`

// FakeJackett answers the indexers query of a Jackett with the key "key".
func fakeJackett(t *testing.T) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2.0/indexers/all/results/torznab/api" || r.URL.Query().Get("t") != "indexers" {
			t.Errorf("unexpected %s", r.URL)
		}
		if r.URL.Query().Get("apikey") != "key" {
			io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?><error code="100" description="Invalid API Key" />`)
			return
		}
		io.WriteString(w, jackettIndexers)
	}))
}

func TestJackettIndexers(t *testing.T) {
	srv := fakeJackett(t)
	defer srv.Close()
	got, err := JackettIndexers(context.Background(), nil, srv.URL, "key")
	if err != nil || len(got) != 2 || got[0].ID != "1337x" || got[1].Title != "DonTorrent" {
		t.Fatalf("indexers %+v %v", got, err)
	}
	if _, err := JackettIndexers(context.Background(), nil, srv.URL, "bad"); err == nil || !strings.Contains(err.Error(), "Invalid API Key") {
		t.Fatalf("bad key: %v", err)
	}
}

func TestJackettAddresses(t *testing.T) {
	for in, want := range map[string]string{
		"http://jackett:9117":             "http://jackett:9117",
		"jackett:9117/":                   "http://jackett:9117",
		"http://nas/jackett/UI/Dashboard": "http://nas/jackett",
		"http://jackett:9117/api/v2.0/indexers/all/results/torznab/api?apikey=x": "http://jackett:9117",
	} {
		if got, err := JackettBase(in); err != nil || got != want {
			t.Errorf("JackettBase(%q) = %q %v, want %q", in, got, err, want)
		}
	}
	if _, err := JackettBase("ftp://x"); err == nil {
		t.Error("ftp is not Jackett")
	}
	u := JackettRSSURL("http://j:9117", "1337x", "k", []int{2000, 5000})
	if JackettIndexerOf(u) != "1337x" || !strings.Contains(u, "t=search") || !strings.Contains(u, "cat=2000%2C5000") {
		t.Fatalf("rss url %s", u)
	}
	if JackettIndexerOf(JackettTorznabURL("http://j:9117", "a b")) != "a b" || JackettIndexerOf("http://other/api") != "" {
		t.Fatal("JackettIndexerOf")
	}
}
