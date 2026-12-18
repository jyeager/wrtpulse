package speedtest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jyeager/wrtpulse/internal/store"
)

const (
	defaultBaseURL     = "https://speed.cloudflare.com"
	downloadChunkBytes = 10 * 1024 * 1024 // 10 MB per stream x 4 = 40 MB
	downloadStreams    = 4
	uploadChunkBytes   = 512 * 1024 // 512 KB per POST chunk so both slow cable & fast fiber finish cleanly
	uploadStreams      = 2
	uploadTargetDur    = 5 * time.Second
	uploadMaxBytes     = 32 * 1024 * 1024
)

// ErrAlreadyRunning is returned when a speed test is triggered while one is already in progress.
var ErrAlreadyRunning = errors.New("a WAN speed test is already running")

// ScheduleConfig describes the periodic WAN speed test schedule.
type ScheduleConfig struct {
	Enabled       bool       `json:"enabled"`
	IntervalHours int        `json:"interval_hours"`
	NextRunAt     *time.Time `json:"next_run_at,omitempty"`
}

// SummaryStats holds aggregate download/upload/ping metrics over the requested window.
type SummaryStats struct {
	Count           int     `json:"count"`
	AvgDownloadMbps float64 `json:"avg_download_mbps"`
	MaxDownloadMbps float64 `json:"max_download_mbps"`
	MinDownloadMbps float64 `json:"min_download_mbps"`
	AvgUploadMbps   float64 `json:"avg_upload_mbps"`
	MaxUploadMbps   float64 `json:"max_upload_mbps"`
	AvgPingMs       float64 `json:"avg_ping_ms"`
}

// HistoryResponse is returned by GET /api/v1/speedtest/history.
type HistoryResponse struct {
	Range       string                     `json:"range"`
	GeneratedAt time.Time                  `json:"generated_at"`
	Running     bool                       `json:"running"`
	Latest      *store.WANSpeedTestRecord  `json:"latest,omitempty"`
	Summary     SummaryStats               `json:"summary"`
	History     []store.WANSpeedTestRecord `json:"history"`
	Schedule    ScheduleConfig             `json:"schedule"`
}

// Service runs on-demand and scheduled native Go WAN speed tests and persists results in SQLite.
type Service struct {
	store      *store.Store
	logger     *slog.Logger
	baseURL    string
	httpClient *http.Client

	mu      sync.Mutex
	running bool
	lastRun time.Time
}

// NewService creates the WAN Speed Test service.
func NewService(s *store.Store, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	tr := &http.Transport{
		MaxIdleConns:        16,
		MaxIdleConnsPerHost: 16,
		IdleConnTimeout:     30 * time.Second,
	}
	return &Service{
		store:   s,
		logger:  logger,
		baseURL: defaultBaseURL,
		httpClient: &http.Client{
			Transport: tr,
			Timeout:   25 * time.Second,
		},
	}
}

// Start runs the background scheduler (checking every minute) and daily 90-day retention pruning.
func (svc *Service) Start(ctx context.Context) {
	if latest, _ := svc.store.LatestWANSpeedTest(ctx); latest != nil {
		svc.mu.Lock()
		svc.lastRun = latest.TestedAt
		svc.mu.Unlock()
	}

	go func() {
		schedTicker := time.NewTicker(1 * time.Minute)
		pruneTicker := time.NewTicker(12 * time.Hour)
		defer schedTicker.Stop()
		defer pruneTicker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-pruneTicker.C:
				_ = svc.store.PruneWANSpeedTests(ctx, time.Now().UTC().Add(-90*24*time.Hour))
			case <-schedTicker.C:
				cfg := svc.GetSchedule(ctx)
				if !cfg.Enabled || cfg.IntervalHours <= 0 {
					continue
				}
				svc.mu.Lock()
				due := svc.lastRun.IsZero() || time.Since(svc.lastRun) >= time.Duration(cfg.IntervalHours)*time.Hour
				busy := svc.running
				svc.mu.Unlock()
				if due && !busy {
					go func() {
						runCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
						defer cancel()
						if _, err := svc.RunTest(runCtx, "scheduled"); err != nil && !errors.Is(err, ErrAlreadyRunning) {
							svc.logger.Warn("scheduled WAN speed test failed", "err", err)
						}
					}()
				}
			}
		}
	}()
}

