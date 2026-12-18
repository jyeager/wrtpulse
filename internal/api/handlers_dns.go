package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/jyeager/wrtpulse/internal/store"
)

func (s *Server) handleGetDNSAnalytics(w http.ResponseWriter, r *http.Request) {
	if s.dns == nil {
		writeError(w, http.StatusServiceUnavailable, "dns service unavailable")
		return
	}
	q := r.URL.Query()
	rangeStr := strings.TrimSpace(q.Get("range"))
	if rangeStr == "" {
		rangeStr = "24h"
	}
	limit := 100
	if rawLim := strings.TrimSpace(q.Get("limit")); rawLim != "" {
		if v, err := strconv.Atoi(rawLim); err == nil && v > 0 && v <= 500 {
			limit = v
		}
	}
	filter := store.DNSQueryFilter{
		Search:    strings.TrimSpace(q.Get("q")),
		Domain:    strings.TrimSpace(q.Get("domain")),
		ClientIP:  strings.TrimSpace(q.Get("client_ip")),
		DeviceID:  strings.TrimSpace(q.Get("device_id")),
		QueryType: strings.TrimSpace(q.Get("qtype")),
		Action:    strings.TrimSpace(q.Get("action")),
		Limit:     limit,
	}
	res, err := s.dns.GetAnalytics(r.Context(), rangeStr, filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSetDNSLogging(w http.ResponseWriter, r *http.Request) {
	if s.dns == nil {
		writeError(w, http.StatusServiceUnavailable, "dns service unavailable")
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
	body.NodeID = strings.TrimSpace(body.NodeID)
	if body.NodeID == "" {
		writeError(w, http.StatusBadRequest, "node_id is required")
		return
	}
	status, err := s.dns.SetQueryLogging(r.Context(), body.NodeID, body.Enabled)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"status": status,
	})
}
