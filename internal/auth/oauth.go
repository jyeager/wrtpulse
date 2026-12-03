package auth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/jyeager/wrtpulse/internal/store"
)

// ExternalIdentity is the normalized user identity returned by OIDC or GitHub OAuth.
type ExternalIdentity struct {
	Provider      string
	Email         string
	EmailVerified bool
	Subject       string
	Username      string
	Name          string
	Groups        []string
	ReturnTo      string
}

type oauthState struct {
	Provider     string
	CodeVerifier string
	Nonce        string
	ReturnTo     string
	ExpiresAt    time.Time
}

type oidcDiscoveryDoc struct {
	Issuer                string `json:"issuer"`
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	UserinfoEndpoint      string `json:"userinfo_endpoint"`
}

// OAuthManager orchestrates OIDC (Authorization Code + PKCE S256) and GitHub OAuth flows.
type OAuthManager struct {
	httpClient *http.Client
	mu         sync.Mutex
	states     map[string]oauthState
	// Overridable endpoints for unit tests (defaults to github.com / api.github.com).
	GitHubAuthURL  string
	GitHubTokenURL string
	GitHubAPIURL   string
}

// NewOAuthManager returns a ready-to-use OAuthManager.
func NewOAuthManager() *OAuthManager {
	return &OAuthManager{
		httpClient:     &http.Client{Timeout: 12 * time.Second},
		states:         make(map[string]oauthState),
		GitHubAuthURL:  "https://github.com/login/oauth/authorize",
		GitHubTokenURL: "https://github.com/login/oauth/access_token",
		GitHubAPIURL:   "https://api.github.com",
	}
}

func (m *OAuthManager) putState(state string, st oauthState) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	for k, v := range m.states {
		if now.After(v.ExpiresAt) {
			delete(m.states, k)
		}
	}
	m.states[state] = st
}

func (m *OAuthManager) popState(state, expectedProvider string) (oauthState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st, ok := m.states[state]
	if !ok {
		return oauthState{}, errors.New("invalid or expired OAuth state")
	}
	delete(m.states, state)
	if time.Now().After(st.ExpiresAt) {
		return oauthState{}, errors.New("OAuth state expired")
	}
	if st.Provider != expectedProvider {
		return oauthState{}, errors.New("OAuth state provider mismatch")
	}
	return st, nil
}

func (m *OAuthManager) discoverOIDC(ctx context.Context, issuerURL string) (oidcDiscoveryDoc, error) {
	issuer := strings.TrimRight(strings.TrimSpace(issuerURL), "/")
	if issuer == "" {
		return oidcDiscoveryDoc{}, errors.New("OIDC issuer URL is not configured")
	}
	discURL := issuer + "/.well-known/openid-configuration"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, discURL, nil)
	if err != nil {
		return oidcDiscoveryDoc{}, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return oidcDiscoveryDoc{}, fmt.Errorf("fetch OIDC discovery document: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return oidcDiscoveryDoc{}, fmt.Errorf("OIDC discovery returned HTTP %d", resp.StatusCode)
	}
	var doc oidcDiscoveryDoc
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&doc); err != nil {
		return oidcDiscoveryDoc{}, fmt.Errorf("decode OIDC discovery: %w", err)
	}
	if doc.AuthorizationEndpoint == "" || doc.TokenEndpoint == "" {
		return oidcDiscoveryDoc{}, errors.New("OIDC discovery document missing authorization_endpoint or token_endpoint")
	}
	return doc, nil
}

