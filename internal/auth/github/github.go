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

	"github.com/lestrrat-go/jwx/v4/jwt"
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

// Config provides GitHub App credentials and the signed browser session policy.
type Config struct {
	Origin, Organization, Team, ClientID, ClientSecret string
	SigningKey                                         []byte
	Lifetime                                           time.Duration
}

// Service performs GitHub login, checks membership, and issues stateless sessions.
type Service struct {
	recordLogin              RecordLogin
	origin, teamPath, apiURL string
	key                      []byte
	lifetime                 time.Duration
	oauth                    oauth2.Config
	client                   *http.Client
	now                      func() time.Time
}

// New validates the deployment configuration without contacting GitHub.
func New(cfg Config, recordLogin RecordLogin) (*Service, error) {
	if recordLogin == nil {
		return nil, fmt.Errorf("login recorder is required")
	}
	origin, err := config.HTTPSOrigin(cfg.Origin)
	if err != nil {
		return nil, fmt.Errorf("browser origin: %w", err)
	}
	if !githubSlug.MatchString(cfg.Organization) || !githubSlug.MatchString(cfg.Team) ||
		strings.TrimSpace(cfg.ClientID) == "" || strings.TrimSpace(cfg.ClientSecret) == "" ||
		len(cfg.SigningKey) < minSigningKeyLength || cfg.Lifetime < time.Second {
		return nil, fmt.Errorf("GitHub organization, team, client credentials, signing key, and positive session lifetime are required")
	}
	return &Service{recordLogin: recordLogin, origin: origin, teamPath: "/orgs/" + cfg.Organization + "/teams/" + cfg.Team + "/members",
		apiURL: githubAPI, key: append([]byte(nil), cfg.SigningKey...), lifetime: cfg.Lifetime, now: time.Now,
		oauth: oauth2.Config{ClientID: cfg.ClientID, ClientSecret: cfg.ClientSecret, RedirectURL: origin + CallbackPath,
			Endpoint: oauth2.Endpoint{AuthURL: githubAuthorization, TokenURL: githubExchange, AuthStyle: oauth2.AuthStyleInParams}},
		client: &http.Client{Timeout: providerTimeout, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}}}, nil
}

// Begin creates a browser-bound challenge and the GitHub authorization URL.
func (s *Service) Begin(returnTo string) (string, *http.Cookie, error) {
	state, verifier := oauth2.GenerateVerifier(), oauth2.GenerateVerifier()
	challenge := jwt.NewBuilder().Claim(stateClaim, state).Claim(verifierClaim, verifier).Claim(returnToClaim, ReturnTo(returnTo))
	cookie, err := s.sign(ChallengeCookie, challenge, s.now().Add(challengeLifetime))
	if err != nil {
		return "", nil, err
	}
	return s.oauth.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier)), cookie, nil
}

// Finish exchanges a browser-bound authorization code and admits a direct team member.
// It drops the GitHub token after login and only returns Briquettes's session cookie.
func (s *Service) Finish(ctx context.Context, request *http.Request, code, state string) (string, *http.Cookie, error) {
	challenge, err := s.readCookie(request, ChallengeCookie)
	if err != nil {
		return "", nil, err
	}
	challengeState, _ := jwt.Get[string](challenge, stateClaim)
	verifier, _ := jwt.Get[string](challenge, verifierClaim)
	returnTo, _ := jwt.Get[string](challenge, returnToClaim)
	if code == "" || state == "" || verifier == "" || !hmac.Equal([]byte(state), []byte(challengeState)) {
		return "", nil, ErrUnauthorized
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
	session := jwt.NewBuilder().Subject(strconv.FormatInt(user.UserID, 10)).Claim(loginClaim, user.Login)
	cookie, err := s.sign(SessionCookie, session, s.now().Add(s.lifetime))
	if err != nil {
		return "", nil, err
	}
	if err := s.recordLogin(ctx, user.Actor()); err != nil {
		return "", nil, fmt.Errorf("record signed-in user: %w", err)
	}
	return ReturnTo(returnTo), cookie, nil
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
