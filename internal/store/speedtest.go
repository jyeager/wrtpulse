package store

import (
	"context"
	"fmt"
	"time"
)

// WANSpeedTestRecord represents one completed or failed WAN speed test measurement.
type WANSpeedTestRecord struct {
	ID           int64     `json:"id"`
	TestedAt     time.Time `json:"tested_at"`
	Trigger      string    `json:"trigger"` // "manual" or "scheduled"
	DownloadMbps float64   `json:"download_mbps"`
	UploadMbps   float64   `json:"upload_mbps"`
	PingMs       float64   `json:"ping_ms"`
	JitterMs     float64   `json:"jitter_ms"`
	ServerName   string    `json:"server_name,omitempty"`
	Status       string    `json:"status"` // "ok" or "error"
	ErrorMessage string    `json:"error_message,omitempty"`
	DurationMs   int64     `json:"duration_ms"`
}

// InsertWANSpeedTest persists a WAN speed test measurement.
func (s *Store) InsertWANSpeedTest(ctx context.Context, r WANSpeedTestRecord) (WANSpeedTestRecord, error) {
	ts := r.TestedAt.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	r.TestedAt = ts
	if r.Trigger == "" {
		r.Trigger = "manual"
	}
	if r.Status == "" {
		r.Status = "ok"
	}
	res, err := s.db.ExecContext(ctx, `
INSERT INTO wan_speed_tests (
	tested_at, trigger, download_mbps, upload_mbps, ping_ms, jitter_ms,
	server_name, status, error_message, duration_ms
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		formatTime(ts), r.Trigger, r.DownloadMbps, r.UploadMbps, r.PingMs, r.JitterMs,
		r.ServerName, r.Status, r.ErrorMessage, r.DurationMs,
	)
	if err != nil {
		return r, fmt.Errorf("insert wan_speed_test: %w", err)
	}
	r.ID, _ = res.LastInsertId()
	return r, nil
}

// ListWANSpeedTests returns WAN speed test history since `since`, ordered chronologically (oldest -> newest).
func (s *Store) ListWANSpeedTests(ctx context.Context, since time.Time, limit int) ([]WANSpeedTestRecord, error) {
	if limit <= 0 || limit > 1000 {
		limit = 500
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, tested_at, trigger, download_mbps, upload_mbps, ping_ms, jitter_ms,
       server_name, status, error_message, duration_ms
FROM wan_speed_tests
WHERE tested_at >= ?
ORDER BY tested_at ASC
LIMIT ?`, formatTime(since.UTC()), limit)
	if err != nil {
		return nil, fmt.Errorf("list wan_speed_tests: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]WANSpeedTestRecord, 0)
	for rows.Next() {
		var r WANSpeedTestRecord
		var tsStr string
		if err := rows.Scan(
			&r.ID, &tsStr, &r.Trigger, &r.DownloadMbps, &r.UploadMbps, &r.PingMs, &r.JitterMs,
			&r.ServerName, &r.Status, &r.ErrorMessage, &r.DurationMs,
		); err != nil {
			return nil, err
		}
		r.TestedAt = parseTime(tsStr)
		out = append(out, r)
	}
	return out, rows.Err()
}

// LatestWANSpeedTest returns the most recent successful WAN speed test, if any.
func (s *Store) LatestWANSpeedTest(ctx context.Context) (*WANSpeedTestRecord, error) {
	var r WANSpeedTestRecord
	var tsStr string
	err := s.db.QueryRowContext(ctx, `
SELECT id, tested_at, trigger, download_mbps, upload_mbps, ping_ms, jitter_ms,
       server_name, status, error_message, duration_ms
FROM wan_speed_tests
WHERE status = 'ok'
ORDER BY tested_at DESC, id DESC
LIMIT 1`).Scan(
		&r.ID, &tsStr, &r.Trigger, &r.DownloadMbps, &r.UploadMbps, &r.PingMs, &r.JitterMs,
		&r.ServerName, &r.Status, &r.ErrorMessage, &r.DurationMs,
	)
	if err != nil {
		return nil, nil
	}
	r.TestedAt = parseTime(tsStr)
	return &r, nil
}

// PruneWANSpeedTests deletes speed test records older than cutoff.
func (s *Store) PruneWANSpeedTests(ctx context.Context, cutoff time.Time) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM wan_speed_tests WHERE tested_at < ?`, formatTime(cutoff.UTC()))
	return err
}

// GetSpeedTestSchedule returns the persisted WAN speed test schedule settings.
func (s *Store) GetSpeedTestSchedule(ctx context.Context) (enabled bool, intervalHours int, err error) {
	var en int
	err = s.db.QueryRowContext(ctx, `SELECT enabled, interval_hours FROM wan_speed_test_settings WHERE id = 1`).Scan(&en, &intervalHours)
	if err != nil {
		return false, 6, nil
	}
	if intervalHours < 1 || intervalHours > 168 {
		intervalHours = 6
	}
	return en != 0, intervalHours, nil
}

// SaveSpeedTestSchedule persists the WAN speed test schedule settings.
func (s *Store) SaveSpeedTestSchedule(ctx context.Context, enabled bool, intervalHours int) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO wan_speed_test_settings (id, enabled, interval_hours, updated_at)
VALUES (1, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	enabled = excluded.enabled,
	interval_hours = excluded.interval_hours,
	updated_at = excluded.updated_at`,
		boolToInt(enabled), intervalHours, formatTime(time.Now().UTC()),
	)
	return err
}
