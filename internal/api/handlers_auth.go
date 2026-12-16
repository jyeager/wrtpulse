package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jyeager/wrtpulse/internal/auth"
	"github.com/jyeager/wrtpulse/internal/config"
	"github.com/jyeager/wrtpulse/internal/store"
)

func (s *Server) handleOAuthLogin(w http.ResponseWriter, r *http.Request) {
	rc := auth.FromContext(r.Context())
	clientIP := rc.ClientIP.String()
	if !s.loginLimiter.Allow("oauth:" + clientIP) {
		writeError(w, http.StatusTooManyRequests, "too many login attempts; please wait a moment")
		return
	}

	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	cfg, err := s.store.GetAuthSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load auth settings")
		return
	}
	redirectURI := s.oauthRedirectURI(r, cfg, provider)
	returnTo := r.URL.Query().Get("return_to")

	var authURL string
	switch provider {
	case "oidc":
		authURL, err = s.oauth.BeginOIDC(r.Context(), cfg, redirectURI, returnTo)
	case "github":
		authURL, err = s.oauth.BeginGitHub(cfg, redirectURI, returnTo)
	default:
		writeError(w, http.StatusNotFound, "unknown auth provider")
		return
	}
	if err != nil {
		http.Redirect(w, r, "/login?error="+url.QueryEscape(err.Error()), http.StatusFound)
		return
	}
	http.Redirect(w, r, authURL, http.StatusFound)
}

func (s *Server) handleOAuthCallback(w http.ResponseWriter, r *http.Request) {
	rc := auth.FromContext(r.Context())
	clientIP := rc.ClientIP.String()
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))

	if errParam := strings.TrimSpace(r.URL.Query().Get("error")); errParam != "" {
		_ = s.store.RecordAuditEvent(r.Context(), "oauth_provider_error", clientIP, string(rc.Zone), "", provider+": "+errParam)
		http.Redirect(w, r, "/login?error="+url.QueryEscape(errParam), http.StatusFound)
		return
	}

	cfg, err := s.store.GetAuthSettings(r.Context())
	if err != nil {
		http.Redirect(w, r, "/login?error=internal_error", http.StatusFound)
		return
	}

	code := r.URL.Query().Get("code")
	state := r.URL.Query().Get("state")
	redirectURI := s.oauthRedirectURI(r, cfg, provider)

	var ident auth.ExternalIdentity
	switch provider {
	case "oidc":
		ident, err = s.oauth.CompleteOIDC(r.Context(), cfg, redirectURI, code, state)
	case "github":
		ident, err = s.oauth.CompleteGitHub(r.Context(), cfg, redirectURI, code, state)
	default:
		http.Redirect(w, r, "/login?error=unknown_provider", http.StatusFound)
		return
	}
	if err != nil {
		_ = s.store.RecordAuditEvent(r.Context(), "oauth_callback_failed", clientIP, string(rc.Zone), "", provider+": "+err.Error())
		http.Redirect(w, r, "/login?error="+url.QueryEscape("Sign-in failed: "+err.Error()), http.StatusFound)
		return
	}

	// Only trust verified emails when matching email rules.
	matchEmail := ""
	if ident.EmailVerified {
		matchEmail = ident.Email
	}
	role, allowed, err := s.store.MatchAllowlist(r.Context(), provider, matchEmail, ident.Subject, ident.Username, ident.Groups)
	if err != nil {
		http.Redirect(w, r, "/login?error=allowlist_error", http.StatusFound)
		return
	}
	actor := ident.Email
	if actor == "" {
		actor = ident.Username
	}
	if actor == "" {
		actor = ident.Subject
	}
	if !allowed {
		_ = s.store.RecordAuditEvent(r.Context(), "login_denied", clientIP, string(rc.Zone), actor, fmt.Sprintf("provider=%s not on allowlist", provider))
		http.Redirect(w, r, "/login?error=access_denied", http.StatusFound)
		return
	}

	if err := s.issueSessionCookie(w, r, cfg, actor, ident.Name, provider, role, clientIP); err != nil {
		http.Redirect(w, r, "/login?error=session_error", http.StatusFound)
		return
	}
	_ = s.store.RecordAuditEvent(r.Context(), "login_success", clientIP, string(rc.Zone), actor, fmt.Sprintf("provider=%s role=%s", provider, role))

	dest := ident.ReturnTo
	if dest == "" {
		dest = "/"
	}
	http.Redirect(w, r, dest, http.StatusFound)
}

