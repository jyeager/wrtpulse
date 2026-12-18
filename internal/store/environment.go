package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/netip"
	"strings"
	"time"
)

// LoadEnvironment hydrates the complete persisted environment metadata
// (nodes, VLANs, DHCP, Wi-Fi, topology) immediately on startup for reuse
// across the Web UI and downstream epics.
func (s *Store) LoadEnvironment(ctx context.Context) (EnvironmentSnapshot, error) {
	nodes, err := s.ListNodes(ctx)
	if err != nil {
		return EnvironmentSnapshot{}, err
	}
	vlans, err := s.ListVLANs(ctx)
	if err != nil {
		return EnvironmentSnapshot{}, err
	}
	dhcpServers, err := s.ListDHCPServers(ctx)
	if err != nil {
		return EnvironmentSnapshot{}, err
	}
	dhcpPools, err := s.ListDHCPPools(ctx)
	if err != nil {
		return EnvironmentSnapshot{}, err
	}
	radios, err := s.ListWirelessRadios(ctx)
	if err != nil {
		return EnvironmentSnapshot{}, err
	}
	vifs, err := s.ListWirelessVIFs(ctx)
	if err != nil {
		return EnvironmentSnapshot{}, err
	}
	topoDevices, err := s.ListTopologyDevices(ctx)
	if err != nil {
		return EnvironmentSnapshot{}, err
	}
	topoLinks, err := s.ListTopologyLinks(ctx)
	if err != nil {
		return EnvironmentSnapshot{}, err
	}
	topoLayout, err := s.GetTopologyLayout(ctx)
	if err != nil {
		return EnvironmentSnapshot{}, err
	}

	return EnvironmentSnapshot{
		LoadedAt:        time.Now().UTC(),
		Nodes:           nodes,
		VLANs:           vlans,
		DHCPServers:     dhcpServers,
		DHCPPools:       dhcpPools,
		WirelessRadios:  radios,
		WirelessVIFs:    vifs,
		TopologyDevices: topoDevices,
		TopologyLinks:   topoLinks,
		TopologyLayout:  topoLayout,
	}, nil
}

// FindNodeByIPOrHostname matches a registered OpenWRT node by host, display name,
// or discovered hostname (used by syslog attribution and topology correlation).
func (s *Store) FindNodeByIPOrHostname(ctx context.Context, query string) (Node, error) {
	needle := strings.ToLower(strings.TrimSpace(query))
	if needle == "" {
		return Node{}, ErrNotFound
	}
	nodes, err := s.ListNodes(ctx)
	if err != nil {
		return Node{}, err
	}
	for _, n := range nodes {
		if strings.ToLower(n.Host) == needle || strings.ToLower(n.DisplayName) == needle {
			return n, nil
		}
		if n.Facts != nil && strings.ToLower(n.Facts.Hostname) == needle {
			return n, nil
		}
	}
	return Node{}, ErrNotFound
}

