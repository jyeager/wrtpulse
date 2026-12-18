package devices

import (
	"context"
	"log/slog"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jyeager/wrtpulse/internal/collector"
	"github.com/jyeager/wrtpulse/internal/oui"
	"github.com/jyeager/wrtpulse/internal/store"
)

// ActivityEvent represents a real-time device network activity observation (e.g. from
// live traffic polling or future Phase 6 Syslog DHCPACK / hostapd events).
type ActivityEvent struct {
	MAC           string
	IPAddress     string
	Hostname      string
	NodeID        string
	InterfaceName string
	SSID          string
	EventType     string // "dhcp_ack", "wifi_connect", "traffic", etc.
	ObservedAt    time.Time
}

// DeviceActivityIngestor is the internal low-latency hook for activity-driven presence updates.
type DeviceActivityIngestor interface {
	RecordActivity(ctx context.Context, ev ActivityEvent) error
}

// SyncSummary summarizes a completed device reconciliation pass.
type SyncSummary struct {
	SyncedAt        time.Time `json:"synced_at"`
	NodesPolled     int       `json:"nodes_polled"`
	NodesFailed     int       `json:"nodes_failed"`
	ActiveClients   int       `json:"active_clients"`
	MarkedOffline   int       `json:"marked_offline"`
	ArchivedCount   int       `json:"archived_count"`
	DurationMS      int64     `json:"duration_ms"`
	Warnings        []string  `json:"warnings,omitempty"`
}

// Service coordinates periodic device reconciliation, offline OUI enrichment,
// WAN path computation, and on-demand live traffic streaming.
type Service struct {
	store  *store.Store
	oui    *oui.Database
	ssh    *collector.SSHAdapter
	logger *slog.Logger

	syncMu sync.Mutex

	streamMu sync.Mutex
	streams  map[string]*deviceStream

	usageMu              sync.Mutex
	usageStatus          UsageTrackerStatus
	usageStatusCheckedAt time.Time
}

// NewService creates a Connected Devices Service.
func NewService(s *store.Store, ouiDB *oui.Database, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		store:   s,
		oui:     ouiDB,
		ssh:     collector.NewSSHAdapter(),
		logger:  logger,
		streams: make(map[string]*deviceStream),
	}
}

// OUI returns the active offline MAC manufacturer database.
func (svc *Service) OUI() *oui.Database {
	return svc.oui
}

// StartBackgroundSync launches a gentle background reconciliation loop (default 5m)
// and starts the 30s per-device usage rollup collector (PRD 0008).
func (svc *Service) StartBackgroundSync(ctx context.Context) {
	svc.StartBackgroundUsagePolling(ctx)
	go func() {
		// Brief delay after startup so HTTP server binds immediately.
		select {
		case <-ctx.Done():
			return
		case <-time.After(4 * time.Second):
		}

		if res, err := svc.SyncNow(ctx); err != nil {
			svc.logger.Warn("initial device sync failed", "err", err)
		} else if res.NodesPolled > 0 {
			svc.logger.Info("initial device sync completed",
				"nodes", res.NodesPolled, "active_clients", res.ActiveClients,
				"marked_offline", res.MarkedOffline, "archived", res.ArchivedCount)
		}

		for {
			interval := 300 * time.Second
			if cfg, err := svc.store.GetDeviceSettings(ctx); err == nil && cfg.SyncIntervalSec >= 30 {
				interval = time.Duration(cfg.SyncIntervalSec) * time.Second
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(interval):
				if res, err := svc.SyncNow(ctx); err != nil {
					svc.logger.Warn("periodic device sync failed", "err", err)
				} else {
					svc.logger.Debug("periodic device sync completed",
						"active_clients", res.ActiveClients,
						"marked_offline", res.MarkedOffline,
						"archived", res.ArchivedCount)
				}
			}
		}
	}()
}

