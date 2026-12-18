package metrics

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jyeager/wrtpulse/internal/collector"
	"github.com/jyeager/wrtpulse/internal/geoip"
	"github.com/jyeager/wrtpulse/internal/store"
)

// ExternalSourceDevice identifies a local PRD 0002 device communicating with an external IP.
type ExternalSourceDevice struct {
	DeviceID    string `json:"device_id,omitempty"`
	DisplayName string `json:"display_name"`
	IP          string `json:"ip"`
}

// ExternalConnection represents one public remote IP being communicated with,
// including its offline GeoIP/ASN location, PTR hostname, source devices, and gray fade-out state.
type ExternalConnection struct {
	RemoteIP      string                 `json:"remote_ip"`
	Hostname      string                 `json:"hostname,omitempty"`
	CountryCode   string                 `json:"country_code,omitempty"`
	CountryName   string                 `json:"country_name,omitempty"`
	City          string                 `json:"city,omitempty"`
	Lat           float64                `json:"lat,omitempty"`
	Lon           float64                `json:"lon,omitempty"`
	HasCoords     bool                   `json:"has_coords"`
	ASN           uint32                 `json:"asn,omitempty"`
	ASOrg         string                 `json:"as_org,omitempty"`
	Protocols     []string               `json:"protocols"`
	Ports         []int                  `json:"ports"`
	FlowCount     int                    `json:"flow_count"`
	RXBytes       uint64                 `json:"rx_bytes"`
	TXBytes       uint64                 `json:"tx_bytes"`
	RXBps         float64                `json:"rx_bps"`
	TXBps         float64                `json:"tx_bps"`
	SourceDevices []ExternalSourceDevice `json:"source_devices"`
	State         string                 `json:"state"` // "active" or "fading"
	FirstSeenAt   time.Time              `json:"first_seen_at"`
	LastActiveAt  time.Time              `json:"last_active_at"`
	FadingSince   *time.Time             `json:"fading_since,omitempty"`
	ClosedAgoSec  int                    `json:"closed_ago_sec,omitempty"`
	FadeProgress  float64                `json:"fade_progress"` // 0.0 (active) -> 1.0 (expiring)
}

// ExternalConnectionsSnapshot is streamed over SSE while the External Connections view is open.
type ExternalConnectionsSnapshot struct {
	TS                    time.Time            `json:"ts"`
	FadeTTLSec            int                  `json:"fade_ttl_sec"`
	GeoIPStatus           geoip.Status         `json:"geoip_status"`
	HomeLat               float64              `json:"home_lat,omitempty"`
	HomeLon               float64              `json:"home_lon,omitempty"`
	HomeLabel             string               `json:"home_label,omitempty"`
	GatewayNodeID         string               `json:"gateway_node_id,omitempty"`
	GatewayNodeName       string               `json:"gateway_node_name,omitempty"`
	ConntrackAcctEnabled  *bool                `json:"conntrack_acct_enabled,omitempty"`
	ActiveCount           int                  `json:"active_count"`
	FadingCount           int                  `json:"fading_count"`
	Connections           []ExternalConnection `json:"connections"`
	Notice                string               `json:"notice,omitempty"`
}

type extConnEntry struct {
	conn     ExternalConnection
	prevRX   uint64
	prevTX   uint64
	prevTS   time.Time
}

// IsPublicIP reports whether ipStr is a globally routable public IPv4/IPv6 address
// (excluding RFC 1918, loopback, link-local, multicast, CGNAT, and ULA).
func IsPublicIP(ipStr string) bool {
	addr, err := netip.ParseAddr(strings.TrimSpace(ipStr))
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified() {
		return false
	}
	if addr.Is4() {
		b := addr.As4()
		// Exclude 100.64.0.0/10 (CGNAT) and 255.255.255.255 broadcast.
		if b[0] == 100 && b[1] >= 64 && b[1] <= 127 {
			return false
		}
		if b[0] == 255 {
			return false
		}
	}
	return true
}