// BeginOIDC generates PKCE S256 + state + nonce and returns the OIDC authorize redirect URL.
func (m *OAuthManager) BeginOIDC(ctx context.Context, cfg store.AuthSettings, redirectURI, returnTo string) (string, error) {
	if !cfg.OIDCEnabled || cfg.OIDCClientID == "" || cfg.OIDCIssuerURL == "" {
		return "", errors.New("OIDC provider is not configured")
	}
	doc, err := m.discoverOIDC(ctx, cfg.OIDCIssuerURL)
	if err != nil {
		return "", err
	}
	state, err := GenerateRandomToken(24)
	if err != nil {
		return "", err
	}
	verifier, err := GenerateRandomToken(32)
	if err != nil {
		return "", err
	}
	nonce, err := GenerateRandomToken(24)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	m.putState(state, oauthState{
		Provider:     "oidc",
		CodeVerifier: verifier,
		Nonce:        nonce,
		ReturnTo:     sanitizeReturnTo(returnTo),
		ExpiresAt:    time.Now().Add(10 * time.Minute),
	})

	u, err := url.Parse(doc.AuthorizationEndpoint)
	if err != nil {
		return "", err
	}
	scopes := strings.TrimSpace(cfg.OIDCScopes)
	if scopes == "" {
		scopes = "openid email profile"
	}
	q := u.Query()
	q.Set("response_type", "code")
	q.Set("client_id", cfg.OIDCClientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("scope", scopes)
	q.Set("state", state)
	q.Set("nonce", nonce)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// CompleteOIDC validates state, exchanges the authorization code with PKCE, and returns normalized claims.
func (m *OAuthManager) CompleteOIDC(ctx context.Context, cfg store.AuthSettings, redirectURI, code, state string) (ExternalIdentity, error) {
	st, err := m.popState(state, "oidc")
	if err != nil {
		return ExternalIdentity{}, err
	}
	if strings.TrimSpace(code) == "" {
		return ExternalIdentity{}, errors.New("missing authorization code")
	}
	doc, err := m.discoverOIDC(ctx, cfg.OIDCIssuerURL)
	if err != nil {
		return ExternalIdentity{}, err
	}

	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	form.Set("client_id", cfg.OIDCClientID)
	form.Set("code_verifier", st.CodeVerifier)
	if cfg.OIDCClientSecret != "" {
		form.Set("client_secret", cfg.OIDCClientSecret)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, doc.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return ExternalIdentity{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return ExternalIdentity{}, fmt.Errorf("OIDC token exchange: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return ExternalIdentity{}, fmt.Errorf("OIDC token endpoint returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var tokenResp struct {
		AccessToken string `json:"access_token"`
		IDToken     string `json:"id_token"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&tokenResp); err != nil {
		return ExternalIdentity{}, fmt.Errorf("decode OIDC token response: %w", err)
	}

	claims := map[string]any{}
	if tokenResp.IDToken != "" {
		idClaims, parseErr := parseJWTPayload(tokenResp.IDToken)
		if parseErr != nil {
			return ExternalIdentity{}, fmt.Errorf("parse OIDC id_token: %w", parseErr)
		}
		if nonceVal, ok := idClaims["nonce"].(string); ok && nonceVal != "" && nonceVal != st.Nonce {
			return ExternalIdentity{}, errors.New("OIDC id_token nonce mismatch")
		}
		for k, v := range idClaims {
			claims[k] = v
		}
	}

	// Enrich with UserInfo endpoint if available and access_token was issued.
	if doc.UserinfoEndpoint != "" && tokenResp.AccessToken != "" {
		uiReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, doc.UserinfoEndpoint, nil)
		uiReq.Header.Set("Authorization", "Bearer "+tokenResp.AccessToken)
		uiReq.Header.Set("Accept", "application/json")
		if uiResp, uiErr := m.httpClient.Do(uiReq); uiErr == nil {
			defer func() { _ = uiResp.Body.Close() }()
			if uiResp.StatusCode == http.StatusOK {
				var uiClaims map[string]any
				if json.NewDecoder(io.LimitReader(uiResp.Body, 1<<20)).Decode(&uiClaims) == nil {
					for k, v := range uiClaims {
						if _, exists := claims[k]; !exists || claims[k] == "" {
							claims[k] = v
						}
					}
				}
			}
		}
	}

	id := ExternalIdentity{
		Provider: "oidc",
		Email:    strings.ToLower(strings.TrimSpace(claimString(claims, "email"))),
		Subject:  strings.TrimSpace(claimString(claims, "sub")),
		Username: strings.ToLower(strings.TrimSpace(claimString(claims, "preferred_username"))),
		Name:     strings.TrimSpace(claimString(claims, "name")),
		ReturnTo: st.ReturnTo,
	}
	if v, ok := claims["email_verified"].(bool); ok {
		id.EmailVerified = v
	} else {
		id.EmailVerified = id.Email != ""
	}
	if id.Name == "" {
		id.Name = id.Username
	}
	if id.Name == "" {
		id.Name = id.Email
	}

	groupsClaim := strings.TrimSpace(cfg.OIDCGroupsClaim)
	if groupsClaim == "" {
		groupsClaim = "groups"
	}
	id.Groups = extractStringSlice(claims[groupsClaim])
	return id, nil
}

// BeginGitHub generates OAuth state and returns the GitHub authorization URL.
func (m *OAuthManager) BeginGitHub(cfg store.AuthSettings, redirectURI, returnTo string) (string, error) {
	if !cfg.GitHubEnabled || cfg.GitHubClientID == "" || cfg.GitHubClientSecret == "" {
		return "", errors.New("GitHub OAuth provider is not configured")
	}
	state, err := GenerateRandomToken(24)
	if err != nil {
		return "", err
	}
	m.putState(state, oauthState{
		Provider:  "github",
		ReturnTo:  sanitizeReturnTo(returnTo),
		ExpiresAt: time.Now().Add(10 * time.Minute),
	})

	u, err := url.Parse(m.GitHubAuthURL)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("client_id", cfg.GitHubClientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("scope", "read:user user:email")
	q.Set("state", state)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// CompleteGitHub validates state, exchanges the GitHub code, and fetches verified user info.
func (m *OAuthManager) CompleteGitHub(ctx context.Context, cfg store.AuthSettings, redirectURI, code, state string) (ExternalIdentity, error) {
	st, err := m.popState(state, "github")
	if err != nil {
		return ExternalIdentity{}, err
	}
	if strings.TrimSpace(code) == "" {
		return ExternalIdentity{}, errors.New("missing authorization code")
	}

	form := url.Values{}
	form.Set("client_id", cfg.GitHubClientID)
	form.Set("client_secret", cfg.GitHubClientSecret)
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.GitHubTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return ExternalIdentity{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return ExternalIdentity{}, fmt.Errorf("GitHub token exchange: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	var tokenResp struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
		ErrorDesc   string `json:"error_description"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&tokenResp); err != nil {
		return ExternalIdentity{}, fmt.Errorf("decode GitHub token response: %w", err)
	}
	if tokenResp.Error != "" || tokenResp.AccessToken == "" {
		return ExternalIdentity{}, fmt.Errorf("GitHub OAuth error: %s %s", tokenResp.Error, tokenResp.ErrorDesc)
	}

	// Fetch GitHub profile.
	userReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(m.GitHubAPIURL, "/")+"/user", nil)
	userReq.Header.Set("Authorization", "Bearer "+tokenResp.AccessToken)
	userReq.Header.Set("Accept", "application/vnd.github+json")
	userReq.Header.Set("User-Agent", "wrtpulse")
	userResp, err := m.httpClient.Do(userReq)
	if err != nil {
		return ExternalIdentity{}, fmt.Errorf("fetch GitHub user: %w", err)
	}
	defer func() { _ = userResp.Body.Close() }()
	if userResp.StatusCode != http.StatusOK {
		return ExternalIdentity{}, fmt.Errorf("GitHub /user returned HTTP %d", userResp.StatusCode)
	}
	var ghUser struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
		Name  string `json:"name"`
		Email string `json:"email"`
	}
	if err := json.NewDecoder(io.LimitReader(userResp.Body, 1<<20)).Decode(&ghUser); err != nil {
		return ExternalIdentity{}, fmt.Errorf("decode GitHub user: %w", err)
	}

	email := strings.ToLower(strings.TrimSpace(ghUser.Email))
	emailVerified := false

	// Fetch verified emails so private GitHub emails still match the allowlist.
	emailsReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(m.GitHubAPIURL, "/")+"/user/emails", nil)
	emailsReq.Header.Set("Authorization", "Bearer "+tokenResp.AccessToken)
	emailsReq.Header.Set("Accept", "application/vnd.github+json")
	emailsReq.Header.Set("User-Agent", "wrtpulse")
	if emailsResp, eErr := m.httpClient.Do(emailsReq); eErr == nil {
		defer func() { _ = emailsResp.Body.Close() }()
		if emailsResp.StatusCode == http.StatusOK {
			var emails []struct {
				Email    string `json:"email"`
				Primary  bool   `json:"primary"`
				Verified bool   `json:"verified"`
			}
			if json.NewDecoder(io.LimitReader(emailsResp.Body, 1<<20)).Decode(&emails) == nil {
				for _, e := range emails {
					if e.Primary && e.Verified {
						email = strings.ToLower(strings.TrimSpace(e.Email))
						emailVerified = true
						break
					}
				}
				if !emailVerified {
					for _, e := range emails {
						if e.Verified {
							email = strings.ToLower(strings.TrimSpace(e.Email))
							emailVerified = true
							break
						}
					}
				}
			}
		}
	}

	name := strings.TrimSpace(ghUser.Name)
	if name == "" {
		name = ghUser.Login
	}
	return ExternalIdentity{
		Provider:      "github",
		Email:         email,
		EmailVerified: emailVerified,
		Subject:       fmt.Sprintf("%d", ghUser.ID),
		Username:      strings.ToLower(strings.TrimSpace(ghUser.Login)),
		Name:          name,
		ReturnTo:      st.ReturnTo,
	}, nil
}

func parseJWTPayload(jwt string) (map[string]any, error) {
	parts := strings.Split(jwt, ".")
	if len(parts) < 2 {
		return nil, errors.New("malformed JWT")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, err
	}
	var claims map[string]any
	if err := json.Unmarshal(payload, &claims); err != nil {
		return nil, err
	}
	return claims, nil
}

func claimString(m map[string]any, key string) string {
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

func extractStringSlice(raw any) []string {
	switch v := raw.(type) {
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	case []string:
		return v
	case string:
		if strings.TrimSpace(v) == "" {
			return nil
		}
		return []string{strings.TrimSpace(v)}
	default:
		return nil
	}
}

func sanitizeReturnTo(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") {
		return "/"
	}
	return raw
}
