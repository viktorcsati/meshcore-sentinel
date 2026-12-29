package api

import (
	"io/fs"
	"net/http"

	"github.com/viktorcsati/meshcore-sentinel/internal/api/static"
)

// dashboardHandler returns an http.Handler that serves the embedded static
// assets (index.html and any future files) from internal/api/static.
// It uses fs.Sub to scope the FS to the root of the embedded directory so
// that GET / maps directly to index.html.
func dashboardHandler() http.Handler {
	sub, err := fs.Sub(static.FS, ".")
	if err != nil {
		// fs.Sub on an embed.FS with "." should never fail; panic as a safety net.
		panic("dashboard: failed to create sub FS: " + err.Error())
	}
	return http.FileServer(http.FS(sub))
}
