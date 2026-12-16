// Package webui serves the built operator application without owning API routes.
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
	DefaultDirectory    = "web/dist"
	shellName           = "index.html"
	faviconPath         = "/favicon.svg"
	manifestPath        = "/manifest.json"
	iconPrefix          = "/icons/"
	assetPrefix         = "/assets/"
	assetCachePolicy    = "public, max-age=31536000, immutable"
	shellCachePolicy    = "no-cache"
	identityCachePolicy = "no-cache"
	workItemsPath       = "/work-items"
	conversationsPath   = "/conversations"
	shellHeadTag        = "</head>"
)

type operatorKey struct{}
type operatorMetadata struct {
	id      int64
	login   string
	expires time.Time
}

// WithOperator supplies the shell with the current operator's identity and session expiry.
func WithOperator(ctx context.Context, id int64, login string, expires time.Time) context.Context {
	return context.WithValue(ctx, operatorKey{}, operatorMetadata{id: id, login: login, expires: expires})
}

// New serves built assets and recognized application deep links from files.
// Missing assets and non-UI paths return 404; no directory listings are exposed.
// The caller retains ownership of files and the surrounding API routing.
func New(files fs.FS) http.Handler {
	assets := http.FileServerFS(files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		cleaned := path.Clean(r.URL.Path)
		isAsset := strings.HasPrefix(cleaned, assetPrefix)
		isIdentity := cleaned == faviconPath || cleaned == manifestPath || strings.HasPrefix(cleaned, iconPrefix)
		if isAsset || isIdentity {
			info, err := fs.Stat(files, strings.TrimPrefix(cleaned, "/"))
			if err != nil || info.IsDir() {
				http.NotFound(w, r)
				return
			}
			cachePolicy := assetCachePolicy
			if isIdentity {
				cachePolicy = identityCachePolicy
			}
			w.Header().Set("Cache-Control", cachePolicy)
			assets.ServeHTTP(w, r)
			return
		}
		if cleaned != "/" && cleaned != conversationsPath && cleaned != workItemsPath && !strings.HasPrefix(cleaned, conversationsPath+"/") && !strings.HasPrefix(cleaned, workItemsPath+"/") {
			http.NotFound(w, r)
			return
		}
		body, err := fs.ReadFile(files, shellName)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if operator, ok := r.Context().Value(operatorKey{}).(operatorMetadata); ok {
			metadata := fmt.Sprintf(
				`<meta name="briquettes-operator" content="%d"><meta name="briquettes-operator-login" content="%s"><meta name="briquettes-session-expiry" content="%d">`,
				operator.id, html.EscapeString(operator.login), operator.expires.UnixMilli(),
			)
			body = bytes.Replace(body, []byte(shellHeadTag), []byte(metadata+shellHeadTag), 1)
		} else {
			w.Header().Set("Cache-Control", shellCachePolicy)
		}
		if r.Method != http.MethodHead {
			_, _ = w.Write(body)
		}
	})
}
