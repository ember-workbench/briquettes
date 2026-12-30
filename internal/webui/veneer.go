package webui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/ember-workbench/veneer/go/veneer"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const (
	workspaceRootID      = "root"
	privatePageCache     = "private, no-store"
	maxVeneerBody        = 2 << 20
	veneerIdleTime       = 90 * time.Second
	workspaceReadTimeout = 2 * time.Second
)

var veneerHTTPClient = &http.Client{Transport: veneerTransport{&http.Transport{
	ForceAttemptHTTP2: true,
	IdleConnTimeout:   veneerIdleTime,
}}}

type veneerTransport struct{ *http.Transport }

func (transport veneerTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	response, err := transport.Transport.RoundTrip(request)
	if err != nil {
		return nil, err
	}
	response.Body = http.MaxBytesReader(nil, response.Body, maxVeneerBody)
	return response, nil
}

// PageLoader returns the authorized data for a Workspace path.
type PageLoader func(context.Context, string) (veneer.Props, error)

// NewVeneer loads page props after session validation and renders eligible Workspace documents.
// The caller owns browser authentication and the filesystem with the matched browser assets.
func NewVeneer(files fs.FS, endpoint string, load PageLoader) (http.Handler, error) {
	assets, err := readVeneerAssets(files)
	if err != nil {
		return nil, err
	}
	client, err := veneer.NewClient(veneer.Config{
		SidecarURL: endpoint,
		HTTPClient: veneerHTTPClient,
		Assets:     assets,
		Lang:       "en",
		RootID:     workspaceRootID,
	})
	if err != nil {
		return nil, fmt.Errorf("configure Workspace renderer: %w", err)
	}
	renderer := workspaceRenderer{files: files, client: client, load: load}
	return newHandler(files, renderer.serve), nil
}

type workspaceRenderer struct {
	files  fs.FS
	client *veneer.Client
	load   PageLoader
}

func (renderer workspaceRenderer) serve(w http.ResponseWriter, r *http.Request) {
	user, signedIn := r.Context().Value(browserSessionKey{}).(sessionMetadata)
	switch {
	case signedIn && r.URL.Path == "/":
		w.Header().Set("Cache-Control", privatePageCache)
		http.Redirect(w, r, workItemsPath, http.StatusFound)
	case signedIn && veneerPath(r.URL.Path):
		renderer.render(w, r, user)
	default:
		serveShell(renderer.files, w, r)
	}
}

func (renderer workspaceRenderer) render(w http.ResponseWriter, r *http.Request, user sessionMetadata) {
	ctx, cancel := context.WithTimeout(r.Context(), workspaceReadTimeout)
	props, err := renderer.load(ctx, r.URL.Path)
	cancel()
	if err != nil {
		renderer.loadFailed(w, r, err)
		return
	}

	renderRequest := r.Clone(r.Context())
	// The browser surface serves HTML. Only language preferences cross the render boundary.
	renderRequest.Header = http.Header{"Accept-Language": r.Header.Values("Accept-Language")}
	result, err := renderer.client.Page(renderRequest, props)
	if err != nil {
		renderer.renderFailed(w, r, err)
		return
	}
	writeVeneerPage(w, r, result, user)
}

func (renderer workspaceRenderer) loadFailed(w http.ResponseWriter, r *http.Request, err error) {
	if r.Context().Err() != nil {
		renderer.renderFailed(w, r, err)
		return
	}
	slog.WarnContext(r.Context(), "load Workspace page data", "path", r.URL.Path, "error", err)
	renderer.fallback(w, r)
}

func (renderer workspaceRenderer) renderFailed(w http.ResponseWriter, r *http.Request, err error) {
	switch r.Context().Err() {
	case context.Canceled:
		return
	case context.DeadlineExceeded:
		http.Error(w, "The Workspace request expired.", http.StatusGatewayTimeout)
		return
	}
	var refusal *veneer.RenderError
	if errors.As(err, &refusal) && refusal.StatusCode == http.StatusRequestEntityTooLarge {
		renderer.fallback(w, r)
		return
	}
	slog.WarnContext(r.Context(), "Workspace render failed", "error", err)
	http.Error(w, "The Workspace page could not be rendered.", http.StatusBadGateway)
}

func (renderer workspaceRenderer) fallback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", privatePageCache)
	serveShell(renderer.files, w, r)
}

func writeVeneerPage(w http.ResponseWriter, r *http.Request, result *veneer.Result, user sessionMetadata) {
	result.Header.Set("Cache-Control", privatePageCache)
	w.Header().Del("Cache-Control")
	if r.Method == http.MethodHead {
		result.Body = nil
	} else {
		result.Body = withSessionMetadata(result.Body, user)
	}
	if err := result.WriteResponse(w); err != nil {
		slog.WarnContext(r.Context(), "write rendered Workspace document", "error", err)
	}
}

func veneerPath(path string) bool {
	switch path {
	case workItemsPath, workItemsPath + "/new", agentsPath, "/teams", "/repositories":
		return true
	default:
		return false
	}
}

// readVeneerAssets keeps the scripts and styles from Vite's generated browser document.
func readVeneerAssets(files fs.FS) (veneer.Assets, error) {
	shell, err := fs.ReadFile(files, shellName)
	if err != nil {
		return veneer.Assets{}, fmt.Errorf("read Workspace shell: %w", err)
	}
	document, err := html.Parse(bytes.NewReader(shell))
	if err != nil {
		return veneer.Assets{}, fmt.Errorf("parse Workspace shell: %w", err)
	}

	var assets veneer.Assets
	for node := range document.Descendants() {
		switch node.DataAtom {
		case atom.Head:
			assets.Head, err = renderHeadAssets(node)
			if err != nil {
				return veneer.Assets{}, err
			}
		case atom.Body:
			assets.Body, err = renderBodyAssets(node)
			if err != nil {
				return veneer.Assets{}, err
			}
			return assets, nil
		}
	}
	return veneer.Assets{}, fmt.Errorf("Workspace shell lacks the %q root", workspaceRootID)
}

func renderHeadAssets(head *html.Node) (string, error) {
	var assets strings.Builder
	for child := range head.ChildNodes() {
		// Veneer writes the charset and viewport in its document template.
		if child.DataAtom == atom.Meta && (hasHTMLAttr(child, "charset", "") || hasHTMLAttr(child, "name", "viewport")) {
			continue
		}
		if err := html.Render(&assets, child); err != nil {
			return "", fmt.Errorf("read Workspace head: %w", err)
		}
	}
	return assets.String(), nil
}

func renderBodyAssets(body *html.Node) (string, error) {
	var assets strings.Builder
	foundRoot := false
	for child := range body.ChildNodes() {
		if hasHTMLAttr(child, "id", workspaceRootID) {
			foundRoot = true
			continue
		}
		if err := html.Render(&assets, child); err != nil {
			return "", fmt.Errorf("read Workspace body: %w", err)
		}
	}
	if !foundRoot {
		return "", fmt.Errorf("Workspace shell lacks the %q root", workspaceRootID)
	}
	return assets.String(), nil
}

func hasHTMLAttr(node *html.Node, name, value string) bool {
	for _, attribute := range node.Attr {
		if attribute.Key == name && (value == "" || attribute.Val == value) {
			return true
		}
	}
	return false
}
