package briquettescli

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	apiauth "github.com/ember-workbench/briquettes/internal/api/auth"
)

// credentialTransport binds REST and SDK A2A credentials to the configured
// origin. Clone requests to preserve caller-owned request headers.
type credentialTransport struct {
	origin *url.URL
	token  string
}

// RoundTrip adds the API credential only to requests for the configured origin.
func (t credentialTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if !strings.EqualFold(r.URL.Scheme, t.origin.Scheme) || !strings.EqualFold(r.URL.Host, t.origin.Host) {
		return nil, fmt.Errorf("refusing API request to another origin")
	}
	request := r.Clone(r.Context())
	request.Header = r.Header.Clone()
	if t.token != "" {
		request.Header.Set(apiauth.AuthorizationHeader, apiauth.Scheme+" "+t.token)
	}
	return http.DefaultTransport.RoundTrip(request)
}
