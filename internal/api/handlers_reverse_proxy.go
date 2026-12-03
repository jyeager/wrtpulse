package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/jyeager/wrtpulse/internal/auth"
	"github.com/jyeager/wrtpulse/internal/reverseproxy"
	"github.com/jyeager/wrtpulse/internal/store"
)

func (s *Server) handleGetReverseProxyConfig(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetReverseProxyConfig(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleUpdateReverseProxyConfig(w http.ResponseWriter, r *http.Request) {
	var upd store.ReverseProxyConfigUpdate
	if err := json.NewDecoder(r.Body).Decode(&upd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	cur, err := s.store.GetReverseProxyConfig(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	cur.NodeID = strings.TrimSpace(upd.NodeID)
	cur.DNSHostname = strings.TrimSpace(upd.DNSHostname)
	cur.ExternalPort = upd.ExternalPort
	cur.UpstreamURL = strings.TrimSpace(upd.UpstreamURL)
	cur.TLSMode = strings.TrimSpace(upd.TLSMode)
	cur.ACMEStaging = upd.ACMEStaging
	cur.ACMEDNSProvider = strings.TrimSpace(upd.ACMEDNSProvider)
	if upd.ACMEDNSEnv != nil {
		cur.ACMEDNSEnv = *upd.ACMEDNSEnv
	}
	if upd.CustomCertPEM != nil {
		cur.CustomCertPEM = *upd.CustomCertPEM
	}
	if upd.CustomKeyPEM != nil {
		cur.CustomKeyPEM = *upd.CustomKeyPEM
	}
	cur.DDNSEnabled = upd.DDNSEnabled
	cur.DDNSProvider = strings.TrimSpace(upd.DDNSProvider)
	cur.DDNSServiceName = strings.TrimSpace(upd.DDNSServiceName)
	if upd.DDNSConfig != nil {
		cur.DDNSConfig = *upd.DDNSConfig
	}

	if cur.DNSHostname != "" || cur.UpstreamURL != "" {
		if vErr := reverseproxy.ValidateConfig(cur); vErr != nil {
			writeError(w, http.StatusBadRequest, vErr.Error())
			return
		}
	}

	saved, err := s.store.SaveReverseProxyConfig(r.Context(), cur)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleReverseProxyPreflight(w http.ResponseWriter, r *http.Request) {
	var req struct {
		NodeID       string `json:"node_id"`
		ExternalPort int    `json:"external_port"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	if req.NodeID == "" || req.ExternalPort == 0 {
		if cfg, err := s.store.GetReverseProxyConfig(r.Context()); err == nil {
			if req.NodeID == "" {
				req.NodeID = cfg.NodeID
			}
			if req.ExternalPort == 0 {
				req.ExternalPort = cfg.ExternalPort
			}
		}
	}

	res, err := s.reverseProxy.Preflight(r.Context(), req.NodeID, req.ExternalPort)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleReverseProxyPreview(w http.ResponseWriter, r *http.Request) {
	bundle, err := s.reverseProxy.Preview(r.Context())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, bundle)
}

func (s *Server) handleReverseProxyDeploy(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Confirm bool `json:"confirm"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	rc := auth.FromContext(r.Context())

	wantStream := r.URL.Query().Get("stream") == "1" || strings.Contains(r.Header.Get("Accept"), "application/x-ndjson")
	if wantStream {
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Accel-Buffering", "no")
		flusher, _ := w.(http.Flusher)
		enc := json.NewEncoder(w)

		res, err := s.reverseProxy.DeployWithProgress(r.Context(), req.Confirm, rc.UserEmail, rc.ClientIP.String(), string(rc.Zone), func(ev reverseproxy.DeployStepEvent) {
			_ = enc.Encode(map[string]any{
				"type": "step",
				"step": ev,
			})
			if flusher != nil {
				flusher.Flush()
			}
		})
		cfg, _ := s.store.GetReverseProxyConfig(r.Context())
		if err != nil && res.Error == "" {
			res.Status = "failed"
			res.Error = err.Error()
		}
		_ = enc.Encode(map[string]any{
			"type":   "complete",
			"result": res,
			"config": cfg,
		})
		if flusher != nil {
			flusher.Flush()
		}
		return
	}

	res, err := s.reverseProxy.DeployWithProgress(r.Context(), req.Confirm, rc.UserEmail, rc.ClientIP.String(), string(rc.Zone), nil)
	cfg, _ := s.store.GetReverseProxyConfig(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"status":      "failed",
			"failed_step": res.FailedStep,
			"error":       err.Error(),
			"steps":       res.Steps,
			"output":      res.Output,
			"config":      cfg,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "deployed",
		"steps":  res.Steps,
		"output": res.Output,
		"config": cfg,
	})
}

func (s *Server) handleReverseProxyRemove(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Confirm    bool `json:"confirm"`
		RemoveDDNS bool `json:"remove_ddns"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	rc := auth.FromContext(r.Context())
	out, err := s.reverseProxy.Remove(r.Context(), req.Confirm, req.RemoveDDNS, rc.UserEmail, rc.ClientIP.String(), string(rc.Zone))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":  err.Error(),
			"output": out,
		})
		return
	}
	cfg, _ := s.store.GetReverseProxyConfig(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "removed",
		"output": out,
		"config": cfg,
	})
}

func (s *Server) handleReverseProxyVerify(w http.ResponseWriter, r *http.Request) {
	res, err := s.reverseProxy.Verify(r.Context())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}
