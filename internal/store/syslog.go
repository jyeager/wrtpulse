package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strings"
	"sync"
	"time"
)

var (
	localIPsOnce sync.Once
	localIPsList []string
)

// LocalHostIPs returns non-loopback IPv4/IPv6 addresses of the wrtpulse host.
func LocalHostIPs() []string {
	localIPsOnce.Do(func() {
		addrs, err := net.InterfaceAddrs()
		if err != nil {
			return
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok || ipNet.IP == nil || ipNet.IP.IsLoopback() {
				continue
			}
			localIPsList = append(localIPsList, strings.ToLower(ipNet.IP.String()))
		}
	})
	return localIPsList
}

// IsSelfSSHNoise reports whether a syslog entry is routine dropbear/sshd connect,
// auth-succeeded, or normal-exit chatter originating from wrtpulse's own host IP.
// Failed SSH authentication attempts are NEVER suppressed.
func IsSelfSSHNoise(appName, message string) bool {
	app := strings.ToLower(appName)
	if !strings.Contains(app, "dropbear") && !strings.Contains(app, "sshd") {
		return false
	}
	lower := strings.ToLower(message)
	isRoutine := strings.Contains(lower, "child connection from") ||
		strings.Contains(lower, "password auth succeeded") ||
		strings.Contains(lower, "pubkey auth succeeded") ||
		strings.Contains(lower, "exited normally") ||
		strings.Contains(lower, "accepted password for") ||
		strings.Contains(lower, "accepted publickey for") ||
		strings.Contains(lower, "disconnected from user") ||
		strings.Contains(lower, "pam_unix(sshd:session)")
	if !isRoutine {
		return false
	}
	for _, ip := range LocalHostIPs() {
		if strings.Contains(lower, ip) {
			return true
		}
	}
	return false
}

type scanner interface {
	Scan(dest ...any) error
}

// DefaultSyslogSettings returns safe PRD 0004 defaults (direct listener OFF by default).
func DefaultSyslogSettings() SyslogSettings {
	return SyslogSettings{
		ListenerEnabled:    false,
		ListenerUDPEnabled: true,
		ListenerTCPEnabled: true,
		ListenerPort:       5514,
		RateLimitPerSec:    500,
		RetentionDays:      14,
		MaxRows:            500000,
		QuietHoursEnabled:  false,
		QuietHoursStart:    "22:00",
		QuietHoursEnd:      "07:00",
		QuietAllowCritical: true,
	}
}

// GetSyslogSettings loads persisted syslog & quiet-hours settings or PRD 0004 defaults.
func (s *Store) GetSyslogSettings(ctx context.Context) (SyslogSettings, error) {
	var (
		cfg                                         SyslogSettings
		en, udp, tcp, quietEn, quietCrit            int
		updatedAt                                   string
	)
	err := s.db.QueryRowContext(ctx, `
SELECT listener_enabled, listener_udp_enabled, listener_tcp_enabled, listener_port,
       rate_limit_per_sec, retention_days, max_rows,
       quiet_hours_enabled, quiet_hours_start, quiet_hours_end, quiet_allow_critical, updated_at
FROM syslog_settings WHERE id = 1`).Scan(
		&en, &udp, &tcp, &cfg.ListenerPort,
		&cfg.RateLimitPerSec, &cfg.RetentionDays, &cfg.MaxRows,
		&quietEn, &cfg.QuietHoursStart, &cfg.QuietHoursEnd, &quietCrit, &updatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultSyslogSettings(), nil
	}
	if err != nil {
		return SyslogSettings{}, fmt.Errorf("get syslog_settings: %w", err)
	}
	cfg.ListenerEnabled = en != 0
	cfg.ListenerUDPEnabled = udp != 0
	cfg.ListenerTCPEnabled = tcp != 0
	cfg.QuietHoursEnabled = quietEn != 0
	cfg.QuietAllowCritical = quietCrit != 0
	cfg.UpdatedAt = parseTime(updatedAt)
	return cfg, nil
}

