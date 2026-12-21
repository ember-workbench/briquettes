package github

import (
	"context"
	"crypto/hmac"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/alexedwards/scs/v2"
	sdk "github.com/google/go-github/v93/github"
	"golang.org/x/oauth2"

	"github.com/ember-workbench/briquettes/internal/actors"
	"github.com/ember-workbench/briquettes/internal/config"
)

const (
	// CallbackPath is the exact path registered with the GitHub App.
	CallbackPath        = "/api/auth/github/callback"
	githubAuthorization = "https://github.com/login/oauth/authorize"
	githubExchange      = "https://github.com/login/oauth/access_token"
	githubAPI           = "https://api.github.com"
	githubAPIVersion    = "2026-03-10"
	providerTimeout     = 15 * time.Second
	responseBudget      = 1024 * 1024
	teamPageSize        = 100
	maxTeamPages        = 1000
)

var githubSlug = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,99}$`)

// RecordLogin saves a verified member before issuing a session.
type RecordLogin func(context.Context, actors.Actor) error

// Config provides GitHub App credentials and the browser session policy.
type Config struct {
	Origin, Organization, Team, ClientID, ClientSecret string
	Lifetime, IdleTimeout                              time.Duration
}

// Service performs GitHub login, checks membership, and manages browser sessions.
type Service struct {
	recordLogin                         RecordLogin
	sessions, loginSessions, challenges *scs.SessionManager
	origin, organization, team, apiURL  string
	oauth                               oauth2.Config
	client                              *http.Client
}

// New validates the deployment configuration without contacting GitHub.
// The renewal store must only commit updates to existing live sessions.
func New(cfg Config, recordLogin RecordLogin, store, renewalStore scs.Store) (*Service, error) {
	if recordLogin == nil || store == nil || renewalStore == nil {
		return nil, fmt.Errorf("login recorder and session stores are required")
	}
	origin, err := config.HTTPSOrigin(cfg.Origin)
	if err != nil {
		return nil, fmt.Errorf("browser origin: %w", err)
	}
	if !githubSlug.MatchString(cfg.Organization) || !githubSlug.MatchString(cfg.Team) ||
		strings.TrimSpace(cfg.ClientID) == "" || strings.TrimSpace(cfg.ClientSecret) == "" ||
		cfg.IdleTimeout < minimumSessionDuration || cfg.Lifetime < minimumSessionDuration {
		return nil, fmt.Errorf("GitHub organization, team, client credentials, and valid session timeouts are required")
	}
	return &Service{recordLogin: recordLogin,
		sessions:      newSessionManager(renewalStore, cfg.Lifetime, cfg.IdleTimeout),
		loginSessions: newSessionManager(store, cfg.Lifetime, cfg.IdleTimeout),
		challenges:    newSessionManager(store, challengeLifetime, 0),
		origin:        origin, organization: cfg.Organization, team: cfg.Team, apiURL: githubAPI,
		oauth: oauth2.Config{ClientID: cfg.ClientID, ClientSecret: cfg.ClientSecret, RedirectURL: origin + CallbackPath,
			Endpoint: oauth2.Endpoint{AuthURL: githubAuthorization, TokenURL: githubExchange, AuthStyle: oauth2.AuthStyleInParams}},
		client: &http.Client{Timeout: providerTimeout, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}}}, nil
}

// Begin creates a browser-bound challenge and the GitHub authorization URL.
func (s *Service) Begin(ctx context.Context, returnTo string) (string, *http.Cookie, error) {
	state, verifier := oauth2.GenerateVerifier(), oauth2.GenerateVerifier()
	ctx, err := s.challenges.Load(ctx, "")
	if err != nil {
		return "", nil, err
	}
	s.challenges.Put(ctx, stateKey, state)
	s.challenges.Put(ctx, verifierKey, verifier)
	s.challenges.Put(ctx, returnToKey, ReturnTo(returnTo))
	token, expiry, err := s.challenges.Commit(ctx)
	if err != nil {
		return "", nil, err
	}
	return s.oauth.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier)), cookie(ChallengeCookie, token, expiry, 0), nil
}

// Finish exchanges a browser-bound authorization code and admits a direct team member.
// It drops the GitHub token after login and only returns Briquettes's session cookie.
func (s *Service) Finish(ctx context.Context, request *http.Request, code, state string) (string, *http.Cookie, error) {
	challengeToken, err := readToken(request, ChallengeCookie)
	if err != nil {
		return "", nil, err
	}
	challenge, err := s.challenges.Load(ctx, challengeToken)
	if err != nil {
		return "", nil, err
	}
	challengeState := s.challenges.GetString(challenge, stateKey)
	verifier := s.challenges.GetString(challenge, verifierKey)
	returnTo := s.challenges.GetString(challenge, returnToKey)
	if code == "" || state == "" || verifier == "" || !hmac.Equal([]byte(state), []byte(challengeState)) {
		return "", nil, ErrUnauthorized
	}
	if err := s.challenges.Destroy(challenge); err != nil {
		return "", nil, fmt.Errorf("remove used login challenge: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.WithValue(ctx, oauth2.HTTPClient, s.client), providerTimeout)
	defer cancel()
	token, err := s.oauth.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil || !token.Valid() {
		return "", nil, fmt.Errorf("GitHub authorization exchange failed")
	}
	client, err := s.identityClient(token)
	if err != nil {
		return "", nil, err
	}
	profile, response, err := client.Users.Get(ctx, "")
	if err != nil {
		return "", nil, githubRequestError("GitHub identity request", response, err)
	}
	user := Session{UserID: profile.GetID(), Login: profile.GetLogin()}
	if user.UserID <= 0 || user.Login == "" {
		return "", nil, fmt.Errorf("GitHub returned an incomplete identity")
	}
	if err := s.requireDirectMember(ctx, client, user.UserID); err != nil {
		return "", nil, err
	}
	if err := s.recordLogin(ctx, user.Actor()); err != nil {
		return "", nil, fmt.Errorf("record signed-in user: %w", err)
	}
	login, err := s.loginSessions.Load(ctx, "")
	if err != nil {
		return "", nil, err
	}
	s.loginSessions.Put(login, userIDKey, user.UserID)
	s.loginSessions.Put(login, loginKey, user.Login)
	rememberIdleDeadline(s.loginSessions, login)
	sessionToken, _, err := s.loginSessions.Commit(login)
	if err != nil {
		return "", nil, fmt.Errorf("create browser session: %w", err)
	}
	return ReturnTo(returnTo), cookie(SessionCookie, sessionToken, s.loginSessions.Deadline(login), 0), nil
}

// identityTransport selects the GitHub API version that exposes direct membership.
type identityTransport struct{ base http.RoundTripper }

func (t identityTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	request := req.Clone(req.Context())
	sdk.WithVersion(githubAPIVersion)(request)
	response, err := t.base.RoundTrip(request)
	if err == nil {
		response.Body = http.MaxBytesReader(nil, response.Body, responseBudget)
	}
	return response, err
}

func (s *Service) identityClient(token *oauth2.Token) (*sdk.Client, error) {
	base := s.client.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	apiURL := strings.TrimRight(s.apiURL, "/") + "/"
	return sdk.NewClient(sdk.WithHTTPClient(s.client), sdk.WithTransport(identityTransport{base: base}),
		sdk.WithAuthToken(token.AccessToken), sdk.WithURLs(&apiURL, nil))
}

func (s *Service) requireDirectMember(ctx context.Context, client *sdk.Client, userID int64) error {
	options := &sdk.TeamListTeamMembersOptions{ListOptions: sdk.ListOptions{PerPage: teamPageSize, Page: 1}}
	for range maxTeamPages {
		members, response, err := client.Teams.ListTeamMembersBySlug(ctx, s.organization, s.team, options)
		if err != nil {
			if response != nil && response.StatusCode == http.StatusNotFound {
				return ErrForbidden
			}
			return githubRequestError("GitHub team membership request", response, err)
		}
		for _, member := range members {
			if member.GetID() == userID && member.Inherited != nil && !member.GetInherited() {
				return nil
			}
		}
		if response.NextPage == 0 {
			return ErrForbidden
		}
		options.Page = response.NextPage
	}
	return fmt.Errorf("GitHub team directory exceeded the login page limit")
}

// githubRequestError retains cancellation and status without logging provider response bodies.
func githubRequestError(operation string, response *sdk.Response, err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return fmt.Errorf("%s: %w", operation, context.Canceled)
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("%s: %w", operation, context.DeadlineExceeded)
	case response != nil:
		return fmt.Errorf("%s returned HTTP %d", operation, response.StatusCode)
	default:
		return fmt.Errorf("%s failed", operation)
	}
}
