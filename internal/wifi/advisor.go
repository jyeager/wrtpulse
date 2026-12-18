package wifi

import (
	"fmt"
	"sort"
	"strings"

	"github.com/jyeager/wrtpulse/internal/collector"
	"github.com/jyeager/wrtpulse/internal/store"
)

// Recommendation represents one actionable RF, transmit power, or 802.11r/k/v finding.
type Recommendation struct {
	ID         string   `json:"id"`
	Category   string   `json:"category"` // "channel", "txpower", "roaming_80211r"
	Severity   string   `json:"severity"` // "critical", "warning", "info", "good"
	Title      string   `json:"title"`
	Summary    string   `json:"summary"`
	NodeName   string   `json:"node_name,omitempty"`
	RadioName  string   `json:"radio_name,omitempty"`
	SSID           string   `json:"ssid,omitempty"`
	Band           string   `json:"band,omitempty"`
	Action         string   `json:"action,omitempty"` // e.g. "scan_neighbors"
	UCISnippet     []string `json:"uci_snippet,omitempty"`
	Silenced       bool     `json:"silenced,omitempty"`
	SilencedReason string   `json:"silenced_reason,omitempty"`
	SilencedAt     string   `json:"silenced_at,omitempty"`
}

// RadioHealthSummary combines static radio config with the latest live RF survey & client stats.
type RadioHealthSummary struct {
	NodeID          string  `json:"node_id"`
	NodeName        string  `json:"node_name"`
	RadioName       string  `json:"radio_name"`
	Ifname          string  `json:"ifname,omitempty"`
	Band            string  `json:"band"`
	Channel         string  `json:"channel"`
	ChannelWidth    string  `json:"channel_width,omitempty"`
	TXPowerDBm      int     `json:"tx_power_dbm"`
	NoiseDBm        int     `json:"noise_dbm"`
	BusyPct         float64 `json:"busy_pct"`
	RXBusyPct       float64 `json:"rx_busy_pct"`
	TXBusyPct       float64 `json:"tx_busy_pct"`
	ClientCount     int     `json:"client_count"`
	AvgSignalDBm    float64 `json:"avg_signal_dbm"`
	WeakClientCount int     `json:"weak_client_count"`
	IsMesh            bool    `json:"is_mesh"`
	MeshID            string  `json:"mesh_id,omitempty"`
	SupportedChannels []int   `json:"supported_channels,omitempty"`
	Disabled          bool    `json:"disabled"`
	HasTelemetry    bool    `json:"has_telemetry"`
	UpdatedAt       string  `json:"updated_at,omitempty"`
}

// AnalyzeWiFiHealth evaluates channels, transmit power, and 802.11r/k/v roaming across all nodes.
func AnalyzeWiFiHealth(
	radios []RadioHealthSummary,
	vifs []store.WirelessVIF,
	nodeNames map[string]string,
	neighbors []collector.WiFiNeighborAP,
	ownPeers ...[]collector.WiFiNeighborAP,
) []Recommendation {
	var peers []collector.WiFiNeighborAP
	if len(ownPeers) > 0 {
		peers = ownPeers[0]
	}
	recs := make([]Recommendation, 0)
	recs = append(recs, analyzeChannels(radios, neighbors, peers)...)
	recs = append(recs, analyzeTXPower(radios, peers)...)
	recs = append(recs, analyze80211r(vifs, nodeNames)...)

	sevRank := map[string]int{"critical": 0, "warning": 1, "info": 2, "good": 3}
	sort.SliceStable(recs, func(i, j int) bool {
		if sevRank[recs[i].Severity] != sevRank[recs[j].Severity] {
			return sevRank[recs[i].Severity] < sevRank[recs[j].Severity]
		}
		return recs[i].Title < recs[j].Title
	})
	return recs
}

