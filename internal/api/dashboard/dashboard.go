// Package dashboard serves workflow submission and the observation UI without a frontend runtime.
package dashboard

import (
	"bytes"
	"embed"
	"net/http"
	"strings"
	"time"

	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
)

const (
	// RootPath is the dashboard home URL.
	RootPath = "/"
	// RootPattern is the exact home-page HTTP routing pattern.
	RootPattern = http.MethodGet + " /{$}"
	// Path is the alternate dashboard page URL.
	Path = "/dashboard"
	// RepositoriesRootPath is the configured repository navigation root.
	RepositoriesRootPath = "/repositories"
	// RepositoriesPath prefixes repository and execution navigation URLs.
	RepositoriesPath = RepositoriesRootPath + "/"
	// FaviconPath serves the scalable browser icon.
	FaviconPath = Path + "/favicon.svg"
	// ManifestPath serves the installable web-app manifest.
	ManifestPath = Path + "/manifest.json"
	// IconsPath prefixes generated installable-app icon URLs.
	IconsPath = Path + "/icons/"
	// Apple180Path serves the 180-pixel Apple touch icon.
	Apple180Path = IconsPath + "apple-180.png"
	// Apple167Path serves the 167-pixel Apple touch icon.
	Apple167Path = IconsPath + "apple-167.png"
	// App192Path serves the 192-pixel web-app icon.
	App192Path = IconsPath + "app-192.png"
	// App512Path serves the 512-pixel web-app icon.
	App512Path = IconsPath + "app-512.png"
	// Maskable512Path serves the 512-pixel maskable web-app icon.
	Maskable512Path   = IconsPath + "maskable-512.png"
	manifestMediaType = "application/manifest+json"
)

//go:embed static/*
var assets embed.FS

var assetNames = map[string]string{
	FaviconPath: "favicon.svg", ManifestPath: "manifest.json",
	Apple180Path: "icons/apple-180.png", Apple167Path: "icons/apple-167.png",
	App192Path: "icons/app-192.png", App512Path: "icons/app-512.png", Maskable512Path: "icons/maskable-512.png",
	RootPath: "index.html",
	Path:     "index.html", Path + "/": "index.html", Path + "/style.css": "style.css",
	Path + "/app.mjs": "app.mjs", Path + "/state.mjs": "state.mjs", Path + "/render.mjs": "render.mjs",
	Path + "/viewport.mjs":   "viewport.mjs",
	Path + "/refresh.mjs":    "refresh.mjs",
	Path + "/follow.mjs":     "follow.mjs",
	Path + "/output.mjs":     "output.mjs",
	Path + "/routes.mjs":     "routes.mjs",
	Path + "/submission.mjs": "submission.mjs",
	Path + "/agent-tabs.mjs": "agent-tabs.mjs",
}

// PublicPath reports whether the path belongs to a public dashboard page or static asset.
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
	if !stepcontract.ValidID(parts[0]) {
		return false
	}
	return len(parts) == 1 || (len(parts) == 2 && parts[1] == "executions") || (len(parts) == 3 && parts[1] == "executions" && stepcontract.ValidID(parts[2]))
}

// NewHandler serves embedded dashboard pages and assets with their appropriate content types.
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
		if r.URL.Path == ManifestPath {
			w.Header().Set("Content-Type", manifestMediaType)
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
		http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(body))
	})
}
