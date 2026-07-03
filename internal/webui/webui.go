// Package webui embeds and serves the console's static single-page UI.
// The SPA uses hash-based routing, so a plain file server suffices — every
// UI route loads "/" and the fragment is handled client-side.
package webui

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed static
var staticFS embed.FS

// Handler serves the embedded UI rooted at "/".
func Handler() http.Handler {
	sub, err := fs.Sub(staticFS, "static")
	if err != nil {
		// The subdirectory is fixed at compile time; failure here means the
		// embed directive and this path diverged, which is a build bug.
		panic(err)
	}
	return http.FileServerFS(sub)
}
