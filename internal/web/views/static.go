package views

import "embed"

// Static sirve CSS y JS embebidos en el binario.
// Descargar htmx.min.js a static/ (versión fijada) en `make assets`.
//
//go:embed static
var Static embed.FS
