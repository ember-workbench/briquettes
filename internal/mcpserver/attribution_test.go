package mcpserver

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func token(body string) string {
	return "Bearer " + base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none"}`)) + "." + base64.RawURLEncoding.EncodeToString([]byte(body)) + "."
}

func TestExtractAttributionRequiresActorIDs(t *testing.T) {
	for _, header := range []string{"", "Bearer broken", "Bearer e30.??.", token(`{`), token(`{}`), token(`{"actor.ate.dev":{"actorName":"session-8ea51fb9-ef91-44f3-b27e-617266c69a5d","actorUID":"uid"}}`), token(`{"actor.ate.dev":{"atespace":"team","actorName":"session-8ea51fb9-ef91-44f3-b27e-617266c69a5d"}}`), token(`{"actor.ate.dev":{"atespace":"team","actorName":"session-8ea51fb9-ef91-44f3-b27e-617266c69a5d","actorUID":123}}`), token(`{"actor.ate.dev":{"atespace":"team","actorName":" ","actorUID":"uid"}}`), strings.Repeat("x", 16*1024+1)} {
		_, err := ExtractAttribution(header)
		require.Error(t, err, "malformed/missing identity must fail")
	}
}

func TestExtractAttributionDoesNotVerifyJWT(t *testing.T) {
	a, err := ExtractAttribution(token(`{"iss":"arbitrary","sub":"subject","exp":1,"aud":"anything","actor.ate.dev":{"atespace":"team","actorName":"session-8ea51fb9-ef91-44f3-b27e-617266c69a5d","actorUID":"uid"}}`))
	require.NoError(t, err)
	require.Equal(t, "arbitrary", a.Issuer)
	require.Equal(t, "subject", a.Subject)
	require.Equal(t, "session-8ea51fb9-ef91-44f3-b27e-617266c69a5d", a.ActorName)
	require.Equal(t, "uid", a.ActorID)
}

func TestExtractAttributionUsesDomainCallerIdentity(t *testing.T) {
	a, err := ExtractAttribution(token(`{"iss":"runtime","sub":"runtime-subject","actor.ate.dev":{"atespace":"team","actorName":"session-8ea51fb9-ef91-44f3-b27e-617266c69a5d","actorUID":"caller-1"}}`))
	require.NoError(t, err)
	body, err := json.Marshal(a)
	require.NoError(t, err)
	require.JSONEq(t, `{"actor_id":"caller-1","actor_name":"session-8ea51fb9-ef91-44f3-b27e-617266c69a5d","session_id":"8ea51fb9-ef91-44f3-b27e-617266c69a5d","issuer":"runtime","subject":"runtime-subject"}`, string(body))
}

func TestExtractAttributionDerivesForemanSession(t *testing.T) {
	a, err := ExtractAttribution(token(`{"actor.ate.dev":{"atespace":"team","actorName":"session-8ea51fb9-ef91-44f3-b27e-617266c69a5d","actorUID":"caller-1"}}`))
	require.NoError(t, err)
	body, err := json.Marshal(a)
	require.NoError(t, err)
	require.Contains(t, string(body), `"session_id":"8ea51fb9-ef91-44f3-b27e-617266c69a5d"`)
}

func TestExtractAttributionRequiresSessionActor(t *testing.T) {
	for _, name := range []string{"actor", "session-not-a-uuid", "session-8EA51FB9-EF91-44F3-B27E-617266C69A5D"} {
		_, err := ExtractAttribution(token(`{"actor.ate.dev":{"atespace":"team","actorName":"` + name + `","actorUID":"uid"}}`))
		require.Error(t, err)
	}
}
