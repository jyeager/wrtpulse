package api

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/jyeager/wrtpulse/internal/alert"
	"github.com/jyeager/wrtpulse/internal/auth"
	"github.com/jyeager/wrtpulse/internal/devices"
	"github.com/jyeager/wrtpulse/internal/discovery"
	"github.com/jyeager/wrtpulse/internal/dns"
	"github.com/jyeager/wrtpulse/internal/firmware"
	"github.com/jyeager/wrtpulse/internal/geoip"
	"github.com/jyeager/wrtpulse/internal/metrics"
	"github.com/jyeager/wrtpulse/internal/nginxmgr"
	"github.com/jyeager/wrtpulse/internal/oui"
	"github.com/jyeager/wrtpulse/internal/reverseproxy"
	"github.com/jyeager/wrtpulse/internal/speedtest"
	"github.com/jyeager/wrtpulse/internal/store"
	"github.com/jyeager/wrtpulse/internal/syslog"
	"github.com/jyeager/wrtpulse/internal/wifi"
)

// Server wires HTTP routes, PRD 0005 zone/auth middleware, discovery, devices, metrics, reverse proxy, and embedded SPA serving.
type Server struct {
	store        *store.Store
	policy       *auth.Policy
	discovery    *discovery.Service
	devices      *devices.Service
	metrics      *metrics.Service
	syslog       *syslog.Service
	alerts       *alert.Engine
	wifi         *wifi.Service
	dns          *dns.Service
	firmware     *firmware.Service
	speedtest    *speedtest.Service
	nginxmgr     *nginxmgr.Service
	oauth        *auth.OAuthManager
	loginLimiter *auth.RateLimiter
	reverseProxy *reverseproxy.Service
	dataDir      string
	webFS        fs.FS
	mux          *http.ServeMux
}

// NewServer constructs the wrtpulse HTTP handler.
func NewServer(s *store.Store, policy *auth.Policy, disc *discovery.Service, webFS fs.FS) *Server {
	ouiDB, _ := oui.Open("")
	geoMgr := geoip.Open("")
	devSvc := devices.NewService(s, ouiDB, nil)
	metSvc := metrics.NewService(s, geoMgr, nil)
	sysSvc := syslog.NewService(s, devSvc, nil)
	alrtEng := alert.NewEngine(s, metSvc, nil)
	sysSvc.SetAlertCallback(alrtEng.EvaluateSyslogBatch)
	wifiSvc := wifi.NewService(s, nil)
	dnsSvc := dns.NewService(s, nil)
	sysSvc.SetDNSCallback(dnsSvc.IngestSyslogBatch)
	fwSvc := firmware.NewService(s, nil)
	fwSvc.SetOnChecked(alrtEng.EvaluateFirmwareStatus)
	stSvc := speedtest.NewService(s, nil)
	nxSvc := nginxmgr.NewService(s)
	srv := &Server{
		store:        s,
		policy:       policy,
		discovery:    disc,
		devices:      devSvc,
		metrics:      metSvc,
		syslog:       sysSvc,
		alerts:       alrtEng,
		wifi:         wifiSvc,
		dns:          dnsSvc,
		firmware:     fwSvc,
		speedtest:    stSvc,
		nginxmgr:     nxSvc,
		oauth:        auth.NewOAuthManager(),
		loginLimiter: auth.NewRateLimiter(15, 5*time.Minute),
		reverseProxy: reverseproxy.NewService(s),
		webFS:        webFS,
		mux:          http.NewServeMux(),
	}
	srv.registerRoutes()
	return srv
}

// SetDataDir sets the runtime data directory (used for pre-restore SQLite safety snapshots).
func (s *Server) SetDataDir(dir string) {
	s.dataDir = dir
}

// SetDevicesService attaches a custom data-dir-backed Connected Devices service.
func (s *Server) SetDevicesService(svc *devices.Service) {
	if svc != nil {
		s.devices = svc
	}
}

