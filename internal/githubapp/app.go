// Package githubapp provides read-only GitHub App installation discovery.
package githubapp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/bradleyfalzon/ghinstallation/v2"
	"github.com/google/go-github/v93/github"
)

const (
	requestTimeout = 10 * time.Second
	responseLimit  = 64 << 10
	selectionAll   = "all"
	selectionSome  = "selected"
)

// ErrNotFound means the installation is not accessible to this App.
var ErrNotFound = errors.New("github app installation not found")

// Installation identifies an account's App installation and its repository grant mode.
type Installation struct {
	ID                  int64
	Account             string
	RepositorySelection string
}

// App reads installation details using ghinstallation for App authentication and
// go-github for API calls. It is safe for concurrent use and starts no background
// work. Credentials remain in this process; no installation tokens are minted.
type App struct {
	client *github.Client
}

// New parses the App's PEM RSA key and constructs its API client without I/O.
// The App ID is the numeric ID on the GitHub App settings page, not its client ID.
func New(appID int64, privateKey []byte) (*App, error) {
	return newApp(appID, privateKey, http.DefaultTransport)
}

func newApp(appID int64, privateKey []byte, base http.RoundTripper) (*App, error) {
	if appID <= 0 {
		return nil, errors.New("github app ID must be positive")
	}
	auth, err := ghinstallation.NewAppsTransport(boundedTransport{base: base}, appID, privateKey)
	if err != nil {
		return nil, fmt.Errorf("configure github app authentication: %w", err)
	}
	client, err := github.NewClient(github.WithHTTPClient(&http.Client{
		Transport: auth,
		Timeout:   requestTimeout,
		// Never forward App credentials to a redirected destination.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}))
	if err != nil {
		return nil, fmt.Errorf("configure github client: %w", err)
	}
	return &App{client: client}, nil
}

// GetInstallation fetches one installation belonging to this App. Cancellation
// propagates to GitHub; the client bounds request time and response reads.
// Missing installations wrap ErrNotFound. Upstream response bodies are excluded
// from errors so GitHub messages cannot leak through Briquettes logs or responses.
func (a *App) GetInstallation(ctx context.Context, id int64) (Installation, error) {
	if id <= 0 {
		return Installation{}, errors.New("github installation ID must be positive")
	}
	installation, response, err := a.client.Apps.GetInstallation(ctx, id)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return Installation{}, fmt.Errorf("fetch github installation: %w", err)
		}
		if response != nil {
			failure := &responseError{status: response.StatusCode, cause: err}
			if response.StatusCode == http.StatusNotFound {
				return Installation{}, fmt.Errorf("%w: %w", ErrNotFound, failure)
			}
			return Installation{}, failure
		}
		return Installation{}, fmt.Errorf("fetch github installation: %w", err)
	}
	result := Installation{
		ID:                  installation.GetID(),
		Account:             installation.GetAccount().GetLogin(),
		RepositorySelection: installation.GetRepositorySelection(),
	}
	validSelection := result.RepositorySelection == selectionAll || result.RepositorySelection == selectionSome
	missingIdentity := result.ID != id || result.Account == ""
	if missingIdentity || !validSelection {
		return Installation{}, errors.New("incomplete github installation response")
	}
	return result, nil
}

// responseError preserves SDK classifications while keeping upstream text out of logs.
type responseError struct {
	status int
	cause  error
}

func (e *responseError) Error() string {
	return fmt.Sprintf("github installation request failed (HTTP %d)", e.status)
}

func (e *responseError) Unwrap() error { return e.cause }

// boundedTransport caps reads performed by the SDK, including error bodies.
type boundedTransport struct{ base http.RoundTripper }

func (t boundedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	response, err := t.base.RoundTrip(r)
	if err == nil {
		response.Body = struct {
			io.Reader
			io.Closer
		}{Reader: io.LimitReader(response.Body, responseLimit), Closer: response.Body}
	}
	return response, err
}