// SubscribeExternalConnections starts (or joins) the strictly on-demand gateway conntrack
// sampler for External Connections, stopping immediately when the last subscriber disconnects.
func (svc *Service) SubscribeExternalConnections(ctx context.Context) (<-chan ExternalConnectionsSnapshot, func()) {
	ch := make(chan ExternalConnectionsSnapshot, 8)

	svc.extMu.Lock()
	first := len(svc.extSubs) == 0
	svc.extSubs[ch] = struct{}{}
	if first {
		loopCtx, cancel := context.WithCancel(context.Background())
		svc.extCancel = cancel
		svc.extState = make(map[string]*extConnEntry)
		go svc.runExternalConnectionsLoop(loopCtx)
	}
	svc.extMu.Unlock()

	var once sync.Once
	unsub := func() {
		once.Do(func() {
			svc.extMu.Lock()
			delete(svc.extSubs, ch)
			remaining := len(svc.extSubs)
			if remaining == 0 && svc.extCancel != nil {
				svc.extCancel()
				svc.extCancel = nil
				svc.extState = make(map[string]*extConnEntry)
			}
			svc.extMu.Unlock()
			close(ch)
		})
	}
	go func() {
		<-ctx.Done()
		unsub()
	}()
	return ch, unsub
}

func (svc *Service) runExternalConnectionsLoop(ctx context.Context) {
	pollAndBroadcast := func() {
		snap := svc.sampleExternalConnections(ctx)
		svc.extMu.Lock()
		for ch := range svc.extSubs {
			select {
			case ch <- snap:
			default:
			}
		}
		svc.extMu.Unlock()
	}

	pollAndBroadcast()

	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			pollAndBroadcast()
		}
	}
}

func (svc *Service) sampleExternalConnections(ctx context.Context) ExternalConnectionsSnapshot {
	now := time.Now().UTC()
	settings, _ := svc.store.GetMetricsSettings(ctx)
	fadeTTL := time.Duration(settings.ExternalFadeSec) * time.Second
	if fadeTTL < 30*time.Second {
		fadeTTL = 120 * time.Second
	}

	snap := ExternalConnectionsSnapshot{
		TS:          now,
		FadeTTLSec:  int(fadeTTL.Seconds()),
		GeoIPStatus: svc.geoip.Status(),
		HomeLat:     settings.HomeLat,
		HomeLon:     settings.HomeLon,
		HomeLabel:   settings.HomeLabel,
		Connections: []ExternalConnection{},
	}

	env, err := svc.store.LoadEnvironment(ctx)
	if err != nil {
		snap.Notice = "Failed to load environment"
		return snap
	}

	var gw *store.Node
	for i := range env.Nodes {
		n := env.Nodes[i]
		role := n.RoleOverride
		if role == "" && n.Facts != nil {
			role = n.Facts.InferredRole
		}
		if strings.EqualFold(role, "gateway") {
			gw = &env.Nodes[i]
			break
		}
	}
	if gw == nil && len(env.Nodes) > 0 {
		gw = &env.Nodes[0]
	}
	if gw == nil || gw.Transport != "ssh" {
		snap.Notice = "An SSH-connected gateway OpenWRT node is required for live External Connections."
		return snap
	}
	snap.GatewayNodeID = gw.ID
	snap.GatewayNodeName = gw.DisplayName
	if gw.Facts != nil {
		snap.ConntrackAcctEnabled = gw.Facts.NFConntrackAcct
	}

	creds, err := svc.store.GetNodeCredentials(ctx, gw.ID)
	if err != nil {
		snap.Notice = "Gateway credentials unavailable"
		return snap
	}
	flows, err := svc.ssh.CollectExternalConntrack(ctx, *gw, creds)
	if err != nil {
		snap.Notice = "Gateway conntrack read failed: " + err.Error()
		return snap
	}

	// If Home Lat/Lon isn't explicitly configured in Settings, auto-locate the gateway origin
	// offline using the NAT'd WAN IP seen in conntrack reply tuples + local GeoIP .mmdb.
	if snap.HomeLat == 0 && snap.HomeLon == 0 && svc.geoip != nil {
		tried := map[string]bool{}
		for _, fl := range flows {
			cand := strings.TrimSpace(fl.ReplyDstIP)
			if cand == "" || tried[cand] {
				continue
			}
			tried[cand] = true
			geo := svc.geoip.Lookup(cand)
			if geo.HasCoords {
				snap.HomeLat = geo.Lat
				snap.HomeLon = geo.Lon
				loc := strings.TrimSpace(strings.Trim(fmt.Sprintf("%s, %s", geo.City, geo.CountryCode), ", "))
				if loc != "" {
					snap.HomeLabel = fmt.Sprintf("%s (%s)", gw.DisplayName, loc)
				} else {
					snap.HomeLabel = gw.DisplayName
				}
				break
			}
		}
	}

	// Map LAN IPs -> PRD 0002 devices.
	devByIP := map[string]ExternalSourceDevice{}
	if devs, _, dErr := svc.store.ListDevices(ctx, store.DeviceFilter{IncludeArchived: false}); dErr == nil {
		for _, d := range devs {
			for _, iface := range d.Interfaces {
				for _, a := range iface.Addresses {
					devByIP[a.IPAddress] = ExternalSourceDevice{
						DeviceID:    d.ID,
						DisplayName: d.DisplayName,
						IP:          a.IPAddress,
					}
				}
			}
		}
	}

	// Prefer exact forward DNS domain names captured by dnsmasq (PRD 0011), falling back to async PTR lookup.
	dnsByIP, _ := svc.store.LookupRecentDNSDomainsByAnswer(ctx, now.Add(-24*time.Hour))
	resolveHost := func(ip string) string {
		if dom := dnsByIP[ip]; dom != "" {
			return dom
		}
		return svc.lookupPTRAsync(ip)
	}

	svc.extMu.Lock()
	conns, activeN, fadingN := ReconcileExternalFlows(svc.extState, flows, devByIP, svc.geoip.Lookup, resolveHost, now, fadeTTL)
	svc.extMu.Unlock()

	snap.Connections = conns
	snap.ActiveCount = activeN
	snap.FadingCount = fadingN
	return snap
}