// SaveSyslogSettings validates and persists syslog listener, retention, and quiet-hours settings.
func (s *Store) SaveSyslogSettings(ctx context.Context, cfg SyslogSettings) (SyslogSettings, error) {
	if cfg.ListenerPort <= 0 || cfg.ListenerPort > 65535 {
		cfg.ListenerPort = 5514
	}
	if cfg.RateLimitPerSec < 10 {
		cfg.RateLimitPerSec = 10
	}
	if cfg.RateLimitPerSec > 50000 {
		cfg.RateLimitPerSec = 50000
	}
	if cfg.RetentionDays < 1 {
		cfg.RetentionDays = 1
	}
	if cfg.RetentionDays > 365 {
		cfg.RetentionDays = 365
	}
	if cfg.MaxRows < 1000 {
		cfg.MaxRows = 1000
	}
	if cfg.MaxRows > 5000000 {
		cfg.MaxRows = 5000000
	}
	if strings.TrimSpace(cfg.QuietHoursStart) == "" {
		cfg.QuietHoursStart = "22:00"
	}
	if strings.TrimSpace(cfg.QuietHoursEnd) == "" {
		cfg.QuietHoursEnd = "07:00"
	}
	now := time.Now().UTC()
	cfg.UpdatedAt = now

	_, err := s.db.ExecContext(ctx, `
INSERT INTO syslog_settings (
	id, listener_enabled, listener_udp_enabled, listener_tcp_enabled, listener_port,
	rate_limit_per_sec, retention_days, max_rows,
	quiet_hours_enabled, quiet_hours_start, quiet_hours_end, quiet_allow_critical, updated_at
) VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	listener_enabled = excluded.listener_enabled,
	listener_udp_enabled = excluded.listener_udp_enabled,
	listener_tcp_enabled = excluded.listener_tcp_enabled,
	listener_port = excluded.listener_port,
	rate_limit_per_sec = excluded.rate_limit_per_sec,
	retention_days = excluded.retention_days,
	max_rows = excluded.max_rows,
	quiet_hours_enabled = excluded.quiet_hours_enabled,
	quiet_hours_start = excluded.quiet_hours_start,
	quiet_hours_end = excluded.quiet_hours_end,
	quiet_allow_critical = excluded.quiet_allow_critical,
	updated_at = excluded.updated_at`,
		boolToInt(cfg.ListenerEnabled), boolToInt(cfg.ListenerUDPEnabled), boolToInt(cfg.ListenerTCPEnabled),
		cfg.ListenerPort, cfg.RateLimitPerSec, cfg.RetentionDays, cfg.MaxRows,
		boolToInt(cfg.QuietHoursEnabled), cfg.QuietHoursStart, cfg.QuietHoursEnd,
		boolToInt(cfg.QuietAllowCritical), formatTime(now),
	)
	if err != nil {
		return SyslogSettings{}, fmt.Errorf("save syslog_settings: %w", err)
	}
	return cfg, nil
}

// ListSyslogSources returns all configured external SSH syslog servers with their per-node file mappings.
func (s *Store) ListSyslogSources(ctx context.Context) ([]SyslogSource, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, name, host, port, username, auth_method, password_enc, ssh_key_enc,
       ssh_host_key_fingerprint, base_dir, file_pattern, poll_interval_sec,
       enabled, last_status, last_error, last_sync_at, created_at, updated_at
FROM syslog_sources ORDER BY name ASC`)
	if err != nil {
		return nil, err
	}
	sources := make([]SyslogSource, 0)
	for rows.Next() {
		src, err := scanSyslogSource(rows)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		sources = append(sources, src)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for i := range sources {
		files, err := s.ListSyslogNodeFiles(ctx, sources[i].ID)
		if err == nil {
			sources[i].NodeFiles = files
		}
	}
	return sources, nil
}

// GetSyslogSource returns a single external SSH syslog server by ID.
func (s *Store) GetSyslogSource(ctx context.Context, id string) (SyslogSource, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT id, name, host, port, username, auth_method, password_enc, ssh_key_enc,
       ssh_host_key_fingerprint, base_dir, file_pattern, poll_interval_sec,
       enabled, last_status, last_error, last_sync_at, created_at, updated_at
FROM syslog_sources WHERE id = ?`, id)
	src, err := scanSyslogSource(row)
	if errors.Is(err, sql.ErrNoRows) {
		return SyslogSource{}, ErrNotFound
	}
	if err != nil {
		return SyslogSource{}, err
	}
	src.NodeFiles, _ = s.ListSyslogNodeFiles(ctx, src.ID)
	return src, nil
}