// TrustedAndUntrustedVLANPrefixes returns parsed CIDR prefixes for discovered VLANs
// split by their PRD 0005 trusted_internal flag.
func (s *Store) TrustedAndUntrustedVLANPrefixes(ctx context.Context) (trusted []netip.Prefix, untrusted []netip.Prefix, err error) {
	vlans, err := s.ListVLANs(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, v := range vlans {
		if strings.TrimSpace(v.SubnetCIDR) == "" {
			continue
		}
		p, parseErr := netip.ParsePrefix(v.SubnetCIDR)
		if parseErr != nil {
			continue
		}
		p = p.Masked()
		if v.TrustedInternal {
			trusted = append(trusted, p)
		} else {
			untrusted = append(untrusted, p)
		}
	}
	return trusted, untrusted, nil
}

// ListVLANs returns all discovered VLANs with their port memberships.
func (s *Store) ListVLANs(ctx context.Context) ([]VLAN, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, node_id, vlan_id, name, bridge_name, interface_name, subnet_cidr,
       gateway_ip, firewall_zone, trusted_internal, updated_at
FROM vlans ORDER BY vlan_id ASC, node_id ASC`)
	if err != nil {
		return nil, fmt.Errorf("list vlans: %w", err)
	}
	defer rows.Close()

	vlans := make([]VLAN, 0)
	indexByID := make(map[string]int)
	for rows.Next() {
		var (
			v         VLAN
			trusted   int
			updatedAt string
		)
		if err := rows.Scan(
			&v.ID, &v.NodeID, &v.VLANID, &v.Name, &v.BridgeName,
			&v.InterfaceName, &v.SubnetCIDR, &v.GatewayIP,
			&v.FirewallZone, &trusted, &updatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan vlan: %w", err)
		}
		v.TrustedInternal = trusted != 0
		v.Ports = []VLANPort{}
		v.UpdatedAt = parseTime(updatedAt)
		indexByID[v.ID] = len(vlans)
		vlans = append(vlans, v)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	portRows, err := s.db.QueryContext(ctx, `SELECT vlan_row_id, port_name, tagged, pvid FROM vlan_ports ORDER BY port_name ASC`)
	if err != nil {
		return nil, fmt.Errorf("list vlan_ports: %w", err)
	}
	defer portRows.Close()
	for portRows.Next() {
		var (
			vlanRowID string
			portName  string
			tagged    int
			pvid      int
		)
		if err := portRows.Scan(&vlanRowID, &portName, &tagged, &pvid); err != nil {
			return nil, err
		}
		if idx, ok := indexByID[vlanRowID]; ok {
			vlans[idx].Ports = append(vlans[idx].Ports, VLANPort{
				PortName: portName,
				Tagged:   tagged != 0,
				PVID:     pvid != 0,
			})
		}
	}
	return vlans, portRows.Err()
}

// ListDHCPServers returns all detected DHCP servers.
func (s *Store) ListDHCPServers(ctx context.Context) ([]DHCPServer, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, node_id, vlan_id, subnet_cidr, server_ip, server_mac, source_type, expected, notes, updated_at
FROM dhcp_servers ORDER BY vlan_id ASC, server_ip ASC`)
	if err != nil {
		return nil, fmt.Errorf("list dhcp_servers: %w", err)
	}
	defer rows.Close()

	out := make([]DHCPServer, 0)
	for rows.Next() {
		var (
			d         DHCPServer
			nodeID    sql.NullString
			expected  int
			updatedAt string
		)
		if err := rows.Scan(
			&d.ID, &nodeID, &d.VLANID, &d.SubnetCIDR, &d.ServerIP,
			&d.ServerMAC, &d.SourceType, &expected, &d.Notes, &updatedAt,
		); err != nil {
			return nil, err
		}
		if nodeID.Valid {
			d.NodeID = nodeID.String
		}
		d.Expected = expected != 0
		d.UpdatedAt = parseTime(updatedAt)
		out = append(out, d)
	}
	return out, rows.Err()
}

// ListDHCPPools returns all OpenWRT DHCP pool configurations.
func (s *Store) ListDHCPPools(ctx context.Context) ([]DHCPPool, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, node_id, vlan_id, interface_name, enabled, start_offset, limit_count,
       lease_time, dhcpv6_mode, ra_mode, static_leases_count, relay_target, updated_at
FROM dhcp_pools ORDER BY vlan_id ASC, interface_name ASC`)
	if err != nil {
		return nil, fmt.Errorf("list dhcp_pools: %w", err)
	}
	defer rows.Close()

	out := make([]DHCPPool, 0)
	for rows.Next() {
		var (
			p         DHCPPool
			enabled   int
			updatedAt string
		)
		if err := rows.Scan(
			&p.ID, &p.NodeID, &p.VLANID, &p.InterfaceName, &enabled,
			&p.StartOffset, &p.LimitCount, &p.LeaseTime, &p.DHCPv6Mode,
			&p.RAMode, &p.StaticLeasesCount, &p.RelayTarget, &updatedAt,
		); err != nil {
			return nil, err
		}
		p.Enabled = enabled != 0
		p.UpdatedAt = parseTime(updatedAt)
		out = append(out, p)
	}
	return out, rows.Err()
}

// ListWirelessRadios returns all discovered physical radios.
func (s *Store) ListWirelessRadios(ctx context.Context) ([]WirelessRadio, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, node_id, name, band, hw_mode, channel, channel_width, tx_power_dbm, country, disabled, updated_at
FROM wireless_radios ORDER BY node_id ASC, name ASC`)
	if err != nil {
		return nil, fmt.Errorf("list wireless_radios: %w", err)
	}
	defer rows.Close()

	out := make([]WirelessRadio, 0)
	for rows.Next() {
		var (
			r         WirelessRadio
			disabled  int
			updatedAt string
		)
		if err := rows.Scan(
			&r.ID, &r.NodeID, &r.Name, &r.Band, &r.HWMode, &r.Channel,
			&r.ChannelWidth, &r.TXPowerDBm, &r.Country, &disabled, &updatedAt,
		); err != nil {
			return nil, err
		}
		r.Disabled = disabled != 0
		r.UpdatedAt = parseTime(updatedAt)
		out = append(out, r)
	}
	return out, rows.Err()
}

