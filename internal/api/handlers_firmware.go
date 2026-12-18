package api

import (
	"net/http"
)

func (s *Server) handleGetFirmwareStatus(w http.ResponseWriter, r *http.Request) {
	if s.firmware == nil {
		writeError(w, http.StatusServiceUnavailable, "firmware service unavailable")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, s.firmware.GetStatus(r.Context()))
}

func (s *Server) handleCheckFirmwareUpdates(w http.ResponseWriter, r *http.Request) {
	if s.firmware == nil {
		writeError(w, http.StatusServiceUnavailable, "firmware service unavailable")
		return
	}
	res, err := s.firmware.CheckNow(r.Context())
	if err != nil {
		writeJSON(w, http.StatusOK, res)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, res)
}
