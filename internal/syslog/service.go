package syslog

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jyeager/wrtpulse/internal/collector"
	"github.com/jyeager/wrtpulse/internal/devices"
	"github.com/jyeager/wrtpulse/internal/store"
)

// SyslogConsumer is the extensible interface for syslog ingestion adapters (direct listener,
// external SSH pull, or future Loki/HTTP adapters).
type SyslogConsumer interface {
	Name() string
	Start(ctx context.Context) error
	Stop()
}

// ListenerStatus describes the live runtime state of the built-in UDP/TCP syslog listener.
type ListenerStatus struct {
	Enabled         bool     `json:"enabled"`
	Running         bool     `json:"running"`
	UDPEnabled      bool     `json:"udp_enabled"`
	TCPEnabled      bool     `json:"tcp_enabled"`
	Port            int      `json:"port"`
	RateLimitPerSec int      `json:"rate_limit_per_sec"`
	IngestedCount   uint64   `json:"ingested_count"`
	DroppedCount    uint64   `json:"dropped_count"`
	LastError       string   `json:"last_error,omitempty"`
	OpenWRTUCISnip  string   `json:"openwrt_uci_snippet"`
	DockerPortNote  string   `json:"docker_port_note"`
}

// DiscoverFilesResult is returned by POST /api/v1/syslog/sources/{id}/discover-files.
type DiscoverFilesResult struct {
	AvailableFiles []string               `json:"available_files"`
	NodeFiles      []store.SyslogNodeFile `json:"node_files"`
}

type streamSub struct {
	ch    chan store.SyslogEntry
	query store.SyslogQuery
	re    *regexp.Regexp
}

type rateWindow struct {
	sec   int64
	count int
}

// Service coordinates dual-mode syslog ingestion (Direct UDP/TCP Listener + External SSH Pull),
// batched FTS5 persistence, PRD 0001 node attribution, PRD 0002 real-time enrichment, and alerting fan-out.
type Service struct {
	store    *store.Store
	devSvc   devices.DeviceActivityIngestor
	ssh      *collector.SSHAdapter
	logger   *slog.Logger
	onAlerts func(ctx context.Context, entries []store.SyslogEntry)
	onDNS    func(ctx context.Context, entries []store.SyslogEntry)

	ingestCh chan store.SyslogEntry

	// Direct listener lifecycle
	listenMu     sync.Mutex
	listenCancel context.CancelFunc
	udpConn      *net.UDPConn
	tcpLn        net.Listener
	listenRun    bool
	listenErr    string

	// Counters & per-source rate limiting
	rateMu        sync.Mutex
	rates         map[string]*rateWindow
	ingestedCount uint64
	droppedCount  uint64

	// Live tail SSE subscribers
	subMu sync.Mutex
	subs  map[*streamSub]struct{}

	// Cached node attribution map (refreshed periodically)
	attrMu        sync.RWMutex
	nodeByKey     map[string]string // lower(ip/host/alias) -> nodeID
	nodeNameByID  map[string]string
	attrRefreshed time.Time
}

// NewService creates the Syslog ingestion and explorer service.
func NewService(s *store.Store, devSvc devices.DeviceActivityIngestor, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		store:        s,
		devSvc:       devSvc,
		ssh:          collector.NewSSHAdapter(),
		logger:       logger,
		ingestCh:     make(chan store.SyslogEntry, 4096),
		rates:        make(map[string]*rateWindow),
		subs:         make(map[*streamSub]struct{}),
		nodeByKey:    make(map[string]string),
		nodeNameByID: make(map[string]string),
	}
}

// SetAlertCallback registers the Unified Alerting Engine hook invoked for each persisted log batch.
func (svc *Service) SetAlertCallback(fn func(ctx context.Context, entries []store.SyslogEntry)) {
	svc.onAlerts = fn
}

// SetDNSCallback registers the DNS Query Visibility hook invoked for each persisted syslog batch.
func (svc *Service) SetDNSCallback(fn func(ctx context.Context, entries []store.SyslogEntry)) {
	svc.onDNS = fn
}

// Start launches the batched writer, optional direct listener (OFF by default),
// external SSH pull loop, and hourly retention pruner.
func (svc *Service) Start(ctx context.Context) {
	go svc.runBatchWriter(ctx)
	go svc.runExternalPullLoop(ctx)
	go svc.runPrunerLoop(ctx)
	_ = svc.ReconcileListener(ctx)
}

