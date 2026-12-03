package devices

import (
	"context"
	"fmt"
	"strings"

	"github.com/jyeager/wrtpulse/internal/store"
)

// PathHop represents one step along a device's route to the WAN.
type PathHop struct {
	Index    int    `json:"index"`
	Kind     string `json:"kind"` // "device", "node", "topology_device", "wan"
	ID       string `json:"id"`
	Label    string `json:"label"`
	Detail   string `json:"detail,omitempty"`
	Medium   string `json:"medium,omitempty"`
	LinkID   string `json:"link_id,omitempty"`
	VLANIDs  []int  `json:"vlan_ids,omitempty"`
}

// InterfaceWANPath holds the computed primary path (and optional alternate mesh path) for one interface.
type InterfaceWANPath struct {
	InterfaceID        string    `json:"interface_id"`
	MAC                string    `json:"mac"`
	ConnectionType     string    `json:"connection_type"`
	Complete           bool      `json:"complete"`
	Note               string    `json:"note,omitempty"`
	Hops               []PathHop `json:"hops"`
	HighlightNodeIDs   []string  `json:"highlight_node_ids"`
	HighlightDeviceIDs []string  `json:"highlight_device_ids"`
	HighlightLinkIDs   []string  `json:"highlight_link_ids"`
	AlternateLinkIDs   []string  `json:"alternate_link_ids,omitempty"`
}

// DeviceWANPathResult is returned by GET /api/v1/devices/{id}/path.
type DeviceWANPathResult struct {
	DeviceID    string             `json:"device_id"`
	DisplayName string             `json:"display_name"`
	Paths       []InterfaceWANPath `json:"paths"`
}

// ComputeWANPath calculates each interface's hop-by-hop path through PRD 0001's
// topology graph (including intermediate MoCA/switches and wireless mesh) to the WAN gateway.
func (svc *Service) ComputeWANPath(ctx context.Context, deviceID string) (DeviceWANPathResult, error) {
	dev, err := svc.store.GetDevice(ctx, deviceID)
	if err != nil {
		return DeviceWANPathResult{}, err
	}
	env, err := svc.store.LoadEnvironment(ctx)
	if err != nil {
		return DeviceWANPathResult{}, err
	}
	return ComputeWANPathFromSnapshot(dev, env), nil
}

