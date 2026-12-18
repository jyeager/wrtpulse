package collector

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jyeager/wrtpulse/internal/store"
)

// ParseSystemBoard parses `ubus call system board` JSON output.
func ParseSystemBoard(raw []byte, facts *store.NodeFacts) error {
	var payload struct {
		Kernel    string `json:"kernel"`
		Hostname  string `json:"hostname"`
		Model     string `json:"model"`
		BoardName string `json:"board_name"`
		Release   struct {
			Target   string `json:"target"`
			Version  string `json:"version"`
			Revision string `json:"revision"`
		} `json:"release"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return fmt.Errorf("parse system board: %w", err)
	}
	facts.KernelVersion = payload.Kernel
	facts.Hostname = payload.Hostname
	facts.Model = payload.Model
	facts.BoardName = payload.BoardName
	facts.Target = payload.Release.Target
	facts.ReleaseVersion = payload.Release.Version
	facts.ReleaseRevision = payload.Release.Revision
	return nil
}

// ParseSystemInfo parses `ubus call system info` JSON output.
func ParseSystemInfo(raw []byte, facts *store.NodeFacts) error {
	var payload struct {
		Uptime int64 `json:"uptime"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return fmt.Errorf("parse system info: %w", err)
	}
	facts.UptimeSec = payload.Uptime
	return nil
}

// ParseNetworkInterfaceDump parses `ubus call network.interface dump`.
func ParseNetworkInterfaceDump(raw []byte) ([]InterfaceInfo, []store.DHCPServer, error) {
	var payload struct {
		Interface []struct {
			Interface   string `json:"interface"`
			Up          bool   `json:"up"`
			Uptime      int64  `json:"uptime"`
			Proto       string `json:"proto"`
			L3Device    string `json:"l3_device"`
			Device      string `json:"device"`
			IPv4Address []struct {
				Address string `json:"address"`
				Mask    int    `json:"mask"`
			} `json:"ipv4-address"`
			IPv6Address []struct {
				Address string `json:"address"`
				Mask    int    `json:"mask"`
			} `json:"ipv6-address"`
			Route []struct {
				Target  string `json:"target"`
				Mask    int    `json:"mask"`
				Nexthop string `json:"nexthop"`
			} `json:"route"`
			Data map[string]any `json:"data"`
		} `json:"interface"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, nil, fmt.Errorf("parse network.interface dump: %w", err)
	}

	ifaces := make([]InterfaceInfo, 0, len(payload.Interface))
	observedDHCP := make([]store.DHCPServer, 0)
	now := time.Now().UTC()

	for _, item := range payload.Interface {
		dev := item.L3Device
		if dev == "" {
			dev = item.Device
		}
		info := InterfaceInfo{
			Name:      item.Interface,
			Device:    dev,
			Proto:     item.Proto,
			Up:        item.Up,
			UptimeSec: item.Uptime,
		}
		for _, a := range item.IPv4Address {
			if a.Address != "" {
				info.IPv4 = append(info.IPv4, fmt.Sprintf("%s/%d", a.Address, a.Mask))
			}
		}
		for _, a := range item.IPv6Address {
			if a.Address != "" {
				info.IPv6 = append(info.IPv6, fmt.Sprintf("%s/%d", a.Address, a.Mask))
			}
		}
		for _, rt := range item.Route {
			if rt.Target == "0.0.0.0" && rt.Mask == 0 && rt.Nexthop != "" && rt.Nexthop != "0.0.0.0" {
				info.GatewayIP = rt.Nexthop
				break
			}
		}
		if item.Data != nil {
			if srv, ok := item.Data["dhcpserver"].(string); ok && strings.TrimSpace(srv) != "" {
				info.DHCPServer = strings.TrimSpace(srv)
				subnet := ""
				if len(info.IPv4) > 0 {
					if p, err := netip.ParsePrefix(info.IPv4[0]); err == nil {
						subnet = p.Masked().String()
					}
				}
				observedDHCP = append(observedDHCP, store.DHCPServer{
					SubnetCIDR: subnet,
					ServerIP:   info.DHCPServer,
					SourceType: "external_observed",
					Expected:   true,
					Notes:      fmt.Sprintf("Observed upstream DHCP server on interface %q", info.Name),
					UpdatedAt:  now,
				})
			}
		}
		ifaces = append(ifaces, info)
	}
	return ifaces, observedDHCP, nil
}

// ParseNetworkDeviceStatus extracts device MAC addresses from `ubus call network.device status`.
func ParseNetworkDeviceStatus(raw []byte) (map[string]string, []string, error) {
	var payload map[string]struct {
		MacAddr string `json:"macaddr"`
		Type    string `json:"type"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, nil, fmt.Errorf("parse network.device status: %w", err)
	}
	byDev := make(map[string]string, len(payload))
	macSet := make(map[string]struct{})
	for dev, st := range payload {
		mac := normalizeMAC(st.MacAddr)
		if mac == "" || mac == "00:00:00:00:00:00" {
			continue
		}
		byDev[dev] = mac
		macSet[mac] = struct{}{}
	}
	macs := make([]string, 0, len(macSet))
	for m := range macSet {
		macs = append(macs, m)
	}
	sort.Strings(macs)
	return byDev, macs, nil
}

