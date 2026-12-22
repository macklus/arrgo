package views

import (
	"context"
	"io"

	"github.com/a-h/templ"
)

// settingsIcons are the line icons of the settings sections (24×24, drawn with the text
// colour), by the section's address.
var settingsIcons = map[string]string{
	"/settings/general":      `<path d="M4 21v-7M4 10V3M12 21v-9M12 8V3M20 21v-5M20 12V3M1 14h6M9 8h6M17 16h6"/>`,
	"/settings/profiles":     `<circle cx="12" cy="8" r="6"/><path d="M15.5 13 17 22l-5-3-5 3 1.5-9"/>`,
	"/settings/roots":        `<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>`,
	"/settings/providers":    `<ellipse cx="12" cy="5" rx="8" ry="3"/><path d="M4 5v14c0 1.7 3.6 3 8 3s8-1.3 8-3V5"/><path d="M4 12c0 1.7 3.6 3 8 3s8-1.3 8-3"/>`,
	"/settings/sources":      `<path d="M4.9 19.1a10 10 0 0 1 0-14.2M7.8 16.2a6 6 0 0 1 0-8.4M16.2 7.8a6 6 0 0 1 0 8.4M19.1 4.9a10 10 0 0 1 0 14.2"/><circle cx="12" cy="12" r="2"/>`,
	"/settings/clients":      `<path d="M12 3v12M7 10l5 5 5-5M5 21h14"/>`,
	"/settings/mediaservers": `<rect x="2" y="6" width="20" height="13" rx="2"/><path d="m17 2-5 4-5-4"/>`,
	"/settings/lists":        `<path d="M3 6h12M3 12h12M3 18h8M18 15v6M15 18h6"/>`,
	"/settings/exclusions":   `<circle cx="12" cy="12" r="9"/><path d="m5.7 5.7 12.6 12.6"/>`,
	"/settings/parsing":      `<path d="m8 6-6 6 6 6M16 6l6 6-6 6"/>`,
	"/settings/packs":        `<path d="M21 8 12 3 3 8v8l9 5 9-5z"/><path d="m3 8 9 5 9-5M12 13v8"/>`,
	"/settings/notifiers":    `<path d="M6 8a6 6 0 0 1 12 0c0 7 3 9 3 9H3s3-2 3-9"/><path d="M10.3 21a1.9 1.9 0 0 0 3.4 0"/>`,
	"/settings/health":       `<path d="M19 14c1.5-1.5 3-3.2 3-5.5A5.5 5.5 0 0 0 16.5 3c-1.8 0-3 .5-4.5 2-1.5-1.5-2.7-2-4.5-2A5.5 5.5 0 0 0 2 8.5c0 2.3 1.5 4 3 5.5l7 7z"/><path d="M3.2 12H9l1-2 2 4 1-2h7.8"/>`,
	"/settings/backups":      `<rect x="2" y="4" width="20" height="5" rx="1"/><path d="M4 9v9a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V9M10 13h4"/>`,
	"/settings/users":        `<circle cx="9" cy="8" r="4"/><path d="M2 21v-1a6 6 0 0 1 12 0v1M16 3.1a4 4 0 0 1 0 7.8M22 21v-1a6 6 0 0 0-4-5.6"/>`,
	"/library":               `<path d="M14.7 6.3a1 1 0 0 0 0 1.4l1.6 1.6a1 1 0 0 0 1.4 0l3.8-3.8a6 6 0 0 1-7.9 7.9l-6.9 6.9a2.1 2.1 0 0 1-3-3l6.9-6.9a6 6 0 0 1 7.9-7.9z"/>`,
}

// settingsIcon draws the icon of a settings section (nothing for an unknown one). The markup is
// the constant above, never user data.
func settingsIcon(href string) templ.Component {
	return templ.ComponentFunc(func(_ context.Context, w io.Writer) error {
		body, ok := settingsIcons[href]
		if !ok {
			return nil
		}
		_, err := io.WriteString(w, `<svg class="sicon" viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">`+body+`</svg>`)
		return err
	})
}
