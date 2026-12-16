package signedtoken

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/lestrrat-go/jwx/v4/jwa"
	"github.com/lestrrat-go/jwx/v4/jws"
	"github.com/lestrrat-go/jwx/v4/jwt"
	"github.com/stretchr/testify/require"
)

func TestVerifyPinnedMachineIssuerAudienceAndKey(t *testing.T) {
	es, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	edPublic, ed, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	rs, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	encode := base64.RawURLEncoding.EncodeToString
	for _, c := range []struct {
		method  jwa.SignatureAlgorithm
		private any
		key     map[string]string
	}{
		{jwa.ES256(), es, map[string]string{"kid": "key", "alg": "ES256", "kty": "EC", "use": "sig", "crv": "P-256",
			"x": encode(es.X.FillBytes(make([]byte, 32))), "y": encode(es.Y.FillBytes(make([]byte, 32)))}},
		{jwa.EdDSA(), ed, map[string]string{"kid": "key", "alg": "EdDSA", "kty": "OKP", "crv": "Ed25519", "x": encode(edPublic)}},
		{jwa.RS256(), rs, map[string]string{"kid": "key", "kty": "RSA", "use": "sig",
			"n": encode(rs.N.Bytes()), "e": encode(big.NewInt(int64(rs.E)).Bytes())}},
	} {
		t.Run(c.method.String(), func(t *testing.T) {
			issuer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string][]map[string]string{"keys": {c.key}})
			}))
			t.Cleanup(issuer.Close)
			verifier, err := New(issuer.URL, issuer.URL+"/jwks", issuer.Client().Transport, c.method.String())
			require.NoError(t, err)
			now := time.Now().Truncate(time.Second)
			claims := func() jwt.Token {
				t.Helper()
				token, err := jwt.NewBuilder().Issuer(issuer.URL).Audience([]string{"briquettes"}).
					IssuedAt(now.Add(-time.Minute)).NotBefore(now.Add(-time.Minute)).Expiration(now.Add(time.Minute)).
					Claim("actor.ate.dev", map[string]string{"actorUID": "example-actor"}).Build()
				require.NoError(t, err)
				return token
			}
			verify := func(token jwt.Token, kid, audience string) (jwt.Token, error) {
				t.Helper()
				headers := jws.NewHeaders()
				if kid != "" {
					require.NoError(t, headers.Set(jws.KeyIDKey, kid))
				}
				encoded, err := jwt.Sign(token, jwt.WithKey(c.method, c.private, jws.WithProtectedHeaders(headers)))
				require.NoError(t, err)
				return verifier.Verify(t.Context(), http.Header{"Authorization": {"Bearer " + string(encoded)}}, audience)
			}
			token, err := verify(claims(), "key", "briquettes")
			require.NoError(t, err)
			actor, err := jwt.Get[map[string]any](token, "actor.ate.dev")
			require.NoError(t, err)
			require.Equal(t, "example-actor", actor["actorUID"])

			_, err = verify(claims(), "key", "other")
			require.ErrorIs(t, err, ErrInvalid)
			wrongIssuer := claims()
			require.NoError(t, wrongIssuer.Set(jwt.IssuerKey, "https://other.example"))
			_, err = verify(wrongIssuer, "key", "briquettes")
			require.ErrorIs(t, err, ErrInvalid)
			for _, c := range []struct {
				claim  string
				offset time.Duration
				valid  bool
			}{
				{"exp", -20 * time.Second, true},
				{"exp", -40 * time.Second, false},
				{"iat", 20 * time.Second, true},
				{"iat", 40 * time.Second, false},
				{"nbf", 20 * time.Second, true},
				{"nbf", 40 * time.Second, false},
			} {
				token := claims()
				require.NoError(t, token.Set(c.claim, now.Add(c.offset)))
				_, err := verify(token, "key", "briquettes")
				if c.valid {
					require.NoError(t, err, "%s offset %s", c.claim, c.offset)
				} else {
					require.ErrorIs(t, err, ErrInvalid, "%s offset %s", c.claim, c.offset)
				}
			}
			for _, name := range []string{"exp", "iat", "nbf"} {
				incomplete := claims()
				require.NoError(t, incomplete.Remove(name))
				_, err := verify(incomplete, "key", "briquettes")
				require.ErrorIs(t, err, ErrInvalid, "missing %s", name)
			}
			for _, kid := range []string{"", "unknown"} {
				_, err := verify(claims(), kid, "briquettes")
				require.ErrorIs(t, err, ErrInvalid)
			}
		})
	}
}