func analyzeChannels(radios []RadioHealthSummary, neighbors []collector.WiFiNeighborAP, ownPeers []collector.WiFiNeighborAP) []Recommendation {
	var recs []Recommendation

	// Build max measured RSSI between pairs of own OpenWRT APs on the same band (from Scan Neighbors).
	peerRSSI := map[string]int{} // "nodeA|nodeB|band" -> strongest dBm
	for _, p := range ownPeers {
		k1 := p.NodeID + "|" + p.PeerNodeID + "|" + p.Band
		k2 := p.PeerNodeID + "|" + p.NodeID + "|" + p.Band
		if cur, ok := peerRSSI[k1]; !ok || p.SignalDBm > cur {
			peerRSSI[k1] = p.SignalDBm
			peerRSSI[k2] = p.SignalDBm
		}
	}

	// Index external neighbors by observing node for per-room signal-weighted interference checks.
	neighborsByNode := map[string][]collector.WiFiNeighborAP{}
	for _, nb := range neighbors {
		if nb.NodeID != "" {
			neighborsByNode[nb.NodeID] = append(neighborsByNode[nb.NodeID], nb)
		}
	}
	hasNeighborScan := len(neighbors) > 0 || len(ownPeers) > 0

	active24 := make([]RadioHealthSummary, 0)
	active5 := make([]RadioHealthSummary, 0)
	for _, r := range radios {
		if r.Disabled {
			continue
		}
		if strings.HasPrefix(r.Band, "2.4") {
			active24 = append(active24, r)
		} else if strings.HasPrefix(r.Band, "5") {
			active5 = append(active5, r)
		}
	}

	// 1. Joint whole-network channel optimization for 2.4 GHz and 5 GHz.
	// Evaluates all APs on each band together (treating same-mesh peers as one lockstep unit)
	// so recommendations across radios never contradict each other.
	movedRadios := map[string]bool{}
	plan24 := optimizeBandChannelPlan("2.4 GHz", active24, neighborsByNode, neighbors, peerRSSI, hasNeighborScan)
	if plan24.rec != nil {
		recs = append(recs, *plan24.rec)
		for k := range plan24.movedRadioKey {
			movedRadios[k] = true
		}
	}
	plan5 := optimizeBandChannelPlan("5 GHz", active5, neighborsByNode, neighbors, peerRSSI, hasNeighborScan)
	if plan5.rec != nil {
		recs = append(recs, *plan5.rec)
		for k := range plan5.movedRadioKey {
			movedRadios[k] = true
		}
	}

	// 2. Orthogonal channel-width check: 40 MHz bonding on 2.4 GHz hurts stability and IoT compatibility.
	for _, r := range active24 {
		if strings.Contains(r.ChannelWidth, "40") {
			recs = append(recs, Recommendation{
				ID:        fmt.Sprintf("ch-24-40mhz-%s-%s", r.NodeID, r.RadioName),
				Category:  "channel",
				Severity:  "warning",
				Title:     fmt.Sprintf("%s (%s): 40 MHz width on 2.4 GHz", r.NodeName, r.RadioName),
				Summary:   "40 MHz channel bonding on 2.4 GHz consumes two-thirds of the entire band, increases interference, and hurts IoT stability. Use 20 MHz on 2.4 GHz and reserve 80 MHz for 5 GHz.",
				NodeName:  r.NodeName,
				RadioName: r.RadioName,
				Band:      r.Band,
				UCISnippet: []string{
					fmt.Sprintf("uci set wireless.%s.htmode='HT20'", r.RadioName),
					"uci commit wireless && wifi reload",
				},
			})
		}
	}

	// 3. Measured high channel utilization (busy_pct) for radios not already moved by the joint channel plan.
	for _, r := range radios {
		if r.Disabled || !r.HasTelemetry || r.BusyPct < 40 {
			continue
		}
		if movedRadios[r.NodeID+"|"+r.RadioName] {
			continue
		}
		sev := "warning"
		title := fmt.Sprintf("%s (%s %s): Elevated channel utilization (%.0f%% busy)", r.NodeName, r.Band, r.Channel, r.BusyPct)
		if r.BusyPct >= 65 {
			sev = "critical"
			title = fmt.Sprintf("%s (%s %s): Heavy channel congestion (%.0f%% busy)", r.NodeName, r.Band, r.Channel, r.BusyPct)
		}

		if !hasNeighborScan {
			summary := fmt.Sprintf("Channel %s airtime is %.0f%% busy. Run a Neighbor Scan so the joint RF optimizer can check whether a quieter channel plan is available.", r.Channel, r.BusyPct)
			if r.BusyPct >= 65 {
				summary = fmt.Sprintf("Airtime utilization on channel %s is %.0f%% (noise %d dBm). Run a Neighbor Scan so the joint RF optimizer can find a quieter channel plan, or offload clients to 5 GHz.", r.Channel, r.BusyPct, r.NoiseDBm)
			}
			recs = append(recs, Recommendation{
				ID:        fmt.Sprintf("ch-busy-%s-%s", r.NodeID, r.RadioName),
				Category:  "channel",
				Severity:  sev,
				Title:     title,
				Summary:   summary,
				NodeName:  r.NodeName,
				RadioName: r.RadioName,
				Band:      r.Band,
				Action:    "scan_neighbors",
			})
			continue
		}

		curCh, _ := parseRadioChannel(r.Channel)
		is24 := strings.HasPrefix(r.Band, "2.4")
		nodeNbs := neighborsByNode[r.NodeID]
		if len(nodeNbs) == 0 {
			nodeNbs = neighbors
		}
		_, curCount, curLoudest, curSSID := neighborInterferenceScore(nodeNbs, is24, curCh)
		var summary string
		if curCount > 0 {
			name := curSSID
			if name == "" {
				name = "(Hidden)"
			}
			summary = fmt.Sprintf("Channel %s is %.0f%% busy with %d neighboring AP%s detected (strongest: \"%s\" at %d dBm). Joint RF optimization across all APs found no better overall channel swap on %s — offload capable clients to 5 GHz or reduce airtime-heavy traffic.",
				r.Channel, r.BusyPct, curCount, pluralS(curCount), name, curLoudest, r.Band)
		} else {
			summary = fmt.Sprintf("Channel %s is %.0f%% busy, with 0 external neighboring APs detected on this channel — congestion is coming from local client traffic or non-Wi-Fi interference. Consider offloading clients to 5 GHz.",
				r.Channel, r.BusyPct)
		}
		recs = append(recs, Recommendation{
			ID:        fmt.Sprintf("ch-busy-%s-%s", r.NodeID, r.RadioName),
			Category:  "channel",
			Severity:  sev,
			Title:     title,
			Summary:   summary,
			NodeName:  r.NodeName,
			RadioName: r.RadioName,
			Band:      r.Band,
		})
	}

	if len(recs) == 0 && len(radios) > 0 {
		summary := "Joint RF optimization across all active radios found no channel conflicts or beneficial swaps."
		if hasNeighborScan {
			summary = "Joint RF optimization (using your latest neighbor scan and inter-AP signal matrix) confirms your 2.4 GHz and 5 GHz channel plans are already optimal."
		}
		recs = append(recs, Recommendation{
			ID:       "ch-all-good",
			Category: "channel",
			Severity: "good",
			Title:    "Channel plan looks clean",
			Summary:  summary,
		})
	}
	return recs
}