// RecordActivity immediately updates last_seen_at and marks a device online on real-time activity.
func (svc *Service) RecordActivity(ctx context.Context, ev ActivityEvent) error {
	mac := strings.ToLower(strings.TrimSpace(ev.MAC))
	if mac == "" {
		return nil
	}
	now := ev.ObservedAt.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	vendor, isRand := svc.oui.Lookup(mac)
	obs := store.ObservedInterface{
		MAC:             mac,
		OUIVendor:       vendor,
		IsRandomizedMAC: isRand,
		Hostname:        strings.TrimSpace(ev.Hostname),
		ConnectionType:  "unknown",
		NodeID:          ev.NodeID,
		InterfaceName:   ev.InterfaceName,
		SSID:            ev.SSID,
		Online:          true,
		ObservedAt:      now,
	}
	if ev.SSID != "" {
		obs.ConnectionType = "wireless"
	}
	if ip := strings.TrimSpace(ev.IPAddress); ip != "" {
		var leaseStart *time.Time
		if ev.EventType == "dhcp_ack" {
			t := now
			leaseStart = &t
		}
		obs.Addresses = []store.ObservedAddress{
			{
				IPAddress:    ip,
				AddressMode:  "unknown",
				LeaseStartAt: leaseStart,
				IsActive:     true,
				LastSeenAt:   now,
			},
		}
	}
	_, err := svc.store.UpsertObservedInterface(ctx, obs)
	return err
}