// ListenerStatus returns the current built-in UDP/TCP listener state and OpenWRT setup helper.
func (svc *Service) ListenerStatus(ctx context.Context) ListenerStatus {
	cfg, _ := svc.store.GetSyslogSettings(ctx)
	svc.listenMu.Lock()
	running := svc.listenRun
	lastErr := svc.listenErr
	svc.listenMu.Unlock()

	svc.rateMu.Lock()
	ingested := svc.ingestedCount
	dropped := svc.droppedCount
	svc.rateMu.Unlock()

	port := cfg.ListenerPort
	if port <= 0 {
		port = 5514
	}
	uci := fmt.Sprintf(`# Run on each OpenWRT router/AP (replace <WRTPULSE_IP> with your wrtpulse host IP):
uci set system.@system[0].log_ip='<WRTPULSE_IP>'
uci set system.@system[0].log_port='%d'
uci set system.@system[0].log_proto='udp'
uci set system.@system[0].log_remote='1'
uci commit system
/etc/init.d/log restart`, port)

	return ListenerStatus{
		Enabled:         cfg.ListenerEnabled,
		Running:         running,
		UDPEnabled:      cfg.ListenerUDPEnabled,
		TCPEnabled:      cfg.ListenerTCPEnabled,
		Port:            port,
		RateLimitPerSec: cfg.RateLimitPerSec,
		IngestedCount:   ingested,
		DroppedCount:    dropped,
		LastError:       lastErr,
		OpenWRTUCISnip:  uci,
		DockerPortNote:  "Docker Compose maps host 514:5514/udp and 514:5514/tcp (or 5514:5514 on rootless Docker).",
	}
}

// ReconcileListener starts, stops, or restarts the built-in UDP/TCP syslog listener based on persisted settings.
func (svc *Service) ReconcileListener(ctx context.Context) error {
	cfg, err := svc.store.GetSyslogSettings(ctx)
	if err != nil {
		return err
	}

	svc.listenMu.Lock()
	// Stop existing sockets first.
	if svc.listenCancel != nil {
		svc.listenCancel()
		svc.listenCancel = nil
	}
	if svc.udpConn != nil {
		_ = svc.udpConn.Close()
		svc.udpConn = nil
	}
	if svc.tcpLn != nil {
		_ = svc.tcpLn.Close()
		svc.tcpLn = nil
	}
	svc.listenRun = false
	svc.listenErr = ""

	if !cfg.ListenerEnabled {
		svc.listenMu.Unlock()
		return nil
	}

	addr := fmt.Sprintf(":%d", cfg.ListenerPort)
	listenCtx, cancel := context.WithCancel(context.Background())
	var errs []string
	startedAny := false

	if cfg.ListenerUDPEnabled {
		udpAddr, rErr := net.ResolveUDPAddr("udp", addr)
		if rErr != nil {
			errs = append(errs, "udp resolve: "+rErr.Error())
		} else if conn, lErr := net.ListenUDP("udp", udpAddr); lErr != nil {
			errs = append(errs, "udp listen: "+lErr.Error())
		} else {
			svc.udpConn = conn
			startedAny = true
			go svc.serveUDP(listenCtx, conn, cfg.RateLimitPerSec)
		}
	}

	if cfg.ListenerTCPEnabled {
		if ln, lErr := net.Listen("tcp", addr); lErr != nil {
			errs = append(errs, "tcp listen: "+lErr.Error())
		} else {
			svc.tcpLn = ln
			startedAny = true
			go svc.serveTCP(listenCtx, ln, cfg.RateLimitPerSec)
		}
	}

	if startedAny {
		svc.listenCancel = cancel
		svc.listenRun = true
		svc.logger.Info("built-in syslog listener started", "addr", addr, "udp", cfg.ListenerUDPEnabled, "tcp", cfg.ListenerTCPEnabled)
	} else {
		cancel()
	}
	if len(errs) > 0 {
		svc.listenErr = strings.Join(errs, "; ")
		svc.logger.Warn("built-in syslog listener error", "err", svc.listenErr)
	}
	svc.listenMu.Unlock()
	return nil
}

