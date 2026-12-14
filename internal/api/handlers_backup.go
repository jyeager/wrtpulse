package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jyeager/wrtpulse/internal/auth"
	"github.com/jyeager/wrtpulse/internal/backup"
	"github.com/jyeager/wrtpulse/internal/version"
)

func (s *Server) handleListBackupCategories(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"categories": backup.AllCategories,
	})
}

func (s *Server) handleExportBackup(w http.ResponseWriter, r *http.Request) {
	var opts backup.ExportOptions
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&opts); err != nil {
		writeError(w, http.StatusBadRequest, "invalid export options: "+err.Error())
		return
	}

	archiveBytes, err := backup.ExportArchive(r.Context(), s.store, opts)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	rc := auth.FromContext(r.Context())
	cats := opts.Categories
	if len(cats) == 0 {
		cats = backup.DefaultCategoryIDs()
	}
	_ = s.store.RecordAuditEvent(
		r.Context(),
		"backup_exported",
		rc.ClientIP.String(),
		string(rc.Zone),
		rc.UserEmail,
		fmt.Sprintf("key_mode=%s redacted=%v categories=%s bytes=%d", opts.KeyMode, opts.RedactSecrets, strings.Join(cats, ","), len(archiveBytes)),
	)

	filename := fmt.Sprintf("wrtpulse-backup-%s.wrtpulse-backup.enc", time.Now().UTC().Format("20060102-150405"))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(archiveBytes)
}

func (s *Server) handleDownloadSQLiteSnapshot(w http.ResponseWriter, r *http.Request) {
	tmpDir, err := os.MkdirTemp("", "wrtpulse-snap-*")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "create temp dir: "+err.Error())
		return
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	snapPath := filepath.Join(tmpDir, "wrtpulse-snapshot.db")
	if err := s.store.SnapshotToFile(r.Context(), snapPath); err != nil {
		writeError(w, http.StatusInternalServerError, "create SQLite snapshot: "+err.Error())
		return
	}
	f, err := os.Open(snapPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "open SQLite snapshot: "+err.Error())
		return
	}
	defer func() { _ = f.Close() }()

	rc := auth.FromContext(r.Context())
	_ = s.store.RecordAuditEvent(
		r.Context(),
		"backup_snapshot_downloaded",
		rc.ClientIP.String(),
		string(rc.Zone),
		rc.UserEmail,
		"sqlite hot snapshot downloaded",
	)

	filename := fmt.Sprintf("wrtpulse-snapshot-%s.db", time.Now().UTC().Format("20060102-150405"))
	w.Header().Set("Content-Type", "application/x-sqlite3")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, f)
}

func readBackupUpload(r *http.Request) (archiveBytes []byte, passphrase, sourceKey string, categories []string, confirm bool, err error) {
	if err := r.ParseMultipartForm(backup.MaxArchiveBytes); err != nil {
		return nil, "", "", nil, false, fmt.Errorf("parse multipart upload: %w", err)
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		return nil, "", "", nil, false, fmt.Errorf("missing backup file field: %w", err)
	}
	defer func() { _ = file.Close() }()

	data, err := io.ReadAll(io.LimitReader(file, backup.MaxArchiveBytes+1))
	if err != nil {
		return nil, "", "", nil, false, fmt.Errorf("read uploaded backup: %w", err)
	}
	if len(data) > backup.MaxArchiveBytes {
		return nil, "", "", nil, false, fmt.Errorf("backup file exceeds maximum allowed size (%d MiB)", backup.MaxArchiveBytes/(1024*1024))
	}

	passphrase = r.FormValue("passphrase")
	sourceKey = r.FormValue("source_master_key")
	if rawCats := strings.TrimSpace(r.FormValue("categories")); rawCats != "" {
		for _, part := range strings.Split(rawCats, ",") {
			if p := strings.TrimSpace(part); p != "" {
				categories = append(categories, p)
			}
		}
	}
	confirm = strings.EqualFold(strings.TrimSpace(r.FormValue("confirm")), "true")
	return data, passphrase, sourceKey, categories, confirm, nil
}