func analyzeTXPower(radios []RadioHealthSummary, ownPeers []collector.WiFiNeighborAP) []Recommendation {
	var recs []Recommendation

	// Flag excessive RF cell overlap between non-mesh own APs measured via Neighbor Scan (> -58 dBm).
	seenOverlap := map[string]bool{}
	for _, p := range ownPeers {
		if p.SignalDBm >= -58 && p.SignalDBm < 0 {
			pairKey := p.NodeID + "|" + p.PeerNodeID + "|" + p.Band
			revKey := p.PeerNodeID + "|" + p.NodeID + "|" + p.Band
			if seenOverlap[pairKey] || seenOverlap[revKey] {
				continue
			}
			seenOverlap[pairKey] = true
			recs = append(recs, Recommendation{
				ID:       fmt.Sprintf("tx-peer-loud-%s-%s-%s", p.NodeID, p.PeerNodeID, p.Band),
				Category: "txpower",
				Severity: "info",
				Title:    fmt.Sprintf("Strong RF overlap (%d dBm) between %s and %s on %s", p.SignalDBm, p.NodeName, p.PeerNodeName, p.Band),
				Summary:  fmt.Sprintf("%s hears %s at %d dBm on %s (ideal inter-AP cell overlap is around -65 to -75 dBm). Reducing transmit power slightly on one or both APs shrinks cell bleed and helps clients roam cleanly.", p.NodeName, p.PeerNodeName, p.SignalDBm, p.Band),
				Band:     p.Band,
			})
		}
	}

	byNode := map[string][]RadioHealthSummary{}
	multiAP := false
	seenNodes := map[string]bool{}
	for _, r := range radios {
		if r.Disabled {
			continue
		}
		byNode[r.NodeID] = append(byNode[r.NodeID], r)
		seenNodes[r.NodeID] = true
	}
	if len(seenNodes) > 1 {
		multiAP = true
	}

	for _, list := range byNode {
		var r24, r5 *RadioHealthSummary
		for i := range list {
			if strings.HasPrefix(list[i].Band, "2.4") && r24 == nil {
				r24 = &list[i]
			} else if strings.HasPrefix(list[i].Band, "5") && r5 == nil {
				r5 = &list[i]
			}
		}

		// Classic 2.4 GHz vs 5 GHz power balance rule: 2.4 GHz propagates ~6-9 dB farther,
		// so equal TX power makes dual-band clients stick to slower 2.4 GHz.
		if r24 != nil && r5 != nil && r24.TXPowerDBm > 0 && r5.TXPowerDBm > 0 {
			delta := r5.TXPowerDBm - r24.TXPowerDBm
			if delta < 5 {
				target24 := r5.TXPowerDBm - 7
				if target24 < 10 {
					target24 = 10
				}
				if target24 > 15 {
					target24 = 15
				}
				recs = append(recs, Recommendation{
					ID:        fmt.Sprintf("tx-balance-%s", r24.NodeID),
					Category:  "txpower",
					Severity:  "warning",
					Title:     fmt.Sprintf("%s: 2.4 GHz TX power (%d dBm) is too close to 5 GHz (%d dBm)", r24.NodeName, r24.TXPowerDBm, r5.TXPowerDBm),
					Summary:   fmt.Sprintf("2.4 GHz travels farther through walls than 5 GHz. Lowering 2.4 GHz to %d dBm (6–9 dBm below 5 GHz) encourages dual-band devices to prefer 5 GHz and roam cleanly between APs.", target24),
					NodeName:  r24.NodeName,
					RadioName: r24.RadioName,
					Band:      "2.4 GHz",
					UCISnippet: []string{
						fmt.Sprintf("uci set wireless.%s.txpower='%d'", r24.RadioName, target24),
						"uci commit wireless && wifi reload",
					},
				})
			}
		}

		for _, r := range list {
			if multiAP && !r.IsMesh && strings.HasPrefix(r.Band, "2.4") && r.TXPowerDBm >= 20 {
				recs = append(recs, Recommendation{
					ID:        fmt.Sprintf("tx-high-24-%s-%s", r.NodeID, r.RadioName),
					Category:  "txpower",
					Severity:  "warning",
					Title:     fmt.Sprintf("%s (%s): High 2.4 GHz TX power (%d dBm) in multi-AP network", r.NodeName, r.RadioName, r.TXPowerDBm),
					Summary:   "Running 2.4 GHz at 20+ dBm across multiple APs creates oversized overlapping cells and sticky clients (phones can hear the AP but can't reply cleanly). Try 12–14 dBm on 2.4 GHz.",
					NodeName:  r.NodeName,
					RadioName: r.RadioName,
					Band:      r.Band,
					UCISnippet: []string{
						fmt.Sprintf("uci set wireless.%s.txpower='13'", r.RadioName),
						"uci commit wireless && wifi reload",
					},
				})
			}

			if r.HasTelemetry && r.WeakClientCount > 0 {
				recs = append(recs, Recommendation{
					ID:        fmt.Sprintf("tx-weak-%s-%s", r.NodeID, r.RadioName),
					Category:  "txpower",
					Severity:  "info",
					Title:     fmt.Sprintf("%s (%s %s): %d weak/sticky client%s (< -75 dBm)", r.NodeName, r.Band, r.Channel, r.WeakClientCount, pluralS(r.WeakClientCount)),
					Summary:   fmt.Sprintf("Average client signal is %.0f dBm with %d client%s below -75 dBm. In a multi-AP network, slightly reducing TX power on neighboring APs and enabling 802.11r/k/v helps sticky clients roam to a closer AP.", r.AvgSignalDBm, r.WeakClientCount, pluralS(r.WeakClientCount)),
					NodeName:  r.NodeName,
					RadioName: r.RadioName,
					Band:      r.Band,
				})
			}
		}
	}

	if len(recs) == 0 && len(radios) > 0 {
		recs = append(recs, Recommendation{
			ID:       "tx-all-good",
			Category: "txpower",
			Severity: "good",
			Title:    "Transmit power balance looks healthy",
			Summary:  "2.4 GHz / 5 GHz TX power levels and client signal distributions look well-balanced.",
		})
	}
	return recs
}

