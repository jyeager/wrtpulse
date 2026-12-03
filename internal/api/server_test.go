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
