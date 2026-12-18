package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/jyeager/wrtpulse/internal/store"
)

func (s *Server) handleGetWiFiHealth(w http.ResponseWriter, r *http.Request) {
	if s.wifi == nil {
		writeError(w, http.StatusServiceUnavailable, "wifi health service unavailable")
		return
	}
	rangeStr := strings.TrimSpace(r.URL.Query().Get("range"))
	if rangeStr == "" {
		rangeStr = "24h"
	}
	res, err := s.wifi.GetHealth(r.Context(), rangeStr)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handlePollWiFiHealth(w http.ResponseWriter, r *http.Request) {
	if s.wifi == nil {
		writeError(w, http.StatusServiceUnavailable, "wifi health service unavailable")
		return
	}
	collected := s.wifi.PollOnce(r.Context())
	res, err := s.wifi.GetHealth(r.Context(), strings.TrimSpace(r.URL.Query().Get("range")))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"collected_radios": collected,
		"health":           res,
	})
}

func (s *Server) handleScanWiFiNeighbors(w http.ResponseWriter, r *http.Request) {
	if s.wifi == nil {
		writeError(w, http.StatusServiceUnavailable, "wifi health service unavailable")
		return
	}
	neighbors, err := s.wifi.ScanNeighbors(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	res, err := s.wifi.GetHealth(r.Context(), strings.TrimSpace(r.URL.Query().Get("range")))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"neighbor_count": len(neighbors),
		"health":         res,
	})
}

func (s *Server) handleSilenceWiFiRecommendation(w http.ResponseWriter, r *http.Request) {
	var body struct {
		RecID    string `json:"rec_id"`
		Title    string `json:"title"`
		Category string `json:"category"`
		Reason   string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	body.RecID = strings.TrimSpace(body.RecID)
	body.Reason = strings.TrimSpace(body.Reason)
	if body.RecID == "" {
		writeError(w, http.StatusBadRequest, "rec_id is required")
		return
	}
	if body.Reason == "" {
		writeError(w, http.StatusBadRequest, "a reason is required to silence a recommendation")
		return
	}
	if err := s.store.SilenceWiFiRecommendation(r.Context(), store.SilencedWiFiRecommendation{
		RecID:    body.RecID,
		Title:    strings.TrimSpace(body.Title),
		Category: strings.TrimSpace(body.Category),
		Reason:   body.Reason,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "rec_id": body.RecID})
}

func (s *Server) handleUnsilenceWiFiRecommendation(w http.ResponseWriter, r *http.Request) {
	recID := strings.TrimSpace(r.PathValue("id"))
	if recID == "" {
		writeError(w, http.StatusBadRequest, "recommendation id is required")
		return
	}
	if err := s.store.UnsilenceWiFiRecommendation(r.Context(), recID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "rec_id": recID})
}

func (s *Server) handleSetupSSIDRoaming(w http.ResponseWriter, r *http.Request) {
	if s.wifi == nil {
		writeError(w, http.StatusServiceUnavailable, "wifi health service unavailable")
		return
	}
	var body struct {
		SSID string `json:"ssid"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	body.SSID = strings.TrimSpace(body.SSID)
	if body.SSID == "" {
		writeError(w, http.StatusBadRequest, "ssid is required")
		return
	}
	setupRes, err := s.wifi.SetupSSIDRoaming(r.Context(), body.SSID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	health, _ := s.wifi.GetHealth(r.Context(), strings.TrimSpace(r.URL.Query().Get("range")))
	writeJSON(w, http.StatusOK, map[string]any{
		"result": setupRes,
		"health": health,
	})
}