func analyze80211r(vifs []store.WirelessVIF, nodeNames map[string]string) []Recommendation {
	var recs []Recommendation

	bySSID := map[string][]store.WirelessVIF{}
	for _, v := range vifs {
		if v.Disabled || strings.ToLower(v.Mode) != "ap" || strings.TrimSpace(v.SSID) == "" {
			continue
		}
		bySSID[v.SSID] = append(bySSID[v.SSID], v)
	}

	ssids := make([]string, 0, len(bySSID))
	for s := range bySSID {
		ssids = append(ssids, s)
	}
	sort.Strings(ssids)

	for _, ssid := range ssids {
		list := bySSID[ssid]
		uniqueNodes := map[string]bool{}
		rEnabled := 0
		kEnabled := 0
		vEnabled := 0
		ftLocalEnabled := 0
		ftOverDSEnabled := 0
		mobDomains := map[string]bool{}
		encSet := map[string]bool{}
		for _, v := range list {
			uniqueNodes[v.NodeID] = true
			if v.Roaming80211r {
				rEnabled++
			}
			if v.IEEE80211k {
				kEnabled++
			}
			if v.IEEE80211v {
				vEnabled++
			}
			if v.FTPSKGenerateLocal {
				ftLocalEnabled++
			}
			if v.FTOverDS {
				ftOverDSEnabled++
			}
			if v.MobilityDomain != "" {
				mobDomains[strings.ToLower(v.MobilityDomain)] = true
			}
			if v.Encryption != "" {
				encSet[strings.ToLower(v.Encryption)] = true
			}
		}

		isMultiAP := len(uniqueNodes) > 1
		isIoT := strings.Contains(strings.ToLower(ssid), "iot") || strings.Contains(strings.ToLower(ssid), "smart")

		if !isMultiAP {
			continue
		}

		// 1. Inconsistent 802.11r across APs on the same SSID
		if rEnabled > 0 && rEnabled < len(list) {
			recs = append(recs, Recommendation{
				ID:       fmt.Sprintf("r11-inconsistent-%s", ssid),
				Category: "roaming_80211r",
				Severity: "critical",
				Title:    fmt.Sprintf("SSID \"%s\": 802.11r is only enabled on %d of %d AP interfaces", ssid, rEnabled, len(list)),
				Summary:  "Partial 802.11r deployment causes roaming drops when clients move between APs with 802.11r on vs. off. Enable 802.11r consistently across all APs broadcasting this SSID (or disable it on all).",
				SSID:     ssid,
				UCISnippet: []string{
					"# On each AP broadcasting \"" + ssid + "\" (replace @wifi-iface[N]):",
					"uci set wireless.@wifi-iface[N].ieee80211r='1'",
					"uci set wireless.@wifi-iface[N].ft_over_ds='0'",
					"uci set wireless.@wifi-iface[N].ft_psk_generate_local='1'",
					"uci set wireless.@wifi-iface[N].mobility_domain='a1b2'",
					"uci commit wireless && wifi reload",
				},
			})
			continue
		}

		// 2. Multi-AP SSID without 802.11r
		if rEnabled == 0 {
			if isIoT {
				recs = append(recs, Recommendation{
					ID:       fmt.Sprintf("r11-iot-keep-off-%s", ssid),
					Category: "roaming_80211r",
					Severity: "good",
					Title:    fmt.Sprintf("SSID \"%s\": 802.11r disabled (recommended for IoT compatibility)", ssid),
					Summary:  "Many legacy IoT devices (ESP8266/ESP32, smart plugs, older printers) fail to associate when 802.11r is enabled. Keeping 802.11r off on dedicated IoT SSIDs is best practice.",
					SSID:     ssid,
				})
			} else {
				recs = append(recs, Recommendation{
					ID:       fmt.Sprintf("r11-enable-%s", ssid),
					Category: "roaming_80211r",
					Severity: "info",
					Title:    fmt.Sprintf("SSID \"%s\": Enable 802.11r Fast Transition across %d APs", ssid, len(uniqueNodes)),
					Summary:  fmt.Sprintf("\"%s\" is broadcast on %d OpenWRT APs without 802.11r. Enabling 802.11r with ft_psk_generate_local=1, ft_over_ds=0, and a shared 4-hex mobility_domain cuts Wi-Fi roaming handoff time to <50ms for phones and laptops.", ssid, len(uniqueNodes)),
					SSID:     ssid,
					UCISnippet: []string{
						"# Apply on every AP broadcasting \"" + ssid + "\":",
						"uci set wireless.@wifi-iface[N].ieee80211r='1'",
						"uci set wireless.@wifi-iface[N].ft_over_ds='0'",
						"uci set wireless.@wifi-iface[N].ft_psk_generate_local='1'",
						"uci set wireless.@wifi-iface[N].mobility_domain='4f57'",
						"uci set wireless.@wifi-iface[N].ieee80211k='1'",
						"uci set wireless.@wifi-iface[N].bss_transition='1'",
						"uci commit wireless && wifi reload",
					},
				})
			}
			continue
		}

		// 3. 802.11r IS enabled on all APs -> audit its sub-settings!
		if isIoT {
			recs = append(recs, Recommendation{
				ID:       fmt.Sprintf("r11-iot-warn-%s", ssid),
				Category: "roaming_80211r",
				Severity: "warning",
				Title:    fmt.Sprintf("SSID \"%s\": 802.11r enabled on an IoT SSID", ssid),
				Summary:  "Some older IoT devices cannot connect or randomly drop when 802.11r is active. If any smart-home devices struggle to join, consider disabling 802.11r on this IoT SSID.",
				SSID:     ssid,
			})
		}

		if len(mobDomains) > 1 {
			recs = append(recs, Recommendation{
				ID:       fmt.Sprintf("r11-md-mismatch-%s", ssid),
				Category: "roaming_80211r",
				Severity: "critical",
				Title:    fmt.Sprintf("SSID \"%s\": Mismatched 802.11r mobility_domain across APs", ssid),
				Summary:  "APs broadcasting this SSID have different mobility_domain IDs, which prevents Fast Transition roaming from working. Set the exact same 4-character hex mobility_domain on every AP.",
				SSID:     ssid,
				UCISnippet: []string{
					"uci set wireless.@wifi-iface[N].mobility_domain='4f57'",
					"uci commit wireless && wifi reload",
				},
			})
		} else if len(mobDomains) == 0 {
			recs = append(recs, Recommendation{
				ID:       fmt.Sprintf("r11-md-implicit-%s", ssid),
				Category: "roaming_80211r",
				Severity: "info",
				Title:    fmt.Sprintf("SSID \"%s\": Set an explicit shared mobility_domain", ssid),
				Summary:  "OpenWRT derives a default mobility_domain from the SSID hash, but setting an explicit 4-hex mobility_domain guarantees consistency across different OpenWRT versions.",
				SSID:     ssid,
				UCISnippet: []string{
					"uci set wireless.@wifi-iface[N].mobility_domain='4f57'",
					"uci commit wireless && wifi reload",
				},
			})
		}

		// Check ft_psk_generate_local for PSK/SAE networks
		isPSK := false
		for enc := range encSet {
			if strings.Contains(enc, "psk") || strings.Contains(enc, "sae") {
				isPSK = true
			}
		}
		if isPSK && ftLocalEnabled < len(list) {
			recs = append(recs, Recommendation{
				ID:       fmt.Sprintf("r11-ft-local-%s", ssid),
				Category: "roaming_80211r",
				Severity: "warning",
				Title:    fmt.Sprintf("SSID \"%s\": Enable ft_psk_generate_local on all APs", ssid),
				Summary:  "Without ft_psk_generate_local='1', OpenWRT requires manual r0kh/r1kh key-holder lists between every AP pair for 802.11r PSK fast roaming to succeed.",
				SSID:     ssid,
				UCISnippet: []string{
					"uci set wireless.@wifi-iface[N].ft_psk_generate_local='1'",
					"uci commit wireless && wifi reload",
				},
			})
		}

		// Check ft_over_ds
		if ftOverDSEnabled > 0 {
			recs = append(recs, Recommendation{
				ID:       fmt.Sprintf("r11-ft-over-ds-%s", ssid),
				Category: "roaming_80211r",
				Severity: "info",
				Title:    fmt.Sprintf("SSID \"%s\": Consider FT-over-Air (ft_over_ds='0')", ssid),
				Summary:  "FT-over-DS is enabled on one or more APs. FT-over-Air (ft_over_ds='0') is generally more reliable across Apple iOS/macOS, Android, and Intel Wi-Fi clients.",
				SSID:     ssid,
				UCISnippet: []string{
					"uci set wireless.@wifi-iface[N].ft_over_ds='0'",
					"uci commit wireless && wifi reload",
				},
			})
		}

		// Check 802.11k / 802.11v companions
		if kEnabled < len(list) || vEnabled < len(list) {
			recs = append(recs, Recommendation{
				ID:       fmt.Sprintf("r11-kv-%s", ssid),
				Category: "roaming_80211r",
				Severity: "info",
				Title:    fmt.Sprintf("SSID \"%s\": Pair 802.11r with 802.11k & 802.11v (BSS Transition)", ssid),
				Summary:  fmt.Sprintf("802.11k is on %d/%d and 802.11v (bss_transition) is on %d/%d interfaces. Enabling both gives clients neighbor AP reports so they roam earlier instead of sticking to a weak AP.", kEnabled, len(list), vEnabled, len(list)),
				SSID:     ssid,
				UCISnippet: []string{
					"uci set wireless.@wifi-iface[N].ieee80211k='1'",
					"uci set wireless.@wifi-iface[N].bss_transition='1'",
					"uci commit wireless && wifi reload",
				},
			})
		}

		if len(mobDomains) <= 1 && (!isPSK || ftLocalEnabled == len(list)) && kEnabled == len(list) && vEnabled == len(list) && !isIoT {
			recs = append(recs, Recommendation{
				ID:       fmt.Sprintf("r11-good-%s", ssid),
				Category: "roaming_80211r",
				Severity: "good",
				Title:    fmt.Sprintf("SSID \"%s\": 802.11r/k/v fast roaming is well-configured across %d APs", ssid, len(uniqueNodes)),
				Summary:  "All APs broadcasting this SSID have consistent 802.11r, 802.11k, and 802.11v settings.",
				SSID:     ssid,
			})
		}
	}

	_ = nodeNames
	return recs
}