// SetMetricsService attaches a custom data-dir-backed Metrics & GeoIP service.
func (s *Server) SetMetricsService(svc *metrics.Service) {
	if svc != nil {
		s.metrics = svc
	}
}

// SetSyslogAndAlertServices attaches the runtime Syslog ingestion service and Unified Alerting engine.
func (s *Server) SetSyslogAndAlertServices(sysSvc *syslog.Service, alrtEng *alert.Engine) {
	if sysSvc != nil {
		s.syslog = sysSvc
	}
	if alrtEng != nil {
		s.alerts = alrtEng
	}
}

// SetWiFiService attaches the background Wi-Fi health & RF advisor service.
func (s *Server) SetWiFiService(wSvc *wifi.Service) {
	if wSvc != nil {
		s.wifi = wSvc
	}
}

// SetDNSService attaches the background DNS Query Visibility service.
func (s *Server) SetDNSService(dSvc *dns.Service) {
	if dSvc != nil {
		s.dns = dSvc
	}
}

// SetFirmwareService attaches the background OpenWRT Firmware Update Tracker service.
func (s *Server) SetFirmwareService(fSvc *firmware.Service) {
	if fSvc != nil {
		s.firmware = fSvc
	}
}

// SetSpeedTestService attaches the WAN Speed Test service.
func (s *Server) SetSpeedTestService(stSvc *speedtest.Service) {
	if stSvc != nil {
		s.speedtest = stSvc
	}
}

// Handler returns the root http.Handler wrapped with the zone/session middleware.
func (s *Server) Handler() http.Handler {
	return s.policy.Wrap(s.mux)
}