// SyncNow polls all reachable OpenWRT nodes, correlates stations/FDB/ARP/DHCP against
// PRD 0001's environment metadata, transitions silent clients offline, and archives aged devices.
func (svc *Service) SyncNow(ctx context.Context) (SyncSummary, error) {
	svc.syncMu.Lock()
	defer svc.syncMu.Unlock()

	start := time.Now()
	now := start.UTC()
	summary := SyncSummary{
		SyncedAt: now,
		Warnings: []string{},
	}

	env, err := svc.store.LoadEnvironment(ctx)
	if err != nil {
		return summary, err
	}
	if len(env.Nodes) == 0 {
		return summary, nil
	}

	// Build infrastructure indices from PRD 0001 metadata.
	infraMACs := map[string]bool{}
	for _, n := range env.Nodes {
		if n.Facts != nil {
			for _, m := range n.Facts.MACAddresses {
				infraMACs[strings.ToLower(strings.TrimSpace(m))] = true
			}
		}
	}
	for _, v := range env.WirelessVIFs {
		if v.BSSID != "" {
			infraMACs[strings.ToLower(strings.TrimSpace(v.BSSID))] = true
		}
	}

	// Build gateway set and inter-node trunk ports (including ports leading to
	// intermediate infrastructure devices like MoCA adapters/switches that reach another node).
	gatewayNodeIDs := map[string]bool{}
	for _, n := range env.Nodes {
		role := n.RoleOverride
		if role == "" && n.Facts != nil {
			role = n.Facts.InferredRole
		}
		if strings.EqualFold(role, "gateway") {
			gatewayNodeIDs[n.ID] = true
		}
	}
	infraDevIDs := map[string]bool{}
	for _, td := range env.TopologyDevices {
		if td.Category == "infrastructure" {
			infraDevIDs[td.ID] = true
		}
	}
	// Build adjacency among topology vertices to test whether an infra device connects to another OpenWRT node.
	topoAdj := map[string][]string{}
	for _, l := range env.TopologyLinks {
		if l.Suppressed {
			continue
		}
		a := l.SourceKind + ":" + l.SourceID
		b := l.TargetKind + ":" + l.TargetID
		topoAdj[a] = append(topoAdj[a], b)
		topoAdj[b] = append(topoAdj[b], a)
	}
	reachesOtherNode := func(startInfraKey, originNodeKey string) bool {
		visited := map[string]bool{originNodeKey: true, startInfraKey: true}
		q := []string{startInfraKey}
		for len(q) > 0 {
			cur := q[0]
			q = q[1:]
			for _, nxt := range topoAdj[cur] {
				if visited[nxt] {
					continue
				}
				if strings.HasPrefix(nxt, "node:") && nxt != originNodeKey {
					return true
				}
				visited[nxt] = true
				q = append(q, nxt)
			}
		}
		return false
	}

	trunkPorts := map[string]map[string]bool{}
	addTrunk := func(nodeID, port string) {
		if nodeID == "" || port == "" {
			return
		}
		if trunkPorts[nodeID] == nil {
			trunkPorts[nodeID] = map[string]bool{}
		}
		trunkPorts[nodeID][strings.ToLower(port)] = true
	}
	for _, l := range env.TopologyLinks {
		if l.Suppressed {
			continue
		}
		if l.SourceKind == "node" && l.TargetKind == "node" {
			addTrunk(l.SourceID, l.SourcePort)
			addTrunk(l.TargetID, l.TargetPort)
		} else if l.SourceKind == "node" && l.TargetKind == "topology_device" && infraDevIDs[l.TargetID] {
			if reachesOtherNode("topology_device:"+l.TargetID, "node:"+l.SourceID) {
				addTrunk(l.SourceID, l.SourcePort)
			}
		} else if l.TargetKind == "node" && l.SourceKind == "topology_device" && infraDevIDs[l.SourceID] {
			if reachesOtherNode("topology_device:"+l.SourceID, "node:"+l.TargetID) {
				addTrunk(l.TargetID, l.TargetPort)
			}
		}
	}

	// Wireless VIF + Radio lookup by (node_id, ifname).
	radioByKey := map[string]store.WirelessRadio{}
	for _, r := range env.WirelessRadios {
		radioByKey[r.NodeID+"|"+r.Name] = r
	}
	vifByKey := map[string]store.WirelessVIF{}
	apIfsByNode := map[string][]string{}
	for _, v := range env.WirelessVIFs {
		if v.Ifname != "" {
			vifByKey[v.NodeID+"|"+v.Ifname] = v
			if strings.EqualFold(v.Mode, "ap") && !v.Disabled {
				apIfsByNode[v.NodeID] = append(apIfsByNode[v.NodeID], v.Ifname)
			}
		}
	}

	// VLAN lookup by VLAN ID and subnet prefix.
	type vlanPrefix struct {
		prefix netip.Prefix
		vlanID int
		name   string
	}
	vlanNameByID := map[int]string{}
	var vlanPrefixes []vlanPrefix
	for _, v := range env.VLANs {
		if v.VLANID > 0 && v.Name != "" {
			vlanNameByID[v.VLANID] = v.Name
		}
		if p, pErr := netip.ParsePrefix(strings.TrimSpace(v.SubnetCIDR)); pErr == nil {
			vlanPrefixes = append(vlanPrefixes, vlanPrefix{
				prefix: p,
				vlanID: v.VLANID,
				name:   v.Name,
			})
		}
	}
	matchVLANByIP := func(ipStr string) (int, string) {
		addr, err := netip.ParseAddr(strings.TrimSpace(ipStr))
		if err != nil {
			return 0, ""
		}
		bestBits := -1
		bestID := 0
		bestName := ""
		for _, vp := range vlanPrefixes {
			if vp.prefix.Contains(addr) && vp.prefix.Bits() > bestBits {
				bestBits = vp.prefix.Bits()
				bestID = vp.vlanID
				bestName = vp.name
			}
		}
		return bestID, bestName
	}

	// DHCP pool lease durations & external DHCP server flags per VLAN ID.
	poolLeaseDurByVLAN := map[int]time.Duration{}
	for _, p := range env.DHCPPools {
		if p.Enabled && p.LeaseTime != "" {
			if d := parseLeaseDuration(p.LeaseTime); d > 0 {
				poolLeaseDurByVLAN[p.VLANID] = d
			}
		}
	}
	externalDHCPVLANs := map[int]bool{}
	openwrtDHCPVLANs := map[int]bool{}
	for _, ds := range env.DHCPServers {
		if ds.VLANID <= 0 {
			continue
		}
		if ds.SourceType == "openwrt_pool" {
			openwrtDHCPVLANs[ds.VLANID] = true
		} else if ds.SourceType == "external_observed" {
			externalDHCPVLANs[ds.VLANID] = true
		}
	}

	// Poll all SSH nodes concurrently.
	type nodeResult struct {
		node store.Node
		snap collector.ClientSnapshot
		err  error
	}
	results := make([]nodeResult, 0, len(env.Nodes))
	var resMu sync.Mutex
	var wg sync.WaitGroup
	for _, node := range env.Nodes {
		if node.Transport != "ssh" {
			continue
		}
		n := node
		wg.Add(1)
		go func() {
			defer wg.Done()
			creds, cErr := svc.store.GetNodeCredentials(ctx, n.ID)
			if cErr != nil {
				resMu.Lock()
				results = append(results, nodeResult{node: n, err: cErr})
				resMu.Unlock()
				return
			}
			snap, sErr := svc.ssh.CollectClients(ctx, n, creds, apIfsByNode[n.ID])
			resMu.Lock()
			results = append(results, nodeResult{node: n, snap: snap, err: sErr})
			resMu.Unlock()
		}()
	}
	wg.Wait()

	// Aggregate observations across all nodes by normalized MAC.
	type aggClient struct {
		obs        store.ObservedInterface
		hasWiFi    bool
		hasWired   bool
		wiredScore int // higher = better edge attachment (non-trunk non-gateway > non-trunk gateway > trunk)
		ips        map[string]store.ObservedAddress
		fdbCount   int
	}
	clients := map[string]*aggClient{}
	getOrCreate := func(mac string) *aggClient {
		mac = strings.ToLower(strings.TrimSpace(mac))
		if mac == "" || infraMACs[mac] || isMulticastMAC(mac) {
			return nil
		}
		c, ok := clients[mac]
		if !ok {
			vendor, isRand := svc.oui.Lookup(mac)
			c = &aggClient{
				obs: store.ObservedInterface{
					MAC:             mac,
					OUIVendor:       vendor,
					IsRandomizedMAC: isRand,
					ConnectionType:  "unknown",
					ObservedAt:      now,
				},
				ips: map[string]store.ObservedAddress{},
			}
			clients[mac] = c
		}
		return c
	}

	staticByMAC := map[string]collector.StaticHost{}
	staticByIP := map[string]collector.StaticHost{}
	var allLeases []collector.DHCPLease

	for _, r := range results {
		if r.err != nil {
			summary.NodesFailed++
			summary.Warnings = append(summary.Warnings, r.node.DisplayName+": "+r.err.Error())
			continue
		}
		summary.NodesPolled++

		for _, sh := range r.snap.StaticHosts {
			for _, m := range sh.MACs {
				staticByMAC[m] = sh
			}
			if sh.IP != "" {
				staticByIP[sh.IP] = sh
			}
		}
		allLeases = append(allLeases, r.snap.Leases...)

		// 1. Wireless stations (highest confidence attachment point + online status).
		for _, st := range r.snap.Stations {
			c := getOrCreate(st.MAC)
			if c == nil {
				continue
			}
			c.hasWiFi = true
			c.obs.ConnectionType = "wireless"
			c.obs.NodeID = r.node.ID
			c.obs.InterfaceName = st.Ifname
			c.obs.AttachmentFromL3 = false
			c.obs.SignalDBm = st.SignalDBm
			c.obs.TXRateMbps = st.TXRateMbps
			c.obs.RXRateMbps = st.RXRateMbps
			c.obs.InactiveMS = st.InactiveMS
			c.obs.Online = true
			if vif, ok := vifByKey[r.node.ID+"|"+st.Ifname]; ok {
				c.obs.WirelessVIFID = vif.ID
				c.obs.SSID = vif.SSID
				c.obs.BSSID = vif.BSSID
				if vif.VLANID > 0 {
					c.obs.VLANID = vif.VLANID
					c.obs.VLANName = vlanNameByID[vif.VLANID]
				}
				if radio, rOK := radioByKey[r.node.ID+"|"+vif.RadioName]; rOK {
					c.obs.Band = radio.Band
					c.obs.Channel = radio.Channel
				}
			}
		}

		// 2. Bridge FDB entries (wired clients — prefer non-trunk edge ports over upstream/gateway trunks).
		for _, fdb := range r.snap.FDBEntries {
			if fdb.Permanent || fdb.Self {
				continue
			}
			// Ignore Wi-Fi station interfaces already captured above.
			if _, isAPIf := vifByKey[r.node.ID+"|"+fdb.Port]; isAPIf {
				continue
			}
			c := getOrCreate(fdb.MAC)
			if c == nil || c.hasWiFi {
				continue
			}
			isTrunk := trunkPorts[r.node.ID] != nil && trunkPorts[r.node.ID][strings.ToLower(fdb.Port)]
			isGW := gatewayNodeIDs[r.node.ID]
			score := 1 // trunk on gateway (lowest fallback)
			if isTrunk && !isGW {
				score = 2 // trunk on non-gateway
			} else if !isTrunk && isGW {
				score = 3 // direct access port on gateway
			} else if !isTrunk && !isGW {
				score = 4 // direct access port on edge AP/switch (highest priority)
			}
			if !c.hasWired || score > c.wiredScore {
				c.hasWired = true
				c.wiredScore = score
				c.obs.ConnectionType = "wired"
				c.obs.NodeID = r.node.ID
				c.obs.InterfaceName = fdb.Port
				c.obs.AttachmentFromL3 = false
				if fdb.VLANID > 0 {
					c.obs.VLANID = fdb.VLANID
					c.obs.VLANName = vlanNameByID[fdb.VLANID]
				}
			}
			c.fdbCount++
		}

		// 3. ARP / NDP neighbors.
		for _, neigh := range r.snap.Neighbors {
			if neigh.MAC == "" || neigh.IP == "" {
				continue
			}
			state := strings.ToUpper(strings.TrimSpace(neigh.State))
			if state == "FAILED" || state == "INCOMPLETE" {
				continue
			}
			c := getOrCreate(neigh.MAC)
			if c == nil {
				continue
			}
			active := state == "REACHABLE" || state == "DELAY" || state == "PROBE"
			if active {
				c.obs.Online = true
			}
			if existing, ok := c.ips[neigh.IP]; !ok || active {
				existing.IPAddress = neigh.IP
				existing.IsActive = active || existing.IsActive
				existing.LastSeenAt = now
				if existing.AddressMode == "" {
					existing.AddressMode = "unknown"
				}
				c.ips[neigh.IP] = existing
			}
			if c.obs.NodeID == "" {
				c.obs.NodeID = r.node.ID
				c.obs.InterfaceName = neigh.Device
				c.obs.AttachmentFromL3 = true
			}
		}
	}

	// 4. Correlate DHCP leases (IPv4 dnsmasq + IPv6 odhcpd) and static host reservations.
	ipToMAC := map[string]string{}
	for mac, c := range clients {
		for ip := range c.ips {
			ipToMAC[ip] = mac
		}
	}
	for _, lease := range allLeases {
		mac := lease.MAC
		if mac == "" {
			mac = ipToMAC[lease.IP]
		}
		if mac == "" {
			continue
		}
		c := getOrCreate(mac)
		if c == nil {
			continue
		}
		if lease.Hostname != "" && c.obs.Hostname == "" {
			c.obs.Hostname = lease.Hostname
		}
		addr := c.ips[lease.IP]
		addr.IPAddress = lease.IP
		addr.LastSeenAt = now
		if _, isStatic := staticByMAC[mac]; isStatic {
			addr.AddressMode = "dhcp_static"
		} else if _, isStaticIP := staticByIP[lease.IP]; isStaticIP {
			addr.AddressMode = "dhcp_static"
		} else {
			addr.AddressMode = "dhcp_dynamic"
		}
		if !lease.ExpiresAt.IsZero() {
			exp := lease.ExpiresAt
			addr.LeaseEndAt = &exp
			vid, _ := matchVLANByIP(lease.IP)
			if vid == 0 {
				vid = c.obs.VLANID
			}
			dur := poolLeaseDurByVLAN[vid]
			if dur == 0 {
				dur = 12 * time.Hour // OpenWRT dnsmasq default leasetime
			}
			startEst := exp.Add(-dur)
			addr.LeaseStartAt = &startEst
			addr.LeaseStartEstimated = true
		}
		if c.obs.Online {
			addr.IsActive = true
		}
		c.ips[lease.IP] = addr
	}

	// Snapshot previous wireless attachments so we can record client roaming events (PRD 0010).
	type prevWirelessState struct {
		deviceID    string
		displayName string
		iface       store.DeviceInterface
	}
	prevByMAC := map[string]prevWirelessState{}
	nodeNameByID := map[string]string{}
	for _, n := range env.Nodes {
		nodeNameByID[n.ID] = n.DisplayName
	}
	if prevDevs, _, pErr := svc.store.ListDevices(ctx, store.DeviceFilter{IncludeArchived: false}); pErr == nil {
		for _, d := range prevDevs {
			for _, iface := range d.Interfaces {
				if iface.ConnectionType == "wireless" && iface.MAC != "" {
					prevByMAC[strings.ToLower(iface.MAC)] = prevWirelessState{
						deviceID:    d.ID,
						displayName: d.DisplayName,
						iface:       iface,
					}
				}
			}
		}
	}

	// Apply static hostnames, VLAN subnet fallback, and static/external DHCP classification.
	activeMACs := map[string]bool{}
	for mac, c := range clients {
		if sh, ok := staticByMAC[mac]; ok && sh.Name != "" && c.obs.Hostname == "" {
			c.obs.Hostname = sh.Name
		}
		// Wired client with FDB entry + at least one IP is considered online.
		if c.hasWired && len(c.ips) > 0 {
			c.obs.Online = true
		}
		addrs := make([]store.ObservedAddress, 0, len(c.ips))
		for _, a := range c.ips {
			vid, vname := matchVLANByIP(a.IPAddress)
			if c.obs.VLANID == 0 && vid > 0 {
				c.obs.VLANID = vid
				c.obs.VLANName = vname
			}
			if a.AddressMode == "" || a.AddressMode == "unknown" {
				if strings.Contains(a.IPAddress, ":") {
					// IPv6 addresses not in odhcpd are typically SLAAC / link-local (not external DHCP).
					a.AddressMode = "unknown"
				} else if vid > 0 {
					if externalDHCPVLANs[vid] && !openwrtDHCPVLANs[vid] {
						a.AddressMode = "external_dhcp"
					} else if openwrtDHCPVLANs[vid] {
						a.AddressMode = "static_manual"
					}
				}
			}
			addrs = append(addrs, a)
		}
		c.obs.Addresses = addrs

		if c.obs.Online {
			activeMACs[mac] = true
		}
		devID, uErr := svc.store.UpsertObservedInterface(ctx, c.obs)
		if uErr != nil {
			summary.Warnings = append(summary.Warnings, "upsert "+mac+": "+uErr.Error())
		} else if c.hasWiFi && c.obs.Online && c.obs.SSID != "" {
			if prev, ok := prevByMAC[strings.ToLower(mac)]; ok && prev.iface.SSID == c.obs.SSID {
				nodeChanged := prev.iface.NodeID != "" && c.obs.NodeID != "" && prev.iface.NodeID != c.obs.NodeID
				bssidChanged := prev.iface.BSSID != "" && c.obs.BSSID != "" && prev.iface.BSSID != c.obs.BSSID
				if nodeChanged || bssidChanged {
					_ = svc.store.InsertWiFiRoamingEvent(ctx, store.WiFiRoamingEvent{
						DeviceID:      devID,
						MAC:           mac,
						DisplayName:   prev.displayName,
						SSID:          c.obs.SSID,
						FromNodeID:    prev.iface.NodeID,
						FromNodeName:  nodeNameByID[prev.iface.NodeID],
						FromBSSID:     prev.iface.BSSID,
						FromBand:      prev.iface.Band,
						FromChannel:   prev.iface.Channel,
						FromSignalDBm: prev.iface.SignalDBm,
						ToNodeID:      c.obs.NodeID,
						ToNodeName:    nodeNameByID[c.obs.NodeID],
						ToBSSID:       c.obs.BSSID,
						ToBand:        c.obs.Band,
						ToChannel:     c.obs.Channel,
						ToSignalDBm:   c.obs.SignalDBm,
						RoamedAt:      now,
					})
				}
			}
		}
	}

	summary.ActiveClients = len(activeMACs)

	if summary.NodesPolled > 0 {
		if nOff, err := svc.store.MarkStaleInterfacesOffline(ctx, activeMACs, now); err == nil {
			summary.MarkedOffline = nOff
		}
	}
	if nArch, err := svc.store.ArchiveAgedDevices(ctx, now); err == nil {
		summary.ArchivedCount = nArch
	}

	svc.generateMergeSuggestions(ctx)

	summary.DurationMS = time.Since(start).Milliseconds()
	return summary, nil
}

