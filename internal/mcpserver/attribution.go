package mcpserver

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/ember-workbench/briquettes/internal/workitems"
)

const (
	attributionHeaderLimit = 16 * 1024
	sessionActorPrefix     = "session-"
)

// ExtractAttribution maps the configured JWT provider's identity into application
// caller attribution without verifying the signature, issuer, audience, or
// lifetime. Missing or malformed source identity returns ErrInvalid. Provider
// identity scopes stay inside this adapter.
func ExtractAttribution(header string) (workitems.Attribution, error) {
	var result workitems.Attribution
	invalid := func() (workitems.Attribution, error) {
		return result, fmt.Errorf("caller identity required: %w", workitems.ErrInvalid)
	}
	if len(header) > attributionHeaderLimit {
		return invalid()
	}
	parts := strings.Fields(header)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return invalid()
	}
	segments := strings.Split(parts[1], ".")
	if len(segments) != 3 {
		return invalid()
	}
	metadata, err := base64.RawURLEncoding.DecodeString(segments[0])
	if err != nil {
		return invalid()
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(metadata, &object); err != nil || object == nil {
		return invalid()
	}
	payload, err := base64.RawURLEncoding.DecodeString(segments[1])
	if err != nil {
		return invalid()
	}
	var claims struct {
		Issuer  string `json:"iss"`
		Subject string `json:"sub"`
		Actor   struct {
			Atespace string `json:"atespace"`
			Name     string `json:"actorName"`
			UID      string `json:"actorUID"`
		} `json:"actor.ate.dev"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil {
		return invalid()
	}
	if strings.TrimSpace(claims.Actor.Atespace) == "" {
		return invalid()
	}
	sessionID, ok := strings.CutPrefix(claims.Actor.Name, sessionActorPrefix)
	if !ok {
		return invalid()
	}
	parsed, err := uuid.Parse(sessionID)
	if err != nil || parsed.String() != sessionID {
		return invalid()
	}
	result = workitems.Attribution{SessionID: sessionID, Issuer: claims.Issuer, Subject: claims.Subject, ActorName: claims.Actor.Name, ActorID: claims.Actor.UID}
	if err := workitems.ValidateSession(result); err != nil {
		return workitems.Attribution{}, err
	}
	return result, nil
}