// ReconcileExternalFlows is a pure, unit-testable state machine that aggregates public
// external flows and drives the `active` -> `fading` (gray decay) -> `expired` lifecycle.
func ReconcileExternalFlows(
	state map[string]*extConnEntry,
	flows []collector.ConntrackFlow,
	devByIP map[string]ExternalSourceDevice,
	geoLookup func(ip string) geoip.GeoResult,
	ptrLookup func(ip string) string,
	now time.Time,
	fadeTTL time.Duration,
) (out []ExternalConnection, activeCount int, fadingCount int) {
	type flowAgg struct {
		protos  map[string]bool
		ports   map[int]bool
		sources map[string]ExternalSourceDevice
		count   int
		rx      uint64
		tx      uint64
		closing bool
	}
	seen := map[string]*flowAgg{}

	for _, f := range flows {
		var remoteIP, localIP string
		if IsPublicIP(f.DstIP) && !IsPublicIP(f.SrcIP) {
			remoteIP = f.DstIP
			localIP = f.SrcIP
		} else if IsPublicIP(f.SrcIP) && !IsPublicIP(f.DstIP) {
			remoteIP = f.SrcIP
			localIP = f.DstIP
		} else {
			continue
		}

		agg, ok := seen[remoteIP]
		if !ok {
			agg = &flowAgg{
				protos:  map[string]bool{},
				ports:   map[int]bool{},
				sources: map[string]ExternalSourceDevice{},
				closing: true,
			}
			seen[remoteIP] = agg
		}
		if f.Protocol != "" {
			agg.protos[strings.ToUpper(f.Protocol)] = true
		}
		if f.DstPort > 0 {
			agg.ports[f.DstPort] = true
		}
		if localIP != "" {
			if d, exists := devByIP[localIP]; exists {
				agg.sources[localIP] = d
			} else {
				agg.sources[localIP] = ExternalSourceDevice{DisplayName: localIP, IP: localIP}
			}
		}
		agg.count++
		agg.rx += f.RXBytes
		agg.tx += f.TXBytes
		if f.State != "TIME_WAIT" && f.State != "CLOSE" && f.State != "FIN_WAIT" {
			agg.closing = false
		}
	}

	// Update active / re-activated entries.
	for remoteIP, agg := range seen {
		entry, exists := state[remoteIP]
		if !exists {
			g := geoLookup(remoteIP)
			entry = &extConnEntry{
				conn: ExternalConnection{
					RemoteIP:    remoteIP,
					CountryCode: g.CountryCode,
					CountryName: g.CountryName,
					City:        g.City,
					Lat:         g.Lat,
					Lon:         g.Lon,
					HasCoords:   g.HasCoords,
					ASN:         g.ASN,
					ASOrg:       g.ASOrg,
					FirstSeenAt: now,
				},
			}
			state[remoteIP] = entry
		} else if !entry.conn.HasCoords {
			// Re-check GeoIP in case user just hot-reloaded an .mmdb file!
			g := geoLookup(remoteIP)
			if g.HasCoords || g.CountryCode != "" || g.ASOrg != "" {
				entry.conn.CountryCode = g.CountryCode
				entry.conn.CountryName = g.CountryName
				entry.conn.City = g.City
				entry.conn.Lat = g.Lat
				entry.conn.Lon = g.Lon
				entry.conn.HasCoords = g.HasCoords
				entry.conn.ASN = g.ASN
				entry.conn.ASOrg = g.ASOrg
			}
		}

		if h := ptrLookup(remoteIP); h != "" {
			entry.conn.Hostname = h
		}

		// Compute rate deltas.
		if !entry.prevTS.IsZero() {
			dt := now.Sub(entry.prevTS).Seconds()
			if dt > 0.2 {
				_, entry.conn.RXBps = ComputeSafeByteDelta(entry.prevRX, agg.rx, dt)
				_, entry.conn.TXBps = ComputeSafeByteDelta(entry.prevTX, agg.tx, dt)
			}
		}
		entry.prevRX = agg.rx
		entry.prevTX = agg.tx
		entry.prevTS = now

		entry.conn.RXBytes = agg.rx
		entry.conn.TXBytes = agg.tx
		entry.conn.FlowCount = agg.count
		entry.conn.Protocols = sortedKeys(agg.protos)
		entry.conn.Ports = sortedIntKeys(agg.ports)
		srcs := make([]ExternalSourceDevice, 0, len(agg.sources))
		for _, sd := range agg.sources {
			srcs = append(srcs, sd)
		}
		sort.Slice(srcs, func(i, j int) bool { return srcs[i].DisplayName < srcs[j].DisplayName })
		entry.conn.SourceDevices = srcs

		if agg.closing {
			if entry.conn.FadingSince == nil {
				t := now
				entry.conn.FadingSince = &t
			}
			entry.conn.State = "fading"
		} else {
			entry.conn.State = "active"
			entry.conn.LastActiveAt = now
			entry.conn.FadingSince = nil
			entry.conn.ClosedAgoSec = 0
			entry.conn.FadeProgress = 0
		}
	}

	// Advance fading / expire entries no longer present in conntrack.
	out = make([]ExternalConnection, 0, len(state))
	for ip, entry := range state {
		if _, stillPresent := seen[ip]; !stillPresent {
			if entry.conn.FadingSince == nil {
				t := now
				entry.conn.FadingSince = &t
			}
			entry.conn.State = "fading"
			entry.conn.FlowCount = 0
			entry.conn.RXBps = 0
			entry.conn.TXBps = 0
		}
		if entry.conn.State == "fading" && entry.conn.FadingSince != nil {
			elapsed := now.Sub(*entry.conn.FadingSince)
			if elapsed >= fadeTTL {
				delete(state, ip)
				continue
			}
			entry.conn.ClosedAgoSec = int(elapsed.Seconds())
			entry.conn.FadeProgress = elapsed.Seconds() / fadeTTL.Seconds()
			if entry.conn.FadeProgress < 0 {
				entry.conn.FadeProgress = 0
			}
			if entry.conn.FadeProgress > 1 {
				entry.conn.FadeProgress = 1
			}
			fadingCount++
		} else {
			activeCount++
		}
		out = append(out, entry.conn)
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].State != out[j].State {
			return out[i].State == "active"
		}
		if out[i].FlowCount != out[j].FlowCount {
			return out[i].FlowCount > out[j].FlowCount
		}
		return (out[i].RXBytes + out[i].TXBytes) > (out[j].RXBytes + out[j].TXBytes)
	})
	return out, activeCount, fadingCount
}

