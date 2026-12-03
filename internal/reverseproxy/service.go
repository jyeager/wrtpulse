package reverseproxy

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jyeager/wrtpulse/internal/collector"
	"github.com/jyeager/wrtpulse/internal/store"
)

// PreflightResult summarizes read-only SSH checks on the target OpenWRT gateway node.
type PreflightResult struct {
	NodeID                string   `json:"node_id"`
	NodeName              string   `json:"node_name"`
	NodeHost              string   `json:"node_host"`
	PackageManager        string   `json:"package_manager"` // "apk" or "opkg"
	OverlayFreeKB         int64    `json:"overlay_free_kb"`
	OverlaySufficient     bool     `json:"overlay_sufficient"`
	NginxSSLInstalled     bool     `json:"nginx_ssl_installed"`
	ACMEInstalled         bool     `json:"acme_installed"`
	ACMEDNSAPIInstalled   bool     `json:"acme_dnsapi_installed"`
	DDNSInstalled         bool     `json:"ddns_installed"`
	ExistingDDNSServices  []string `json:"existing_ddns_services"`
	UHTTPDListening       bool     `json:"uhttpd_listening"`
	ExternalPortInUse     bool     `json:"external_port_in_use"`
	Ready                 bool     `json:"ready"`
	Warnings              []string `json:"warnings"`
}

// VerifyResult reports live DNS, HTTPS health, and TLS certificate checks.
type VerifyResult struct {
	ExternalURL      string     `json:"external_url"`
	DNSResolvedIPs   []string   `json:"dns_resolved_ips"`
	DNSOK            bool       `json:"dns_ok"`
	HealthOK         bool       `json:"health_ok"`
	HealthStatusCode int        `json:"health_status_code,omitempty"`
	CertSubject      string     `json:"cert_subject,omitempty"`
	CertIssuer       string     `json:"cert_issuer,omitempty"`
	CertExpiresAt    *time.Time `json:"cert_expires_at,omitempty"`
	CertDaysLeft     int        `json:"cert_days_left,omitempty"`
	CheckedAt        time.Time  `json:"checked_at"`
	Error            string     `json:"error,omitempty"`
}

// Service coordinates OpenWRT reverse proxy pre-flight, preview, SSH deploy, teardown, and verification.
type Service struct {
	store *store.Store
	ssh   *collector.SSHAdapter
}

// NewService constructs a reverse proxy Service.
func NewService(s *store.Store) *Service {
	sshAdapter := collector.NewSSHAdapter()
	sshAdapter.CmdTimeout = 150 * time.Second // allow opkg/apk install & ACME DNS-01 propagation
	return &Service{
		store: s,
		ssh:   sshAdapter,
	}
}

