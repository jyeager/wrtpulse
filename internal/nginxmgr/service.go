package nginxmgr

import (
	"context"
	"encoding/base64"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/jyeager/wrtpulse/internal/collector"
	"github.com/jyeager/wrtpulse/internal/store"
)

var (
	reListen     = regexp.MustCompile(`(?m)^\s*listen\s+([^;#\n]+);`)
	reServerName = regexp.MustCompile(`(?m)^\s*server_name\s+([^;#\n]+);`)
	reProxyPass  = regexp.MustCompile(`(?m)^\s*proxy_pass\s+([^;#\n]+);`)
	reSSLCert    = regexp.MustCompile(`(?m)^\s*ssl_certificate\s+([^;#\n]+);`)
	reStreamBlk  = regexp.MustCompile(`(?m)^\s*stream\s*\{`)
	reSafeFile   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,120}\.conf(\.disabled)?$`)
)

// SiteSummary describes one config file inside /etc/nginx/conf.d/ or /etc/nginx/stream.d/ on an OpenWRT router.
type SiteSummary struct {
	Name        string   `json:"name"`
	Scope       string   `json:"scope"` // "conf.d" or "stream.d"
	Kind        string   `json:"kind"`  // "http" or "stream"
	Enabled     bool     `json:"enabled"`
	ServerNames []string `json:"server_names"`
	Listens     []string `json:"listens"`
	Upstreams   []string `json:"upstreams"`
	HasTLS      bool     `json:"has_tls"`
	SizeBytes   int      `json:"size_bytes"`
}

// NodeOption represents one SSH-capable OpenWRT node selectable in Nginx Manager.
type NodeOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Host string `json:"host"`
}

// StatusResponse is returned by GET /api/v1/nginx/status.
type StatusResponse struct {
	NodeID                string                     `json:"node_id"`
	NodeName              string                     `json:"node_name"`
	Nodes                 []NodeOption               `json:"nodes"`
	Installed             bool                       `json:"installed"`
	Running               bool                       `json:"running"`
	Version               string                     `json:"version,omitempty"`
	StreamModuleInstalled bool                       `json:"stream_module_installed"`
	StreamIncludeReady    bool                       `json:"stream_include_ready"`
	StreamSupported       bool                       `json:"stream_supported"`
	StreamPackageManager  string                     `json:"stream_package_manager,omitempty"`
	StreamDetail          string                     `json:"stream_detail,omitempty"`
	SyslogEnabled         bool                       `json:"syslog_enabled"`
	Sites                 []SiteSummary              `json:"sites"`
	ErrorLog              []string                   `json:"error_log"`
	Error                 string                     `json:"error,omitempty"`
	Settings              store.NginxManagerSettings `json:"settings"`
}

// ActionResult is returned by save/toggle/delete/test/reload operations.
type ActionResult struct {
	OK      bool   `json:"ok"`
	Output  string `json:"output"`
	Name    string `json:"name,omitempty"`
	Enabled *bool  `json:"enabled,omitempty"`
}

// Service manages OpenWRT nginx reverse proxy configs over SSH.
type Service struct {
	store *store.Store
	ssh   *collector.SSHAdapter
}

// NewService constructs the OpenWRT Nginx Manager service.
func NewService(s *store.Store) *Service {
	return &Service{
		store: s,
		ssh:   collector.NewSSHAdapter(),
	}
}

// ValidateSiteFilename strictly permits simple basenames ending in .conf or .conf.disabled.
func ValidateSiteFilename(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || strings.Contains(name, "..") || strings.ContainsAny(name, `/\`) {
		return "", fmt.Errorf("invalid config filename %q", name)
	}
	if filepath.Base(name) != name || !reSafeFile.MatchString(name) {
		return "", fmt.Errorf("filename must match *.conf or *.conf.disabled without special characters")
	}
	return name, nil
}

// ResolveSiteDir maps a scope string strictly to /etc/nginx/conf.d or /etc/nginx/stream.d.
func ResolveSiteDir(scope string) (string, string) {
	if strings.TrimSpace(strings.ToLower(scope)) == "stream.d" {
		return "stream.d", "/etc/nginx/stream.d"
	}
	return "conf.d", "/etc/nginx/conf.d"
}

// ParseSiteSummary extracts domain, listen ports, upstream proxy_pass targets, and TLS status.
func ParseSiteSummary(name, content string) SiteSummary {
	return parseSiteSummaryWithScope("conf.d", name, content)
}

func parseSiteSummaryWithScope(scope, name, content string) SiteSummary {
	normScope, _ := ResolveSiteDir(scope)
	s := SiteSummary{
		Name:        name,
		Scope:       normScope,
		Kind:        "http",
		Enabled:     strings.HasSuffix(name, ".conf"),
		ServerNames: []string{},
		Listens:     []string{},
		Upstreams:   []string{},
		SizeBytes:   len(content),
	}
	if normScope == "stream.d" || reStreamBlk.MatchString(content) || strings.Contains(strings.ToLower(content), " udp;") || strings.Contains(strings.ToLower(content), " udp ") {
		s.Kind = "stream"
	}
	seenSN := map[string]bool{}
	for _, m := range reServerName.FindAllStringSubmatch(content, -1) {
		for _, tok := range strings.Fields(m[1]) {
			if tok != "" && !seenSN[tok] {
				seenSN[tok] = true
				s.ServerNames = append(s.ServerNames, tok)
			}
		}
	}
	seenL := map[string]bool{}
	for _, m := range reListen.FindAllStringSubmatch(content, -1) {
		val := strings.TrimSpace(m[1])
		if val != "" && !seenL[val] {
			seenL[val] = true
			s.Listens = append(s.Listens, val)
		}
	}
	seenU := map[string]bool{}
	for _, m := range reProxyPass.FindAllStringSubmatch(content, -1) {
		val := strings.TrimSpace(m[1])
		if val != "" && !seenU[val] {
			seenU[val] = true
			s.Upstreams = append(s.Upstreams, val)
		}
	}
	s.HasTLS = reSSLCert.MatchString(content)
	return s
}

func (svc *Service) resolveNode(ctx context.Context, requestedID string) (store.Node, []NodeOption, store.NginxManagerSettings, error) {
	settings, _ := svc.store.GetNginxManagerSettings(ctx)
	env, err := svc.store.LoadEnvironment(ctx)
	if err != nil {
		return store.Node{}, nil, settings, err
	}

	var opts []NodeOption
	var sshNodes []store.Node
	for _, n := range env.Nodes {
		if n.Transport == "ssh" {
			sshNodes = append(sshNodes, n)
			opts = append(opts, NodeOption{ID: n.ID, Name: n.DisplayName, Host: n.Host})
		}
	}
	sort.Slice(opts, func(i, j int) bool {
		return strings.ToLower(opts[i].Name) < strings.ToLower(opts[j].Name)
	})
	if len(sshNodes) == 0 {
		return store.Node{}, opts, settings, fmt.Errorf("no SSH-connected OpenWRT nodes available")
	}

	targetID := strings.TrimSpace(requestedID)
	if targetID == "" {
		targetID = strings.TrimSpace(settings.DefaultNodeID)
	}
	if targetID == "" {
		// Prefer a saved reverse proxy node if configured, otherwise gateway role, otherwise first SSH node.
		if rp, rpErr := svc.store.GetReverseProxyConfig(ctx); rpErr == nil && rp.NodeID != "" {
			targetID = rp.NodeID
		}
	}
	for _, n := range sshNodes {
		if n.ID == targetID {
			return n, opts, settings, nil
		}
	}
	for _, n := range sshNodes {
		if strings.Contains(strings.ToLower(n.RoleOverride), "gateway") || strings.Contains(strings.ToLower(n.RoleOverride), "router") {
			return n, opts, settings, nil
		}
	}
	return sshNodes[0], opts, settings, nil
}

// GetStatus inspects nginx installation, running state, /etc/nginx/conf.d/* sites, and error.log tail.
func (svc *Service) GetStatus(ctx context.Context, nodeID string) StatusResponse {
	node, opts, settings, err := svc.resolveNode(ctx, nodeID)
	res := StatusResponse{
		Nodes:    opts,
		Sites:    []SiteSummary{},
		ErrorLog: []string{},
		Settings: settings,
	}
	if err != nil {
		res.Error = err.Error()
		return res
	}
	res.NodeID = node.ID
	res.NodeName = node.DisplayName

	creds, err := svc.store.GetNodeCredentials(ctx, node.ID)
	if err != nil {
		res.Error = err.Error()
		return res
	}

	script := `
