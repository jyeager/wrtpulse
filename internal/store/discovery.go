package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// NodeDiscoveryPayload carries all discovered inventory records for one OpenWRT node.
type NodeDiscoveryPayload struct {
	NodeID                string
	SSHHostKeyFingerprint string
	Facts                 NodeFacts
	Interfaces            []DiscoveredInterface
	VLANs                 []VLAN
	DHCPServers           []DHCPServer
	DHCPPools             []DHCPPool
	WirelessRadios        []WirelessRadio
	WirelessVIFs          []WirelessVIF
}

// DiscoveredInterface mirrors the interfaces table for one discovered L3 interface.
type DiscoveredInterface struct {
	Name   string
	Device string
	Proto  string
	MAC    string
	IPv4   []string
	IPv6   []string
	Up     bool
}

// DiscoveryRun records one discovery job execution.
type DiscoveryRun struct {
	ID           string     `json:"id"`
	NodeID       string     `json:"node_id,omitempty"`
	Status       string     `json:"status"`
	Summary      string     `json:"summary"`
	ErrorMessage string     `json:"error_message,omitempty"`
	StartedAt    time.Time  `json:"started_at"`
	FinishedAt   *time.Time `json:"finished_at,omitempty"`
}

// EnvironmentChange records detected configuration drift across rescans.
type EnvironmentChange struct {
	ID         string    `json:"id"`
	EntityType string    `json:"entity_type"`
	EntityID   string    `json:"entity_id"`
	ChangeType string    `json:"change_type"`
	Summary    string    `json:"summary"`
	DetectedAt time.Time `json:"detected_at"`
}

