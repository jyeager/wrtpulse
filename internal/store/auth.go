package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// GetAuthSettings returns the persisted auth settings or safe defaults on first boot.
func (s *Store) GetAuthSettings(ctx context.Context) (AuthSettings, error) {
	var (
		cfg              AuthSettings
		authConfigured   int
		trustedJSON      string
		internalJSON     string
		untrustedVLANs   string
		updatedAt        string
	)
	err := s.db.QueryRowContext(ctx, `
SELECT auth_configured, trusted_proxies_json, internal_cidrs_json,
       untrusted_vlan_ids_json, external_url, session_idle_sec, session_max_sec, updated_at
FROM auth_settings WHERE id = 1`).Scan(
		&authConfigured, &trustedJSON, &internalJSON,
		&untrustedVLANs, &cfg.ExternalURL, &cfg.SessionIdleSec,
		&cfg.SessionMaxSec, &updatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return AuthSettings{
			AuthConfigured:   false,
			TrustedProxies:   []string{},
			InternalCIDRs:    []string{},
			UntrustedVLANIDs: []int{},
			SessionIdleSec:   604800,
			SessionMaxSec:    2592000,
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
	trustedJSON, _ := json.Marshal(cfg.TrustedProxies)
	internalJSON, _ := json.Marshal(cfg.InternalCIDRs)
	untrustedJSON, _ := json.Marshal(cfg.UntrustedVLANIDs)

	_, err := s.db.ExecContext(ctx, `
INSERT INTO auth_settings (
	id, auth_configured, trusted_proxies_json, internal_cidrs_json,
	untrusted_vlan_ids_json, external_url, session_idle_sec, session_max_sec, updated_at
) VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	auth_configured = excluded.auth_configured,
	trusted_proxies_json = excluded.trusted_proxies_json,
	internal_cidrs_json = excluded.internal_cidrs_json,
	untrusted_vlan_ids_json = excluded.untrusted_vlan_ids_json,
	external_url = excluded.external_url,
	session_idle_sec = excluded.session_idle_sec,
	session_max_sec = excluded.session_max_sec,
	updated_at = excluded.updated_at`,
		boolToInt(cfg.AuthConfigured), string(trustedJSON), string(internalJSON),
		string(untrustedJSON), cfg.ExternalURL, cfg.SessionIdleSec, cfg.SessionMaxSec,
		formatTime(time.Now().UTC()),
	)
	if err != nil {
		return fmt.Errorf("save auth_settings: %w", err)
	}
	return nil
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

// GetSession looks up a non-expired session by its SHA-256 token hash.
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
	sess.CreatedAt = parseTime(createdAt)
	sess.LastSeenAt = parseTime(lastSeen)
	sess.ExpiresAt = parseTime(expiresAt)
	if time.Now().UTC().After(sess.ExpiresAt) {
		_, _ = s.db.ExecContext(ctx, `DELETE FROM auth_sessions WHERE token_hash = ?`, tokenHash)
		return AuthSession{}, ErrNotFound
	}
	return sess, nil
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
