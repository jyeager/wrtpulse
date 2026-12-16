package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// GetAuthSettings returns the persisted auth settings or safe defaults on first boot.
func (s *Store) GetAuthSettings(ctx context.Context) (AuthSettings, error) {
	var (
		cfg                AuthSettings
		authConfigured     int
		trustedJSON        string
		internalJSON       string
		untrustedVLANs     string
		oidcEnabled        int
		oidcSecretEnc      string
		githubEnabled      int
		githubSecretEnc    string
		breakglassEnabled  int
		breakglassPassHash string
		updatedAt          string
	)
	err := s.db.QueryRowContext(ctx, `
SELECT auth_configured, trusted_proxies_json, internal_cidrs_json,
       untrusted_vlan_ids_json, external_url, session_idle_sec, session_max_sec,
       oidc_enabled, oidc_issuer_url, oidc_client_id, oidc_client_secret_enc,
       oidc_scopes, oidc_groups_claim,
       github_enabled, github_client_id, github_client_secret_enc,
       breakglass_enabled, breakglass_username, breakglass_password_hash,
       updated_at
FROM auth_settings WHERE id = 1`).Scan(
		&authConfigured, &trustedJSON, &internalJSON,
		&untrustedVLANs, &cfg.ExternalURL, &cfg.SessionIdleSec, &cfg.SessionMaxSec,
		&oidcEnabled, &cfg.OIDCIssuerURL, &cfg.OIDCClientID, &oidcSecretEnc,
		&cfg.OIDCScopes, &cfg.OIDCGroupsClaim,
		&githubEnabled, &cfg.GitHubClientID, &githubSecretEnc,
		&breakglassEnabled, &cfg.BreakGlassUsername, &breakglassPassHash,
		&updatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return AuthSettings{
			AuthConfigured:     false,
			TrustedProxies:     []string{},
			InternalCIDRs:      []string{},
			UntrustedVLANIDs:   []int{},
			SessionIdleSec:     604800,
			SessionMaxSec:      2592000,
			OIDCScopes:         "openid email profile",
			OIDCGroupsClaim:    "groups",
			BreakGlassUsername: "admin",
		}, nil
	}
	if err != nil {
		return AuthSettings{}, fmt.Errorf("get auth_settings: %w", err)
	}
	cfg.AuthConfigured = authConfigured != 0
	cfg.TrustedProxies = []string{}
	_ = json.Unmarshal([]byte(trustedJSON), &cfg.TrustedProxies)
	cfg.InternalCIDRs = []string{}
	_ = json.Unmarshal([]byte(internalJSON), &cfg.InternalCIDRs)
	cfg.UntrustedVLANIDs = []int{}
	_ = json.Unmarshal([]byte(untrustedVLANs), &cfg.UntrustedVLANIDs)
	cfg.OIDCEnabled = oidcEnabled != 0
	if cfg.OIDCScopes == "" {
		cfg.OIDCScopes = "openid email profile"
	}
	if cfg.OIDCGroupsClaim == "" {
		cfg.OIDCGroupsClaim = "groups"
	}
	cfg.GitHubEnabled = githubEnabled != 0
	cfg.BreakGlassEnabled = breakglassEnabled != 0
	if cfg.BreakGlassUsername == "" {
		cfg.BreakGlassUsername = "admin"
	}
	cfg.BreakGlassPasswordHash = breakglassPassHash
	cfg.BreakGlassHasPass = breakglassPassHash != ""

	if oidcSecretEnc != "" {
		if plain, decErr := s.cipher.Decrypt(oidcSecretEnc); decErr == nil {
			cfg.OIDCClientSecret = plain
			cfg.OIDCHasSecret = plain != ""
		}
	}
	if githubSecretEnc != "" {
		if plain, decErr := s.cipher.Decrypt(githubSecretEnc); decErr == nil {
			cfg.GitHubClientSecret = plain
			cfg.GitHubHasSecret = plain != ""
		}
	}
	cfg.UpdatedAt = parseTime(updatedAt)
	return cfg, nil
}

