package reverseproxy

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/jyeager/wrtpulse/internal/store"
)

var (
	hostnameRE    = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(\.[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)+$`)
	uciSectionRE  = regexp.MustCompile(`^[a-zA-Z0-9_]{1,40}$`)
	dnsProviderRE = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)
)

// DDNSConfigPayload represents the structured JSON stored in ReverseProxyConfig.DDNSConfig.
type DDNSConfigPayload struct {
	Username   string `json:"username,omitempty"`
	Password   string `json:"password,omitempty"`
	Domain     string `json:"domain,omitempty"`
	LookupHost string `json:"lookup_host,omitempty"`
	UpdateURL  string `json:"update_url,omitempty"`
}

// PreviewBundle contains the exact human-readable configs and POSIX sh scripts
// for manual export or user-confirmed SSH deployment.
type PreviewBundle struct {
	ExternalURL      string   `json:"external_url"`
	NginxConfig      string   `json:"nginx_config"`
	FirewallCommands []string `json:"firewall_commands"`
	ACMECommands     []string `json:"acme_commands,omitempty"`
	DDNSCommands     []string `json:"ddns_commands,omitempty"`
	InstallScript    string   `json:"install_script"`
	UninstallScript  string   `json:"uninstall_script"`
	Warnings         []string `json:"warnings,omitempty"`
}

// ValidateConfig enforces PRD 0005 safety guardrails, including the hard block on
// ports 80 and 443 so LuCI (uhttpd) remains internal-only and untouched.
func ValidateConfig(cfg store.ReverseProxyConfig) error {
	if cfg.ExternalPort == 80 || cfg.ExternalPort == 443 {
		return errors.New("ports 80 and 443 are reserved for internal LuCI (uhttpd) and are blocked; choose a non-standard port such as 8443")
	}
	if cfg.ExternalPort < 1024 || cfg.ExternalPort > 65535 {
		return errors.New("external_port must be between 1024 and 65535")
	}
	host := strings.TrimSpace(cfg.DNSHostname)
	if host == "" || !hostnameRE.MatchString(host) {
		return errors.New("dns_hostname must be a valid FQDN (e.g. pulse.example.com)")
	}
	up := strings.TrimSpace(cfg.UpstreamURL)
	u, err := url.Parse(up)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("upstream_url must be a valid http:// or https:// URL (e.g. http://192.168.1.50:8080)")
	}
	if cfg.TLSMode != "acme_dns" && cfg.TLSMode != "custom_pem" {
		return fmt.Errorf("invalid tls_mode %q (must be acme_dns or custom_pem)", cfg.TLSMode)
	}
	if cfg.TLSMode == "acme_dns" && cfg.ACMEDNSProvider != "" && !dnsProviderRE.MatchString(cfg.ACMEDNSProvider) {
		return errors.New("acme_dns_provider contains invalid characters (expected e.g. dns_cf, dns_duckdns)")
	}
	if cfg.DDNSEnabled {
		svc := strings.TrimSpace(cfg.DDNSServiceName)
		if svc == "" {
			svc = "wrtpulse_ddns"
		}
		if !uciSectionRE.MatchString(svc) {
			return errors.New("ddns_service_name must contain only letters, digits, and underscores")
		}
		if strings.TrimSpace(cfg.DDNSProvider) == "" {
			return errors.New("ddns_provider is required when DDNS is enabled")
		}
	}
	return nil
}

// RenderNginxConfig generates the hardened /etc/nginx/conf.d/wrtpulse.conf file.
// It uses authoritative X-Forwarded-For $remote_addr to prevent client spoofing
// and configures WebSocket upgrades with long timeouts.
func RenderNginxConfig(cfg store.ReverseProxyConfig) (string, error) {
	if err := ValidateConfig(cfg); err != nil {
		return "", err
	}
	host := strings.TrimSpace(cfg.DNSHostname)
	upstream := strings.TrimRight(strings.TrimSpace(cfg.UpstreamURL), "/")

	certPath := "/etc/nginx/ssl/wrtpulse.crt"
	keyPath := "/etc/nginx/ssl/wrtpulse.key"

	return fmt.Sprintf(`# Managed by wrtpulse (PRD 0005) — LuCI/uhttpd on ports 80/443 is untouched.
map $http_upgrade $wrtpulse_connection_upgrade {
    default upgrade;
    ''      close;
}

server {
    listen %d ssl;
    listen [::]:%d ssl;
    http2 on;
    server_name %s;

    ssl_certificate     %s;
    ssl_certificate_key %s;
    ssl_protocols       TLSv1.2 TLSv1.3;
    ssl_ciphers         HIGH:!aNULL:!MD5;
    ssl_prefer_server_ciphers on;
    ssl_session_cache   shared:WRTPULSE_SSL:10m;
    ssl_session_timeout 10m;

    add_header Strict-Transport-Security "max-age=31536000; includeSubDomains" always;
    add_header X-Content-Type-Options "nosniff" always;
    add_header X-Frame-Options "SAMEORIGIN" always;
    add_header Referrer-Policy "strict-origin-when-cross-origin" always;

    location / {
        proxy_pass %s;
        proxy_http_version 1.1;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection $wrtpulse_connection_upgrade;
        proxy_set_header Host $http_host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $remote_addr;
        proxy_set_header X-Forwarded-Proto https;
        proxy_set_header X-Forwarded-Host $http_host;
        proxy_read_timeout 3600s;
        proxy_send_timeout 3600s;
        proxy_buffering off;
    }
}
`, cfg.ExternalPort, cfg.ExternalPort, host, certPath, keyPath, upstream), nil
}

// RenderFirewallCommands returns the exact UCI commands to open ONLY the configured non-standard port.
func RenderFirewallCommands(cfg store.ReverseProxyConfig) []string {
	return []string{
		"uci -q delete firewall.wrtpulse_proxy_wan || true",
		"uci set firewall.wrtpulse_proxy_wan=rule",
		"uci set firewall.wrtpulse_proxy_wan.name='Allow-wrtpulse-HTTPS'",
		"uci set firewall.wrtpulse_proxy_wan.src='wan'",
		"uci set firewall.wrtpulse_proxy_wan.proto='tcp'",
		fmt.Sprintf("uci set firewall.wrtpulse_proxy_wan.dest_port='%d'", cfg.ExternalPort),
		"uci set firewall.wrtpulse_proxy_wan.target='ACCEPT'",
		"uci commit firewall",
		"/etc/init.d/firewall reload",
	}
}

// RenderACMECommands returns the OpenWRT UCI acme DNS-01 configuration commands.
// When maskSecrets is true, credential values are redacted for safe UI preview/export.
func RenderACMECommands(cfg store.ReverseProxyConfig, maskSecrets bool) []string {
	if cfg.TLSMode != "acme_dns" {
		return nil
	}
	staging := "0"
	if cfg.ACMEStaging {
		staging = "1"
	}
	provider := strings.TrimSpace(cfg.ACMEDNSProvider)
	if provider == "" {
		provider = "dns_cf"
	}
	host := strings.TrimSpace(cfg.DNSHostname)
	cmds := []string{
		"if [ -z \"$(uci -q get acme.@acme[0].account_email)\" ]; then uci set acme.@acme[0].account_email=" + shellQuote("admin@"+host) + "; fi",
		"uci -q delete acme.wrtpulse || true",
		"uci set acme.wrtpulse=cert",
		"uci set acme.wrtpulse.enabled='1'",
		fmt.Sprintf("uci set acme.wrtpulse.staging='%s'", staging),
		fmt.Sprintf("uci set acme.wrtpulse.use_staging='%s'", staging),
		"uci set acme.wrtpulse.key_type='ec256'",
		"uci set acme.wrtpulse.keylength='ec-256'",
		"uci set acme.wrtpulse.validation_method='dns'",
		fmt.Sprintf("uci set acme.wrtpulse.dns=%s", shellQuote(provider)),
		fmt.Sprintf("uci add_list acme.wrtpulse.domains=%s", shellQuote(host)),
		"uci set acme.wrtpulse.update_nginx='1'",
	}
	for _, line := range strings.Split(cfg.ACMEDNSEnv, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if maskSecrets {
			parts := strings.SplitN(line, "=", 2)
			if len(parts) == 2 {
				line = parts[0] + "=***REDACTED***"
			}
		}
		cmds = append(cmds, fmt.Sprintf("uci add_list acme.wrtpulse.credentials=%s", shellQuote(line)))
	}
	cmds = append(cmds,
		"uci commit acme",
		"/etc/init.d/acme enable || true",
	)
	return cmds
}

// RenderDDNSCommands returns the OpenWRT UCI ddns-scripts commands when DDNS is enabled.
func RenderDDNSCommands(cfg store.ReverseProxyConfig, maskSecrets bool) []string {
	if !cfg.DDNSEnabled {
		return nil
	}
	svc := strings.TrimSpace(cfg.DDNSServiceName)
	if svc == "" {
		svc = "wrtpulse_ddns"
	}
	var payload DDNSConfigPayload
	if strings.TrimSpace(cfg.DDNSConfig) != "" {
		_ = json.Unmarshal([]byte(cfg.DDNSConfig), &payload)
	}
	lookup := strings.TrimSpace(payload.LookupHost)
	if lookup == "" {
		lookup = strings.TrimSpace(cfg.DNSHostname)
	}
	domain := strings.TrimSpace(payload.Domain)
	if domain == "" {
		domain = strings.TrimSpace(cfg.DNSHostname)
	}
	passwordVal := payload.Password
	if maskSecrets && passwordVal != "" {
		passwordVal = "***REDACTED***"
	}

	cmds := []string{
		fmt.Sprintf("uci -q delete ddns.%s || true", svc),
		fmt.Sprintf("uci set ddns.%s=service", svc),
		fmt.Sprintf("uci set ddns.%s.enabled='1'", svc),
		fmt.Sprintf("uci set ddns.%s.use_ipv6='0'", svc),
		fmt.Sprintf("uci set ddns.%s.interface='wan'", svc),
		fmt.Sprintf("uci set ddns.%s.ip_source='network'", svc),
		fmt.Sprintf("uci set ddns.%s.ip_network='wan'", svc),
		fmt.Sprintf("uci set ddns.%s.lookup_host=%s", svc, shellQuote(lookup)),
		fmt.Sprintf("uci set ddns.%s.domain=%s", svc, shellQuote(domain)),
	}
	if strings.EqualFold(strings.TrimSpace(cfg.DDNSProvider), "custom") && strings.TrimSpace(payload.UpdateURL) != "" {
		u := payload.UpdateURL
		if maskSecrets {
			u = "***REDACTED_CUSTOM_UPDATE_URL***"
		}
		cmds = append(cmds, fmt.Sprintf("uci set ddns.%s.update_url=%s", svc, shellQuote(u)))
	} else {
		cmds = append(cmds, fmt.Sprintf("uci set ddns.%s.service_name=%s", svc, shellQuote(strings.TrimSpace(cfg.DDNSProvider))))
	}
	if payload.Username != "" {
		cmds = append(cmds, fmt.Sprintf("uci set ddns.%s.username=%s", svc, shellQuote(payload.Username)))
	}
	if passwordVal != "" {
		cmds = append(cmds, fmt.Sprintf("uci set ddns.%s.password=%s", svc, shellQuote(passwordVal)))
	}
	cmds = append(cmds,
		"uci commit ddns",
		"/etc/init.d/ddns enable",
		"/etc/init.d/ddns restart",
	)
	return cmds
}

// RenderPreview generates the complete preview/manual-export bundle.
func RenderPreview(cfg store.ReverseProxyConfig, maskSecrets bool) (PreviewBundle, error) {
	nginxConf, err := RenderNginxConfig(cfg)
	if err != nil {
		return PreviewBundle{}, err
	}
	fwCmds := RenderFirewallCommands(cfg)
	acmeCmds := RenderACMECommands(cfg, maskSecrets)
	ddnsCmds := RenderDDNSCommands(cfg, maskSecrets)

	var warnings []string
	if cfg.TLSMode == "acme_dns" && cfg.ACMEStaging {
		warnings = append(warnings, "Let's Encrypt Staging mode is enabled — browsers will show an untrusted staging certificate until you switch to production.")
	}
	if cfg.TLSMode == "acme_dns" && !cfg.HasACMEDNSEnv && cfg.ACMEDNSEnv == "" {
		warnings = append(warnings, "No ACME DNS-01 API credentials configured yet.")
	}
	if cfg.TLSMode == "custom_pem" && ((!cfg.HasCustomCert && cfg.CustomCertPEM == "") || (!cfg.HasCustomKey && cfg.CustomKeyPEM == "")) {
		warnings = append(warnings, "Custom PEM certificate and private key are required before deploying.")
	}

	installScript := buildInstallScript(cfg, nginxConf, fwCmds, acmeCmds, ddnsCmds, maskSecrets)
	uninstallScript := buildUninstallScript(cfg, cfg.DDNSEnabled)

	return PreviewBundle{
		ExternalURL:      fmt.Sprintf("https://%s:%d", strings.TrimSpace(cfg.DNSHostname), cfg.ExternalPort),
		NginxConfig:      nginxConf,
		FirewallCommands: fwCmds,
		ACMECommands:     acmeCmds,
		DDNSCommands:     ddnsCmds,
		InstallScript:    installScript,
		UninstallScript:  uninstallScript,
		Warnings:         warnings,
	}, nil
}

func buildInstallScript(cfg store.ReverseProxyConfig, nginxConf string, fwCmds, acmeCmds, ddnsCmds []string, maskSecrets bool) string {
	var b strings.Builder
	b.WriteString("#!/bin/sh\nset -eu\n\n")
	b.WriteString("# wrtpulse OpenWRT Reverse Proxy Setup (PRD 0005)\n")
	b.WriteString("# LuCI (uhttpd) on ports 80/443 is NOT modified.\n\n")

	// Package installation supporting both apk (OpenWRT 25.12+) and opkg (24.10 and earlier).
	pkgs := []string{"nginx-ssl"}
	if cfg.TLSMode == "acme_dns" {
		pkgs = append(pkgs, "acme", "acme-acmesh", "acme-acmesh-dnsapi")
	}
	if cfg.DDNSEnabled {
		pkgs = append(pkgs, "ddns-scripts")
	}
	pkgList := strings.Join(pkgs, " ")
	b.WriteString("if command -v apk >/dev/null 2>&1; then\n")
	b.WriteString("  apk update\n")
	b.WriteString("  apk add " + pkgList + "\n")
	b.WriteString("else\n")
	b.WriteString("  opkg update\n")
	b.WriteString("  opkg install " + pkgList + "\n")
	b.WriteString("fi\n\n")

	if cfg.TLSMode == "custom_pem" {
		cert := cfg.CustomCertPEM
		key := cfg.CustomKeyPEM
		if maskSecrets {
			cert = "# <CUSTOM_CERT_PEM>"
			key = "# <CUSTOM_KEY_PEM>"
		}
		b.WriteString("mkdir -p /etc/nginx/ssl\n")
		b.WriteString("cat <<'WRTPULSE_CERT_EOF' > /etc/nginx/ssl/wrtpulse.crt\n")
		b.WriteString(strings.TrimSpace(cert) + "\n")
		b.WriteString("WRTPULSE_CERT_EOF\n")
		b.WriteString("cat <<'WRTPULSE_KEY_EOF' > /etc/nginx/ssl/wrtpulse.key\n")
		b.WriteString(strings.TrimSpace(key) + "\n")
		b.WriteString("WRTPULSE_KEY_EOF\n")
		b.WriteString("chmod 600 /etc/nginx/ssl/wrtpulse.key\n\n")
	}

	if len(acmeCmds) > 0 {
		b.WriteString("# Configure Let's Encrypt ACME DNS-01 and issue/link cert\n")
		for _, c := range acmeCmds {
			b.WriteString(c + "\n")
		}
		b.WriteString(issueAndLinkACMECertScript(cfg, maskSecrets))
		b.WriteString("\n")
	}

	if len(ddnsCmds) > 0 {
		b.WriteString("# Configure OpenWRT DDNS\n")
		for _, c := range ddnsCmds {
			b.WriteString(c + "\n")
		}
		b.WriteString("\n")
	}

	b.WriteString("# Ensure OpenWRT /etc/nginx/nginx.conf exists and does not conflict with LuCI on 80/443\n")
	b.WriteString(ensureMainNginxConfScript())
	b.WriteString("\n")

	b.WriteString("# Write hardened Nginx site config\n")
	b.WriteString("mkdir -p /etc/nginx/conf.d\n")
	b.WriteString("cat <<'WRTPULSE_NGINX_EOF' > /etc/nginx/conf.d/wrtpulse.conf\n")
	b.WriteString(nginxConf)
	if !strings.HasSuffix(nginxConf, "\n") {
		b.WriteString("\n")
	}
	b.WriteString("WRTPULSE_NGINX_EOF\n\n")

	b.WriteString("# Open single non-standard WAN port in firewall\n")
	for _, c := range fwCmds {
		b.WriteString(c + "\n")
	}
	b.WriteString("\n")

	b.WriteString("# Validate and reload Nginx\n")
	b.WriteString("nginx -t -c /etc/nginx/nginx.conf\n")
	b.WriteString("/etc/init.d/nginx enable\n")
	b.WriteString("/etc/init.d/nginx restart\n")
	return b.String()
}

func ensureMainNginxConfScript() string {
	return `mkdir -p /etc/nginx/conf.d /var/log/nginx /var/lib/nginx
if [ ! -f /etc/nginx/nginx.conf ]; then
cat <<'WRTPULSE_MAIN_NGINX_EOF' > /etc/nginx/nginx.conf
# Minimal OpenWRT main nginx.conf created by wrtpulse (no port 80/443 listeners).
worker_processes auto;
pid /var/run/nginx.pid;
error_log /var/log/nginx/error.log warn;
error_log syslog:server=unix:/dev/log,tag=nginx warn;

events {
    worker_connections 512;
}

http {
    include /etc/nginx/mime.types;
    default_type application/octet-stream;
    access_log off;
    sendfile on;
    keepalive_timeout 65;
    include /etc/nginx/conf.d/*.conf;
}
WRTPULSE_MAIN_NGINX_EOF
fi
if uci -q get nginx.global.uci_enable >/dev/null 2>&1; then
    uci set nginx.global.uci_enable='false'
    uci commit nginx
fi
`
}

func buildUninstallScript(cfg store.ReverseProxyConfig, removeDDNS bool) string {
	var b strings.Builder
	b.WriteString("#!/bin/sh\nset -eu\n\n")
	b.WriteString("# wrtpulse OpenWRT Reverse Proxy Teardown (LuCI/uhttpd untouched)\n")
	b.WriteString("rm -f /etc/nginx/conf.d/wrtpulse.conf /etc/nginx/ssl/wrtpulse.crt /etc/nginx/ssl/wrtpulse.key\n")
	b.WriteString("uci -q delete firewall.wrtpulse_proxy_wan || true\n")
	b.WriteString("uci commit firewall\n")
	b.WriteString("/etc/init.d/firewall reload || true\n")
	b.WriteString("uci -q delete acme.wrtpulse || true\n")
	b.WriteString("uci commit acme || true\n")
	if removeDDNS {
		svc := strings.TrimSpace(cfg.DDNSServiceName)
		if svc == "" {
			svc = "wrtpulse_ddns"
		}
		if uciSectionRE.MatchString(svc) {
			b.WriteString(fmt.Sprintf("uci -q delete ddns.%s || true\n", svc))
			b.WriteString("uci commit ddns || true\n")
			b.WriteString("/etc/init.d/ddns restart || true\n")
		}
	}
	b.WriteString("if [ -x /etc/init.d/nginx ]; then nginx -t && /etc/init.d/nginx reload || true; fi\n")
	return b.String()
}

// DeployStep represents one logical increment of an OpenWRT reverse proxy deployment.
type DeployStep struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Script string `json:"-"`
}

// BuildDeploySteps breaks a reverse proxy deployment into discrete, ordered logical
// increments so progress can be streamed live and any failure pinpoints the exact stage.
func BuildDeploySteps(cfg store.ReverseProxyConfig) ([]DeployStep, error) {
	nginxConf, err := RenderNginxConfig(cfg)
	if err != nil {
		return nil, err
	}
	fwCmds := RenderFirewallCommands(cfg)
	acmeCmds := RenderACMECommands(cfg, false)
	ddnsCmds := RenderDDNSCommands(cfg, false)

	steps := make([]DeployStep, 0, 7)

	// 1. Packages
	pkgs := []string{"nginx-ssl"}
	if cfg.TLSMode == "acme_dns" {
		pkgs = append(pkgs, "acme", "acme-acmesh", "acme-acmesh-dnsapi")
	}
	if cfg.DDNSEnabled {
		pkgs = append(pkgs, "ddns-scripts")
	}
	pkgList := strings.Join(pkgs, " ")
	pkgScript := fmt.Sprintf("set -eu\nif command -v apk >/dev/null 2>&1; then\n  apk update\n  apk add %s\nelse\n  opkg update\n  opkg install %s\nfi\n", pkgList, pkgList)
	steps = append(steps, DeployStep{
		ID:     "packages",
		Title:  fmt.Sprintf("Install OpenWRT packages (%s)", pkgList),
		Script: pkgScript,
	})

	// 2. Optional DDNS
	if cfg.DDNSEnabled && len(ddnsCmds) > 0 {
		steps = append(steps, DeployStep{
			ID:     "ddns",
			Title:  fmt.Sprintf("Configure Dynamic DNS (%s)", cfg.DDNSProvider),
			Script: "set -eu\n" + strings.Join(ddnsCmds, "\n") + "\n",
		})
	}

	// 3. TLS Certificates (ACME DNS-01 or Custom PEM)
	if cfg.TLSMode == "custom_pem" {
		var b strings.Builder
		b.WriteString("set -eu\nmkdir -p /etc/nginx/ssl\n")
		b.WriteString("cat <<'WRTPULSE_CERT_EOF' > /etc/nginx/ssl/wrtpulse.crt\n")
		b.WriteString(strings.TrimSpace(cfg.CustomCertPEM) + "\n")
		b.WriteString("WRTPULSE_CERT_EOF\n")
		b.WriteString("cat <<'WRTPULSE_KEY_EOF' > /etc/nginx/ssl/wrtpulse.key\n")
		b.WriteString(strings.TrimSpace(cfg.CustomKeyPEM) + "\n")
		b.WriteString("WRTPULSE_KEY_EOF\n")
		b.WriteString("chmod 600 /etc/nginx/ssl/wrtpulse.key\n")
		steps = append(steps, DeployStep{
			ID:     "tls",
			Title:  "Install custom TLS certificate & private key",
			Script: b.String(),
		})
	} else if len(acmeCmds) > 0 {
		label := "Issue Let's Encrypt ACME DNS-01 certificate"
		if cfg.ACMEStaging {
			label += " (Staging)"
		}
		steps = append(steps, DeployStep{
			ID:     "tls",
			Title:  label,
			Script: "set -eu\n" + strings.Join(acmeCmds, "\n") + "\n" + issueAndLinkACMECertScript(cfg, false),
		})
	}

	// 4. Write Nginx main config (if missing on OpenWRT) & site config
	var ng strings.Builder
	ng.WriteString("set -eu\n")
	ng.WriteString(ensureMainNginxConfScript())
	ng.WriteString("cat <<'WRTPULSE_NGINX_EOF' > /etc/nginx/conf.d/wrtpulse.conf\n")
	ng.WriteString(nginxConf)
	if !strings.HasSuffix(nginxConf, "\n") {
		ng.WriteString("\n")
	}
	ng.WriteString("WRTPULSE_NGINX_EOF\n")
	steps = append(steps, DeployStep{
		ID:     "nginx_config",
		Title:  "Write hardened Nginx config (/etc/nginx/conf.d/wrtpulse.conf)",
		Script: ng.String(),
	})

	// 5. Open single WAN firewall port
	steps = append(steps, DeployStep{
		ID:     "firewall",
		Title:  fmt.Sprintf("Open WAN firewall TCP port %d (LuCI untouched)", cfg.ExternalPort),
		Script: "set -eu\n" + strings.Join(fwCmds, "\n") + "\n",
	})

	// 6. Validate and reload Nginx
	steps = append(steps, DeployStep{
		ID:     "nginx_reload",
		Title:  "Validate (nginx -t) & restart Nginx",
		Script: "set -eu\nnginx -t -c /etc/nginx/nginx.conf\n/etc/init.d/nginx enable\n/etc/init.d/nginx restart\n",
	})

	return steps, nil
}

func issueAndLinkACMECertScript(cfg store.ReverseProxyConfig, maskSecrets bool) string {
	host := strings.TrimSpace(cfg.DNSHostname)
	provider := strings.TrimSpace(cfg.ACMEDNSProvider)
	if provider == "" {
		provider = "dns_cf"
	}
	server := "letsencrypt"
	if cfg.ACMEStaging {
		server = "letsencrypt_test"
	}

	var envExports strings.Builder
	for _, line := range strings.Split(cfg.ACMEDNSEnv, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}
		key := strings.TrimSpace(parts[0])
		val := strings.TrimSpace(parts[1])
		if maskSecrets {
			val = "***REDACTED***"
		}
		fmt.Fprintf(&envExports, "export %s=%s\n", key, shellQuote(val))
	}

	return fmt.Sprintf(`mkdir -p /etc/nginx/ssl /etc/acme
HOST=%s
PROVIDER=%s
SERVER=%s
%s
ACME_SH=""
for p in /usr/lib/acme/client/acme.sh /usr/share/acme.sh/acme.sh /usr/bin/acme.sh; do
  if [ -x "$p" ]; then
    ACME_SH="$p"
    break
  fi
done
if [ -z "$ACME_SH" ]; then
  ACME_SH="$(command -v acme.sh 2>/dev/null || true)"
fi
if [ -z "$ACME_SH" ]; then
  echo "ERROR: acme.sh binary not found. Ensure acme-acmesh and acme-acmesh-dnsapi are installed." >&2
  ls -la /usr/lib/acme /usr/share/acme* 2>&1 >&2 || true
  exit 1
fi

set +e
ACME_OUT="$("$ACME_SH" --home /etc/acme --config-home /etc/acme --issue --dns "$PROVIDER" -d "$HOST" --keylength ec-256 --server "$SERVER" --dnssleep 25 2>&1)"
ACME_RC=$?
set -e
echo "$ACME_OUT"
# acme.sh returns 0 on issuance and 2 when a valid cert already exists (skip)
if [ "$ACME_RC" -ne 0 ] && [ "$ACME_RC" -ne 2 ]; then
  echo "ERROR: acme.sh exited with code $ACME_RC" >&2
  echo "$ACME_OUT" >&2
  exit 1
fi

CERT_SRC=""
KEY_SRC=""
if [ -s "/etc/acme/${HOST}_ecc/fullchain.cer" ] && [ -s "/etc/acme/${HOST}_ecc/${HOST}.key" ]; then
  CERT_SRC="/etc/acme/${HOST}_ecc/fullchain.cer"
  KEY_SRC="/etc/acme/${HOST}_ecc/${HOST}.key"
elif [ -s "/etc/acme/${HOST}/fullchain.cer" ] && [ -s "/etc/acme/${HOST}/${HOST}.key" ]; then
  CERT_SRC="/etc/acme/${HOST}/fullchain.cer"
  KEY_SRC="/etc/acme/${HOST}/${HOST}.key"
elif [ -s "/etc/ssl/acme/${HOST}.fullchain.crt" ] && [ -s "/etc/ssl/acme/${HOST}.key" ]; then
  CERT_SRC="/etc/ssl/acme/${HOST}.fullchain.crt"
  KEY_SRC="/etc/ssl/acme/${HOST}.key"
fi
if [ -z "$CERT_SRC" ] || [ -z "$KEY_SRC" ]; then
  echo "ERROR: acme.sh succeeded but certificate files were not found under /etc/acme." >&2
  ls -la /etc/acme "/etc/acme/${HOST}_ecc" 2>&1 >&2 || true
  exit 1
fi
ln -sf "$CERT_SRC" /etc/nginx/ssl/wrtpulse.crt
ln -sf "$KEY_SRC" /etc/nginx/ssl/wrtpulse.key
echo "Linked ACME certificate: $CERT_SRC"
`, shellQuote(host), shellQuote(provider), shellQuote(server), envExports.String())
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