// handleBreakGlassLogin authenticates the optional local Argon2id admin account.
// Strictly enforces PRD 0005: external requests ALWAYS receive 403 Forbidden.
func (s *Server) handleBreakGlassLogin(w http.ResponseWriter, r *http.Request) {
	rc := auth.FromContext(r.Context())
	clientIP := rc.ClientIP.String()
	if rc.Zone != auth.ZoneInternal {
		_ = s.store.RecordAuditEvent(r.Context(), "breakglass_external_blocked", clientIP, string(rc.Zone), "", "rejected external break-glass attempt")
		writeError(w, http.StatusForbidden, "break-glass local admin login is restricted to trusted internal networks")
		return
	}
	if !s.loginLimiter.Allow("breakglass:" + clientIP) {
		_ = s.store.RecordAuditEvent(r.Context(), "breakglass_rate_limited", clientIP, string(rc.Zone), "", "too many attempts")
		writeError(w, http.StatusTooManyRequests, "too many login attempts; please try again later")
		return
	}

	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	cfg, err := s.store.GetAuthSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load auth settings")
		return
	}
	if !cfg.BreakGlassEnabled || cfg.BreakGlassPasswordHash == "" {
		writeError(w, http.StatusForbidden, "break-glass local admin is not enabled")
		return
	}

	user := strings.TrimSpace(req.Username)
	if !strings.EqualFold(user, cfg.BreakGlassUsername) || !auth.VerifyPassword(req.Password, cfg.BreakGlassPasswordHash) {
		_ = s.store.RecordAuditEvent(r.Context(), "breakglass_login_failed", clientIP, string(rc.Zone), user, "invalid credentials")
		writeError(w, http.StatusUnauthorized, "invalid username or password")
		return
	}

	if err := s.issueSessionCookie(w, r, cfg, cfg.BreakGlassUsername+"@local", "Local Admin ("+cfg.BreakGlassUsername+")", "breakglass", string(auth.RoleAdmin), clientIP); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create session")
		return
	}
	_ = s.store.RecordAuditEvent(r.Context(), "breakglass_login_success", clientIP, string(rc.Zone), cfg.BreakGlassUsername, "internal break-glass admin login")
	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": true,
		"role":          auth.RoleAdmin,
		"user_name":     "Local Admin (" + cfg.BreakGlassUsername + ")",
		"provider":      "breakglass",
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	rc := auth.FromContext(r.Context())
	if cookie, err := r.Cookie(auth.SessionCookieName); err == nil && strings.TrimSpace(cookie.Value) != "" {
		_ = s.store.DeleteSessionByHash(r.Context(), auth.HashSessionToken(cookie.Value))
	}
	http.SetCookie(w, &http.Cookie{
		Name:     auth.SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isRequestHTTPS(r),
	})
	if rc.Authenticated {
		_ = s.store.RecordAuditEvent(r.Context(), "logout", rc.ClientIP.String(), string(rc.Zone), rc.UserEmail, "user signed out")
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleGetAuthSettings(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetAuthSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"settings":            cfg,
		"oidc_redirect_uri":   s.oauthRedirectURI(r, cfg, "oidc"),
		"github_redirect_uri": s.oauthRedirectURI(r, cfg, "github"),
	})
}

