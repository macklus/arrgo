# Quality profiles

A profile is an **ordered list of qualities** (lowest → highest) plus bounds:

| Field | Meaning |
| --- | --- |
| `qualities` | Allowed qualities, lowest first. |
| `min` | Lowest quality grabbed. Empty = first of the list. |
| `max` | Highest quality grabbed. Empty = last of the list. |
| `cutoff` | Once a file reaches it, no more upgrades. Empty = `max`. |
| `upgrades` | Whether to replace an existing file with a better one. |

Rules:

- **No file yet**: any quality in `[min, max]` is accepted.
- **Upgrade**: only when the candidate is strictly higher, ≤ `max`, and the current file is below the cutoff.
- **Same quality**: only a PROPER/REPACK replaces it.

## Scales

- Video: `SDTV < DVD < HDTV-720p < WEBRip-720p < WEBDL-720p < Bluray-720p < HDTV-1080p < WEBRip-1080p < WEBDL-1080p < Bluray-1080p < Remux-1080p < HDTV-2160p < WEBRip-2160p < WEBDL-2160p < Bluray-2160p < Remux-2160p`
- Music: `MP3-192 < MP3-320 < FLAC < FLAC-24bit`
- Books: `pdf < mobi < azw3 < epub`

## Extras

| Field | Meaning |
| --- | --- |
| `sizes` | Per quality `min`/`max` in MB per minute of runtime (video) or MB in total (music, books). |
| `delay_minutes` | Wait this long after the first candidate appears before grabbing a release below the cutoff. |
| `prefer.languages` | Audio languages (`es`, `en`…; earlier = better). Releases in them rank above any quality, `multi` ones next; an upgrade must be in one of them. Empty: the library language (Settings → General). See [From the download to the library](library.md#from-the-download-to-the-library). |
| `prefer.codecs`, `prefer.groups` | Tie-break between releases of the same quality (earlier = better). |
| `prefer.blocked` | Words that reject a release (e.g. `CAM`, `TS`). |

Example:

```yaml
profiles:
  - name: HD
    kind: movie
    qualities: [WEBDL-720p, Bluray-720p, WEBDL-1080p, Bluray-1080p]
    min: WEBDL-720p
    max: Bluray-1080p
    cutoff: WEBDL-1080p
    upgrades: true
    delay_minutes: 120
    sizes: [{ quality: WEBDL-1080p, min: 5, max: 100 }]
    prefer: { languages: [en], codecs: [x265], blocked: [CAM, TS] }
```

## Managing profiles

Manage profiles in **Settings → General → Quality profiles**: pick the kind (movies, TV, music, books), tick the
allowed qualities of that kind's scale, set min/max/cutoff, size limits, delay and preferences.
Invalid combinations (min above max, cutoff outside the range, limits on qualities that are not
allowed) are rejected with the reason. A profile used by a root folder or a library item cannot be
deleted.

On the very first start arrgo seeds the profiles from `config.yaml`; if there are none, it creates
`HD movies`, `HD TV`, `Lossless` (music) and `Ebooks`. After that the web is the only source.