func pickBest24Channel(used map[int][]RadioHealthSummary, neighbors map[int]int, excludeNodeID string) (int, []string) {
	candidates := []int{1, 6, 11}
	best := 1
	bestScore := 1e18
	var bestShared []string
	for _, ch := range candidates {
		otherCount := 0
		busySum := 0.0
		var shared []string
		for _, r := range used[ch] {
			if r.NodeID == excludeNodeID {
				continue
			}
			otherCount++
			busySum += r.BusyPct
			shared = append(shared, r.NodeName)
		}
		// Own-AP count weighs most (1000), then measured airtime busy % (10x), then neighbor AP count (15x).
		score := float64(otherCount)*1000.0 + busySum*10.0 + float64(neighbors[ch])*15.0
		if score < bestScore {
			bestScore = score
			best = ch
			bestShared = shared
		}
	}
	return best, bestShared
}

func block5GHz(ch int) string {
	switch {
	case ch >= 36 && ch <= 48:
		return "36-48 (UNII-1)"
	case ch >= 52 && ch <= 64:
		return "52-64 (UNII-2A DFS)"
	case ch >= 100 && ch <= 112:
		return "100-112 (UNII-2C DFS)"
	case ch >= 116 && ch <= 128:
		return "116-128 (UNII-2C DFS)"
	case ch >= 132 && ch <= 144:
		return "132-144 (UNII-2C DFS)"
	case ch >= 149 && ch <= 161:
		return "149-161 (UNII-3)"
	default:
		return fmt.Sprintf("ch-%d", ch)
	}
}