func (svc *Service) serveUDP(ctx context.Context, conn *net.UDPConn, rateLimit int) {
	buf := make([]byte, 65535)
	for {
		n, raddr, err := conn.ReadFromUDP(buf)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			continue
		}
		srcIP := ""
		if raddr != nil {
			srcIP = raddr.IP.String()
		}
		line := strings.TrimSpace(string(buf[:n]))
		if line != "" {
			svc.enqueueRawLine(ctx, line, srcIP, "", rateLimit)
		}
	}
}

func (svc *Service) serveTCP(ctx context.Context, ln net.Listener, rateLimit int) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			continue
		}
		go svc.handleTCPConn(ctx, conn, rateLimit)
	}
}

func (svc *Service) handleTCPConn(ctx context.Context, conn net.Conn, rateLimit int) {
	defer func() { _ = conn.Close() }()
	srcIP := ""
	if host, _, err := net.SplitHostPort(conn.RemoteAddr().String()); err == nil {
		srcIP = host
	}
	reader := bufio.NewReaderSize(conn, 32*1024)
	for {
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Minute))
		// Peek to support RFC 6587 octet-counting framing ("<len> <msg>") or newline framing.
		b, err := reader.Peek(1)
		if err != nil {
			return
		}
		var line string
		if b[0] >= '1' && b[0] <= '9' {
			prefix, rErr := reader.ReadString(' ')
			if rErr != nil {
				return
			}
			n, convErr := strconv.Atoi(strings.TrimSpace(prefix))
			if convErr == nil && n > 0 && n <= 65536 {
				payload := make([]byte, n)
				if _, rErr = io.ReadFull(reader, payload); rErr != nil {
					return
				}
				line = string(payload)
			} else {
				rest, _ := reader.ReadString('\n')
				line = prefix + rest
			}
		} else {
			l, rErr := reader.ReadString('\n')
			if rErr != nil && l == "" {
				return
			}
			line = l
		}
		line = strings.TrimSpace(line)
		if line != "" {
			svc.enqueueRawLine(ctx, line, srcIP, "", rateLimit)
		}
	}
}

func (svc *Service) allowSourceRate(sourceKey string, limitPerSec int) bool {
	if limitPerSec <= 0 {
		limitPerSec = 500
	}
	nowSec := time.Now().Unix()
	svc.rateMu.Lock()
	defer svc.rateMu.Unlock()
	w, ok := svc.rates[sourceKey]
	if !ok || w.sec != nowSec {
		svc.rates[sourceKey] = &rateWindow{sec: nowSec, count: 1}
		return true
	}
	if w.count >= limitPerSec {
		svc.droppedCount++
		return false
	}
	w.count++
	return true
}

func (svc *Service) enqueueRawLine(ctx context.Context, rawLine, sourceIP, forcedNodeID string, rateLimit int) {
	rateKey := sourceIP
	if rateKey == "" {
		rateKey = forcedNodeID
	}
	if !svc.allowSourceRate(rateKey, rateLimit) {
		return
	}
	parsed := ParseLine(rawLine, sourceIP, time.Now().UTC())
	nodeID, nodeName := svc.resolveNode(ctx, forcedNodeID, parsed.SourceIP, parsed.SourceHost)

	entry := store.SyslogEntry{
		ReceivedAt: parsed.ReceivedAt,
		EventTS:    parsed.EventTS,
		NodeID:     nodeID,
		NodeName:   nodeName,
		SourceIP:   parsed.SourceIP,
		SourceHost: parsed.SourceHost,
		Facility:   parsed.Facility,
		Severity:   parsed.Severity,
		AppName:    parsed.AppName,
		PID:        parsed.PID,
		EventType:  parsed.Event.EventType,
		Message:    parsed.Message,
		RawLine:    parsed.RawLine,
	}

	// Real-time PRD 0002 enrichment for dnsmasq-dhcp and hostapd events.
	if svc.devSvc != nil && parsed.Event.MAC != "" && (parsed.Event.EventType == "dhcp_ack" || parsed.Event.EventType == "wifi_connect") {
		go func(ev ParsedEvent, nID string, ts time.Time) {
			_ = svc.devSvc.RecordActivity(context.Background(), devices.ActivityEvent{
				MAC:           ev.MAC,
				IPAddress:     ev.IP,
				Hostname:      ev.Hostname,
				NodeID:        nID,
				InterfaceName: ev.Interface,
				EventType:     ev.EventType,
				ObservedAt:    ts,
			})
		}(parsed.Event, nodeID, parsed.EventTS)
	}

	select {
	case svc.ingestCh <- entry:
		svc.rateMu.Lock()
		svc.ingestedCount++
		svc.rateMu.Unlock()
	default:
		svc.rateMu.Lock()
		svc.droppedCount++
		svc.rateMu.Unlock()
	}
}

