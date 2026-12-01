package api

import (
	"net/http"

	"github.com/jyeager/wrtpulse/internal/auth"
)

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleAuthMe(w http.ResponseWriter, r *http.Request) {
	rc := auth.FromContext(r.Context())
	resp := map[string]any{
		"zone":            rc.Zone,
		"authenticated":   rc.Authenticated,
		"role":            rc.Role,
		"can_edit":        rc.CanEdit(),
		"read_only":       !rc.CanEdit(),
		"auth_configured": rc.AuthConfigured,
		"bootstrap_mode":  rc.BootstrapMode,
	}
	if rc.Authenticated {
		resp["user_email"] = rc.UserEmail
		resp["user_name"] = rc.UserName
		resp["provider"] = rc.Provider
	}
	writeJSON(w, http.StatusOK, resp)
}