// Preflight runs strictly read-only SSH probes against the selected OpenWRT gateway node.
func (svc *Service) Preflight(ctx context.Context, nodeID string, externalPort int) (PreflightResult, error) {
	if externalPort == 0 {
		externalPort = 8443
	}
	if externalPort == 80 || externalPort == 443 {
		return PreflightResult{}, errors.New("ports 80 and 443 are blocked for reverse proxy")
	}
	node, creds, err := svc.loadSSHNode(ctx, nodeID)
	if err != nil {
		return PreflightResult{}, err
	}

	probeScript := fmt.Sprintf(`
if command -v apk >/dev/null 2>&1; then echo "PKG=apk"; else echo "PKG=opkg"; fi
df -k /overlay 2>/dev/null | awk 'NR==2 {print "OVERLAY_KB=" $4}'
if command -v nginx >/dev/null 2>&1; then echo "NGINX=1"; else echo "NGINX=0"; fi
if [ -f /etc/config/acme ] || [ -x /etc/init.d/acme ]; then echo "ACME=1"; else echo "ACME=0"; fi
if [ -d /usr/lib/acme/dnsapi ] || [ -d /usr/share/acme.sh/dnsapi ]; then echo "ACME_DNS=1"; else echo "ACME_DNS=0"; fi
if [ -f /etc/config/ddns ] || [ -x /etc/init.d/ddns ]; then echo "DDNS=1"; else echo "DDNS=0"; fi
if [ -f /etc/config/ddns ]; then uci show ddns 2>/dev/null | awk -F'[.=]' '$3=="service" {print "DDNS_SVC=" $2}'; fi
if netstat -tln 2>/dev/null | grep -Eq ':(80|443) ' || ss -tln 2>/dev/null | grep -Eq ':(80|443) '; then echo "UHTTPD=1"; else echo "UHTTPD=0"; fi
if netstat -tln 2>/dev/null | grep -Eq ':%d ' || ss -tln 2>/dev/null | grep -Eq ':%d '; then echo "PORT_USED=1"; else echo "PORT_USED=0"; fi
`, externalPort, externalPort)

	out, err := svc.ssh.RunCommand(ctx, node, creds, probeScript)
	if err != nil {
		return PreflightResult{}, fmt.Errorf("SSH preflight on %s: %w", node.DisplayName, err)
	}

	res := PreflightResult{
		NodeID:               node.ID,
		NodeName:             node.DisplayName,
		NodeHost:             node.Host,
		PackageManager:       "opkg",
		ExistingDDNSServices: []string{},
		Warnings:             []string{},
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "PKG="):
			res.PackageManager = strings.TrimPrefix(line, "PKG=")
		case strings.HasPrefix(line, "OVERLAY_KB="):
			if v, pErr := strconv.ParseInt(strings.TrimPrefix(line, "OVERLAY_KB="), 10, 64); pErr == nil {
				res.OverlayFreeKB = v
			}
		case line == "NGINX=1":
			res.NginxSSLInstalled = true
		case line == "ACME=1":
			res.ACMEInstalled = true
		case line == "ACME_DNS=1":
			res.ACMEDNSAPIInstalled = true
		case line == "DDNS=1":
			res.DDNSInstalled = true
		case strings.HasPrefix(line, "DDNS_SVC="):
			sName := strings.TrimPrefix(line, "DDNS_SVC=")
			if sName != "" {
				res.ExistingDDNSServices = append(res.ExistingDDNSServices, sName)
			}
		case line == "UHTTPD=1":
			res.UHTTPDListening = true
		case line == "PORT_USED=1":
			res.ExternalPortInUse = true
		}
	}

	res.OverlaySufficient = res.OverlayFreeKB == 0 || res.OverlayFreeKB >= 4096
	if res.OverlayFreeKB > 0 && res.OverlayFreeKB < 4096 {
		res.Warnings = append(res.Warnings, fmt.Sprintf("Low flash space on /overlay (%d KB free; recommend >= 4096 KB for nginx-ssl + acme).", res.OverlayFreeKB))
	}
	if res.ExternalPortInUse {
		res.Warnings = append(res.Warnings, fmt.Sprintf("TCP port %d is already listening on %s (may be an existing wrtpulse Nginx config or another service).", externalPort, node.DisplayName))
	}
	res.Ready = res.OverlaySufficient
	return res, nil
}

// Preview validates the saved config and returns the masked preview/manual-export bundle.
func (svc *Service) Preview(ctx context.Context) (PreviewBundle, error) {
	cfg, err := svc.store.GetReverseProxyConfig(ctx)
	if err != nil {
		return PreviewBundle{}, err
	}
	return RenderPreview(cfg, true)
}

// DeployStepEvent reports the live status of a single logical deployment increment.
type DeployStepEvent struct {
	StepID     string `json:"step_id"`
	Title      string `json:"title"`
	StepIndex  int    `json:"step_index"`
	TotalSteps int    `json:"total_steps"`
	Status     string `json:"status"` // "pending", "running", "done", "failed"
	Output     string `json:"output,omitempty"`
	Error      string `json:"error,omitempty"`
	DurationMS int64  `json:"duration_ms,omitempty"`
}

