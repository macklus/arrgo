// Package library is the source for digital libraries searched on demand: each library has a
// connector written for its API (Internet Archive, Project Gutenberg...). Libraries are not
// polled: they are searched when a book is wanted, and their files are downloaded directly.
//
// A connector is one value of Connector in this folder plus one line in Connectors. The
// library's address is a setting, so a mirror or a moved library needs no code.
package library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/core"
)

// Connector searches one library.
type Connector struct {
	Name  string // stored in the settings
	Label string
	URL   string // default address
	// Search returns the library's files for a query, as releases titled
	// "Author - Title (Year) [format]" so the book parser reads them.
	Search func(ctx context.Context, c Client, q core.Query) ([]core.Item, error)
}

// Connectors are the libraries arrgo can search.
var Connectors = []Connector{InternetArchive, Gutenberg}

// ConnectorByName returns a connector.
func ConnectorByName(name string) (Connector, bool) {
	for _, c := range Connectors {
		if c.Name == name {
			return c, true
		}
	}
	return Connector{}, false
}

// Client is what a connector uses to talk to its library.
type Client struct {
	Base     string // address without trailing slash
	Fetch    core.Fetcher
	SourceID int64
	Formats  []string // preferred formats, best first (epub, pdf...)
}

// JSON fetches a path of the library and decodes its JSON answer.
func (c Client) JSON(ctx context.Context, path string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Base+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.Fetch.Do(ctx, req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		return &core.RetryAfterError{After: time.Hour, Err: errors.New("HTTP 429")}
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(v)
}

// Item builds a release of a library file.
func (c Client) Item(guid, author, title string, year int, format, url string, size int64) core.Item {
	name := strings.TrimSpace(author)
	if name == "" {
		name = "Unknown"
	}
	name += " - " + strings.TrimSpace(title)
	if year > 0 {
		name += " (" + strconv.Itoa(year) + ")"
	}
	name += " [" + format + "]"
	return core.Item{SourceID: c.SourceID, GUID: guid, Title: name, Size: size, Ref: core.SourceRef(url),
		Category: 7000, PublishedAt: time.Now()}
}

// rank orders formats by the client's preference (lower is better, -1 = not wanted).
func (c Client) rank(format string) int {
	for i, f := range c.Formats {
		if strings.EqualFold(f, format) {
			return i
		}
	}
	return -1
}

// Source searches one library.
type Source struct {
	ID        int64
	Label     string
	Connector Connector
	Client    Client
}

var _ core.Source = (*Source)(nil)

func (s *Source) Name() string {
	if s.Label != "" {
		return s.Label
	}
	return s.Connector.Label
}

// Poll returns nothing: libraries are searched on demand, not read in full.
func (s *Source) Poll(_ context.Context, cursor string) ([]core.Item, string, error) {
	return nil, cursor, nil
}

// Search asks the library for books (other kinds are not searched).
func (s *Source) Search(ctx context.Context, q core.Query) ([]core.Item, error) {
	if q.Kind != "" && q.Kind != core.KindBook {
		return nil, nil
	}
	items, err := s.Connector.Search(ctx, s.Client, q)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", s.Name(), err)
	}
	return items, nil
}

// Test runs a small search.
func (s *Source) Test(ctx context.Context) error {
	_, err := s.Search(ctx, core.Query{Kind: core.KindBook, Text: "dickens"})
	return err
}
