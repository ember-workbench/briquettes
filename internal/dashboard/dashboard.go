// Package dashboard serves the read-only observation UI without a frontend runtime.
package dashboard

import (
	"bytes"
	"embed"
	"net/http"
	"strings"
	"time"

	"github.com/ember-workbench/briquettes/internal/execution"
)

const (
	RootPath             = "/"
	RootPattern          = http.MethodGet + " /{$}"
	Path                 = "/dashboard"
	RepositoriesRootPath = "/repositories"
	RepositoriesPath     = RepositoriesRootPath + "/"
)

//go:embed static/*
var assets embed.FS

var assetNames = map[string]string{
	RootPath: "index.html",
	Path:     "index.html", Path + "/": "index.html", Path + "/style.css": "style.css",
	Path + "/app.mjs": "app.mjs", Path + "/state.mjs": "state.mjs", Path + "/render.mjs": "render.mjs",
	Path + "/viewport.mjs":   "viewport.mjs",
	Path + "/refresh.mjs":    "refresh.mjs",
	Path + "/follow.mjs":     "follow.mjs",
	Path + "/output.mjs":     "output.mjs",
	Path + "/routes.mjs":     "routes.mjs",
	Path + "/submission.mjs": "submission.mjs",
}

func PublicPath(path string) bool {
	if _, ok := assetNames[path]; ok {
		return true
	}
	return repositoryView(path)
}

func repositoryView(path string) bool {
	if !strings.HasPrefix(path, RepositoriesPath) {
		return false
	}
	parts := strings.Split(strings.TrimPrefix(path, RepositoriesPath), "/")
	if !execution.ValidID(parts[0]) {
		return false
	}
	return len(parts) == 1 || (len(parts) == 2 && parts[1] == "runs") || (len(parts) == 3 && parts[1] == "runs" && execution.ValidID(parts[2]))
}

func NewHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name, ok := assetNames[r.URL.Path]
		if !ok && repositoryView(r.URL.Path) {
			name = "index.html"
			ok = true
		}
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
