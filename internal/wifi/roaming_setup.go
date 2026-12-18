package wifi

import (
	"context"
	"fmt"
	"hash/fnv"
	"sort"
	"strings"
	"time"

	"github.com/jyeager/wrtpulse/internal/store"
)

// SSIDRoamingSummary summarizes 802.11r/k/v fast-roaming status for one Wi-Fi SSID across all APs.
type SSIDRoamingSummary struct {
	SSID                 string   `json:"ssid"`
	NodeIDs              []string `json:"node_ids"`
	NodeNames            []string `json:"node_names"`
	APCount              int      `json:"ap_count"`
	VIFCount             int      `json:"vif_count"`
	Bands                []string `json:"bands"`
	Encryption           string   `json:"encryption"`
	IsPSK                bool     `json:"is_psk"`
	IsIoT                bool     `json:"is_iot"`
	Recommended          bool     `json:"recommended"`
	Status               string   `json:"status"` // "enabled", "partial", "disabled", "single_ap"
	StatusReason         string   `json:"status_reason"`
	Enabled80211rCount   int      `json:"enabled_80211r_count"`
	Enabled80211kCount   int      `json:"enabled_80211k_count"`
	Enabled80211vCount   int      `json:"enabled_80211v_count"`
	FTLocalCount         int      `json:"ft_local_count"`
	MobilityDomains      []string `json:"mobility_domains,omitempty"`
	TargetMobilityDomain string   `json:"target_mobility_domain"`
}

// RoamingSetupNodeResult records the outcome of applying 802.11r/k/v UCI settings on one AP.
type RoamingSetupNodeResult struct {
	NodeID          string   `json:"node_id"`
	NodeName        string   `json:"node_name"`
	UpdatedSections []string `json:"updated_sections,omitempty"`
	Success         bool     `json:"success"`
	Error           string   `json:"error,omitempty"`
}

// RoamingSetupResult is returned by POST /api/v1/wifi/roaming/setup.
type RoamingSetupResult struct {
	SSID           string                   `json:"ssid"`
	MobilityDomain string                   `json:"mobility_domain"`
	IsPSK          bool                     `json:"is_psk"`
	Nodes          []RoamingSetupNodeResult `json:"nodes"`
}

