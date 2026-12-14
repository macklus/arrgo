package bookbrainz

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/macklus/arrgo/internal/core"
)

const (
	work   = "25a7401d-e3c6-4ff5-8026-3241d4139a06"
	other  = "11111111-2222-3333-4444-555555555555"
	early  = "fb7d0a29-e03a-4d53-81ce-25c2712d4845"
	reprnt = "2c389e5c-cf78-449e-9f9e-a5f7840b085b"
)

func fake(t *testing.T) *httptest.Server {
	routes := map[string]string{
		"/search": `{"resultCount":2,"searchResult":[
			{"bbid":"` + work + `","defaultAlias":{"language":"eng","name":"Dune","primary":true,"sortName":"Dune"},"entityType":"Work"},
			{"bbid":"` + other + `","defaultAlias":{"language":"eng","name":"Dune","primary":true,"sortName":"Dune"},"entityType":"Work"}],"totalCount":2}`,
		"/work/" + work: `{"bbid":"` + work + `","defaultAlias":{"language":"eng","name":"Dune","primary":true,"sortName":"Dune"},"disambiguation":"English title","entityType":"Work","languages":["eng"],"workType":"Novel"}`,
		"/edition": `{"bbid":"` + work + `","editions":[
			{"entity":{"authorCredits":{"authorCount":1,"names":[{"name":"Frank Herbert","authorBBID":"22d93ec7-ee1e-4034-9453-8c1103b98dc0"}]},"bbid":"` + reprnt + `","defaultAlias":{"language":"eng","name":"Dune"},"editionFormat":"Hardcover","languages":["eng"],"pages":563,"publishers":null,"releaseEventDate":"+002005-09"}},
			{"entity":{"authorCredits":{"authorCount":1,"names":[{"name":"Frank Herbert"}]},"bbid":"` + early + `","defaultAlias":{"language":"eng","name":"Dune"},"editionFormat":"Paperback","languages":["eng"],"pages":896,"publishers":[{"bbid":"2dc8afc4-d3df-427e-9955-219a3b86bcc2","name":"Ace","sortName":"Ace"}],"releaseEventDate":"+001990-09-01"}}]}`,
		"/edition/" + early + "/identifiers": `{"bbid":"` + early + `","identifiers":[{"type":"ISBN-10","value":"0441172717"},{"type":"ISBN-13","value":"978-0441172719"}]}`,
		"/series":                            `{"bbid":"` + work + `","series":[{"entity":{"bbid":"6ee91541-97f0-4515-a167-ee69876e21ab","defaultAlias":{"language":"eng","name":"Dune Chronicles"},"seriesOrderingType":"Automatic","seriesType":"Work"},"relationship":[{"relationshipType":"Work Series","relationshipTypeID":71}]}]}`,
		"/work/" + work + "/aliases":         `{"aliases":[{"language":"eng","name":"Dune","primary":true},{"language":"spa","name":"Duna","primary":false}],"bbid":"` + work + `"}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := routes[r.URL.Path]
		switch {
		case r.URL.Path == "/edition" && r.URL.Query().Get("work") == other:
			body = `{"bbid":"` + other + `","editions":[{"entity":{"authorCredits":{"names":[{"name":"Someone Else"}]},"bbid":"x","releaseEventDate":"+002010"}}]}`
		case r.URL.Path == "/search" && (r.URL.Query().Get("q") != "Dune" || r.URL.Query().Get("type") != "work"):
			body = `{"resultCount":0,"searchResult":[]}`
		case !ok:
			w.WriteHeader(http.StatusNotFound)
			return
		}
		io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestLookup(t *testing.T) {
	c := New(fake(t).URL, nil, nil)
	c.G.Interval = 0
	res, err := c.Lookup(context.Background(), core.Query{Kind: core.KindBook, Text: "Frank Herbert - Dune"})
	if err != nil || len(res) != 1 {
		t.Fatalf("lookup %+v %v", res, err)
	}
	e := res[0]
	if e.Title != "Dune" || e.Year != 1990 || e.Extra["author"] != "Frank Herbert" || e.IDs["bookbrainz"] != work ||
		e.Extra["language"] != "en" || e.Extra["pages"] != "896" || e.Extra["publisher"] != "Ace" {
		t.Fatalf("entity %+v", e)
	}
}

func TestGet(t *testing.T) {
	c := New(fake(t).URL, nil, nil)
	c.G.Interval = 0
	e, err := c.Get(context.Background(), core.KindBook, work)
	if err != nil {
		t.Fatal(err)
	}
	if e.Title != "Dune" || e.Year != 1990 || e.Extra["author"] != "Frank Herbert" || e.IDs["isbn"] != "9780441172719" ||
		e.Extra["series"] != "Dune Chronicles" || e.Extra["alt_titles"] != "Duna" || e.Extra["language"] != "en" {
		t.Fatalf("get %+v", e)
	}
	if _, err := c.Get(context.Background(), core.KindBook, other); err == nil {
		t.Fatal("missing work: want error")
	}
}
