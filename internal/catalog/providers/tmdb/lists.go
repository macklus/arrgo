package tmdb

import (
	"context"
	"net/url"
	"time"

	"github.com/macklus/arrgo/internal/core"
)

// List returns the movies and series of a public TMDB list.
func (c *Client) List(ctx context.Context, id string) ([]core.Entity, error) {
	var res struct {
		Items []struct {
			searchResult
			MediaType string `json:"media_type"`
		} `json:"items"`
	}
	if err := c.get(ctx, "/list/"+url.PathEscape(id), nil, time.Hour, &res); err != nil {
		return nil, err
	}
	var out []core.Entity
	for _, it := range res.Items {
		k := core.KindMovie
		if it.MediaType == "tv" {
			k = core.KindTV
		}
		out = append(out, it.entity(k))
	}
	return out, nil
}

// Popular returns the first page of popular movies or series.
func (c *Client) Popular(ctx context.Context, kind core.MediaKind) ([]core.Entity, error) {
	path := "/movie/popular"
	if kind == core.KindTV {
		path = "/tv/popular"
	}
	var res struct {
		Results []searchResult `json:"results"`
	}
	if err := c.get(ctx, path, nil, 6*time.Hour, &res); err != nil {
		return nil, err
	}
	out := make([]core.Entity, 0, len(res.Results))
	for _, r := range res.Results {
		out = append(out, r.entity(kind))
	}
	return out, nil
}