func summarizeSSIDRoaming(vifs []store.WirelessVIF, radios []store.WirelessRadio, nodeNames map[string]string) []SSIDRoamingSummary {
	radioBand := map[string]string{}
	for _, r := range radios {
		radioBand[r.NodeID+"|"+r.Name] = r.Band
	}

	bySSID := map[string][]store.WirelessVIF{}
	for _, v := range vifs {
		if v.Disabled || strings.ToLower(v.Mode) == "mesh" {
			continue
		}
		ssid := strings.TrimSpace(v.SSID)
		if ssid == "" {
			continue
		}
		bySSID[ssid] = append(bySSID[ssid], v)
	}

	out := make([]SSIDRoamingSummary, 0, len(bySSID))
	for ssid, list := range bySSID {
		nodeSet := map[string]bool{}
		bandSet := map[string]bool{}
		mdSet := map[string]bool{}
		encSet := map[string]bool{}
		rCount, kCount, vCount, ftLocalCount := 0, 0, 0, 0
		isPSK := false

		for _, v := range list {
			nodeSet[v.NodeID] = true
			if b := radioBand[v.NodeID+"|"+v.RadioName]; b != "" {
				bandSet[b] = true
			}
			enc := strings.ToLower(strings.TrimSpace(v.Encryption))
			if enc != "" {
				encSet[v.Encryption] = true
			}
			if strings.Contains(enc, "psk") || strings.Contains(enc, "sae") {
				isPSK = true
			}
			if v.Roaming80211r {
				rCount++
			}
			if v.IEEE80211k {
				kCount++
			}
			if v.IEEE80211v {
				vCount++
			}
			if v.FTPSKGenerateLocal {
				ftLocalCount++
			}
			if md := strings.ToLower(strings.TrimSpace(v.MobilityDomain)); md != "" {
				mdSet[md] = true
			}
		}

		nodeIDs := make([]string, 0, len(nodeSet))
		nodeNameList := make([]string, 0, len(nodeSet))
		for nid := range nodeSet {
			nodeIDs = append(nodeIDs, nid)
			name := nodeNames[nid]
			if name == "" {
				name = nid
			}
			nodeNameList = append(nodeNameList, name)
		}
		sort.Strings(nodeNameList)
		sort.Strings(nodeIDs)

		bands := make([]string, 0, len(bandSet))
		for b := range bandSet {
			bands = append(bands, b)
		}
		sort.Strings(bands)

		mds := make([]string, 0, len(mdSet))
		for md := range mdSet {
			mds = append(mds, md)
		}
		sort.Strings(mds)

		encs := make([]string, 0, len(encSet))
		for e := range encSet {
			encs = append(encs, e)
		}
		sort.Strings(encs)

		isIoT := isLikelyIoTSSID(ssid)
		targetMD := deriveMobilityDomain(ssid, mds)

		status := "disabled"
		reason := ""
		recommended := len(nodeIDs) >= 2 && !isIoT

		if len(nodeIDs) < 2 {
			status = "single_ap"
			reason = "Broadcast on only 1 AP — multi-AP roaming is not applicable."
		} else if rCount == 0 {
			status = "disabled"
			if isIoT {
				reason = "802.11r is off (recommended for IoT compatibility — many older IoT devices fail to connect with 802.11r)."
			} else {
				reason = fmt.Sprintf("802.11r fast roaming is not enabled across your %d APs.", len(nodeIDs))
			}
		} else if rCount == len(list) && len(mds) == 1 && (!isPSK || ftLocalCount == len(list)) && kCount == len(list) && vCount == len(list) {
			status = "enabled"
			reason = fmt.Sprintf("802.11r, 802.11k, and 802.11v are consistently enabled across all %d interfaces (Mobility Domain %s).", len(list), mds[0])
		} else {
			status = "partial"
			var gaps []string
			if rCount < len(list) {
				gaps = append(gaps, fmt.Sprintf("802.11r on %d/%d interfaces", rCount, len(list)))
			}
			if len(mds) == 0 {
				gaps = append(gaps, "mobility_domain not pinned")
			} else if len(mds) > 1 {
				gaps = append(gaps, fmt.Sprintf("mismatched mobility_domain (%s)", strings.Join(mds, ", ")))
			}
			if isPSK && ftLocalCount < len(list) {
				gaps = append(gaps, fmt.Sprintf("ft_psk_generate_local on %d/%d", ftLocalCount, len(list)))
			}
			if kCount < len(list) || vCount < len(list) {
				gaps = append(gaps, fmt.Sprintf("802.11k (%d/%d) & 802.11v (%d/%d)", kCount, len(list), vCount, len(list)))
			}
			reason = "Partially configured: " + strings.Join(gaps, " · ")
		}

		out = append(out, SSIDRoamingSummary{
			SSID:                 ssid,
			NodeIDs:              nodeIDs,
			NodeNames:            nodeNameList,
			APCount:              len(nodeIDs),
			VIFCount:             len(list),
			Bands:                bands,
			Encryption:           strings.Join(encs, ", "),
			IsPSK:                isPSK,
			IsIoT:                isIoT,
			Recommended:          recommended,
			Status:               status,
			StatusReason:         reason,
			Enabled80211rCount:   rCount,
			Enabled80211kCount:   kCount,
			Enabled80211vCount:   vCount,
			FTLocalCount:         ftLocalCount,
			MobilityDomains:      mds,
			TargetMobilityDomain: targetMD,
		})
	}

	// Sort: multi-AP recommended SSIDs first, then multi-AP IoT, then single-AP, alphabetically within each group.
	rank := func(s SSIDRoamingSummary) int {
		if s.APCount >= 2 && !s.IsIoT {
			return 0
		}
		if s.APCount >= 2 {
			return 1
		}
		return 2
	}
	sort.Slice(out, func(i, j int) bool {
		ri, rj := rank(out[i]), rank(out[j])
		if ri != rj {
			return ri < rj
		}
		return strings.ToLower(out[i].SSID) < strings.ToLower(out[j].SSID)
	})
	return out
}

func isLikelyIoTSSID(ssid string) bool {
	low := strings.ToLower(ssid)
	for _, kw := range []string{"iot", "smart", "cam", "sensor", "zigbee", "zwave", "guest"} {
		if strings.Contains(low, kw) {
			return true
		}
	}
	return false
}

func deriveMobilityDomain(ssid string, existing []string) string {
	for _, md := range existing {
		if isValidHex4(md) {
			return strings.ToLower(md)
		}
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte("wrtpulse-md:" + ssid))
	return fmt.Sprintf("%04x", h.Sum32()&0xffff)
}

func isValidHex4(s string) bool {
	if len(s) != 4 {
		return false
	}
	for _, ch := range s {
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')) {
			return false
		}
	}
	return true
}

func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}

