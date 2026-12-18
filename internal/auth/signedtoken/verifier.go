// Package signedtoken verifies short-lived machine credentials with configured public keys.
package signedtoken

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/lestrrat-go/jwx/v4/jwk"
	"github.com/lestrrat-go/jwx/v4/jws"
	"github.com/lestrrat-go/jwx/v4/jwt"
)

const (
	// ES256 is the Substrate actor JWT signing method.
	ES256 = "ES256"
	// RS256 is Substrate's RSA actor JWT signing method.
	RS256 = "RS256"
	// EdDSA is kagent's Ed25519 callback JWT signing method.
	EdDSA            = "EdDSA"
	maxTokenLength   = 16 * 1024
	maxKeySet        = 256 * 1024
	keyFetchTimeout  = 5 * time.Second
	refreshInterval  = 5 * time.Minute
	refreshCooldown  = 5 * time.Second
	machineClockSkew = 30 * time.Second
	minRSABits       = 2048
	maxRSABits       = 8192
	maxRSAExponent   = 1<<31 - 1
)

// ErrInvalid indicates that a credential could not be established.
var ErrInvalid = errors.New("invalid machine credential")

// Verifier checks one trusted issuer and its allowed signing methods against remote public keys.
type Verifier struct {
	issuer, keysURL      string
	algorithms           []string
	client               *http.Client
	mu                   sync.Mutex
	keys                 map[string]verificationKey
	lastAttempt, expires time.Time
	refreshing           chan struct{}
}

type verificationKey struct {
	algorithm string
	key       any
}

// New configures HTTPS key retrieval using the supplied transport and trust roots.
func New(issuer, keysURL string, transport http.RoundTripper, algorithms ...string) (*Verifier, error) {
	for _, raw := range []string{issuer, keysURL} {
		u, err := url.Parse(raw)
		if err != nil || u.Hostname() == "" || u.Scheme != "https" || u.User != nil || u.Fragment != "" || u.RawQuery != "" || u.ForceQuery {
			return nil, fmt.Errorf("machine issuer and JWKS URL must use HTTPS")
		}
	}
	if len(algorithms) == 0 {
		return nil, fmt.Errorf("a machine signing algorithm must be configured")
	}
	for _, algorithm := range algorithms {
		if algorithm != ES256 && algorithm != RS256 && algorithm != EdDSA {
			return nil, fmt.Errorf("unsupported machine signing algorithm")
		}
	}
	return &Verifier{issuer: issuer, keysURL: keysURL, algorithms: slices.Clone(algorithms),
		client: &http.Client{Transport: transport, Timeout: keyFetchTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

// Verify returns the claims of an authenticated Bearer token for the expected audience.
// It requires the configured issuer and all three lifetime claims, with bounded clock skew.
func (v *Verifier) Verify(ctx context.Context, headers http.Header, audience string) (jwt.Token, error) {
	values := headers.Values("Authorization")
	if len(values) != 1 || len(values[0]) > maxTokenLength || audience == "" {
		return nil, ErrInvalid
	}
	scheme, raw, ok := strings.Cut(values[0], " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || raw == "" {
		return nil, ErrInvalid
	}
	provider := jws.KeyProviderFunc(func(_ context.Context, sink jws.KeySink, signature *jws.Signature, _ *jws.Message) error {
		protected := signature.ProtectedHeaders()
		if protected == nil {
			return ErrInvalid
		}
		id, _ := protected.KeyID()
		algorithm, _ := protected.Algorithm()
		if id == "" || !slices.Contains(v.algorithms, algorithm.String()) {
			return ErrInvalid
		}
		key, err := v.key(ctx, id, algorithm.String())
		if err != nil {
			return err
		}
		sink.Key(algorithm, key)
		return nil
	})
	token, err := jwt.ParseString(raw, jwt.WithVerifyOption(jws.WithCompact()), jwt.WithKeyProvider(provider),
		jwt.WithIssuer(v.issuer), jwt.WithAudience(audience), jwt.WithAcceptableSkew(machineClockSkew),
		jwt.WithRequiredClaim(jwt.ExpirationKey), jwt.WithRequiredClaim(jwt.IssuedAtKey), jwt.WithRequiredClaim(jwt.NotBeforeKey))
	if err != nil {
		return nil, ErrInvalid
	}
	return token, nil
}

func (v *Verifier) key(ctx context.Context, id, algorithm string) (any, error) {
	for {
		v.mu.Lock()
		now := time.Now()
		if key := v.keys[id]; key.algorithm == algorithm && now.Before(v.expires) {
			v.mu.Unlock()
			return key.key, nil
		}
		if pending := v.refreshing; pending != nil {
			v.mu.Unlock()
			select {
			case <-pending:
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		if now.Sub(v.lastAttempt) < refreshCooldown {
			v.mu.Unlock()
			return nil, ErrInvalid
		}
		v.refreshing = make(chan struct{})
		v.mu.Unlock()

		keys, err := v.fetch(ctx)
		v.mu.Lock()
		if ctx.Err() == nil || err == nil {
			v.lastAttempt = time.Now()
		}
		if err == nil {
			v.keys, v.expires = keys, time.Now().Add(refreshInterval)
		}
		close(v.refreshing)
		v.refreshing = nil
		v.mu.Unlock()
		if err != nil {
			return nil, err
		}
		if key := keys[id]; key.algorithm == algorithm {
			return key.key, nil
		}
		return nil, ErrInvalid
	}
}

func (v *Verifier) fetch(ctx context.Context) (map[string]verificationKey, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, v.keysURL, nil)
	if err != nil {
		return nil, err
	}
	res, err := v.client.Do(r)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, ErrInvalid
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxKeySet+1))
	set := jwk.NewSet()
	if err != nil || len(body) > maxKeySet || json.Unmarshal(body, set) != nil {
		return nil, ErrInvalid
	}
	keys := make(map[string]verificationKey)
	for _, record := range set.All() {
		id, _ := record.KeyID()
		use, _ := record.KeyUsage()
		if id == "" || (use != "" && use != jwk.ForSignature.String()) {
			continue
		}
		key, err := jwk.Export[any](record)
		if err != nil {
			continue
		}
		algorithm := signingMethod(key)
		declared, present := record.Algorithm()
		if !slices.Contains(v.algorithms, algorithm) || (present && declared.String() != "" && declared.String() != algorithm) {
			continue
		}
		if _, exists := keys[id]; exists {
			return nil, ErrInvalid
		}
		keys[id] = verificationKey{algorithm: algorithm, key: key}
	}
	return keys, nil
}

func signingMethod(raw any) string {
	switch key := raw.(type) {
	case *ecdsa.PublicKey:
		if key.Curve == elliptic.P256() {
			return ES256
		}
	case ed25519.PublicKey:
		if len(key) == ed25519.PublicKeySize {
			return EdDSA
		}
	case *rsa.PublicKey:
		if bits := key.N.BitLen(); bits >= minRSABits && bits <= maxRSABits &&
			key.N.Bit(0) != 0 && key.E >= 3 && key.E <= maxRSAExponent && key.E%2 != 0 {
			return RS256
		}
	}
	return ""
}
