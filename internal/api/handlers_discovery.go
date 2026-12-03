package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jyeager/wrtpulse/internal/store"
)

func (s *Server) handleTestNode(w http.ResponseWriter, r *http.Request) {
	if s.discovery == nil {
		writeError(w, http.StatusServiceUnavailable, "discovery service not initialized")
		return
	}
	id := r.PathValue("id")
	res, err := s.discovery.TestNode(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	}
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"reachable":  false,
			"latency_ms": res.LatencyMS,
			"error":      err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDiscoverNode(w http.ResponseWriter, r *http.Request) {
	if s.discovery == nil {
		writeError(w, http.StatusServiceUnavailable, "discovery service not initialized")
		return
	}
	id := r.PathValue("id")
	res, err := s.discovery.DiscoverNode(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	}
	if err != nil {
		writeJSON(w, http.StatusBadGateway, res)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDiscoverAll(w http.ResponseWriter, r *http.Request) {
	if s.discovery == nil {
		writeError(w, http.StatusServiceUnavailable, "discovery service not initialized")
		return
	}
	results, err := s.discovery.DiscoverAll(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}

func (s *Server) handleEnableConntrackAcct(w http.ResponseWriter, r *http.Request) {
	if s.discovery == nil {
		writeError(w, http.StatusServiceUnavailable, "discovery service not initialized")
		return
	}
	id := r.PathValue("id")
	var body struct {
		Persist bool `json:"persist"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body)

	err := s.discovery.EnableConntrackAcct(r.Context(), id, body.Persist)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled": true,
		"persist": body.Persist,
	})
}

func (s *Server) handleListVLANs(w http.ResponseWriter, r *http.Request) {
	vlans, err := s.store.ListVLANs(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list vlans")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"vlans": vlans})
}

func (s *Server) handleUpdateVLANTrust(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		TrustedInternal bool `json:"trusted_internal"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	err := s.store.UpdateVLANTrust(r.Context(), id, body.TrustedInternal)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "vlan not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update vlan trust")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "trusted_internal": body.TrustedInternal})
}

func (s *Server) handleListDHCP(w http.ResponseWriter, r *http.Request) {
	servers, err := s.store.ListDHCPServers(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list dhcp servers")
		return
	}
	pools, err := s.store.ListDHCPPools(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list dhcp pools")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"servers": servers,
		"pools":   pools,
	})
}

func (s *Server) handleUpdateDHCPServer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Expected bool   `json:"expected"`
		Notes    string `json:"notes"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	updated, err := s.store.UpdateDHCPServer(r.Context(), id, body.Expected, body.Notes)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "dhcp server not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update dhcp server")
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleListWireless(w http.ResponseWriter, r *http.Request) {
	radios, err := s.store.ListWirelessRadios(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list wireless radios")
		return
	}
	vifs, err := s.store.ListWirelessVIFs(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list wireless vifs")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"radios": radios,
		"vifs":   vifs,
	})
}

func (s *Server) handleListChanges(w http.ResponseWriter, r *http.Request) {
	changes, err := s.store.ListEnvironmentChanges(r.Context(), 50)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list environment changes")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"changes": changes})
}
