package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/jyeager/wrtpulse/internal/speedtest"
)

func (s *Server) handleGetSpeedTestHistory(w http.ResponseWriter, r *http.Request) {
	if s.speedtest == nil {
		writeError(w, http.StatusServiceUnavailable, "speedtest service unavailable")
		return
	}
	rangeStr := strings.TrimSpace(r.URL.Query().Get("range"))
	if rangeStr == "" {
		rangeStr = "7d"
	}
	res, err := s.speedtest.GetHistory(r.Context(), rangeStr)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleRunSpeedTest(w http.ResponseWriter, r *http.Request) {
	if s.speedtest == nil {
		writeError(w, http.StatusServiceUnavailable, "speedtest service unavailable")
		return
	}
	rec, err := s.speedtest.RunTest(r.Context(), "manual")
	if err != nil {
		if errors.Is(err, speedtest.ErrAlreadyRunning) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	hist, _ := s.speedtest.GetHistory(r.Context(), strings.TrimSpace(r.URL.Query().Get("range")))
	writeJSON(w, http.StatusOK, map[string]any{
		"result":  rec,
		"history": hist,
	})
}

func (s *Server) handleUpdateSpeedTestSchedule(w http.ResponseWriter, r *http.Request) {
	if s.speedtest == nil {
		writeError(w, http.StatusServiceUnavailable, "speedtest service unavailable")
		return
	}
	var body struct {
		Enabled       bool `json:"enabled"`
		IntervalHours int  `json:"interval_hours"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	cfg, err := s.speedtest.SetSchedule(r.Context(), body.Enabled, body.IntervalHours)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"schedule": cfg,
	})
}