// SaveAuthSettings upserts the singleton auth_settings record.
func (s *Store) SaveAuthSettings(ctx context.Context, cfg AuthSettings) error {
	if cfg.TrustedProxies == nil {
		cfg.TrustedProxies = []string{}
	}
	if cfg.InternalCIDRs == nil {
		cfg.InternalCIDRs = []string{}
	}
	if cfg.UntrustedVLANIDs == nil {
		cfg.UntrustedVLANIDs = []int{}
	}
	if cfg.SessionIdleSec <= 0 {
		cfg.SessionIdleSec = 604800
	}
	if cfg.SessionMaxSec <= 0 {
		cfg.SessionMaxSec = 2592000
	}
	if strings.TrimSpace(cfg.OIDCScopes) == "" {
		cfg.OIDCScopes = "openid email profile"
	}
	if strings.TrimSpace(cfg.OIDCGroupsClaim) == "" {
		cfg.OIDCGroupsClaim = "groups"
	}
	if strings.TrimSpace(cfg.BreakGlassUsername) == "" {
		cfg.BreakGlassUsername = "admin"
	}

	var oidcSecretEnc, githubSecretEnc string
	var err error
	if cfg.OIDCClientSecret != "" {
		oidcSecretEnc, err = s.cipher.Encrypt(cfg.OIDCClientSecret)
		if err != nil {
			return fmt.Errorf("encrypt oidc client secret: %w", err)
		}
	}
	if cfg.GitHubClientSecret != "" {
		githubSecretEnc, err = s.cipher.Encrypt(cfg.GitHubClientSecret)
		if err != nil {
			return fmt.Errorf("encrypt github client secret: %w", err)
		}
	}

	trustedJSON, _ := json.Marshal(cfg.TrustedProxies)
	internalJSON, _ := json.Marshal(cfg.InternalCIDRs)
	untrustedJSON, _ := json.Marshal(cfg.UntrustedVLANIDs)

	_, err = s.db.ExecContext(ctx, `
INSERT INTO auth_settings (
	id, auth_configured, trusted_proxies_json, internal_cidrs_json,
	untrusted_vlan_ids_json, external_url, session_idle_sec, session_max_sec,
	oidc_enabled, oidc_issuer_url, oidc_client_id, oidc_client_secret_enc,
	oidc_scopes, oidc_groups_claim,
	github_enabled, github_client_id, github_client_secret_enc,
	breakglass_enabled, breakglass_username, breakglass_password_hash,
	updated_at
) VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	auth_configured = excluded.auth_configured,
	trusted_proxies_json = excluded.trusted_proxies_json,
	internal_cidrs_json = excluded.internal_cidrs_json,
	untrusted_vlan_ids_json = excluded.untrusted_vlan_ids_json,
	external_url = excluded.external_url,
	session_idle_sec = excluded.session_idle_sec,
	session_max_sec = excluded.session_max_sec,
	oidc_enabled = excluded.oidc_enabled,
	oidc_issuer_url = excluded.oidc_issuer_url,
	oidc_client_id = excluded.oidc_client_id,
	oidc_client_secret_enc = excluded.oidc_client_secret_enc,
	oidc_scopes = excluded.oidc_scopes,
	oidc_groups_claim = excluded.oidc_groups_claim,
	github_enabled = excluded.github_enabled,
	github_client_id = excluded.github_client_id,
	github_client_secret_enc = excluded.github_client_secret_enc,
	breakglass_enabled = excluded.breakglass_enabled,
	breakglass_username = excluded.breakglass_username,
	breakglass_password_hash = excluded.breakglass_password_hash,
	updated_at = excluded.updated_at`,
		boolToInt(cfg.AuthConfigured), string(trustedJSON), string(internalJSON),
		string(untrustedJSON), strings.TrimSpace(cfg.ExternalURL), cfg.SessionIdleSec, cfg.SessionMaxSec,
		boolToInt(cfg.OIDCEnabled), strings.TrimSpace(cfg.OIDCIssuerURL), strings.TrimSpace(cfg.OIDCClientID), oidcSecretEnc,
		strings.TrimSpace(cfg.OIDCScopes), strings.TrimSpace(cfg.OIDCGroupsClaim),
		boolToInt(cfg.GitHubEnabled), strings.TrimSpace(cfg.GitHubClientID), githubSecretEnc,
		boolToInt(cfg.BreakGlassEnabled), strings.TrimSpace(cfg.BreakGlassUsername), cfg.BreakGlassPasswordHash,
		formatTime(time.Now().UTC()),
	)
	if err != nil {
		return fmt.Errorf("save auth_settings: %w", err)
	}
	return nil
}

