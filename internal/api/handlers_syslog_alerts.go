package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jyeager/wrtpulse/internal/store"
)

// --- Syslog Listener & Settings ---

func (s *Server) handleGetSyslogListener(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.syslog.ListenerStatus(r.Context()))
}

func (s *Server) handleUpdateSyslogListener(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled         *bool `json:"enabled"`
		UDPEnabled      *bool `json:"udp_enabled"`
		TCPEnabled      *bool `json:"tcp_enabled"`
		Port            *int  `json:"port"`
		RateLimitPerSec *int  `json:"rate_limit_per_sec"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	cfg, err := s.store.GetSyslogSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if body.Enabled != nil {
		cfg.ListenerEnabled = *body.Enabled
	}
	if body.UDPEnabled != nil {
		cfg.ListenerUDPEnabled = *body.UDPEnabled
	}
	if body.TCPEnabled != nil {
		cfg.ListenerTCPEnabled = *body.TCPEnabled
	}
	if body.Port != nil {
		cfg.ListenerPort = *body.Port
	}
	if body.RateLimitPerSec != nil {
		cfg.RateLimitPerSec = *body.RateLimitPerSec
	}
	if _, err := s.store.SaveSyslogSettings(r.Context(), cfg); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.syslog.ReconcileListener(r.Context())
	writeJSON(w, http.StatusOK, s.syslog.ListenerStatus(r.Context()))
}

func (s *Server) handleGetSyslogSettings(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetSyslogSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleUpdateSyslogSettings(w http.ResponseWriter, r *http.Request) {
	var cfg store.SyslogSettings
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	saved, err := s.store.SaveSyslogSettings(r.Context(), cfg)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.syslog.ReconcileListener(r.Context())
	writeJSON(w, http.StatusOK, saved)
}

// --- External SSH Syslog Sources & Per-Node Files ---

func (s *Server) handleListSyslogSources(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListSyslogSources(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sources": list})
}

func (s *Server) handleCreateSyslogSource(w http.ResponseWriter, r *http.Request) {
	var in store.SyslogSourceInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	src, err := s.store.CreateSyslogSource(r.Context(), in)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, src)
}

func (s *Server) handleUpdateSyslogSource(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in store.SyslogSourceInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	src, err := s.store.UpdateSyslogSource(r.Context(), id, in)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "syslog source not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, src)
}

func (s *Server) handleDeleteSyslogSource(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.DeleteSyslogSource(r.Context(), id); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "syslog source not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleTestSyslogSource(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	files, err := s.syslog.TestSource(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "syslog source not found")
		return
	}
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error(), "files": []string{}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "files": files})
}

func (s *Server) handleDiscoverSyslogSourceFiles(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	res, err := s.syslog.DiscoverSourceFiles(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "syslog source not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSetSyslogNodeFile(w http.ResponseWriter, r *http.Request) {
	sourceID := r.PathValue("id")
	nodeID := r.PathValue("node_id")
	var body struct {
		FilePath string `json:"file_path"`
		Status   string `json:"status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if err := s.store.UpsertSyslogNodeFile(r.Context(), store.SyslogNodeFile{
		SourceID: sourceID,
		NodeID:   nodeID,
		FilePath: body.FilePath,
		Status:   body.Status,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	files, _ := s.store.ListSyslogNodeFiles(r.Context(), sourceID)
	writeJSON(w, http.StatusOK, map[string]any{"node_files": files})
}

// --- Syslog Host Aliases ---

func (s *Server) handleListSyslogAliases(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListSyslogHostAliases(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"aliases": list})
}