func (s *Server) registerRoutes() {
	// Minimal unauthenticated health probe (zero network/version leakage).
	s.mux.HandleFunc("GET /api/v1/health", s.handleHealth)

	// Auth status & login/logout endpoints (PRD 0005).
	s.mux.HandleFunc("GET /api/v1/auth/me", s.handleAuthMe)
	s.mux.HandleFunc("GET /auth/login/{provider}", s.handleOAuthLogin)
	s.mux.HandleFunc("GET /auth/callback/{provider}", s.handleOAuthCallback)
	s.mux.HandleFunc("POST /api/v1/auth/breakglass", s.handleBreakGlassLogin)
	s.mux.HandleFunc("POST /api/v1/auth/logout", s.handleLogout)

	// Auth settings, allowlist, sessions & audit (strictly RequireAdmin).
	s.mux.Handle("GET /api/v1/settings/auth", s.policy.RequireAdmin(http.HandlerFunc(s.handleGetAuthSettings)))
	s.mux.Handle("PUT /api/v1/settings/auth", s.policy.RequireAdmin(http.HandlerFunc(s.handleUpdateAuthSettings)))
	s.mux.Handle("GET /api/v1/settings/auth/allowlist", s.policy.RequireAdmin(http.HandlerFunc(s.handleListAllowlist)))
	s.mux.Handle("POST /api/v1/settings/auth/allowlist", s.policy.RequireAdmin(http.HandlerFunc(s.handleCreateAllowlist)))
	s.mux.Handle("PUT /api/v1/settings/auth/allowlist/{id}", s.policy.RequireAdmin(http.HandlerFunc(s.handleUpdateAllowlist)))
	s.mux.Handle("DELETE /api/v1/settings/auth/allowlist/{id}", s.policy.RequireAdmin(http.HandlerFunc(s.handleDeleteAllowlist)))
	s.mux.Handle("GET /api/v1/auth/sessions", s.policy.RequireAdmin(http.HandlerFunc(s.handleListSessions)))
	s.mux.Handle("DELETE /api/v1/auth/sessions/{id}", s.policy.RequireAdmin(http.HandlerFunc(s.handleDeleteSession)))
	s.mux.Handle("DELETE /api/v1/auth/sessions", s.policy.RequireAdmin(http.HandlerFunc(s.handleDeleteAllSessions)))
	s.mux.Handle("GET /api/v1/auth/audit", s.policy.RequireAdmin(http.HandlerFunc(s.handleListAuthAudit)))
	s.mux.Handle("GET /api/v1/settings/encryption", s.policy.RequireAdmin(http.HandlerFunc(s.handleGetEncryptionStatus)))
	s.mux.Handle("POST /api/v1/settings/encryption/backup", s.policy.RequireAdmin(http.HandlerFunc(s.handleRetrieveEncryptionKeyBackup)))

	// Portable Backup/Export & Atomic Restore (PRD 0006 — strictly RequireAdmin).
	s.mux.Handle("GET /api/v1/backup/categories", s.policy.RequireAdmin(http.HandlerFunc(s.handleListBackupCategories)))
	s.mux.Handle("POST /api/v1/backup/export", s.policy.RequireAdmin(http.HandlerFunc(s.handleExportBackup)))
	s.mux.Handle("POST /api/v1/backup/snapshot", s.policy.RequireAdmin(http.HandlerFunc(s.handleDownloadSQLiteSnapshot)))
	s.mux.Handle("POST /api/v1/backup/inspect", s.policy.RequireAdmin(http.HandlerFunc(s.handleInspectBackup)))
	s.mux.Handle("POST /api/v1/backup/restore", s.policy.RequireAdmin(http.HandlerFunc(s.handleRestoreBackup)))

	// System Version & Opt-In GitHub Update Check / Trigger (PRD 0007).
	s.mux.Handle("GET /api/v1/system/version", s.policy.RequireRead(http.HandlerFunc(s.handleSystemVersion)))
	s.mux.Handle("POST /api/v1/system/check-update", s.policy.RequireAdmin(http.HandlerFunc(s.handleCheckGitHubUpdate)))
	s.mux.Handle("GET /api/v1/system/update-status", s.policy.RequireAdmin(http.HandlerFunc(s.handleGetUpdateStatus)))
	s.mux.Handle("POST /api/v1/system/trigger-update", s.policy.RequireAdmin(http.HandlerFunc(s.handleTriggerUpdate)))

	// OpenWRT Reverse Proxy, TLS ACME & DDNS endpoints (strictly RequireAdmin).
	s.mux.Handle("GET /api/v1/reverse-proxy/config", s.policy.RequireAdmin(http.HandlerFunc(s.handleGetReverseProxyConfig)))
	s.mux.Handle("PUT /api/v1/reverse-proxy/config", s.policy.RequireAdmin(http.HandlerFunc(s.handleUpdateReverseProxyConfig)))
	s.mux.Handle("POST /api/v1/reverse-proxy/preflight", s.policy.RequireAdmin(http.HandlerFunc(s.handleReverseProxyPreflight)))
	s.mux.Handle("GET /api/v1/reverse-proxy/preview", s.policy.RequireAdmin(http.HandlerFunc(s.handleReverseProxyPreview)))
	s.mux.Handle("POST /api/v1/reverse-proxy/deploy", s.policy.RequireAdmin(http.HandlerFunc(s.handleReverseProxyDeploy)))
	s.mux.Handle("POST /api/v1/reverse-proxy/remove", s.policy.RequireAdmin(http.HandlerFunc(s.handleReverseProxyRemove)))
	s.mux.Handle("POST /api/v1/reverse-proxy/verify", s.policy.RequireAdmin(http.HandlerFunc(s.handleReverseProxyVerify)))

	// Connected Devices, Offline OUI, WAN Path & On-Demand Live Traffic (PRD 0002).
	s.mux.Handle("GET /api/v1/devices", s.policy.RequireRead(http.HandlerFunc(s.handleListDevices)))
	s.mux.Handle("GET /api/v1/devices/merge-suggestions", s.policy.RequireRead(http.HandlerFunc(s.handleListMergeSuggestions)))
	s.mux.Handle("GET /api/v1/devices/watch-suggestions", s.policy.RequireRead(http.HandlerFunc(s.handleSuggestWatchedDevices)))
	s.mux.Handle("GET /api/v1/devices/{id}", s.policy.RequireRead(http.HandlerFunc(s.handleGetDevice)))
	s.mux.Handle("GET /api/v1/devices/{id}/path", s.policy.RequireRead(http.HandlerFunc(s.handleDevicePath)))
	s.mux.Handle("GET /api/v1/devices/{id}/traffic/stream", s.policy.RequireRead(http.HandlerFunc(s.handleDeviceTrafficStream)))
	s.mux.Handle("GET /api/v1/devices/{id}/traffic/history", s.policy.RequireRead(http.HandlerFunc(s.handleDeviceTrafficHistory)))
	s.mux.Handle("GET /api/v1/devices/usage-tracker/status", s.policy.RequireRead(http.HandlerFunc(s.handleUsageTrackerStatus)))
	s.mux.Handle("GET /api/v1/oui/status", s.policy.RequireRead(http.HandlerFunc(s.handleOUIStatus)))
	s.mux.Handle("GET /api/v1/settings/devices", s.policy.RequireRead(http.HandlerFunc(s.handleGetDeviceSettings)))

	s.mux.Handle("PATCH /api/v1/devices/{id}", s.policy.RequireAdmin(http.HandlerFunc(s.handlePatchDevice)))
	s.mux.Handle("DELETE /api/v1/devices/{id}", s.policy.RequireAdmin(http.HandlerFunc(s.handleDeleteDevice)))
	s.mux.Handle("POST /api/v1/devices/merge", s.policy.RequireAdmin(http.HandlerFunc(s.handleMergeDevices)))
	s.mux.Handle("POST /api/v1/devices/{id}/split", s.policy.RequireAdmin(http.HandlerFunc(s.handleSplitDevice)))
	s.mux.Handle("POST /api/v1/devices/sync", s.policy.RequireAdmin(http.HandlerFunc(s.handleSyncDevices)))
	s.mux.Handle("POST /api/v1/devices/usage-tracker/install", s.policy.RequireAdmin(http.HandlerFunc(s.handleInstallNLBWMon)))
	s.mux.Handle("POST /api/v1/devices/merge-suggestions/{id}/dismiss", s.policy.RequireAdmin(http.HandlerFunc(s.handleDismissMergeSuggestion)))
	s.mux.Handle("POST /api/v1/oui/download", s.policy.RequireAdmin(http.HandlerFunc(s.handleOUIDownload)))
	s.mux.Handle("POST /api/v1/oui/upload", s.policy.RequireAdmin(http.HandlerFunc(s.handleOUIUpload)))
	s.mux.Handle("PUT /api/v1/settings/devices", s.policy.RequireAdmin(http.HandlerFunc(s.handleUpdateDeviceSettings)))

	// System & Node Metrics, Offline GeoIP & On-Demand External Connections (PRD 0003).
	s.mux.Handle("GET /api/v1/metrics/overview", s.policy.RequireRead(http.HandlerFunc(s.handleMetricsOverview)))
	s.mux.Handle("GET /api/v1/metrics/nodes/{id}", s.policy.RequireRead(http.HandlerFunc(s.handleMetricsNode)))
	s.mux.Handle("GET /api/v1/metrics/stream", s.policy.RequireRead(http.HandlerFunc(s.handleMetricsStream)))
	s.mux.Handle("GET /api/v1/connections/external/stream", s.policy.RequireRead(http.HandlerFunc(s.handleExternalConnectionsStream)))
	s.mux.Handle("GET /api/v1/geoip/status", s.policy.RequireRead(http.HandlerFunc(s.handleGeoIPStatus)))
	s.mux.Handle("GET /api/v1/settings/metrics", s.policy.RequireRead(http.HandlerFunc(s.handleGetMetricsSettings)))
	s.mux.Handle("GET /api/v1/traffic/analysis", s.policy.RequireRead(http.HandlerFunc(s.handleTrafficAnalysis)))

	// Wi-Fi Health, RF Advisor & 802.11r Roaming Analytics (PRD 0010).
	s.mux.Handle("GET /api/v1/wifi/health", s.policy.RequireRead(http.HandlerFunc(s.handleGetWiFiHealth)))
	s.mux.Handle("POST /api/v1/wifi/poll", s.policy.RequireAdmin(http.HandlerFunc(s.handlePollWiFiHealth)))
	s.mux.Handle("POST /api/v1/wifi/scan", s.policy.RequireAdmin(http.HandlerFunc(s.handleScanWiFiNeighbors)))
	s.mux.Handle("POST /api/v1/wifi/recommendations/silence", s.policy.RequireAdmin(http.HandlerFunc(s.handleSilenceWiFiRecommendation)))
	s.mux.Handle("DELETE /api/v1/wifi/recommendations/silence/{id}", s.policy.RequireAdmin(http.HandlerFunc(s.handleUnsilenceWiFiRecommendation)))
	s.mux.Handle("POST /api/v1/wifi/roaming/setup", s.policy.RequireAdmin(http.HandlerFunc(s.handleSetupSSIDRoaming)))

	// DNS Query Visibility & Analytics (PRD 0011)
	s.mux.Handle("GET /api/v1/dns/analytics", s.policy.RequireRead(http.HandlerFunc(s.handleGetDNSAnalytics)))
	s.mux.Handle("POST /api/v1/dns/logging", s.policy.RequireAdmin(http.HandlerFunc(s.handleSetDNSLogging)))

	// OpenWRT Firmware Update Tracker (PRD 0012)
	s.mux.Handle("GET /api/v1/firmware/status", s.policy.RequireRead(http.HandlerFunc(s.handleGetFirmwareStatus)))
	s.mux.Handle("POST /api/v1/firmware/check", s.policy.RequireAdmin(http.HandlerFunc(s.handleCheckFirmwareUpdates)))

	// Scheduled & On-Demand WAN Speed Tests (PRD 0013)
	s.mux.Handle("GET /api/v1/speedtest/history", s.policy.RequireRead(http.HandlerFunc(s.handleGetSpeedTestHistory)))
	s.mux.Handle("POST /api/v1/speedtest/run", s.policy.RequireAdmin(http.HandlerFunc(s.handleRunSpeedTest)))
	s.mux.Handle("PUT /api/v1/speedtest/schedule", s.policy.RequireAdmin(http.HandlerFunc(s.handleUpdateSpeedTestSchedule)))

	// OpenWRT Nginx Manager & External Nginx UI Link — strictly internal LAN only (PRD 0015)
	s.mux.Handle("GET /api/v1/nginx/status", s.policy.RequireInternal(http.HandlerFunc(s.handleGetNginxStatus)))
	s.mux.Handle("GET /api/v1/nginx/site", s.policy.RequireInternal(http.HandlerFunc(s.handleGetNginxSite)))
	s.mux.Handle("PUT /api/v1/nginx/site", s.policy.RequireInternalAdmin(http.HandlerFunc(s.handleSaveNginxSite)))
	s.mux.Handle("POST /api/v1/nginx/site/toggle", s.policy.RequireInternalAdmin(http.HandlerFunc(s.handleToggleNginxSite)))
	s.mux.Handle("DELETE /api/v1/nginx/site", s.policy.RequireInternalAdmin(http.HandlerFunc(s.handleDeleteNginxSite)))
	s.mux.Handle("POST /api/v1/nginx/reload", s.policy.RequireInternalAdmin(http.HandlerFunc(s.handleReloadNginx)))
	s.mux.Handle("POST /api/v1/nginx/install", s.policy.RequireInternalAdmin(http.HandlerFunc(s.handleInstallNginx)))
	s.mux.Handle("POST /api/v1/nginx/syslog", s.policy.RequireInternalAdmin(http.HandlerFunc(s.handleSetNginxSyslog)))
	s.mux.Handle("POST /api/v1/nginx/stream/install", s.policy.RequireInternalAdmin(http.HandlerFunc(s.handleInstallNginxStream)))
	s.mux.Handle("PUT /api/v1/nginx/settings", s.policy.RequireInternalAdmin(http.HandlerFunc(s.handleUpdateNginxSettings)))

	s.mux.Handle("POST /api/v1/geoip/download-free", s.policy.RequireAdmin(http.HandlerFunc(s.handleGeoIPDownloadFree)))
	s.mux.Handle("POST /api/v1/geoip/upload", s.policy.RequireAdmin(http.HandlerFunc(s.handleGeoIPUpload)))
	s.mux.Handle("PUT /api/v1/settings/metrics", s.policy.RequireAdmin(http.HandlerFunc(s.handleUpdateMetricsSettings)))

	// Syslog Ingestion, FTS5 Log Explorer & Unified Alerting (PRD 0004).
	s.mux.Handle("GET /api/v1/syslog/listener", s.policy.RequireRead(http.HandlerFunc(s.handleGetSyslogListener)))
	s.mux.Handle("PUT /api/v1/syslog/listener", s.policy.RequireAdmin(http.HandlerFunc(s.handleUpdateSyslogListener)))
	s.mux.Handle("GET /api/v1/settings/syslog", s.policy.RequireRead(http.HandlerFunc(s.handleGetSyslogSettings)))
	s.mux.Handle("PUT /api/v1/settings/syslog", s.policy.RequireAdmin(http.HandlerFunc(s.handleUpdateSyslogSettings)))

	s.mux.Handle("GET /api/v1/syslog/sources", s.policy.RequireRead(http.HandlerFunc(s.handleListSyslogSources)))
	s.mux.Handle("POST /api/v1/syslog/sources", s.policy.RequireAdmin(http.HandlerFunc(s.handleCreateSyslogSource)))
	s.mux.Handle("PUT /api/v1/syslog/sources/{id}", s.policy.RequireAdmin(http.HandlerFunc(s.handleUpdateSyslogSource)))
	s.mux.Handle("DELETE /api/v1/syslog/sources/{id}", s.policy.RequireAdmin(http.HandlerFunc(s.handleDeleteSyslogSource)))
	s.mux.Handle("POST /api/v1/syslog/sources/{id}/test", s.policy.RequireAdmin(http.HandlerFunc(s.handleTestSyslogSource)))
	s.mux.Handle("POST /api/v1/syslog/sources/{id}/discover-files", s.policy.RequireAdmin(http.HandlerFunc(s.handleDiscoverSyslogSourceFiles)))
	s.mux.Handle("PUT /api/v1/syslog/sources/{id}/nodes/{node_id}/file", s.policy.RequireAdmin(http.HandlerFunc(s.handleSetSyslogNodeFile)))

	s.mux.Handle("GET /api/v1/syslog/aliases", s.policy.RequireRead(http.HandlerFunc(s.handleListSyslogAliases)))
	s.mux.Handle("POST /api/v1/syslog/aliases", s.policy.RequireAdmin(http.HandlerFunc(s.handleCreateSyslogAlias)))
	s.mux.Handle("DELETE /api/v1/syslog/aliases/{id}", s.policy.RequireAdmin(http.HandlerFunc(s.handleDeleteSyslogAlias)))

	s.mux.Handle("GET /api/v1/logs", s.policy.RequireRead(http.HandlerFunc(s.handleQueryLogs)))
	s.mux.Handle("GET /api/v1/logs/summary", s.policy.RequireRead(http.HandlerFunc(s.handleLogsSummary)))
	s.mux.Handle("GET /api/v1/logs/stream", s.policy.RequireRead(http.HandlerFunc(s.handleLogsStream)))

	s.mux.Handle("GET /api/v1/alerts/channels", s.policy.RequireRead(http.HandlerFunc(s.handleListAlertChannels)))
	s.mux.Handle("POST /api/v1/alerts/channels", s.policy.RequireAdmin(http.HandlerFunc(s.handleCreateAlertChannel)))
	s.mux.Handle("PUT /api/v1/alerts/channels/{id}", s.policy.RequireAdmin(http.HandlerFunc(s.handleUpdateAlertChannel)))
	s.mux.Handle("DELETE /api/v1/alerts/channels/{id}", s.policy.RequireAdmin(http.HandlerFunc(s.handleDeleteAlertChannel)))
	s.mux.Handle("POST /api/v1/alerts/channels/{id}/test", s.policy.RequireAdmin(http.HandlerFunc(s.handleTestAlertChannel)))

	s.mux.Handle("GET /api/v1/alerts/rules", s.policy.RequireRead(http.HandlerFunc(s.handleListAlertRules)))
	s.mux.Handle("POST /api/v1/alerts/rules", s.policy.RequireAdmin(http.HandlerFunc(s.handleCreateAlertRule)))
	s.mux.Handle("PUT /api/v1/alerts/rules/{id}", s.policy.RequireAdmin(http.HandlerFunc(s.handleUpdateAlertRule)))
	s.mux.Handle("DELETE /api/v1/alerts/rules/{id}", s.policy.RequireAdmin(http.HandlerFunc(s.handleDeleteAlertRule)))
	s.mux.Handle("POST /api/v1/alerts/rules/preview", s.policy.RequireRead(http.HandlerFunc(s.handlePreviewAlertRule)))

	s.mux.Handle("GET /api/v1/alerts/events", s.policy.RequireRead(http.HandlerFunc(s.handleListAlertEvents)))
	s.mux.Handle("POST /api/v1/alerts/events/{id}/ack", s.policy.RequireAdmin(http.HandlerFunc(s.handleAckAlertEvent)))
	s.mux.Handle("POST /api/v1/alerts/events/{id}/resolve", s.policy.RequireAdmin(http.HandlerFunc(s.handleResolveAlertEvent)))

	// Environment & Inventory Read endpoints (PRD 0001 + PRD 0005 RequireRead).
	s.mux.Handle("GET /api/v1/environment", s.policy.RequireRead(http.HandlerFunc(s.handleGetEnvironment)))
	s.mux.Handle("GET /api/v1/nodes", s.policy.RequireRead(http.HandlerFunc(s.handleListNodes)))
	s.mux.Handle("GET /api/v1/nodes/{id}", s.policy.RequireRead(http.HandlerFunc(s.handleGetNode)))
	s.mux.Handle("GET /api/v1/vlans", s.policy.RequireRead(http.HandlerFunc(s.handleListVLANs)))
	s.mux.Handle("GET /api/v1/dhcp", s.policy.RequireRead(http.HandlerFunc(s.handleListDHCP)))
	s.mux.Handle("GET /api/v1/wireless", s.policy.RequireRead(http.HandlerFunc(s.handleListWireless)))
	s.mux.Handle("GET /api/v1/changes", s.policy.RequireRead(http.HandlerFunc(s.handleListChanges)))
	s.mux.Handle("GET /api/v1/topology/devices", s.policy.RequireRead(http.HandlerFunc(s.handleListTopologyDevices)))
	s.mux.Handle("GET /api/v1/topology/links", s.policy.RequireRead(http.HandlerFunc(s.handleListTopologyLinks)))

	// Mutation & Discovery Action endpoints (strictly RequireAdmin + CSRF protection).
	s.mux.Handle("POST /api/v1/nodes", s.policy.RequireAdmin(http.HandlerFunc(s.handleCreateNode)))
	s.mux.Handle("PUT /api/v1/nodes/{id}", s.policy.RequireAdmin(http.HandlerFunc(s.handleUpdateNode)))
	s.mux.Handle("PUT /api/v1/nodes/{id}/ports", s.policy.RequireAdmin(http.HandlerFunc(s.handleUpdateNodePorts)))
	s.mux.Handle("PUT /api/v1/nodes/{id}/icon", s.policy.RequireAdmin(http.HandlerFunc(s.handleUpdateNodeIcon)))
	s.mux.Handle("DELETE /api/v1/nodes/{id}", s.policy.RequireAdmin(http.HandlerFunc(s.handleDeleteNode)))
	s.mux.Handle("POST /api/v1/nodes/{id}/test", s.policy.RequireAdmin(http.HandlerFunc(s.handleTestNode)))
	s.mux.Handle("POST /api/v1/nodes/{id}/discover", s.policy.RequireAdmin(http.HandlerFunc(s.handleDiscoverNode)))
	s.mux.Handle("POST /api/v1/nodes/{id}/capabilities/conntrack-acct", s.policy.RequireAdmin(http.HandlerFunc(s.handleEnableConntrackAcct)))
	s.mux.Handle("POST /api/v1/discovery/run", s.policy.RequireAdmin(http.HandlerFunc(s.handleDiscoverAll)))

	s.mux.Handle("PUT /api/v1/vlans/{id}/trust", s.policy.RequireAdmin(http.HandlerFunc(s.handleUpdateVLANTrust)))
	s.mux.Handle("PUT /api/v1/dhcp/servers/{id}", s.policy.RequireAdmin(http.HandlerFunc(s.handleUpdateDHCPServer)))

	s.mux.Handle("POST /api/v1/topology/devices", s.policy.RequireAdmin(http.HandlerFunc(s.handleCreateTopologyDevice)))
	s.mux.Handle("PUT /api/v1/topology/devices/{id}", s.policy.RequireAdmin(http.HandlerFunc(s.handleUpdateTopologyDevice)))
	s.mux.Handle("DELETE /api/v1/topology/devices/{id}", s.policy.RequireAdmin(http.HandlerFunc(s.handleDeleteTopologyDevice)))

	s.mux.Handle("POST /api/v1/topology/links", s.policy.RequireAdmin(http.HandlerFunc(s.handleCreateTopologyLink)))
	s.mux.Handle("PUT /api/v1/topology/links/{id}", s.policy.RequireAdmin(http.HandlerFunc(s.handleUpdateTopologyLink)))
	s.mux.Handle("DELETE /api/v1/topology/links/{id}", s.policy.RequireAdmin(http.HandlerFunc(s.handleDeleteTopologyLink)))
	s.mux.Handle("POST /api/v1/topology/links/{id}/insert-device", s.policy.RequireAdmin(http.HandlerFunc(s.handleInsertIntermediateDevice)))
	s.mux.Handle("PUT /api/v1/topology/layout", s.policy.RequireAdmin(http.HandlerFunc(s.handleSaveTopologyLayout)))
	s.mux.Handle("DELETE /api/v1/topology/layout", s.policy.RequireAdmin(http.HandlerFunc(s.handleClearTopologyLayout)))

	// Embedded React SPA (external unauthenticated requests gated to /login).
	if s.webFS != nil {
		s.mux.Handle("/", s.spaHandler())
	}
}

func (s *Server) spaHandler() http.Handler {
	fileServer := http.FileServer(http.FS(s.webFS))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			writeError(w, http.StatusNotFound, "endpoint not found")
			return
		}

		// Gate external unauthenticated browser traffic before serving app data routes.
		rc := auth.FromContext(r.Context())
		cleanPath := path.Clean("/" + r.URL.Path)
		isStaticAsset := strings.HasPrefix(cleanPath, "/assets/") || cleanPath == "/favicon.svg" || cleanPath == "/manifest.webmanifest"
		if rc.Zone == auth.ZoneExternal && !rc.Authenticated && !isStaticAsset && cleanPath != "/login" {
			http.Redirect(w, r, "/login", http.StatusFound)
			return
		}

		trimmed := strings.TrimPrefix(cleanPath, "/")
		if trimmed != "" {
			if f, err := s.webFS.Open(trimmed); err == nil {
				_ = f.Close()
				fileServer.ServeHTTP(w, r)
				return
			}
		}

		indexBytes, err := fs.ReadFile(s.webFS, "index.html")
		if err != nil {
			writeError(w, http.StatusNotFound, "frontend bundle not built")
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(indexBytes)
	})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
