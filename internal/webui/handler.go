// Package webui serves the built workspace without owning API routes.
package webui

import (
	"bytes"
	"context"
	"fmt"
	"html"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

const (
	// DefaultDirectory is the production frontend asset directory relative to Briquettes.
	DefaultDirectory = "web/dist"
	shellName        = "index.html"
	appearancePath   = "/appearance.js"
	palettePath      = "/palette.css"
	faviconPath      = "/favicon.svg"
	manifestPath     = "/manifest.json"
	iconPrefix       = "/icons/"
	assetPrefix      = "/assets/"
	assetCachePolicy = "public, max-age=31536000, immutable"
	shellCachePolicy = "no-cache"
	revalidatedCache = "no-cache"
	workItemsPath    = "/work-items"
	agentsPath       = "/agents"
	shellHeadTag     = "</head>"
)

type browserSessionKey struct{}
type sessionMetadata struct {
	id      int64
	login   string
	expires time.Time
}

// WithSession supplies the shell with the current user's identity and session expiry.
func WithSession(ctx context.Context, id int64, login string, expires time.Time) context.Context {
	return context.WithValue(ctx, browserSessionKey{}, sessionMetadata{id: id, login: login, expires: expires})
}

// New serves built assets and recognized application deep links from files.
// Missing assets and non-UI paths return 404; no directory listings are exposed.
// The caller retains ownership of files and the surrounding API routing.
func New(files fs.FS) http.Handler {
	return newHandler(files, func(w http.ResponseWriter, r *http.Request) {
		serveShell(files, w, r)
	})
}

func newHandler(files fs.FS, document http.HandlerFunc) http.Handler {
	assets := http.FileServerFS(files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		cleaned := path.Clean(r.URL.Path)
		if cachePolicy := assetPolicy(cleaned); cachePolicy != "" {
			info, err := fs.Stat(files, strings.TrimPrefix(cleaned, "/"))
			if err != nil || info.IsDir() {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Cache-Control", cachePolicy)
			assets.ServeHTTP(w, r)
			return
		}
		if !IsWorkspacePath(cleaned) {
			http.NotFound(w, r)
			return
		}
		document(w, r)
	})
}

func assetPolicy(cleaned string) string {
	switch cleaned {
	case appearancePath, palettePath, faviconPath, manifestPath:
		return revalidatedCache
	}
	switch {
	case strings.HasPrefix(cleaned, iconPrefix):
		return revalidatedCache
	case strings.HasPrefix(cleaned, assetPrefix):
		return assetCachePolicy
	default:
		return ""
	}
}

func serveShell(files fs.FS, w http.ResponseWriter, r *http.Request) {
	body, err := fs.ReadFile(files, shellName)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if user, ok := r.Context().Value(browserSessionKey{}).(sessionMetadata); ok {
		body = withSessionMetadata(body, user)
	} else {
		w.Header().Set("Cache-Control", shellCachePolicy)
	}
	if r.Method != http.MethodHead {
		_, _ = w.Write(body)
	}
}

func withSessionMetadata(body []byte, user sessionMetadata) []byte {
	metadata := fmt.Sprintf(
		`<meta name="briquettes-user-id" content="%d"><meta name="briquettes-user-login" content="%s"><meta name="briquettes-session-expiry" content="%d">`,
		user.id, html.EscapeString(user.login), user.expires.UnixMilli(),
	)
	return bytes.Replace(body, []byte(shellHeadTag), []byte(metadata+shellHeadTag), 1)
}

// IsWorkspacePath identifies application documents for both hosting and browser authentication.
// Assets and API paths are excluded; callers may supply an uncleaned URL path.
func IsWorkspacePath(value string) bool {
	clean := path.Clean(value)
	return clean == "/" || clean == workItemsPath || strings.HasPrefix(clean, workItemsPath+"/") ||
		clean == agentsPath || strings.HasPrefix(clean, agentsPath+"/") || clean == "/repositories" || clean == "/teams" || strings.HasPrefix(clean, "/teams/")
}
