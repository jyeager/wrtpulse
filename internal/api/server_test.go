package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jyeager/wrtpulse/internal/auth"
	"github.com/jyeager/wrtpulse/internal/config"
	"github.com/jyeager/wrtpulse/internal/crypto"
	"github.com/jyeager/wrtpulse/internal/discovery"
	"github.com/jyeager/wrtpulse/internal/store"
)

func newTestServer(t *testing.T) (*Server, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	c, err := crypto.LoadOrCreateMasterKey(dir, "api-test-key")
	if err != nil {
		t.Fatalf("LoadOrCreateMasterKey: %v", err)
	}
	s, err := store.Open(context.Background(), filepath.Join(dir, "wrtpulse.db"), c)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })

	trustedProxies, _ := config.ParsePrefixes("192.168.1.1")
	internalCIDRs, _ := config.ParsePrefixes("127.0.0.0/8,192.168.1.0/24")
	policy := auth.NewPolicy(s, trustedProxies, internalCIDRs)
	disc := discovery.NewService(s, nil)
	webFS := fstest.MapFS{
		"index.html": {Data: []byte("<html><body>wrtpulse</body></html>")},
	}
	return NewServer(s, policy, disc, webFS), s
}

func TestHealthAndAuthMe(t *testing.T) {
	srv, _ := newTestServer(t)

	// External caller can reach /api/v1/health with minimal response.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	req.RemoteAddr = "203.0.113.20:44444"
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("health status = %d, want 200", rec.Code)
	}
	if strings.TrimSpace(rec.Body.String()) != `{"status":"ok"}` {
		t.Errorf("health body = %q, want minimal ok JSON", rec.Body.String())
	}

	// External caller cannot read /api/v1/environment.
	reqEnv := httptest.NewRequest(http.MethodGet, "/api/v1/environment", nil)
	reqEnv.RemoteAddr = "203.0.113.20:44444"
	recEnv := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recEnv, reqEnv)
	if recEnv.Code != http.StatusUnauthorized {
		t.Fatalf("external /api/v1/environment status = %d, want 401", recEnv.Code)
	}

	// External browser redirected to /login.
	reqUI := httptest.NewRequest(http.MethodGet, "/nodes", nil)
	reqUI.RemoteAddr = "203.0.113.20:44444"
	recUI := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recUI, reqUI)
	if recUI.Code != http.StatusFound || recUI.Header().Get("Location") != "/login" {
		t.Fatalf("external UI redirect = %d %q, want 302 /login", recUI.Code, recUI.Header().Get("Location"))
	}
}

