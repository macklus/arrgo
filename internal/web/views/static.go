package views

import "embed"

// Static serves the JS embedded in the binary. htmx.min.js (pinned version) is
// downloaded into static/ by `make assets`; "all:" keeps .gitkeep so the build
// works before that.
//
//go:embed all:static
var Static embed.FS
