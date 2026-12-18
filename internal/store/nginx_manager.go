package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// NginxManagerSettings stores configuration for the LAN-only OpenWRT Nginx Manager
// and an optional link to a 3rd-party instance such as 0xJacky/nginx-ui.
type NginxManagerSettings struct {
	DefaultNodeID   string    `json:"default_node_id"`
	ExternalUIURL   string    `json:"external_ui_url"`
	ExternalUILabel string    `json:"external_ui_label"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// GetNginxManagerSettings loads saved Nginx Manager settings with safe defaults.
func (s *Store) GetNginxManagerSettings(ctx context.Context) (NginxManagerSettings, error) {
	var (
		cfg       NginxManagerSettings
		updatedAt string
	)
	err := s.db.QueryRowContext(ctx, `
SELECT default_node_id, external_ui_url, external_ui_label, updated_at
FROM nginx_manager_settings WHERE id = 1`).Scan(
		&cfg.DefaultNodeID, &cfg.ExternalUIURL, &cfg.ExternalUILabel, &updatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return NginxManagerSettings{
			ExternalUILabel: "Nginx UI",
		}, nil
	}
	if err != nil {
		return NginxManagerSettings{}, fmt.Errorf("get nginx_manager_settings: %w", err)
	}
	if strings.TrimSpace(cfg.ExternalUILabel) == "" {
		cfg.ExternalUILabel = "Nginx UI"
	}
	cfg.UpdatedAt = parseTime(updatedAt)
	return cfg, nil
}

// SaveNginxManagerSettings validates and persists Nginx Manager settings.
func (s *Store) SaveNginxManagerSettings(ctx context.Context, cfg NginxManagerSettings) (NginxManagerSettings, error) {
	cfg.DefaultNodeID = strings.TrimSpace(cfg.DefaultNodeID)
	cfg.ExternalUIURL = strings.TrimSpace(cfg.ExternalUIURL)
	if cfg.ExternalUIURL != "" {
		normURL, err := NormalizeManagementURL(cfg.ExternalUIURL)
		if err != nil {
			return NginxManagerSettings{}, fmt.Errorf("invalid external UI URL: %w", err)
		}
		cfg.ExternalUIURL = normURL
	}
	cfg.ExternalUILabel = strings.TrimSpace(cfg.ExternalUILabel)
	if cfg.ExternalUILabel == "" {
		cfg.ExternalUILabel = "Nginx UI"
	}
	now := time.Now().UTC()
	_, err := s.db.ExecContext(ctx, `
INSERT INTO nginx_manager_settings (id, default_node_id, external_ui_url, external_ui_label, updated_at)
VALUES (1, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	default_node_id = excluded.default_node_id,
	external_ui_url = excluded.external_ui_url,
	external_ui_label = excluded.external_ui_label,
	updated_at = excluded.updated_at`,
		cfg.DefaultNodeID, cfg.ExternalUIURL, cfg.ExternalUILabel, formatTime(now),
	)
	if err != nil {
		return NginxManagerSettings{}, fmt.Errorf("save nginx_manager_settings: %w", err)
	}
	cfg.UpdatedAt = now
	return cfg, nil
}