// generateMergeSuggestions creates safe merge suggestions when two distinct logical devices
// share a high-confidence non-generic hostname (e.g. a laptop on both Ethernet and Wi-Fi).
func (svc *Service) generateMergeSuggestions(ctx context.Context) {
	devs, _, err := svc.store.ListDevices(ctx, store.DeviceFilter{IncludeArchived: false})
	if err != nil {
		return
	}
	byHost := map[string][]string{}
	for _, d := range devs {
		seenHost := map[string]bool{}
		for _, iface := range d.Interfaces {
			h := strings.ToLower(strings.TrimSpace(iface.Hostname))
			if h == "" || isGenericHostname(h) || seenHost[h] {
				continue
			}
			seenHost[h] = true
			byHost[h] = append(byHost[h], d.ID)
		}
	}
	for host, ids := range byHost {
		if len(ids) == 2 {
			_ = svc.store.UpsertMergeSuggestion(ctx, ids[0], ids[1], "Matching hostname \""+host+"\" across multiple interfaces")
		}
	}
}

func isGenericHostname(h string) bool {
	if len(h) < 4 {
		return true
	}
	generic := []string{"localhost", "android", "iphone", "ipad", "apple-watch", "macbook", "esp_", "esp-", "tuya", "shelly", "printer", "camera", "chromecast", "amazon-", "galaxy-", "pixel-", "unknown", "openwrt"}
	for _, g := range generic {
		if h == g || strings.HasPrefix(h, g) {
			return true
		}
	}
	return false
}

func isMulticastMAC(mac string) bool {
	parts := strings.Split(mac, ":")
	if len(parts) != 6 {
		return false
	}
	b, err := strconv.ParseUint(parts[0], 16, 8)
	if err != nil {
		return false
	}
	return (b & 0x01) != 0
}

func parseLeaseDuration(raw string) time.Duration {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" || s == "infinite" {
		return 0
	}
	if strings.HasSuffix(s, "d") {
		if n, err := strconv.Atoi(strings.TrimSuffix(s, "d")); err == nil && n > 0 {
			return time.Duration(n) * 24 * time.Hour
		}
	}
	if d, err := time.ParseDuration(s); err == nil && d > 0 {
		return d
	}
	if secs, err := strconv.Atoi(s); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second
	}
	return 0
}
