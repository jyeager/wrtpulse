package collector

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/jyeager/wrtpulse/internal/store"
)

// IWSurveySample holds parsed RF survey counters for the active channel of one wireless interface.
type IWSurveySample struct {
	Ifname       string
	FrequencyMHz int
	InUse        bool
	NoiseDBm     int
	ActiveTimeMS uint64
	BusyTimeMS   uint64
	RXTimeMS     uint64
	TXTimeMS     uint64
}

// IWDevInfo holds live channel, width, and effective TX power from `iw dev <if> info`.
type IWDevInfo struct {
	Ifname       string
	Channel      string
	ChannelWidth string
	FrequencyMHz int
	TXPowerDBm   int
}

// WiFiNeighborAP represents one neighboring AP (external or another own OpenWRT AP) discovered via on-demand RF scan.
type WiFiNeighborAP struct {
	NodeID       string `json:"node_id"`
	NodeName     string `json:"node_name"`
	Ifname       string `json:"ifname"`
	BSSID        string `json:"bssid"`
	SSID         string `json:"ssid"`
	Band         string `json:"band"`
	Channel      int    `json:"channel"`
	FrequencyMHz int    `json:"frequency_mhz,omitempty"`
	SignalDBm    int    `json:"signal_dbm"`
	IsOwnAP      bool   `json:"is_own_ap,omitempty"`
	PeerNodeID   string `json:"peer_node_id,omitempty"`
	PeerNodeName string `json:"peer_node_name,omitempty"`
}

// WiFiRadioRFSnapshot combines live `iw info`, `iw survey dump`, and `iwinfo freqlist` data for one interface.
type WiFiRadioRFSnapshot struct {
	Ifname            string
	Info              IWDevInfo
	Survey            IWSurveySample
	SupportedChannels []int
}

var (
	reSurveyFreq   = regexp.MustCompile(`frequency:\s*(\d+)\s*MHz(?:\s*\[in use\])?`)
	reSurveyNoise  = regexp.MustCompile(`noise:\s*(-?\d+)\s*dBm`)
	reSurveyActive = regexp.MustCompile(`channel active time:\s*(\d+)\s*ms`)
	reSurveyBusy   = regexp.MustCompile(`channel busy time:\s*(\d+)\s*ms`)
	reSurveyRX     = regexp.MustCompile(`channel receive time:\s*(\d+)\s*ms`)
	reSurveyTX     = regexp.MustCompile(`channel transmit time:\s*(\d+)\s*ms`)

	reIWChannel = regexp.MustCompile(`channel\s+(\d+)\s+\((\d+)\s*MHz\)(?:,\s*width:\s*(\d+)\s*MHz)?`)
	reIWTxPower = regexp.MustCompile(`txpower\s+([0-9]+(?:\.[0-9]+)?)\s*dBm`)

	reIWInfoCell    = regexp.MustCompile(`Cell\s+\d+\s+-\s+Address:\s*([0-9A-Fa-f:]{17})`)
	reIWInfoESSID   = regexp.MustCompile(`ESSID:\s*"([^"]*)"`)
	reIWInfoChannel = regexp.MustCompile(`Channel:\s*(\d+)`)
	reIWInfoSignal  = regexp.MustCompile(`Signal:\s*(-?\d+)\s*dBm`)
	reFreqListChan  = regexp.MustCompile(`\(Channel\s+(\d+)\)`)
	reIWPhyChan     = regexp.MustCompile(`MHz\s+\[(\d+)\]`)
)

