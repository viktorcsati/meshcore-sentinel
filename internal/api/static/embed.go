package static

import "embed"

// FS contains the embedded static assets for the dashboard.
// It is used by the HTTP handler in Step #5 (GET /) to serve index.html.
//
//go:embed index.html app.css app.js repeater.js
var FS embed.FS
