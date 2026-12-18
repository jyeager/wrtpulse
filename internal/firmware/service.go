package firmware

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jyeager/wrtpulse/internal/store"
)

const defaultOverviewURL = "https://sysupgrade.openwrt.org/json/v1/overview.json"

type openWRTOverview struct {
	Latest   []string                 `json:"latest"`
	Branches map[string]openWRTBranch `json:"branches"`
}

type openWRTBranch struct {
	Name     string   `json:"name"`
	Enabled  bool     `json:"enabled"`
	EOL      string   `json:"eol"`
	Versions []string `json:"versions"`
}

// NodeFirmwareStatus summarizes firmware update availability for one OpenWRT node.
type NodeFirmwareStatus struct {
	NodeID                string `json:"node_id"`
	NodeName              string `json:"node_name"`
	Model                 string `json:"model,omitempty"`
	Target                string `json:"target,omitempty"`
	CurrentVersion        string `json:"current_version,omitempty"`
	LatestVersion         string `json:"latest_version,omitempty"`
	BranchLatest          string `json:"branch_latest,omitempty"`
	UpdateAvailable       bool   `json:"update_available"`
	BranchUpdateAvailable bool   `json:"branch_update_available"`
	Status                string `json:"status"` // "update_available", "up_to_date", "snapshot", "unknown"
	DownloadURL           string `json:"download_url,omitempty"`
}

// StatusResponse is returned by GET /api/v1/firmware/status and POST /api/v1/firmware/check.
type StatusResponse struct {
	LatestStable   string               `json:"latest_stable,omitempty"`
	CheckedAt      *time.Time           `json:"checked_at,omitempty"`
	LastError      string               `json:"last_error,omitempty"`
	UpdatesCount   int                  `json:"updates_count"`
	Nodes          []NodeFirmwareStatus `json:"nodes"`
}

// Service periodically checks official OpenWRT stable releases and compares them against
// each discovered OpenWRT node's running release_version.
type Service struct {
	store       *store.Store
	logger      *slog.Logger
	overviewURL string
	httpClient  *http.Client

	mu        sync.RWMutex
	overview  *openWRTOverview
	checkedAt *time.Time
	lastError string
	onChecked func(ctx context.Context, status StatusResponse)
}

// NewService creates the OpenWRT Firmware Update Tracker service.
func NewService(s *store.Store, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		store:       s,
		logger:      logger,
		overviewURL: defaultOverviewURL,
		httpClient:  &http.Client{Timeout: 15 * time.Second},
	}
}

// SetOnChecked registers a callback invoked whenever a firmware check completes (used by the Alert Engine).
func (svc *Service) SetOnChecked(fn func(ctx context.Context, status StatusResponse)) {
	svc.mu.Lock()
	svc.onChecked = fn
	svc.mu.Unlock()
}

// Start runs an initial check shortly after startup and then every 12 hours.
func (svc *Service) Start(ctx context.Context) {
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(8 * time.Second):
			_, _ = svc.CheckNow(ctx)
		}
		ticker := time.NewTicker(12 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_, _ = svc.CheckNow(ctx)
			}
		}
	}()
}

// CheckNow fetches the latest OpenWRT release overview and evaluates all nodes.
func (svc *Service) CheckNow(ctx context.Context) (StatusResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, svc.overviewURL, nil)
	if err != nil {
		return svc.GetStatus(ctx), err
	}
	req.Header.Set("User-Agent", "wrtpulse/1.0")
	req.Header.Set("Accept", "application/json")

	resp, err := svc.httpClient.Do(req)
	now := time.Now().UTC()
	if err != nil {
		svc.mu.Lock()
		svc.lastError = err.Error()
		svc.checkedAt = &now
		svc.mu.Unlock()
		return svc.GetStatus(ctx), err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		err = fmt.Errorf("openwrt overview HTTP %d", resp.StatusCode)
		svc.mu.Lock()
		svc.lastError = err.Error()
		svc.checkedAt = &now
		svc.mu.Unlock()
		return svc.GetStatus(ctx), err
	}

	var ov openWRTOverview
	if err := json.NewDecoder(resp.Body).Decode(&ov); err != nil {
		svc.mu.Lock()
		svc.lastError = err.Error()
		svc.checkedAt = &now
		svc.mu.Unlock()
		return svc.GetStatus(ctx), err
	}

	svc.mu.Lock()
	svc.overview = &ov
	svc.checkedAt = &now
	svc.lastError = ""
	cb := svc.onChecked
	svc.mu.Unlock()

	status := svc.GetStatus(ctx)
	if cb != nil {
		cb(ctx, status)
	}
	return status, nil
}

