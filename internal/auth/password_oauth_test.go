package auth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/jyeager/wrtpulse/internal/store"
)

func TestArgon2idPasswordHashAndVerify(t *testing.T) {
	if _, err := HashPassword("short"); err == nil {
		t.Fatal("expected error for password shorter than 10 characters")
	}
	hash, err := HashPassword("correct-horse-battery-staple")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !VerifyPassword("correct-horse-battery-staple", hash) {
		t.Fatal("VerifyPassword returned false for matching password")
	}
	if VerifyPassword("wrong-password-attempt", hash) {
		t.Fatal("VerifyPassword returned true for wrong password")
	}
}

func TestOIDCPKCEFlow(t *testing.T) {
	var seenChallenge string
	var seenNonce string

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"issuer":                 srv.URL,
				"authorization_endpoint": srv.URL + "/authorize",
				"token_endpoint":         srv.URL + "/token",
				"userinfo_endpoint":      srv.URL + "/userinfo",
			})
		case "/token":
			_ = r.ParseForm()
			verifier := r.FormValue("code_verifier")
			sum := sha256.Sum256([]byte(verifier))
			gotChallenge := base64.RawURLEncoding.EncodeToString(sum[:])
			if gotChallenge != seenChallenge {
				http.Error(w, "pkce mismatch", http.StatusBadRequest)
				return
			}
			header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none"}`))
			payloadBytes, _ := json.Marshal(map[string]any{
				"sub":            "user-123",
				"email":          "owner@example.com",
				"email_verified": true,
				"name":           "Network Owner",
				"nonce":          seenNonce,
				"groups":         []string{"admins", "homelab"},
			})
			payload := base64.RawURLEncoding.EncodeToString(payloadBytes)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"access_token": "tok-abc",
				"id_token":     header + "." + payload + ".sig",
			})
		case "/userinfo":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sub":   "user-123",
				"email": "owner@example.com",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	mgr := NewOAuthManager()
	cfg := store.AuthSettings{
		OIDCEnabled:     true,
		OIDCIssuerURL:   srv.URL,
		OIDCClientID:    "wrtpulse-client",
		OIDCScopes:      "openid email profile",
		OIDCGroupsClaim: "groups",
	}

	authURL, err := mgr.BeginOIDC(context.Background(), cfg, "https://pulse.example.com:8443/auth/callback/oidc", "/topology")
	if err != nil {
		t.Fatalf("BeginOIDC: %v", err)
	}
	u, err := url.Parse(authURL)
	if err != nil {
		t.Fatalf("parse authURL: %v", err)
	}
	if u.Query().Get("code_challenge_method") != "S256" {
		t.Fatalf("expected S256 PKCE, got %q", u.Query().Get("code_challenge_method"))
	}
	seenChallenge = u.Query().Get("code_challenge")
	seenNonce = u.Query().Get("nonce")
	state := u.Query().Get("state")

	ident, err := mgr.CompleteOIDC(context.Background(), cfg, "https://pulse.example.com:8443/auth/callback/oidc", "auth-code-1", state)
	if err != nil {
		t.Fatalf("CompleteOIDC: %v", err)
	}
	if ident.Email != "owner@example.com" || !ident.EmailVerified || ident.Subject != "user-123" {
		t.Errorf("unexpected identity: %+v", ident)
	}
	if len(ident.Groups) != 2 || ident.ReturnTo != "/topology" {
		t.Errorf("unexpected groups/returnTo: %+v", ident)
	}
}

func TestGitHubOAuthFlow(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "gh-token-1"})
		case "/user":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":    42,
				"login": "netadmin",
				"name":  "Net Admin",
			})
		case "/user/emails":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"email": "unverified@example.com", "primary": false, "verified": false},
				{"email": "admin@example.com", "primary": true, "verified": true},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	mgr := NewOAuthManager()
	mgr.GitHubAuthURL = srv.URL + "/authorize"
	mgr.GitHubTokenURL = srv.URL + "/token"
	mgr.GitHubAPIURL = srv.URL

	cfg := store.AuthSettings{
		GitHubEnabled:      true,
		GitHubClientID:     "gh-id",
		GitHubClientSecret: "gh-secret",
	}

	authURL, err := mgr.BeginGitHub(cfg, "https://pulse.example.com:8443/auth/callback/github", "/")
	if err != nil {
		t.Fatalf("BeginGitHub: %v", err)
	}
	u, _ := url.Parse(authURL)
	state := u.Query().Get("state")

	ident, err := mgr.CompleteGitHub(context.Background(), cfg, "https://pulse.example.com:8443/auth/callback/github", "gh-code", state)
	if err != nil {
		t.Fatalf("CompleteGitHub: %v", err)
	}
	if ident.Username != "netadmin" || ident.Email != "admin@example.com" || !ident.EmailVerified {
		t.Errorf("unexpected GitHub identity: %+v", ident)
	}
}