// RecomputeAuthConfigured updates auth_settings.auth_configured based on whether at least
// one admin login path is active (break-glass admin with password, or an enabled OAuth
// provider with at least one admin allowlist entry).
func (s *Store) RecomputeAuthConfigured(ctx context.Context) (AuthSettings, error) {
	cfg, err := s.GetAuthSettings(ctx)
	if err != nil {
		return AuthSettings{}, err
	}
	allowlist, err := s.ListAllowlist(ctx)
	if err != nil {
		return AuthSettings{}, err
	}

	hasAdminRule := false
	for _, entry := range allowlist {
		if entry.Role != "admin" {
			continue
		}
		if (entry.Provider == "any" && (cfg.OIDCEnabled || cfg.GitHubEnabled)) ||
			(entry.Provider == "oidc" && cfg.OIDCEnabled) ||
			(entry.Provider == "github" && cfg.GitHubEnabled) {
			hasAdminRule = true
			break
		}
	}
	hasBreakGlass := cfg.BreakGlassEnabled && cfg.BreakGlassPasswordHash != ""
	configured := hasBreakGlass || hasAdminRule
	if cfg.AuthConfigured != configured {
		cfg.AuthConfigured = configured
		if err := s.SaveAuthSettings(ctx, cfg); err != nil {
			return AuthSettings{}, err
		}
	}
	return s.GetAuthSettings(ctx)
}

// AddTrustedProxy appends proxyCIDR to auth_settings.trusted_proxies if not already present.
func (s *Store) AddTrustedProxy(ctx context.Context, proxyCIDR string) error {
	proxyCIDR = strings.TrimSpace(proxyCIDR)
	if proxyCIDR == "" {
		return nil
	}
	cfg, err := s.GetAuthSettings(ctx)
	if err != nil {
		return err
	}
	for _, existing := range cfg.TrustedProxies {
		if strings.EqualFold(strings.TrimSpace(existing), proxyCIDR) {
			return nil
		}
	}
	cfg.TrustedProxies = append(cfg.TrustedProxies, proxyCIDR)
	return s.SaveAuthSettings(ctx, cfg)
}

