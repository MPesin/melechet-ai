// Package web embeds the built frontend so the backend serves it from the
// same origin as the API.
package web

import "embed"

//go:embed all:dist
var Dist embed.FS
