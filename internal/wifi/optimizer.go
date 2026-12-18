package wifi

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/jyeager/wrtpulse/internal/collector"
)

type planUnit struct {
	key               string
	label             string
	radios            []RadioHealthSummary
	isMesh            bool
	meshID            string
	curCh             int  // 0 if auto/unknown
	isAuto            bool
	meshMismatch      bool
	supportedChannels []int
	candidates        []int
}

type bandPlanResult struct {
	rec           *Recommendation
	movedRadioKey map[string]bool
}

// optimizeBandChannelPlan jointly optimizes channel assignments for all active radios on a band
// ("2.4 GHz" or "5 GHz"), treating same-mesh peers as a single lockstep unit and minimizing a global
// cost combining own-AP overlap (weighted by measured inter-AP RSSI), per-room external neighbor
// interference, measured airtime busy %, non-DFS preference, and change hysteresis.
func optimizeBandChannelPlan(
	band string,
	radios []RadioHealthSummary,
	neighborsByNode map[string][]collector.WiFiNeighborAP,
	allNeighbors []collector.WiFiNeighborAP,
	peerRSSI map[string]int,
	hasNeighborScan bool,
) bandPlanResult {
	is24 := strings.HasPrefix(band, "2.4")
	moved := map[string]bool{}
	if len(radios) == 0 {
		return bandPlanResult{movedRadioKey: moved}
	}

	units := buildPlanUnits(radios, is24)
	if len(units) == 0 {
		return bandPlanResult{movedRadioKey: moved}
	}

	// Precompute per-unit external neighbor interference score for every candidate + current channel.
	type nbStat struct {
		score       float64
		count       int
		loudestDBm  int
		loudestSSID string
	}
	unitNbCache := make([]map[int]nbStat, len(units))
	for i, u := range units {
		unitNbCache[i] = map[int]nbStat{}
		if !hasNeighborScan {
			continue
		}
		chs := append([]int{}, u.candidates...)
		if u.curCh > 0 {
			chs = append(chs, u.curCh)
		}
		for _, ch := range chs {
			if _, ok := unitNbCache[i][ch]; ok {
				continue
			}
			// Aggregate external neighbors heard by any radio in this unit.
			var combined []collector.WiFiNeighborAP
			for _, r := range u.radios {
				combined = append(combined, neighborsByNode[r.NodeID]...)
			}
			if len(combined) == 0 {
				combined = allNeighbors
			}
			sc, cnt, loud, ssid := neighborInterferenceScore(combined, is24, ch)
			unitNbCache[i][ch] = nbStat{score: sc, count: cnt, loudestDBm: loud, loudestSSID: ssid}
		}
	}

	// Helper: strongest measured inter-AP RSSI between any node in unit i and unit j on this band.
	unitPairRSSI := func(i, j int) (int, bool) {
		best := -200
		found := false
		for _, ra := range units[i].radios {
			for _, rb := range units[j].radios {
				if ra.NodeID == rb.NodeID {
					continue
				}
				if sig, ok := peerRSSI[ra.NodeID+"|"+rb.NodeID+"|"+band]; ok {
					if !found || sig > best {
						best = sig
						found = true
					}
				}
			}
		}
		return best, found
	}

	sameChanOrBlock := func(a, b int) bool {
		if a <= 0 || b <= 0 {
			return false
		}
		if is24 {
			return a == b
		}
		return block5GHz(a) == block5GHz(b)
	}

	// Global objective function for an assignment vector (one channel per unit).
	evalCost := func(assign []int, isBaseline bool) float64 {
		cost := 0.0

		// 1. Own-AP co-channel / same-block overlap penalty (weighted by measured inter-AP RSSI).
		perChannelCount := map[string]int{}
		for i := 0; i < len(units); i++ {
			chI := assign[i]
			if chI <= 0 {
				continue
			}
			bucket := strconv.Itoa(chI)
			if !is24 {
				bucket = block5GHz(chI)
			}
			perChannelCount[bucket]++

			for j := i + 1; j < len(units); j++ {
				chJ := assign[j]
				if chJ <= 0 {
					continue
				}
				overlapFactor := 0.0
				if is24 {
					diff := chI - chJ
					if diff < 0 {
						diff = -diff
					}
					switch diff {
					case 0:
						overlapFactor = 1.0
					case 1:
						overlapFactor = 0.85
					case 2:
						overlapFactor = 0.6
					case 3:
						overlapFactor = 0.35
					}
				} else if block5GHz(chI) == block5GHz(chJ) {
					overlapFactor = 1.0
				}
				if overlapFactor == 0 {
					continue
				}

				weight := 22.0
				if !is24 {
					weight = 35.0
				}
				if sig, ok := unitPairRSSI(i, j); ok {
					switch {
					case sig >= -58:
						weight = 45.0
					case sig >= -66:
						weight = 32.0
					case sig >= -74:
						weight = 20.0
					case sig >= -82:
						weight = 11.0
					default:
						weight = 5.0
					}
				}
				cost += weight * overlapFactor
			}
		}

		// Heavy penalty for 3+ units piled onto the same channel/block when avoidable.
		for _, c := range perChannelCount {
			if c >= 3 {
				cost += float64(c-2) * 60.0
			}
		}

		// 2. Per-unit external neighbor interference, airtime busy %, DFS tie-break, and hysteresis.
		for i, u := range units {
			ch := assign[i]

			if isBaseline && u.meshMismatch {
				cost += 100.0
			}
			if ch <= 0 {
				// Auto / unpinned channel penalty
				cost += 12.0
				continue
			}
			if is24 && ch != 1 && ch != 6 && ch != 11 {
				cost += 35.0
			}

			// External neighbor interference
			if hasNeighborScan {
				if st, ok := unitNbCache[i][ch]; ok {
					cost += st.score * 3.5
				}
			}

			// Staying on a high-utilization channel penalty:
			// - With a neighbor scan, strongly prefer moving away from a busy channel if a cleaner one exists.
			// - Without a neighbor scan, use only a small tie-breaker (below hysteresis) so we move the
			//   busier AP during an own-AP overlap, but don't blindly move an un-overlapping busy AP
			//   before the user runs a Neighbor Scan.
			if sameChanOrBlock(ch, u.curCh) {
				maxBusy := 0.0
				for _, r := range u.radios {
					if r.HasTelemetry && r.BusyPct > maxBusy {
						maxBusy = r.BusyPct
					}
				}
				if hasNeighborScan {
					if maxBusy >= 65 {
						if unitNbCache[i][ch].count == 0 {
							cost += 2.0 // local client traffic moves with the AP
						} else {
							cost += 18.0
						}
					} else if maxBusy >= 40 {
						if unitNbCache[i][ch].count == 0 {
							cost += 1.0
						} else {
							cost += 8.0
						}
					}
				} else if maxBusy >= 40 {
					cost += 1.5
				}
			}

			// Slight non-DFS preference on 5 GHz when otherwise tied
			if !is24 && ch >= 52 && ch <= 144 {
				cost += 1.5
			}

			// Change hysteresis so we never churn for marginal gains or ping-pong
			if !isBaseline && !u.isAuto && u.curCh > 0 && !sameChanOrBlock(ch, u.curCh) {
				if is24 {
					cost += 4.5
				} else {
					cost += 5.0
				}
				if u.isMesh {
					cost += 2.0
				}
			}
		}

		return cost
	}

	// Baseline current assignment
	curAssign := make([]int, len(units))
	for i, u := range units {
		curAssign[i] = u.curCh
	}
	curCost := evalCost(curAssign, true)

	// Decide between exact exhaustive search (<= 25,000 combos) and coordinate descent + pairwise swaps.
	totalCombos := 1
	for _, u := range units {
		if len(u.candidates) == 0 {
			return bandPlanResult{movedRadioKey: moved}
		}
		if totalCombos <= 25000 {
			totalCombos *= len(u.candidates)
		}
	}

	bestAssign := make([]int, len(units))
	bestCost := math.Inf(1)

	if totalCombos <= 25000 {
		work := make([]int, len(units))
		var dfs func(idx int)
		dfs = func(idx int) {
			if idx == len(units) {
				c := evalCost(work, false)
				if c < bestCost-1e-9 {
					bestCost = c
					copy(bestAssign, work)
				}
				return
			}
			for _, ch := range units[idx].candidates {
				work[idx] = ch
				dfs(idx + 1)
			}
		}
		dfs(0)
	} else {
		// Initialize each unit to its current channel if valid, else first candidate.
		for i, u := range units {
			bestAssign[i] = u.candidates[0]
			for _, c := range u.candidates {
				if sameChanOrBlock(c, u.curCh) {
					bestAssign[i] = c
					break
				}
			}
		}
		bestCost = evalCost(bestAssign, false)
		for iter := 0; iter < 8; iter++ {
			improved := false
			// Single-unit moves
			for i, u := range units {
				orig := bestAssign[i]
				for _, cand := range u.candidates {
					if cand == orig {
						continue
					}
					bestAssign[i] = cand
					c := evalCost(bestAssign, false)
					if c < bestCost-1e-9 {
						bestCost = c
						orig = cand
						improved = true
					} else {
						bestAssign[i] = orig
					}
				}
			}
			// Pairwise swaps (catches coordinated 2-AP swaps like Ch 1 <-> Ch 11)
			for i := 0; i < len(units); i++ {
				for j := i + 1; j < len(units); j++ {
					a, b := bestAssign[i], bestAssign[j]
					if a == b {
						continue
					}
					if !containsInt(units[i].candidates, b) || !containsInt(units[j].candidates, a) {
						continue
					}
					bestAssign[i], bestAssign[j] = b, a
					c := evalCost(bestAssign, false)
					if c < bestCost-1e-9 {
						bestCost = c
						improved = true
					} else {
						bestAssign[i], bestAssign[j] = a, b
					}
				}
			}
			if !improved {
				break
			}
		}
	}

	// Collect units that actually need to change.
	type moveItem struct {
		unit   planUnit
		unitIx int
		fromCh int
		toCh   int
	}
	var moves []moveItem
	for i, u := range units {
		if u.meshMismatch || u.isAuto || u.curCh <= 0 || !sameChanOrBlock(bestAssign[i], u.curCh) {
			moves = append(moves, moveItem{
				unit:   u,
				unitIx: i,
				fromCh: u.curCh,
				toCh:   bestAssign[i],
			})
		}
	}

	if len(moves) == 0 || (curCost-bestCost) < 2.0 {
		return bandPlanResult{movedRadioKey: moved}
	}

	// Mark moved radios so downstream standalone checks don't duplicate them.
	for _, mv := range moves {
		for _, r := range mv.unit.radios {
			moved[r.NodeID+"|"+r.RadioName] = true
		}
	}

	// Build unified, conflict-free recommendation title, summary, severity, and grouped UCI commands.
	sev := "info"
	hasCritical := false
	hasWarning := false
	for _, mv := range moves {
		if mv.unit.meshMismatch {
			hasCritical = true
		}
		if is24 && mv.fromCh > 0 && mv.fromCh != 1 && mv.fromCh != 6 && mv.fromCh != 11 {
			hasWarning = true
		}
		for _, r := range mv.unit.radios {
			if r.HasTelemetry && r.BusyPct >= 65 {
				hasCritical = true
			} else if r.HasTelemetry && r.BusyPct >= 40 {
				hasWarning = true
			}
		}
		if hasNeighborScan {
			st := unitNbCache[mv.unitIx][mv.fromCh]
			if st.loudestDBm >= -65 || st.count >= 4 {
				hasWarning = true
			}
		}
	}
	if (curCost - bestCost) >= 15.0 {
		hasWarning = true
	}
	if hasCritical {
		sev = "critical"
	} else if hasWarning {
		sev = "warning"
	}

	shortMoves := make([]string, 0, len(moves))
	detailParts := make([]string, 0, len(moves))
	snippet := make([]string, 0, len(moves)*4)

	for _, mv := range moves {
		shortMoves = append(shortMoves, fmt.Sprintf("%s → Ch %d", mv.unit.label, mv.toCh))

		fromDesc := fmt.Sprintf("Ch %d", mv.fromCh)
		if mv.unit.isAuto || mv.fromCh <= 0 {
			fromDesc = "Auto"
		}
		if mv.unit.meshMismatch {
			fromDesc = "mismatched channels"
		}

		// Build concise reason for this unit's move
		var reasons []string
		if mv.unit.meshMismatch {
			reasons = append(reasons, "aligns all mesh peers on one channel")
		} else if mv.unit.isAuto {
			reasons = append(reasons, "pins Auto channel to prevent reboot collisions")
		} else if is24 && mv.fromCh != 1 && mv.fromCh != 6 && mv.fromCh != 11 {
			reasons = append(reasons, fmt.Sprintf("eliminates non-standard Ch %d adjacent-channel bleed", mv.fromCh))
		}
		if hasNeighborScan && mv.fromCh > 0 {
			fromNb := unitNbCache[mv.unitIx][mv.fromCh]
			toNb := unitNbCache[mv.unitIx][mv.toCh]
			if fromNb.score > toNb.score+1.0 {
				reasons = append(reasons, fmt.Sprintf("%d → %d overlapping external neighbor%s", fromNb.count, toNb.count, pluralS(toNb.count)))
			}
		}
		for _, r := range mv.unit.radios {
			if r.HasTelemetry && r.BusyPct >= 40 {
				reasons = append(reasons, fmt.Sprintf("%.0f%% airtime busy", r.BusyPct))
				break
			}
		}
		if len(reasons) == 0 {
			reasons = append(reasons, "reduces own-AP RF overlap across your network")
		}
		detailParts = append(detailParts, fmt.Sprintf("%s: %s → Ch %d (%s)", mv.unit.label, fromDesc, mv.toCh, strings.Join(reasons, "; ")))

		if mv.unit.isMesh {
			peerNames := make([]string, 0, len(mv.unit.radios))
			for _, r := range mv.unit.radios {
				peerNames = append(peerNames, r.NodeName)
			}
			snippet = append(snippet, fmt.Sprintf("# Apply on ALL \"%s\" mesh peers (%s):", mv.unit.meshID, strings.Join(peerNames, ", ")))
			snippet = append(snippet, fmt.Sprintf("uci set wireless.%s.channel='%d'", mv.unit.radios[0].RadioName, mv.toCh))
			snippet = append(snippet, "uci commit wireless && wifi reload")
		} else {
			r := mv.unit.radios[0]
			snippet = append(snippet, fmt.Sprintf("# On %s (%s):", r.NodeName, r.RadioName))
			snippet = append(snippet, fmt.Sprintf("uci set wireless.%s.channel='%d'", r.RadioName, mv.toCh))
			if is24 && mv.fromCh > 0 && mv.fromCh != 1 && mv.fromCh != 6 && mv.fromCh != 11 {
				snippet = append(snippet, fmt.Sprintf("uci set wireless.%s.htmode='HT20'", r.RadioName))
			}
			snippet = append(snippet, "uci commit wireless && wifi reload")
		}
	}

	var title string
	if len(moves) == 1 {
		title = fmt.Sprintf("%s Channel Plan: Move %s", band, shortMoves[0])
	} else {
		title = fmt.Sprintf("%s Coordinated Channel Plan: %s", band, strings.Join(shortMoves, ", "))
	}

	summary := fmt.Sprintf("Evaluated all %s radios jointly to avoid conflicts: %s.", band, strings.Join(detailParts, " · "))
	if len(moves) == 1 {
		summary = fmt.Sprintf("Joint %s RF optimization recommends: %s.", band, detailParts[0])
	}

	recID := "ch-plan-5"
	if is24 {
		recID = "ch-plan-24"
	}

	rec := &Recommendation{
		ID:         recID,
		Category:   "channel",
		Severity:   sev,
		Title:      title,
		Summary:    summary,
		Band:       band,
		UCISnippet: snippet,
	}
	if len(moves) == 1 && !moves[0].unit.isMesh {
		rec.NodeName = moves[0].unit.radios[0].NodeName
		rec.RadioName = moves[0].unit.radios[0].RadioName
	}

	return bandPlanResult{rec: rec, movedRadioKey: moved}
}