func (svc *Service) refreshAttributionCache(ctx context.Context) {
	svc.attrMu.RLock()
	fresh := time.Since(svc.attrRefreshed) < 30*time.Second
	svc.attrMu.RUnlock()
	if fresh {
		return
	}

	env, err := svc.store.LoadEnvironment(ctx)
	if err != nil {
		return
	}
	aliases, _ := svc.store.ListSyslogHostAliases(ctx)

	byKey := make(map[string]string)
	names := make(map[string]string)
	for _, n := range env.Nodes {
		names[n.ID] = n.DisplayName
		if n.Host != "" {
			byKey[strings.ToLower(strings.TrimSpace(n.Host))] = n.ID
		}
		if n.DisplayName != "" {
			byKey[strings.ToLower(strings.TrimSpace(n.DisplayName))] = n.ID
		}
		if n.Facts != nil && n.Facts.Hostname != "" {
			byKey[strings.ToLower(strings.TrimSpace(n.Facts.Hostname))] = n.ID
		}
	}
	for _, v := range env.VLANs {
		clean := strings.ToLower(strings.TrimSpace(v.GatewayIP))
		if clean != "" && v.NodeID != "" {
			byKey[clean] = v.NodeID
		}
	}
	for _, a := range aliases {
		byKey[strings.ToLower(strings.TrimSpace(a.Pattern))] = a.NodeID
	}

	svc.attrMu.Lock()
	svc.nodeByKey = byKey
	svc.nodeNameByID = names
	svc.attrRefreshed = time.Now()
	svc.attrMu.Unlock()
}

// InvalidateAttributionCache forces the node-mapping cache to reload on next ingest (e.g., after adding an alias).
func (svc *Service) InvalidateAttributionCache() {
	svc.attrMu.Lock()
	svc.attrRefreshed = time.Time{}
	svc.attrMu.Unlock()
}

func (svc *Service) resolveNode(ctx context.Context, forcedNodeID, sourceIP, sourceHost string) (string, string) {
	svc.refreshAttributionCache(ctx)
	svc.attrMu.RLock()
	defer svc.attrMu.RUnlock()

	if forcedNodeID != "" {
		return forcedNodeID, svc.nodeNameByID[forcedNodeID]
	}
	if sourceHost != "" {
		lower := strings.ToLower(strings.TrimSpace(sourceHost))
		if id, ok := svc.nodeByKey[lower]; ok {
			return id, svc.nodeNameByID[id]
		}
		if short := strings.SplitN(lower, ".", 2)[0]; short != "" {
			if id, ok := svc.nodeByKey[short]; ok {
				return id, svc.nodeNameByID[id]
			}
		}
	}
	if sourceIP != "" {
		if id, ok := svc.nodeByKey[strings.ToLower(strings.TrimSpace(sourceIP))]; ok {
			return id, svc.nodeNameByID[id]
		}
	}
	return "", ""
}

func (svc *Service) runBatchWriter(ctx context.Context) {
	batch := make([]store.SyslogEntry, 0, 100)
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()

	flush := func() {
		if len(batch) == 0 {
			return
		}
		saved, err := svc.store.InsertSyslogEntries(ctx, batch)
		if err != nil {
			svc.logger.Warn("syslog batch insert failed", "count", len(batch), "err", err)
			batch = batch[:0]
			return
		}
		svc.broadcastEntries(saved)
		if svc.onAlerts != nil {
			cp := make([]store.SyslogEntry, len(saved))
			copy(cp, saved)
			go svc.onAlerts(context.Background(), cp)
		}
		if svc.onDNS != nil {
			cp := make([]store.SyslogEntry, len(saved))
			copy(cp, saved)
			go svc.onDNS(context.Background(), cp)
		}
		batch = batch[:0]
	}

	for {
		select {
		case <-ctx.Done():
			flush()
			return
		case entry := <-svc.ingestCh:
			batch = append(batch, entry)
			if len(batch) >= 100 {
				flush()
			}
		case <-ticker.C:
			flush()
		}
	}
}

