package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// GetReverseProxyConfig returns the persisted OpenWRT reverse proxy configuration or defaults.
func (s *Store) GetReverseProxyConfig(ctx context.Context) (ReverseProxyConfig, error) {
	var (
		cfg              ReverseProxyConfig
		acmeStaging      int
		acmeEnvEnc       string
		customCertEnc    string
		customKeyEnc     string
		certExpiresAt    string
		ddnsEnabled      int
		ddnsConfigEnc    string
		lastDeployedAt   string
		lastCheckedAt    string
		updatedAt        string
	)
	err := s.db.QueryRowContext(ctx, `
SELECT node_id, dns_hostname, external_port, upstream_url, tls_mode,
       acme_staging, acme_dns_provider, acme_dns_env_enc,
       custom_cert_pem_enc, custom_key_pem_enc, tls_cert_expires_at,
       ddns_enabled, ddns_provider, ddns_service_name, ddns_config_enc,
       deploy_status, last_deployed_at, last_checked_at, last_error, updated_at
FROM reverse_proxy_config WHERE id = 1`).Scan(
		&cfg.NodeID, &cfg.DNSHostname, &cfg.ExternalPort, &cfg.UpstreamURL, &cfg.TLSMode,
		&acmeStaging, &cfg.ACMEDNSProvider, &acmeEnvEnc,
		&customCertEnc, &customKeyEnc, &certExpiresAt,
		&ddnsEnabled, &cfg.DDNSProvider, &cfg.DDNSServiceName, &ddnsConfigEnc,
		&cfg.DeployStatus, &lastDeployedAt, &lastCheckedAt, &cfg.LastError, &updatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return ReverseProxyConfig{
			ExternalPort:    8443,
			TLSMode:         "acme_dns",
			DDNSServiceName: "wrtpulse_ddns",
			DeployStatus:    "not_deployed",
		}, nil
	}
	if err != nil {
		return ReverseProxyConfig{}, fmt.Errorf("get reverse_proxy_config: %w", err)
	}

	cfg.ACMEStaging = acmeStaging != 0
	cfg.DDNSEnabled = ddnsEnabled != 0
	if cfg.ExternalPort == 0 {
		cfg.ExternalPort = 8443
	}
	if cfg.TLSMode == "" {
		cfg.TLSMode = "acme_dns"
	}
	if cfg.DDNSServiceName == "" {
		cfg.DDNSServiceName = "wrtpulse_ddns"
	}
	if cfg.DeployStatus == "" {
		cfg.DeployStatus = "not_deployed"
	}

	if acmeEnvEnc != "" {
		if plain, decErr := s.cipher.Decrypt(acmeEnvEnc); decErr == nil {
			cfg.ACMEDNSEnv = plain
			cfg.HasACMEDNSEnv = plain != ""
		}
	}
	if customCertEnc != "" {
		if plain, decErr := s.cipher.Decrypt(customCertEnc); decErr == nil {
			cfg.CustomCertPEM = plain
			cfg.HasCustomCert = plain != ""
		}
	}
	if customKeyEnc != "" {
		if plain, decErr := s.cipher.Decrypt(customKeyEnc); decErr == nil {
			cfg.CustomKeyPEM = plain
			cfg.HasCustomKey = plain != ""
		}
	}
	if ddnsConfigEnc != "" {
		if plain, decErr := s.cipher.Decrypt(ddnsConfigEnc); decErr == nil {
			cfg.DDNSConfig = plain
			cfg.HasDDNSConfig = plain != ""
		}
	}

	if certExpiresAt != "" {
		t := parseTime(certExpiresAt)
		if !t.IsZero() {
			cfg.TLSCertExpiresAt = &t
		}
	}
	if lastDeployedAt != "" {
		t := parseTime(lastDeployedAt)
		if !t.IsZero() {
			cfg.LastDeployedAt = &t
		}
	}
	if lastCheckedAt != "" {
		t := parseTime(lastCheckedAt)
		if !t.IsZero() {
			cfg.LastCheckedAt = &t
		}
	}
	cfg.UpdatedAt = parseTime(updatedAt)
	return cfg, nil
}