func scanSyslogSource(sc scanner) (SyslogSource, error) {
	var (
		src              SyslogSource
		passEnc, keyEnc  string
		enabled          int
		lastSync         sql.NullString
		created, updated string
	)
	if err := sc.Scan(
		&src.ID, &src.Name, &src.Host, &src.Port, &src.Username, &src.AuthMethod,
		&passEnc, &keyEnc, &src.SSHHostKeyFingerprint, &src.BaseDir, &src.FilePattern,
		&src.PollIntervalSec, &enabled, &src.LastStatus, &src.LastError, &lastSync,
		&created, &updated,
	); err != nil {
		return SyslogSource{}, err
	}
	src.HasPassword = passEnc != ""
	src.HasSSHKey = keyEnc != ""
	src.Enabled = enabled != 0
	if lastSync.Valid && lastSync.String != "" {
		t := parseTime(lastSync.String)
		src.LastSyncAt = &t
	}
	src.CreatedAt = parseTime(created)
	src.UpdatedAt = parseTime(updated)
	return src, nil
}

// GetSyslogSourceCredentials decrypts SSH credentials for an external syslog source.
func (s *Store) GetSyslogSourceCredentials(ctx context.Context, id string) (NodeCredentials, error) {
	var username, passEnc, keyEnc string
	err := s.db.QueryRowContext(ctx, `SELECT username, password_enc, ssh_key_enc FROM syslog_sources WHERE id = ?`, id).Scan(&username, &passEnc, &keyEnc)
	if errors.Is(err, sql.ErrNoRows) {
		return NodeCredentials{}, ErrNotFound
	}
	if err != nil {
		return NodeCredentials{}, err
	}
	creds := NodeCredentials{Username: username}
	if passEnc != "" {
		p, err := s.cipher.Decrypt(passEnc)
		if err != nil {
			return NodeCredentials{}, fmt.Errorf("decrypt syslog source password: %w", err)
		}
		creds.Password = p
	}
	if keyEnc != "" {
		k, err := s.cipher.Decrypt(keyEnc)
		if err != nil {
			return NodeCredentials{}, fmt.Errorf("decrypt syslog source ssh key: %w", err)
		}
		creds.SSHKey = k
	}
	return creds, nil
}

// CreateSyslogSource creates a new external SSH syslog server source.
func (s *Store) CreateSyslogSource(ctx context.Context, in SyslogSourceInput) (SyslogSource, error) {
	if strings.TrimSpace(in.Host) == "" || strings.TrimSpace(in.Username) == "" {
		return SyslogSource{}, fmt.Errorf("host and username are required")
	}
	if strings.TrimSpace(in.Name) == "" {
		in.Name = in.Host
	}
	if in.Port <= 0 {
		in.Port = 22
	}
	if in.AuthMethod == "" {
		in.AuthMethod = "password"
	}
	if strings.TrimSpace(in.BaseDir) == "" {
		in.BaseDir = "/var/log/openwrt"
	}
	if strings.TrimSpace(in.FilePattern) == "" {
		in.FilePattern = "{hostname}.log"
	}
	if in.PollIntervalSec < 5 {
		in.PollIntervalSec = 10
	}

	var passEnc, keyEnc string
	var err error
	if in.Password != "" {
		if passEnc, err = s.cipher.Encrypt(in.Password); err != nil {
			return SyslogSource{}, err
		}
	}
	if in.SSHKey != "" {
		if keyEnc, err = s.cipher.Encrypt(in.SSHKey); err != nil {
			return SyslogSource{}, err
		}
	}

	id := newID("syssrc")
	now := time.Now().UTC()
	_, err = s.db.ExecContext(ctx, `
INSERT INTO syslog_sources (
	id, name, host, port, username, auth_method, password_enc, ssh_key_enc,
	base_dir, file_pattern, poll_interval_sec, enabled, last_status, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'pending', ?, ?)`,
		id, strings.TrimSpace(in.Name), strings.TrimSpace(in.Host), in.Port,
		strings.TrimSpace(in.Username), in.AuthMethod, passEnc, keyEnc,
		strings.TrimSpace(in.BaseDir), strings.TrimSpace(in.FilePattern),
		in.PollIntervalSec, boolToInt(in.Enabled), formatTime(now), formatTime(now),
	)
	if err != nil {
		return SyslogSource{}, err
	}
	return s.GetSyslogSource(ctx, id)
}