// DeployResult summarizes all logical increments of a deployment run.
type DeployResult struct {
	Status     string            `json:"status"` // "deployed" or "failed"
	FailedStep string            `json:"failed_step,omitempty"`
	Error      string            `json:"error,omitempty"`
	Steps      []DeployStepEvent `json:"steps"`
	Output     string            `json:"output,omitempty"`
}

// Deploy executes the confirmed SSH deployment on the selected OpenWRT gateway node.
func (svc *Service) Deploy(ctx context.Context, confirm bool, actor, clientIP, zone string) (string, error) {
	res, err := svc.DeployWithProgress(ctx, confirm, actor, clientIP, zone, nil)
	return res.Output, err
}

// DeployWithProgress executes the confirmed SSH deployment in logical increments,
// invoking onEvent as each increment transitions between pending, running, done, and failed.
func (svc *Service) DeployWithProgress(ctx context.Context, confirm bool, actor, clientIP, zone string, onEvent func(DeployStepEvent)) (DeployResult, error) {
	if !confirm {
		return DeployResult{}, errors.New("explicit user confirmation (confirm: true) is required before mutating OpenWRT router configuration")
	}
	cfg, err := svc.store.GetReverseProxyConfig(ctx)
	if err != nil {
		return DeployResult{}, err
	}
	if err := ValidateConfig(cfg); err != nil {
		return DeployResult{}, err
	}
	if cfg.TLSMode == "custom_pem" && (cfg.CustomCertPEM == "" || cfg.CustomKeyPEM == "") {
		return DeployResult{}, errors.New("custom_pem mode requires both certificate and private key PEM")
	}

	node, creds, err := svc.loadSSHNode(ctx, cfg.NodeID)
	if err != nil {
		return DeployResult{}, err
	}

	sshSteps, err := BuildDeploySteps(cfg)
	if err != nil {
		return DeployResult{}, err
	}

	// Append the final local step (registering the gateway LAN IP in trusted_proxies).
	totalSteps := len(sshSteps) + 1
	events := make([]DeployStepEvent, totalSteps)
	for i, st := range sshSteps {
		events[i] = DeployStepEvent{
			StepID:     st.ID,
			Title:      st.Title,
			StepIndex:  i + 1,
			TotalSteps: totalSteps,
			Status:     "pending",
		}
	}
	events[totalSteps-1] = DeployStepEvent{
		StepID:     "trusted_proxy",
		Title:      fmt.Sprintf("Register gateway %s in wrtpulse Trusted Proxies", node.Host),
		StepIndex:  totalSteps,
		TotalSteps: totalSteps,
		Status:     "pending",
	}

	emit := func(ev DeployStepEvent) {
		if onEvent != nil {
			onEvent(ev)
		}
	}
	for _, ev := range events {
		emit(ev)
	}

	var combinedOut strings.Builder
	for i, st := range sshSteps {
		events[i].Status = "running"
		emit(events[i])

		start := time.Now()
		out, runErr := svc.ssh.RunCommand(ctx, node, creds, st.Script)
		events[i].DurationMS = time.Since(start).Milliseconds()
		trimmedOut := strings.TrimSpace(out)
		events[i].Output = trimmedOut
		if trimmedOut != "" {
			fmt.Fprintf(&combinedOut, "=== Step %d/%d: %s ===\n%s\n\n", i+1, totalSteps, st.Title, trimmedOut)
		}

		if runErr != nil {
			events[i].Status = "failed"
			events[i].Error = runErr.Error()
			emit(events[i])

			now := time.Now().UTC()
			errMsg := fmt.Sprintf("failed on step %d/%d (%s): %v", i+1, totalSteps, st.Title, runErr)
			_ = svc.store.UpdateReverseProxyStatus(ctx, "error", errMsg, nil, &now, nil)
			_ = svc.store.RecordAuditEvent(ctx, "reverse_proxy_deploy_failed", clientIP, zone, actor, fmt.Sprintf("node=%s step=%s err=%v", node.DisplayName, st.ID, runErr))
			res := DeployResult{
				Status:     "failed",
				FailedStep: st.Title,
				Error:      errMsg,
				Steps:      events,
				Output:     combinedOut.String(),
			}
			return res, errors.New(errMsg)
		}

		events[i].Status = "done"
		emit(events[i])
	}

	// Final local increment: register gateway LAN IP in trusted_proxies & set external_url if blank.
	lastIdx := totalSteps - 1
	events[lastIdx].Status = "running"
	emit(events[lastIdx])
	start := time.Now()
	extURL := fmt.Sprintf("https://%s:%d", strings.TrimSpace(cfg.DNSHostname), cfg.ExternalPort)
	_ = svc.store.AddTrustedProxy(ctx, node.Host)
	if authCfg, aErr := svc.store.GetAuthSettings(ctx); aErr == nil && strings.TrimSpace(authCfg.ExternalURL) == "" {
		authCfg.ExternalURL = extURL
		_ = svc.store.SaveAuthSettings(ctx, authCfg)
	}
	events[lastIdx].DurationMS = time.Since(start).Milliseconds()
	events[lastIdx].Status = "done"
	events[lastIdx].Output = fmt.Sprintf("Trusted proxy %s registered; external URL %s", node.Host, extURL)
	emit(events[lastIdx])

	now := time.Now().UTC()
	_ = svc.store.UpdateReverseProxyStatus(ctx, "deployed", "", &now, nil, nil)
	_ = svc.store.RecordAuditEvent(ctx, "reverse_proxy_deployed", clientIP, zone, actor, fmt.Sprintf("node=%s url=%s", node.DisplayName, extURL))

	return DeployResult{
		Status: "deployed",
		Steps:  events,
		Output: combinedOut.String(),
	}, nil
}

