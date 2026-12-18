package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/jyeager/wrtpulse/internal/nginxmgr"
	"github.com/jyeager/wrtpulse/internal/store"
)

func (s *Server) handleGetNginxStatus(w http.ResponseWriter, r *http.Request) {
	if s.nginxmgr == nil {
		writeError(w, http.StatusServiceUnavailable, "nginx manager service unavailable")
		return
	}
	nodeID := strings.TrimSpace(r.URL.Query().Get("node_id"))
	res := s.nginxmgr.GetStatus(r.Context(), nodeID)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleGetNginxSite(w http.ResponseWriter, r *http.Request) {
	if s.nginxmgr == nil {
		writeError(w, http.StatusServiceUnavailable, "nginx manager service unavailable")
		return
	}
	nodeID := strings.TrimSpace(r.URL.Query().Get("node_id"))
	scope := strings.TrimSpace(r.URL.Query().Get("scope"))
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	content, err := s.nginxmgr.GetSiteConfig(r.Context(), nodeID, scope, name)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	normScope, _ := nginxmgr.ResolveSiteDir(scope)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"name":    name,
		"scope":   normScope,
		"content": content,
	})
}

func (s *Server) handleSaveNginxSite(w http.ResponseWriter, r *http.Request) {
	if s.nginxmgr == nil {
		writeError(w, http.StatusServiceUnavailable, "nginx manager service unavailable")
		return
	}
	var body struct {
		NodeID  string `json:"node_id"`
		Scope   string `json:"scope"`
		Name    string `json:"name"`
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	res, err := s.nginxmgr.SaveSiteConfig(r.Context(), body.NodeID, body.Scope, body.Name, body.Content)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleToggleNginxSite(w http.ResponseWriter, r *http.Request) {
	if s.nginxmgr == nil {
		writeError(w, http.StatusServiceUnavailable, "nginx manager service unavailable")
		return
	}
	var body struct {
		NodeID  string `json:"node_id"`
		Scope   string `json:"scope"`
		Name    string `json:"name"`
		Enabled bool   `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	res, err := s.nginxmgr.ToggleSite(r.Context(), body.NodeID, body.Scope, body.Name, body.Enabled)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDeleteNginxSite(w http.ResponseWriter, r *http.Request) {
	if s.nginxmgr == nil {
		writeError(w, http.StatusServiceUnavailable, "nginx manager service unavailable")
		return
	}
	nodeID := strings.TrimSpace(r.URL.Query().Get("node_id"))
	scope := strings.TrimSpace(r.URL.Query().Get("scope"))
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	res, err := s.nginxmgr.DeleteSite(r.Context(), nodeID, scope, name)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleInstallNginx(w http.ResponseWriter, r *http.Request) {
	if s.nginxmgr == nil {
		writeError(w, http.StatusServiceUnavailable, "nginx manager service unavailable")
		return
	}
	var body struct {
		NodeID string `json:"node_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	res, err := s.nginxmgr.InstallNginx(r.Context(), body.NodeID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSetNginxSyslog(w http.ResponseWriter, r *http.Request) {
	if s.nginxmgr == nil {
		writeError(w, http.StatusServiceUnavailable, "nginx manager service unavailable")
		return
	}
	var body struct {
		NodeID  string `json:"node_id"`
		Enabled bool   `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	res, err := s.nginxmgr.SetSyslogForwarding(r.Context(), body.NodeID, body.Enabled)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleInstallNginxStream(w http.ResponseWriter, r *http.Request) {
	if s.nginxmgr == nil {
		writeError(w, http.StatusServiceUnavailable, "nginx manager service unavailable")
		return
	}
	var body struct {
		NodeID string `json:"node_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	res, err := s.nginxmgr.InstallStreamSupport(r.Context(), body.NodeID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleReloadNginx(w http.ResponseWriter, r *http.Request) {
	if s.nginxmgr == nil {
		writeError(w, http.StatusServiceUnavailable, "nginx manager service unavailable")
		return
	}
	var body struct {
		NodeID string `json:"node_id"`
		Reload bool   `json:"reload"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	res, err := s.nginxmgr.TestAndReload(r.Context(), body.NodeID, body.Reload)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleUpdateNginxSettings(w http.ResponseWriter, r *http.Request) {
	var cfg store.NginxManagerSettings
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	saved, err := s.store.SaveNginxManagerSettings(r.Context(), cfg)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saved)
}