// ComputeWANPathFromSnapshot is a pure, unit-testable WAN path solver over an EnvironmentSnapshot.
func ComputeWANPathFromSnapshot(dev store.Device, env store.EnvironmentSnapshot) DeviceWANPathResult {
	nodeByID := map[string]store.Node{}
	gatewayIDs := map[string]bool{}
	for _, n := range env.Nodes {
		nodeByID[n.ID] = n
		role := n.RoleOverride
		if role == "" && n.Facts != nil {
			role = n.Facts.InferredRole
		}
		if strings.EqualFold(role, "gateway") {
			gatewayIDs[n.ID] = true
		}
	}
	// Fallback: if no explicit gateway role, pick the first node.
	if len(gatewayIDs) == 0 && len(env.Nodes) > 0 {
		gatewayIDs[env.Nodes[0].ID] = true
	}

	topoDevByID := map[string]store.TopologyDevice{}
	pinnedTopoDevID := ""
	for _, td := range env.TopologyDevices {
		topoDevByID[td.ID] = td
		if td.LinkedDeviceID == dev.ID {
			pinnedTopoDevID = td.ID
		}
	}

	type edge struct {
		toKey string
		link  store.TopologyLink
	}
	adj := map[string][]edge{}
	for _, l := range env.TopologyLinks {
		if l.Suppressed {
			continue
		}
		a := vertexKey(l.SourceKind, l.SourceID)
		b := vertexKey(l.TargetKind, l.TargetID)
		adj[a] = append(adj[a], edge{toKey: b, link: l})
		adj[b] = append(adj[b], edge{toKey: a, link: l})
	}

	findPath := func(startKey string, allowMeshOnly bool, avoidMesh bool, manualOnly bool) ([]string, []store.TopologyLink, bool) {
		type state struct {
			key   string
			verts []string
			links []store.TopologyLink
		}
		visited := map[string]bool{startKey: true}
		queue := []state{{key: startKey, verts: []string{startKey}}}
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			if strings.HasPrefix(cur.key, "node:") {
				nid := strings.TrimPrefix(cur.key, "node:")
				if gatewayIDs[nid] {
					return cur.verts, cur.links, true
				}
			}
			for _, e := range adj[cur.key] {
				if manualOnly && !e.link.ManualOverride {
					continue
				}
				isMesh := e.link.Medium == "wireless_mesh" || e.link.Medium == "wireless_backhaul"
				if avoidMesh && isMesh {
					continue
				}
				if allowMeshOnly && !isMesh {
					continue
				}
				if visited[e.toKey] {
					continue
				}
				visited[e.toKey] = true
				nextVerts := append(append([]string{}, cur.verts...), e.toKey)
				nextLinks := append(append([]store.TopologyLink{}, cur.links...), e.link)
				queue = append(queue, state{key: e.toKey, verts: nextVerts, links: nextLinks})
			}
		}
		return nil, nil, false
	}

	res := DeviceWANPathResult{
		DeviceID:    dev.ID,
		DisplayName: dev.DisplayName,
		Paths:       make([]InterfaceWANPath, 0, len(dev.Interfaces)),
	}

	for _, iface := range dev.Interfaces {
		p := InterfaceWANPath{
			InterfaceID:        iface.ID,
			MAC:                iface.MAC,
			ConnectionType:     iface.ConnectionType,
			Hops:               []PathHop{},
			HighlightNodeIDs:   []string{},
			HighlightDeviceIDs: []string{},
			HighlightLinkIDs:   []string{},
		}

		// Hop 0: Client device / interface.
		hop0Detail := iface.MAC
		if iface.ConnectionType == "wireless" && iface.SSID != "" {
			hop0Detail = fmt.Sprintf("Wi-Fi \"%s\" (%s, %d dBm)", iface.SSID, iface.Band, iface.SignalDBm)
		} else if iface.ConnectionType == "wired" && iface.InterfaceName != "" {
			hop0Detail = fmt.Sprintf("Wired port %s", iface.InterfaceName)
		}
		if iface.VLANID > 0 {
			hop0Detail += fmt.Sprintf(" · VLAN %d", iface.VLANID)
		}
		p.Hops = append(p.Hops, PathHop{
			Index:  0,
			Kind:   "device",
			ID:     dev.ID,
			Label:  dev.DisplayName,
			Detail: hop0Detail,
			Medium: iface.ConnectionType,
		})

		startKey := ""
		if pinnedTopoDevID != "" && iface.ConnectionType == "wired" {
			startKey = vertexKey("topology_device", pinnedTopoDevID)
		} else if iface.NodeID != "" {
			startKey = vertexKey("node", iface.NodeID)
		}

		if startKey == "" {
			p.Note = "Attachment OpenWRT node not yet known; run a device sync or pin this device in Topology."
			res.Paths = append(res.Paths, p)
			continue
		}

		// Prefer explicit manual wired/MoCA/switch paths first so intermediate dumb devices are never skipped,
		// then fall back to any non-mesh path, then mesh/any path.
		verts, links, ok := findPath(startKey, false, true, true)
		if !ok {
			verts, links, ok = findPath(startKey, false, true, false)
		}
		if !ok {
			verts, links, ok = findPath(startKey, false, false, false)
		}
		if !ok {
			// Incomplete topology: still render the known edge node hop.
			if strings.HasPrefix(startKey, "node:") {
				nid := strings.TrimPrefix(startKey, "node:")
				if n, exists := nodeByID[nid]; exists {
					p.HighlightNodeIDs = append(p.HighlightNodeIDs, nid)
					p.Hops = append(p.Hops, PathHop{
						Index:  1,
						Kind:   "node",
						ID:     nid,
						Label:  n.DisplayName,
						Detail: iface.InterfaceName,
					})
				}
			}
			p.Note = "No complete topology path to a gateway node yet — add or confirm the missing uplink on the Topology page."
			res.Paths = append(res.Paths, p)
			continue
		}

		p.Complete = true
		for i, vk := range verts {
			var viaLink *store.TopologyLink
			if i > 0 && i-1 < len(links) {
				l := links[i-1]
				viaLink = &l
				p.HighlightLinkIDs = append(p.HighlightLinkIDs, l.ID)
			}
			if strings.HasPrefix(vk, "node:") {
				nid := strings.TrimPrefix(vk, "node:")
				p.HighlightNodeIDs = append(p.HighlightNodeIDs, nid)
				label := nid
				if n, exists := nodeByID[nid]; exists {
					label = n.DisplayName
				}
				hop := PathHop{
					Index: len(p.Hops),
					Kind:  "node",
					ID:    nid,
					Label: label,
				}
				if i == 0 {
					hop.Detail = iface.InterfaceName
				}
				if viaLink != nil {
					hop.Medium = viaLink.Medium
					hop.LinkID = viaLink.ID
					hop.VLANIDs = viaLink.VLANIDs
				}
				p.Hops = append(p.Hops, hop)
			} else if strings.HasPrefix(vk, "topology_device:") {
				tid := strings.TrimPrefix(vk, "topology_device:")
				p.HighlightDeviceIDs = append(p.HighlightDeviceIDs, tid)
				label := tid
				detail := ""
				if td, exists := topoDevByID[tid]; exists {
					label = td.Name
					detail = td.DeviceType
				}
				hop := PathHop{
					Index:  len(p.Hops),
					Kind:   "topology_device",
					ID:     tid,
					Label:  label,
					Detail: detail,
				}
				if viaLink != nil {
					hop.Medium = viaLink.Medium
					hop.LinkID = viaLink.ID
					hop.VLANIDs = viaLink.VLANIDs
				}
				p.Hops = append(p.Hops, hop)
			}
		}

		// Final WAN hop.
		p.Hops = append(p.Hops, PathHop{
			Index:  len(p.Hops),
			Kind:   "wan",
			ID:     "wan",
			Label:  "WAN / Internet",
			Detail: "Primary gateway uplink",
			Medium: "wan",
		})

		// Check if an alternate wireless mesh path exists when primary is wired/MoCA.
		if _, altLinks, altOK := findPath(startKey, true, false, false); altOK {
			primarySet := map[string]bool{}
			for _, id := range p.HighlightLinkIDs {
				primarySet[id] = true
			}
			for _, al := range altLinks {
				if !primarySet[al.ID] {
					p.AlternateLinkIDs = append(p.AlternateLinkIDs, al.ID)
				}
			}
		}

		res.Paths = append(res.Paths, p)
	}

	return res
}

func vertexKey(kind, id string) string {
	return kind + ":" + id
}
