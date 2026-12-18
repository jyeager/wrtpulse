package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	"github.com/jyeager/wrtpulse/internal/config"
	"github.com/jyeager/wrtpulse/internal/store"
)

// SessionCookieName is the HTTP-only session cookie name used by PRD 0005.
const SessionCookieName = "wrtpulse_session"

// Zone classifies whether an incoming request originates from a trusted internal
// VLAN or externally (WAN / untrusted VLAN such as Guest or IoT).
type Zone string

const (
	ZoneInternal Zone = "internal"
	ZoneExternal Zone = "external"
)

// Role identifies the authenticated privilege level of a session.
type Role string

const (
	RoleAnonymous Role = "anonymous"
	RoleViewer    Role = "viewer"
	RoleAdmin     Role = "admin"
)

// RequestContext holds the resolved client IP, zone, and authenticated principal.
type RequestContext struct {
	ClientIP       netip.Addr
	ViaProxy       bool
	Zone           Zone
	Authenticated  bool
	Role           Role
	UserEmail      string
	UserName       string
	Provider       string
	AuthConfigured bool
	BootstrapMode  bool
}

type ctxKey struct{}

// FromContext extracts the RequestContext attached by the auth middleware.
func FromContext(ctx context.Context) RequestContext {
	rc, _ := ctx.Value(ctxKey{}).(RequestContext)
	return rc
}

// Policy enforces PRD 0005 M1 zone-aware access control across HTTP routes.
type Policy struct {
	store          *store.Store
	trustedProxies []netip.Prefix
	internalCIDRs  []netip.Prefix
}

// NewPolicy constructs a zone & session policy backed by SQLite settings and VLAN CIDRs.
func NewPolicy(s *store.Store, trustedProxies, internalCIDRs []netip.Prefix) *Policy {
	return &Policy{
		store:          s,
		trustedProxies: trustedProxies,
		internalCIDRs:  internalCIDRs,
	}
}

// Wrap resolves real client IP (anti-spoofing), classifies internal vs. external zone,
// and loads any active session cookie into the request context.
func (p *Policy) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()

		authCfg, err := p.store.GetAuthSettings(ctx)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "failed to load auth settings")
			return
		}

		// Merge static config trusted proxies + persisted trusted proxies.
		trustedProxies := append([]netip.Prefix{}, p.trustedProxies...)
		if dbProxies, parseErr := config.ParsePrefixes(strings.Join(authCfg.TrustedProxies, ",")); parseErr == nil {
			trustedProxies = append(trustedProxies, dbProxies...)
		}

		clientIP, viaProxy := ResolveClientIP(r, trustedProxies)

		// Merge configured internal CIDRs + discovered PRD 0001 VLAN CIDRs.
		internalCIDRs := append([]netip.Prefix{}, p.internalCIDRs...)
		if dbInternal, parseErr := config.ParsePrefixes(strings.Join(authCfg.InternalCIDRs, ",")); parseErr == nil {
			internalCIDRs = append(internalCIDRs, dbInternal...)
		}
		trustedVLANs, untrustedVLANs, _ := p.store.TrustedAndUntrustedVLANPrefixes(ctx)
		internalCIDRs = append(internalCIDRs, trustedVLANs...)

		zone := ClassifyZone(clientIP, internalCIDRs, untrustedVLANs)

		rc := RequestContext{
			ClientIP:       clientIP,
			ViaProxy:       viaProxy,
			Zone:           zone,
			Role:           RoleAnonymous,
			AuthConfigured: authCfg.AuthConfigured,
			BootstrapMode:  !authCfg.AuthConfigured && zone == ZoneInternal,
		}

		if cookie, err := r.Cookie(SessionCookieName); err == nil && strings.TrimSpace(cookie.Value) != "" {
			hash := HashSessionToken(cookie.Value)
			if sess, sessErr := p.store.GetSession(ctx, hash); sessErr == nil {
				rc.Authenticated = true
				rc.Role = Role(sess.Role)
				rc.UserEmail = sess.UserEmail
				rc.UserName = sess.UserName
				rc.Provider = sess.Provider
			}
		}

		next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, ctxKey{}, rc)))
	})
}

// RequireRead allows trusted internal VLAN clients in read-only mode (for always-on
// dashboards/kiosks) while strictly requiring an authenticated viewer or admin externally.
func (p *Policy) RequireRead(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rc := FromContext(r.Context())
		if rc.Zone == ZoneInternal {
			next.ServeHTTP(w, r)
			return
		}
		if rc.Authenticated && (rc.Role == RoleViewer || rc.Role == RoleAdmin) {
			next.ServeHTTP(w, r)
			return
		}
		writeJSONError(w, http.StatusUnauthorized, "authentication required")
	})
}