// Remove cleanly tears down wrtpulse's Nginx site, WAN firewall rule, ACME section, and optional DDNS section.
func (svc *Service) Remove(ctx context.Context, confirm, removeDDNS bool, actor, clientIP, zone string) (string, error) {
	if !confirm {
		return "", errors.New("explicit user confirmation (confirm: true) is required before removing reverse proxy")
	}
	cfg, err := svc.store.GetReverseProxyConfig(ctx)
	if err != nil {
		return "", err
	}
	node, creds, err := svc.loadSSHNode(ctx, cfg.NodeID)
	if err != nil {
		return "", err
	}

	script := buildUninstallScript(cfg, removeDDNS)
	out, runErr := svc.ssh.RunCommand(ctx, node, creds, script)
	now := time.Now().UTC()
	if runErr != nil {
		_ = svc.store.UpdateReverseProxyStatus(ctx, "error", runErr.Error(), nil, &now, nil)
		_ = svc.store.RecordAuditEvent(ctx, "reverse_proxy_remove_failed", clientIP, zone, actor, fmt.Sprintf("node=%s err=%v", node.DisplayName, runErr))
		return out, fmt.Errorf("remove reverse proxy on %s: %w", node.DisplayName, runErr)
	}

	_ = svc.store.UpdateReverseProxyStatus(ctx, "removed", "", nil, &now, nil)
	_ = svc.store.RecordAuditEvent(ctx, "reverse_proxy_removed", clientIP, zone, actor, fmt.Sprintf("node=%s remove_ddns=%v", node.DisplayName, removeDDNS))
	return out, nil
}