// SubscribeStream registers a Live Tail SSE client honoring active Log Explorer filters.
func (svc *Service) SubscribeStream(ctx context.Context, q store.SyslogQuery) (<-chan store.SyslogEntry, func()) {
	var re *regexp.Regexp
	if strings.TrimSpace(q.Regex) != "" {
		re, _ = regexp.Compile(q.Regex)
	}
	sub := &streamSub{
		ch:    make(chan store.SyslogEntry, 128),
		query: q,
		re:    re,
	}
	svc.subMu.Lock()
	svc.subs[sub] = struct{}{}
	svc.subMu.Unlock()

	var once sync.Once
	unsub := func() {
		once.Do(func() {
			svc.subMu.Lock()
			delete(svc.subs, sub)
			svc.subMu.Unlock()
			close(sub.ch)
		})
	}
	go func() {
		<-ctx.Done()
		unsub()
	}()
	return sub.ch, unsub
}

func (svc *Service) broadcastEntries(entries []store.SyslogEntry) {
	svc.subMu.Lock()
	defer svc.subMu.Unlock()
	if len(svc.subs) == 0 {
		return
	}
	for _, e := range entries {
		for sub := range svc.subs {
			if MatchesQuery(e, sub.query, sub.re) {
				select {
				case sub.ch <- e:
				default:
				}
			}
		}
	}
}