// ParseWirelessStatus parses `ubus call network.wireless status` into radios and VIFs.
func ParseWirelessStatus(nodeID string, raw []byte, netToVLAN map[string]int) ([]store.WirelessRadio, []store.WirelessVIF, error) {
	var payload map[string]struct {
		Disabled bool `json:"disabled"`
		Config   struct {
			Band    string `json:"band"`
			Channel any    `json:"channel"`
			HtMode  string `json:"htmode"`
			TxPower int    `json:"txpower"`
			Country string `json:"country"`
		} `json:"config"`
		Interfaces []struct {
			Ifname string `json:"ifname"`
			Config struct {
				SSID          string   `json:"ssid"`
				Mode          string   `json:"mode"`
				Encryption    string   `json:"encryption"`
				Hidden        bool     `json:"hidden"`
				Disabled      bool     `json:"disabled"`
				Network            []string `json:"network"`
				IEEE80211r         bool     `json:"ieee80211r"`
				MobilityDomain     string   `json:"mobility_domain"`
				FTOverDS           bool     `json:"ft_over_ds"`
				FTPSKGenerateLocal bool     `json:"ft_psk_generate_local"`
				IEEE80211k         bool     `json:"ieee80211k"`
				IEEE80211v         bool     `json:"ieee80211v"`
				BSSTransition      bool     `json:"bss_transition"`
				MeshID             string   `json:"mesh_id"`
				MacAddr            string   `json:"macaddr"`
			} `json:"config"`
		} `json:"interfaces"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, nil, fmt.Errorf("parse network.wireless status: %w", err)
	}

	now := time.Now().UTC()
	radioNames := make([]string, 0, len(payload))
	for name := range payload {
		radioNames = append(radioNames, name)
	}
	sort.Strings(radioNames)

	radios := make([]store.WirelessRadio, 0, len(radioNames))
	vifs := make([]store.WirelessVIF, 0)

	for _, name := range radioNames {
		r := payload[name]
		ch := ""
		if r.Config.Channel != nil {
			ch = fmt.Sprintf("%v", r.Config.Channel)
		}
		band := normalizeBand(r.Config.Band, ch)
		radios = append(radios, store.WirelessRadio{
			NodeID:       nodeID,
			Name:         name,
			Band:         band,
			HWMode:       r.Config.HtMode,
			Channel:      ch,
			ChannelWidth: extractChannelWidth(r.Config.HtMode),
			TXPowerDBm:   r.Config.TxPower,
			Country:      r.Config.Country,
			Disabled:     r.Disabled,
			UpdatedAt:    now,
		})

		for _, iface := range r.Interfaces {
			netName := ""
			vid := 0
			if len(iface.Config.Network) > 0 {
				netName = iface.Config.Network[0]
				if mapped, ok := netToVLAN[netName]; ok {
					vid = mapped
				}
			}
			ssid := iface.Config.SSID
			if ssid == "" && iface.Config.MeshID != "" {
				ssid = iface.Config.MeshID
			}
			vifs = append(vifs, store.WirelessVIF{
				NodeID:        nodeID,
				RadioName:     name,
				Ifname:        iface.Ifname,
				SSID:          ssid,
				BSSID:         normalizeMAC(iface.Config.MacAddr),
				Mode:          iface.Config.Mode,
				Encryption:    iface.Config.Encryption,
				Hidden:        iface.Config.Hidden,
				Disabled:      iface.Config.Disabled || r.Disabled,
				NetworkName:   netName,
				VLANID:             vid,
				Roaming80211r:      iface.Config.IEEE80211r,
				MobilityDomain:     strings.TrimSpace(iface.Config.MobilityDomain),
				FTOverDS:           iface.Config.FTOverDS,
				FTPSKGenerateLocal: iface.Config.FTPSKGenerateLocal,
				IEEE80211k:         iface.Config.IEEE80211k,
				IEEE80211v:         iface.Config.IEEE80211v || iface.Config.BSSTransition,
				MeshID:             iface.Config.MeshID,
				UpdatedAt:          now,
			})
		}
	}
	return radios, vifs, nil
}

// ParseUCINetwork parses `uci show network` output (both modern DSA bridge-vlan
// and legacy swconfig switch_vlan sections) and correlates with L3 interfaces.
func ParseUCINetwork(nodeID, raw string, ifaces []InterfaceInfo) ([]store.VLAN, map[string]int) {
	sections := parseUCISections(raw)
	now := time.Now().UTC()

	// Map device name (e.g., "br-lan.10" or "eth0.20") to L3 InterfaceInfo.
	ifaceByDevice := make(map[string]InterfaceInfo, len(ifaces))
	for _, inf := range ifaces {
		if inf.Device != "" {
			ifaceByDevice[inf.Device] = inf
		}
	}

	vlans := make([]store.VLAN, 0)
	netToVLAN := make(map[string]int)
	seenVLAN := make(map[int]int) // vlan_id -> index in vlans

	for _, sec := range sections {
		if sec.Type != "bridge-vlan" && sec.Type != "switch_vlan" {
			continue
		}
		vid, err := strconv.Atoi(sec.Options["vlan"])
		if err != nil || vid <= 0 || vid > 4094 {
			continue
		}
		bridge := sec.Options["device"]
		if bridge == "" {
			bridge = "br-lan"
		}
		ports := parseUCIVLANPorts(sec.Lists["ports"], sec.Options["ports"])

		vlanDev := fmt.Sprintf("%s.%d", bridge, vid)
		v := store.VLAN{
			NodeID:          nodeID,
			VLANID:          vid,
			Name:            fmt.Sprintf("VLAN %d", vid),
			BridgeName:      bridge,
			InterfaceName:   vlanDev,
			TrustedInternal: true,
			Ports:           ports,
			UpdatedAt:       now,
		}
		if inf, ok := ifaceByDevice[vlanDev]; ok {
			v.Name = inf.Name
			v.InterfaceName = inf.Name
			netToVLAN[inf.Name] = vid
			if len(inf.IPv4) > 0 {
				if p, pErr := netip.ParsePrefix(inf.IPv4[0]); pErr == nil {
					v.SubnetCIDR = p.Masked().String()
					v.GatewayIP = p.Addr().String()
				}
			}
		}
		if idx, exists := seenVLAN[vid]; exists {
			vlans[idx].Ports = mergeVLANPorts(vlans[idx].Ports, ports)
		} else {
			seenVLAN[vid] = len(vlans)
			vlans = append(vlans, v)
		}
	}

	// Also detect L3 interfaces on dotted VLAN devices (e.g. br-lan.30 or eth0.30) even without explicit bridge-vlan section.
	dotVLANRe := regexp.MustCompile(`^([a-zA-Z0-9_-]+)\.(\d+)$`)
	for _, inf := range ifaces {
		m := dotVLANRe.FindStringSubmatch(inf.Device)
		if len(m) != 3 {
			continue
		}
		vid, err := strconv.Atoi(m[2])
		if err != nil || vid <= 0 || vid > 4094 {
			continue
		}
		netToVLAN[inf.Name] = vid
		subnet, gw := "", ""
		if len(inf.IPv4) > 0 {
			if p, pErr := netip.ParsePrefix(inf.IPv4[0]); pErr == nil {
				subnet = p.Masked().String()
				gw = p.Addr().String()
			}
		}
		if idx, exists := seenVLAN[vid]; exists {
			if vlans[idx].SubnetCIDR == "" {
				vlans[idx].SubnetCIDR = subnet
				vlans[idx].GatewayIP = gw
			}
			if vlans[idx].Name == fmt.Sprintf("VLAN %d", vid) && inf.Name != "" {
				vlans[idx].Name = inf.Name
			}
			continue
		}
		seenVLAN[vid] = len(vlans)
		vlans = append(vlans, store.VLAN{
			NodeID:          nodeID,
			VLANID:          vid,
			Name:            inf.Name,
			BridgeName:      m[1],
			InterfaceName:   inf.Name,
			SubnetCIDR:      subnet,
			GatewayIP:       gw,
			TrustedInternal: true,
			Ports:           []store.VLANPort{},
			UpdatedAt:       now,
		})
	}

	// If no explicit VLANs exist on a flat LAN router, represent untagged LAN as VLAN 1.
	if len(vlans) == 0 {
		for _, inf := range ifaces {
			if inf.Name == "lan" && len(inf.IPv4) > 0 {
				subnet, gw := "", ""
				if p, pErr := netip.ParsePrefix(inf.IPv4[0]); pErr == nil {
					subnet = p.Masked().String()
					gw = p.Addr().String()
				}
				netToVLAN["lan"] = 1
				vlans = append(vlans, store.VLAN{
					NodeID:          nodeID,
					VLANID:          1,
					Name:            "lan",
					BridgeName:      inf.Device,
					InterfaceName:   "lan",
					SubnetCIDR:      subnet,
					GatewayIP:       gw,
					TrustedInternal: true,
					Ports:           []store.VLANPort{},
					UpdatedAt:       now,
				})
				break
			}
		}
	}

	sort.Slice(vlans, func(i, j int) bool { return vlans[i].VLANID < vlans[j].VLANID })
	return vlans, netToVLAN
}

// ParseBridgeVLAN parses `bridge vlan show` text output to enrich VLAN port memberships.
func ParseBridgeVLAN(raw string) map[int][]store.VLANPort {
	result := make(map[int][]store.VLANPort)
	var currentPort string
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "port") {
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) == 0 {
			continue
		}
		// Lines starting with whitespace continue the previous port.
		idx := 0
		if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
			currentPort = fields[0]
			idx = 1
		}
		if currentPort == "" || idx >= len(fields) {
			continue
		}
		vid, err := strconv.Atoi(fields[idx])
		if err != nil || vid <= 0 || vid > 4094 {
			continue
		}
		rest := strings.ToLower(strings.Join(fields[idx+1:], " "))
		pvid := strings.Contains(rest, "pvid")
		untagged := strings.Contains(rest, "untagged")
		result[vid] = append(result[vid], store.VLANPort{
			PortName: currentPort,
			Tagged:   !untagged,
			PVID:     pvid,
		})
	}
	return result
}

// ParseUCIDHCP parses `uci show dhcp` output into DHCP pools and detected OpenWRT/relay DHCP servers.
func ParseUCIDHCP(nodeID, raw string, netToVLAN map[string]int, ifaces []InterfaceInfo) ([]store.DHCPPool, []store.DHCPServer) {
	sections := parseUCISections(raw)
	now := time.Now().UTC()

	ifaceByName := make(map[string]InterfaceInfo, len(ifaces))
	for _, inf := range ifaces {
		ifaceByName[inf.Name] = inf
	}

	staticCounts := make(map[string]int)
	totalStatic := 0
	for _, sec := range sections {
		if sec.Type == "host" {
			totalStatic++
			if tag := sec.Options["tag"]; tag != "" {
				staticCounts[tag]++
			}
		}
	}

	pools := make([]store.DHCPPool, 0)
	servers := make([]store.DHCPServer, 0)

	for _, sec := range sections {
		if sec.Type == "dhcp" {
			ifName := sec.Options["interface"]
			if ifName == "" {
				ifName = sec.Name
			}
			ignored := sec.Options["ignore"] == "1"
			startOff, _ := strconv.Atoi(sec.Options["start"])
			limitCnt, _ := strconv.Atoi(sec.Options["limit"])
			leaseTime := sec.Options["leasetime"]
			dhcpv6 := sec.Options["dhcpv6"]
			ra := sec.Options["ra"]
			vid := netToVLAN[ifName]

			pool := store.DHCPPool{
				NodeID:            nodeID,
				VLANID:            vid,
				InterfaceName:     ifName,
				Enabled:           !ignored,
				StartOffset:       startOff,
				LimitCount:        limitCnt,
				LeaseTime:         leaseTime,
				DHCPv6Mode:        dhcpv6,
				RAMode:            ra,
				StaticLeasesCount: totalStatic,
				UpdatedAt:         now,
			}
			pools = append(pools, pool)

			if !ignored {
				inf := ifaceByName[ifName]
				serverIP, subnet := "", ""
				if len(inf.IPv4) > 0 {
					if p, err := netip.ParsePrefix(inf.IPv4[0]); err == nil {
						serverIP = p.Addr().String()
						subnet = p.Masked().String()
					}
				}
				if serverIP != "" {
					servers = append(servers, store.DHCPServer{
						NodeID:     nodeID,
						VLANID:     vid,
						SubnetCIDR: subnet,
						ServerIP:   serverIP,
						ServerMAC:  inf.MAC,
						SourceType: "openwrt_managed",
						Expected:   true,
						Notes:      fmt.Sprintf("OpenWRT dnsmasq/odhcpd on %q", ifName),
						UpdatedAt:  now,
					})
				}
			}
		}

		if sec.Type == "relay" {
			target := sec.Options["server_addr"]
			if target != "" {
				ifName := sec.Options["interface"]
				vid := netToVLAN[ifName]
				servers = append(servers, store.DHCPServer{
					NodeID:     nodeID,
					VLANID:     vid,
					ServerIP:   target,
					SourceType: "relay_target",
					Expected:   true,
					Notes:      fmt.Sprintf("DHCP relay target configured on %q", ifName),
					UpdatedAt:  now,
				})
			}
		}
	}

	sort.Slice(pools, func(i, j int) bool { return pools[i].InterfaceName < pools[j].InterfaceName })
	return pools, servers
}

// ParseBridgeFDB parses `bridge fdb show` output.
func ParseBridgeFDB(raw string) []FDBEntry {
	entries := make([]FDBEntry, 0)
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		mac := normalizeMAC(fields[0])
		if mac == "" {
			continue
		}
		var entry FDBEntry
		entry.MAC = mac
		for i := 1; i < len(fields); i++ {
			switch fields[i] {
			case "dev":
				if i+1 < len(fields) {
					entry.Port = fields[i+1]
					i++
				}
			case "vlan":
				if i+1 < len(fields) {
					entry.VLANID, _ = strconv.Atoi(fields[i+1])
					i++
				}
			case "permanent":
				entry.Permanent = true
			case "self":
				entry.Self = true
			}
		}
		if entry.Port != "" {
			entries = append(entries, entry)
		}
	}
	return entries
}

// ParseMeshStations parses `iw dev <ifname> station dump` output for 802.11s/WDS mesh peers.
func ParseMeshStations(ifname, raw string) []MeshPeer {
	peers := make([]MeshPeer, 0)
	var cur *MeshPeer
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "Station ") {
			if cur != nil {
				peers = append(peers, *cur)
			}
			fields := strings.Fields(trimmed)
			if len(fields) >= 2 {
				cur = &MeshPeer{
					LocalIfname: ifname,
					PeerMAC:     normalizeMAC(fields[1]),
				}
			}
			continue
		}
		if cur != nil && strings.HasPrefix(trimmed, "signal:") {
			fields := strings.Fields(trimmed)
			if len(fields) >= 2 {
				cur.SignalDBm, _ = strconv.Atoi(fields[1])
			}
		}
	}
	if cur != nil {
		peers = append(peers, *cur)
	}
	return peers
}

// ParseIPNeighbors parses `ip -j neigh show` JSON output.
func ParseIPNeighbors(raw []byte) []NeighborHint {
	var rows []struct {
		Dst    string   `json:"dst"`
		Dev    string   `json:"dev"`
		LLAddr string   `json:"lladdr"`
		State  []string `json:"state"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil
	}
	out := make([]NeighborHint, 0, len(rows))
	for _, r := range rows {
		mac := normalizeMAC(r.LLAddr)
		if r.Dst == "" || mac == "" {
			continue
		}
		state := ""
		if len(r.State) > 0 {
			state = r.State[0]
		}
		out = append(out, NeighborHint{
			IP:     r.Dst,
			MAC:    mac,
			Device: r.Dev,
			State:  state,
		})
	}
	return out
}