// ParseIWSurveyDump parses `iw dev <if> survey dump` output and returns the active (`[in use]`)
// channel survey sample, or the first entry with non-zero active time if `[in use]` is absent.
func ParseIWSurveyDump(ifname, raw string) IWSurveySample {
	var entries []IWSurveySample
	var cur *IWSurveySample

	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "Survey data from") {
			if cur != nil {
				entries = append(entries, *cur)
			}
			cur = &IWSurveySample{Ifname: ifname}
			continue
		}
		if cur == nil {
			continue
		}
		if m := reSurveyFreq.FindStringSubmatch(trimmed); len(m) == 2 {
			cur.FrequencyMHz, _ = strconv.Atoi(m[1])
			if strings.Contains(trimmed, "[in use]") {
				cur.InUse = true
			}
		} else if m := reSurveyNoise.FindStringSubmatch(trimmed); len(m) == 2 {
			cur.NoiseDBm, _ = strconv.Atoi(m[1])
		} else if m := reSurveyActive.FindStringSubmatch(trimmed); len(m) == 2 {
			cur.ActiveTimeMS, _ = strconv.ParseUint(m[1], 10, 64)
		} else if m := reSurveyBusy.FindStringSubmatch(trimmed); len(m) == 2 {
			cur.BusyTimeMS, _ = strconv.ParseUint(m[1], 10, 64)
		} else if m := reSurveyRX.FindStringSubmatch(trimmed); len(m) == 2 {
			cur.RXTimeMS, _ = strconv.ParseUint(m[1], 10, 64)
		} else if m := reSurveyTX.FindStringSubmatch(trimmed); len(m) == 2 {
			cur.TXTimeMS, _ = strconv.ParseUint(m[1], 10, 64)
		}
	}
	if cur != nil {
		entries = append(entries, *cur)
	}

	for _, e := range entries {
		if e.InUse {
			return e
		}
	}
	for _, e := range entries {
		if e.ActiveTimeMS > 0 {
			return e
		}
	}
	return IWSurveySample{Ifname: ifname}
}

// ParseIWDevInfo parses `iw dev <if> info` output for live channel, channel width, and TX power.
func ParseIWDevInfo(ifname, raw string) IWDevInfo {
	info := IWDevInfo{Ifname: ifname}
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if m := reIWChannel.FindStringSubmatch(trimmed); len(m) >= 3 {
			info.Channel = m[1]
			info.FrequencyMHz, _ = strconv.Atoi(m[2])
			if len(m) >= 4 && m[3] != "" {
				info.ChannelWidth = m[3] + " MHz"
			}
		}
		if m := reIWTxPower.FindStringSubmatch(trimmed); len(m) == 2 {
			if f, err := strconv.ParseFloat(m[1], 64); err == nil {
				info.TXPowerDBm = int(math.Round(f))
			}
		}
	}
	return info
}

// ParseIWInfoScan parses `iwinfo <if> scan` output into neighboring AP entries.
func ParseIWInfoScan(nodeID, nodeName, ifname, raw string) []WiFiNeighborAP {
	var out []WiFiNeighborAP
	var cur *WiFiNeighborAP

	flush := func() {
		if cur != nil && cur.BSSID != "" && cur.Channel > 0 {
			if cur.Channel <= 14 {
				cur.Band = "2.4 GHz"
			} else if cur.Channel >= 32 && cur.Channel <= 177 {
				cur.Band = "5 GHz"
			} else {
				cur.Band = "6 GHz"
			}
			out = append(out, *cur)
		}
	}

	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if m := reIWInfoCell.FindStringSubmatch(trimmed); len(m) == 2 {
			flush()
			cur = &WiFiNeighborAP{
				NodeID:   nodeID,
				NodeName: nodeName,
				Ifname:   ifname,
				BSSID:    normalizeMAC(m[1]),
			}
			continue
		}
		if cur == nil {
			continue
		}
		if m := reIWInfoESSID.FindStringSubmatch(trimmed); len(m) == 2 {
			cur.SSID = m[1]
		}
		if m := reIWInfoChannel.FindStringSubmatch(trimmed); len(m) == 2 {
			cur.Channel, _ = strconv.Atoi(m[1])
		}
		if m := reIWInfoSignal.FindStringSubmatch(trimmed); len(m) == 2 {
			cur.SignalDBm, _ = strconv.Atoi(m[1])
		}
	}
	flush()
	return out
}

// ParseIWInfoFreqList parses `iwinfo <if> freqlist` and/or `iw phy <phy> channels` output
// into the list of hardware-supported, enabled channels for that radio.
func ParseIWInfoFreqList(raw string) []int {
	seen := map[int]bool{}
	var out []int
	for _, line := range strings.Split(raw, "\n") {
		low := strings.ToLower(line)
		if strings.Contains(low, "disabled") || strings.Contains(low, "no ir") {
			continue
		}
		var chStr string
		if m := reFreqListChan.FindStringSubmatch(line); len(m) == 2 {
			chStr = m[1]
		} else if m := reIWPhyChan.FindStringSubmatch(line); len(m) == 2 {
			chStr = m[1]
		}
		if chStr != "" {
			ch, err := strconv.Atoi(chStr)
			if err == nil && ch > 0 && !seen[ch] {
				seen[ch] = true
				out = append(out, ch)
			}
		}
	}
	return out
}