// SaveReverseProxyConfig encrypts sensitive secrets and persists the singleton reverse proxy config.
func (s *Store) SaveReverseProxyConfig(ctx context.Context, cfg ReverseProxyConfig) (ReverseProxyConfig, error) {
	if cfg.ExternalPort == 80 || cfg.ExternalPort == 443 {
		return ReverseProxyConfig{}, errors.New("ports 80 and 443 are reserved for internal LuCI (uhttpd) and are blocked")
	}
	if cfg.ExternalPort < 1024 || cfg.ExternalPort > 65535 {
		return ReverseProxyConfig{}, errors.New("external_port must be between 1024 and 65535")
	}
	if cfg.TLSMode == "" {
		cfg.TLSMode = "acme_dns"
	}
	if cfg.TLSMode != "acme_dns" && cfg.TLSMode != "custom_pem" {
		return ReverseProxyConfig{}, fmt.Errorf("invalid tls_mode %q", cfg.TLSMode)
	}
	if strings.TrimSpace(cfg.DDNSServiceName) == "" {
		cfg.DDNSServiceName = "wrtpulse_ddns"
	}
	if cfg.DeployStatus == "" {
		cfg.DeployStatus = "not_deployed"
	}

	var (
		acmeEnvEnc    string
		customCertEnc string
		customKeyEnc  string
		ddnsConfigEnc string
		err           error
	)
	if cfg.ACMEDNSEnv != "" {
		if acmeEnvEnc, err = s.cipher.Encrypt(cfg.ACMEDNSEnv); err != nil {
			return ReverseProxyConfig{}, fmt.Errorf("encrypt acme dns env: %w", err)
		}
	}
	if cfg.CustomCertPEM != "" {
		if customCertEnc, err = s.cipher.Encrypt(cfg.CustomCertPEM); err != nil {
			return ReverseProxyConfig{}, fmt.Errorf("encrypt custom cert pem: %w", err)
		}
	}
	if cfg.CustomKeyPEM != "" {
		if customKeyEnc, err = s.cipher.Encrypt(cfg.CustomKeyPEM); err != nil {
			return ReverseProxyConfig{}, fmt.Errorf("encrypt custom key pem: %w", err)
		}
	}
	if cfg.DDNSConfig != "" {
		if ddnsConfigEnc, err = s.cipher.Encrypt(cfg.DDNSConfig); err != nil {
			return ReverseProxyConfig{}, fmt.Errorf("encrypt ddns config: %w", err)
		}
	}

	var certExpStr, lastDepStr, lastChkStr string
	if cfg.TLSCertExpiresAt != nil && !cfg.TLSCertExpiresAt.IsZero() {
		certExpStr = formatTime(*cfg.TLSCertExpiresAt)
	}
	if cfg.LastDeployedAt != nil && !cfg.LastDeployedAt.IsZero() {
		lastDepStr = formatTime(*cfg.LastDeployedAt)
	}
	if cfg.LastCheckedAt != nil && !cfg.LastCheckedAt.IsZero() {
		lastChkStr = formatTime(*cfg.LastCheckedAt)
	}

	_, err = s.db.ExecContext(ctx, `
INSERT INTO reverse_proxy_config (
	id, node_id, dns_hostname, external_port, upstream_url, tls_mode,
	acme_staging, acme_dns_provider, acme_dns_env_enc,
	custom_cert_pem_enc, custom_key_pem_enc, tls_cert_expires_at,
	ddns_enabled, ddns_provider, ddns_service_name, ddns_config_enc,
	deploy_status, last_deployed_at, last_checked_at, last_error, updated_at
) VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	node_id = excluded.node_id,
	dns_hostname = excluded.dns_hostname,
	external_port = excluded.external_port,
	upstream_url = excluded.upstream_url,
	tls_mode = excluded.tls_mode,
	acme_staging = excluded.acme_staging,
	acme_dns_provider = excluded.acme_dns_provider,
	acme_dns_env_enc = excluded.acme_dns_env_enc,
	custom_cert_pem_enc = excluded.custom_cert_pem_enc,
	custom_key_pem_enc = excluded.custom_key_pem_enc,
	tls_cert_expires_at = excluded.tls_cert_expires_at,
	ddns_enabled = excluded.ddns_enabled,
	ddns_provider = excluded.ddns_provider,
	ddns_service_name = excluded.ddns_service_name,
	ddns_config_enc = excluded.ddns_config_enc,
	deploy_status = excluded.deploy_status,
	last_deployed_at = excluded.last_deployed_at,
	last_checked_at = excluded.last_checked_at,
	last_error = excluded.last_error,
	updated_at = excluded.updated_at`,
		strings.TrimSpace(cfg.NodeID), strings.TrimSpace(cfg.DNSHostname), cfg.ExternalPort,
		strings.TrimSpace(cfg.UpstreamURL), cfg.TLSMode,
		boolToInt(cfg.ACMEStaging), strings.TrimSpace(cfg.ACMEDNSProvider), acmeEnvEnc,
		customCertEnc, customKeyEnc, certExpStr,
		boolToInt(cfg.DDNSEnabled), strings.TrimSpace(cfg.DDNSProvider), strings.TrimSpace(cfg.DDNSServiceName), ddnsConfigEnc,
		cfg.DeployStatus, lastDepStr, lastChkStr, cfg.LastError, formatTime(time.Now().UTC()),
	)
	if err != nil {
		return ReverseProxyConfig{}, fmt.Errorf("save reverse_proxy_config: %w", err)
	}
	return s.GetReverseProxyConfig(ctx)
}

// UpdateReverseProxyStatus updates deployment/verification status and cert expiry without touching secrets.
func (s *Store) UpdateReverseProxyStatus(ctx context.Context, status, lastErr string, deployedAt, checkedAt, certExpiresAt *time.Time) error {
	cfg, err := s.GetReverseProxyConfig(ctx)
	if err != nil {
		return err
	}
	if status != "" {
		cfg.DeployStatus = status
	}
	cfg.LastError = lastErr
	if deployedAt != nil {
		cfg.LastDeployedAt = deployedAt
	}
	if checkedAt != nil {
		cfg.LastCheckedAt = checkedAt
	}
	if certExpiresAt != nil {
		cfg.TLSCertExpiresAt = certExpiresAt
	}
	_, err = s.SaveReverseProxyConfig(ctx, cfg)
	return err
}
