package integration

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/lestrrat-go/jwx/v4/jwa"
	"github.com/lestrrat-go/jwx/v4/jwk"
	"github.com/lestrrat-go/jwx/v4/jws"
	"github.com/lestrrat-go/jwx/v4/jwt"
	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/mcpserver"
	"github.com/ember-workbench/briquettes/internal/signedtoken"
)

type fixedAgentDirectory struct {
	ref config.AgentRef
}

func (d fixedAgentDirectory) AgentForActor(context.Context, string, string) (config.AgentRef, error) {
	return d.ref, nil
}

func TestSignedMachineCredentialsReachProviderClaims(t *testing.T) {
	actorKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	callbackPublic, callbackKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	keys := jwk.NewSet()
	for kid, publicKey := range map[string]any{"actor-key": &actorKey.PublicKey, "callback-key": callbackPublic} {
		key, err := jwk.Import[jwk.Key](publicKey)
		require.NoError(t, err)
		require.NoError(t, key.Set(jwk.KeyIDKey, kid))
		require.NoError(t, keys.AddKey(key))
	}
	body, err := json.Marshal(keys)
	require.NoError(t, err)
	issuer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(body)
	}))
	t.Cleanup(issuer.Close)

	now := time.Now().Truncate(time.Second)
	claims := func(audiences ...string) *jwt.Builder {
		return jwt.NewBuilder().Issuer(issuer.URL).Audience(audiences).
			IssuedAt(now).NotBefore(now).Expiration(now.Add(time.Minute))
	}
	credential := func(builder *jwt.Builder, alg jwa.SignatureAlgorithm, kid string, key any) http.Header {
		t.Helper()
		headers := jws.NewHeaders()
		require.NoError(t, headers.Set(jws.KeyIDKey, kid))
		token, err := builder.Build()
		require.NoError(t, err)
		value, err := jwt.Sign(token, jwt.WithKey(alg, key, jws.WithProtectedHeaders(headers)))
		require.NoError(t, err)
		return http.Header{"Authorization": {"Bearer " + string(value)}}
	}

	t.Run("Substrate actor", func(t *testing.T) {
		verifier, err := signedtoken.New(issuer.URL, issuer.URL+"/jwks", issuer.Client().Transport, "ES256", "RS256")
		require.NoError(t, err)
		foreman := config.AgentRef{Namespace: "agents", Name: "foreman"}
		authenticate := mcpserver.ActorAuthentication(verifier, "briquettes", fixedAgentDirectory{ref: foreman}, &config.Config{Foreman: foreman})
		const (
			session = "8ea51fb9-ef91-44f3-b27e-617266c69a5d"
			actor   = "session-" + session
			subject = "actor/agents/" + actor
		)
		actorClaims := func(audiences ...string) *jwt.Builder {
			return claims(audiences...).Subject(subject).
				Claim("actor.ate.dev", map[string]string{"atespace": "agents", "actorName": actor, "actorUID": "actor-42"})
		}
		token := credential(actorClaims("briquettes", kagent.AgentIdentityAudience), jwa.ES256(), "actor-key", actorKey)
		caller, err := authenticate(t.Context(), token)
		require.NoError(t, err)
		require.True(t, caller.Foreman)
		require.Equal(t, session, caller.Attribution.SessionID)
		require.Equal(t, "actor-42", caller.Attribution.ActorID)
		require.Equal(t, subject, caller.Attribution.Subject)

		token = credential(actorClaims("briquettes"), jwa.ES256(), "actor-key", actorKey)
		_, err = authenticate(t.Context(), token)
		require.ErrorIs(t, err, signedtoken.ErrInvalid)
	})

	t.Run("kagent callback", func(t *testing.T) {
		verifier, err := signedtoken.New(issuer.URL, issuer.URL+"/jwks", issuer.Client().Transport, "EdDSA")
		require.NoError(t, err)
		webhooks, err := kagent.NewResponseWebhooks("https://briquettes-machine.example")
		require.NoError(t, err)
		authenticate := kagent.CallbackAuthentication{URLs: webhooks, Verifier: verifier}
		url := webhooks.URL("item-1", "request-1")
		signed := credential(claims(url).Claim("taskId", "provider-42"), jwa.EdDSA(), "callback-key", callbackKey)
		taskID, err := authenticate.AuthenticateCallback(t.Context(), signed, "item-1", "request-1")
		require.NoError(t, err)
		require.Equal(t, "provider-42", taskID)

		_, err = authenticate.AuthenticateCallback(t.Context(), signed, "item-1", "request-2")
		require.ErrorIs(t, err, signedtoken.ErrInvalid)
		withoutTask := credential(claims(url), jwa.EdDSA(), "callback-key", callbackKey)
		_, err = authenticate.AuthenticateCallback(t.Context(), withoutTask, "item-1", "request-1")
		require.ErrorIs(t, err, signedtoken.ErrInvalid)
	})
}