// GetSchedule loads the persisted speed test schedule from SQLite.
func (svc *Service) GetSchedule(ctx context.Context) ScheduleConfig {
	enabled, hours, _ := svc.store.GetSpeedTestSchedule(ctx)
	cfg := ScheduleConfig{
		Enabled:       enabled,
		IntervalHours: hours,
	}
	if enabled {
		svc.mu.Lock()
		lr := svc.lastRun
		svc.mu.Unlock()
		next := time.Now().UTC().Add(time.Duration(hours) * time.Hour)
		if !lr.IsZero() {
			cand := lr.Add(time.Duration(hours) * time.Hour)
			if cand.After(time.Now().UTC()) {
				next = cand
			} else {
				next = time.Now().UTC().Add(time.Minute)
			}
		}
		cfg.NextRunAt = &next
	}
	return cfg
}

// SetSchedule persists the speed test schedule to SQLite.
func (svc *Service) SetSchedule(ctx context.Context, enabled bool, intervalHours int) (ScheduleConfig, error) {
	if intervalHours < 1 {
		intervalHours = 1
	}
	if intervalHours > 168 {
		intervalHours = 168
	}
	if err := svc.store.SaveSpeedTestSchedule(ctx, enabled, intervalHours); err != nil {
		return ScheduleConfig{}, err
	}
	return svc.GetSchedule(ctx), nil
}

// IsRunning returns true while a speed test is currently executing.
func (svc *Service) IsRunning() bool {
	svc.mu.Lock()
	defer svc.mu.Unlock()
	return svc.running
}

// RunTest executes one full WAN speed test (ping/jitter, download, upload) and persists the result.
func (svc *Service) RunTest(ctx context.Context, trigger string) (store.WANSpeedTestRecord, error) {
	svc.mu.Lock()
	if svc.running {
		svc.mu.Unlock()
		return store.WANSpeedTestRecord{}, ErrAlreadyRunning
	}
	svc.running = true
	svc.mu.Unlock()
	defer func() {
		svc.mu.Lock()
		svc.running = false
		svc.lastRun = time.Now().UTC()
		svc.mu.Unlock()
	}()

	if trigger != "scheduled" {
		trigger = "manual"
	}
	started := time.Now()

	pingMs, jitterMs, serverName, err := svc.measureLatency(ctx)
	if err != nil {
		rec := store.WANSpeedTestRecord{
			TestedAt:     time.Now().UTC(),
			Trigger:      trigger,
			Status:       "error",
			ErrorMessage: "Latency test failed: " + err.Error(),
			DurationMs:   time.Since(started).Milliseconds(),
		}
		saved, _ := svc.store.InsertWANSpeedTest(ctx, rec)
		return saved, err
	}

	dlMbps, dlErr := svc.measureDownload(ctx)
	ulMbps, ulErr := svc.measureUpload(ctx)

	rec := store.WANSpeedTestRecord{
		TestedAt:     time.Now().UTC(),
		Trigger:      trigger,
		DownloadMbps: round2(dlMbps),
		UploadMbps:   round2(ulMbps),
		PingMs:       round2(pingMs),
		JitterMs:     round2(jitterMs),
		ServerName:   serverName,
		Status:       "ok",
		DurationMs:   time.Since(started).Milliseconds(),
	}
	if dlErr != nil && ulErr != nil {
		rec.Status = "error"
		rec.ErrorMessage = fmt.Sprintf("download: %v; upload: %v", dlErr, ulErr)
	} else if dlErr != nil {
		rec.Status = "error"
		rec.ErrorMessage = "download: " + dlErr.Error()
	} else if ulErr != nil {
		// Keep download & ping if upload failed partially, but record error
		rec.ErrorMessage = "upload: " + ulErr.Error()
	}

	saved, saveErr := svc.store.InsertWANSpeedTest(ctx, rec)
	if saveErr != nil {
		return rec, saveErr
	}
	if rec.Status == "error" {
		return saved, errors.New(rec.ErrorMessage)
	}
	return saved, nil
}

