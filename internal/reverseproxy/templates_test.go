package reverseproxy

import (
	"strings"
	"testing"

	"github.com/jyeager/wrtpulse/internal/store"
)

func TestValidateConfigBlocksPorts80And443(t *testing.T) {
	base := store.ReverseProxyConfig{
		DNSHostname: "pulse.example.com",
		UpstreamURL: "http://192.0.2.10:8080",
		TLSMode:     "acme_dns",
	}

	for _, blocked := range []int{80, 443, 22, 0, 70000} {
		cfg := base
		cfg.ExternalPort = blocked
		if err := ValidateConfig(cfg); err == nil {
			t.Errorf("expected ValidateConfig to reject port %d", blocked)
		}
	}

	base.ExternalPort = 8443
	if err := ValidateConfig(base); err != nil {
		t.Fatalf("expected valid config on port 8443, got %v", err)
	}
}

func TestRenderNginxAndPreviewSecurityInvariants(t *testing.T) {
	cfg := store.ReverseProxyConfig{
		DNSHostname:     "pulse.example.com",
		ExternalPort:    8443,
		UpstreamURL:     "http://192.0.2.10:8080",
		TLSMode:         "acme_dns",
		ACMEStaging:     true,
		ACMEDNSProvider: "dns_cf",
		ACMEDNSEnv:      "CF_Token=super-secret-token",
		DDNSEnabled:     true,
		DDNSProvider:    "duckdns.org",
		DDNSServiceName: "wrtpulse_ddns",
		DDNSConfig:      `{"username":"myuser","password":"super-secret-ddns-token"}`,
	}

	masked, err := RenderPreview(cfg, true)
	if err != nil {
		t.Fatalf("RenderPreview(masked): %v", err)
	}

	// Nginx must listen on 8443 with modern http2 directive, support WebSockets, and overwrite X-Forwarded-For with $remote_addr.
	for _, want := range []string{
		"listen 8443 ssl;",
		"http2 on;",
		"proxy_set_header Upgrade $http_upgrade;",
		"proxy_set_header Connection $wrtpulse_connection_upgrade;",
		"proxy_set_header X-Forwarded-For $remote_addr;",
		"proxy_set_header X-Real-IP $remote_addr;",
	} {
		if !strings.Contains(masked.NginxConfig, want) {
			t.Errorf("Nginx config missing %q:\n%s", want, masked.NginxConfig)
		}
	}
	if strings.Contains(masked.NginxConfig, "$proxy_add_x_forwarded_for") {
		t.Error("Nginx config must overwrite X-Forwarded-For with $remote_addr, not append with $proxy_add_x_forwarded_for")
	}

	// Masked preview must never leak ACME or DDNS secrets.
	if strings.Contains(masked.InstallScript, "super-secret-token") || strings.Contains(masked.InstallScript, "super-secret-ddns-token") {
		t.Error("masked preview leaked secret credentials")
	}

	// Firewall rule opens only port 8443 and never executes any uhttpd command.
	fwJoined := strings.Join(masked.FirewallCommands, "\n")
	if !strings.Contains(fwJoined, "dest_port='8443'") {
		t.Errorf("firewall commands missing dest_port='8443': %s", fwJoined)
	}
	for _, line := range strings.Split(masked.InstallScript, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.Contains(trimmed, "uhttpd") {
			t.Errorf("install script must never touch uhttpd / LuCI, found line: %s", trimmed)
		}
	}

	// Unmasked script (used only for confirmed SSH deploy) includes credentials.
	unmasked, err := RenderPreview(cfg, false)
	if err != nil {
		t.Fatalf("RenderPreview(unmasked): %v", err)
	}
	if !strings.Contains(unmasked.InstallScript, "CF_Token=super-secret-token") {
		t.Error("unmasked install script missing ACME credential")
	}

	// BuildDeploySteps breaks deployment into logical increments in order.
	steps, err := BuildDeploySteps(cfg)
	if err != nil {
		t.Fatalf("BuildDeploySteps: %v", err)
	}
	wantIDs := []string{"packages", "ddns", "tls", "nginx_config", "firewall", "nginx_reload"}
	if len(steps) != len(wantIDs) {
		t.Fatalf("BuildDeploySteps len = %d, want %d", len(steps), len(wantIDs))
	}
	for i, want := range wantIDs {
		if steps[i].ID != want {
			t.Errorf("step[%d].ID = %q, want %q", i, steps[i].ID, want)
		}
	}
}