// RequireAdmin enforces admin authentication for all mutating or sensitive endpoints.
// In first-time bootstrap mode (before OAuth/break-glass is configured), setup is
// allowed strictly from trusted internal VLANs and always blocked externally.
func (p *Policy) RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isMutatingMethod(r.Method) && !verifySameOriginCSRF(r) {
			writeJSONError(w, http.StatusForbidden, "cross-origin mutation rejected")
			return
		}

		rc := FromContext(r.Context())
		if rc.Authenticated && rc.Role == RoleAdmin {
			next.ServeHTTP(w, r)
			return
		}
		if rc.BootstrapMode {
			next.ServeHTTP(w, r)
			return
		}
		if !rc.Authenticated {
			writeJSONError(w, http.StatusUnauthorized, "admin authentication required")
			return
		}
		writeJSONError(w, http.StatusForbidden, "admin role required")
	})
}

// RequireInternal strictly allows requests originating from trusted internal LAN VLANs.
// Requests from external networks (or untrusted VLANs) are rejected with 403 Forbidden.
func (p *Policy) RequireInternal(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rc := FromContext(r.Context())
		if rc.Zone != ZoneInternal {
			writeJSONError(w, http.StatusForbidden, "this feature is only available from within the internal network")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequireInternalAdmin enforces BOTH internal LAN access AND Admin authentication.
func (p *Policy) RequireInternalAdmin(next http.Handler) http.Handler {
	return p.RequireInternal(p.RequireAdmin(next))
}

// CanEdit reports whether the current request context is permitted to perform edits.
func (rc RequestContext) CanEdit() bool {
	return (rc.Authenticated && rc.Role == RoleAdmin) || rc.BootstrapMode
}

// ResolveClientIP extracts the authoritative client IP. X-Forwarded-For / X-Real-IP
// headers are inspected ONLY when the direct TCP peer belongs to trustedProxies,
// walking right-to-left to defeat client header spoofing.
func ResolveClientIP(r *http.Request, trustedProxies []netip.Prefix) (netip.Addr, bool) {
	peerIP := parseRemoteAddr(r.RemoteAddr)
	if !peerIP.IsValid() || !matchesAnyPrefix(peerIP, trustedProxies) {
		return peerIP, false
	}

	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		parts := strings.Split(xff, ",")
		// Walk right-to-left skipping trusted proxy hops; the first non-trusted IP is authoritative.
		for i := len(parts) - 1; i >= 0; i-- {
			candidate, err := netip.ParseAddr(strings.TrimSpace(parts[i]))
			if err != nil {
				continue
			}
			candidate = candidate.Unmap()
			if !matchesAnyPrefix(candidate, trustedProxies) {
				return candidate, true
			}
		}
	}

	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		if candidate, err := netip.ParseAddr(xri); err == nil {
			return candidate.Unmap(), true
		}
	}

	return peerIP, true
}

// ClassifyZone determines whether ip belongs to a trusted internal VLAN.
// Untrusted VLAN prefixes (e.g., Guest or IoT VLANs explicitly marked untrusted)
// always take precedence over broader internal CIDR defaults.
func ClassifyZone(ip netip.Addr, trustedInternal, untrustedVLANs []netip.Prefix) Zone {
	if !ip.IsValid() {
		return ZoneExternal
	}
	ip = ip.Unmap()
	if matchesAnyPrefix(ip, untrustedVLANs) {
		return ZoneExternal
	}
	if matchesAnyPrefix(ip, trustedInternal) {
		return ZoneInternal
	}
	return ZoneExternal
}

// HashSessionToken returns the SHA-256 hex digest stored in auth_sessions.
func HashSessionToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func parseRemoteAddr(remoteAddr string) netip.Addr {
	host, _, err := net.SplitHostPort(strings.TrimSpace(remoteAddr))
	if err != nil {
		host = strings.TrimSpace(remoteAddr)
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}
	}
	return addr.Unmap()
}

func matchesAnyPrefix(ip netip.Addr, prefixes []netip.Prefix) bool {
	for _, p := range prefixes {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

func isMutatingMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func verifySameOriginCSRF(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	expectedHost := strings.TrimSpace(r.Header.Get("X-Forwarded-Host"))
	if expectedHost == "" {
		expectedHost = r.Host
	}
	return strings.EqualFold(u.Host, expectedHost)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
