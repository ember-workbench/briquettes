package webui

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/ember-workbench/veneer/go/veneer"
)

func TestVeneerWorkspaceDocument(t *testing.T) {
	var renders atomic.Int32
	loads := 0
	sidecar := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		renders.Add(1)
		if r.URL.Path != "/render" || r.Method != http.MethodPost {
			t.Errorf("unexpected render request: %s %s", r.Method, r.URL.Path)
		}
		var payload struct {
			URL     string
			Headers map[string]string
			Props   map[string]any
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		if payload.URL != "/work-items?view=all" || payload.Headers["cookie"] != "" || payload.Props["title"] != "Worker recovery" {
			t.Errorf("unexpected render payload: %+v", payload)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":200,"head":"","body":"<h1>Work in motion</h1>","headers":{},"state":{"url":"/work-items?view=all","props":{"title":"Worker recovery"}}}`))
	}))
	defer sidecar.Close()

	host := veneerTestHostWithProps(t, sidecar.URL, func(ctx context.Context, path string) (veneer.Props, error) {
		loads++
		if user, ok := ctx.Value(browserSessionKey{}).(sessionMetadata); !ok || user.id != 42 || path != "/work-items" {
			t.Fatalf("unexpected page data request for %s", path)
		}
		return veneer.Props{"title": "Worker recovery"}, nil
	})
	redirect := httptest.NewRecorder()
	host.ServeHTTP(redirect, veneerTestRequest(http.MethodGet, "/"))
	if redirect.Code != http.StatusFound || redirect.Header().Get("Location") != "/work-items" {
		t.Fatalf("root returned %d with location %q", redirect.Code, redirect.Header().Get("Location"))
	}
	for _, path := range []string{"/work-items/example", "/api/work-items", "/assets/missing.js"} {
		host.ServeHTTP(httptest.NewRecorder(), veneerTestRequest(http.MethodGet, path))
	}
	host.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/work-items", nil))
	if loads != 0 || renders.Load() != 0 {
		t.Fatal("loaded data or sent a render request for ineligible or unauthenticated paths")
	}

	response := httptest.NewRecorder()
	host.ServeHTTP(response, veneerTestRequest(http.MethodGet, "/work-items?view=all"))
	if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("unexpected response: %d %v", response.Code, response.Header())
	}
	for _, want := range []string{
		`<div id="root"><h1>Work in motion</h1>`, `src="/assets/app.js"`, `src="/assets/vendor.js"`,
		`name="briquettes-user-login" content="a&amp;b"`, `"props":{"title":"Worker recovery"}`,
	} {
		if !strings.Contains(response.Body.String(), want) {
			t.Errorf("rendered document lacks %s", want)
		}
	}
	if calls := renders.Load(); calls != 1 {
		t.Errorf("sent %d render requests, want 1", calls)
	}

	head := httptest.NewRecorder()
	host.ServeHTTP(head, veneerTestRequest(http.MethodHead, "/work-items?view=all"))
	if head.Code != http.StatusOK || head.Body.Len() != 0 {
		t.Errorf("HEAD got %d and %d body bytes", head.Code, head.Body.Len())
	}
}

func TestVeneerWorkspaceUnavailableAndRefused(t *testing.T) {
	sidecar := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer sidecar.Close()
	host := veneerTestHost(t, sidecar.URL)

	refused := httptest.NewRecorder()
	host.ServeHTTP(refused, veneerTestRequest(http.MethodGet, "/work-items"))
	if refused.Code != http.StatusBadGateway {
		t.Fatalf("render refusal got %d, want 502", refused.Code)
	}

	sidecar.Close()
	unavailable := httptest.NewRecorder()
	host.ServeHTTP(unavailable, veneerTestRequest(http.MethodGet, "/work-items"))
	if unavailable.Code != http.StatusOK || !strings.Contains(unavailable.Body.String(), `<div id="root"></div>`) ||
		!strings.Contains(unavailable.Body.String(), `src="/assets/app.js"`) {
		t.Fatalf("unavailable renderer did not return the browser document: %d %s", unavailable.Code, unavailable.Body.String())
	}
}

