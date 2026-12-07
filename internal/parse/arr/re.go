// Package arr is a port of the release-name parsers of Sonarr (TV) and Radarr (movies):
// title, season/episode, air date, absolute numbers, year, quality, languages and release
// group. The regular expressions are copied verbatim from their C# sources and run with
// regexp2, which implements the .NET regex dialect (lookarounds, backreferences, repeated
// captures). Sonarr and Radarr are GPL-3.0, like arrgo:
//
//	https://github.com/Sonarr/Sonarr  (src/NzbDrone.Core/Parser)
//	https://github.com/Radarr/Radarr  (src/NzbDrone.Core/Parser)
//
// Copyright (c) Team Sonarr / Team Radarr; ported to Go for arrgo.
package arr

import (
	"strings"
	"time"

	"github.com/dlclark/regexp2"
)

// SonarrCommit and RadarrCommit are the upstream revisions the patterns come from.
const (
	SonarrCommit = "a9236f8c8240f11fdc55a66b359a277e34677c4e"
	RadarrCommit = "9deb1d9d5e6db63a3e072b16a21a49554516e47e"
)

// matchTimeout bounds one match: .NET patterns can backtrack badly on odd input.
const matchTimeout = 200 * time.Millisecond

// Pattern is one upstream regular expression: its C# source text (verbatim string
// content) and whether it was compiled with RegexOptions.IgnoreCase.
type Pattern struct {
	Name       string // the comment above it upstream, shortened
	Expr       string
	IgnoreCase bool
}

// Compile builds a pattern with the .NET dialect.
func (p Pattern) Compile() (*regexp2.Regexp, error) {
	opt := regexp2.None
	if p.IgnoreCase {
		opt |= regexp2.IgnoreCase
	}
	re, err := regexp2.Compile(anchorLeadingDotStar(p.Expr), opt)
	if err != nil {
		return nil, err
	}
	re.MatchTimeout = matchTimeout
	return re, nil
}

// anchorLeadingDotStar anchors a pattern that starts with ".*" (optionally inside a
// non-capturing group) at the start of the input, as .NET's regex engine does internally:
// such a pattern matches at position 0 whenever it matches anywhere in a single-line
// input, so the result is the same, but regexp2 would otherwise retry it from every
// position (quadratic time on long names).
func anchorLeadingDotStar(expr string) string {
	rest := expr
	prefix := ""
	if strings.HasPrefix(rest, "(?i)") {
		prefix, rest = "(?i)", rest[4:]
	}
	if strings.HasPrefix(rest, ".*") || strings.HasPrefix(rest, "(?:.*") {
		return prefix + `\A` + rest
	}
	return expr
}

// MustCompile is Compile for the package's own tables.
func (p Pattern) MustCompile() *regexp2.Regexp {
	re, err := p.Compile()
	if err != nil {
		panic(p.Name + ": " + err.Error())
	}
	return re
}

// Re compiles a pattern given inline (C# `new Regex(expr, options)`).
func Re(expr string, ignoreCase bool) *regexp2.Regexp {
	return Pattern{Name: expr, Expr: expr, IgnoreCase: ignoreCase}.MustCompile()
}

// Match returns the first match or nil (no match, or a timeout).
func Match(r *regexp2.Regexp, s string) *regexp2.Match {
	m, err := r.FindStringMatch(s)
	if err != nil {
		return nil
	}
	return m
}

// Matches returns every match (C# Regex.Matches).
func Matches(r *regexp2.Regexp, s string) []*regexp2.Match {
	var out []*regexp2.Match
	m, err := r.FindStringMatch(s)
	for err == nil && m != nil {
		out = append(out, m)
		m, err = r.FindNextMatch(m)
	}
	return out
}

// IsMatch is C# Regex.IsMatch.
func IsMatch(r *regexp2.Regexp, s string) bool {
	ok, err := r.MatchString(s)
	return err == nil && ok
}

// Group returns a named group of a match (Success false when absent or unmatched).
func Group(m *regexp2.Match, name string) *regexp2.Group {
	if m == nil {
		return nil
	}
	return m.GroupByName(name)
}

// Ok is C# Group.Success.
func Ok(g *regexp2.Group) bool { return g != nil && len(g.Captures) > 0 }

// Val is C# Group.Value ("" when the group did not match).
func Val(g *regexp2.Group) string {
	if !Ok(g) {
		return ""
	}
	return g.String()
}

// EndIndex is the end of the last capture of a group (C# Group.EndIndex()), 0 if none.
func EndIndex(g *regexp2.Group) int {
	if !Ok(g) {
		return 0
	}
	c := g.Captures[len(g.Captures)-1]
	return c.Index + c.Length
}

// Replace is C# Regex.Replace with a replacement string ($1, ${name}); a timeout
// leaves the input as it was.
func Replace(r *regexp2.Regexp, s, repl string) string {
	out, err := r.Replace(s, repl, -1, -1)
	if err != nil {
		return s
	}
	return out
}

// ReplaceFunc is C# Regex.Replace with a MatchEvaluator.
func ReplaceFunc(r *regexp2.Regexp, s string, fn func(m regexp2.Match) string) string {
	out, err := r.ReplaceFunc(s, fn, -1, -1)
	if err != nil {
		return s
	}
	return out
}
