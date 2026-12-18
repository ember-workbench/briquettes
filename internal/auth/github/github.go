package github

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/alexedwards/scs/v2"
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
	origin, teamPath, apiURL            string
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
		origin:        origin, teamPath: "/orgs/" + cfg.Organization + "/teams/" + cfg.Team + "/members", apiURL: githubAPI,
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
	var user Session
	if err := s.get(ctx, token, "/user", &user); err != nil {
		return "", nil, err
	}
	if user.UserID <= 0 || user.Login == "" {
		return "", nil, fmt.Errorf("GitHub returned an incomplete identity")
	}
	if err := s.requireDirectMember(ctx, token, user.UserID); err != nil {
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

func (s *Service) requireDirectMember(ctx context.Context, token *oauth2.Token, userID int64) error {
	for page := 1; page <= maxTeamPages; page++ {
		var members []struct {
			ID        int64 `json:"id"`
			Inherited *bool `json:"inherited"`
		}
		query := "?per_page=" + strconv.Itoa(teamPageSize) + "&page=" + strconv.Itoa(page)
		if err := s.get(ctx, token, s.teamPath+query, &members); err != nil {
			return err
		}
		for _, member := range members {
			if member.ID == userID && member.Inherited != nil && !*member.Inherited {
				return nil
			}
		}
		if len(members) < teamPageSize {
			return ErrForbidden
		}
	}
	return fmt.Errorf("GitHub team directory exceeded the login page limit")
}

func (s *Service) get(ctx context.Context, token *oauth2.Token, path string, out any) error {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, s.apiURL+path, nil)
	if err != nil {
		return fmt.Errorf("prepare GitHub identity request: %w", err)
	}
	r.Header.Set("Accept", "application/vnd.github+json")
	r.Header.Set("X-GitHub-Api-Version", githubAPIVersion)
	token.SetAuthHeader(r)
	res, err := s.client.Do(r)
	if err != nil {
		return fmt.Errorf("read GitHub identity: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound && strings.HasPrefix(path, s.teamPath) {
		return ErrForbidden
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("GitHub identity request returned HTTP %d", res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, responseBudget+1))
	if err != nil || len(body) > responseBudget || json.Unmarshal(body, out) != nil {
		return fmt.Errorf("invalid GitHub identity response")
	}
	return nil
}