// ListWirelessVIFs returns all discovered virtual wireless interfaces / SSIDs.
func (s *Store) ListWirelessVIFs(ctx context.Context) ([]WirelessVIF, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, node_id, radio_name, ifname, ssid, bssid, mode, encryption,
       hidden, disabled, network_name, vlan_id, roaming_80211r,
       mobility_domain, ft_over_ds, ft_psk_generate_local, ieee80211k, ieee80211v,
       mesh_id, updated_at
FROM wireless_vifs ORDER BY ssid ASC, node_id ASC`)
	if err != nil {
		return nil, fmt.Errorf("list wireless_vifs: %w", err)
	}
	defer rows.Close()

	out := make([]WirelessVIF, 0)
	for rows.Next() {
		var (
			v          WirelessVIF
			hidden     int
			disabled   int
			roaming    int
			ftOverDS   int
			ftPSKLocal int
			k11        int
			v11        int
			updatedAt  string
		)
		if err := rows.Scan(
			&v.ID, &v.NodeID, &v.RadioName, &v.Ifname, &v.SSID, &v.BSSID,
			&v.Mode, &v.Encryption, &hidden, &disabled, &v.NetworkName,
			&v.VLANID, &roaming, &v.MobilityDomain, &ftOverDS, &ftPSKLocal,
			&k11, &v11, &v.MeshID, &updatedAt,
		); err != nil {
			return nil, err
		}
		v.Hidden = hidden != 0
		v.Disabled = disabled != 0
		v.Roaming80211r = roaming != 0
		v.FTOverDS = ftOverDS != 0
		v.FTPSKGenerateLocal = ftPSKLocal != 0
		v.IEEE80211k = k11 != 0
		v.IEEE80211v = v11 != 0
		v.UpdatedAt = parseTime(updatedAt)
		out = append(out, v)
	}
	return out, rows.Err()
}

// ListTopologyDevices returns all unmanaged/"dumb" topology devices and pinned wired endpoints.
func (s *Store) ListTopologyDevices(ctx context.Context) ([]TopologyDevice, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, name, device_type, category, linked_device_id, manufacturer, model,
       port_count, icon, ip_address, mac_address, location, vlan_ids_json, notes, management_url, created_at, updated_at
FROM topology_devices ORDER BY name ASC`)
	if err != nil {
		return nil, fmt.Errorf("list topology_devices: %w", err)
	}
	defer rows.Close()

	out := make([]TopologyDevice, 0)
	for rows.Next() {
		var (
			d         TopologyDevice
			vlansJSON string
			createdAt string
			updatedAt string
		)
		if err := rows.Scan(
			&d.ID, &d.Name, &d.DeviceType, &d.Category, &d.LinkedDeviceID,
			&d.Manufacturer, &d.Model, &d.PortCount, &d.Icon, &d.IPAddress,
			&d.MACAddress, &d.Location, &vlansJSON, &d.Notes, &d.ManagementURL, &createdAt, &updatedAt,
		); err != nil {
			return nil, err
		}
		d.VLANIDs = []int{}
		_ = json.Unmarshal([]byte(vlansJSON), &d.VLANIDs)
		d.CreatedAt = parseTime(createdAt)
		d.UpdatedAt = parseTime(updatedAt)
		out = append(out, d)
	}
	return out, rows.Err()
}

// ListTopologyLinks returns all persisted topology links.
func (s *Store) ListTopologyLinks(ctx context.Context) ([]TopologyLink, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, source_kind, source_id, source_port, target_kind, target_id, target_port,
       medium, vlan_ids_json, speed_mbps, path_role, confidence, evidence,
       manual_override, suppressed, label, updated_at
FROM topology_links ORDER BY updated_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("list topology_links: %w", err)
	}
	defer rows.Close()

	out := make([]TopologyLink, 0)
	for rows.Next() {
		var (
			l              TopologyLink
			vlansJSON      string
			manualOverride int
			suppressed     int
			updatedAt      string
		)
		if err := rows.Scan(
			&l.ID, &l.SourceKind, &l.SourceID, &l.SourcePort,
			&l.TargetKind, &l.TargetID, &l.TargetPort, &l.Medium,
			&vlansJSON, &l.SpeedMbps, &l.PathRole, &l.Confidence,
			&l.Evidence, &manualOverride, &suppressed, &l.Label, &updatedAt,
		); err != nil {
			return nil, err
		}
		l.VLANIDs = []int{}
		_ = json.Unmarshal([]byte(vlansJSON), &l.VLANIDs)
		l.ManualOverride = manualOverride != 0
		l.Suppressed = suppressed != 0
		l.UpdatedAt = parseTime(updatedAt)
		out = append(out, l)
	}
	return out, rows.Err()
}