// ListAllowlist returns all configured external access allowlist entries.
func (s *Store) ListAllowlist(ctx context.Context) ([]AuthAllowlistEntry, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, provider, match_type, match_value, role, notes, created_at, updated_at
FROM auth_allowlist
ORDER BY role ASC, provider ASC, match_type ASC, match_value ASC`)
	if err != nil {
		return nil, fmt.Errorf("list auth_allowlist: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]AuthAllowlistEntry, 0)
	for rows.Next() {
		var (
			e         AuthAllowlistEntry
			createdAt string
			updatedAt string
		)
		if err := rows.Scan(&e.ID, &e.Provider, &e.MatchType, &e.MatchValue, &e.Role, &e.Notes, &createdAt, &updatedAt); err != nil {
			return nil, fmt.Errorf("scan auth_allowlist: %w", err)
		}
		e.CreatedAt = parseTime(createdAt)
		e.UpdatedAt = parseTime(updatedAt)
		out = append(out, e)
	}
	return out, rows.Err()
}

// CreateAllowlistEntry adds a new allowlist rule. Role defaults to "viewer" (least privilege).
func (s *Store) CreateAllowlistEntry(ctx context.Context, entry AuthAllowlistEntry) (AuthAllowlistEntry, error) {
	entry.Provider = strings.ToLower(strings.TrimSpace(entry.Provider))
	if entry.Provider == "" {
		entry.Provider = "any"
	}
	if entry.Provider != "any" && entry.Provider != "oidc" && entry.Provider != "github" {
		return AuthAllowlistEntry{}, fmt.Errorf("invalid provider %q (must be any, oidc, or github)", entry.Provider)
	}
	entry.MatchType = strings.ToLower(strings.TrimSpace(entry.MatchType))
	if entry.MatchType == "" {
		entry.MatchType = "email"
	}
	if entry.MatchType != "email" && entry.MatchType != "subject" && entry.MatchType != "username" && entry.MatchType != "group" {
		return AuthAllowlistEntry{}, fmt.Errorf("invalid match_type %q", entry.MatchType)
	}
	entry.MatchValue = strings.TrimSpace(entry.MatchValue)
	if entry.MatchType == "email" || entry.MatchType == "username" {
		entry.MatchValue = strings.ToLower(entry.MatchValue)
	}
	if entry.MatchValue == "" {
		return AuthAllowlistEntry{}, errors.New("match_value is required")
	}
	entry.Role = strings.ToLower(strings.TrimSpace(entry.Role))
	if entry.Role == "" {
		entry.Role = "viewer"
	}
	if entry.Role != "viewer" && entry.Role != "admin" {
		return AuthAllowlistEntry{}, fmt.Errorf("invalid role %q (must be viewer or admin)", entry.Role)
	}

	now := time.Now().UTC()
	entry.ID = newID("allow")
	entry.CreatedAt = now
	entry.UpdatedAt = now

	_, err := s.db.ExecContext(ctx, `
INSERT INTO auth_allowlist (id, provider, match_type, match_value, role, notes, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		entry.ID, entry.Provider, entry.MatchType, entry.MatchValue, entry.Role,
		strings.TrimSpace(entry.Notes), formatTime(now), formatTime(now),
	)
	if err != nil {
		return AuthAllowlistEntry{}, fmt.Errorf("insert auth_allowlist: %w", err)
	}
	_, _ = s.RecomputeAuthConfigured(ctx)
	return entry, nil
}

