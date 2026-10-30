// Package factoryclient adapts the generated internal publication operations.
package factoryclient

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	apiauth "github.com/ember-workbench/briquettes/internal/api/auth"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

// EnvServiceURL selects the API endpoint used by outgoing clients.
const EnvServiceURL = "API_SERVICE_URL"

const (
	// UploadTimeout bounds one remote artifact publication request.
	UploadTimeout = 2 * time.Minute
	// IngestTimeout bounds one remote source-record ingestion request.
	IngestTimeout    = 10 * time.Second
	receiptBodyLimit = 64 << 10
)

// Client publishes immutable artifacts and original event records through the generated API client.
type Client struct{ client *wire.Client }

// ResponseError reports an unsuccessful API publication status.
type ResponseError struct{ StatusCode int }

// Error returns the unsuccessful publication's HTTP status.
func (e *ResponseError) Error() string {
	return fmt.Sprintf("factory publication returned HTTP %d", e.StatusCode)
}

// New constructs a publication client that refuses credentials for another origin.
func New(baseURL, token string) (*Client, error) {
	u, err := url.Parse(baseURL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("API URL must be an absolute HTTP(S) base URL without credentials, query or fragment")
	}
	if strings.TrimSpace(token) == "" || strings.ContainsAny(token, "\r\n\t ") {
		return nil, fmt.Errorf("API token must be nonempty without whitespace")
	}
	client, err := wire.NewClient(baseURL, wire.WithHTTPClient(&http.Client{CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}), wire.WithRequestEditorFn(func(ctx context.Context, r *http.Request) error {
		if !strings.EqualFold(r.URL.Scheme, u.Scheme) || !strings.EqualFold(r.URL.Host, u.Host) {
			return fmt.Errorf("refusing API credential for another origin")
		}
		r.Header.Set(apiauth.AuthorizationHeader, apiauth.Scheme+" "+token)
		return nil
	}))
	if err != nil {
		return nil, err
	}
	return &Client{client: client}, nil
}
