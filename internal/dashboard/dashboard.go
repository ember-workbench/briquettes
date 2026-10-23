// Package dashboard serves the read-only observation UI without a frontend runtime.
package dashboard

import (
	"bytes"
	"embed"
	"net/http"
	"time"
)

const (
	RootPath    = "/"
	RootPattern = http.MethodGet + " /{$}"
	Path        = "/dashboard"
)

//go:embed static/*
var assets embed.FS

var assetNames = map[string]string{
	RootPath: "index.html",
	Path:     "index.html", Path + "/": "index.html", Path + "/style.css": "style.css",
	Path + "/app.mjs": "app.mjs", Path + "/state.mjs": "state.mjs", Path + "/render.mjs": "render.mjs",
	Path + "/output.mjs": "output.mjs",
}

func PublicPath(path string) bool { _, ok := assetNames[path]; return ok }

func NewHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name, ok := assetNames[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		body, err := assets.ReadFile("static/" + name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
		http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(body))
	})
}
