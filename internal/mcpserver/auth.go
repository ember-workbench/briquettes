package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/lestrrat-go/jwx/v4/jwt"

	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/experts"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/sandboxexec"
	"github.com/ember-workbench/briquettes/internal/signedtoken"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

const (
	actorSubjectPrefix = "actor/"
	sessionActorPrefix = "session-"
	actorClaim         = "actor.ate.dev"
	actorSpaceClaim    = "atespace"
	actorNameClaim     = "actorName"
	actorUIDClaim      = "actorUID"
)

var errAgentRole = errors.New("agent is outside the configured team")

type callerKey struct{}

// Caller is the verified agent and its server-side grant for Briquettes tools.
type Caller struct {
	Attribution   workitems.Attribution
	Foreman       bool
	SandboxWriter bool
}

// Authenticate verifies an HTTP request and resolves its caller's grants.
type Authenticate func(context.Context, http.Header) (Caller, error)

// AgentDirectory resolves an actor's claimed scope against kagent's pinned agent reference.
type AgentDirectory interface {
	AgentForActor(context.Context, string, string) (config.AgentRef, error)
}

// ActorAuthentication combines Substrate signature checks with Briquettes agent bindings.
func ActorAuthentication(verifier *signedtoken.Verifier, audience string, directory AgentDirectory, cfg *config.Config) Authenticate {
	return func(ctx context.Context, headers http.Header) (Caller, error) {
		token, err := verifier.Verify(ctx, headers, audience)
		if err != nil {
			return Caller{}, err
		}
		actor, _ := jwt.Get[map[string]any](token, actorClaim)
		space, _ := actor[actorSpaceClaim].(string)
		name, _ := actor[actorNameClaim].(string)
		uid, _ := actor[actorUIDClaim].(string)
		issuer, _ := token.Issuer()
		subject, _ := token.Subject()
		audiences, _ := token.Audience()
		id, ok := strings.CutPrefix(name, sessionActorPrefix)
		parsed, err := uuid.Parse(id)
		if !ok || err != nil || parsed.String() != id || !workitems.ValidID(space) || !workitems.ValidID(uid) ||
			subject != actorSubjectPrefix+space+"/"+name || !slices.Contains(audiences, kagent.AgentIdentityAudience) {
			return Caller{}, signedtoken.ErrInvalid
		}
		bound, err := directory.AgentForActor(ctx, id, headers.Get("Authorization"))
		if err != nil {
			return Caller{}, err
		}
		caller := Caller{Attribution: workitems.Attribution{SessionID: id, ActorName: name, ActorID: uid,
			Issuer: issuer, Subject: subject}, Foreman: bound == cfg.Foreman}
		if caller.Foreman {
			return caller, nil
		}
		for role, agent := range cfg.Experts {
			if agent == bound {
				caller.SandboxWriter = caller.SandboxWriter || role != experts.Platform
			}
		}
		if caller.SandboxWriter || cfg.Experts[experts.Platform] == bound {
			return caller, nil
		}
		return Caller{}, errAgentRole
	}
}

func protect(next http.Handler, authenticate Authenticate) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if authenticate == nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		caller, err := authenticate(r.Context(), r.Header)
		switch {
		case errors.Is(err, workitems.ErrUnavailable):
			w.WriteHeader(http.StatusServiceUnavailable)
		case errors.Is(err, errAgentRole), errors.Is(err, workitems.ErrNotFound):
			w.WriteHeader(http.StatusForbidden)
		case err != nil:
			w.Header().Set("WWW-Authenticate", "Bearer")
			w.WriteHeader(http.StatusUnauthorized)
		default:
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), callerKey{}, caller)))
		}
	})
}

func (c Caller) authorize(tool string) error {
	switch tool {
	case toolGetSandbox, sandboxexec.ToolPrefix + sandboxexec.ReadFile,
		sandboxexec.ToolPrefix + sandboxexec.ListFiles, sandboxexec.ToolPrefix + sandboxexec.GrepFile:
		return nil
	case sandboxexec.ToolPrefix + sandboxexec.WriteFile, sandboxexec.ToolPrefix + sandboxexec.EditFile,
		sandboxexec.ToolPrefix + sandboxexec.Bash, sandboxexec.ToolPrefix + sandboxexec.ReadCommand,
		sandboxexec.ToolPrefix + sandboxexec.CancelCommand:
		if c.SandboxWriter {
			return nil
		}
	default:
		if c.Foreman {
			return nil
		}
	}
	return fmt.Errorf("agent cannot use this tool: %w", workitems.ErrInvalid)
}