// MatchesQuery evaluates whether a single SyslogEntry satisfies a structured SyslogQuery
// (used identically by Live Tail streaming and Syslog Alert Rule evaluation).
func MatchesQuery(e store.SyslogEntry, q store.SyslogQuery, compiledRE *regexp.Regexp) bool {
	if len(q.NodeIDs) > 0 || q.IncludeUnowned {
		matched := false
		if q.IncludeUnowned && e.NodeID == "" {
			matched = true
		}
		for _, nid := range q.NodeIDs {
			if e.NodeID == nid {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	if q.SeverityMax != nil && e.Severity > *q.SeverityMax {
		return false
	}
	if len(q.Severities) > 0 {
		ok := false
		for _, s := range q.Severities {
			if e.Severity == s {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	if len(q.AppNames) > 0 {
		ok := false
		lowerApp := strings.ToLower(e.AppName)
		for _, a := range q.AppNames {
			if lowerApp == strings.ToLower(strings.TrimSpace(a)) {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	if q.DeviceID != "" && e.DeviceID != q.DeviceID {
		return false
	}
	if q.HideSelfSSH && store.IsSelfSSHNoise(e.AppName, e.Message) {
		return false
	}
	haystack := strings.ToLower(e.Message + " " + e.AppName + " " + e.SourceHost)
	if trimmedQ := strings.TrimSpace(q.Q); trimmedQ != "" {
		for _, tok := range strings.Fields(strings.ToLower(trimmedQ)) {
			if !strings.Contains(haystack, tok) {
				return false
			}
		}
	}
	if compiledRE != nil && !compiledRE.MatchString(e.Message) && !compiledRE.MatchString(e.RawLine) {
		return false
	}
	if trimmedEx := strings.TrimSpace(q.Exclude); trimmedEx != "" {
		for _, tok := range strings.Fields(strings.ToLower(trimmedEx)) {
			if strings.Contains(haystack, tok) {
				return false
			}
		}
	}
	return true
}

func (svc *Service) runPrunerLoop(ctx context.Context) {
	ticker := time.NewTicker(1 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cfg, err := svc.store.GetSyslogSettings(ctx)
			if err != nil {
				continue
			}
			if deleted, pErr := svc.store.PruneSyslogEntries(ctx, time.Now().UTC(), cfg.RetentionDays, cfg.MaxRows); pErr != nil {
				svc.logger.Warn("syslog retention prune failed", "err", pErr)
			} else if deleted > 0 {
				svc.logger.Info("pruned expired syslog entries", "deleted", deleted)
			}
		}
	}
}

// --- Mode B: External Linux Syslog Server Pull over SSH ---

func syslogSourceAsNode(src store.SyslogSource) store.Node {
	return store.Node{
		ID:                    src.ID,
		DisplayName:           src.Name,
		Host:                  src.Host,
		Transport:             "ssh",
		Port:                  src.Port,
		Username:              src.Username,
		AuthMethod:            src.AuthMethod,
		SSHHostKeyFingerprint: src.SSHHostKeyFingerprint,
	}
}

// TestSource verifies SSH connectivity to an external Linux syslog server and lists files in base_dir.
func (svc *Service) TestSource(ctx context.Context, sourceID string) ([]string, error) {
	src, err := svc.store.GetSyslogSource(ctx, sourceID)
	if err != nil {
		return nil, err
	}
	creds, err := svc.store.GetSyslogSourceCredentials(ctx, sourceID)
	if err != nil {
		return nil, err
	}
	dir := strings.TrimSpace(src.BaseDir)
	if dir == "" {
		dir = "/var/log/openwrt"
	}
	cmd := fmt.Sprintf("ls -1 %s 2>/dev/null || true", shellSingleQuote(dir))
	out, err := svc.ssh.RunCommand(ctx, syslogSourceAsNode(src), creds, cmd)
	if err != nil {
		_ = svc.store.UpdateSyslogSourceStatus(ctx, src.ID, "error", err.Error(), "")
		return nil, err
	}
	files := make([]string, 0)
	for _, line := range strings.Split(out, "\n") {
		name := strings.TrimSpace(line)
		if name != "" {
			files = append(files, path.Join(dir, name))
		}
	}
	_ = svc.store.UpdateSyslogSourceStatus(ctx, src.ID, "connected", "", "")
	return files, nil
}

// DiscoverSourceFiles scans base_dir on the external syslog server and auto-matches one log file
// per registered PRD 0001 OpenWRT node, marking unmatched nodes as `needs_path` (PRD 0004).
func (svc *Service) DiscoverSourceFiles(ctx context.Context, sourceID string) (DiscoverFilesResult, error) {
	files, err := svc.TestSource(ctx, sourceID)
	if err != nil {
		return DiscoverFilesResult{}, err
	}
	src, err := svc.store.GetSyslogSource(ctx, sourceID)
	if err != nil {
		return DiscoverFilesResult{}, err
	}
	env, err := svc.store.LoadEnvironment(ctx)
	if err != nil {
		return DiscoverFilesResult{}, err
	}

	existingByNode := map[string]store.SyslogNodeFile{}
	for _, f := range src.NodeFiles {
		existingByNode[f.NodeID] = f
	}

	fileByLowerBase := map[string]string{}
	for _, fp := range files {
		fileByLowerBase[strings.ToLower(path.Base(fp))] = fp
	}

	for _, n := range env.Nodes {
		if cur, ok := existingByNode[n.ID]; ok && (cur.Status == "excluded" || (cur.Status == "matched" && cur.FilePath != "")) {
			continue
		}
		candidates := make([]string, 0, 6)
		hostname := ""
		if n.Facts != nil && n.Facts.Hostname != "" {
			hostname = n.Facts.Hostname
		}
		if hostname == "" {
			hostname = n.DisplayName
		}
		if src.FilePattern != "" {
			p1 := strings.ReplaceAll(src.FilePattern, "{hostname}", hostname)
			p1 = strings.ReplaceAll(p1, "{ip}", n.Host)
			candidates = append(candidates, strings.ToLower(path.Base(p1)))
		}
		for _, stem := range []string{hostname, n.DisplayName, n.Host} {
			s := strings.ToLower(strings.TrimSpace(stem))
			if s == "" {
				continue
			}
			candidates = append(candidates, s+".log", s, s+".syslog")
		}

		matchedPath := ""
		for _, cand := range candidates {
			if fp, ok := fileByLowerBase[cand]; ok {
				matchedPath = fp
				break
			}
		}
		if matchedPath != "" {
			_ = svc.store.UpsertSyslogNodeFile(ctx, store.SyslogNodeFile{
				SourceID: sourceID,
				NodeID:   n.ID,
				FilePath: matchedPath,
				Status:   "matched",
			})
		} else {
			_ = svc.store.UpsertSyslogNodeFile(ctx, store.SyslogNodeFile{
				SourceID: sourceID,
				NodeID:   n.ID,
				FilePath: "",
				Status:   "needs_path",
			})
		}
	}

	updated, _ := svc.store.ListSyslogNodeFiles(ctx, sourceID)
	return DiscoverFilesResult{
		AvailableFiles: files,
		NodeFiles:      updated,
	}, nil
}

func (svc *Service) runExternalPullLoop(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			sources, err := svc.store.ListSyslogSources(ctx)
			if err != nil {
				continue
			}
			cfg, _ := svc.store.GetSyslogSettings(ctx)
			for _, src := range sources {
				if !src.Enabled {
					continue
				}
				svc.pollExternalSource(ctx, src, cfg.RateLimitPerSec)
			}
		}
	}
}

func (svc *Service) pollExternalSource(ctx context.Context, src store.SyslogSource, rateLimit int) {
	creds, err := svc.store.GetSyslogSourceCredentials(ctx, src.ID)
	if err != nil {
		return
	}
	nodeObj := syslogSourceAsNode(src)
	hadErr := ""
	polledAny := false

	for _, nf := range src.NodeFiles {
		if nf.Status != "matched" || strings.TrimSpace(nf.FilePath) == "" {
			continue
		}
		polledAny = true
		cp, hasCP, _ := svc.store.GetSyslogCheckpoint(ctx, src.ID, nf.NodeID, nf.FilePath)

		statCmd := fmt.Sprintf("stat -c '%%i %%s' %s 2>/dev/null || true", shellSingleQuote(nf.FilePath))
		statOut, sErr := svc.ssh.RunCommand(ctx, nodeObj, creds, statCmd)
		if sErr != nil {
			hadErr = sErr.Error()
			continue
		}
		fields := strings.Fields(strings.TrimSpace(statOut))
		if len(fields) < 2 {
			continue
		}
		curInode, _ := strconv.ParseUint(fields[0], 10, 64)
		curSize, _ := strconv.ParseInt(fields[1], 10, 64)

		startOffset, _ := ComputeRotationReadRange(cp.Inode, cp.ByteOffset, hasCP, curInode, curSize, 65536)
		if startOffset >= curSize {
			if !hasCP {
				_ = svc.store.SaveSyslogCheckpoint(ctx, store.SyslogCheckpoint{
					SourceID: src.ID, NodeID: nf.NodeID, FilePath: nf.FilePath, Inode: curInode, ByteOffset: curSize,
				})
			}
			continue
		}

		// Read newly appended bytes (cap at 512 KiB per poll cycle to stay bounded).
		readLen := curSize - startOffset
		if readLen > 512*1024 {
			readLen = 512 * 1024
		}
		readCmd := fmt.Sprintf("dd if=%s bs=1 skip=%d count=%d 2>/dev/null || true", shellSingleQuote(nf.FilePath), startOffset, readLen)
		chunk, rErr := svc.ssh.RunCommand(ctx, nodeObj, creds, readCmd)
		if rErr != nil {
			hadErr = rErr.Error()
			continue
		}

		// Advance offset only through the last complete newline so partial lines aren't split.
		lastNL := strings.LastIndexByte(chunk, '\n')
		if lastNL < 0 {
			continue
		}
		complete := chunk[:lastNL]
		nextOffset := startOffset + int64(lastNL) + 1
		for _, line := range strings.Split(complete, "\n") {
			line = strings.TrimSpace(line)
			if line != "" {
				svc.enqueueRawLine(ctx, line, src.Host, nf.NodeID, rateLimit)
			}
		}
		_ = svc.store.SaveSyslogCheckpoint(ctx, store.SyslogCheckpoint{
			SourceID:   src.ID,
			NodeID:     nf.NodeID,
			FilePath:   nf.FilePath,
			Inode:      curInode,
			ByteOffset: nextOffset,
		})
	}

	if hadErr != "" {
		_ = svc.store.UpdateSyslogSourceStatus(ctx, src.ID, "error", hadErr, "")
	} else if polledAny {
		_ = svc.store.UpdateSyslogSourceStatus(ctx, src.ID, "connected", "", "")
	}
}

func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}
