// Ported from Sonarr (GPL-3.0): src/NzbDrone.Core/Parser/Parser.cs (ReportTitleRegex),
// commit a9236f8c8240f11fdc55a66b359a277e34677c4e. Extracted with a script; the
// expressions are verbatim and must not be edited by hand.

package tv

import "github.com/macklus/arrgo/internal/media/parse/arr"

// TitlePatterns returns Sonarr's ReportTitleRegex list, in upstream order. Each
// Name is a three-digit position plus the upstream comment above the expression,
// so names are unique; Expr is the C# verbatim string, unchanged.
func TitlePatterns() []arr.Pattern {
	return []arr.Pattern{
		// Daily episode with year in series title and air time after date (Plex DVR format)
		{Name: "001 Daily episode with year in series title and air time after date (Plex DVR format)", IgnoreCase: true, Expr: `^^(?<title>.+?\((?<titleyear>\d{4})\))[-_. ]+(?<airyear>19[4-9]\d|20\d\d)(?<sep>[-_]?)(?<airmonth>0\d|1[0-2])\k<sep>(?<airday>[0-2]\d|3[01])[-_. ]\d{2}[-_. ]\d{2}[-_. ]\d{2}`},
		// Daily episodes without title (2018-10-12, 20181012) (Strict pattern to avoid false matches)
		{Name: "002 Daily episodes without title (2018-10-12, 20181012) (Strict pattern to avoid false matches)", IgnoreCase: true, Expr: `^(?<airyear>19[6-9]\d|20\d\d)(?<sep>[-_]?)(?<airmonth>0\d|1[0-2])\k<sep>(?<airday>[0-2]\d|3[01])(?!\d)`},
		// Multi-Part episodes without a title (S01E05.S01E06)
		{Name: "003 Multi-Part episodes without a title (S01E05.S01E06)", IgnoreCase: true, Expr: `^(?:\W*S(?<season>(?<!\d+)(?:\d{1,2}|\d{4})(?!\d+))(?:e{1,2}(?<episode>\d{1,3}(?!\d+)))+){2,}`},
		// Multi-Part episodes without a title (1x05.1x06)
		{Name: "004 Multi-Part episodes without a title (1x05.1x06)", IgnoreCase: true, Expr: `^(?:\W*(?<season>(?<!\d+)(?:\d{1,2}|\d{4})(?!\d+))(?:x{1,2}(?<episode>\d{1,3}(?!\d+)))+){2,}`},
		// Episodes without a title, Multi (S01E04E05, 1x04x05, etc)
		{Name: "005 Episodes without a title, Multi (S01E04E05, 1x04x05, etc)", IgnoreCase: true, Expr: `^(?:S?(?<season>(?<!\d+)(?:\d{1,2}|\d{4})(?!\d+))(?:(?:[-_]|[ex]){1,2}(?<episode>\d{2,3}(?!\d+))){2,})`},
		// Split episodes (S01E05a, S01E05b, etc)
		{Name: "006 Split episodes (S01E05a, S01E05b, etc)", IgnoreCase: true, Expr: `^(?<title>.+?)(?:S?(?<season>(?<!\d+)(?:\d{1,2}|\d{4})(?!\d+))(?:(?:[-_ ]?[ex])(?<episode>\d{2,3}(?!\d+))(?<splitepisode>[a-d])(?:[ _.])))`},
		// Episodes without a title, Single (S01E05, 1x05)
		{Name: "007 Episodes without a title, Single (S01E05, 1x05)", IgnoreCase: true, Expr: `^(?:S?(?<season>(?<!\d+)(?:\d{1,2}|\d{4})(?!\d+))(?:(?:[-_ ]?[ex])(?<episode>\d{2,3}(?!\d+))))`},
		// Anime - [SubGroup] Title Absolute (Season+Episode)
		{Name: "008 Anime - [SubGroup] Title Absolute (Season+Episode)", IgnoreCase: true, Expr: `^(?:\[(?<subgroup>.+?)\](?:_|-|\s|\.)?)(?<title>.+?)[-_. ]+(?<absoluteepisode>(?<!\d+)\d{2,3}(\.\d{1,2})?(?!\d+))(?:[-_. ])+\((?:S(?<season>(?<!\d+)\d{1,2}(?!\d+))(?:(?:[ex]|\W[ex]){1,2}(?<episode>\d{2}(?!\d+))))(?:v\d+)?(?:\)(?!\d+)).*?(?<hash>[(\[][0-9A-F]{8}[)\]])?$`},
		// Anime - [SubGroup] Title Absolute - Season+Episode
		{Name: "009 Anime - [SubGroup] Title Absolute - Season+Episode", IgnoreCase: true, Expr: `^(?:\[(?<subgroup>.+?)\](?:_|-|\s|\.)?)(?<title>.+?)[-_. ]+(?<absoluteepisode>(?<!\d+)\d{2,3}(\.\d{1,2})?(?!\d+))(?:[-_. ](?<![()\[!]))+(?:S(?<season>(?<!\d+)\d{1,2}(?!\d+))(?:(?:[ex]|\W[ex]){1,2}(?<episode>\d{2}(?!\d+))))(?:v\d+)?(?:[_. ](?!\d+)).*?(?<hash>[(\[][0-9A-F]{8}[)\]])$`},
		// Anime - [SubGroup] Title Season+Episode
		{Name: "010 Anime - [SubGroup] Title Season+Episode", IgnoreCase: true, Expr: `^(?:\[(?<subgroup>.+?)\](?:_|-|\s|\.)?)(?<title>.+?)(?:[-_\W](?<![()\[!]))+(?:S?(?<season>(?<!\d+)\d{1,2}(?!\d+))(?:(?:[ex]|\W[ex]){1,2}(?<episode>\d{2}(?!\d+)))+)(?:v\d+)?(?:[_. ](?!\d+)).*?(?<hash>[(\[][0-9A-F]{8}[)\]])?$`},
		// Anime - [SubGroup] Title Episode Absolute Episode Number ([SubGroup] Series Title Episode 01)
		{Name: "011 Anime - [SubGroup] Title Episode Absolute Episode Number ([SubGroup] Series Title Episode 01)", IgnoreCase: true, Expr: `^(?:\[(?<subgroup>.+?)\][-_. ]?)(?<title>.+?)[-_. ]+?(?:Episode)(?:[-_. ]+(?<absoluteepisode>(?<!\d+)\d{2,3}(\.\d{1,2})?(?!\d+)))+.*?(?<hash>[(\[][0-9A-F]{8}[)\]])?$`},
		// Anime - [SubGroup] Title Absolute Episode Number + Season+Episode
		{Name: "012 Anime - [SubGroup] Title Absolute Episode Number + Season+Episode", IgnoreCase: true, Expr: `^(?:\[(?<subgroup>.+?)\](?:_|-|\s|\.)?)(?<title>.+?)(?:(?:[-_\W](?<![()\[!]))+(?<absoluteepisode>\d{2,3}(\.\d{1,2})?))+(?:_|-|\s|\.)+(?:S?(?<season>(?<!\d+)\d{1,2}(?!\d+))(?:(?:\-|[ex]|\W[ex]){1,2}(?<episode>\d{2}(?!\d+)))+).*?(?<hash>[(\[][0-9A-F]{8}[)\]])?(?:$|\.)`},
		// Anime - [SubGroup] Title Multi-episode + optional Absolute Episode Number
		{Name: "013 Anime - [SubGroup] Title Multi-episode + optional Absolute Episode Number", IgnoreCase: true, Expr: `^(?:\[(?<subgroup>.+?)\](?:_|-|\s|\.)?)(?<title>.+?)(?:[-_\W](?<![()\[!]))+(?:S?(?<season>(?<!\d+)\d{1,2}(?!\d+))(?:(?:\-|[ex]|\W[ex]){1,2}(?<episode>\d{2}(?!\d+))){2,})(?:(?:_|-|\s|\.)+(?<absoluteepisode>(?<!\d+)\d{2,3}(\.\d{1,2})?(?!\d+|\-[a-z])))*.*?(?<hash>[(\[][0-9A-F]{8}[)\]])?$`},
		// Anime - [SubGroup] Title Single episode + Absolute Episode Number
		{Name: "014 Anime - [SubGroup] Title Single episode + Absolute Episode Number", IgnoreCase: true, Expr: `^(?:\[(?<subgroup>.+?)\](?:_|-|\s|\.)?)(?<title>.+?)(?:[-_\W](?<![()\[!]))+(?:S?(?<season>(?<!\d+)\d{1,2}(?!\d+))(?:(?:\-|[ex]|\W[ex]){1,2}(?<episode>\d{2}(?!\d+))))(?:(?:_|-|\s|\.)+(?<absoluteepisode>(?<!\d+)\d{2,3}(\.\d{1,2})?(?!\d+|\-[a-z])))+.*?(?<hash>[(\[][0-9A-F]{8}[)\]])?$`},
		// Anime - [SubGroup] Title with trailing number Absolute Episode Number - Batch separated with tilde
		{Name: "015 Anime - [SubGroup] Title with trailing number Absolute Episode Number - Batch separated with tilde", IgnoreCase: true, Expr: `^\[(?<subgroup>.+?)\][-_. ]?(?<title>.+?[^-]+?)(?:(?<![-_. ]|\b[0]\d+) - )[-_. ]?(?<absoluteepisode>\d{2,3}(\.\d{1,2})?(?!\d+))\s?~\s?(?<absoluteepisode>\d{2,3}(\.\d{1,2})?(?!\d+))(?:[-_. ]+(?<special>special|ova|ovd))?.*?(?<hash>[(\[][0-9A-F]{8}[)\]])?(?:$|\.mkv)`},
		// Anime - [SubGroup] Title with season number in brackets Absolute Episode Number
		{Name: "016 Anime - [SubGroup] Title with season number in brackets Absolute Episode Number", IgnoreCase: true, Expr: `^\[(?<subgroup>.+?)\][-_. ]?(?<title>[^-]+?)[_. ]+?\(Season[_. ](?<season>\d+)\)[-_. ]+?(?:[-_. ]?(?<absoluteepisode>\d{2,3}(\.\d{1,2})?(?!\d+)))+(?:[-_. ]+(?<special>special|ova|ovd))?.*?(?<hash>[(\[][0-9A-F]{8}[)\]])?(?:$|\.mkv)`},
		// Anime - [SubGroup] Title with trailing 3-digit number and sub title - Absolute Episode Number
		{Name: "017 Anime - [SubGroup] Title with trailing 3-digit number and sub title - Absolute Episode Number", IgnoreCase: true, Expr: `^\[(?<subgroup>[^\]]+?)\][-_. ]?(?<title>[^]]+?)(?:[-_. ]{3}?(?<absoluteepisode>\d{2}(\.\d{1,2})?(?!-?\d+|-[a-z]+)))+(?:[-_. ]+(?<special>special|ova|ovd))?.*?(?<hash>[(\[][0-9A-F]{8}[)\]])?(?:$|\.mkv)`},
		// Anime - [SubGroup] Multi-season pack
		{Name: "018 Anime - [SubGroup] Multi-season pack", IgnoreCase: true, Expr: `^\[(?<subgroup>.+?)\][-_. ]?(?<title>.+?)[-_. ]+S(?<season>(?<!\d+)(?:\d{1,2})(?!\d+))(?:(?:-S?|[-_. ]{1,3}S)(?<season>(?<!\d+)(?:\d{1,2})(?!\d+))){1,}`},
		// Anime - [SubGroup] Partial season pack
		{Name: "019 Anime - [SubGroup] Partial season pack", IgnoreCase: true, Expr: `^\[(?<subgroup>.+?)\][-_. ]?(?<title>.+?)(?:\W+S(?<season>(?<!\d+)(?:\d{1,2})(?!\d+))\W+(?:(?:(?:Part|Vol)\W?|(?<!\d+\W+)e|p)(?<seasonpart>\d{1,2}(?!\d+)))+)`},
		// Anime - [SubGroup] Title with trailing number Absolute Episode Number
		{Name: "020 Anime - [SubGroup] Title with trailing number Absolute Episode Number", IgnoreCase: true, Expr: `^\[(?<subgroup>.+?)\][-_. ]?(?<title>[^-]+?)(?:(?<![-_. ]|\b[0]\d+) - )(?:[-_. ]?(?<absoluteepisode>\d{2,3}(\.\d{1,2})?(?!\d+)))+(?:[-_. ]+(?<special>special|ova|ovd))?.*?(?<hash>[(\[][0-9A-F]{8}[)\]])?(?:$|\.mkv)`},
		// Anime - [SubGroup] Title with trailing number S## (Full season)
		{Name: "021 Anime - [SubGroup] Title with trailing number S## (Full season)", IgnoreCase: true, Expr: `^\[(?<subgroup>.+?)\][-_. ]?(?<title>.+?)[-_. ]+(?:S(?<season>(?<!\d+)(?:\d{1,2}|\d{4})(?![ex]?\d+))).+?(?:$|\.mkv)`},
		// Anime - [SubGroup] Title with trailing number Absolute Episode Number
		{Name: "022 Anime - [SubGroup] Title with trailing number Absolute Episode Number", IgnoreCase: true, Expr: `^\[(?<subgroup>.+?)\][-_. ]?(?<title>[^-]+?)(?:(?<![-_. ]|\b[0]\d+)[_ ]+)(?:[-_. ]?(?<absoluteepisode>\d{3}(\.\d{1,2})?(?!\d+|-[a-z]+)))+(?:[-_. ]+(?<special>special|ova|ovd))?.*?(?<hash>[(\[][0-9A-F]{8}[)\]])?(?:$|\.mkv)`},
		// Anime - [SubGroup] Title - Absolute Episode Number
		{Name: "023 Anime - [SubGroup] Title - Absolute Episode Number", IgnoreCase: true, Expr: `^\[(?<subgroup>.+?)\][-_. ]?(?<title>.+?)(?:(?<!\b[0]\d+))(?:[. ]-[. ](?<absoluteepisode>\d{2,3}(\.\d{1,2})?(?!\d+|[-])))+(?:[-_. ]+(?<special>special|ova|ovd))?.*?(?<hash>[(\[][0-9A-F]{8}[)\]])?(?:$|\.mkv)`},
		// Anime - [SubGroup] Title Absolute Episode Number - Absolute Episode Number (batches without full separator between title and absolute episode numbers)
		{Name: "024 Anime - [SubGroup] Title Absolute Episode Number - Absolute Episode Number (batches without full separator between title and absolute episode numbers)", IgnoreCase: true, Expr: `^\[(?<subgroup>.+?)\][-_. ]?(?<title>.+?)(?:(?<!\b[0]\d+))(?<absoluteepisode>\d{2,3}(\.\d{1,2})?(?!\d+|[-]))[. ]-[. ](?<absoluteepisode>\d{2,3}(\.\d{1,2})?(?!\d+|[-]))(?:[-_. ]+(?<special>special|ova|ovd))?.*?(?<hash>[(\[][0-9A-F]{8}[)\]])?(?:$|\.mkv)`},
		// Anime - [SubGroup] Title (Season only)
		{Name: "025 Anime - [SubGroup] Title (Season only)", IgnoreCase: true, Expr: `^(?:\[(?<subgroup>.+?)\][-_. ])?(?<title>.+?)[-_. ]+?[\[(](?:S|Season|Saison|Series|Stagione|Sezon)[-_. ]?(?<season>\d{1,2}(?![-_. ]?\d+))(?:[-_. )\]]|$)+(?<extras>EXTRAS|SUBPACK)?(?!\\)`},
		// Anime - [SubGroup] Title Absolute Episode Number
		{Name: "026 Anime - [SubGroup] Title Absolute Episode Number", IgnoreCase: true, Expr: `^\[(?<subgroup>.+?)\][-_. ]?(?<title>.+?)[-_. ]+\(?(?:[-_. ]?#?(?<absoluteepisode>\d{2,3}(\.\d{1,2})?(?!\d+|-[a-z]+)))+\)?(?:[-_. ]+(?<special>special|ova|ovd))?.*?(?<hash>[(\[][0-9A-F]{8}[)\]])?(?:$|\.mkv)`},
		// Multi-episode Repeated (S01E05 - S01E06)
		{Name: "027 Multi-episode Repeated (S01E05 - S01E06)", IgnoreCase: true, Expr: `^(?<title>.+?)(?:(?:[-_\W](?<![()\[!]))+S(?<season>(?<!\d+)(?:\d{1,2}|\d{4})(?!\d+))(?:(?:e|[-_. ]e){1,2}(?<episode>\d{1,3}(?!\d+)))+){2,}`},
		// Multi-episode Repeated (1x05 - 1x06)
		{Name: "028 Multi-episode Repeated (1x05 - 1x06)", IgnoreCase: true, Expr: `^(?<title>.+?)(?:(?:[-_\W](?<![()\[!]))+(?<season>(?<!\d+)(?:\d{1,2}|\d{4})(?!\d+))(?:x{1,2}(?<episode>\d{1,3}(?!\d+)))+){2,}`},
		// Single episodes with a title (S01E05, 1x05, etc) followed by ".5 [SP]"
		{Name: "029 Single episodes with a title (S01E05, 1x05, etc) followed by \".5 [SP]\"", IgnoreCase: true, Expr: `^(?<title>.+?)(?:(?:[-_\W](?<![()\[!]))+S?(?<season>(?<!\d+)(?:\d{1,2})(?!\d+))(?:[ex]|\W[ex]|_){1,2}(?<episode>\d{2,3}(?!\d+|(?:[ex]|\W[ex]|_|-){1,2}\d+))(?<special>\.5[ .]\[SP\]))`},
		// Single episodes with a title (S01E05, 1x05, etc) and trailing info in slashes
		{Name: "030 Single episodes with a title (S01E05, 1x05, etc) and trailing info in slashes", IgnoreCase: true, Expr: `^(?<title>.+?)(?:(?:[-_\W](?<![()\[!]))+S?(?<season>(?<!\d+)(?:\d{1,2})(?!\d+))(?:[ex]|\W[ex]|_){1,2}(?<episode>\d{2,3}(?!\d+|(?:[ex]|\W[ex]|_|-){1,2}\d+))).+?(?:\[.+?\])(?!\\)`},
		// Anime - Title Season EpisodeNumber + Absolute Episode Number [SubGroup]
		{Name: "031 Anime - Title Season EpisodeNumber + Absolute Episode Number [SubGroup]", IgnoreCase: true, Expr: `^(?<title>.+?)(?:[-_\W](?<![()\[!]))+(?:S?(?<season>(?<!\d+)\d{1,2}(?!\d+))(?:(?:[ex]|\W[ex]|-){1,2}(?<episode>(?<!\d+)\d{2}(?!\d+)))+)[-_. (]+?(?:[-_. ]?(?<absoluteepisode>(?<!\d+)\d{3}(\.\d{1,2})?(?!\d+|[pi])))+.+?\[(?<subgroup>.+?)\](?:$|\.mkv)`},
		// Multi-Episode with a title (S01E05E06, S01E05-06, S01E05 E06, etc) and trailing info in slashes
		{Name: "032 Multi-Episode with a title (S01E05E06, S01E05-06, S01E05 E06, etc) and trailing info in slashes", IgnoreCase: true, Expr: `^(?<title>.+?)(?:(?:[-_\W](?<![()\[!]))+S?(?<season>(?<!\d+)(?:\d{1,2})(?!\d+))(?:[ex]|\W[ex]|_){1,2}(?<episode>\d{2,3}(?!\d+))(?:(?:\-|[ex]|\W[ex]|_){1,2}(?<episode>\d{2,3}(?!\d+)))+).+?(?:\[.+?\])(?!\\)`},
		// Anime - Title Absolute Episode Number [SubGroup] [Hash]? (Series Title Episode 99-100 [RlsGroup] [ABCD1234])
		{Name: "033 Anime - Title Absolute Episode Number [SubGroup] [Hash]? (Series Title Episode 99-100 [RlsGroup] [ABCD1234])", IgnoreCase: true, Expr: `^(?<title>.+?)[-_. ]Episode(?:[-_. ]+(?<absoluteepisode>\d{2,3}(\.\d{1,2})?(?!\d+)))+(?:.+?)\[(?<subgroup>.+?)\].*?(?<hash>[(\[][0-9A-F]{8}[)\]])?$`},
		// Anime - Title Absolute Episode Number [SubGroup] [Hash]
		{Name: "034 Anime - Title Absolute Episode Number [SubGroup] [Hash]", IgnoreCase: true, Expr: `^(?<title>.+?)(?:(?:_|-|\s|\.)+(?<absoluteepisode>\d{3}(\.\d{1,2})(?!\d+)))+(?:.+?)\[(?<subgroup>.+?)\].*?(?<hash>[(\[][0-9A-F]{8}[)\]])?$`},
		// Anime - Title Absolute Episode Number (Year) [SubGroup]
		{Name: "035 Anime - Title Absolute Episode Number (Year) [SubGroup]", IgnoreCase: true, Expr: `^(?<title>.+?)[-_. ]+(?<absoluteepisode>(?<!\d+)\d{2}(?!\d+))[-_. ](\(\d{4}\))[-_. ]\[(?<subgroup>.+?)\]`},
		// Anime - Title with trailing number, Absolute Episode Number and hash
		{Name: "036 Anime - Title with trailing number, Absolute Episode Number and hash", IgnoreCase: true, Expr: `^(?<title>[^-]+?)(?:(?<![-_. ]|\b[0]\d+) - )(?:[-_. ]?(?<absoluteepisode>\d{2,3}(\.\d{1,2})?(?!\d+)))+(?:[-_. ]+(?<special>special|ova|ovd))?.*?(?<hash>[(\[][0-9A-F]{8}[)\]])(?:$|\.mkv)`},
		// Anime - Title Absolute Episode Number [Hash]
		{Name: "037 Anime - Title Absolute Episode Number [Hash]", IgnoreCase: true, Expr: `^(?<title>.+?)(?:(?:_|-|\s|\.)+(?<absoluteepisode>\d{2,3}(\.\d{1,2})?(?!\d+)))+(?:[-_. ]+(?<special>special|ova|ovd))?[-_. ]+.*?(?<hash>[(\[][0-9A-F]{8}[)\]])$`},
		// Episodes with airdate AND season/episode number, capture season/episode only
		{Name: "038 Episodes with airdate AND season/episode number, capture season/episode only", IgnoreCase: true, Expr: `^(?<title>.+?)?\W*(?<airdate>\d{4}\W+[0-1][0-9]\W+[0-3][0-9])(?!\W+[0-3][0-9])[-_. ](?:s?(?<season>(?<!\d+)(?:\d{1,2})(?!\d+)))(?:[ex](?<episode>(?<!\d+)(?:\d{1,3})(?!\d+)))`},
		// Episodes with airdate AND season/episode number
		{Name: "039 Episodes with airdate AND season/episode number", IgnoreCase: true, Expr: `^(?<title>.+?)?\W*(?<airyear>\d{4})\W+(?<airmonth>[0-1][0-9])\W+(?<airday>[0-3][0-9])(?!\W+[0-3][0-9]).+?(?:s?(?<season>(?<!\d+)(?:\d{1,2})(?!\d+)))(?:[ex](?<episode>(?<!\d+)(?:\d{1,3})(?!\d+)))`},
		// Episodes with absolute episode number AND airdate (TJET Wrestling)
		{Name: "040 Episodes with absolute episode number AND airdate (TJET Wrestling)", IgnoreCase: true, Expr: `^(?<title>.+?)?[-_. ](?:e\d{2,3}(?!\d+))[-_. ](?<airyear>\d{4})\W+(?<airmonth>[0-1][0-9])\W+(?<airday>[0-3][0-9])(?!\W+[0-3][0-9]).+?(?:\[[a-z]+\])`},
		// Single or multi episode releases with multiple titles, then season and episode numbers after the last title. (Title1 / Title2 / ... / S1E1-2 of 6)
		{Name: "041 Single or multi episode releases with multiple titles, then season and episode numbers after the last title. (Title1 / Title2 / ... / S1E1-2 of 6)", IgnoreCase: true, Expr: `^((?<title>.*?)[ ._]\/[ ._])+\(?S(?<season>(?<!\d+)\d{1,2}(?!\d+))(?:\W|_)?E?[ ._]?(?<episode>(?<!\d+)\d{1,2}(?!\d+))(?:-(?<episode>(?<!\d+)\d{1,2}(?!\d+)))?(?:[ ._]of[ ._](?<episodecount>\d{1,2}))?\)?[ ._][\(\[]`},
		// Multi-episode with title (S01E99-100, S01E05-06)
		{Name: "042 Multi-episode with title (S01E99-100, S01E05-06)", IgnoreCase: true, Expr: `^(?<title>.+?)(?:[-_\W](?<![()\[!]))+S(?<season>(?<!\d+)(?:\d{1,2})(?!\d+))E(?<episode>\d{2,3}(?!\d+))(?:-(?<episode>\d{2,3}(?!\d+)))+(?:[-_. ]|$)`},
		// Multi-episode with title (S01E05-06, S01E05-6)
		{Name: "043 Multi-episode with title (S01E05-06, S01E05-6)", IgnoreCase: true, Expr: `^(?<title>.+?)(?:[-_\W](?<![()\[!]))+S(?<season>(?<!\d+)(?:\d{1,2})(?!\d+))E(?<episode>\d{1,2}(?!\d+))(?:-(?<episode>\d{1,2}(?!\d+)))+(?:[-_. ]|$)`},
		// Episodes with a Chinese title and English title, Single episodes (S01E05, 1x05, etc) & Multi-episode (S01E05E06, S01E05-06, S01E05 E06, etc)
		{Name: "044 Episodes with a Chinese title and English title, Single episodes (S01E05, 1x05, etc) & Multi-episode (S01E05E06, S01E05-06, S01E05 E06, etc)", IgnoreCase: true, Expr: `^(?<title>[\u4E00-\u9FCC]+)[_. ](?<title>.+?)(?:(?:[-_\W](?<![()\[!]))+S?(?<season>(?<!\d+)(?:\d{1,2})(?!\d+))(?:[ex]|\W[ex]){1,2}(?<episode>\d{2,3}(?!\d+))(?:(?:\-|[ex]|\W[ex]|_){1,2}(?<episode>\d{2,3}(?!\d+)))*)(?:[-_. ]|$)`},
		// Episodes with a title, Single episodes (S01E05, 1x05, etc) & Multi-episode (S01E05E06, S01E05-06, S01E05 E06, etc)
		{Name: "045 Episodes with a title, Single episodes (S01E05, 1x05, etc) & Multi-episode (S01E05E06, S01E05-06, S01E05 E06, etc)", IgnoreCase: true, Expr: `^(?<title>.+?)(?:(?:[-_\W](?<![()\[!]))+S?(?<season>(?<!\d+)(?:\d{1,2})(?!\d+))(?:[ex]|\W[ex]){1,2}(?<episode>\d{2,3}(?!\d+))(?:(?:\-|[ex]|\W[ex]|_){1,2}(?<episode>\d{2,3}(?!\d+)))*)(?:[-_. ]|$)`},
		// Episodes with a title, 4 digit season number, Single episodes (S2016E05, etc) & Multi-episode (S2016E05E06, S2016E05-06, S2016E05 E06, etc)
		{Name: "046 Episodes with a title, 4 digit season number, Single episodes (S2016E05, etc) & Multi-episode (S2016E05E06, S2016E05-06, S2016E05 E06, etc)", IgnoreCase: true, Expr: `^(?<title>.+?)(?:(?:[-_\W](?<![()\[!]))+S(?<season>(?<!\d+)(?:\d{4})(?!\d+))(?:e|\We|_){1,2}(?<episode>\d{2,4}(?!\d+))(?:(?:\-|e|\We|_){1,2}(?<episode>\d{2,3}(?!\d+)))*)\W?(?!\\)`},
		// Episodes with a title, 4 digit season number, Single episodes (2016x05, etc) & Multi-episode (2016x05x06, 2016x05-06, 2016x05 x06, etc)
		{Name: "047 Episodes with a title, 4 digit season number, Single episodes (2016x05, etc) & Multi-episode (2016x05x06, 2016x05-06, 2016x05 x06, etc)", IgnoreCase: true, Expr: `^(?<title>.+?)(?:(?:[-_\W](?<![()\[!]))+(?<season>(?<!\d+)(?:\d{4})(?!\d+))(?:x|\Wx){1,2}(?<episode>\d{2,4}(?!\d+))(?:(?:\-|x|\Wx|_){1,2}(?<episode>\d{2,3}(?!\d+)))*)\W?(?!\\)`},
		// Episodes with a title, Single episodes (s01.05)
		{Name: "048 Episodes with a title, Single episodes (s01.05)", IgnoreCase: true, Expr: `^(?<title>.+?)(?:[-_\W](?<![()\[!]))+S(?<season>(?<!\d+)(?:\d{2})(?!\d+))(?:\.)(?<episode>\d{2,3}(?!\d+))(?:[-_. ]|$)`},
		// Multi-season pack
		{Name: "049 Multi-season pack", IgnoreCase: true, Expr: `^(?<title>.+?)(Complete Series)?[-_. ]+(?:S|(?:Season|Saison|Series|Stagione)[_. ])(?<season>(?<!\d+)(?:\d{1,2})(?!\d+))(?:(?:[-_. ]{1}|[-_. ]{3})(?:S|(?:Season|Saison|Series|Stagione)[_. ])?(?<season>(?<!\d+)(?:\d{1,2})(?!\d+))){1,}`},
		// Partial season pack
		{Name: "050 Partial season pack", IgnoreCase: true, Expr: `^(?<title>.+?)(?:\W+S(?<season>(?<!\d+)(?:\d{1,2})(?!\d+))\W+(?:(?:(?:Part|Vol)\W?|(?<!\d+\W+)e|p)(?<seasonpart>\d{1,2}(?!\d+)))+)`},
		// Anime - 4 digit absolute episode number in batch (1017-1088) or 1017-1088
		{Name: "051 Anime - 4 digit absolute episode number in batch (1017-1088) or 1017-1088", IgnoreCase: true, Expr: `^(?:\[(?<subgroup>.+?)\][-_. ]?)(?<title>.+?)[-_. ]+?\(?(?<absoluteepisode>\d{4}(\.\d{1,2})?(?!\d+))[-](?<absoluteepisode>\d{4}(\.\d{1,2})?(?!\d+))\)?`},
		// Anime - 4 digit absolute episode number
		{Name: "052 Anime - 4 digit absolute episode number", IgnoreCase: true, Expr: `^(?:\[(?<subgroup>.+?)\][-_. ]?)(?<title>.+?)[-_. ]+?(?<absoluteepisode>\d{4}(\.\d{1,2})?(?!\d+))`},
		// Mini-Series, treated as season 1, multi episodes are labelled as E1-E2
		{Name: "053 Mini-Series, treated as season 1, multi episodes are labelled as E1-E2", IgnoreCase: true, Expr: `^(?<title>.+?)(?:[-._ ][e])(?<episode>\d{2,3}(?!\d+))(?:(?:\-?[e])(?<episode>\d{2,3}(?!\d+)))+`},
		// 5 digit episode number with a title
		{Name: "054 5 digit episode number with a title", IgnoreCase: true, Expr: `^(?:(?<title>.+?)(?:_|-|\s|\.)+)(?:S?(?<season>(?<!\d+)\d{1,2}(?!\d+)))(?:(?:\-|[ex]|\W[ex]|_){1,2}(?<episode>(?<!\d+)\d{5}(?!\d+)))`},
		// 5 digit multi-episode with a title
		{Name: "055 5 digit multi-episode with a title", IgnoreCase: true, Expr: `^(?:(?<title>.+?)(?:_|-|\s|\.)+)(?:S?(?<season>(?<!\d+)\d{1,2}(?!\d+)))(?:(?:[-_. ]{1,3}ep){1,2}(?<episode>(?<!\d+)\d{5}(?!\d+)))+`},
		// Episodes with airdate and part (2018.04.28.Part.2)
		{Name: "056 Episodes with airdate and part (2018.04.28.Part.2)", IgnoreCase: true, Expr: `^(?<title>.+?)?\W*(?<airyear>\d{4})[-_. ]+(?<airmonth>[0-1][0-9])[-_. ]+(?<airday>[0-3][0-9])(?![-_. ]+[0-3][0-9])[-_. ]+Part[-_. ]?(?<part>[1-9])`},
		// Episodes with airdate (2018.04.28)
		{Name: "057 Episodes with airdate (2018.04.28)", IgnoreCase: true, Expr: `^(?<title>.+?)?\W*(?<airyear>\d{4})[-_. ]+(?<airmonth>[0-1][0-9])[-_. ]+(?<airday>[0-3][0-9])(?![-_. ]+[0-3][0-9])`},
		// Anime - Title 4-digit Absolute Episode Number [SubGroup]
		{Name: "058 Anime - Title 4-digit Absolute Episode Number [SubGroup]", IgnoreCase: true, Expr: `^(?<title>.+?)[-_. ]+(?<absoluteepisode>(?<!\d+)\d{4}(?!\d+))[-_. ]\[(?<subgroup>.+?)\]`},
		// Mini-Series with year in title, treated as season 1, episodes are labelled as Part01, Part 01, Part.1
		{Name: "059 Mini-Series with year in title, treated as season 1, episodes are labelled as Part01, Part 01, Part.1", IgnoreCase: true, Expr: `^(?<title>.+?\d{4})(?:\W+(?:(?:Part\W?|e)(?<episode>\d{1,2}(?!\d+)))+)`},
		// 3-digit season number
		// Single episode: Title.S001E01
		// Multi episode: Title.S001E01-E02
		{Name: "060 3-digit season number; Single episode: Title.S001E01; Multi episode: Title.S001E01-E02", IgnoreCase: true, Expr: `^(?<title>.+?)[-_. ]+S(?<season>(?<!\d+)\d{3}(?!\d+))E(?<episode>(?<!\d+)\d{2}(?!\d+))(?:-[ex](?<episode>(?<!\d+)\d{2}(?!\d+)))?([_. ]|$)(?!\\)`},
		// Mini-Series, treated as season 1, episodes are labelled as XofY
		{Name: "061 Mini-Series, treated as season 1, episodes are labelled as XofY", IgnoreCase: true, Expr: `^(?<title>.+?)(?:\W+(?:(?<episode>(?<!\d+)\d{1,2}(?!\d+))of\d+)+)`},
		// Supports Season 01 Episode 03
		{Name: "062 Supports Season 01 Episode 03", IgnoreCase: true, Expr: `(?:.*(?:\"|^))(?<title>.*?)(?:[-_\W](?<![()\[]))+(?:\W?Season\W?)(?<season>(?<!\d+)\d{1,2}(?!\d+))(?:\W|_)+(?:Episode\W)(?:[-_. ]?(?<episode>(?<!\d+)\d{1,2}(?!\d+)))+`},
		// Multi-episode with episodes in square brackets (Series Title [S01E11E12] or Series Title [S01E11-12])
		{Name: "063 Multi-episode with episodes in square brackets (Series Title [S01E11E12] or Series Title [S01E11-12])", IgnoreCase: true, Expr: `(?:.*(?:^))(?<title>.*?)[-._ ]+\[S(?<season>(?<!\d+)\d{2}(?!\d+))(?:[E-]{1,2}(?<episode>(?<!\d+)\d{2}(?!\d+)))+\]`},
		// Multi-episode with episodes in brackets (Series Title (S01E11E12) or Series Title (S01E11-12) or Series Title (S01E1-3 of 12))
		{Name: "064 Multi-episode with episodes in brackets (Series Title (S01E11E12) or Series Title (S01E11-12) or Series Title (S01E1-3 of 12))", IgnoreCase: true, Expr: `(?:.*(?:^))(?<title>.*?)[-._ ]+\(S(?<season>(?<!\d+)\d{2}(?!\d+))(?:[E-]{1,2}(?<episode>(?<!\d+)\d{1,2}(?!\d+)))+([._ ]+of[._ ]+[\dx]+)?\)`},
		// Multi-episode release with no space between series title and season (S01E11E12)
		{Name: "065 Multi-episode release with no space between series title and season (S01E11E12)", IgnoreCase: true, Expr: `(?:.*(?:^))(?<title>.*?)S(?<season>(?<!\d+)\d{2}(?!\d+))(?:E(?<episode>(?<!\d+)\d{2}(?!\d+)))+`},
		// Multi-episode with single episode numbers (S6.E1-E2, S6.E1E2, S6E1E2, etc)
		{Name: "066 Multi-episode with single episode numbers (S6.E1-E2, S6.E1E2, S6E1E2, etc)", IgnoreCase: true, Expr: `^(?<title>.+?)[-_. ]S(?<season>(?<!\d+)(?:\d{1,2}|\d{4})(?!\d+))(?:[-_. ]?[ex]?(?<episode>(?<!\d+)\d{1,2}(?!\d+)))+`},
		// Single or multi episode releases with multiple titles, each followed by season and episode numbers in brackets
		{Name: "067 Single or multi episode releases with multiple titles, each followed by season and episode numbers in brackets", IgnoreCase: true, Expr: `^(?<title>.*?)[ ._]\(S(?<season>(?<!\d+)\d{1,2}(?!\d+))(?:\W|_)?E?[ ._]?(?<episode>(?<!\d+)\d{1,2}(?!\d+))(?:-(?<episode>(?<!\d+)\d{1,2}(?!\d+)))?\)(?:[ ._]\/[ ._])(?<title>.*?)[ ._]\(`},
		// Multi-episode with episodes in brackets (Series Title (S01E11E12) or Series Title (S1E11-12) or Series Title (S1E1-3 of 12))
		{Name: "068 Multi-episode with episodes in brackets (Series Title (S01E11E12) or Series Title (S1E11-12) or Series Title (S1E1-3 of 12))", IgnoreCase: true, Expr: `(?:.*(?:^))(?<title>.*?)[-._ ]+\(S(?<season>(?<!\d+)\d{1}(?!\d+))(?:[E-]{1,2}(?<episode>(?<!\d+)\d{1,2}(?!\d+)))+([._ ]+of[._ ]+[\dx]+)?\)`},
		// Single episode season or episode S1E1 or S1-E1 or S1.Ep1 or S01.Ep.01
		{Name: "069 Single episode season or episode S1E1 or S1-E1 or S1.Ep1 or S01.Ep.01", IgnoreCase: true, Expr: `(?:.*(?:\"|^))(?<title>.*?)(?:\W?|_)S(?<season>(?<!\d+)\d{1,2}(?!\d+))(?:\W|_)?Ep?[ ._]?(?<episode>(?<!\d+)\d{1,2}(?!\d+))`},
		// 3 digit season S010E05
		{Name: "070 3 digit season S010E05", IgnoreCase: true, Expr: `(?:.*(?:\"|^))(?<title>.*?)(?:\W?|_)S(?<season>(?<!\d+)\d{3}(?!\d+))(?:\W|_)?E(?<episode>(?<!\d+)\d{1,2}(?!\d+))`},
		// Separated season and episode numbers S01 - E01
		{Name: "071 Separated season and episode numbers S01 - E01", IgnoreCase: true, Expr: `^(?<title>.+?)(?:_|-|\s|\.)+S(?<season>\d{2}(?!\d+))(\W-\W)E(?<episode>(?<!\d+)\d{2}(?!\d+))(?!\\)`},
		// Season and episode numbers in square brackets (single and multi-episode)
		// Series Title - [02x01] - Episode 1
		// Series Title - [02x01x02] - Episode 1
		{Name: "072 Season and episode numbers in square brackets (single and multi-episode); Series Title - [02x01] - Episode 1; Series Title - [02x01x02] - Episode 1", IgnoreCase: true, Expr: `^(?<title>.+?)?(?:[-_\W](?<![()\[!]))+\[(?:s)?(?<season>(?<!\d+)\d{1,2})(?:(?:[ex])(?<episode>\d{2}))(?:(?:[-ex]){1,2}(?<episode>\d{2}))*\].+?(?:\.|$)`},
		// Anime - Title with season number - Absolute Episode Number (Title S01 - EP14)
		{Name: "073 Anime - Title with season number - Absolute Episode Number (Title S01 - EP14)", IgnoreCase: true, Expr: `^(?<title>.+?S\d{1,2})[-_. ]{3,}(?:EP)?(?<absoluteepisode>\d{2,3}(\.\d{1,2})?(?!\d+|[-]))`},
		// Anime - French titles with single episode numbers, with or without leading sub group ([RlsGroup] Title - Episode 1)
		{Name: "074 Anime - French titles with single episode numbers, with or without leading sub group ([RlsGroup] Title - Episode 1)", IgnoreCase: true, Expr: `^(?:\[(?<subgroup>.+?)\][-_. ]?)?(?<title>.+?)[-_. ]+?(?:Episode[-_. ]+?)(?<absoluteepisode>\d{1}(\.\d{1,2})?(?!\d+))`},
		// Anime - Absolute episode number in square brackets
		{Name: "075 Anime - Absolute episode number in square brackets", IgnoreCase: true, Expr: `^(?:\[(?<subgroup>.+?)\][-_. ]?)(?<title>.+?)[-_. ]+?\[(?<absoluteepisode>\d{2,3}(\.\d{1,2})?(?!\d+))\]`},
		// Japanese variety shows with leading date
		{Name: "076 Japanese variety shows with leading date", IgnoreCase: true, Expr: `^(?<airyear>\d{2})(?<airmonth>[0-1][0-9])(?<airday>[0-3][0-9])(?![-_. ]+[0-3][0-9])[-_. ](?<title>.+?)[-_. ](?:Season[-_. ]?(?<season>\d{1,2})[-_. ])?(?:ep|#)(?<episode>\d{2,3})`},
		// Season only releases followed by year
		{Name: "077 Season only releases followed by year", IgnoreCase: true, Expr: `^(?<title>.+?)[-_. ]+?(?:S|Season|Saison|Series|Stagione)[-_. ]?(?<season>\d{1,2}(?=[-_. ]\d{4}[-_. ]+))(?<extras>EXTRAS|SUBPACK)?(?!\\)`},
		// Season only releases
		{Name: "078 Season only releases", IgnoreCase: true, Expr: `^(?<title>.+?)[-_. ]+?(?:S|Season|Saison|Series|Stagione)[-_. ]?(?<season>\d{1,2}(?![-_. ]?\d+))(?:[-_. ]|$)+(?<extras>EXTRAS|SUBPACK)?(?!\\)`},
		// 4 digit season only releases
		{Name: "079 4 digit season only releases", IgnoreCase: true, Expr: `^(?<title>.+?)[-_. ]+?(?:S|Season|Saison|Series|Stagione)[-_. ]?(?<season>\d{4}(?![-_. ]?\d+))(\W+|_|$)(?<extras>EXTRAS|SUBPACK)?(?!\\)`},
		// Spanish tracker releases
		{Name: "080 Spanish tracker releases", IgnoreCase: true, Expr: `^(?<title>.+?)(?:(?:[-_. ]+?Temporada.+?|\[.+?\])\[Cap)(?:[-_. ]+(?<season>(?<!\d+)\d{1,2})(?<episode>(?<!e|x)(?:[1-9][0-9]|[0][1-9])))+(?:\])`},
		// Supports 103/113 naming
		{Name: "081 Supports 103/113 naming", IgnoreCase: true, Expr: `^(?<title>.+?)?(?:(?:[_.-](?<![()\[!]))+(?<season>(?<!\d+)[1-9])(?<episode>[1-9][0-9]|[0][1-9])(?![a-z]|\d+))+(?:[_.]|$)`},
		// 4 digit episode number
		// Episodes without a title, Single (S01E05, 1x05) AND Multi (S01E04E05, 1x04x05, etc)
		{Name: "082 4 digit episode number; Episodes without a title, Single (S01E05, 1x05) AND Multi (S01E04E05, 1x04x05, etc)", IgnoreCase: true, Expr: `^(?:S?(?<season>(?<!\d+)\d{1,2}(?!\d+))(?:(?:\-|[ex]|\W[ex]|_){1,2}(?<episode>\d{4}(?!\d+|i|p)))+)(\W+|_|$)(?!\\)`},
		// 4 digit episode number
		// Episodes with a title, Single episodes (S01E05, 1x05, etc) & Multi-episode (S01E05E06, S01E05-06, S01E05 E06, etc)
		{Name: "083 4 digit episode number; Episodes with a title, Single episodes (S01E05, 1x05, etc) & Multi-episode (S01E05E06, S01E05-06, S01E05 E06, etc)", IgnoreCase: true, Expr: `^(?<title>.+?)(?:(?:[-_\W](?<![()\[!]|\d{1,2}-))+S?(?<season>(?<!\d+)\d{1,2}(?!\d+))(?:(?:\-|[ex]|\W[ex]|_){1,2}(?<episode>\d{4}(?!\d+|i|p)))+)\W?(?!\\)`},
		// Turkish tracker releases (01 BLM, 3. Blm, 04.Bolum, etc)
		{Name: "084 Turkish tracker releases (01 BLM, 3. Blm, 04.Bolum, etc)", IgnoreCase: true, Expr: `^(?<title>.+?)[_. ](?<absoluteepisode>\d{1,4})(?:[_. ]+)(?:BLM|B[oö]l[uü]m)`},
		// Episodes with airdate (04.28.2018)
		{Name: "085 Episodes with airdate (04.28.2018)", IgnoreCase: true, Expr: `^(?<title>.+?)?\W*(?<ambiguousairmonth>[0-1][0-9])[-_. ]+(?<ambiguousairday>[0-3][0-9])[-_. ]+(?<airyear>\d{4})(?!\d+)`},
		// Episodes with airdate (28.04.2018)
		{Name: "086 Episodes with airdate (28.04.2018)", IgnoreCase: true, Expr: `^(?<title>.+?)?\W*(?<ambiguousairday>[0-3][0-9])[-_. ]+(?<ambiguousairmonth>[0-1][0-9])[-_. ]+(?<airyear>\d{4})(?!\d+)`},
		// Episodes with airdate (20180428)
		{Name: "087 Episodes with airdate (20180428)", IgnoreCase: true, Expr: `^(?<title>.+?)?\W*(?<!\d+)(?<airyear>\d{4})(?<airmonth>[0-1][0-9])(?<airday>[0-3][0-9])(?!\d+)`},
		// Anime - Title Absolute Episode Number (E195 or E1206)
		{Name: "088 Anime - Title Absolute Episode Number (E195 or E1206)", IgnoreCase: true, Expr: `^(?:\[(?<subgroup>.+?)\][-_. ]?)?(?<title>.+?)(?:(?:_|-|\s|\.)+(?:e|ep)(?<absoluteepisode>(\d{3}|\d{4})(\.\d{1,2})?))+[-_. ].*?(?<hash>[(\[][0-9A-F]{8}[)\]])?$`},
		// Daily episodes that use short month format instead of number
		{Name: "089 Daily episodes that use short month format instead of number", IgnoreCase: true, Expr: `^(?<title>.+?)[-_. ]+(?<airday>[1-2]\d|3[01]|[1-9])(?:th|st|rd)[-_. ](?<shortairmonth>jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[-_. ](?<airyear>19[4-9]\d|20\d\d)`},
		// Supports 1103/1113 naming
		{Name: "090 Supports 1103/1113 naming", IgnoreCase: true, Expr: `^(?<title>.+?)?(?:(?:[-_. ](?<![()\[!]))*(?<!\d{1,2}-)(?<season>(?<!\d+|\(|\[|e|x)\d{2})(?<episode>(?<!e|x)(?:[1-9][0-9]|[0][1-9])(?!p|i|\d+|\)|\]|\W\d+|\W(?:e|ep|x)\d+)))+([-_. ]+|$)(?!\\)`},
		// Dutch/Flemish release titles
		{Name: "091 Dutch/Flemish release titles", IgnoreCase: true, Expr: `^(?<title>.+?)[-_. ](?:Se\.(?<season>(?<!\d+)(?:\d{1,2}|\d{4})(?!\d+))(?:(?:[-_ ]?afl\.)(?<episode>\d{1,3}(?!\d+))(?:(?:[-]|[-_ ]en[-_ ])(?<episode>\d{1,3}(?!\d+)))*))`},
		// Episodes with single digit episode number (S01E1, S01E5E6, etc)
		{Name: "092 Episodes with single digit episode number (S01E1, S01E5E6, etc)", IgnoreCase: true, Expr: `^(?<title>.*?)(?:(?:[-_\W](?<![()\[!]))+S?(?<season>(?<!\d+)\d{1,2}(?!\d+))(?:(?:\-|[ex]){1,2}(?<episode>\d{1}))+)+(\W+|_|$)(?!\\)`},
		// iTunes Season 1\05 Title (Quality).ext
		{Name: "093 iTunes Season 1\\05 Title (Quality).ext", IgnoreCase: true, Expr: `^(?:Season(?:_|-|\s|\.)(?<season>(?<!\d+)\d{1,2}(?!\d+)))(?:_|-|\s|\.)(?<episode>(?<!\d+)\d{1,2}(?!\d+))`},
		// iTunes 1-05 Title (Quality).ext
		{Name: "094 iTunes 1-05 Title (Quality).ext", IgnoreCase: true, Expr: `^(?:(?<season>(?<!\d+)(?:\d{1,2})(?!\d+))(?:-(?<episode>\d{2,3}(?!\d+))))`},
		// Mini-Series, treated as season 1, episodes are labelled as Part01, Part 01, Part.1
		{Name: "095 Mini-Series, treated as season 1, episodes are labelled as Part01, Part 01, Part.1", IgnoreCase: true, Expr: `^(?<title>.+?)(?:\W+(?:(?:(?<!\()Part\W?|(?<!\d+\W+)e)(?<episode>\d{1,2}(?!\d+|\))))+)`},
		// Mini-Series, treated as season 1, episodes are labelled as Part One/Two/Three/...Nine, Part.One, Part_One
		{Name: "096 Mini-Series, treated as season 1, episodes are labelled as Part One/Two/Three/...Nine, Part.One, Part_One", IgnoreCase: true, Expr: `^(?<title>.+?)(?:\W+(?:Part[-._ ](?<episode>One|Two|Three|Four|Five|Six|Seven|Eight|Nine)(?>[-._ ])))`},
		// Anime Range - Title Absolute Episode Number (ep01-12)
		{Name: "097 Anime Range - Title Absolute Episode Number (ep01-12)", IgnoreCase: true, Expr: `^(?:\[(?<subgroup>.+?)\][-_. ]?)?(?<title>.+?)(?:_|\s|\.)+(?:e|ep)(?<absoluteepisode>\d{2,3}(\.\d{1,2})?)-(?<absoluteepisode>(?<!\d+)\d{1,2}(\.\d{1,2})?(?!\d+|-)).*?(?<hash>[(\[][0-9A-F]{8}[)\]])?$`},
		// Anime - Title Absolute Episode Number (e66)
		{Name: "098 Anime - Title Absolute Episode Number (e66)", IgnoreCase: true, Expr: `^(?:\[(?<subgroup>.+?)\][-_. ]?)?(?<title>.+?)(?:(?:_|-|\s|\.)+(?:e|ep)(?<absoluteepisode>\d{2,4}(\.\d{1,2})?))+[-_. ].*?(?<hash>[(\[][0-9A-F]{8}[)\]])?$`},
		// Anime - Title Episode Absolute Episode Number (Series Title Episode 01)
		{Name: "099 Anime - Title Episode Absolute Episode Number (Series Title Episode 01)", IgnoreCase: true, Expr: `^(?<title>.+?)[-_. ](?:Episode)(?:[-_. ]+(?<absoluteepisode>(?<!\d+)\d{2,3}(\.\d{1,2})?(?!\d+)))+.*?(?<hash>[(\[][0-9A-F]{8}[)\]])?$`},
		// Anime Range - Title Absolute Episode Number (1 or 2 digit absolute episode numbers in a range, 1-10)
		{Name: "100 Anime Range - Title Absolute Episode Number (1 or 2 digit absolute episode numbers in a range, 1-10)", IgnoreCase: true, Expr: `^(?:\[(?<subgroup>.+?)\][-_. ]?)?(?<title>.+?)[_. ]+(?<absoluteepisode>(?<!\d+)\d{1,2}(\.\d{1,2})?(?!\d+))-(?<absoluteepisode>(?<!\d+)\d{1,2}(\.\d{1,2})?(?!\d+|-)).*?(?<hash>[(\[][0-9A-F]{8}[)\]])?$`},
		// Anime - Title Episode/Episodio Absolute Episode Number
		{Name: "101 Anime - Title Episode/Episodio Absolute Episode Number", IgnoreCase: true, Expr: `^(?:\[(?<subgroup>.+?)\][-_. ]?)?(?<title>.+?)[-_. ]+(?:Episode|Episodio)(?:[-_. ]+(?<absoluteepisode>(?<!\d+)\d{2,4}(\.\d{1,2})?(?!\d+|[ip])))+.*?(?<hash>[(\[][0-9A-F]{8}[)\]])?$`},
		// Anime - Title [Absolute Episode Number] from AniLibriaTV
		{Name: "102 Anime - Title [Absolute Episode Number] from AniLibriaTV", IgnoreCase: true, Expr: `^(?:\[(?<subgroup>.+?)\][-_. ]?)?(?<title>.+?)(?:[-_. ]\[)(?:(?:-?)(?<absoluteepisode>(?<!\d+)\d{2,3}(\.\d{1,2})?(?!\d+|[ip])))+(?:\][-_. ]).*?(?<hash>[(\[][0-9A-F]{8}[)\]])?$`},
		// Simple season releases in the format 'Series (year) - Temporada season'
		{Name: "103 Simple season releases in the format 'Series (year) - Temporada season'", IgnoreCase: true, Expr: `^(?<title>.+?)[_. ]-[_. ](?:Temporada)[-_. ]?(?<season>\d{1,2}(?![_. ]?\d+))(?:[_. ]|$)+(?<extras>EXTRAS|SUBPACK)?(?!\\)`},
		// Anime - Title Absolute Episode Number
		{Name: "104 Anime - Title Absolute Episode Number", IgnoreCase: true, Expr: `^(?:\[(?<subgroup>.+?)\][-_. ]?)?(?<title>.+?)(?:[-_. ]+(?<absoluteepisode>(?<!\d+)\d{2,4}(\.\d{1,2})?(?!\d+|[ip])))+.*?(?<hash>[(\[][0-9A-F]{8}[)\]])?$`},
		// Anime - Title {Absolute Episode Number}
		{Name: "105 Anime - Title {Absolute Episode Number}", IgnoreCase: true, Expr: `^(?:\[(?<subgroup>.+?)\][-_. ]?)?(?<title>.+?)(?:(?:[-_\W](?<![()\[!]))+(?<absoluteepisode>(?<!\d+)\d{2,3}(\.\d{1,2})?(?!\d+|[ip])))+.*?(?<hash>[(\[][0-9A-F]{8}[)\]])?$`},
		// Extant, terrible multi-episode naming (extant.10708.hdtv-lol.mp4)
		{Name: "106 Extant, terrible multi-episode naming (extant.10708.hdtv-lol.mp4)", IgnoreCase: true, Expr: `^(?<title>.+?)[-_. ](?<season>[0]?\d?)(?:(?<episode>\d{2}){2}(?!\d+))[-_. ]`},
		// Episodes without a title, Single episode numbers (S1E1, 1x1)
		{Name: "107 Episodes without a title, Single episode numbers (S1E1, 1x1)", IgnoreCase: true, Expr: `^(?:S?(?<season>(?<!\d+)(?:\d{1,2}|\d{4})(?!\d+))(?:(?:[-_ ]?[ex])(?<episode>\d{1}(?!\d+))))`},
		// Anime OVA special
		{Name: "108 Anime OVA special", IgnoreCase: true, Expr: `^\[(?<subgroup>.+?)\][-_. ]?(?<title>.+?)(?:[-_. ]+(?<special>special|ova|ovd|ncop|nced)).*?(?<hash>[(\[][0-9A-F]{8}[)\]])?(?:$|\.mkv)`},
		// Episodes with a title, 3 digit season number, Single episodes (S001E05, 1x05, etc) & Multi-episode (S001E05E06, S001E05-06, S001E05 E06, etc)
		{Name: "109 Episodes with a title, 3 digit season number, Single episodes (S001E05, 1x05, etc) & Multi-episode (S001E05E06, S001E05-06, S001E05 E06, etc)", IgnoreCase: true, Expr: `^(?<title>.+?)(?:(?:[-_\W](?<![()\[!]))+S?(?<season>(?<!\d+)(?:\d{3})(?!\d+))(?:[ex]|\W[ex]){1,2}(?<episode>\d{2,3}(?!\d+))(?:(?:\-|[ex]|\W[ex]|_){1,2}(?<episode>\d{2,3}(?!\d+)))*)(?:[-_. ]|$)`},
	}
}
