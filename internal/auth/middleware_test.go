package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"testing"
	"time"

	"github.com/jyeager/wrtpulse/internal/config"
	"github.com/jyeager/wrtpulse/internal/crypto"
	"github.com/jyeager/wrtpulse/internal/store"
)

func openAuthTestStore(t *testing.T) *store.Store {
	t.Helper()
	dir := t.TempDir()
	c, err := crypto.LoadOrCreateMasterKey(dir, "auth-test-key")
	if err != nil {
		t.Fatalf("LoadOrCreateMasterKey: %v", err)
	}
	s, err := store.Open(context.Background(), filepath.Join(dir, "wrtpulse.db"), c)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestResolveClientIPAntiSpoofing(t *testing.T) {
	trusted, err := config.ParsePrefixes("192.168.1.1")
	if err != nil {
		t.Fatalf("ParsePrefixes: %v", err)
	}

	// Untrusted direct external peer attempting to spoof internal X-Forwarded-For.
	reqSpoof := httptest.NewRequest(http.MethodGet, "/api/v1/environment", nil)
	reqSpoof.RemoteAddr = "198.51.100.42:54321"
	reqSpoof.Header.Set("X-Forwarded-For", "192.168.1.50")
	ip, viaProxy := ResolveClientIP(reqSpoof, trusted)
	if viaProxy || ip.String() != "198.51.100.42" {
		t.Fatalf("spoofed XFF was trusted: ip=%v viaProxy=%v", ip, viaProxy)
	}

	// Trusted OpenWRT Nginx proxy forwarding an external client who also injected a fake left-side XFF.
	reqProxy := httptest.NewRequest(http.MethodGet, "/api/v1/environment", nil)
	reqProxy.RemoteAddr = "192.168.1.1:44321"
	reqProxy.Header.Set("X-Forwarded-For", "192.168.1.99, 203.0.113.10")
	ip, viaProxy = ResolveClientIP(reqProxy, trusted)
	if !viaProxy || ip.String() != "203.0.113.10" {
		t.Fatalf("right-to-left XFF resolution failed: ip=%v viaProxy=%v", ip, viaProxy)
	}
}

func TestClassifyZoneUntrustedVLANPrecedence(t *testing.T) {
	internal, _ := config.ParsePrefixes("192.168.0.0/16")
	untrustedGuestVLAN, _ := config.ParsePrefixes("192.168.50.0/24")

	if got := ClassifyZone(netip.MustParseAddr("192.168.10.25"), internal, untrustedGuestVLAN); got != ZoneInternal {
		t.Errorf("trusted LAN IP classified as %q, want internal", got)
	}
	if got := ClassifyZone(netip.MustParseAddr("192.168.50.12"), internal, untrustedGuestVLAN); got != ZoneExternal {
		t.Errorf("untrusted Guest VLAN IP classified as %q, want external", got)
	}
	if got := ClassifyZone(netip.MustParseAddr("203.0.113.5"), internal, untrustedGuestVLAN); got != ZoneExternal {
		t.Errorf("public WAN IP classified as %q, want external", got)
	}
}

func TestZoneAccessEnforcementMatrix(t *testing.T) {
	ctx := context.Background()
	s := openAuthTestStore(t)

	// Enable auth_configured to test full PRD 0005 post-bootstrap enforcement.
	if err := s.SaveAuthSettings(ctx, store.AuthSettings{AuthConfigured: true}); err != nil {
		t.Fatalf("SaveAuthSettings: %v", err)
	}

	// Create one viewer and one admin session.
	viewerTok := "viewer-token-123"
	adminTok := "admin-token-456"
	for _, tc := range []struct {
		tok  string
		role string
	}{
		{viewerTok, "viewer"},
		{adminTok, "admin"},
	} {
		if err := s.CreateSession(ctx, store.AuthSession{
			TokenHash: HashSessionToken(tc.tok),
			UserEmail: tc.role + "@example.com",
			Provider:  "oidc",
			Role:      tc.role,
			ExpiresAt: time.Now().UTC().Add(time.Hour),
		}); err != nil {
			t.Fatalf("CreateSession(%s): %v", tc.role, err)
		}
	}

	trustedProxies, _ := config.ParsePrefixes("192.168.1.1")
	internalCIDRs, _ := config.ParsePrefixes("192.168.1.0/24")
	policy := NewPolicy(s, trustedProxies, internalCIDRs)

	okHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	readHandler := policy.Wrap(policy.RequireRead(okHandler))
	adminHandler := policy.Wrap(policy.RequireAdmin(okHandler))

	tests := []struct {
		name       string
		handler    http.Handler
		method     string
		remoteAddr string
		xff        string
		cookie     string
		wantStatus int
	}{
		{
			name:       "internal unauthenticated read allowed (always-on dashboard)",
			handler:    readHandler,
			method:     http.MethodGet,
			remoteAddr: "192.168.1.25:50000",
			wantStatus: http.StatusOK,
		},
		{
			name:       "internal unauthenticated edit denied when auth configured",
			handler:    adminHandler,
			method:     http.MethodPost,
			remoteAddr: "192.168.1.25:50000",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "internal viewer edit forbidden",
			handler:    adminHandler,
			method:     http.MethodPost,
			remoteAddr: "192.168.1.25:50000",
			cookie:     viewerTok,
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "internal admin edit allowed",
			handler:    adminHandler,
			method:     http.MethodPost,
			remoteAddr: "192.168.1.25:50000",
			cookie:     adminTok,
			wantStatus: http.StatusOK,
		},
		{
			name:       "external unauthenticated read denied via proxy",
			handler:    readHandler,
			method:     http.MethodGet,
			remoteAddr: "192.168.1.1:50000",
			xff:        "203.0.113.55",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "external viewer read allowed",
			handler:    readHandler,
			method:     http.MethodGet,
			remoteAddr: "192.168.1.1:50000",
			xff:        "203.0.113.55",
			cookie:     viewerTok,
			wantStatus: http.StatusOK,
		},
		{
			name:       "external viewer edit forbidden",
			handler:    adminHandler,
			method:     http.MethodPost,
			remoteAddr: "192.168.1.1:50000",
			xff:        "203.0.113.55",
			cookie:     viewerTok,
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "external admin edit allowed",
			handler:    adminHandler,
			method:     http.MethodPost,
			remoteAddr: "192.168.1.1:50000",
			xff:        "203.0.113.55",
			cookie:     adminTok,
			wantStatus: http.StatusOK,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "/api/v1/test", nil)
			req.RemoteAddr = tc.remoteAddr
			if tc.xff != "" {
				req.Header.Set("X-Forwarded-For", tc.xff)
			}
			if tc.cookie != "" {
				req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: tc.cookie})
			}
			rec := httptest.NewRecorder()
			tc.handler.ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
		})
	}
}