func buildPlanUnits(radios []RadioHealthSummary, is24 bool) []planUnit {
	meshGroups := map[string][]RadioHealthSummary{}
	var units []planUnit

	for _, r := range radios {
		if r.Disabled {
			continue
		}
		if r.IsMesh && r.MeshID != "" {
			meshGroups[r.MeshID] = append(meshGroups[r.MeshID], r)
			continue
		}
		curCh, isAuto := parseRadioChannel(r.Channel)
		cands := buildCandidatesForUnit(is24, r.SupportedChannels, curCh)
		units = append(units, planUnit{
			key:               r.NodeID + "|" + r.RadioName,
			label:             fmt.Sprintf("%s (%s)", r.NodeName, r.RadioName),
			radios:            []RadioHealthSummary{r},
			curCh:             curCh,
			isAuto:            isAuto,
			supportedChannels: r.SupportedChannels,
			candidates:        cands,
		})
	}

	for mid, peers := range meshGroups {
		sort.Slice(peers, func(i, j int) bool {
			return peers[i].NodeName < peers[j].NodeName
		})
		commonSup := intersectChannels(peers)
		chSet := map[int]bool{}
		firstCh := 0
		anyAuto := false
		for _, p := range peers {
			c, a := parseRadioChannel(p.Channel)
			if a {
				anyAuto = true
			}
			if c > 0 {
				chSet[c] = true
				if firstCh == 0 {
					firstCh = c
				}
			}
		}
		peerNames := make([]string, 0, len(peers))
		for _, p := range peers {
			peerNames = append(peerNames, p.NodeName)
		}
		units = append(units, planUnit{
			key:               "mesh|" + mid,
			label:             fmt.Sprintf("Mesh %s (%s)", mid, strings.Join(peerNames, "+")),
			radios:            peers,
			isMesh:            true,
			meshID:            mid,
			curCh:             firstCh,
			isAuto:            anyAuto,
			meshMismatch:      len(chSet) > 1,
			supportedChannels: commonSup,
			candidates:        buildCandidatesForUnit(is24, commonSup, firstCh),
		})
	}

	sort.Slice(units, func(i, j int) bool {
		return units[i].label < units[j].label
	})
	return units
}

