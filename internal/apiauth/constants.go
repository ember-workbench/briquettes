// Package apiauth owns the shared API credential's protocol and configuration names.
package apiauth

const (
	EnvToken            = "API_TOKEN"
	EnvServiceToken     = "API_SERVICE_TOKEN"
	AuthorizationHeader = "Authorization"
	Scheme              = "Bearer"
	ChallengeHeader     = "WWW-Authenticate"
	SecuritySchemeName  = "APIBearer"
)