func TestNodeCRUDLifecycleAndSecretMasking(t *testing.T) {
	srv, _ := newTestServer(t)

	body := []byte(`{
		"display_name": "Gateway Router",
		"host": "192.0.2.1",
		"transport": "ssh",
		"username": "root",
		"password": "do-not-leak-password",
		"role_override": "gateway",
		"tags": ["primary"]
	}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/nodes", bytes.NewReader(body))
	req.RemoteAddr = "192.168.1.50:55555"
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/nodes status = %d body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "do-not-leak-password") {
		t.Fatal("plaintext password leaked in POST /api/v1/nodes response")
	}

	var created store.Node
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("unmarshal node: %v", err)
	}
	if !created.HasPassword || created.Port != 22 {
		t.Errorf("unexpected created node: %+v", created)
	}

	// GET /api/v1/environment returns hydrated node.
	reqEnv := httptest.NewRequest(http.MethodGet, "/api/v1/environment", nil)
	reqEnv.RemoteAddr = "192.168.1.50:55555"
	recEnv := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recEnv, reqEnv)
	if recEnv.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/environment status = %d", recEnv.Code)
	}
	var env store.EnvironmentSnapshot
	if err := json.Unmarshal(recEnv.Body.Bytes(), &env); err != nil {
		t.Fatalf("unmarshal environment: %v", err)
	}
	if len(env.Nodes) != 1 || env.Nodes[0].ID != created.ID {
		t.Fatalf("environment nodes = %+v, want 1 node", env.Nodes)
	}

	// DELETE /api/v1/nodes/{id}.
	reqDel := httptest.NewRequest(http.MethodDelete, "/api/v1/nodes/"+created.ID, nil)
	reqDel.RemoteAddr = "192.168.1.50:55555"
	recDel := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recDel, reqDel)
	if recDel.Code != http.StatusNoContent {
		t.Fatalf("DELETE /api/v1/nodes status = %d, want 204", recDel.Code)
	}
}

func TestBreakGlassInternalOnlyAndAllowlistAndReverseProxyValidation(t *testing.T) {
	srv, s := newTestServer(t)

	// 1. Configure break-glass admin from internal LAN while in bootstrap mode.
	cfgBody := []byte(`{
		"trusted_proxies": ["192.168.1.1"],
		"internal_cidrs": ["192.168.1.0/24"],
		"breakglass_enabled": true,
		"breakglass_username": "admin",
		"breakglass_password": "very-strong-passphrase-123"
	}`)
	reqCfg := httptest.NewRequest(http.MethodPut, "/api/v1/settings/auth", bytes.NewReader(cfgBody))
	reqCfg.RemoteAddr = "192.168.1.50:55555"
	recCfg := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recCfg, reqCfg)
	if recCfg.Code != http.StatusOK {
		t.Fatalf("PUT /api/v1/settings/auth status = %d body=%s", recCfg.Code, recCfg.Body.String())
	}
	if strings.Contains(recCfg.Body.String(), "very-strong-passphrase-123") || strings.Contains(recCfg.Body.String(), "$argon2id$") {
		t.Fatal("password or argon2id hash leaked in PUT /api/v1/settings/auth response")
	}

	// 2. External break-glass attempt MUST return 403 Forbidden.
	loginBody := []byte(`{"username":"admin","password":"very-strong-passphrase-123"}`)
	reqExt := httptest.NewRequest(http.MethodPost, "/api/v1/auth/breakglass", bytes.NewReader(loginBody))
	reqExt.RemoteAddr = "203.0.113.55:44444"
	recExt := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recExt, reqExt)
	if recExt.Code != http.StatusForbidden {
		t.Fatalf("external break-glass status = %d, want 403", recExt.Code)
	}

	// 3. Internal break-glass attempt succeeds and sets HttpOnly session cookie.
	reqInt := httptest.NewRequest(http.MethodPost, "/api/v1/auth/breakglass", bytes.NewReader(loginBody))
	reqInt.RemoteAddr = "192.168.1.50:55555"
	recInt := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recInt, reqInt)
	if recInt.Code != http.StatusOK {
		t.Fatalf("internal break-glass status = %d body=%s", recInt.Code, recInt.Body.String())
	}
	cookies := recInt.Result().Cookies()
	var sessCookie *http.Cookie
	for _, c := range cookies {
		if c.Name == auth.SessionCookieName {
			sessCookie = c
		}
	}
	if sessCookie == nil || !sessCookie.HttpOnly {
		t.Fatalf("expected HttpOnly %s cookie, got %+v", auth.SessionCookieName, cookies)
	}

	// 4. Allowlist CRUD: defaults to viewer, then promote to admin.
	reqAllow := httptest.NewRequest(http.MethodPost, "/api/v1/settings/auth/allowlist", bytes.NewReader([]byte(`{
		"provider": "github",
		"match_type": "email",
		"match_value": "viewer@example.com"
	}`)))
	reqAllow.RemoteAddr = "192.168.1.50:55555"
	reqAllow.AddCookie(sessCookie)
	recAllow := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recAllow, reqAllow)
	if recAllow.Code != http.StatusCreated {
		t.Fatalf("POST allowlist status = %d body=%s", recAllow.Code, recAllow.Body.String())
	}
	var entry store.AuthAllowlistEntry
	_ = json.Unmarshal(recAllow.Body.Bytes(), &entry)
	if entry.Role != "viewer" {
		t.Errorf("default allowlist role = %q, want viewer", entry.Role)
	}
	role, ok, err := s.MatchAllowlist(context.Background(), "github", "viewer@example.com", "", "", nil)
	if err != nil || !ok || role != "viewer" {
		t.Fatalf("MatchAllowlist = (%q, %v, %v), want (viewer, true, nil)", role, ok, err)
	}
	// Unknown user fails closed.
	if _, ok, _ := s.MatchAllowlist(context.Background(), "github", "stranger@example.com", "", "", nil); ok {
		t.Fatal("expected unknown email to be denied by allowlist")
	}

	// 5. Reverse proxy config hard-blocks port 443.
	reqRP443 := httptest.NewRequest(http.MethodPut, "/api/v1/reverse-proxy/config", bytes.NewReader([]byte(`{
		"dns_hostname": "pulse.example.com",
		"external_port": 443,
		"upstream_url": "http://192.0.2.10:8080",
		"tls_mode": "acme_dns"
	}`)))
	reqRP443.RemoteAddr = "192.168.1.50:55555"
	reqRP443.AddCookie(sessCookie)
	recRP443 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recRP443, reqRP443)
	if recRP443.Code != http.StatusBadRequest {
		t.Fatalf("PUT reverse-proxy port 443 status = %d, want 400", recRP443.Code)
	}

	// 6. Sign Out All Sessions immediately invalidates the active cookie.
	reqRevoke := httptest.NewRequest(http.MethodDelete, "/api/v1/auth/sessions", nil)
	reqRevoke.RemoteAddr = "192.168.1.50:55555"
	reqRevoke.AddCookie(sessCookie)
	recRevoke := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recRevoke, reqRevoke)
	if recRevoke.Code != http.StatusOK {
		t.Fatalf("DELETE /api/v1/auth/sessions status = %d", recRevoke.Code)
	}
	reqAfter := httptest.NewRequest(http.MethodGet, "/api/v1/settings/auth", nil)
	reqAfter.RemoteAddr = "192.168.1.50:55555"
	reqAfter.AddCookie(sessCookie)
	recAfter := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recAfter, reqAfter)
	if recAfter.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/v1/settings/auth after revoke-all = %d, want 401", recAfter.Code)
	}
}