// SetupSSIDRoaming configures consistent 802.11r, 802.11k, and 802.11v settings across all
// SSH-connected OpenWRT APs broadcasting the given SSID and reloads wireless.
func (svc *Service) SetupSSIDRoaming(ctx context.Context, ssid string) (RoamingSetupResult, error) {
	ssid = strings.TrimSpace(ssid)
	if ssid == "" {
		return RoamingSetupResult{}, fmt.Errorf("ssid is required")
	}

	env, err := svc.store.LoadEnvironment(ctx)
	if err != nil {
		return RoamingSetupResult{}, err
	}
	nodeByID := map[string]store.Node{}
	nodeNames := map[string]string{}
	for _, n := range env.Nodes {
		nodeByID[n.ID] = n
		nodeNames[n.ID] = n.DisplayName
	}

	summaries := summarizeSSIDRoaming(env.WirelessVIFs, env.WirelessRadios, nodeNames)
	var target *SSIDRoamingSummary
	for i := range summaries {
		if summaries[i].SSID == ssid {
			target = &summaries[i]
			break
		}
	}
	if target == nil {
		return RoamingSetupResult{}, fmt.Errorf("SSID %q not found on any active AP", ssid)
	}
	if target.APCount < 2 {
		return RoamingSetupResult{}, fmt.Errorf("SSID %q is only broadcast on %d AP; multi-AP roaming requires at least 2 APs", ssid, target.APCount)
	}

	md := target.TargetMobilityDomain
	ftLocalLine := ""
	if target.IsPSK {
		ftLocalLine = "uci set wireless.\"$sec\".ft_psk_generate_local='1'"
	}

	// Safe POSIX sh script for OpenWRT: matches exact SSID on non-disabled AP wifi-iface sections,
	// applies 802.11r + 802.11k + 802.11v, commits, and reloads wireless.
	script := fmt.Sprintf(`
TARGET_SSID=%s
UPDATED=""
for sec in $(uci show wireless 2>/dev/null | sed -n 's/^wireless\.\([^.=]*\)=wifi-iface$/\1/p'); do
  cur_ssid=$(uci -q get wireless."$sec".ssid 2>/dev/null)
  cur_mode=$(uci -q get wireless."$sec".mode 2>/dev/null)
  cur_dis=$(uci -q get wireless."$sec".disabled 2>/dev/null)
  if [ "$cur_ssid" = "$TARGET_SSID" ] && [ "$cur_dis" != "1" ] && [ "$cur_mode" != "mesh" ]; then
    uci set wireless."$sec".ieee80211r='1'
    uci set wireless."$sec".mobility_domain='%s'
    uci set wireless."$sec".ft_over_ds='0'
    %s
    uci set wireless."$sec".ieee80211k='1'
    uci set wireless."$sec".bss_transition='1'
    UPDATED="$UPDATED $sec"
  fi
done
if [ -n "$UPDATED" ]; then
  uci commit wireless
  wifi reload
  echo "UPDATED:$UPDATED"
else
  echo "UPDATED:NONE"
fi
`, shellSingleQuote(ssid), md, ftLocalLine)

	result := RoamingSetupResult{
		SSID:           ssid,
		MobilityDomain: md,
		IsPSK:          target.IsPSK,
		Nodes:          make([]RoamingSetupNodeResult, 0, len(target.NodeIDs)),
	}

	for _, nid := range target.NodeIDs {
		node, ok := nodeByID[nid]
		if !ok {
			continue
		}
		nr := RoamingSetupNodeResult{
			NodeID:   node.ID,
			NodeName: node.DisplayName,
		}
		if node.Transport != "ssh" {
			nr.Error = "node does not use SSH transport"
			result.Nodes = append(result.Nodes, nr)
			continue
		}
		creds, cErr := svc.store.GetNodeCredentials(ctx, node.ID)
		if cErr != nil {
			nr.Error = cErr.Error()
			result.Nodes = append(result.Nodes, nr)
			continue
		}
		runCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		out, rErr := svc.ssh.RunCommand(runCtx, node, creds, script)
		cancel()
		if rErr != nil {
			nr.Error = rErr.Error()
			result.Nodes = append(result.Nodes, nr)
			continue
		}
		for _, line := range strings.Split(out, "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "UPDATED:") {
				rest := strings.TrimSpace(strings.TrimPrefix(line, "UPDATED:"))
				if rest != "" && rest != "NONE" {
					nr.UpdatedSections = strings.Fields(rest)
				}
			}
		}
		if len(nr.UpdatedSections) == 0 {
			nr.Error = "no matching active wifi-iface UCI section found for SSID"
			result.Nodes = append(result.Nodes, nr)
			continue
		}
		nr.Success = true
		_ = svc.store.UpdateSSIDRoamingConfig(ctx, node.ID, ssid, md, false, target.IsPSK, true, true)
		result.Nodes = append(result.Nodes, nr)
	}

	return result, nil
}
