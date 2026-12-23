package core

import (
	"context"
	"encoding/json"
	"strings"
)

// ExtraReleaseDates is the Extra key that holds a movie's release dates by country
// (ReleaseDates, encoded).
const ExtraReleaseDates = "release_dates"

// CountryRelease are the release dates of a movie in one country (YYYY-MM-DD, "" = unknown).
type CountryRelease struct {
	Theatrical string `json:"theatrical,omitempty"`
	Digital    string `json:"digital,omitempty"`
	Physical   string `json:"physical,omitempty"`
}

// ReleaseDates are a movie's release dates by country (ISO 3166-1 alpha-2, upper case).
type ReleaseDates map[string]CountryRelease

// Encode returns the compact form kept in Extra ("" when there is none).
func (r ReleaseDates) Encode() string {
	if len(r) == 0 {
		return ""
	}
	b, _ := json.Marshal(r)
	return string(b)
}

// ParseReleaseDates reads what Encode wrote; anything else gives nil.
func ParseReleaseDates(s string) ReleaseDates {
	if !strings.HasPrefix(s, "{") {
		return nil
	}
	var r ReleaseDates
	if json.Unmarshal([]byte(s), &r) != nil {
		return nil
	}
	return r
}

type freshKey struct{}

// Fresh marks a context whose provider calls skip the HTTP cache (the answers are still stored).
func Fresh(ctx context.Context) context.Context { return context.WithValue(ctx, freshKey{}, true) }

// IsFresh reports whether the cache must be skipped for this context.
func IsFresh(ctx context.Context) bool { v, _ := ctx.Value(freshKey{}).(bool); return v }
