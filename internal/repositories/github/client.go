// Package github reads repositories accessible to a GitHub App installation.
package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	sdk "github.com/google/go-github/v93/github"

	"github.com/ember-workbench/briquettes/internal/repositories"
)

const (
	apiOrigin      = "https://api.github.com/"
	pageSize       = 100
	requestTimeout = 30 * time.Second
	responseBudget = 16 << 20
)

// Client reads the current installation token for each request.
type Client struct {
	baseURL   string
	tokenFile string
	http      *http.Client
}

// New creates a client for the mounted installation token.
func New(tokenFile string) *Client {
	return &Client{
		baseURL: apiOrigin, tokenFile: tokenFile,
		http: &http.Client{Timeout: requestTimeout, Transport: boundedTransport{base: http.DefaultTransport}, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }},
	}
}

func model(raw *sdk.Repository) (repositories.Repository, error) {
	if raw == nil {
		return repositories.Repository{}, errors.New("missing GitHub repository metadata")
	}
	u, err := url.Parse(raw.GetCloneURL())
	if raw.GetID() <= 0 || raw.GetFullName() == "" || raw.GetDefaultBranch() == "" || err != nil ||
		u.Scheme != "https" || u.Host != "github.com" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return repositories.Repository{}, errors.New("invalid GitHub repository metadata")
	}
	return repositories.Repository{ID: strconv.FormatInt(raw.GetID(), 10), Name: raw.GetFullName(), URL: raw.GetCloneURL(), DefaultBranch: raw.GetDefaultBranch(), Archived: raw.GetArchived(), Available: true}, nil
}

func (c *Client) current() (*sdk.Client, error) {
	token, err := os.ReadFile(c.tokenFile)
	if err != nil || strings.TrimSpace(string(token)) == "" {
		return nil, errors.New("installation token unavailable")
	}
	base := strings.TrimRight(c.baseURL, "/") + "/"
	return sdk.NewClient(sdk.WithHTTPClient(c.http), sdk.WithAuthToken(strings.TrimSpace(string(token))), sdk.WithURLs(&base, nil))
}

// List returns a complete installation snapshot or an error.
func (c *Client) List(ctx context.Context) ([]repositories.Repository, error) {
	items := []repositories.Repository{}
	seen := map[string]bool{}
	options := &sdk.ListOptions{PerPage: pageSize, Page: 1}
	for {
		client, err := c.current()
		if err != nil {
			return nil, err
		}
		page, response, err := client.Apps.ListRepos(ctx, options)
		if err != nil {
			return nil, requestError("GitHub installation repository discovery", response, err)
		}
		if page == nil || page.Repositories == nil {
			return nil, errors.New("missing installation repository list")
		}
		for _, raw := range page.Repositories {
			r, err := model(raw)
			if err != nil {
				return nil, err
			}
			if seen[r.ID] {
				return nil, errors.New("duplicate repository in installation scan")
			}
			seen[r.ID] = true
			items = append(items, r)
		}
		if response.NextPage == 0 {
			if page.TotalCount != nil && *page.TotalCount != len(items) {
				return nil, errors.New("incomplete installation repository scan")
			}
			return items, nil
		}
		if response.NextPage <= options.Page {
			return nil, errors.New("invalid installation repository pagination")
		}
		options.Page = response.NextPage
	}
}

// Resolve looks up current metadata by stable GitHub repository identity.
func (c *Client) Resolve(ctx context.Context, id string) (repositories.Repository, error) {
	repositoryID, err := strconv.ParseInt(id, 10, 64)
	if err != nil || repositoryID <= 0 {
		return repositories.Repository{}, errors.New("invalid repository ID")
	}
	client, err := c.current()
	if err != nil {
		return repositories.Repository{}, err
	}
	raw, response, err := client.Repositories.GetByID(ctx, repositoryID)
	if err != nil {
		return repositories.Repository{}, requestError("GitHub repository lookup", response, err)
	}
	r, err := model(raw)
	if err != nil || r.ID != id || r.Archived {
		return repositories.Repository{}, errors.New("repository unavailable")
	}
	return r, nil
}

// boundedTransport prevents the SDK from buffering an unbounded response.
type boundedTransport struct{ base http.RoundTripper }

func (t boundedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	response, err := t.base.RoundTrip(r)
	if err == nil {
		response.Body = http.MaxBytesReader(nil, response.Body, responseBudget)
	}
	return response, err
}

func requestError(operation string, response *sdk.Response, err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return fmt.Errorf("%s: %w", operation, context.Canceled)
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("%s: %w", operation, context.DeadlineExceeded)
	case response != nil:
		return fmt.Errorf("%s returned HTTP %d", operation, response.StatusCode)
	default:
		return fmt.Errorf("%s failed", operation)
	}
}
