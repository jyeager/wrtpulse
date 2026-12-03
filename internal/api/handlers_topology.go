package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jyeager/wrtpulse/internal/store"
)

func (s *Server) handleListTopologyDevices(w http.ResponseWriter, r *http.Request) {
	devices, err := s.store.ListTopologyDevices(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list topology devices")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": devices})
}

func (s *Server) handleCreateTopologyDevice(w http.ResponseWriter, r *http.Request) {
	var in store.TopologyDeviceInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	dev, err := s.store.CreateTopologyDevice(r.Context(), in)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, dev)
}

func (s *Server) handleUpdateTopologyDevice(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in store.TopologyDeviceInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	dev, err := s.store.UpdateTopologyDevice(r.Context(), id, in)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "topology device not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, dev)
}

func (s *Server) handleDeleteTopologyDevice(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	err := s.store.DeleteTopologyDevice(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "topology device not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete topology device")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListTopologyLinks(w http.ResponseWriter, r *http.Request) {
	links, err := s.store.ListTopologyLinks(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list topology links")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"links": links})
}

func (s *Server) handleCreateTopologyLink(w http.ResponseWriter, r *http.Request) {
	var in store.TopologyLinkInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	in.ManualOverride = true
	if in.Confidence == "" {
		in.Confidence = "manual"
	}
	link, err := s.store.CreateTopologyLink(r.Context(), in)
	var conflictErr *store.PortConflictError
	if errors.As(err, &conflictErr) {
		writeJSON(w, http.StatusConflict, conflictErr)
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, link)
}

func (s *Server) handleUpdateTopologyLink(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in store.TopologyLinkInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	in.ManualOverride = true
	link, err := s.store.UpdateTopologyLink(r.Context(), id, in)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "topology link not found")
		return
	}
	var conflictErr *store.PortConflictError
	if errors.As(err, &conflictErr) {
		writeJSON(w, http.StatusConflict, conflictErr)
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, link)
}

func (s *Server) handleDeleteTopologyLink(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	err := s.store.DeleteTopologyLink(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "topology link not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete topology link")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleInsertIntermediateDevice(w http.ResponseWriter, r *http.Request) {
	linkID := r.PathValue("id")
	var body struct {
		DeviceID string `json:"device_id"`
		Medium   string `json:"medium"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	links, err := s.store.InsertIntermediateDevice(r.Context(), linkID, body.DeviceID, body.Medium)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "link or device not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"links": links})
}

func (s *Server) handleSaveTopologyLayout(w http.ResponseWriter, r *http.Request) {
	var body struct {
		RosterSignature string                            `json:"roster_signature"`
		Positions       map[string]store.TopologyPosition `json:"positions"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	layout, err := s.store.SaveTopologyLayout(r.Context(), body.RosterSignature, body.Positions)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save topology layout")
		return
	}
	writeJSON(w, http.StatusOK, layout)
}

func (s *Server) handleClearTopologyLayout(w http.ResponseWriter, r *http.Request) {
	if err := s.store.ClearTopologyLayout(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to reset topology layout")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