func (s *Server) handleCreateSyslogAlias(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Pattern string `json:"pattern"`
		NodeID  string `json:"node_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	a, err := s.store.CreateSyslogHostAlias(r.Context(), body.Pattern, body.NodeID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.syslog.InvalidateAttributionCache()
	writeJSON(w, http.StatusCreated, a)
}

func (s *Server) handleDeleteSyslogAlias(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.DeleteSyslogHostAlias(r.Context(), id); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "alias not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.syslog.InvalidateAttributionCache()
	w.WriteHeader(http.StatusNoContent)
}

// --- Log Explorer & Live Tail ---

func parseSyslogQueryFromRequest(r *http.Request) store.SyslogQuery {
	qs := r.URL.Query()
	q := store.SyslogQuery{
		Q:              qs.Get("q"),
		Regex:          qs.Get("regex"),
		Exclude:        qs.Get("exclude"),
		DeviceID:       qs.Get("device_id"),
		HideSelfSSH:    qs.Get("hide_self_ssh") == "true" || qs.Get("hide_self_ssh") == "1",
		IncludeUnowned: qs.Get("include_unassigned") == "true" || qs.Get("include_unassigned") == "1",
	}
	for _, raw := range qs["node_id"] {
		for _, part := range strings.Split(raw, ",") {
			p := strings.TrimSpace(part)
			if p == "unassigned" {
				q.IncludeUnowned = true
			} else if p != "" {
				q.NodeIDs = append(q.NodeIDs, p)
			}
		}
	}
	if raw := strings.TrimSpace(qs.Get("severity_max")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil {
			q.SeverityMax = &v
		}
	}
	for _, raw := range qs["severities"] {
		for _, part := range strings.Split(raw, ",") {
			if v, err := strconv.Atoi(strings.TrimSpace(part)); err == nil {
				q.Severities = append(q.Severities, v)
			}
		}
	}
	for _, raw := range qs["app_name"] {
		for _, part := range strings.Split(raw, ",") {
			if p := strings.TrimSpace(part); p != "" {
				q.AppNames = append(q.AppNames, p)
			}
		}
	}
	if rng := strings.TrimSpace(qs.Get("range")); rng != "" {
		now := time.Now().UTC()
		var d time.Duration
		switch rng {
		case "15m":
			d = 15 * time.Minute
		case "1h":
			d = time.Hour
		case "6h":
			d = 6 * time.Hour
		case "24h":
			d = 24 * time.Hour
		case "7d":
			d = 7 * 24 * time.Hour
		case "14d":
			d = 14 * 24 * time.Hour
		}
		if d > 0 {
			from := now.Add(-d)
			q.From = &from
		}
	}
	if rawFrom := strings.TrimSpace(qs.Get("from")); rawFrom != "" {
		if t, err := time.Parse(time.RFC3339, rawFrom); err == nil {
			q.From = &t
		}
	}
	if rawTo := strings.TrimSpace(qs.Get("to")); rawTo != "" {
		if t, err := time.Parse(time.RFC3339, rawTo); err == nil {
			q.To = &t
		}
	}
	if rawBefore := strings.TrimSpace(qs.Get("before_id")); rawBefore != "" {
		if v, err := strconv.ParseInt(rawBefore, 10, 64); err == nil && v > 0 {
			q.BeforeID = v
		}
	}
	if rawLimit := strings.TrimSpace(qs.Get("limit")); rawLimit != "" {
		if v, err := strconv.Atoi(rawLimit); err == nil && v > 0 {
			q.Limit = v
		}
	}
	return q
}

func (s *Server) handleQueryLogs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	q := parseSyslogQueryFromRequest(r)
	pageSize := q.Limit
	if pageSize <= 0 {
		pageSize = 50
	}
	if pageSize > 500 {
		pageSize = 500
	}
	q.Limit = pageSize + 1
	entries, err := s.store.QuerySyslogEntries(r.Context(), q)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	hasMore := false
	if len(entries) > pageSize {
		hasMore = true
		entries = entries[:pageSize]
	}
	var nextBeforeID int64
	if hasMore && len(entries) > 0 {
		nextBeforeID = entries[len(entries)-1].ID
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"entries":        entries,
		"has_more":       hasMore,
		"next_before_id": nextBeforeID,
	})
}

func (s *Server) handleLogsSummary(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	hours := 24
	if raw := strings.TrimSpace(r.URL.Query().Get("hours")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 && v <= 336 {
			hours = v
		}
	}
	sum, err := s.store.GetSyslogSummary(r.Context(), hours)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sum)
}

func (s *Server) handleLogsStream(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	q := parseSyslogQueryFromRequest(r)
	ch, unsub := s.syslog.SubscribeStream(r.Context(), q)
	defer unsub()

	_, _ = fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()

	keepalive := time.NewTicker(15 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-keepalive.C:
			_, _ = fmt.Fprint(w, ": keepalive\n\n")
			flusher.Flush()
		case entry, open := <-ch:
			if !open {
				return
			}
			b, err := json.Marshal(entry)
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
			flusher.Flush()
		}
	}
}

// --- Unified Alerting: Channels, Rules, Preview, Events ---

func (s *Server) handleListAlertChannels(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListAlertChannels(r.Context(), false)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"channels": list})
}

func (s *Server) handleCreateAlertChannel(w http.ResponseWriter, r *http.Request) {
	var ch store.AlertChannel
	if err := json.NewDecoder(r.Body).Decode(&ch); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	created, err := s.store.CreateAlertChannel(r.Context(), ch)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleUpdateAlertChannel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var ch store.AlertChannel
	if err := json.NewDecoder(r.Body).Decode(&ch); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	updated, err := s.store.UpdateAlertChannel(r.Context(), id, ch)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "channel not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteAlertChannel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.DeleteAlertChannel(r.Context(), id); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "channel not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleTestAlertChannel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	status, err := s.alerts.TestChannel(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "channel not found")
		return
	}
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "http_status": status, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "http_status": status})
}

func (s *Server) handleListAlertRules(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListAlertRules(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": list})
}

func (s *Server) handleCreateAlertRule(w http.ResponseWriter, r *http.Request) {
	var rule store.AlertRule
	if err := json.NewDecoder(r.Body).Decode(&rule); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	created, err := s.store.CreateAlertRule(r.Context(), rule)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleUpdateAlertRule(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var rule store.AlertRule
	if err := json.NewDecoder(r.Body).Decode(&rule); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	updated, err := s.store.UpdateAlertRule(r.Context(), id, rule)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "rule not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteAlertRule(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.DeleteAlertRule(r.Context(), id); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "rule not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handlePreviewAlertRule(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Condition map[string]any `json:"condition"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	res, err := s.alerts.PreviewSyslogRule(r.Context(), body.Condition)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleListAlertEvents(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	qs := r.URL.Query()
	limit := 100
	if raw := strings.TrimSpace(qs.Get("limit")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			limit = v
		}
	}
	list, err := s.store.ListAlertEvents(r.Context(), qs.Get("status"), qs.Get("severity"), qs.Get("rule_id"), limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": list})
}

func (s *Server) handleAckAlertEvent(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.AcknowledgeAlertEvent(r.Context(), id); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "alert event not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleResolveAlertEvent(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.ResolveAlertEvent(r.Context(), id); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "alert event not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
