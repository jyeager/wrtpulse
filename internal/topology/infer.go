package topology

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jyeager/wrtpulse/internal/collector"
	"github.com/jyeager/wrtpulse/internal/store"
)

// Infer analyzes all discovered OpenWRT NodeSnapshots using layered signals
// (LLDP, wireless mesh/WDS/STA backhaul, bridge FDB + DSA VLANs, and L3/gateway hints)
// to infer inter-node links with supported VLAN tags and confidence levels.
func Infer(nodes []store.Node, snapshots map[string]collector.NodeSnapshot) []store.TopologyLink {
	// Build lookup maps for resolving MACs, BSSIDs, hostnames, and IPs to OpenWRT node IDs.
	macToNode := make(map[string]string)
	bssidToNode := make(map[string]struct {
		nodeID string
		vif    store.WirelessVIF
	})
	hostToNode := make(map[string]string)
	ipToNode := make(map[string]string)
	portVLANsByNode := make(map[string]map[string][]int)

	for _, n := range nodes {
		hostToNode[strings.ToLower(n.Host)] = n.ID
		hostToNode[strings.ToLower(n.DisplayName)] = n.ID
		ipToNode[n.Host] = n.ID
		if n.Facts != nil {
			if n.Facts.Hostname != "" {
				hostToNode[strings.ToLower(n.Facts.Hostname)] = n.ID
			}
			for _, m := range n.Facts.MACAddresses {
				macToNode[strings.ToLower(m)] = n.ID
			}
		}
	}

	for nodeID, snap := range snapshots {
		if snap.Facts.Hostname != "" {
			hostToNode[strings.ToLower(snap.Facts.Hostname)] = nodeID
		}
		for _, m := range snap.Facts.MACAddresses {
			macToNode[strings.ToLower(m)] = nodeID
		}
		for _, inf := range snap.Interfaces {
			if inf.MAC != "" {
				macToNode[strings.ToLower(inf.MAC)] = nodeID
			}
			for _, cidr := range inf.IPv4 {
				ip, _, _ := strings.Cut(cidr, "/")
				if ip != "" {
					ipToNode[ip] = nodeID
				}
			}
		}
		for _, vif := range snap.WirelessVIFs {
			if vif.BSSID != "" {
				macToNode[strings.ToLower(vif.BSSID)] = nodeID
				bssidToNode[strings.ToLower(vif.BSSID)] = struct {
					nodeID string
					vif    store.WirelessVIF
				}{nodeID: nodeID, vif: vif}
			}
		}
		pMap := make(map[string][]int)
		for _, v := range snap.VLANs {
			for _, p := range v.Ports {
				pMap[p.PortName] = appendUniqueInt(pMap[p.PortName], v.VLANID)
			}
		}
		portVLANsByNode[nodeID] = pMap
	}

	type linkKey struct {
		a      string
		b      string
		medium string
	}
	makeKey := func(a, b, medium string) linkKey {
		if a > b {
			a, b = b, a
		}
		return linkKey{a: a, b: b, medium: medium}
	}

	inferred := make(map[linkKey]store.TopologyLink)
	now := time.Now().UTC()

	record := func(l store.TopologyLink) {
		k := makeKey(l.SourceID, l.TargetID, l.Medium)
		if prev, ok := inferred[k]; ok {
			if confidenceRank(l.Confidence) > confidenceRank(prev.Confidence) {
				l.VLANIDs = unionInts(prev.VLANIDs, l.VLANIDs)
				inferred[k] = l
			} else {
				prev.VLANIDs = unionInts(prev.VLANIDs, l.VLANIDs)
				inferred[k] = prev
			}
			return
		}
		inferred[k] = l
	}

	// Signal 1 (High): LLDP neighbors.
	for nodeID, snap := range snapshots {
		for _, lldp := range snap.LLDPNeighbors {
			remoteID := ""
			if lldp.RemoteChassis != "" {
				remoteID = macToNode[strings.ToLower(lldp.RemoteChassis)]
			}
			if remoteID == "" && lldp.RemoteSysName != "" {
				remoteID = hostToNode[strings.ToLower(lldp.RemoteSysName)]
			}
			if remoteID == "" {
				for _, ip := range lldp.RemoteMgmtIPs {
					if id := ipToNode[ip]; id != "" {
						remoteID = id
						break
					}
				}
			}
			if remoteID == "" || remoteID == nodeID {
				continue
			}
			vlans := portVLANsByNode[nodeID][lldp.LocalPort]
			record(store.TopologyLink{
				SourceKind: "node",
				SourceID:   nodeID,
				SourcePort: lldp.LocalPort,
				TargetKind: "node",
				TargetID:   remoteID,
				TargetPort: lldp.RemotePort,
				Medium:     "wired",
				VLANIDs:    vlans,
				PathRole:   "primary",
				Confidence: "high",
				Evidence:   fmt.Sprintf("LLDP neighbor %s on port %s", lldp.RemoteSysName, lldp.LocalPort),
				UpdatedAt:  now,
			})
		}
	}

	// Signal 2 (High): Wireless Mesh (802.11s / WDS / STA backhaul) links.
	// Mesh links are preserved independently of wired links so they represent potential/alternate gateway paths,
	// and can carry multiple VLANs (bridge-vlan trunked mesh, batman-adv bat0 VLANs, FDB VLANs, or shared VLANs).
	nodeVLANSet := make(map[string]map[int]bool, len(snapshots))
	for nodeID, snap := range snapshots {
		s := make(map[int]bool)
		for _, v := range snap.VLANs {
			if v.VLANID > 0 {
				s[v.VLANID] = true
			}
		}
		nodeVLANSet[nodeID] = s
	}

	for nodeID, snap := range snapshots {
		vifByIf := make(map[string]store.WirelessVIF)
		for _, v := range snap.WirelessVIFs {
			if v.Ifname != "" {
				vifByIf[v.Ifname] = v
			}
		}
		for _, peer := range snap.MeshPeers {
			remoteID := macToNode[strings.ToLower(peer.PeerMAC)]
			if remoteID == "" || remoteID == nodeID {
				continue
			}
			localVIF := vifByIf[peer.LocalIfname]
			vlans := []int{}
			if localVIF.VLANID > 0 {
				vlans = appendUniqueInt(vlans, localVIF.VLANID)
			}
			// Collect all bridge-vlan / DSA VLANs tagged on the local mesh interface.
			vlans = unionInts(vlans, portVLANsByNode[nodeID][peer.LocalIfname])
			// Collect all VLANs carried on batman-adv (bat0 / bat*) trunk ports when mesh attaches to batman/bridge.
			for pName, pVLANs := range portVLANsByNode[nodeID] {
				if strings.HasPrefix(pName, "bat") {
					vlans = unionInts(vlans, pVLANs)
				}
			}
			// Collect any VLANs observed in bridge FDB on the mesh interface.
			for _, fdb := range snap.FDBEntries {
				if fdb.VLANID > 0 && (fdb.Port == peer.LocalIfname || strings.HasPrefix(fdb.Port, "bat")) {
					vlans = appendUniqueInt(vlans, fdb.VLANID)
				}
			}
			if remoteInfo, ok := bssidToNode[strings.ToLower(peer.PeerMAC)]; ok {
				if remoteInfo.vif.VLANID > 0 {
					vlans = appendUniqueInt(vlans, remoteInfo.vif.VLANID)
				}
				if remoteInfo.vif.Ifname != "" {
					vlans = unionInts(vlans, portVLANsByNode[remoteID][remoteInfo.vif.Ifname])
				}
			}
			// For trunked mesh interfaces (e.g., 802.11s/batman carrying multiple VLANs across nodes)
			// where no single fixed VIF VLAN is bound, include all VLANs shared by both mesh nodes.
			if len(vlans) == 0 && (localVIF.Mode == "mesh" || localVIF.MeshID != "") {
				for vid := range nodeVLANSet[nodeID] {
					if nodeVLANSet[remoteID][vid] {
						vlans = appendUniqueInt(vlans, vid)
					}
				}
			}
			sort.Ints(vlans)

			medium := "wireless_mesh"
			pathRole := "mesh_peer"
			if localVIF.Mode == "sta" || localVIF.Mode == "wds" {
				medium = "wireless_backhaul"
			}
			record(store.TopologyLink{
				SourceKind: "node",
				SourceID:   nodeID,
				SourcePort: peer.LocalIfname,
				TargetKind: "node",
				TargetID:   remoteID,
				Medium:     medium,
				VLANIDs:    vlans,
				PathRole:   pathRole,
				Confidence: "high",
				Evidence:   fmt.Sprintf("Wireless %s peer %s (%d dBm)", medium, peer.PeerMAC, peer.SignalDBm),
				UpdatedAt:  now,
			})
		}
	}

	// Signal 3 (Medium): Bridge FDB MAC-to-port correlation with shared-port indirect detection.
	for nodeID, snap := range snapshots {
		// Group known remote OpenWRT nodes observed per local bridge port.
		portRemotes := make(map[string]map[string][]int) // localPort -> remoteNodeID -> vlanIDs
		for _, fdb := range snap.FDBEntries {
			if fdb.Permanent || fdb.Self {
				continue
			}
			remoteID := macToNode[strings.ToLower(fdb.MAC)]
			if remoteID == "" || remoteID == nodeID {
				continue
			}
			if portRemotes[fdb.Port] == nil {
				portRemotes[fdb.Port] = make(map[string][]int)
			}
			if fdb.VLANID > 0 {
				portRemotes[fdb.Port][remoteID] = appendUniqueInt(portRemotes[fdb.Port][remoteID], fdb.VLANID)
			} else {
				portRemotes[fdb.Port][remoteID] = appendUniqueInt(portRemotes[fdb.Port][remoteID], 0)
			}
		}

		for port, remotes := range portRemotes {
			indirect := len(remotes) > 1
			for remoteID, seenVLANs := range remotes {
				vlans := make([]int, 0)
				for _, v := range seenVLANs {
					if v > 0 {
						vlans = appendUniqueInt(vlans, v)
					}
				}
				vlans = unionInts(vlans, portVLANsByNode[nodeID][port])

				medium := "wired"
				evidence := fmt.Sprintf("Bridge FDB saw remote node MAC on port %s", port)
				if indirect {
					medium = "indirect"
					evidence = fmt.Sprintf("Bridge FDB saw %d OpenWRT nodes behind port %s (intermediate device/switch likely)", len(remotes), port)
				}
				// Skip FDB if high-confidence LLDP wired link already exists for this pair.
				if existing, ok := inferred[makeKey(nodeID, remoteID, "wired")]; ok && existing.Confidence == "high" {
					existing.VLANIDs = unionInts(existing.VLANIDs, vlans)
					inferred[makeKey(nodeID, remoteID, "wired")] = existing
					continue
				}
				record(store.TopologyLink{
					SourceKind: "node",
					SourceID:   nodeID,
					SourcePort: port,
					TargetKind: "node",
					TargetID:   remoteID,
					Medium:     medium,
					VLANIDs:    vlans,
					PathRole:   "primary",
					Confidence: "medium",
					Evidence:   evidence,
					UpdatedAt:  now,
				})
			}
		}
	}

	// Signal 4 (Low): Default gateway / L3 fallback when no L2 link exists for a non-gateway node.
	hasAnyWired := func(a, b string) bool {
		for _, m := range []string{"wired", "indirect", "moca", "powerline", "fiber"} {
			if _, ok := inferred[makeKey(a, b, m)]; ok {
				return true
			}
		}
		return false
	}
	for nodeID, snap := range snapshots {
		for _, inf := range snap.Interfaces {
			if inf.GatewayIP == "" {
				continue
			}
			gwID := ipToNode[inf.GatewayIP]
			if gwID == "" || gwID == nodeID || hasAnyWired(nodeID, gwID) {
				continue
			}
			record(store.TopologyLink{
				SourceKind: "node",
				SourceID:   nodeID,
				SourcePort: inf.Name,
				TargetKind: "node",
				TargetID:   gwID,
				Medium:     "inferred_l3",
				VLANIDs:    []int{},
				PathRole:   "primary",
				Confidence: "low",
				Evidence:   fmt.Sprintf("Default gateway %s on interface %s matches registered node", inf.GatewayIP, inf.Name),
				UpdatedAt:  now,
			})
		}
	}

	out := make([]store.TopologyLink, 0, len(inferred))
	for _, l := range inferred {
		if l.VLANIDs == nil {
			l.VLANIDs = []int{}
		}
		sort.Ints(l.VLANIDs)
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].SourceID != out[j].SourceID {
			return out[i].SourceID < out[j].SourceID
		}
		if out[i].TargetID != out[j].TargetID {
			return out[i].TargetID < out[j].TargetID
		}
		return out[i].Medium < out[j].Medium
	})
	return out
}

func confidenceRank(c string) int {
	switch c {
	case "manual":
		return 4
	case "high":
		return 3
	case "medium":
		return 2
	case "low":
		return 1
	default:
		return 0
	}
}

func appendUniqueInt(list []int, v int) []int {
	for _, item := range list {
		if item == v {
			return list
		}
	}
	return append(list, v)
}

func unionInts(a, b []int) []int {
	out := append([]int{}, a...)
	for _, v := range b {
		if v > 0 {
			out = appendUniqueInt(out, v)
		}
	}
	sort.Ints(out)
	return out
}