// CollectWiFiRFHealth executes one batched read-only SSH command per node to gather
// live `iw dev <if> info`, `iw dev <if> survey dump`, and supported channels (`iwinfo`/`iw phy`).
func (a *SSHAdapter) CollectWiFiRFHealth(ctx context.Context, node store.Node, creds store.NodeCredentials, ifnames []string) ([]WiFiRadioRFSnapshot, error) {
	if len(ifnames) == 0 {
		return nil, nil
	}
	var sb strings.Builder
	for _, ifn := range ifnames {
		if !isSafeIfname(ifn) {
			continue
		}
		fmt.Fprintf(&sb, "echo \"===INFO:%s===\"; iw dev %s info 2>/dev/null || true\n", ifn, ifn)
		fmt.Fprintf(&sb, "echo \"===SURVEY:%s===\"; iw dev %s survey dump 2>/dev/null || true\n", ifn, ifn)
		fmt.Fprintf(&sb, "echo \"===FREQLIST:%s===\"; phy=$(iw dev %s info 2>/dev/null | awk '/wiphy/{print \"phy\"$2; exit}'); [ -n \"$phy\" ] && iw phy \"$phy\" channels 2>/dev/null || iwinfo %s freqlist 2>/dev/null || true\n", ifn, ifn, ifn)
	}
	if sb.Len() == 0 {
		return nil, nil
	}
	raw, err := a.RunCommand(ctx, node, creds, sb.String())
	if err != nil {
		return nil, err
	}
	sections := splitMarkedSections(raw)
	out := make([]WiFiRadioRFSnapshot, 0, len(ifnames))
	for _, ifn := range ifnames {
		if !isSafeIfname(ifn) {
			continue
		}
		infoRaw := sections["INFO:"+ifn]
		surveyRaw := sections["SURVEY:"+ifn]
		freqRaw := sections["FREQLIST:"+ifn]
		out = append(out, WiFiRadioRFSnapshot{
			Ifname:            ifn,
			Info:              ParseIWDevInfo(ifn, infoRaw),
			Survey:            ParseIWSurveyDump(ifn, surveyRaw),
			SupportedChannels: ParseIWInfoFreqList(freqRaw),
		})
	}
	return out, nil
}

// ParseIWDevAddrs extracts all local wireless interface MAC/BSSID addresses from `iw dev` output.
func ParseIWDevAddrs(raw string) []string {
	seen := map[string]bool{}
	var out []string
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) >= 2 && fields[0] == "addr" {
			mac := normalizeMAC(fields[1])
			if mac != "" && !seen[mac] {
				seen[mac] = true
				out = append(out, mac)
			}
		}
	}
	return out
}

// ScanWiFiNeighbors runs an explicit, on-demand neighbor scan using `iwinfo <if> scan` on one node,
// and also collects all local wireless interface BSSIDs (`iw dev`) on that node so own APs can be
// accurately separated from external neighbors.
func (a *SSHAdapter) ScanWiFiNeighbors(ctx context.Context, node store.Node, creds store.NodeCredentials, ifnames []string) ([]WiFiNeighborAP, []string, error) {
	if len(ifnames) == 0 {
		return nil, nil, nil
	}
	var sb strings.Builder
	sb.WriteString("echo \"===LOCAL_IW_DEV===\"; iw dev 2>/dev/null || true\n")
	for _, ifn := range ifnames {
		if !isSafeIfname(ifn) {
			continue
		}
		fmt.Fprintf(&sb, "echo \"===SCAN:%s===\"; iwinfo %s scan 2>/dev/null || true\n", ifn, ifn)
	}
	if sb.Len() == 0 {
		return nil, nil, nil
	}
	raw, err := a.RunCommand(ctx, node, creds, sb.String())
	if err != nil {
		return nil, nil, err
	}
	sections := splitMarkedSections(raw)
	localBSSIDs := ParseIWDevAddrs(sections["LOCAL_IW_DEV"])
	out := make([]WiFiNeighborAP, 0)
	for _, ifn := range ifnames {
		if !isSafeIfname(ifn) {
			continue
		}
		out = append(out, ParseIWInfoScan(node.ID, node.DisplayName, ifn, sections["SCAN:"+ifn])...)
	}
	return out, localBSSIDs, nil
}

func isSafeIfname(name string) bool {
	if name == "" || len(name) > 32 {
		return false
	}
	for _, r := range name {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.') {
			return false
		}
	}
	return true
}
