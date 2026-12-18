package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jyeager/wrtpulse/internal/auth"
	"github.com/jyeager/wrtpulse/internal/store"
)

func (s *Server) handleListDevices(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := store.DeviceFilter{
		Query:           strings.TrimSpace(q.Get("q")),
		Statuses:        splitCSVParam(q.Get("status")),
		IncludeArchived: q.Get("include_archived") == "1" || strings.EqualFold(q.Get("include_archived"), "true"),
		ArchivedOnly:    q.Get("archived_only") == "1" || strings.EqualFold(q.Get("archived_only"), "true"),
		ConnectionTypes: splitCSVParam(q.Get("connection_type")),
		SSIDs:           splitCSVParam(q.Get("ssid")),
		Bands:           splitCSVParam(q.Get("band")),
		NodeIDs:         splitCSVParam(q.Get("node_id")),
		AddressModes:    splitCSVParam(q.Get("address_mode")),
		Vendors:         splitCSVParam(q.Get("vendor")),
		Categories:      splitCSVParam(q.Get("category")),
		RandomizedOnly:  q.Get("randomized_mac") == "1" || strings.EqualFold(q.Get("randomized_mac"), "true"),
		MultiMACOnly:    q.Get("multi_mac") == "1" || strings.EqualFold(q.Get("multi_mac"), "true"),
		Sort:            strings.TrimSpace(q.Get("sort")),
		Order:           strings.TrimSpace(q.Get("order")),
	}
	for _, rawVID := range splitCSVParam(q.Get("vlan_id")) {
		if v, err := strconv.Atoi(rawVID); err == nil {
			filter.VLANIDs = append(filter.VLANIDs, v)
		}
	}
	if raw := strings.TrimSpace(q.Get("first_seen_after")); raw != "" {
		if t, err := parseTimeParam(raw); err == nil {
			filter.FirstSeenAfter = &t
		}
	}
	if raw := strings.TrimSpace(q.Get("last_seen_after")); raw != "" {
		if t, err := parseTimeParam(raw); err == nil {
			filter.LastSeenAfter = &t
		}
	}
	if w := strings.ToLower(strings.TrimSpace(q.Get("watched"))); w == "true" || w == "1" {
		filter.WatchedOnly = true
	}

	devs, archivedTotal, err := s.store.ListDevices(r.Context(), filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"devices":        devs,
		"archived_count": archivedTotal,
	})
}

func (s *Server) handleSuggestWatchedDevices(w http.ResponseWriter, r *http.Request) {
	limit := 8
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 && v <= 50 {
			limit = v
		}
	}
	suggestions, err := s.store.SuggestWatchedDevices(r.Context(), limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"suggestions": suggestions,
	})
}