if command -v nginx >/dev/null 2>&1; then
  echo "===INSTALLED===1"
  nginx -v 2>&1 | sed 's/^/===VER===/'
  if pidof nginx >/dev/null 2>&1; then
    echo "===RUNNING===1"
  else
    echo "===RUNNING===0"
  fi
  if command -v apk >/dev/null 2>&1; then
    echo "===PKGMGR===apk"
  elif command -v opkg >/dev/null 2>&1; then
    echo "===PKGMGR===opkg"
  else
    echo "===PKGMGR==="
  fi
  STREAM_MOD=0
  if nginx -V 2>&1 | grep -q -- "--with-stream"; then
    STREAM_MOD=1
  elif [ -f /usr/lib/nginx/modules/ngx_stream_module.so ]; then
    STREAM_MOD=1
  elif command -v opkg >/dev/null 2>&1 && opkg list-installed nginx-mod-stream 2>/dev/null | grep -q '^nginx-mod-stream'; then
    STREAM_MOD=1
  elif command -v apk >/dev/null 2>&1 && apk info -e nginx-mod-stream >/dev/null 2>&1; then
    STREAM_MOD=1
  fi
  echo "===STREAM_MOD===$STREAM_MOD"
  STREAM_INC=0
  for cf in /etc/nginx/nginx.conf /etc/nginx/uci.conf /etc/nginx/uci.conf.template; do
    if [ -f "$cf" ] && grep -q 'stream\.d' "$cf" 2>/dev/null; then
      STREAM_INC=1
      break
    fi
  done
  echo "===STREAM_INC===$STREAM_INC"
  SYSLOG_ON=0
  for cf in /etc/nginx/nginx.conf /etc/nginx/uci.conf /etc/nginx/uci.conf.template; do
    if [ -f "$cf" ] && grep -q 'error_log[[:space:]]\+syslog:' "$cf" 2>/dev/null; then
      SYSLOG_ON=1
      break
    fi
  done
  echo "===SYSLOG===$SYSLOG_ON"
  for f in /etc/nginx/conf.d/*.conf /etc/nginx/conf.d/*.conf.disabled; do
    [ -f "$f" ] || continue
    bn=$(basename "$f")
    echo "===FILE:conf.d:$bn==="
    cat "$f"
    echo ""
    echo "===ENDFILE==="
  done
  for f in /etc/nginx/stream.d/*.conf /etc/nginx/stream.d/*.conf.disabled; do
    [ -f "$f" ] || continue
    bn=$(basename "$f")
    echo "===FILE:stream.d:$bn==="
    cat "$f"
    echo ""
    echo "===ENDFILE==="
  done
  echo "===ERRLOG==="
  tail -n 60 /var/log/nginx/error.log 2>/dev/null || true
else
  echo "===INSTALLED===0"
fi
`
	runCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	raw, err := svc.ssh.RunCommand(runCtx, node, creds, script)
	cancel()
	if err != nil {
		res.Error = err.Error()
		return res
	}

	var (
		curScope string
		curFile  string
		curBuf   strings.Builder
		inErrLog bool
	)
	flushFile := func() {
		if curFile != "" {
			res.Sites = append(res.Sites, parseSiteSummaryWithScope(curScope, curFile, curBuf.String()))
			curScope = ""
			curFile = ""
			curBuf.Reset()
		}
	}

	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		switch {
		case line == "===INSTALLED===1":
			res.Installed = true
		case line == "===INSTALLED===0":
			res.Installed = false
		case strings.HasPrefix(line, "===VER==="):
			res.Version = strings.TrimSpace(strings.TrimPrefix(line, "===VER==="))
		case line == "===RUNNING===1":
			res.Running = true
		case line == "===RUNNING===0":
			res.Running = false
		case strings.HasPrefix(line, "===PKGMGR==="):
			res.StreamPackageManager = strings.TrimSpace(strings.TrimPrefix(line, "===PKGMGR==="))
		case line == "===STREAM_MOD===1":
			res.StreamModuleInstalled = true
		case line == "===STREAM_MOD===0":
			res.StreamModuleInstalled = false
		case line == "===STREAM_INC===1":
			res.StreamIncludeReady = true
		case line == "===STREAM_INC===0":
			res.StreamIncludeReady = false
		case line == "===SYSLOG===1":
			res.SyslogEnabled = true
		case line == "===SYSLOG===0":
			res.SyslogEnabled = false
		case strings.HasPrefix(line, "===FILE:") && strings.HasSuffix(line, "==="):
			flushFile()
			inErrLog = false
			meta := strings.TrimSuffix(strings.TrimPrefix(line, "===FILE:"), "===")
			if scopePart, filePart, ok := strings.Cut(meta, ":"); ok {
				curScope = scopePart
				curFile = filePart
			} else {
				curScope = "conf.d"
				curFile = meta
			}
		case line == "===ENDFILE===":
			flushFile()
		case line == "===ERRLOG===":
			flushFile()
			inErrLog = true
		default:
			if inErrLog {
				if strings.TrimSpace(line) != "" {
					res.ErrorLog = append(res.ErrorLog, line)
				}
			} else if curFile != "" {
				curBuf.WriteString(line)
				curBuf.WriteByte('\n')
			}
		}
	}
	flushFile()

	res.StreamSupported = res.StreamModuleInstalled && res.StreamIncludeReady
	switch {
	case !res.Installed:
		res.StreamDetail = "nginx is not installed on this router."
	case res.StreamSupported:
		res.StreamDetail = "nginx stream module and /etc/nginx/stream.d/*.conf include are ready."
	case !res.StreamModuleInstalled && !res.StreamIncludeReady:
		res.StreamDetail = "Missing nginx-mod-stream package and top-level stream.d include in nginx config."
	case !res.StreamModuleInstalled:
		res.StreamDetail = "Missing nginx-mod-stream package on this router."
	default:
		res.StreamDetail = "nginx-mod-stream is installed, but top-level stream { include /etc/nginx/stream.d/*.conf; } is not configured yet."
	}

	sort.Slice(res.Sites, func(i, j int) bool {
		if res.Sites[i].Enabled != res.Sites[j].Enabled {
			return res.Sites[i].Enabled
		}
		return strings.ToLower(res.Sites[i].Name) < strings.ToLower(res.Sites[j].Name)
	})
	return res
}

// GetSiteConfig reads the raw contents of one /etc/nginx/<scope>/<name> file.
func (svc *Service) GetSiteConfig(ctx context.Context, nodeID, scope, name string) (string, error) {
	safe, err := ValidateSiteFilename(name)
	if err != nil {
		return "", err
	}
	_, dir := ResolveSiteDir(scope)
	node, _, _, err := svc.resolveNode(ctx, nodeID)
	if err != nil {
		return "", err
	}
	creds, err := svc.store.GetNodeCredentials(ctx, node.ID)
	if err != nil {
		return "", err
	}
	runCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	raw, err := svc.ssh.RunCommand(runCtx, node, creds, fmt.Sprintf("cat %s/%s", dir, safe))
	cancel()
	if err != nil {
		return "", err
	}
	return raw, nil
}

// SaveSiteConfig writes a config file safely using a temporary backup, validates with `nginx -t`,
// automatically rolls back if validation fails, and reloads nginx on success.
func (svc *Service) SaveSiteConfig(ctx context.Context, nodeID, scope, name, content string) (ActionResult, error) {
	safe, err := ValidateSiteFilename(name)
	if err != nil {
		return ActionResult{}, err
	}
	_, dir := ResolveSiteDir(scope)
	node, _, _, err := svc.resolveNode(ctx, nodeID)
	if err != nil {
		return ActionResult{}, err
	}
	creds, err := svc.store.GetNodeCredentials(ctx, node.ID)
	if err != nil {
		return ActionResult{}, err
	}

	b64 := base64.StdEncoding.EncodeToString([]byte(content))
	script := fmt.Sprintf(`
mkdir -p %s
TARGET=%s/%s
BAK=/tmp/wrtpulse-nginx-bak-$$
HAD_OLD=0
if [ -f "$TARGET" ]; then
  cp "$TARGET" "$BAK"
  HAD_OLD=1
fi
echo '%s' | base64 -d > "$TARGET"
TEST_OUT=$(nginx -t 2>&1)
RC=$?
if [ "$RC" -ne 0 ]; then
  if [ "$HAD_OLD" -eq 1 ]; then
    mv "$BAK" "$TARGET"
  else
    rm -f "$TARGET"
  fi
  echo "RESULT:FAIL"
  echo "$TEST_OUT"
  exit 0
fi
rm -f "$BAK"
/etc/init.d/nginx reload >/dev/null 2>&1 || nginx -s reload >/dev/null 2>&1 || true
echo "RESULT:OK"
echo "$TEST_OUT"
`, dir, dir, safe, b64)

	runCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	raw, err := svc.ssh.RunCommand(runCtx, node, creds, script)
	cancel()
	if err != nil {
		return ActionResult{}, err
	}
	ok := strings.Contains(raw, "RESULT:OK")
	out := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(raw, "RESULT:OK", ""), "RESULT:FAIL", ""))
	return ActionResult{OK: ok, Output: out, Name: safe}, nil
}

// ToggleSite renames a config file between *.conf and *.conf.disabled, validates with `nginx -t`
// (reverting on failure), and reloads nginx.
func (svc *Service) ToggleSite(ctx context.Context, nodeID, scope, name string, enable bool) (ActionResult, error) {
	safe, err := ValidateSiteFilename(name)
	if err != nil {
		return ActionResult{}, err
	}
	_, dir := ResolveSiteDir(scope)
	base := strings.TrimSuffix(safe, ".disabled")
	dst := base + ".disabled"
	if enable {
		dst = base
	}
	if safe == dst {
		return ActionResult{OK: true, Output: "No change needed", Name: dst, Enabled: &enable}, nil
	}

	node, _, _, err := svc.resolveNode(ctx, nodeID)
	if err != nil {
		return ActionResult{}, err
	}
	creds, err := svc.store.GetNodeCredentials(ctx, node.ID)
	if err != nil {
		return ActionResult{}, err
	}

	script := fmt.Sprintf(`
SRC=%s/%s
DST=%s/%s
mv "$SRC" "$DST"
TEST_OUT=$(nginx -t 2>&1)
RC=$?
if [ "$RC" -ne 0 ]; then
  mv "$DST" "$SRC"
  echo "RESULT:FAIL"
  echo "$TEST_OUT"
  exit 0
fi
/etc/init.d/nginx reload >/dev/null 2>&1 || nginx -s reload >/dev/null 2>&1 || true
echo "RESULT:OK"
echo "$TEST_OUT"
`, dir, safe, dir, dst)

	runCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	raw, err := svc.ssh.RunCommand(runCtx, node, creds, script)
	cancel()
	if err != nil {
		return ActionResult{}, err
	}
	ok := strings.Contains(raw, "RESULT:OK")
	out := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(raw, "RESULT:OK", ""), "RESULT:FAIL", ""))
	resName := dst
	if !ok {
		resName = safe
	}
	return ActionResult{OK: ok, Output: out, Name: resName, Enabled: &enable}, nil
}

// DeleteSite removes a config file from /etc/nginx/<scope>/, validates with `nginx -t`
// (restoring if needed), and reloads nginx.
func (svc *Service) DeleteSite(ctx context.Context, nodeID, scope, name string) (ActionResult, error) {
	safe, err := ValidateSiteFilename(name)
	if err != nil {
		return ActionResult{}, err
	}
	_, dir := ResolveSiteDir(scope)
	node, _, _, err := svc.resolveNode(ctx, nodeID)
	if err != nil {
		return ActionResult{}, err
	}
	creds, err := svc.store.GetNodeCredentials(ctx, node.ID)
	if err != nil {
		return ActionResult{}, err
	}
	script := fmt.Sprintf(`
TARGET=%s/%s
BAK=/tmp/wrtpulse-nginx-del-$$
cp "$TARGET" "$BAK" && rm -f "$TARGET"
TEST_OUT=$(nginx -t 2>&1)
RC=$?
if [ "$RC" -ne 0 ]; then
  mv "$BAK" "$TARGET"
  echo "RESULT:FAIL"
  echo "$TEST_OUT"
  exit 0
fi
rm -f "$BAK"
/etc/init.d/nginx reload >/dev/null 2>&1 || nginx -s reload >/dev/null 2>&1 || true
echo "RESULT:OK"
echo "$TEST_OUT"
`, dir, safe)

	runCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	raw, err := svc.ssh.RunCommand(runCtx, node, creds, script)
	cancel()
	if err != nil {
		return ActionResult{}, err
	}
	ok := strings.Contains(raw, "RESULT:OK")
	out := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(raw, "RESULT:OK", ""), "RESULT:FAIL", ""))
	return ActionResult{OK: ok, Output: out, Name: safe}, nil
}

// InstallNginx installs nginx-ssl on the selected OpenWRT node via apk or opkg, creates
// a non-conflicting default /etc/nginx/nginx.conf if missing (with syslog forwarding enabled
// by default), validates with `nginx -t`, enables, and starts nginx.
func (svc *Service) InstallNginx(ctx context.Context, nodeID string) (ActionResult, error) {
	node, _, _, err := svc.resolveNode(ctx, nodeID)
	if err != nil {
		return ActionResult{}, err
	}
	creds, err := svc.store.GetNodeCredentials(ctx, node.ID)
	if err != nil {
		return ActionResult{}, err
	}

	script := `
set -u
if ! command -v nginx >/dev/null 2>&1; then
  if command -v apk >/dev/null 2>&1; then
    echo "Installing nginx-ssl via apk..."
    PKG_OUT=$(apk update 2>&1 && apk add nginx-ssl 2>&1)
    PKG_RC=$?
  elif command -v opkg >/dev/null 2>&1; then
    echo "Installing nginx-ssl via opkg..."
    PKG_OUT=$(opkg update 2>&1 && opkg install nginx-ssl 2>&1)
    PKG_RC=$?
  else
    echo "RESULT:FAIL"
    echo "Neither apk nor opkg found; install nginx-ssl manually."
    exit 0
  fi
  echo "$PKG_OUT"
  if [ "$PKG_RC" -ne 0 ]; then
    echo "RESULT:FAIL"
    echo "Package installation failed (exit $PKG_RC)."
    exit 0
  fi
else
  echo "nginx is already installed."
fi

mkdir -p /etc/nginx/conf.d /etc/nginx/stream.d /var/log/nginx /var/lib/nginx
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

# Ensure syslog error_log directive is enabled by default on existing configs too.
for cf in /etc/nginx/uci.conf.template /etc/nginx/uci.conf /etc/nginx/nginx.conf; do
  [ -f "$cf" ] || continue
  if ! grep -q 'error_log[[:space:]]\+syslog:' "$cf" 2>/dev/null; then
    if grep -q '^error_log ' "$cf" 2>/dev/null; then
      awk '/^error_log / && !done { print; print "error_log syslog:server=unix:/dev/log,tag=nginx warn;"; done=1; next } 1' "$cf" > "$cf.wrtpulse.tmp" && mv "$cf.wrtpulse.tmp" "$cf"
    fi
  fi
done

TEST_OUT=$(nginx -t 2>&1)
RC=$?
if [ "$RC" -ne 0 ]; then
  echo "RESULT:FAIL"
  echo "$TEST_OUT"
  exit 0
fi

/etc/init.d/nginx enable >/dev/null 2>&1 || true
/etc/init.d/nginx restart >/dev/null 2>&1 || /etc/init.d/nginx start >/dev/null 2>&1 || true
echo "RESULT:OK"
echo "$TEST_OUT"
`

	runCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
	raw, err := svc.ssh.RunCommand(runCtx, node, creds, script)
	cancel()
	if err != nil {
		return ActionResult{}, err
	}
	ok := strings.Contains(raw, "RESULT:OK")
	out := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(raw, "RESULT:OK", ""), "RESULT:FAIL", ""))
	return ActionResult{OK: ok, Output: out}, nil
}

// SetSyslogForwarding enables or disables nginx error_log forwarding to OpenWRT's local syslog socket
// (/dev/log, tag=nginx) with backup, `nginx -t` validation, auto-rollback on failure, and reload.
func (svc *Service) SetSyslogForwarding(ctx context.Context, nodeID string, enabled bool) (ActionResult, error) {
	node, _, _, err := svc.resolveNode(ctx, nodeID)
	if err != nil {
		return ActionResult{}, err
	}
	creds, err := svc.store.GetNodeCredentials(ctx, node.ID)
	if err != nil {
		return ActionResult{}, err
	}

	mode := "0"
	if enabled {
		mode = "1"
	}
	script := fmt.Sprintf(`
set -u
if ! command -v nginx >/dev/null 2>&1; then
  echo "RESULT:FAIL"
  echo "nginx is not installed on this router."
  exit 0
fi

ENABLE=%s
TARGETS=""
if [ -f /etc/nginx/uci.conf.template ]; then
  TARGETS="/etc/nginx/uci.conf.template"
  [ -f /etc/nginx/uci.conf ] && TARGETS="$TARGETS /etc/nginx/uci.conf"
elif [ -f /etc/nginx/nginx.conf ]; then
  TARGETS="/etc/nginx/nginx.conf"
else
  echo "RESULT:FAIL"
  echo "Could not locate /etc/nginx/uci.conf.template or /etc/nginx/nginx.conf."
  exit 0
fi

MODIFIED=""
for F in $TARGETS; do
  BAK="/tmp/wrtpulse-syslog-bak-$(basename "$F")-$$"
  cp "$F" "$BAK"
  MODIFIED="$MODIFIED $F"
  if [ "$ENABLE" -eq 1 ]; then
    if ! grep -q 'error_log[[:space:]]\+syslog:' "$F" 2>/dev/null; then
      if grep -q 'error_log ' "$F" 2>/dev/null; then
        awk '/error_log / && !done { print; print "error_log syslog:server=unix:/dev/log,tag=nginx warn;"; done=1; next } 1' "$F" > "$F.wrtpulse.tmp" && mv "$F.wrtpulse.tmp" "$F"
      else
        {
          echo "error_log syslog:server=unix:/dev/log,tag=nginx warn;"
          cat "$F"
        } > "$F.wrtpulse.tmp" && mv "$F.wrtpulse.tmp" "$F"
      fi
    fi
  else
    grep -v 'error_log[[:space:]]\+syslog:' "$F" > "$F.wrtpulse.tmp" && mv "$F.wrtpulse.tmp" "$F" || true
  fi
done

TEST_OUT=$(nginx -t 2>&1)
RC=$?
if [ "$RC" -ne 0 ]; then
  for F in $MODIFIED; do
    BAK="/tmp/wrtpulse-syslog-bak-$(basename "$F")-$$"
    [ -f "$BAK" ] && mv "$BAK" "$F"
  done
  echo "RESULT:FAIL"
  echo "nginx -t failed (config reverted):"
  echo "$TEST_OUT"
  exit 0
fi

for F in $MODIFIED; do
  rm -f "/tmp/wrtpulse-syslog-bak-$(basename "$F")-$$"
done
/etc/init.d/nginx reload >/dev/null 2>&1 || nginx -s reload >/dev/null 2>&1 || true
echo "RESULT:OK"
echo "$TEST_OUT"
`, mode)

	runCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	raw, err := svc.ssh.RunCommand(runCtx, node, creds, script)
	cancel()
	if err != nil {
		return ActionResult{}, err
	}
	ok := strings.Contains(raw, "RESULT:OK")
	out := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(raw, "RESULT:OK", ""), "RESULT:FAIL", ""))
	return ActionResult{OK: ok, Output: out, Enabled: &enabled}, nil
}

// InstallStreamSupport installs nginx-mod-stream (via apk or opkg if needed), creates
// /etc/nginx/stream.d, wires a top-level `stream { include /etc/nginx/stream.d/*.conf; }`
// block safely with backups and `nginx -t` rollback, and reloads nginx.
func (svc *Service) InstallStreamSupport(ctx context.Context, nodeID string) (ActionResult, error) {
	node, _, _, err := svc.resolveNode(ctx, nodeID)
	if err != nil {
		return ActionResult{}, err
	}
	creds, err := svc.store.GetNodeCredentials(ctx, node.ID)
	if err != nil {
		return ActionResult{}, err
	}

	script := `
set -u
if ! command -v nginx >/dev/null 2>&1; then
  echo "RESULT:FAIL"
  echo "nginx is not installed on this router."
  exit 0
fi

STREAM_MOD=0
if nginx -V 2>&1 | grep -q -- "--with-stream"; then
  STREAM_MOD=1
elif [ -f /usr/lib/nginx/modules/ngx_stream_module.so ]; then
  STREAM_MOD=1
elif command -v opkg >/dev/null 2>&1 && opkg list-installed nginx-mod-stream 2>/dev/null | grep -q '^nginx-mod-stream'; then
  STREAM_MOD=1
elif command -v apk >/dev/null 2>&1 && apk info -e nginx-mod-stream >/dev/null 2>&1; then
  STREAM_MOD=1
fi

if [ "$STREAM_MOD" -eq 0 ]; then
  if command -v apk >/dev/null 2>&1; then
    echo "Installing nginx-mod-stream via apk..."
    PKG_OUT=$(apk update 2>&1 && apk add nginx-mod-stream 2>&1)
    PKG_RC=$?
  elif command -v opkg >/dev/null 2>&1; then
    echo "Installing nginx-mod-stream via opkg..."
    PKG_OUT=$(opkg update 2>&1 && opkg install nginx-mod-stream 2>&1)
    PKG_RC=$?
  else
    echo "RESULT:FAIL"
    echo "Neither apk nor opkg found; install nginx-mod-stream manually."
    exit 0
  fi
  echo "$PKG_OUT"
  if [ "$PKG_RC" -ne 0 ]; then
    echo "RESULT:FAIL"
    echo "Package installation failed (exit $PKG_RC)."
    exit 0
  fi
else
  echo "nginx stream module is already installed."
fi

mkdir -p /etc/nginx/stream.d

STREAM_INC=0
for cf in /etc/nginx/nginx.conf /etc/nginx/uci.conf /etc/nginx/uci.conf.template; do
  if [ -f "$cf" ] && grep -q 'stream\.d' "$cf" 2>/dev/null; then
    STREAM_INC=1
    break
  fi
done

MODIFIED_FILES=""
if [ "$STREAM_INC" -eq 0 ]; then
  append_stream_inc() {
    F="$1"
    [ -f "$F" ] || return 0
    if grep -q 'stream\.d' "$F" 2>/dev/null; then
      return 0
    fi
    cp "$F" "/tmp/wrtpulse-stream-bak-$(basename "$F")-$$"
    cat >> "$F" <<'EOF'

# Added by wrtpulse for TCP/UDP stream sites (game streaming, L4 proxy)
stream {
    include /etc/nginx/stream.d/*.conf;
}
EOF
    MODIFIED_FILES="$MODIFIED_FILES $F"
    echo "Added stream.d include to $F"
  }

  if [ -f /etc/nginx/uci.conf.template ]; then
    append_stream_inc /etc/nginx/uci.conf.template
    append_stream_inc /etc/nginx/uci.conf
  elif [ -f /etc/nginx/nginx.conf ]; then
    append_stream_inc /etc/nginx/nginx.conf
  else
    echo "RESULT:FAIL"
    echo "Could not locate /etc/nginx/uci.conf.template or /etc/nginx/nginx.conf."
    exit 0
  fi
else
  echo "Top-level stream.d include is already configured."
fi

TEST_OUT=$(nginx -t 2>&1)
RC=$?
if [ "$RC" -ne 0 ]; then
  for F in $MODIFIED_FILES; do
    BAK="/tmp/wrtpulse-stream-bak-$(basename "$F")-$$"
    [ -f "$BAK" ] && mv "$BAK" "$F"
  done
  echo "RESULT:FAIL"
  echo "nginx -t failed after enabling stream support (config changes reverted):"
  echo "$TEST_OUT"
  exit 0
fi

for F in $MODIFIED_FILES; do
  rm -f "/tmp/wrtpulse-stream-bak-$(basename "$F")-$$"
done
/etc/init.d/nginx reload >/dev/null 2>&1 || nginx -s reload >/dev/null 2>&1 || true
echo "RESULT:OK"
echo "$TEST_OUT"
`

	runCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	raw, err := svc.ssh.RunCommand(runCtx, node, creds, script)
	cancel()
	if err != nil {
		return ActionResult{}, err
	}
	ok := strings.Contains(raw, "RESULT:OK")
	out := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(raw, "RESULT:OK", ""), "RESULT:FAIL", ""))
	return ActionResult{OK: ok, Output: out}, nil
}

// TestAndReload runs `nginx -t` and optionally reloads nginx on the selected OpenWRT node.
func (svc *Service) TestAndReload(ctx context.Context, nodeID string, reload bool) (ActionResult, error) {
	node, _, _, err := svc.resolveNode(ctx, nodeID)
	if err != nil {
		return ActionResult{}, err
	}
	creds, err := svc.store.GetNodeCredentials(ctx, node.ID)
	if err != nil {
		return ActionResult{}, err
	}
	reloadPart := ""
	if reload {
		reloadPart = "/etc/init.d/nginx reload >/dev/null 2>&1 || nginx -s reload >/dev/null 2>&1 || true"
	}
	script := fmt.Sprintf(`
TEST_OUT=$(nginx -t 2>&1)
RC=$?
if [ "$RC" -ne 0 ]; then
  echo "RESULT:FAIL"
  echo "$TEST_OUT"
  exit 0
fi
%s
echo "RESULT:OK"
echo "$TEST_OUT"
`, reloadPart)

	runCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	raw, err := svc.ssh.RunCommand(runCtx, node, creds, script)
	cancel()
	if err != nil {
		return ActionResult{}, err
	}
	ok := strings.Contains(raw, "RESULT:OK")
	out := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(raw, "RESULT:OK", ""), "RESULT:FAIL", ""))
	return ActionResult{OK: ok, Output: out}, nil
}