// UpdateSyslogSource updates an external SSH syslog server source, preserving existing secrets if omitted.
func (s *Store) UpdateSyslogSource(ctx context.Context, id string, in SyslogSourceInput) (SyslogSource, error) {
	var curPass, curKey string
	err := s.db.QueryRowContext(ctx, `SELECT password_enc, ssh_key_enc FROM syslog_sources WHERE id = ?`, id).Scan(&curPass, &curKey)
	if errors.Is(err, sql.ErrNoRows) {
		return SyslogSource{}, ErrNotFound
	}
	if err != nil {
		return SyslogSource{}, err
	}
	if in.Password != "" {
		if curPass, err = s.cipher.Encrypt(in.Password); err != nil {
			return SyslogSource{}, err
		}
	}
	if in.SSHKey != "" {
		if curKey, err = s.cipher.Encrypt(in.SSHKey); err != nil {
			return SyslogSource{}, err
		}
	}
	if in.Port <= 0 {
		in.Port = 22
	}
	if in.PollIntervalSec < 5 {
		in.PollIntervalSec = 10
	}
	if strings.TrimSpace(in.BaseDir) == "" {
		in.BaseDir = "/var/log/openwrt"
	}
	if strings.TrimSpace(in.FilePattern) == "" {
		in.FilePattern = "{hostname}.log"
	}
	now := time.Now().UTC()
	_, err = s.db.ExecContext(ctx, `
UPDATE syslog_sources SET
	name = ?, host = ?, port = ?, username = ?, auth_method = ?,
	password_enc = ?, ssh_key_enc = ?, base_dir = ?, file_pattern = ?,
	poll_interval_sec = ?, enabled = ?, updated_at = ?
WHERE id = ?`,
		strings.TrimSpace(in.Name), strings.TrimSpace(in.Host), in.Port,
		strings.TrimSpace(in.Username), in.AuthMethod, curPass, curKey,
		strings.TrimSpace(in.BaseDir), strings.TrimSpace(in.FilePattern),
		in.PollIntervalSec, boolToInt(in.Enabled), formatTime(now), id,
	)
	if err != nil {
		return SyslogSource{}, err
	}
	return s.GetSyslogSource(ctx, id)
}

// DeleteSyslogSource removes an external SSH syslog server source.
func (s *Store) DeleteSyslogSource(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM syslog_sources WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// UpdateSyslogSourceStatus records the latest poll status, error, and optional TOFU fingerprint.
func (s *Store) UpdateSyslogSourceStatus(ctx context.Context, id, status, lastErr, fp string) error {
	now := formatTime(time.Now().UTC())
	if fp != "" {
		_, err := s.db.ExecContext(ctx, `
UPDATE syslog_sources SET last_status = ?, last_error = ?, ssh_host_key_fingerprint = ?, last_sync_at = ?, updated_at = ? WHERE id = ?`,
			status, lastErr, fp, now, now, id)
		return err
	}
	_, err := s.db.ExecContext(ctx, `
UPDATE syslog_sources SET last_status = ?, last_error = ?, last_sync_at = ?, updated_at = ? WHERE id = ?`,
		status, lastErr, now, now, id)
	return err
}

// ListSyslogNodeFiles lists per-node file mappings for an external syslog source.
func (s *Store) ListSyslogNodeFiles(ctx context.Context, sourceID string) ([]SyslogNodeFile, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT f.source_id, f.node_id, COALESCE(n.display_name, ''), f.file_path, f.status, f.updated_at
FROM syslog_node_files f
LEFT JOIN nodes n ON n.id = f.node_id
WHERE f.source_id = ?
ORDER BY n.display_name ASC`, sourceID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]SyslogNodeFile, 0)
	for rows.Next() {
		var f SyslogNodeFile
		var upd string
		if err := rows.Scan(&f.SourceID, &f.NodeID, &f.NodeName, &f.FilePath, &f.Status, &upd); err != nil {
			return nil, err
		}
		f.UpdatedAt = parseTime(upd)
		out = append(out, f)
	}
	return out, rows.Err()
}

// UpsertSyslogNodeFile sets or excludes a node's log file path for an external syslog source.
func (s *Store) UpsertSyslogNodeFile(ctx context.Context, f SyslogNodeFile) error {
	if f.Status == "" {
		if strings.TrimSpace(f.FilePath) != "" {
			f.Status = "matched"
		} else {
			f.Status = "needs_path"
		}
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO syslog_node_files (source_id, node_id, file_path, status, updated_at)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(source_id, node_id) DO UPDATE SET
	file_path = excluded.file_path,
	status = excluded.status,
	updated_at = excluded.updated_at`,
		f.SourceID, f.NodeID, strings.TrimSpace(f.FilePath), f.Status, formatTime(time.Now().UTC()),
	)
	return err
}

