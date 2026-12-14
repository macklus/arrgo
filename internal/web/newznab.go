package web

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"strings"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/download"
	"github.com/macklus/arrgo/internal/store"
)

// newznab serves arrgo's own index as a Newznab/Torznab API at /api/v1/newznab/api, so other
// tools can use arrgo as an indexer. Telegram items are left out: only this instance can
// download them.
func (s *Server) newznab(c *echo.Context) error {
	t := c.QueryParam("t")
	if t == "caps" {
		return c.XMLBlob(http.StatusOK, []byte(`<?xml version="1.0" encoding="UTF-8"?>
<caps><server title="arrgo"/><limits max="100" default="50"/>
<searching><search available="yes" supportedParams="q"/><tv-search available="yes" supportedParams="q"/><movie-search available="yes" supportedParams="q"/><music-search available="yes" supportedParams="q"/><book-search available="yes" supportedParams="q"/></searching>
<categories><category id="2000" name="Movies"/><category id="5000" name="TV"/><category id="3000" name="Audio"/><category id="7000" name="Books"/><category id="1000" name="Console"/><category id="4000" name="PC"/></categories></caps>`))
	}
	if t != "search" && t != "movie" && t != "tvsearch" && t != "music" && t != "book" {
		return c.XMLBlob(http.StatusOK, []byte(`<error code="202" description="No such function"/>`))
	}
	ctx := c.Request().Context()
	var items []store.IndexedItem
	var err error
	if q := strings.TrimSpace(c.QueryParam("q")); q != "" {
		items, err = s.B.Index.Search(ctx, q, 100)
	} else {
		items, err = s.B.Index.Recent(ctx, 0, 100)
	}
	if err != nil {
		return err
	}
	type attr struct {
		Name  string `xml:"name,attr"`
		Value string `xml:"value,attr"`
	}
	type enclosure struct {
		URL    string `xml:"url,attr"`
		Length int64  `xml:"length,attr"`
		Type   string `xml:"type,attr"`
	}
	type item struct {
		Title     string    `xml:"title"`
		GUID      string    `xml:"guid"`
		Link      string    `xml:"link"`
		PubDate   string    `xml:"pubDate,omitempty"`
		Size      int64     `xml:"size"`
		Enclosure enclosure `xml:"enclosure"`
		Attrs     []attr    `xml:"torznab:attr"`
	}
	cats := map[string]string{"movie": "2000", "tv": "5000", "music": "3000", "book": "7000"}
	var out []item
	for _, it := range items {
		ref := string(it.Ref)
		mime := "application/x-bittorrent"
		switch download.Scheme(it.Ref) {
		case download.SchemeTelegram:
			continue
		case download.SchemeNZB:
			mime = "application/x-nzb"
		}
		link := download.StripPrefix(it.Ref)
		x := item{Title: it.Title, GUID: fmt.Sprintf("arrgo-%d", it.ID), Link: link, Size: it.Size,
			Enclosure: enclosure{URL: link, Length: it.Size, Type: mime}}
		if !it.PublishedAt.IsZero() {
			x.PubDate = it.PublishedAt.UTC().Format(http.TimeFormat)
		}
		if strings.HasPrefix(ref, "magnet:") {
			x.Attrs = append(x.Attrs, attr{"magneturl", ref})
		}
		x.Attrs = append(x.Attrs, attr{"size", fmt.Sprint(it.Size)}, attr{"seeders", fmt.Sprint(it.Seeders)})
		if cat := cats[string(it.Parsed.Kind)]; cat != "" {
			x.Attrs = append(x.Attrs, attr{"category", cat})
		}
		out = append(out, x)
	}
	doc := struct {
		XMLName xml.Name `xml:"rss"`
		Version string   `xml:"version,attr"`
		NS      string   `xml:"xmlns:torznab,attr"`
		Title   string   `xml:"channel>title"`
		Items   []item   `xml:"channel>item"`
	}{Version: "2.0", NS: "http://torznab.com/schemas/2015/feed", Title: "arrgo", Items: out}
	b, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return c.XMLBlob(http.StatusOK, append([]byte(xml.Header), b...))
}