// GetStatus evaluates all discovered OpenWRT nodes against the cached OpenWRT release overview.
func (svc *Service) GetStatus(ctx context.Context) StatusResponse {
	svc.mu.RLock()
	ov := svc.overview
	checkedAt := svc.checkedAt
	lastErr := svc.lastError
	svc.mu.RUnlock()

	latestStable := pickLatestStable(ov)
	env, err := svc.store.LoadEnvironment(ctx)
	if err != nil {
		return StatusResponse{
			LatestStable: latestStable,
			CheckedAt:    checkedAt,
			LastError:    lastErr,
			Nodes:        []NodeFirmwareStatus{},
		}
	}

	nodes := make([]NodeFirmwareStatus, 0, len(env.Nodes))
	updatesCount := 0
	for _, n := range env.Nodes {
		cur := ""
		target := ""
		model := ""
		if n.Facts != nil {
			cur = strings.TrimSpace(n.Facts.ReleaseVersion)
			target = strings.TrimSpace(n.Facts.Target)
			model = strings.TrimSpace(n.Facts.Model)
		}
		st := EvaluateNodeFirmware(n.ID, n.DisplayName, model, target, cur, ov)
		if st.UpdateAvailable {
			updatesCount++
		}
		nodes = append(nodes, st)
	}
	sort.Slice(nodes, func(i, j int) bool {
		if nodes[i].UpdateAvailable != nodes[j].UpdateAvailable {
			return nodes[i].UpdateAvailable
		}
		return strings.ToLower(nodes[i].NodeName) < strings.ToLower(nodes[j].NodeName)
	})

	return StatusResponse{
		LatestStable: latestStable,
		CheckedAt:    checkedAt,
		LastError:    lastErr,
		UpdatesCount: updatesCount,
		Nodes:        nodes,
	}
}

// EvaluateNodeFirmware computes update status for a single OpenWRT node.
func EvaluateNodeFirmware(nodeID, nodeName, model, target, currentVersion string, ov *openWRTOverview) NodeFirmwareStatus {
	latestStable := pickLatestStable(ov)
	st := NodeFirmwareStatus{
		NodeID:         nodeID,
		NodeName:       nodeName,
		Model:          model,
		Target:         target,
		CurrentVersion: currentVersion,
		LatestVersion:  latestStable,
		Status:         "unknown",
	}

	if currentVersion == "" {
		return st
	}
	if strings.Contains(strings.ToUpper(currentVersion), "SNAPSHOT") {
		st.Status = "snapshot"
		return st
	}
	if latestStable == "" {
		return st
	}

	// Also check if there is a newer point release on the node's own branch (e.g. 24.10.x).
	branchKey := extractBranch(currentVersion)
	if ov != nil && branchKey != "" {
		if br, ok := ov.Branches[branchKey]; ok && len(br.Versions) > 0 {
			st.BranchLatest = pickHighestVersion(br.Versions)
			if st.BranchLatest != "" && CompareOpenWRTVersion(currentVersion, st.BranchLatest) < 0 {
				st.BranchUpdateAvailable = true
			}
		}
	}

	if CompareOpenWRTVersion(currentVersion, latestStable) < 0 {
		st.UpdateAvailable = true
		st.Status = "update_available"
		q := url.Values{}
		q.Set("version", latestStable)
		if target != "" {
			q.Set("target", target)
		}
		st.DownloadURL = "https://firmware-selector.openwrt.org/?" + q.Encode()
	} else {
		st.Status = "up_to_date"
	}
	return st
}

func pickLatestStable(ov *openWRTOverview) string {
	if ov == nil {
		return ""
	}
	if len(ov.Latest) > 0 {
		if best := pickHighestVersion(ov.Latest); best != "" {
			return best
		}
	}
	var all []string
	for _, br := range ov.Branches {
		if br.Enabled {
			all = append(all, br.Versions...)
		}
	}
	return pickHighestVersion(all)
}

func pickHighestVersion(versions []string) string {
	best := ""
	for _, v := range versions {
		v = strings.TrimSpace(v)
		if v == "" || strings.Contains(strings.ToUpper(v), "SNAPSHOT") {
			continue
		}
		// Skip release candidates when choosing a stable release target.
		if strings.Contains(strings.ToLower(v), "-rc") {
			continue
		}
		if best == "" || CompareOpenWRTVersion(v, best) > 0 {
			best = v
		}
	}
	return best
}

func extractBranch(ver string) string {
	base := strings.SplitN(strings.TrimSpace(ver), "-", 2)[0]
	parts := strings.Split(base, ".")
	if len(parts) >= 2 {
		return parts[0] + "." + parts[1]
	}
	return ""
}

// CompareOpenWRTVersion compares two OpenWRT version strings (e.g., "24.10.0-rc2", "24.10.0", "25.12.6").
// Returns -1 if a < b, 0 if equal, 1 if a > b.
func CompareOpenWRTVersion(a, b string) int {
	pa, rca := parseOpenWRTVer(a)
	pb, rcb := parseOpenWRTVer(b)
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			if pa[i] < pb[i] {
				return -1
			}
			return 1
		}
	}
	// Release candidates sort before final release (rc == 0 means final release).
	if rca == rcb {
		return 0
	}
	if rca == 0 {
		return 1
	}
	if rcb == 0 {
		return -1
	}
	if rca < rcb {
		return -1
	}
	return 1
}

func parseOpenWRTVer(v string) ([3]int, int) {
	var nums [3]int
	v = strings.TrimSpace(v)
	base := v
	rc := 0
	if idx := strings.Index(strings.ToLower(v), "-rc"); idx >= 0 {
		base = v[:idx]
		rcStr := v[idx+3:]
		if n, err := strconv.Atoi(rcStr); err == nil && n > 0 {
			rc = n
		}
	} else if idx := strings.Index(v, "-"); idx >= 0 {
		base = v[:idx]
	}
	parts := strings.Split(base, ".")
	for i := 0; i < len(parts) && i < 3; i++ {
		nums[i], _ = strconv.Atoi(parts[i])
	}
	return nums, rc
}