func (svc *Service) measureLatency(ctx context.Context) (pingMs, jitterMs float64, serverName string, err error) {
	probeURL := svc.baseURL + "/__down?bytes=0"
	var samples []float64
	for i := 0; i < 6; i++ {
		req, rErr := http.NewRequestWithContext(ctx, http.MethodGet, probeURL, nil)
		if rErr != nil {
			return 0, 0, "", rErr
		}
		req.Header.Set("User-Agent", "wrtpulse-speedtest/1.0")
		t0 := time.Now()
		resp, dErr := svc.httpClient.Do(req)
		elapsed := float64(time.Since(t0).Microseconds()) / 1000.0
		if dErr != nil {
			return 0, 0, "", dErr
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()

		if serverName == "" {
			if cfRay := resp.Header.Get("CF-RAY"); cfRay != "" {
				parts := strings.Split(cfRay, "-")
				if len(parts) >= 2 && parts[len(parts)-1] != "" {
					serverName = "Cloudflare (" + parts[len(parts)-1] + ")"
				}
			}
			if serverName == "" {
				serverName = "Cloudflare Edge"
			}
		}
		// Skip first probe (TCP + TLS handshake warmup).
		if i > 0 {
			samples = append(samples, elapsed)
		}
	}
	if len(samples) == 0 {
		return 0, 0, serverName, errors.New("no latency samples")
	}

	// Jitter = average absolute difference between consecutive RTT samples.
	var diffSum float64
	for i := 1; i < len(samples); i++ {
		diffSum += math.Abs(samples[i] - samples[i-1])
	}
	if len(samples) > 1 {
		jitterMs = diffSum / float64(len(samples)-1)
	}

	sorted := append([]float64(nil), samples...)
	sort.Float64s(sorted)
	pingMs = sorted[len(sorted)/2]
	return pingMs, jitterMs, serverName, nil
}

func (svc *Service) measureDownload(ctx context.Context) (float64, error) {
	dlCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()

	dlURL := fmt.Sprintf("%s/__down?bytes=%d", svc.baseURL, downloadChunkBytes)
	var totalBytes atomic.Int64
	var firstErr error
	var errMu sync.Mutex
	var wg sync.WaitGroup

	start := time.Now()
	for i := 0; i < downloadStreams; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req, err := http.NewRequestWithContext(dlCtx, http.MethodGet, dlURL, nil)
			if err != nil {
				errMu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				errMu.Unlock()
				return
			}
			req.Header.Set("User-Agent", "wrtpulse-speedtest/1.0")
			resp, err := svc.httpClient.Do(req)
			if err != nil {
				errMu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				errMu.Unlock()
				return
			}
			defer func() { _ = resp.Body.Close() }()
			n, _ := io.Copy(io.Discard, resp.Body)
			totalBytes.Add(n)
		}()
	}
	wg.Wait()
	elapsed := time.Since(start).Seconds()
	got := totalBytes.Load()
	if got <= 0 || elapsed <= 0 {
		if firstErr != nil {
			return 0, firstErr
		}
		return 0, errors.New("no download bytes received")
	}
	return (float64(got) * 8.0) / (elapsed * 1_000_000.0), nil
}