func intersectChannels(radios []RadioHealthSummary) []int {
	if len(radios) == 0 {
		return nil
	}
	counts := map[int]int{}
	haveData := 0
	for _, r := range radios {
		if len(r.SupportedChannels) == 0 {
			continue
		}
		haveData++
		seen := map[int]bool{}
		for _, ch := range r.SupportedChannels {
			if !seen[ch] {
				seen[ch] = true
				counts[ch]++
			}
		}
	}
	if haveData == 0 {
		return nil
	}
	var out []int
	for ch, c := range counts {
		if c == haveData {
			out = append(out, ch)
		}
	}
	sort.Ints(out)
	return out
}

func pickBest5Channel(usedBlocks map[string]bool, neighbors map[int]int, supported []int, excludeBlock string) (int, bool) {
	// Prefer non-DFS primary 80 MHz channels first (36, 149), then DFS (52, 100, 132),
	// strictly constrained to channels physically supported by this radio and never equal to excludeBlock.
	allCandidates := []int{36, 149, 52, 100, 132}
	candidates := allCandidates
	if len(supported) > 0 {
		supSet := make(map[int]bool, len(supported))
		for _, ch := range supported {
			supSet[ch] = true
		}
		filtered := make([]int, 0, len(allCandidates))
		for _, ch := range allCandidates {
			if supSet[ch] {
				filtered = append(filtered, ch)
			}
		}
		if len(filtered) > 0 {
			candidates = filtered
		} else {
			for _, ch := range supported {
				if ch >= 36 && ch <= 165 {
					filtered = append(filtered, ch)
				}
			}
			if len(filtered) > 0 {
				candidates = filtered
			}
		}
	}

	best := 0
	bestScore := 1 << 30
	bestFree := false
	for _, ch := range candidates {
		blk := block5GHz(ch)
		if excludeBlock != "" && blk == excludeBlock {
			continue
		}
		isFree := !usedBlocks[blk]
		score := 0
		if !isFree {
			score += 100
		}
		if ch >= 52 && ch <= 144 {
			score += 15 // slight preference for non-DFS when tied
		}
		score += neighbors[ch] * 10
		if score < bestScore {
			bestScore = score
			best = ch
			bestFree = isFree
		}
	}
	return best, bestFree
}

