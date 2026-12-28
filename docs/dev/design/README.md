# UI design

The visual design was delivered as a package (stylesheet + prototype screens) and is
integrated into the templ views.

| File | Role |
| --- | --- |
| `internal/web/views/static/arrgo.css` | The design's stylesheet, **unchanged** (source of truth for tokens, element styles and the documented classes). Replace it as a whole when the design is updated. |
| `internal/web/views/static/app.css` | Small additions for server-rendered pages: one form per action (inline forms), filter groups built from links, `[hidden]`, bare tables. |
| `internal/web/views/static/arrgo.js` | Theme switch (Light / Dark / System, stored in the browser), `/` to focus the search, dropdown menus, keyboard navigation of live search results, `data-confirm`. |
| `internal/web/views/static/logo.svg` | arrgo's mark (favicon). The header and the login card draw the same mark inline (`logoMark` in `layout.templ`) next to the name "arr**go**" ("go" in the accent colour; styles in `app.css`). The mark: a lowercase "a" on the accent tile with speed lines behind it. |
| `screens-reference/*.dc.html` | The prototype screens (markup reference; sample data is invented). |

## How the views use it

- Layout (`layout.templ`): `.hdr` header with brand, search (`.search-wrap`, live results in
  `.dd` through htmx `/ui/search`), theme switch and user menu; `.nav` main menu with
  `aria-current`; `.subnav` for Activity (Queue, Wanted, History, Blocklist), restyled in `app.css` as a tab bar of its own (card,
  15px tabs, current tab tinted with the accent and underlined; full width on phones), and `.pills`
  for the Settings sections; `.ftr` footer. Login and setup use `body.auth` + `.auth-card`.
- Statuses: `StatusClass` in `ui.templ` maps library and job states to `st-ok/miss/dl/upg/off`.
- Libraries: `.posters` grid (`.square` for music) or a list (`?view=list`), `table.stack` turns
  tables into cards on phones (secondary cells carry `data-label`).
- Pages keep semantic HTML: the stylesheet styles elements first.

Settings sections carry a line icon (`settingsIcons` in `views/settingsicons.go`, 24×24, stroke in the
text colour): in each `.pills` link and, on an accent tile (`.sicon-tile`), in each card of the
settings index.

Download sources reuse the tiles (`.ptile.off` greys a kind without sources) with the logos of
`static/sources/<type>.svg`; `.shead`, `.skind` and `.note` in `app.css` are the kind's header, the kind
cell of the tables and the notes of what a kind still needs.

Media servers reuse the tiles too: one per server type with its mark from
`static/mediaservers/<type>.svg` (Jellyfin, Emby, Plex, Kodi; marks drawn for arrgo in each one's
colours, replaceable by official SVGs), green when one is connected, grey when none is added; the
mark also goes next to each server of the list and in the breadcrumb of its form.

Metadata providers: `.ptiles` / `.ptile` (square tiles, `.on` green, amber otherwise) and `.ppanel` in
`app.css`; logos in `static/providers/<provider>.svg` (marks drawn for arrgo, replaceable by official SVGs).

Release dates: `.countries` (the grid of country checkboxes in Settings → General) and `.cflag` (the emoji
flag next to a calendar date when several countries are shown) in `app.css`. Releases not in the library:
`.ev.notlib` and `tr.notlib` (dimmed, italics in the month grid), and the **All releases / My library** `.seg`.

Setup folder browser: the prototype's **Browse** button and `.fs` panel, filled by htmx from
`/setup/browse` (picking a folder replaces the row's input out of band).

Prototype features not implemented yet: the initial scan progress page, a per-account default page, week view of the calendar, drag to
reorder qualities and custom format scores.
