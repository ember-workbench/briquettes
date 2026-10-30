// Package auth owns the shared API credential's protocol and configuration names.
package auth

const (
	// EnvToken names the API-side shared bearer credential setting.
	EnvToken = "API_TOKEN"
	// EnvServiceToken names the outgoing client/worker bearer credential setting.
	EnvServiceToken = "API_SERVICE_TOKEN"
	// AuthorizationHeader carries the HTTP bearer credential.
	AuthorizationHeader = "Authorization"
	// Scheme is the HTTP authorization scheme used by service clients.
	Scheme = "Bearer"
	// ChallengeHeader carries the HTTP authentication challenge.
	ChallengeHeader = "WWW-Authenticate"
	// SecuritySchemeName identifies shared bearer authentication in discovery metadata.
	SecuritySchemeName = "APIBearer"
)