func allSameMesh(list []RadioHealthSummary) bool {
	if len(list) < 2 {
		return false
	}
	mid := list[0].MeshID
	if !list[0].IsMesh || mid == "" {
		return false
	}
	for _, r := range list[1:] {
		if !r.IsMesh || r.MeshID != mid {
			return false
		}
	}
	return true
}

func pluralS(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// neighborInterferenceScore computes a signal-weighted external interference score for a target channel.
func neighborInterferenceScore(nbs []collector.WiFiNeighborAP, is24 bool, targetCh int) (score float64, count int, loudestDBm int, loudestSSID string) {
	loudestDBm = -120
	seenBSSID := map[string]bool{}
	targetBlk := ""
	if !is24 {
		targetBlk = block5GHz(targetCh)
	}
	for _, nb := range nbs {
		if nb.Channel <= 0 {
			continue
		}
		if is24 && (nb.Channel < 1 || nb.Channel > 14) {
			continue
		}
		if !is24 && (nb.Channel < 36 || nb.Channel > 165) {
			continue
		}
		overlapWeight := 0.0
		if is24 {
			diff := nb.Channel - targetCh
			if diff < 0 {
				diff = -diff
			}
			switch diff {
			case 0:
				overlapWeight = 1.0
			case 1:
				overlapWeight = 0.7
			case 2:
				overlapWeight = 0.5
			case 3:
				overlapWeight = 0.25
			default:
				continue
			}
		} else {
			if block5GHz(nb.Channel) != targetBlk {
				continue
			}
			overlapWeight = 1.0
		}

		// Deduplicate identical BSSIDs if observed multiple times in the list.
		bkey := strings.ToLower(nb.BSSID)
		if bkey != "" {
			if seenBSSID[bkey] {
				continue
			}
			seenBSSID[bkey] = true
		}

		sigWeight := 0.15
		switch {
		case nb.SignalDBm >= -60:
			sigWeight = 4.0
		case nb.SignalDBm >= -70:
			sigWeight = 2.5
		case nb.SignalDBm >= -80:
			sigWeight = 1.2
		case nb.SignalDBm >= -88:
			sigWeight = 0.5
		}
		score += overlapWeight * sigWeight
		count++
		if nb.SignalDBm > loudestDBm {
			loudestDBm = nb.SignalDBm
			loudestSSID = nb.SSID
		}
	}
	return score, count, loudestDBm, loudestSSID
}

// findCleanerNeighborChannel finds the cleanest valid alternative channel for radio `r`
// based on measured external neighbor interference while respecting hardware channel support and own-AP layout.
func findCleanerNeighborChannel(
	r RadioHealthSummary,
	curCh int,
	nodeNbs []collector.WiFiNeighborAP,
	used24 map[int][]RadioHealthSummary,
	used5Block map[string]bool,
) (bestCh int, bestScore float64, bestCount int) {
	is24 := strings.HasPrefix(r.Band, "2.4")
	bestScore = 1e18

	if is24 {
		bestRank := 1e18
		curOwnCount := 0
		for _, other := range used24[curCh] {
			if other.NodeID != r.NodeID {
				curOwnCount++
			}
		}
		for _, ch := range []int{1, 6, 11} {
			if ch == curCh {
				continue
			}
			ownOnCand := 0
			for _, other := range used24[ch] {
				if other.NodeID != r.NodeID {
					ownOnCand++
				}
			}
			// Don't create a worse own-AP pileup on 2.4 GHz (e.g., 3 APs on one channel).
			if ownOnCand > 1 && ownOnCand > curOwnCount {
				continue
			}
			sc, cnt, _, _ := neighborInterferenceScore(nodeNbs, true, ch)
			// Slight preference for channels with fewer own APs when external interference is tied.
			rank := sc + float64(ownOnCand)*0.75
			if rank < bestRank {
				bestRank = rank
				bestCh = ch
				bestScore = sc
				bestCount = cnt
			}
		}
		return bestCh, bestScore, bestCount
	}

	// 5 GHz: restrict to hardware-supported channels (if known) and skip current 80 MHz block.
	curBlk := block5GHz(curCh)
	allCandidates := []int{36, 149, 52, 100, 132}
	candidates := allCandidates
	if len(r.SupportedChannels) > 0 {
		supSet := make(map[int]bool, len(r.SupportedChannels))
		for _, c := range r.SupportedChannels {
			supSet[c] = true
		}
		filtered := make([]int, 0, len(allCandidates))
		for _, c := range allCandidates {
			if supSet[c] {
				filtered = append(filtered, c)
			}
		}
		if len(filtered) > 0 {
			candidates = filtered
		}
	}
	bestRank := 1e18
	for _, ch := range candidates {
		blk := block5GHz(ch)
		if blk == curBlk {
			continue
		}
		// Never recommend moving onto a 5 GHz block already used by another of our own APs.
		if used5Block[blk] {
			continue
		}
		sc, cnt, _, _ := neighborInterferenceScore(nodeNbs, false, ch)
		rank := sc
		if ch >= 52 && ch <= 144 {
			rank += 0.35 // slight preference for non-DFS when equally clean
		}
		if rank < bestRank {
			bestRank = rank
			bestCh = ch
			bestScore = sc
			bestCount = cnt
		}
	}
	return bestCh, bestScore, bestCount
}