func (s *Server) handleInspectBackup(w http.ResponseWriter, r *http.Request) {
	data, passphrase, sourceKey, _, _, err := readBackupUpload(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	preview, err := backup.InspectArchive(r.Context(), s.store, data, passphrase, sourceKey)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	rc := auth.FromContext(r.Context())
	_ = s.store.RecordAuditEvent(
		r.Context(),
		"backup_inspected",
		rc.ClientIP.String(),
		string(rc.Zone),
		rc.UserEmail,
		fmt.Sprintf("schema=v%d key_mode=%s compatible=%v", preview.SchemaVersion, preview.KeyMode, preview.Compatible),
	)

	writeJSON(w, http.StatusOK, preview)
}

func (s *Server) handleRestoreBackup(w http.ResponseWriter, r *http.Request) {
	data, passphrase, sourceKey, categories, confirm, err := readBackupUpload(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !confirm {
		writeError(w, http.StatusBadRequest, "restore requires explicit confirm=true")
		return
	}

	safetyDir := ""
	if s.dataDir != "" {
		safetyDir = filepath.Join(s.dataDir, "backups")
	}

	res, err := backup.RestoreArchive(r.Context(), s.store, data, backup.RestoreOptions{
		Passphrase:      passphrase,
		SourceMasterKey: sourceKey,
		Categories:      categories,
		SafetyBackupDir: safetyDir,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	// Reload runtime services that cache settings/listeners where applicable.
	if s.syslog != nil {
		s.syslog.InvalidateAttributionCache()
		_ = s.syslog.ReconcileListener(r.Context())
	}

	rc := auth.FromContext(r.Context())
	_ = s.store.RecordAuditEvent(
		r.Context(),
		"backup_restored",
		rc.ClientIP.String(),
		string(rc.Zone),
		rc.UserEmail,
		fmt.Sprintf("categories=%s total_rows=%d redacted=%v", strings.Join(res.RestoredCategories, ","), res.TotalRows, res.Redacted),
	)

	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSystemVersion(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, version.Info())
}

func (s *Server) handleCheckGitHubUpdate(w http.ResponseWriter, r *http.Request) {
	info := version.Info()
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, "https://api.github.com/repos/jyeager/wrtpulse/commits/main", nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "wrtpulse/"+info.Version)

	client := &http.Client{Timeout: 8 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		writeError(w, http.StatusBadGateway, "failed to reach GitHub: "+err.Error())
		return
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("GitHub API returned status %d", resp.StatusCode))
		return
	}

	var gh struct {
		SHA     string `json:"sha"`
		HTMLURL string `json:"html_url"`
		Commit  struct {
			Message string `json:"message"`
			Author  struct {
				Date string `json:"date"`
			} `json:"author"`
		} `json:"commit"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 256*1024)).Decode(&gh); err != nil {
		writeError(w, http.StatusBadGateway, "parse GitHub response: "+err.Error())
		return
	}

	latestShort := gh.SHA
	if len(latestShort) > 7 {
		latestShort = latestShort[:7]
	}
	firstLine := strings.SplitN(strings.TrimSpace(gh.Commit.Message), "\n", 2)[0]
	curCommit := strings.TrimSpace(info.Commit)
	upToDate := curCommit != "" && curCommit != "unknown" && (strings.HasPrefix(gh.SHA, curCommit) || strings.HasPrefix(curCommit, latestShort))

	writeJSON(w, http.StatusOK, map[string]any{
		"current_version":  info.Version,
		"current_commit":   info.Commit,
		"latest_commit":    latestShort,
		"latest_message":   firstLine,
		"latest_date":      gh.Commit.Author.Date,
		"latest_url":       gh.HTMLURL,
		"update_available": !upToDate,
		"update_command":   "wrtpulse-update",
	})
}

type updateStatusPayload struct {
	State          string   `json:"state"` // idle | queued | fetching | snapshotting | pulling | rebuilding | verifying | completed | rolled_back | error
	Message        string   `json:"message,omitempty"`
	TargetRef      string   `json:"target_ref,omitempty"`
	RequestedBy    string   `json:"requested_by,omitempty"`
	StartedAt      string   `json:"started_at,omitempty"`
	UpdatedAt      string   `json:"updated_at,omitempty"`
	FromCommit     string   `json:"from_commit,omitempty"`
	ToCommit       string   `json:"to_commit,omitempty"`
	StepIndex      int      `json:"step_index,omitempty"`
	TotalSteps     int      `json:"total_steps,omitempty"`
	ProgressPct    int      `json:"progress_pct,omitempty"`
	LogTail        []string `json:"log_tail,omitempty"`
	WatcherActive  bool     `json:"watcher_active"`
	PendingRequest bool     `json:"pending_request"`
}

func readLogTailLines(path string, maxLines int) []string {
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return nil
	}
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	// Trim trailing empty lines.
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return lines
}

func (s *Server) readUpdateStatus() updateStatusPayload {
	out := updateStatusPayload{State: "idle", TotalSteps: 6}
	if s.dataDir == "" {
		return out
	}
	if _, err := os.Stat(filepath.Join(s.dataDir, ".updater-watcher-active")); err == nil {
		out.WatcherActive = true
	}
	if _, err := os.Stat(filepath.Join(s.dataDir, ".update-request.json")); err == nil {
		out.PendingRequest = true
	}
	raw, err := os.ReadFile(filepath.Join(s.dataDir, ".update-status.json"))
	if err == nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, &out)
		if _, err := os.Stat(filepath.Join(s.dataDir, ".updater-watcher-active")); err == nil {
			out.WatcherActive = true
		}
		if _, err := os.Stat(filepath.Join(s.dataDir, ".update-request.json")); err == nil {
			out.PendingRequest = true
		}
	}
	if out.TotalSteps == 0 {
		out.TotalSteps = 6
	}
	out.LogTail = readLogTailLines(filepath.Join(s.dataDir, ".update.log"), 30)
	return out
}

func (s *Server) handleGetUpdateStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, s.readUpdateStatus())
}

func (s *Server) handleTriggerUpdate(w http.ResponseWriter, r *http.Request) {
	if s.dataDir == "" {
		writeError(w, http.StatusInternalServerError, "data directory is not configured")
		return
	}
	var body struct {
		Confirm bool   `json:"confirm"`
		Ref     string `json:"ref"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}
	if !body.Confirm {
		writeError(w, http.StatusBadRequest, "trigger-update requires confirm=true")
		return
	}
	targetRef := strings.TrimSpace(body.Ref)
	if targetRef == "" {
		targetRef = "main"
	}
	// Reject shell metacharacters in ref.
	for _, ch := range targetRef {
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '.' || ch == '-' || ch == '_' || ch == '/') {
			writeError(w, http.StatusBadRequest, "invalid git ref characters")
			return
		}
	}

	rc := auth.FromContext(r.Context())
	now := time.Now().UTC().Format(time.RFC3339)
	info := version.Info()

	status := updateStatusPayload{
		State:          "queued",
		Message:        "Update queued — waiting for host wrtpulse-updater service to begin…",
		TargetRef:      targetRef,
		RequestedBy:    rc.UserEmail,
		StartedAt:      now,
		UpdatedAt:      now,
		FromCommit:     info.Commit,
		StepIndex:      1,
		TotalSteps:     6,
		ProgressPct:    10,
		WatcherActive:  s.readUpdateStatus().WatcherActive,
		PendingRequest: true,
	}
	_ = os.WriteFile(filepath.Join(s.dataDir, ".update.log"), []byte(fmt.Sprintf("[%s] Update requested by %s (ref=%s, current=%s)\n", now, rc.UserEmail, targetRef, info.Commit)), 0o644)
	statusBytes, _ := json.MarshalIndent(status, "", "  ")
	if err := os.WriteFile(filepath.Join(s.dataDir, ".update-status.json"), statusBytes, 0o600); err != nil {
		writeError(w, http.StatusInternalServerError, "write update status: "+err.Error())
		return
	}

	reqPayload := map[string]any{
		"requested_at": now,
		"requested_by": rc.UserEmail,
		"target_ref":   targetRef,
		"from_commit":  info.Commit,
	}
	reqBytes, _ := json.MarshalIndent(reqPayload, "", "  ")
	if err := os.WriteFile(filepath.Join(s.dataDir, ".update-request.json"), reqBytes, 0o600); err != nil {
		writeError(w, http.StatusInternalServerError, "write update request: "+err.Error())
		return
	}

	_ = s.store.RecordAuditEvent(
		r.Context(),
		"system_update_triggered",
		rc.ClientIP.String(),
		string(rc.Zone),
		rc.UserEmail,
		fmt.Sprintf("target_ref=%s from_commit=%s watcher_active=%v", targetRef, info.Commit, status.WatcherActive),
	)

	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusAccepted, status)
}