func (s *Server) handleUpdateAuthSettings(w http.ResponseWriter, r *http.Request) {
	var upd store.AuthSettingsUpdate
	if err := json.NewDecoder(r.Body).Decode(&upd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	// Validate CIDR / IP lists before persisting.
	if _, err := config.ParsePrefixes(strings.Join(upd.TrustedProxies, ",")); err != nil {
		writeError(w, http.StatusBadRequest, "invalid trusted_proxies: "+err.Error())
		return
	}
	if _, err := config.ParsePrefixes(strings.Join(upd.InternalCIDRs, ",")); err != nil {
		writeError(w, http.StatusBadRequest, "invalid internal_cidrs: "+err.Error())
		return
	}
	if ext := strings.TrimSpace(upd.ExternalURL); ext != "" {
		u, err := url.Parse(ext)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			writeError(w, http.StatusBadRequest, "external_url must be a valid http:// or https:// URL")
			return
		}
	}

	cur, err := s.store.GetAuthSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	cur.TrustedProxies = cleanStringList(upd.TrustedProxies)
	cur.InternalCIDRs = cleanStringList(upd.InternalCIDRs)
	if upd.UntrustedVLANIDs != nil {
		cur.UntrustedVLANIDs = upd.UntrustedVLANIDs
	}
	cur.ExternalURL = strings.TrimRight(strings.TrimSpace(upd.ExternalURL), "/")
	if upd.SessionIdleSec > 0 {
		cur.SessionIdleSec = upd.SessionIdleSec
	}
	if upd.SessionMaxSec > 0 {
		cur.SessionMaxSec = upd.SessionMaxSec
	}

	cur.OIDCEnabled = upd.OIDCEnabled
	cur.OIDCIssuerURL = strings.TrimSpace(upd.OIDCIssuerURL)
	cur.OIDCClientID = strings.TrimSpace(upd.OIDCClientID)
	if upd.OIDCClientSecret != nil {
		cur.OIDCClientSecret = strings.TrimSpace(*upd.OIDCClientSecret)
	}
	if strings.TrimSpace(upd.OIDCScopes) != "" {
		cur.OIDCScopes = strings.TrimSpace(upd.OIDCScopes)
	}
	if strings.TrimSpace(upd.OIDCGroupsClaim) != "" {
		cur.OIDCGroupsClaim = strings.TrimSpace(upd.OIDCGroupsClaim)
	}

	cur.GitHubEnabled = upd.GitHubEnabled
	cur.GitHubClientID = strings.TrimSpace(upd.GitHubClientID)
	if upd.GitHubClientSecret != nil {
		cur.GitHubClientSecret = strings.TrimSpace(*upd.GitHubClientSecret)
	}

	cur.BreakGlassEnabled = upd.BreakGlassEnabled
	if strings.TrimSpace(upd.BreakGlassUsername) != "" {
		cur.BreakGlassUsername = strings.TrimSpace(upd.BreakGlassUsername)
	}
	if upd.BreakGlassPassword != nil && *upd.BreakGlassPassword != "" {
		hash, hErr := auth.HashPassword(*upd.BreakGlassPassword)
		if hErr != nil {
			writeError(w, http.StatusBadRequest, hErr.Error())
			return
		}
		cur.BreakGlassPasswordHash = hash
	}
	if cur.BreakGlassEnabled && cur.BreakGlassPasswordHash == "" {
		writeError(w, http.StatusBadRequest, "set a break-glass password (at least 10 characters) when enabling break-glass admin")
		return
	}

	if err := s.store.SaveAuthSettings(r.Context(), cur); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	updated, err := s.store.RecomputeAuthConfigured(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	rc := auth.FromContext(r.Context())
	_ = s.store.RecordAuditEvent(r.Context(), "auth_settings_updated", rc.ClientIP.String(), string(rc.Zone), rc.UserEmail, fmt.Sprintf("oidc=%v github=%v breakglass=%v auth_configured=%v", updated.OIDCEnabled, updated.GitHubEnabled, updated.BreakGlassEnabled, updated.AuthConfigured))

	writeJSON(w, http.StatusOK, map[string]any{
		"settings":            updated,
		"oidc_redirect_uri":   s.oauthRedirectURI(r, updated, "oidc"),
		"github_redirect_uri": s.oauthRedirectURI(r, updated, "github"),
	})
}

func (s *Server) handleListAllowlist(w http.ResponseWriter, r *http.Request) {
	entries, err := s.store.ListAllowlist(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, entries)
}

func (s *Server) handleCreateAllowlist(w http.ResponseWriter, r *http.Request) {
	var req store.AuthAllowlistEntry
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	created, err := s.store.CreateAllowlistEntry(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rc := auth.FromContext(r.Context())
	_ = s.store.RecordAuditEvent(r.Context(), "allowlist_added", rc.ClientIP.String(), string(rc.Zone), rc.UserEmail, fmt.Sprintf("%s:%s=%s role=%s", created.Provider, created.MatchType, created.MatchValue, created.Role))
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleUpdateAllowlist(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Role  string `json:"role"`
		Notes string `json:"notes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	updated, err := s.store.UpdateAllowlistEntry(r.Context(), id, req.Role, req.Notes)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "allowlist entry not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rc := auth.FromContext(r.Context())
	_ = s.store.RecordAuditEvent(r.Context(), "allowlist_updated", rc.ClientIP.String(), string(rc.Zone), rc.UserEmail, fmt.Sprintf("id=%s value=%s role=%s", updated.ID, updated.MatchValue, updated.Role))
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteAllowlist(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	err := s.store.DeleteAllowlistEntry(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "allowlist entry not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	rc := auth.FromContext(r.Context())
	_ = s.store.RecordAuditEvent(r.Context(), "allowlist_deleted", rc.ClientIP.String(), string(rc.Zone), rc.UserEmail, "id="+id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	currentHash := ""
	if cookie, err := r.Cookie(auth.SessionCookieName); err == nil && strings.TrimSpace(cookie.Value) != "" {
		currentHash = auth.HashSessionToken(cookie.Value)
	}
	sessions, err := s.store.ListSessions(r.Context(), currentHash)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sessions)
}

func (s *Server) handleDeleteSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	err := s.store.DeleteSessionByID(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	rc := auth.FromContext(r.Context())
	_ = s.store.RecordAuditEvent(r.Context(), "session_revoked", rc.ClientIP.String(), string(rc.Zone), rc.UserEmail, "session="+id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeleteAllSessions(w http.ResponseWriter, r *http.Request) {
	count, err := s.store.DeleteAllSessions(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	rc := auth.FromContext(r.Context())
	_ = s.store.RecordAuditEvent(r.Context(), "sessions_revoked_all", rc.ClientIP.String(), string(rc.Zone), rc.UserEmail, fmt.Sprintf("revoked=%d", count))
	writeJSON(w, http.StatusOK, map[string]any{"revoked": count})
}

func (s *Server) handleListAuthAudit(w http.ResponseWriter, r *http.Request) {
	limit := 100
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 && v <= 500 {
			limit = v
		}
	}
	events, err := s.store.ListAuditEvents(r.Context(), limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, events)
}

func (s *Server) handleGetEncryptionStatus(w http.ResponseWriter, r *http.Request) {
	c := s.store.Cipher()
	if c == nil {
		writeError(w, http.StatusInternalServerError, "encryption cipher unavailable")
		return
	}
	writeJSON(w, http.StatusOK, c.Metadata())
}

func (s *Server) handleRetrieveEncryptionKeyBackup(w http.ResponseWriter, r *http.Request) {
	c := s.store.Cipher()
	if c == nil {
		writeError(w, http.StatusInternalServerError, "encryption cipher unavailable")
		return
	}
	rc := auth.FromContext(r.Context())
	meta := c.Metadata()
	_ = s.store.RecordAuditEvent(
		r.Context(),
		"encryption_key_backup_retrieved",
		rc.ClientIP.String(),
		string(rc.Zone),
		rc.UserEmail,
		fmt.Sprintf("source=%s fingerprint=%s", meta.Source, meta.Fingerprint),
	)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	writeJSON(w, http.StatusOK, map[string]any{
		"master_key_base64": c.ExportKeyBase64(),
		"fingerprint":       meta.Fingerprint,
		"source":            meta.Source,
		"algorithm":         meta.Algorithm,
		"filename":          "wrtpulse_master_key",
	})
}

func (s *Server) issueSessionCookie(w http.ResponseWriter, r *http.Request, cfg store.AuthSettings, email, name, provider, role, clientIP string) error {
	rawToken, err := auth.GenerateRandomToken(32)
	if err != nil {
		return err
	}
	isBreakGlass := provider == "breakglass" || provider == "local"
	ttl := time.Duration(cfg.SessionIdleSec) * time.Second
	if ttl <= 0 {
		ttl = 7 * 24 * time.Hour
	}
	if isBreakGlass && ttl > 4*time.Hour {
		ttl = 4 * time.Hour
	}
	now := time.Now().UTC()
	sess := store.AuthSession{
		TokenHash:  auth.HashSessionToken(rawToken),
		UserEmail:  email,
		UserName:   name,
		Provider:   provider,
		Role:       role,
		CreatedIP:  clientIP,
		UserAgent:  truncateString(r.UserAgent(), 200),
		CreatedAt:  now,
		LastSeenAt: now,
		ExpiresAt:  now.Add(ttl),
	}
	if err := s.store.CreateSession(r.Context(), sess); err != nil {
		return err
	}
	cookie := &http.Cookie{
		Name:     auth.SessionCookieName,
		Value:    rawToken,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isRequestHTTPS(r),
	}
	// Break-glass admin sessions use a browser-session cookie (cleared on browser close)
	// and are also revoked on server restart; SSO sessions persist across browser restarts.
	if !isBreakGlass {
		cookie.Expires = sess.ExpiresAt
		cookie.MaxAge = int(ttl.Seconds())
	}
	http.SetCookie(w, cookie)
	return nil
}

func (s *Server) oauthRedirectURI(r *http.Request, cfg store.AuthSettings, provider string) string {
	base := strings.TrimRight(strings.TrimSpace(cfg.ExternalURL), "/")
	if base == "" {
		scheme := "http"
		if isRequestHTTPS(r) {
			scheme = "https"
		}
		host := strings.TrimSpace(r.Header.Get("X-Forwarded-Host"))
		if host == "" {
			host = r.Host
		}
		base = scheme + "://" + host
	}
	return base + "/auth/callback/" + provider
}

func isRequestHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

func cleanStringList(items []string) []string {
	out := make([]string, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, s := range items {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

func truncateString(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}
