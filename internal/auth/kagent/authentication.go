// Package kagent authenticates agent sessions and controller callbacks.
package kagent

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/lestrrat-go/jwx/v4/jwt"

	"github.com/ember-workbench/briquettes/internal/actors"
	"github.com/ember-workbench/briquettes/internal/auth"
	"github.com/ember-workbench/briquettes/internal/auth/signedtoken"
	"github.com/ember-workbench/briquettes/internal/config"
)

const responseTaskIDClaim = "taskId"

// CallbackAuthentication verifies controller-signed response webhooks for Briquettes's registered URLs.
type CallbackAuthentication struct {
	audience func(itemID, delegationID string) string
	verifier *signedtoken.Verifier
}

// NewCallbackAuthentication uses the same URL builder as delegation dispatch.
func NewCallbackAuthentication(verifier *signedtoken.Verifier, audience func(string, string) string) *CallbackAuthentication {
	return &CallbackAuthentication{verifier: verifier, audience: audience}
}

// AuthenticateCallback returns the provider task ID from an authenticated delivery.
func (c *CallbackAuthentication) AuthenticateCallback(ctx context.Context, headers http.Header, itemID, delegationID string) (string, error) {
	token, err := c.verifier.Verify(ctx, headers, c.audience(itemID, delegationID))
	if err != nil {
		return "", err
	}
	taskID, err := jwt.Get[string](token, responseTaskIDClaim)
	if err != nil || taskID == "" {
		return "", signedtoken.ErrInvalid
	}
	return taskID, nil
}

const (
	actorSubjectPrefix     = "actor/"
	sessionActorPrefix     = "session-"
	actorClaim             = "actor.ate.dev"
	actorSpaceClaim        = "atespace"
	actorNameClaim         = "actorName"
	actorUIDClaim          = "actorUID"
	actorClaimIDExpression = `^[a-zA-Z0-9][a-zA-Z0-9_-]{0,127}$`
)

// Substrate space and actor identifiers are bounded ASCII labels.
var actorClaimID = regexp.MustCompile(actorClaimIDExpression)

// agentIdentityResolver resolves an actor's claimed scope against kagent's pinned agent reference.
type agentIdentityResolver interface {
	AgentForActor(ctx context.Context, sessionID, authorization string) (config.AgentRef, error)
}

// ActorAuthentication combines Substrate signature checks with Briquettes agent bindings.
func ActorAuthentication(verifier *signedtoken.Verifier, audience string, directory agentIdentityResolver) auth.AuthenticateAgent {
	return func(ctx context.Context, headers http.Header) (actors.Actor, error) {
		token, err := verifier.Verify(ctx, headers, audience)
		if err != nil {
			return actors.Actor{}, err
		}
		actor, _ := jwt.Get[map[string]any](token, actorClaim)
		space, _ := actor[actorSpaceClaim].(string)
		name, _ := actor[actorNameClaim].(string)
		uid, _ := actor[actorUIDClaim].(string)
		issuer, _ := token.Issuer()
		subject, _ := token.Subject()
		audiences, _ := token.Audience()
		sessionID, ok := strings.CutPrefix(name, sessionActorPrefix)
		parsed, err := uuid.Parse(sessionID)
		if !ok || err != nil || parsed.String() != sessionID || !actorClaimID.MatchString(space) || !actorClaimID.MatchString(uid) ||
			subject != actorSubjectPrefix+space+"/"+name || !slices.Contains(audiences, AgentIdentityAudience) {
			return actors.Actor{}, signedtoken.ErrInvalid
		}
		bound, err := directory.AgentForActor(ctx, sessionID, headers.Get("Authorization"))
		if err != nil {
			return actors.Actor{}, err
		}
		return actors.Actor{ID: uid, Name: name, Issuer: issuer, Subject: subject,
			Agent: &actors.AgentSession{SessionID: sessionID, Name: bound.Name},
		}, nil
	}
}