// GetSyslogCheckpoint loads the persisted inode + byte offset for a remote tailed log file.
func (s *Store) GetSyslogCheckpoint(ctx context.Context, sourceID, nodeID, filePath string) (SyslogCheckpoint, bool, error) {
	var cp SyslogCheckpoint
	var inode int64
	var upd string
	err := s.db.QueryRowContext(ctx, `
SELECT source_id, node_id, file_path, inode, byte_offset, updated_at
FROM syslog_checkpoints
WHERE source_id = ? AND node_id = ? AND file_path = ?`, sourceID, nodeID, filePath).Scan(
		&cp.SourceID, &cp.NodeID, &cp.FilePath, &inode, &cp.ByteOffset, &upd,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return SyslogCheckpoint{}, false, nil
	}
	if err != nil {
		return SyslogCheckpoint{}, false, err
	}
	cp.Inode = uint64(inode)
	cp.UpdatedAt = parseTime(upd)
	return cp, true, nil
}

// SaveSyslogCheckpoint upserts the inode + byte offset checkpoint for a remote tailed log file.
func (s *Store) SaveSyslogCheckpoint(ctx context.Context, cp SyslogCheckpoint) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO syslog_checkpoints (source_id, node_id, file_path, inode, byte_offset, updated_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(source_id, node_id, file_path) DO UPDATE SET
	inode = excluded.inode,
	byte_offset = excluded.byte_offset,
	updated_at = excluded.updated_at`,
		cp.SourceID, cp.NodeID, cp.FilePath, int64(cp.Inode), cp.ByteOffset, formatTime(time.Now().UTC()),
	)
	return err
}

// ListSyslogHostAliases returns all custom source-IP/hostname -> OpenWRT node mappings.
func (s *Store) ListSyslogHostAliases(ctx context.Context) ([]SyslogHostAlias, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT a.id, a.pattern, a.node_id, COALESCE(n.display_name, ''), a.created_at
FROM syslog_host_aliases a
LEFT JOIN nodes n ON n.id = a.node_id
ORDER BY a.pattern ASC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]SyslogHostAlias, 0)
	for rows.Next() {
		var a SyslogHostAlias
		var created string
		if err := rows.Scan(&a.ID, &a.Pattern, &a.NodeID, &a.NodeName, &created); err != nil {
			return nil, err
		}
		a.CreatedAt = parseTime(created)
		out = append(out, a)
	}
	return out, rows.Err()
}

// CreateSyslogHostAlias maps a syslog source IP or hostname to a registered OpenWRT node,
// and retroactively attributes existing unassigned logs from that host/IP.
func (s *Store) CreateSyslogHostAlias(ctx context.Context, pattern, nodeID string) (SyslogHostAlias, error) {
	pat := strings.ToLower(strings.TrimSpace(pattern))
	if pat == "" || strings.TrimSpace(nodeID) == "" {
		return SyslogHostAlias{}, fmt.Errorf("pattern and node_id are required")
	}
	id := newID("alias")
	now := time.Now().UTC()
	_, err := s.db.ExecContext(ctx, `
INSERT INTO syslog_host_aliases (id, pattern, node_id, created_at)
VALUES (?, ?, ?, ?)
ON CONFLICT(pattern) DO UPDATE SET node_id = excluded.node_id`,
		id, pat, nodeID, formatTime(now),
	)
	if err != nil {
		return SyslogHostAlias{}, err
	}
	// Retroactively attribute unassigned entries matching this host or IP.
	_, _ = s.db.ExecContext(ctx, `
UPDATE syslog_entries SET node_id = ?
WHERE node_id IS NULL AND (LOWER(source_host) = ? OR LOWER(source_ip) = ?)`,
		nodeID, pat, pat,
	)
	return SyslogHostAlias{ID: id, Pattern: pat, NodeID: nodeID, CreatedAt: now}, nil
}

// DeleteSyslogHostAlias removes a syslog host alias.
func (s *Store) DeleteSyslogHostAlias(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM syslog_host_aliases WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// InsertSyslogEntries writes a batch of syslog entries in a single WAL transaction,
// populating each entry's autoincremented ID.
func (s *Store) InsertSyslogEntries(ctx context.Context, entries []SyslogEntry) ([]SyslogEntry, error) {
	if len(entries) == 0 {
		return entries, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, `
INSERT INTO syslog_entries (
	received_at, event_ts, node_id, device_id, source_ip, source_host,
	facility, severity, app_name, pid, event_type, message, raw_line
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = stmt.Close() }()

	for i := range entries {
		e := &entries[i]
		if e.ReceivedAt.IsZero() {
			e.ReceivedAt = time.Now().UTC()
		}
		if e.EventTS.IsZero() {
			e.EventTS = e.ReceivedAt
		}
		var nodeID, devID any
		if e.NodeID != "" {
			nodeID = e.NodeID
		}
		if e.DeviceID != "" {
			devID = e.DeviceID
		}
		res, err := stmt.ExecContext(ctx,
			formatTime(e.ReceivedAt), formatTime(e.EventTS),
			nodeID, devID, e.SourceIP, e.SourceHost,
			e.Facility, e.Severity, e.AppName, e.PID, e.EventType, e.Message, e.RawLine,
		)
		if err != nil {
			return nil, err
		}
		if id, err := res.LastInsertId(); err == nil {
			e.ID = id
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return entries, nil
}

// QuerySyslogEntries executes combined FTS5 full-text + structured multi-criteria search.
func (s *Store) QuerySyslogEntries(ctx context.Context, q SyslogQuery) ([]SyslogEntry, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = 150
	}
	if limit > 1000 {
		limit = 1000
	}

	var reFilter *regexp.Regexp
	if strings.TrimSpace(q.Regex) != "" {
		r, err := regexp.Compile(q.Regex)
		if err != nil {
			return nil, fmt.Errorf("invalid regex: %w", err)
		}
		reFilter = r
	}

	var excludeTerms []string
	for _, tok := range strings.Fields(strings.ToLower(q.Exclude)) {
		if tok != "" {
			excludeTerms = append(excludeTerms, tok)
		}
	}

	// Build SQL with FTS5 join when free-text query is provided.
	var sb strings.Builder
	args := make([]any, 0, 12)
	sb.WriteString(`
SELECT e.id, e.received_at, e.event_ts, COALESCE(e.node_id, ''), COALESCE(n.display_name, ''),
       COALESCE(e.device_id, ''), COALESCE(d.custom_name, ''),
       e.source_ip, e.source_host, e.facility, e.severity, e.app_name, e.pid, e.event_type, e.message, e.raw_line
FROM syslog_entries e
LEFT JOIN nodes n ON n.id = e.node_id
LEFT JOIN devices d ON d.id = e.device_id`)

	where := make([]string, 0, 8)
	if trimmedQ := strings.TrimSpace(q.Q); trimmedQ != "" {
		ftsExpr := buildFTS5Query(trimmedQ)
		if ftsExpr != "" {
			sb.WriteString(` JOIN syslog_entries_fts fts ON fts.rowid = e.id`)
			where = append(where, `syslog_entries_fts MATCH ?`)
			args = append(args, ftsExpr)
		} else {
			where = append(where, `(LOWER(e.message) LIKE ? OR LOWER(e.app_name) LIKE ? OR LOWER(e.source_host) LIKE ?)`)
			pat := "%" + strings.ToLower(trimmedQ) + "%"
			args = append(args, pat, pat, pat)
		}
	}

	if len(q.NodeIDs) > 0 || q.IncludeUnowned {
		parts := make([]string, 0, 2)
		if len(q.NodeIDs) > 0 {
			ph := strings.Repeat("?,", len(q.NodeIDs))
			ph = ph[:len(ph)-1]
			parts = append(parts, `e.node_id IN (`+ph+`)`)
			for _, id := range q.NodeIDs {
				args = append(args, id)
			}
		}
		if q.IncludeUnowned {
			parts = append(parts, `e.node_id IS NULL`)
		}
		where = append(where, `(`+strings.Join(parts, " OR ")+`)`)
	}
	if q.SeverityMax != nil {
		where = append(where, `e.severity <= ?`)
		args = append(args, *q.SeverityMax)
	}
	if len(q.Severities) > 0 {
		ph := strings.Repeat("?,", len(q.Severities))
		ph = ph[:len(ph)-1]
		where = append(where, `e.severity IN (`+ph+`)`)
		for _, sev := range q.Severities {
			args = append(args, sev)
		}
	}
	if len(q.AppNames) > 0 {
		ph := strings.Repeat("?,", len(q.AppNames))
		ph = ph[:len(ph)-1]
		where = append(where, `LOWER(e.app_name) IN (`+ph+`)`)
		for _, app := range q.AppNames {
			args = append(args, strings.ToLower(strings.TrimSpace(app)))
		}
	}
	if strings.TrimSpace(q.DeviceID) != "" {
		where = append(where, `e.device_id = ?`)
		args = append(args, strings.TrimSpace(q.DeviceID))
	}
	if q.From != nil {
		where = append(where, `e.event_ts >= ?`)
		args = append(args, q.From.UTC().Format(time.RFC3339))
	}
	if q.To != nil {
		where = append(where, `e.event_ts <= ?`)
		args = append(args, q.To.UTC().Format(time.RFC3339))
	}
	if q.BeforeID > 0 {
		where = append(where, `e.id < ?`)
		args = append(args, q.BeforeID)
	}
	if len(where) > 0 {
		sb.WriteString(` WHERE `)
		sb.WriteString(strings.Join(where, " AND "))
	}

	// Fetch extra rows when post-filtering by regex/exclude/hide_self_ssh in Go.
	fetchLimit := limit
	if reFilter != nil || len(excludeTerms) > 0 || q.HideSelfSSH {
		fetchLimit = limit * 5
		if fetchLimit > 3000 {
			fetchLimit = 3000
		}
	}
	sb.WriteString(` ORDER BY e.id DESC LIMIT ?`)
	args = append(args, fetchLimit)

	rows, err := s.db.QueryContext(ctx, sb.String(), args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]SyslogEntry, 0, limit)
	for rows.Next() {
		var e SyslogEntry
		var rec, evTS string
		if err := rows.Scan(
			&e.ID, &rec, &evTS, &e.NodeID, &e.NodeName,
			&e.DeviceID, &e.DeviceName,
			&e.SourceIP, &e.SourceHost, &e.Facility, &e.Severity,
			&e.AppName, &e.PID, &e.EventType, &e.Message, &e.RawLine,
		); err != nil {
			return nil, err
		}
		e.ReceivedAt = parseTime(rec)
		e.EventTS = parseTime(evTS)

		if q.HideSelfSSH && IsSelfSSHNoise(e.AppName, e.Message) {
			continue
		}
		if reFilter != nil && !reFilter.MatchString(e.Message) && !reFilter.MatchString(e.RawLine) {
			continue
		}
		if len(excludeTerms) > 0 {
			lowerMsg := strings.ToLower(e.Message + " " + e.AppName)
			excluded := false
			for _, term := range excludeTerms {
				if strings.Contains(lowerMsg, term) {
					excluded = true
					break
				}
			}
			if excluded {
				continue
			}
		}
		out = append(out, e)
		if len(out) >= limit {
			break
		}
	}
	return out, rows.Err()
}

