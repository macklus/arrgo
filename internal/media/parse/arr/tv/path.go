// Ported from Sonarr (GPL-3.0): src/NzbDrone.Core/Parser/Parser.cs (ParsePath,
// ParseSeasonFolder), commit a9236f8c8240f11fdc55a66b359a277e34677c4e.

package tv

import (
	"fmt"
	"slices"
	"strings"

	"github.com/macklus/arrgo/internal/media/parse/arr"
)

// fileParts mirrors what ParsePath reads from FileInfo on Linux, where only '/'
// separates directories: the file name, its directory's name and its extension.
// A bare file name has no directory here ("" instead of the process working directory
// that .NET would resolve).
func fileParts(p string) (name, dir, ext string) {
	name = p
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		name = p[i+1:]
		d := strings.TrimRight(p[:i], "/")
		switch {
		case d == "" && i == 0:
			dir = "/"
		case d != "":
			dir = d[strings.LastIndexByte(d, '/')+1:]
		}
	}
	if i := strings.LastIndexByte(name, '.'); i >= 0 && i < len(name)-1 {
		ext = name[i:]
	}
	return name, dir, ext
}

// ParsePath is Parser.ParsePath: it parses a file path, falling back to the folder
// names when the file name alone is not enough.
func (p *Parser) ParsePath(path string) (*EpisodeInfo, bool) {
	info := p.parsePath(path)
	return info, info != nil
}

func (p *Parser) parsePath(path string) *EpisodeInfo {
	fileName, dirName, ext := fileParts(path)

	for _, r := range pathPreSubstitutionRegex {
		fileName = r.Replace(fileName)
	}

	result := p.parseTitle(fileName)

	// Parse using the folder and file separately, but combine if they both parse correctly.
	episodeMatch := arr.Match(simpleEpisodeNumberRegex, fileName)

	if episodeMatch != nil && dirName != "" && (result == nil || result.IsMiniSeries || len(result.Absolute) > 0) {
		seasonMatch := arr.Match(seasonFolderRegex, dirName)
		if seasonMatch != nil && arr.Ok(arr.Group(seasonMatch, "season")) {
			caps := captures(episodeMatch, "episode")
			first, err := parseNumber(caps[0].String())
			if err != nil {
				return nil
			}
			last, err := parseNumber(caps[len(caps)-1].String())
			if err != nil {
				return nil
			}
			pathTitle := fmt.Sprintf("S%sE%02d", arr.Val(arr.Group(seasonMatch, "season")), first)
			if first != last {
				pathTitle += fmt.Sprintf("-E%02d", last)
			}
			if rem := arr.Group(episodeMatch, "remaining"); arr.Ok(rem) {
				pathTitle += " " + arr.Val(rem)
			}
			return p.parseTitle(pathTitle)
		}
	}

	if result == nil {
		if number, ok := tryParseInt(fileNameWithoutExtension(fileName)); ok {
			result = p.parseTitle(dirName)
			switch {
			case result != nil && slices.Contains(result.Absolute, number):
				result.Absolute = []int{number}
			case result != nil && slices.Contains(result.Episodes, number):
				result.Episodes = []int{number}
			default:
				result = nil
			}
		}
	}

	// TODO upstream: Skip for anime specials

	if result == nil {
		result = p.parseTitle(dirName + " " + fileName)
	}

	if result == nil {
		result = p.parseTitle(dirName + ext)
	}

	return result
}

// fileNameWithoutExtension is Path.GetFileNameWithoutExtension for a bare name.
func fileNameWithoutExtension(name string) string {
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		return name[:i]
	}
	return name
}

// ParseSeasonFolder is Parser.ParseSeasonFolder: the season number of a folder name
// ("Season 3", "S03", or a full-season release name).
func (p *Parser) ParseSeasonFolder(folderName string) (int, bool) {
	if m := arr.Match(seasonFolderRegex, folderName); m != nil && arr.Ok(arr.Group(m, "season")) {
		n, err := parseNumber(arr.Val(arr.Group(m, "season")))
		if err != nil {
			return 0, false
		}
		return n, true
	}

	if info := p.parseTitle(folderName); info != nil && info.FullSeason && len(info.Seasons) == 1 {
		return info.Seasons[0], true
	}
	return 0, false
}