// ParseIPRoutes parses `ip -j route show` JSON output.
func ParseIPRoutes(raw []byte) []RouteHint {
	var rows []struct {
		Dst     string `json:"dst"`
		Gateway string `json:"gateway"`
		Dev     string `json:"dev"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil
	}
	out := make([]RouteHint, 0, len(rows))
	for _, r := range rows {
		out = append(out, RouteHint{
			Destination: r.Dst,
			Gateway:     r.Gateway,
			Device:      r.Dev,
		})
	}
	return out
}

// InferNodeRole determines a best-effort role ("gateway", "mesh", "ap", "switch") from discovered facts.
func InferNodeRole(ifaces []InterfaceInfo, pools []store.DHCPPool, vifs []store.WirelessVIF) string {
	hasWAN := false
	for _, inf := range ifaces {
		if (inf.Name == "wan" || inf.Name == "wan6") && inf.Up {
			hasWAN = true
			break
		}
	}
	hasActiveDHCP := false
	for _, p := range pools {
		if p.Enabled {
			hasActiveDHCP = true
			break
		}
	}
	if hasWAN || hasActiveDHCP {
		return "gateway"
	}
	hasMesh := false
	hasAP := false
	for _, v := range vifs {
		if v.Disabled {
			continue
		}
		if v.Mode == "mesh" {
			hasMesh = true
		}
		if v.Mode == "ap" {
			hasAP = true
		}
	}
	if hasMesh {
		return "mesh"
	}
	if hasAP {
		return "ap"
	}
	return "switch"
}

type uciSection struct {
	Name    string
	Type    string
	Options map[string]string
	Lists   map[string][]string
}

func parseUCISections(raw string) []*uciSection {
	byName := make(map[string]*uciSection)
	order := make([]*uciSection, 0)
	getOrCreate := func(name string) *uciSection {
		if s, ok := byName[name]; ok {
			return s
		}
		s := &uciSection{
			Name:    name,
			Options: make(map[string]string),
			Lists:   make(map[string][]string),
		}
		byName[name] = s
		order = append(order, s)
		return s
	}

	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		eq := strings.IndexByte(line, '=')
		if eq <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:eq])
		val := strings.TrimSpace(line[eq+1:])
		parts := strings.Split(key, ".")
		if len(parts) < 2 {
			continue
		}
		sec := getOrCreate(parts[1])
		if len(parts) == 2 {
			sec.Type = unquoteUCI(val)
			continue
		}
		opt := parts[2]
		// Space-separated quoted list tokens like 'lan1:u*' 'lan2:t'
		if strings.Contains(val, "' '") {
			tokens := strings.Split(val, "' '")
			for _, tok := range tokens {
				sec.Lists[opt] = append(sec.Lists[opt], unquoteUCI(tok))
			}
			sec.Options[opt] = strings.Join(sec.Lists[opt], " ")
		} else {
			unq := unquoteUCI(val)
			sec.Options[opt] = unq
			sec.Lists[opt] = append(sec.Lists[opt], unq)
		}
	}
	return order
}

func unquoteUCI(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "'")
	v = strings.TrimSuffix(v, "'")
	return v
}

func parseUCIVLANPorts(listVals []string, optVal string) []store.VLANPort {
	tokens := make([]string, 0)
	if len(listVals) > 0 {
		for _, lv := range listVals {
			tokens = append(tokens, strings.Fields(lv)...)
		}
	} else if optVal != "" {
		tokens = append(tokens, strings.Fields(optVal)...)
	}

	ports := make([]store.VLANPort, 0, len(tokens))
	for _, tok := range tokens {
		tok = strings.TrimSpace(tok)
		if tok == "" {
			continue
		}
		name, flags, hasColon := strings.Cut(tok, ":")
		tagged := false
		pvid := false
		if hasColon {
			tagged = strings.Contains(flags, "t")
			pvid = strings.Contains(flags, "*")
		} else if strings.HasSuffix(name, "t") {
			// Legacy swconfig notation like "0t"
			tagged = true
			name = strings.TrimSuffix(name, "t")
		}
		ports = append(ports, store.VLANPort{
			PortName: name,
			Tagged:   tagged,
			PVID:     pvid,
		})
	}
	return ports
}

func mergeVLANPorts(existing, incoming []store.VLANPort) []store.VLANPort {
	byName := make(map[string]store.VLANPort, len(existing)+len(incoming))
	for _, p := range existing {
		byName[p.PortName] = p
	}
	for _, p := range incoming {
		byName[p.PortName] = p
	}
	out := make([]store.VLANPort, 0, len(byName))
	for _, p := range byName {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PortName < out[j].PortName })
	return out
}

func normalizeMAC(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if len(s) != 17 || strings.Count(s, ":") != 5 {
		return ""
	}
	return s
}

func normalizeBand(band, channel string) string {
	switch strings.ToLower(strings.TrimSpace(band)) {
	case "2g", "2.4g", "2.4 ghz":
		return "2.4 GHz"
	case "5g", "5 ghz":
		return "5 GHz"
	case "6g", "6 ghz":
		return "6 GHz"
	}
	if ch, err := strconv.Atoi(channel); err == nil {
		if ch >= 1 && ch <= 14 {
			return "2.4 GHz"
		}
		if ch >= 32 {
			return "5 GHz"
		}
	}
	return band
}

func extractChannelWidth(htmode string) string {
	for _, w := range []string{"320", "160", "80", "40", "20"} {
		if strings.Contains(htmode, w) {
			return w + " MHz"
		}
	}
	return htmode
}
