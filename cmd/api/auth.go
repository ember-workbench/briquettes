package main

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/ember-workbench/briquettes/internal/auth/github"
	"github.com/ember-workbench/briquettes/internal/auth/signedtoken"
	"github.com/ember-workbench/briquettes/internal/config"
	delegateadapter "github.com/ember-workbench/briquettes/internal/delegations/kagent"
)

const (
	envBrowserOrigin      = "BRIQUETTES_BROWSER_ORIGIN"
	envGitHubOrganization = "BRIQUETTES_GITHUB_ORGANIZATION"
	envGitHubTeam         = "BRIQUETTES_GITHUB_TEAM"
	envGitHubClientID     = "BRIQUETTES_GITHUB_CLIENT_ID"
	envGitHubClientSecret = "BRIQUETTES_GITHUB_CLIENT_SECRET"
	envSessionKey         = "BRIQUETTES_SESSION_SIGNING_KEY"
	envSessionLifetime    = "BRIQUETTES_SESSION_LIFETIME"
	envActorIssuer        = "BRIQUETTES_ACTOR_ISSUER"
	envActorAudience      = "BRIQUETTES_ACTOR_AUDIENCE"
	envActorCA            = "BRIQUETTES_ACTOR_CA_FILE"
	envCallbackIssuer     = "BRIQUETTES_CALLBACK_ISSUER"
	envCallbackCA         = "BRIQUETTES_CALLBACK_CA_FILE"
	defaultActorAudience  = "briquettes"
	actorJWKSPath         = "/openid/v1/jwks"
	callbackJWKSPath      = "/.well-known/jwks.json"
)

func browserAuthentication(record github.RecordLogin) (*github.Service, error) {
	key, err := base64.StdEncoding.Strict().DecodeString(os.Getenv(envSessionKey))
	if err != nil {
		return nil, fmt.Errorf("%s must be base64 encoded", envSessionKey)
	}
	lifetime, err := time.ParseDuration(setting(envSessionLifetime, github.DefaultLifetime.String()))
	if err != nil {
		return nil, fmt.Errorf("%s must be a duration", envSessionLifetime)
	}
	return github.New(github.Config{Origin: os.Getenv(envBrowserOrigin),
		Organization: os.Getenv(envGitHubOrganization), Team: os.Getenv(envGitHubTeam),
		ClientID: os.Getenv(envGitHubClientID), ClientSecret: os.Getenv(envGitHubClientSecret),
		SigningKey: key, Lifetime: lifetime}, record)
}

func machineWebhooks(rawOrigin, browserOrigin string) (*delegateadapter.ResponseWebhooks, error) {
	origin, err := config.HTTPSOrigin(rawOrigin)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", envWebhookBase, err)
	}
	if origin == browserOrigin {
		return nil, fmt.Errorf("%s must be a separate internal HTTPS origin", envWebhookBase)
	}
	return delegateadapter.NewResponseWebhooks(origin)
}

func machineVerifier(issuerEnv, caEnv, jwksPath string, algorithms ...string) (*signedtoken.Verifier, error) {
	issuer := os.Getenv(issuerEnv)
	roots, err := trustedRoots(caEnv)
	if err != nil {
		return nil, err
	}
	var transport http.RoundTripper
	if roots != nil {
		clientTransport := http.DefaultTransport.(*http.Transport).Clone()
		clientTransport.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
		transport = clientTransport
	}
	verifier, err := signedtoken.New(issuer, issuer+jwksPath, transport, algorithms...)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", issuerEnv, err)
	}
	return verifier, nil
}

func trustedRoots(caEnv string) (*x509.CertPool, error) {
	if file := os.Getenv(caEnv); file != "" {
		roots, err := x509.SystemCertPool()
		if err != nil {
			return nil, fmt.Errorf("load system certificate pool: %w", err)
		}
		pem, err := os.ReadFile(file)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", caEnv, err)
		}
		if !roots.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("no PEM certificates in %s", caEnv)
		}
		return roots, nil
	}
	return nil, nil
}