// Verify checks DNS resolution, HTTPS /api/v1/health reachability, and peer TLS certificate expiry.
func (svc *Service) Verify(ctx context.Context) (VerifyResult, error) {
	cfg, err := svc.store.GetReverseProxyConfig(ctx)
	if err != nil {
		return VerifyResult{}, err
	}
	if err := ValidateConfig(cfg); err != nil {
		return VerifyResult{}, err
	}

	now := time.Now().UTC()
	host := strings.TrimSpace(cfg.DNSHostname)
	extURL := fmt.Sprintf("https://%s:%d", host, cfg.ExternalPort)
	res := VerifyResult{
		ExternalURL:    extURL,
		DNSResolvedIPs: []string{},
		CheckedAt:      now,
	}

	// 1. DNS lookup.
	lookupCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ips, dnsErr := net.DefaultResolver.LookupIPAddr(lookupCtx, host)
	if dnsErr != nil {
		res.Error = fmt.Sprintf("DNS resolution failed for %s: %v", host, dnsErr)
		_ = svc.store.UpdateReverseProxyStatus(ctx, "", res.Error, nil, &now, nil)
		return res, nil
	}
	for _, ip := range ips {
		res.DNSResolvedIPs = append(res.DNSResolvedIPs, ip.IP.String())
	}
	res.DNSOK = len(res.DNSResolvedIPs) > 0

	// 2. HTTPS health probe & TLS cert inspection.
	client := &http.Client{
		Timeout: 8 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				ServerName:         host,
				InsecureSkipVerify: cfg.ACMEStaging, // allow inspecting staging cert when staging is enabled
			},
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, extURL+"/api/v1/health", nil)
	if err != nil {
		res.Error = err.Error()
		_ = svc.store.UpdateReverseProxyStatus(ctx, "", res.Error, nil, &now, nil)
		return res, nil
	}
	resp, httpErr := client.Do(req)
	if httpErr != nil {
		res.Error = fmt.Sprintf("HTTPS health check failed: %v", httpErr)
		_ = svc.store.UpdateReverseProxyStatus(ctx, "", res.Error, nil, &now, nil)
		return res, nil
	}
	defer func() { _ = resp.Body.Close() }()
	res.HealthStatusCode = resp.StatusCode

	if resp.TLS != nil && len(resp.TLS.PeerCertificates) > 0 {
		leaf := resp.TLS.PeerCertificates[0]
		exp := leaf.NotAfter.UTC()
		res.CertSubject = leaf.Subject.CommonName
		res.CertIssuer = leaf.Issuer.CommonName
		res.CertExpiresAt = &exp
		res.CertDaysLeft = int(time.Until(exp).Hours() / 24)
	}

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	var healthBody struct {
		Status string `json:"status"`
	}
	if resp.StatusCode == http.StatusOK && json.Unmarshal(body, &healthBody) == nil && healthBody.Status == "ok" {
		res.HealthOK = true
	} else {
		res.Error = fmt.Sprintf("unexpected health response (HTTP %d)", resp.StatusCode)
	}

	_ = svc.store.UpdateReverseProxyStatus(ctx, "", res.Error, nil, &now, res.CertExpiresAt)
	return res, nil
}

func (svc *Service) loadSSHNode(ctx context.Context, nodeID string) (store.Node, store.NodeCredentials, error) {
	if strings.TrimSpace(nodeID) == "" {
		return store.Node{}, store.NodeCredentials{}, errors.New("select a gateway OpenWRT node first")
	}
	node, err := svc.store.GetNode(ctx, nodeID)
	if err != nil {
		return store.Node{}, store.NodeCredentials{}, fmt.Errorf("load node %s: %w", nodeID, err)
	}
	if node.Transport != "ssh" {
		return store.Node{}, store.NodeCredentials{}, fmt.Errorf("node %q uses transport %q; SSH is required for reverse proxy deployment", node.DisplayName, node.Transport)
	}
	creds, err := svc.store.GetNodeCredentials(ctx, nodeID)
	if err != nil {
		return store.Node{}, store.NodeCredentials{}, fmt.Errorf("load credentials for %s: %w", node.DisplayName, err)
	}
	return node, creds, nil
}