func (svc *Service) measureUpload(ctx context.Context) (float64, error) {
	// Hard safety cap of 16s so in-flight 512 KB chunks always finish cleanly even on slow uplinks,
	// while workers stop starting new chunks after uploadTargetDur (5s) or uploadMaxBytes (32 MB).
	ulCtx, cancel := context.WithTimeout(ctx, 16*time.Second)
	defer cancel()

	ulURL := svc.baseURL + "/__up"
	payload := make([]byte, uploadChunkBytes)
	for i := range payload {
		payload[i] = byte(i & 0xff)
	}

	var totalBytes atomic.Int64
	var firstErr error
	var errMu sync.Mutex
	var wg sync.WaitGroup

	start := time.Now()
	softDeadline := start.Add(uploadTargetDur)
	for i := 0; i < uploadStreams; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				if time.Now().After(softDeadline) || totalBytes.Load() >= uploadMaxBytes || ulCtx.Err() != nil {
					return
				}
				req, err := http.NewRequestWithContext(ulCtx, http.MethodPost, ulURL, bytes.NewReader(payload))
				if err != nil {
					errMu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					errMu.Unlock()
					return
				}
				req.ContentLength = int64(len(payload))
				req.Header.Set("Content-Type", "application/octet-stream")
				req.Header.Set("User-Agent", "wrtpulse-speedtest/1.0")
				resp, err := svc.httpClient.Do(req)
				if err != nil {
					errMu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					errMu.Unlock()
					return
				}
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
				if resp.StatusCode >= 200 && resp.StatusCode < 300 {
					totalBytes.Add(int64(len(payload)))
				} else {
					errMu.Lock()
					if firstErr == nil {
						firstErr = fmt.Errorf("upload HTTP %d", resp.StatusCode)
					}
					errMu.Unlock()
					return
				}
			}
		}()
	}
	wg.Wait()
	elapsed := time.Since(start).Seconds()
	got := totalBytes.Load()
	if got <= 0 || elapsed <= 0 {
		if firstErr != nil {
			return 0, firstErr
		}
		return 0, errors.New("no upload bytes confirmed")
	}
	return (float64(got) * 8.0) / (elapsed * 1_000_000.0), nil
}

// GetHistory returns speed test history, summary stats, latest result, and schedule config.
func (svc *Service) GetHistory(ctx context.Context, rangeStr string) (HistoryResponse, error) {
	now := time.Now().UTC()
	dur := 7 * 24 * time.Hour
	switch strings.ToLower(strings.TrimSpace(rangeStr)) {
	case "24h":
		dur = 24 * time.Hour
	case "30d":
		dur = 30 * 24 * time.Hour
	case "90d":
		dur = 90 * 24 * time.Hour
	default:
		rangeStr = "7d"
		dur = 7 * 24 * time.Hour
	}

	history, err := svc.store.ListWANSpeedTests(ctx, now.Add(-dur), 500)
	if err != nil {
		return HistoryResponse{}, err
	}
	latest, _ := svc.store.LatestWANSpeedTest(ctx)

	var stats SummaryStats
	var dlSum, ulSum, pingSum float64
	minDL := math.MaxFloat64
	for _, r := range history {
		if r.Status != "ok" {
			continue
		}
		stats.Count++
		dlSum += r.DownloadMbps
		ulSum += r.UploadMbps
		pingSum += r.PingMs
		if r.DownloadMbps > stats.MaxDownloadMbps {
			stats.MaxDownloadMbps = r.DownloadMbps
		}
		if r.DownloadMbps < minDL {
			minDL = r.DownloadMbps
		}
		if r.UploadMbps > stats.MaxUploadMbps {
			stats.MaxUploadMbps = r.UploadMbps
		}
	}
	if stats.Count > 0 {
		stats.AvgDownloadMbps = round2(dlSum / float64(stats.Count))
		stats.MinDownloadMbps = round2(minDL)
		stats.AvgUploadMbps = round2(ulSum / float64(stats.Count))
		stats.AvgPingMs = round2(pingSum / float64(stats.Count))
	}

	return HistoryResponse{
		Range:       rangeStr,
		GeneratedAt: now,
		Running:     svc.IsRunning(),
		Latest:      latest,
		Summary:     stats,
		History:     history,
		Schedule:    svc.GetSchedule(ctx),
	}, nil
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