// buildFTS5Query converts user search text into a safe FTS5 MATCH expression.
func buildFTS5Query(raw string) string {
	tokens := strings.Fields(raw)
	if len(tokens) == 0 {
		return ""
	}
	parts := make([]string, 0, len(tokens))
	for _, tok := range tokens {
		clean := strings.ReplaceAll(tok, `"`, "")
		if clean == "" {
			continue
		}
		parts = append(parts, `"`+clean+`"*`)
	}
	return strings.Join(parts, " ")
}

// GetSyslogSummary returns warning/error counts globally and per OpenWRT node over the last windowHours.
func (s *Store) GetSyslogSummary(ctx context.Context, windowHours int) (SyslogSummary, error) {
	if windowHours <= 0 {
		windowHours = 24
	}
	since := time.Now().UTC().Add(-time.Duration(windowHours) * time.Hour).Format(time.RFC3339)
	sum := SyslogSummary{
		WindowHours:  windowHours,
		ByNode:       []NodeLogCounts{},
		RecentIssues: []SyslogEntry{},
	}

	rows, err := s.db.QueryContext(ctx, `
SELECT COALESCE(e.node_id, ''), COALESCE(n.display_name, 'Unassigned'),
       COUNT(*) AS total,
       SUM(CASE WHEN e.severity <= 3 THEN 1 ELSE 0 END) AS errs,
       SUM(CASE WHEN e.severity = 4 THEN 1 ELSE 0 END) AS warns
FROM syslog_entries e
LEFT JOIN nodes n ON n.id = e.node_id
WHERE e.event_ts >= ?
GROUP BY COALESCE(e.node_id, '')
ORDER BY errs DESC, warns DESC, total DESC`, since)
	if err != nil {
		return sum, err
	}
	for rows.Next() {
		var c NodeLogCounts
		if err := rows.Scan(&c.NodeID, &c.NodeName, &c.TotalCount, &c.ErrorCount, &c.WarningCount); err != nil {
			_ = rows.Close()
			return sum, err
		}
		sum.TotalCount += c.TotalCount
		sum.ErrorCount += c.ErrorCount
		sum.WarningCount += c.WarningCount
		sum.ByNode = append(sum.ByNode, c)
	}
	if err := rows.Close(); err != nil {
		return sum, err
	}

	sevMax := 4 // Warning and above
	sinceTime := time.Now().UTC().Add(-time.Duration(windowHours) * time.Hour)
	recent, err := s.QuerySyslogEntries(ctx, SyslogQuery{
		SeverityMax: &sevMax,
		From:        &sinceTime,
		Limit:       20,
	})
	if err == nil {
		sum.RecentIssues = recent
	}
	return sum, nil
}

// PruneSyslogEntries enforces retentionDays and maxRows caps cleanly (FTS5 synced via triggers).
func (s *Store) PruneSyslogEntries(ctx context.Context, now time.Time, retentionDays, maxRows int) (int64, error) {
	var deleted int64
	if retentionDays > 0 {
		cutoff := formatTime(now.UTC().Add(-time.Duration(retentionDays) * 24 * time.Hour))
		res, err := s.db.ExecContext(ctx, `DELETE FROM syslog_entries WHERE received_at < ?`, cutoff)
		if err != nil {
			return deleted, err
		}
		n, _ := res.RowsAffected()
		deleted += n
	}
	if maxRows > 0 {
		var count int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM syslog_entries`).Scan(&count); err == nil && count > maxRows {
			excess := count - maxRows
			res, err := s.db.ExecContext(ctx, `
DELETE FROM syslog_entries WHERE id IN (
	SELECT id FROM syslog_entries ORDER BY id ASC LIMIT ?
)`, excess)
			if err != nil {
				return deleted, err
			}
			n, _ := res.RowsAffected()
			deleted += n
		}
	}
	return deleted, nil
}