func parseRadioChannel(raw string) (ch int, isAuto bool) {
	clean := strings.Trim(strings.TrimSpace(raw), "'\"")
	if strings.EqualFold(clean, "auto") {
		return 0, true
	}
	v, err := strconv.Atoi(clean)
	if err != nil || v <= 0 {
		return 0, false
	}
	return v, false
}

func buildCandidatesForUnit(is24 bool, supported []int, curCh int) []int {
	if is24 {
		return []int{1, 6, 11}
	}
	// 5 GHz standard 80 MHz block primaries: non-DFS first, then DFS.
	primaries := []int{36, 149, 52, 100, 116, 132}
	var allowed []int
	if len(supported) > 0 {
		supSet := make(map[int]bool, len(supported))
		for _, c := range supported {
			supSet[c] = true
		}
		for _, p := range primaries {
			if supSet[p] {
				allowed = append(allowed, p)
			}
		}
		if len(allowed) == 0 {
			for _, c := range supported {
				if c >= 36 && c <= 165 {
					allowed = append(allowed, c)
				}
			}
		}
	} else {
		allowed = append(allowed, primaries...)
	}

	// If curCh is already inside one of the allowed 80 MHz blocks (e.g., ch 40 in 36-48),
	// keep curCh as the representative for its block so we don't suggest a pointless 40 -> 36 move.
	if curCh >= 36 && curCh <= 165 {
		curBlk := block5GHz(curCh)
		for i, c := range allowed {
			if block5GHz(c) == curBlk {
				allowed[i] = curCh
				break
			}
		}
	}
	return allowed
}

func containsInt(list []int, target int) bool {
	for _, v := range list {
		if v == target {
			return true
		}
	}
	return false
}