// SaveNodeDiscovery atomically persists discovered facts, interfaces, VLANs, DHCP, and Wi-Fi
// for a single OpenWRT node, preserving existing user overrides (VLAN trust, DHCP expected flags)
// and logging configuration drift into environment_changes.
func (s *Store) SaveNodeDiscovery(ctx context.Context, p NodeDiscoveryPayload) ([]EnvironmentChange, error) {
	now := time.Now().UTC()
	nowStr := formatTime(now)

	// Load prior state for drift detection and override preservation.
	prevNode, err := s.GetNode(ctx, p.NodeID)
	if err != nil {
		return nil, err
	}
	prevVLANs, _ := s.ListVLANs(ctx)
	prevVLANTrust := make(map[int]bool)
	prevVLANSet := make(map[int]bool)
	for _, v := range prevVLANs {
		if v.NodeID == p.NodeID {
			prevVLANTrust[v.VLANID] = v.TrustedInternal
			prevVLANSet[v.VLANID] = true
		}
	}
	prevDHCP, _ := s.ListDHCPServers(ctx)
	prevDHCPExpected := make(map[string]struct {
		expected bool
		notes    string
	})
	for _, d := range prevDHCP {
		if d.NodeID == p.NodeID {
			key := fmt.Sprintf("%d|%s|%s", d.VLANID, d.ServerIP, d.SourceType)
			prevDHCPExpected[key] = struct {
				expected bool
				notes    string
			}{d.Expected, d.Notes}
		}
	}
	prevVIFs, _ := s.ListWirelessVIFs(ctx)
	prevSSIDs := make(map[string]bool)
	for _, v := range prevVIFs {
		if v.NodeID == p.NodeID && v.SSID != "" {
			prevSSIDs[v.SSID] = true
		}
	}

	changes := make([]EnvironmentChange, 0)
	addChange := func(entityType, entityID, changeType, summary string) {
		changes = append(changes, EnvironmentChange{
			ID:         newID("chg"),
			EntityType: entityType,
			EntityID:   entityID,
			ChangeType: changeType,
			Summary:    summary,
			DetectedAt: now,
		})
	}

	if prevNode.Facts != nil {
		if prevNode.Facts.ReleaseVersion != "" && p.Facts.ReleaseVersion != "" && prevNode.Facts.ReleaseVersion != p.Facts.ReleaseVersion {
			addChange("node", p.NodeID, "firmware_changed", fmt.Sprintf("%s OpenWRT release changed %s -> %s", prevNode.DisplayName, prevNode.Facts.ReleaseVersion, p.Facts.ReleaseVersion))
		}
		newVLANSet := make(map[int]bool)
		for _, v := range p.VLANs {
			newVLANSet[v.VLANID] = true
			if !prevVLANSet[v.VLANID] {
				addChange("vlan", p.NodeID, "vlan_added", fmt.Sprintf("%s added VLAN %d (%s)", prevNode.DisplayName, v.VLANID, v.Name))
			}
		}
		for vid := range prevVLANSet {
			if !newVLANSet[vid] {
				addChange("vlan", p.NodeID, "vlan_removed", fmt.Sprintf("%s removed VLAN %d", prevNode.DisplayName, vid))
			}
		}
		newSSIDs := make(map[string]bool)
		for _, v := range p.WirelessVIFs {
			if v.SSID == "" {
				continue
			}
			newSSIDs[v.SSID] = true
			if !prevSSIDs[v.SSID] {
				addChange("wireless", p.NodeID, "ssid_added", fmt.Sprintf("%s added SSID %q", prevNode.DisplayName, v.SSID))
			}
		}
		for ssid := range prevSSIDs {
			if !newSSIDs[ssid] {
				addChange("wireless", p.NodeID, "ssid_removed", fmt.Sprintf("%s removed SSID %q", prevNode.DisplayName, ssid))
			}
		}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin discovery save tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// Update node status, timestamp, and TOFU SSH host key fingerprint if newly observed.
	if p.SSHHostKeyFingerprint != "" {
		_, err = tx.ExecContext(ctx, `
UPDATE nodes SET status = 'online', last_error = '', last_discovered_at = ?, updated_at = ?,
       ssh_host_key_fingerprint = CASE WHEN ssh_host_key_fingerprint = '' THEN ? ELSE ssh_host_key_fingerprint END
WHERE id = ?`, nowStr, nowStr, p.SSHHostKeyFingerprint, p.NodeID)
	} else {
		_, err = tx.ExecContext(ctx, `
UPDATE nodes SET status = 'online', last_error = '', last_discovered_at = ?, updated_at = ?
WHERE id = ?`, nowStr, nowStr, p.NodeID)
	}
	if err != nil {
		return nil, fmt.Errorf("update node status: %w", err)
	}

	// Upsert node_facts.
	macsJSON, _ := json.Marshal(nonNilStrings(p.Facts.MACAddresses))
	warnJSON, _ := json.Marshal(nonNilStrings(p.Facts.Warnings))
	_, err = tx.ExecContext(ctx, `
INSERT INTO node_facts (
	node_id, hostname, model, board_name, target, release_version, release_revision,
	kernel_version, uptime_sec, inferred_role, mac_addresses_json,
	nf_conntrack_acct, flow_offloading, warnings_json, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(node_id) DO UPDATE SET
	hostname = excluded.hostname,
	model = excluded.model,
	board_name = excluded.board_name,
	target = excluded.target,
	release_version = excluded.release_version,
	release_revision = excluded.release_revision,
	kernel_version = excluded.kernel_version,
	uptime_sec = excluded.uptime_sec,
	inferred_role = excluded.inferred_role,
	mac_addresses_json = excluded.mac_addresses_json,
	nf_conntrack_acct = excluded.nf_conntrack_acct,
	flow_offloading = excluded.flow_offloading,
	warnings_json = excluded.warnings_json,
	updated_at = excluded.updated_at`,
		p.NodeID, p.Facts.Hostname, p.Facts.Model, p.Facts.BoardName, p.Facts.Target,
		p.Facts.ReleaseVersion, p.Facts.ReleaseRevision, p.Facts.KernelVersion,
		p.Facts.UptimeSec, p.Facts.InferredRole, string(macsJSON),
		nullableBool(p.Facts.NFConntrackAcct), nullableBool(p.Facts.FlowOffloading),
		string(warnJSON), nowStr,
	)
	if err != nil {
		return nil, fmt.Errorf("upsert node_facts: %w", err)
	}

	// Replace node's interfaces.
	if _, err := tx.ExecContext(ctx, `DELETE FROM interfaces WHERE node_id = ?`, p.NodeID); err != nil {
		return nil, err
	}
	for _, inf := range p.Interfaces {
		v4, _ := json.Marshal(nonNilStrings(inf.IPv4))
		v6, _ := json.Marshal(nonNilStrings(inf.IPv6))
		if _, err := tx.ExecContext(ctx, `
INSERT INTO interfaces (id, node_id, name, device, proto, mac, ipv4_json, ipv6_json, up, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			newID("if"), p.NodeID, inf.Name, inf.Device, inf.Proto, inf.MAC,
			string(v4), string(v6), boolToInt(inf.Up), nowStr,
		); err != nil {
			return nil, fmt.Errorf("insert interface: %w", err)
		}
	}

	// Replace node's VLANs & vlan_ports (preserving per-VLAN trusted_internal override).
	if _, err := tx.ExecContext(ctx, `DELETE FROM vlans WHERE node_id = ?`, p.NodeID); err != nil {
		return nil, err
	}
	for _, v := range p.VLANs {
		trusted := v.TrustedInternal
		if prevT, ok := prevVLANTrust[v.VLANID]; ok {
			trusted = prevT
		}
		vlanRowID := newID("vlan")
		if _, err := tx.ExecContext(ctx, `
INSERT INTO vlans (id, node_id, vlan_id, name, bridge_name, interface_name, subnet_cidr, gateway_ip, firewall_zone, trusted_internal, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			vlanRowID, p.NodeID, v.VLANID, v.Name, v.BridgeName, v.InterfaceName,
			v.SubnetCIDR, v.GatewayIP, v.FirewallZone, boolToInt(trusted), nowStr,
		); err != nil {
			return nil, fmt.Errorf("insert vlan: %w", err)
		}
		for _, port := range v.Ports {
			if _, err := tx.ExecContext(ctx, `
INSERT INTO vlan_ports (id, vlan_row_id, port_name, tagged, pvid)
VALUES (?, ?, ?, ?, ?)`,
				newID("vp"), vlanRowID, port.PortName, boolToInt(port.Tagged), boolToInt(port.PVID),
			); err != nil {
				return nil, fmt.Errorf("insert vlan_port: %w", err)
			}
		}
	}

	// Replace node's DHCP servers & pools (preserving user expected/notes flags).
	if _, err := tx.ExecContext(ctx, `DELETE FROM dhcp_servers WHERE node_id = ?`, p.NodeID); err != nil {
		return nil, err
	}
	for _, d := range p.DHCPServers {
		expected := d.Expected
		notes := d.Notes
		key := fmt.Sprintf("%d|%s|%s", d.VLANID, d.ServerIP, d.SourceType)
		if prev, ok := prevDHCPExpected[key]; ok {
			expected = prev.expected
			if prev.notes != "" {
				notes = prev.notes
			}
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO dhcp_servers (id, node_id, vlan_id, subnet_cidr, server_ip, server_mac, source_type, expected, notes, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			newID("dhcp"), p.NodeID, d.VLANID, d.SubnetCIDR, d.ServerIP,
			d.ServerMAC, d.SourceType, boolToInt(expected), notes, nowStr,
		); err != nil {
			return nil, fmt.Errorf("insert dhcp_server: %w", err)
		}
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM dhcp_pools WHERE node_id = ?`, p.NodeID); err != nil {
		return nil, err
	}
	for _, pool := range p.DHCPPools {
		if _, err := tx.ExecContext(ctx, `
INSERT INTO dhcp_pools (id, node_id, vlan_id, interface_name, enabled, start_offset, limit_count, lease_time, dhcpv6_mode, ra_mode, static_leases_count, relay_target, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			newID("pool"), p.NodeID, pool.VLANID, pool.InterfaceName, boolToInt(pool.Enabled),
			pool.StartOffset, pool.LimitCount, pool.LeaseTime, pool.DHCPv6Mode,
			pool.RAMode, pool.StaticLeasesCount, pool.RelayTarget, nowStr,
		); err != nil {
			return nil, fmt.Errorf("insert dhcp_pool: %w", err)
		}
	}

	// Replace node's wireless radios & VIFs.
	if _, err := tx.ExecContext(ctx, `DELETE FROM wireless_radios WHERE node_id = ?`, p.NodeID); err != nil {
		return nil, err
	}
	for _, r := range p.WirelessRadios {
		if _, err := tx.ExecContext(ctx, `
INSERT INTO wireless_radios (id, node_id, name, band, hw_mode, channel, channel_width, tx_power_dbm, country, disabled, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			newID("rad"), p.NodeID, r.Name, r.Band, r.HWMode, r.Channel,
			r.ChannelWidth, r.TXPowerDBm, r.Country, boolToInt(r.Disabled), nowStr,
		); err != nil {
			return nil, fmt.Errorf("insert wireless_radio: %w", err)
		}
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM wireless_vifs WHERE node_id = ?`, p.NodeID); err != nil {
		return nil, err
	}
	for _, v := range p.WirelessVIFs {
		if _, err := tx.ExecContext(ctx, `
INSERT INTO wireless_vifs (
	id, node_id, radio_name, ifname, ssid, bssid, mode, encryption, hidden, disabled,
	network_name, vlan_id, roaming_80211r, mobility_domain, ft_over_ds, ft_psk_generate_local,
	ieee80211k, ieee80211v, mesh_id, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			newID("vif"), p.NodeID, v.RadioName, v.Ifname, v.SSID, v.BSSID,
			v.Mode, v.Encryption, boolToInt(v.Hidden), boolToInt(v.Disabled),
			v.NetworkName, v.VLANID, boolToInt(v.Roaming80211r), v.MobilityDomain,
			boolToInt(v.FTOverDS), boolToInt(v.FTPSKGenerateLocal),
			boolToInt(v.IEEE80211k), boolToInt(v.IEEE80211v), v.MeshID, nowStr,
		); err != nil {
			return nil, fmt.Errorf("insert wireless_vif: %w", err)
		}
	}

	// Record drift changes.
	for _, ch := range changes {
		if _, err := tx.ExecContext(ctx, `
INSERT INTO environment_changes (id, entity_type, entity_id, change_type, summary, details_json, detected_at)
VALUES (?, ?, ?, ?, ?, '{}', ?)`,
			ch.ID, ch.EntityType, ch.EntityID, ch.ChangeType, ch.Summary, nowStr,
		); err != nil {
			return nil, fmt.Errorf("insert environment_change: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit discovery save: %w", err)
	}
	s.notifyChanged()
	return changes, nil
}

// MarkNodeDiscoveryError records a failed discovery attempt without wiping previously discovered state.
func (s *Store) MarkNodeDiscoveryError(ctx context.Context, nodeID, errMsg string) error {
	nowStr := formatTime(time.Now().UTC())
	_, err := s.db.ExecContext(ctx, `
UPDATE nodes SET status = 'error', last_error = ?, updated_at = ? WHERE id = ?`,
		errMsg, nowStr, nodeID,
	)
	return err
}

// SetNodeConntrackAcct updates the cached nf_conntrack_acct capability flag in node_facts.
func (s *Store) SetNodeConntrackAcct(ctx context.Context, nodeID string, enabled bool) error {
	nowStr := formatTime(time.Now().UTC())
	res, err := s.db.ExecContext(ctx, `
UPDATE node_facts SET nf_conntrack_acct = ?, updated_at = ? WHERE node_id = ?`,
		boolToInt(enabled), nowStr, nodeID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		_, err = s.db.ExecContext(ctx, `
INSERT INTO node_facts (node_id, nf_conntrack_acct, updated_at) VALUES (?, ?, ?)`,
			nodeID, boolToInt(enabled), nowStr,
		)
	}
	s.notifyChanged()
	return err
}

// RecordDiscoveryRun writes a discovery run record for auditability.
func (s *Store) RecordDiscoveryRun(ctx context.Context, nodeID, status, summary, errMsg string, startedAt time.Time) error {
	now := formatTime(time.Now().UTC())
	var nodePtr any
	if strings.TrimSpace(nodeID) != "" {
		nodePtr = nodeID
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO discovery_runs (id, node_id, status, summary, error_message, started_at, finished_at)
VALUES (?, ?, ?, ?, ?, ?, ?)`,
		newID("run"), nodePtr, status, summary, errMsg, formatTime(startedAt), now,
	)
	return err
}

// ListEnvironmentChanges returns recent configuration drift events (newest first).
func (s *Store) ListEnvironmentChanges(ctx context.Context, limit int) ([]EnvironmentChange, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, entity_type, entity_id, change_type, summary, detected_at
FROM environment_changes ORDER BY detected_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]EnvironmentChange, 0)
	for rows.Next() {
		var (
			c  EnvironmentChange
			ts string
		)
		if err := rows.Scan(&c.ID, &c.EntityType, &c.EntityID, &c.ChangeType, &c.Summary, &ts); err != nil {
			return nil, err
		}
		c.DetectedAt = parseTime(ts)
		out = append(out, c)
	}
	return out, rows.Err()
}

// UpdateVLANTrust toggles PRD 0005 trusted_internal for a discovered VLAN row.
func (s *Store) UpdateVLANTrust(ctx context.Context, id string, trusted bool) error {
	res, err := s.db.ExecContext(ctx, `
UPDATE vlans SET trusted_internal = ?, updated_at = ? WHERE id = ?`,
		boolToInt(trusted), formatTime(time.Now().UTC()), id,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	s.notifyChanged()
	return nil
}

// UpdateDHCPServer updates the expected/rogue flag and notes on a detected DHCP server.
func (s *Store) UpdateDHCPServer(ctx context.Context, id string, expected bool, notes string) (DHCPServer, error) {
	res, err := s.db.ExecContext(ctx, `
UPDATE dhcp_servers SET expected = ?, notes = ?, updated_at = ? WHERE id = ?`,
		boolToInt(expected), notes, formatTime(time.Now().UTC()), id,
	)
	if err != nil {
		return DHCPServer{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return DHCPServer{}, ErrNotFound
	}
	s.notifyChanged()
	servers, err := s.ListDHCPServers(ctx)
	if err != nil {
		return DHCPServer{}, err
	}
	for _, d := range servers {
		if d.ID == id {
			return d, nil
		}
	}
	return DHCPServer{}, errors.New("updated dhcp server not found")
}

func nullableBool(b *bool) sql.NullInt64 {
	if b == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: int64(boolToInt(*b)), Valid: true}
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}