func TestVeneerWorkspaceFallsBackWhenPageDataCannotBeRendered(t *testing.T) {
	sidecar := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
	}))
	defer sidecar.Close()
	for name, host := range map[string]http.Handler{
		"sidecar rejects oversized input": veneerTestHost(t, sidecar.URL),
		"initial read times out": veneerTestHostWithProps(t, sidecar.URL, func(context.Context, string) (veneer.Props, error) {
			return nil, context.DeadlineExceeded
		}),
	} {
		t.Run(name, func(t *testing.T) {
			response := httptest.NewRecorder()
			host.ServeHTTP(response, veneerTestRequest(http.MethodGet, "/work-items"))
			if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "private, no-store" ||
				!strings.Contains(response.Body.String(), `<div id="root"></div>`) {
				t.Fatalf("expected the private browser shell, got %d %v", response.Code, response.Header())
			}
		})
	}
}

func TestVeneerWorkspaceTimesOut(t *testing.T) {
	sidecar := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Flush the response headers and leave the response body incomplete.
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer sidecar.Close()

	host := veneerTestHost(t, sidecar.URL)
	response := httptest.NewRecorder()
	started := time.Now()
	host.ServeHTTP(response, veneerTestRequest(http.MethodGet, "/work-items"))
	if elapsed := time.Since(started); elapsed < 2*time.Second || elapsed > 4*time.Second {
		t.Errorf("render took %s, expected the two-second adapter timeout", elapsed)
	}
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `<div id="root"></div>`) {
		t.Errorf("timeout did not return the browser document: %d %s", response.Code, response.Body.String())
	}
}

func TestVeneerWorkspaceFallsBackOnLargeRender(t *testing.T) {
	sidecar := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"status":200,"head":"","body":"`)
		_, _ = io.WriteString(w, strings.Repeat("x", (2<<20)+1))
		_, _ = io.WriteString(w, `","headers":{},"state":{"url":"/work-items","props":{}}}`)
	}))
	defer sidecar.Close()

	response := httptest.NewRecorder()
	veneerTestHost(t, sidecar.URL).ServeHTTP(response, veneerTestRequest(http.MethodGet, "/work-items"))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `<div id="root"></div>`) {
		t.Fatalf("large render did not use the browser fallback: %d with %d bytes", response.Code, response.Body.Len())
	}
}

func TestVeneerWorkspaceReportsExpiredRequestDeadline(t *testing.T) {
	request := veneerTestRequest(http.MethodGet, "/work-items")
	ctx, cancel := context.WithDeadline(request.Context(), time.Now().Add(-time.Second))
	defer cancel()

	response := httptest.NewRecorder()
	veneerTestHost(t, "http://127.0.0.1:4300").ServeHTTP(response, request.WithContext(ctx))
	if response.Code != http.StatusGatewayTimeout {
		t.Fatalf("expired request deadline returned %d, want 504", response.Code)
	}
}

func veneerTestHost(t *testing.T, endpoint string) http.Handler {
	t.Helper()
	return veneerTestHostWithProps(t, endpoint, func(context.Context, string) (veneer.Props, error) { return nil, nil })
}

func veneerTestHostWithProps(t *testing.T, endpoint string, load func(context.Context, string) (veneer.Props, error)) http.Handler {
	t.Helper()
	files := fstest.MapFS{
		"index.html": {Data: []byte(`<!doctype html><html lang="en"><head><meta charset="UTF-8"><meta name="viewport" content="width=device-width, initial-scale=1.0"><title>Briquettes</title><script type="module" src="/assets/app.js"></script></head><body><div id="root"></div><script src="/assets/vendor.js"></script></body></html>`)},
	}
	handler, err := NewVeneer(files, endpoint, load)
	if err != nil {
		t.Fatal(err)
	}
	return handler
}

func veneerTestRequest(method, path string) *http.Request {
	request := httptest.NewRequest(method, path, nil)
	request.Header.Set("Accept", "application/vnd.veneer.props+json")
	request.Header.Set("Cookie", "session=example")
	return request.WithContext(WithSession(request.Context(), 42, "a&b", time.Unix(1_800_000_000, 0)))
}

func TestVeneerRequiresWorkspaceRoot(t *testing.T) {
	for _, shell := range []string{
		"<body><main></main></body>",
		"<frameset></frameset>",
	} {
		files := fstest.MapFS{"index.html": {Data: []byte(shell)}}
		if _, err := readVeneerAssets(files); err == nil {
			t.Errorf("accepted shell without a Workspace root: %s", shell)
		}
	}
}
