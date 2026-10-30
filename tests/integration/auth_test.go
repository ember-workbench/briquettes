package integration

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"

	apiauth "github.com/ember-workbench/briquettes/internal/api/auth"
)

var apiHTTPClient = &http.Client{CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}

func authorizeAPIRequest(_ context.Context, r *http.Request) error {
	base, err := url.Parse(env("API_SERVICE_URL", "http://localhost:18000"))
	if err != nil {
		return err
	}
	if !strings.EqualFold(base.Host, r.URL.Host) || !strings.EqualFold(base.Scheme, r.URL.Scheme) {
		return fmt.Errorf("refusing API credential for another origin")
	}
	r.Header.Set(apiauth.AuthorizationHeader, apiauth.Scheme+" "+os.Getenv(apiauth.EnvServiceToken))
	return nil
}
func apiGet(address string) (*http.Response, error) {
	return apiRequest(http.MethodGet, address, "", nil)
}
func apiPost(address, media string, body io.Reader) (*http.Response, error) {
	return apiRequest(http.MethodPost, address, media, body)
}
func apiRequest(method, address, media string, body io.Reader) (*http.Response, error) {
	r, err := http.NewRequest(method, address, body)
	if err != nil {
		return nil, err
	}
	if media != "" {
		r.Header.Set("Content-Type", media)
	}
	if err := authorizeAPIRequest(r.Context(), r); err != nil {
		return nil, err
	}
	return apiHTTPClient.Do(r)
}