func (s *Server) handleGetDevice(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	dev, err := s.store.GetDevice(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	pathRes, _ := s.devices.ComputeWANPath(r.Context(), id)
	writeJSON(w, http.StatusOK, map[string]any{
		"device": dev,
		"path":   pathRes,
	})
}

func (s *Server) handlePatchDevice(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var upd store.DeviceUpdateInput
	if err := json.NewDecoder(r.Body).Decode(&upd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	dev, err := s.store.UpdateDevice(r.Context(), id, upd)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, dev)
}

func (s *Server) handleDeleteDevice(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	err := s.store.DeleteDevice(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleMergeDevices(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TargetID  string   `json:"target_id"`
		SourceIDs []string `json:"source_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	merged, err := s.store.MergeDevices(r.Context(), req.TargetID, req.SourceIDs)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "target device not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, merged)
}

func (s *Server) handleSplitDevice(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		DeviceInterfaceID string `json:"device_interface_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	created, err := s.store.SplitDeviceInterface(r.Context(), id, req.DeviceInterfaceID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "device interface not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleDevicePath(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	res, err := s.devices.ComputeWANPath(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDeviceTrafficStream(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := s.store.GetDevice(r.Context(), id); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	ch, unsub := s.devices.SubscribeTraffic(r.Context(), id)
	defer unsub()

	for {
		select {
		case <-r.Context().Done():
			return
		case sample, open := <-ch:
			if !open {
				return
			}
			b, err := json.Marshal(sample)
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
			flusher.Flush()
		}
	}
}

func (s *Server) handleSyncDevices(w http.ResponseWriter, r *http.Request) {
	res, err := s.devices.SyncNow(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleListMergeSuggestions(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListPendingMergeSuggestions(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleDismissMergeSuggestion(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	err := s.store.DismissMergeSuggestion(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "suggestion not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleOUIStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.devices.OUI().Status())
}

func (s *Server) handleOUIDownload(w http.ResponseWriter, r *http.Request) {
	st, err := s.devices.OUI().DownloadLatest(r.Context())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	updated, _ := s.store.BackfillOUIVendors(r.Context(), s.devices.OUI().Lookup)
	writeJSON(w, http.StatusOK, map[string]any{
		"status":             st,
		"backfilled_devices": updated,
	})
}

func (s *Server) handleOUIUpload(w http.ResponseWriter, r *http.Request) {
	var reader = r.Body
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		if err := r.ParseMultipartForm(26 << 20); err != nil {
			writeError(w, http.StatusBadRequest, "failed to parse upload: "+err.Error())
			return
		}
		f, _, err := r.FormFile("file")
		if err != nil {
			writeError(w, http.StatusBadRequest, "missing multipart field 'file'")
			return
		}
		defer func() { _ = f.Close() }()
		reader = f
	}
	st, err := s.devices.OUI().Upload(reader)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	updated, _ := s.store.BackfillOUIVendors(r.Context(), s.devices.OUI().Lookup)
	writeJSON(w, http.StatusOK, map[string]any{
		"status":             st,
		"backfilled_devices": updated,
	})
}

func (s *Server) handleGetDeviceSettings(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetDeviceSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleUpdateDeviceSettings(w http.ResponseWriter, r *http.Request) {
	var cfg store.DeviceSettings
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	saved, err := s.store.SaveDeviceSettings(r.Context(), cfg)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleUsageTrackerStatus(w http.ResponseWriter, r *http.Request) {
	force := r.URL.Query().Get("refresh") == "1" || r.URL.Query().Get("refresh") == "true"
	writeJSON(w, http.StatusOK, s.devices.GetUsageTrackerStatus(r.Context(), force))
}

func (s *Server) handleInstallNLBWMon(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Confirm bool `json:"confirm"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !body.Confirm {
		writeError(w, http.StatusBadRequest, "explicit confirmation (confirm: true) is required to install nlbwmon on the router")
		return
	}
	res, err := s.devices.InstallNLBWMon(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	rc := auth.FromContext(r.Context())
	_ = s.store.RecordAuditEvent(
		r.Context(),
		"nlbwmon_installed",
		rc.ClientIP.String(),
		string(rc.Zone),
		rc.UserEmail,
		fmt.Sprintf("gateway=%s running=%v", res.Status.GatewayNodeName, res.Running),
	)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDeviceTrafficHistory(w http.ResponseWriter, r *http.Request) {
	deviceID := r.PathValue("id")
	rangeStr := r.URL.Query().Get("range")
	if rangeStr == "" {
		rangeStr = "12h"
	}
	res, err := s.devices.GetDeviceTrafficHistory(r.Context(), deviceID, rangeStr)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, res)
}

func splitCSVParam(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func parseTimeParam(raw string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.UTC(), nil
	}
	// Support relative shorthand like "24h", "7d", "30d".
	s := strings.ToLower(strings.TrimSpace(raw))
	if strings.HasSuffix(s, "d") {
		if n, err := strconv.Atoi(strings.TrimSuffix(s, "d")); err == nil && n > 0 {
			return time.Now().UTC().Add(-time.Duration(n) * 24 * time.Hour), nil
		}
	}
	if d, err := time.ParseDuration(s); err == nil && d > 0 {
		return time.Now().UTC().Add(-d), nil
	}
	return time.Time{}, fmt.Errorf("invalid time parameter %q", raw)
}