func (svc *Service) lookupPTRAsync(ip string) string {
	now := time.Now()
	svc.ptrMu.RLock()
	e, ok := svc.ptrCache[ip]
	svc.ptrMu.RUnlock()
	if ok && now.Before(e.expiresAt) {
		return e.host
	}
	if ok && e.pending {
		return e.host
	}

	svc.ptrMu.Lock()
	if len(svc.ptrCache) > 2000 {
		svc.ptrCache = make(map[string]ptrEntry)
	}
	svc.ptrCache[ip] = ptrEntry{host: e.host, pending: true, expiresAt: now.Add(30 * time.Second)}
	svc.ptrMu.Unlock()

	go func(target string) {
		ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
		defer cancel()
		names, err := net.DefaultResolver.LookupAddr(ctx, target)
		host := ""
		if err == nil && len(names) > 0 {
			host = strings.TrimSuffix(names[0], ".")
		}
		svc.ptrMu.Lock()
		svc.ptrCache[target] = ptrEntry{
			host:      host,
			expiresAt: time.Now().Add(15 * time.Minute),
			pending:   false,
		}
		svc.ptrMu.Unlock()
	}(ip)

	return e.host
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sortedIntKeys(m map[int]bool) []int {
	out := make([]int, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Ints(out)
	return out
}
