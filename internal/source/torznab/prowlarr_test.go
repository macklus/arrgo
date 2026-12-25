package torznab

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProwlarrBase(t *testing.T) {
	for in, want := range map[string]string{
		"prowlarr:9696":                            "http://prowlarr:9696",
		"http://prowlarr:9696/":                    "http://prowlarr:9696",
		"http://prowlarr:9696/indexers":            "http://prowlarr:9696",
		"http://host/prowlarr/12/api?apikey=x":     "http://host/prowlarr",
		"https://host:9696/api/v1/indexer":         "https://host:9696",
		"http://prowlarr:9696/3/download?link=abc": "http://prowlarr:9696",
	} {
		if got, err := ProwlarrBase(in); err != nil || got != want {
			t.Errorf("ProwlarrBase(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := ProwlarrBase("ftp://x"); err == nil {
		t.Error("ftp accepted")
	}
}

func TestProwlarrIndexerOf(t *testing.T) {
	base := "http://prowlarr:9696"
	for addr, want := range map[string]int{
		base + "/7/api":                   7,
		base + "/7/api?t=search&apikey=k": 7,
		base + "/api/v1/indexer":          0,
		"http://jackett:9117/api/v2.0/indexers/1337x/results/torznab/": 0,
		"http://other:9696/7/api":                                      0,
	} {
		if got := ProwlarrIndexerOf(base, addr); got != want {
			t.Errorf("ProwlarrIndexerOf(%q) = %d, want %d", addr, got, want)
		}
	}
}

func TestProwlarrIndexers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "k" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Write([]byte(`[{"id":2,"name":"zeta","enable":false,"protocol":"usenet"},{"id":1,"name":"Alpha","enable":true,"protocol":"torrent"},{"id":0,"name":"bad"}]`))
	}))
	defer srv.Close()
	list, err := ProwlarrIndexers(context.Background(), nil, srv.URL, "k")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Name != "Alpha" || !list[0].Enabled || list[0].Usenet || !list[1].Usenet || list[1].Enabled {
		t.Fatalf("indexers %+v", list)
	}
	if _, err := ProwlarrIndexers(context.Background(), nil, srv.URL, "wrong"); err == nil {
		t.Fatal("wrong key accepted")
	}
}