// UpdateAllowlistEntry updates the role and/or notes of an existing allowlist rule.
func (s *Store) UpdateAllowlistEntry(ctx context.Context, id, role, notes string) (AuthAllowlistEntry, error) {
	role = strings.ToLower(strings.TrimSpace(role))
	if role != "viewer" && role != "admin" {
		return AuthAllowlistEntry{}, fmt.Errorf("invalid role %q (must be viewer or admin)", role)
	}
	now := time.Now().UTC()
	res, err := s.db.ExecContext(ctx, `
UPDATE auth_allowlist SET role = ?, notes = ?, updated_at = ? WHERE id = ?`,
		role, strings.TrimSpace(notes), formatTime(now), id,
	)
	if err != nil {
		return AuthAllowlistEntry{}, fmt.Errorf("update auth_allowlist: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return AuthAllowlistEntry{}, ErrNotFound
	}
	_, _ = s.RecomputeAuthConfigured(ctx)

	var (
		e         AuthAllowlistEntry
		createdAt string
		updatedAt string
	)
	err = s.db.QueryRowContext(ctx, `
SELECT id, provider, match_type, match_value, role, notes, created_at, updated_at
FROM auth_allowlist WHERE id = ?`, id).Scan(
		&e.ID, &e.Provider, &e.MatchType, &e.MatchValue, &e.Role, &e.Notes, &createdAt, &updatedAt,
	)
	if err != nil {
		return AuthAllowlistEntry{}, err
	}
	e.CreatedAt = parseTime(createdAt)
	e.UpdatedAt = parseTime(updatedAt)
	return e, nil
}

// DeleteAllowlistEntry deletes an allowlist entry by ID.
func (s *Store) DeleteAllowlistEntry(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM auth_allowlist WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete auth_allowlist: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	_, _ = s.RecomputeAuthConfigured(ctx)
	return nil
}

// MatchAllowlist evaluates an authenticated external identity against auth_allowlist.
// Fails closed (returns "", false) if no entry matches. If multiple entries match,
// "admin" takes precedence over "viewer".
func (s *Store) MatchAllowlist(ctx context.Context, provider, email, subject, username string, groups []string) (string, bool, error) {
	entries, err := s.ListAllowlist(ctx)
	if err != nil {
		return "", false, err
	}
	provider = strings.ToLower(strings.TrimSpace(provider))
	email = strings.ToLower(strings.TrimSpace(email))
	subject = strings.TrimSpace(subject)
	username = strings.ToLower(strings.TrimSpace(username))

	groupSet := make(map[string]struct{}, len(groups))
	for _, g := range groups {
		g = strings.TrimSpace(g)
		if g != "" {
			groupSet[strings.ToLower(g)] = struct{}{}
		}
	}

	matched := false
	role := "viewer"
	for _, e := range entries {
		if e.Provider != "any" && e.Provider != provider {
			continue
		}
		var hit bool
		switch e.MatchType {
		case "email":
			hit = email != "" && strings.EqualFold(email, e.MatchValue)
		case "subject":
			hit = subject != "" && subject == e.MatchValue
		case "username":
			hit = username != "" && strings.EqualFold(username, e.MatchValue)
		case "group":
			_, hit = groupSet[strings.ToLower(e.MatchValue)]
		}
		if hit {
			matched = true
			if e.Role == "admin" {
				role = "admin"
			}
		}
	}
	if !matched {
		return "", false, nil
	}
	return role, true, nil
}

// CreateSession stores a hashed server-side session token in SQLite.
func (s *Store) CreateSession(ctx context.Context, sess AuthSession) error {
	now := time.Now().UTC()
	if sess.CreatedAt.IsZero() {
		sess.CreatedAt = now
	}
	if sess.LastSeenAt.IsZero() {
		sess.LastSeenAt = now
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO auth_sessions (
	token_hash, user_email, user_name, provider, role,
	created_ip, user_agent, created_at, last_seen_at, expires_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sess.TokenHash, sess.UserEmail, sess.UserName, sess.Provider, sess.Role,
		sess.CreatedIP, sess.UserAgent, formatTime(sess.CreatedAt),
		formatTime(sess.LastSeenAt), formatTime(sess.ExpiresAt),
	)
	if err != nil {
		return fmt.Errorf("insert auth_session: %w", err)
	}
	return nil
}

// GetSession looks up a non-expired session by its SHA-256 token hash and updates last_seen_at.
func (s *Store) GetSession(ctx context.Context, tokenHash string) (AuthSession, error) {
	var (
		sess      AuthSession
		createdAt string
		lastSeen  string
		expiresAt string
	)
	err := s.db.QueryRowContext(ctx, `
SELECT token_hash, user_email, user_name, provider, role,
       created_ip, user_agent, created_at, last_seen_at, expires_at
FROM auth_sessions WHERE token_hash = ?`, tokenHash).Scan(
		&sess.TokenHash, &sess.UserEmail, &sess.UserName, &sess.Provider,
		&sess.Role, &sess.CreatedIP, &sess.UserAgent,
		&createdAt, &lastSeen, &expiresAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return AuthSession{}, ErrNotFound
	}
	if err != nil {
		return AuthSession{}, fmt.Errorf("query auth_session: %w", err)
	}
	sess.ID = shortSessionID(sess.TokenHash)
	sess.CreatedAt = parseTime(createdAt)
	sess.LastSeenAt = parseTime(lastSeen)
	sess.ExpiresAt = parseTime(expiresAt)
	now := time.Now().UTC()
	if now.After(sess.ExpiresAt) {
		_, _ = s.db.ExecContext(ctx, `DELETE FROM auth_sessions WHERE token_hash = ?`, tokenHash)
		return AuthSession{}, ErrNotFound
	}
	if now.Sub(sess.LastSeenAt) > time.Minute {
		_, _ = s.db.ExecContext(ctx, `UPDATE auth_sessions SET last_seen_at = ? WHERE token_hash = ?`, formatTime(now), tokenHash)
		sess.LastSeenAt = now
	}
	return sess, nil
}

// ListSessions returns all active (non-expired) sessions ordered by most recently seen.
func (s *Store) ListSessions(ctx context.Context, currentTokenHash string) ([]AuthSession, error) {
	now := formatTime(time.Now().UTC())
	_, _ = s.db.ExecContext(ctx, `DELETE FROM auth_sessions WHERE expires_at <= ?`, now)

	rows, err := s.db.QueryContext(ctx, `
SELECT token_hash, user_email, user_name, provider, role,
       created_ip, user_agent, created_at, last_seen_at, expires_at
FROM auth_sessions
ORDER BY last_seen_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("list auth_sessions: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]AuthSession, 0)
	for rows.Next() {
		var (
			sess      AuthSession
			createdAt string
			lastSeen  string
			expiresAt string
		)
		if err := rows.Scan(
			&sess.TokenHash, &sess.UserEmail, &sess.UserName, &sess.Provider,
			&sess.Role, &sess.CreatedIP, &sess.UserAgent,
			&createdAt, &lastSeen, &expiresAt,
		); err != nil {
			return nil, fmt.Errorf("scan auth_sessions: %w", err)
		}
		sess.ID = shortSessionID(sess.TokenHash)
		sess.CreatedAt = parseTime(createdAt)
		sess.LastSeenAt = parseTime(lastSeen)
		sess.ExpiresAt = parseTime(expiresAt)
		sess.Current = currentTokenHash != "" && sess.TokenHash == currentTokenHash
		out = append(out, sess)
	}
	return out, rows.Err()
}

// DeleteSessionByHash revokes a single session by its SHA-256 token hash.
func (s *Store) DeleteSessionByHash(ctx context.Context, tokenHash string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM auth_sessions WHERE token_hash = ?`, tokenHash)
	if err != nil {
		return fmt.Errorf("delete auth_session: %w", err)
	}
	return nil
}

// DeleteSessionByID revokes a single session matching its short display ID prefix.
func (s *Store) DeleteSessionByID(ctx context.Context, shortID string) error {
	shortID = strings.TrimSpace(shortID)
	if len(shortID) < 8 {
		return ErrNotFound
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM auth_sessions WHERE token_hash LIKE ?`, shortID+"%")
	if err != nil {
		return fmt.Errorf("delete auth_session by id: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteAllSessions revokes all active server-side sessions immediately ("Sign Out All Sessions").
func (s *Store) DeleteAllSessions(ctx context.Context) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM auth_sessions`)
	if err != nil {
		return 0, fmt.Errorf("delete all auth_sessions: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// DeleteBreakGlassSessions revokes all local break-glass admin sessions (e.g. on server startup/reboot)
// while preserving OIDC/GitHub SSO sessions.
func (s *Store) DeleteBreakGlassSessions(ctx context.Context) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM auth_sessions WHERE provider IN ('breakglass', 'local')`)
	if err != nil {
		return 0, fmt.Errorf("delete breakglass auth_sessions: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// RecordAuditEvent appends an authentication or deployment audit log row.
func (s *Store) RecordAuditEvent(ctx context.Context, eventType, clientIP, zone, actor, details string) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO auth_audit_log (id, ts, event_type, client_ip, zone, actor, details)
VALUES (?, ?, ?, ?, ?, ?, ?)`,
		newID("audit"), formatTime(time.Now().UTC()), eventType, clientIP, zone, actor, details,
	)
	if err != nil {
		return fmt.Errorf("insert auth_audit_log: %w", err)
	}
	return nil
}

// ListAuditEvents returns the most recent authentication and reverse proxy audit entries.
func (s *Store) ListAuditEvents(ctx context.Context, limit int) ([]AuthAuditEntry, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, ts, event_type, client_ip, zone, actor, details
FROM auth_audit_log
ORDER BY ts DESC
LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("list auth_audit_log: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]AuthAuditEntry, 0)
	for rows.Next() {
		var (
			e  AuthAuditEntry
			ts string
		)
		if err := rows.Scan(&e.ID, &ts, &e.EventType, &e.ClientIP, &e.Zone, &e.Actor, &e.Details); err != nil {
			return nil, fmt.Errorf("scan auth_audit_log: %w", err)
		}
		e.TS = parseTime(ts)
		out = append(out, e)
	}
	return out, rows.Err()
}

func shortSessionID(tokenHash string) string {
	if len(tokenHash) >= 12 {
		return tokenHash[:12]
	}
	return tokenHash
}
