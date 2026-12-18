package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// ObservedAddress is a single IP observation fed into UpsertObservedInterface.
type ObservedAddress struct {
	IPAddress           string
	IPVersion           int
	AddressMode         string
	DHCPServerID        string
	LeaseStartAt        *time.Time
	LeaseEndAt          *time.Time
	LeaseStartEstimated bool
	IsActive            bool
	LastSeenAt          time.Time
}

// ObservedInterface is a normalized per-MAC client snapshot produced by reconciliation or activity events.
type ObservedInterface struct {
	MAC             string
	OUIVendor       string
	IsRandomizedMAC bool
	Hostname        string
	ConnectionType   string // wired, wireless, unknown
	NodeID           string
	InterfaceName    string
	AttachmentFromL3 bool // true when NodeID/InterfaceName came only from L3 ARP/NDP (e.g., br-lan.38), not L2 FDB/Wi-Fi
	VLANID           int
	VLANName        string
	WirelessVIFID   string
	SSID            string
	BSSID           string
	SignalDBm       int
	Band            string
	Channel         string
	TXRateMbps      float64
	RXRateMbps      float64
	InactiveMS      int
	Online          bool
	ObservedAt      time.Time
	Addresses       []ObservedAddress
}

// DefaultWatchKeywords returns the built-in keyword list used to suggest Watched Devices.
func DefaultWatchKeywords() []string {
	return []string{
		"nas", "synology", "unraid", "proxmox", "truenas", "pihole", "pi-hole", "adguard",
		"homeassistant", "home-assistant", "hass", "nvr", "ups", "plex", "jellyfin",
		"server", "raspberry", "rpi", "hub", "bridge", "switch", "wrtpulse", "docker",
		"k8s", "camera", "cam", "ring", "nest", "hue", "lutron", "ecobee", "printer",
		"simplisafe",
	}
}

func normalizeWatchKeywords(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		kw := strings.ToLower(strings.TrimSpace(raw))
		if kw == "" || seen[kw] {
			continue
		}
		seen[kw] = true
		out = append(out, kw)
	}
	return out
}

// GetDeviceSettings returns configurable sync/archive/traffic intervals and watch keywords with safe defaults.
func (s *Store) GetDeviceSettings(ctx context.Context) (DeviceSettings, error) {
	var (
		cfg        DeviceSettings
		autoOUI    int
		kwRaw      string
		updatedAt  string
	)
	err := s.db.QueryRowContext(ctx, `
SELECT sync_interval_sec, archive_after_days, archive_randomized_days, traffic_poll_sec, auto_update_oui, oui_update_days, watch_keywords, updated_at
FROM device_settings WHERE id = 1`).Scan(
		&cfg.SyncIntervalSec, &cfg.ArchiveAfterDays, &cfg.ArchiveRandomizedDays,
		&cfg.TrafficPollSec, &autoOUI, &cfg.OUIUpdateDays, &kwRaw, &updatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return DeviceSettings{
			SyncIntervalSec:       300,
			ArchiveAfterDays:      30,
			ArchiveRandomizedDays: 7,
			TrafficPollSec:        2,
			AutoUpdateOUI:         false,
			OUIUpdateDays:         30,
			WatchKeywords:         DefaultWatchKeywords(),
		}, nil
	}
	if err != nil {
		return DeviceSettings{}, fmt.Errorf("get device_settings: %w", err)
	}
	cfg.AutoUpdateOUI = autoOUI != 0
	if cfg.OUIUpdateDays < 1 {
		cfg.OUIUpdateDays = 30
	}
	if strings.TrimSpace(kwRaw) == "" {
		cfg.WatchKeywords = DefaultWatchKeywords()
	} else {
		cfg.WatchKeywords = normalizeWatchKeywords(strings.Split(kwRaw, ","))
	}
	cfg.UpdatedAt = parseTime(updatedAt)
	return cfg, nil
}

// SaveDeviceSettings validates and persists device sync/archive settings.
func (s *Store) SaveDeviceSettings(ctx context.Context, cfg DeviceSettings) (DeviceSettings, error) {
	if cfg.SyncIntervalSec < 30 {
		cfg.SyncIntervalSec = 30
	}
	if cfg.SyncIntervalSec > 3600 {
		cfg.SyncIntervalSec = 3600
	}
	if cfg.ArchiveAfterDays < 1 {
		cfg.ArchiveAfterDays = 1
	}
	if cfg.ArchiveRandomizedDays < 1 {
		cfg.ArchiveRandomizedDays = 1
	}
	if cfg.TrafficPollSec < 1 {
		cfg.TrafficPollSec = 1
	}
	if cfg.TrafficPollSec > 10 {
		cfg.TrafficPollSec = 10
	}
	if cfg.OUIUpdateDays < 1 {
		cfg.OUIUpdateDays = 30
	}
	if cfg.OUIUpdateDays > 365 {
		cfg.OUIUpdateDays = 365
	}
	if len(cfg.WatchKeywords) == 0 {
		cfg.WatchKeywords = DefaultWatchKeywords()
	} else {
		cfg.WatchKeywords = normalizeWatchKeywords(cfg.WatchKeywords)
	}
	kwStr := strings.Join(cfg.WatchKeywords, ",")
	now := time.Now().UTC()
	_, err := s.db.ExecContext(ctx, `
INSERT INTO device_settings (id, sync_interval_sec, archive_after_days, archive_randomized_days, traffic_poll_sec, auto_update_oui, oui_update_days, watch_keywords, updated_at)
VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	sync_interval_sec = excluded.sync_interval_sec,
	archive_after_days = excluded.archive_after_days,
	archive_randomized_days = excluded.archive_randomized_days,
	traffic_poll_sec = excluded.traffic_poll_sec,
	auto_update_oui = excluded.auto_update_oui,
	oui_update_days = excluded.oui_update_days,
	watch_keywords = excluded.watch_keywords,
	updated_at = excluded.updated_at`,
		cfg.SyncIntervalSec, cfg.ArchiveAfterDays, cfg.ArchiveRandomizedDays, cfg.TrafficPollSec,
		boolToInt(cfg.AutoUpdateOUI), cfg.OUIUpdateDays, kwStr, formatTime(now),
	)
	if err != nil {
		return DeviceSettings{}, fmt.Errorf("save device_settings: %w", err)
	}
	cfg.UpdatedAt = now
	return cfg, nil
}

// UpsertObservedInterface creates or updates a MAC interface and rolls up its parent logical Device.
func (s *Store) UpsertObservedInterface(ctx context.Context, obs ObservedInterface) (string, error) {
	mac := strings.ToLower(strings.TrimSpace(obs.MAC))
	if mac == "" {
		return "", errors.New("MAC address is required")
	}
	now := obs.ObservedAt.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	connType := obs.ConnectionType
	if connType != "wired" && connType != "wireless" {
		connType = "unknown"
	}
	ifaceStatus := "offline"
	if obs.Online {
		ifaceStatus = "online"
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("begin tx upsert device: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var (
		ifaceID      string
		deviceID     string
		existingHost string
		existingVend string
		existingConn string
		existingNode string
		existingIf   string
		existingVID  int
		existingVNam string
		existingSSID string
		existingBSSD string
		existingBand string
		existingChan string
		existingLast string
	)
	err = tx.QueryRowContext(ctx, `
SELECT id, device_id, hostname, oui_vendor, connection_type, node_id, interface_name,
       vlan_id, vlan_name, ssid, bssid, band, channel, last_seen_at
FROM device_interfaces WHERE mac = ?`, mac).Scan(
		&ifaceID, &deviceID, &existingHost, &existingVend, &existingConn, &existingNode,
		&existingIf, &existingVID, &existingVNam, &existingSSID, &existingBSSD,
		&existingBand, &existingChan, &existingLast,
	)

	if errors.Is(err, sql.ErrNoRows) {
		deviceID = newID("dev")
		ifaceID = newID("dif")
		devStatus := "offline"
		if obs.Online {
			devStatus = "online"
		}
		_, err = tx.ExecContext(ctx, `
INSERT INTO devices (id, custom_name, category, notes, status, archive_exempt, first_seen_at, last_seen_at, archived_at, created_at, updated_at)
VALUES (?, '', 'other', '', ?, 0, ?, ?, '', ?, ?)`,
			deviceID, devStatus, formatTime(now), formatTime(now), formatTime(now), formatTime(now),
		)
		if err != nil {
			return "", fmt.Errorf("insert device: %w", err)
		}
		_, err = tx.ExecContext(ctx, `
INSERT INTO device_interfaces (
	id, device_id, mac, oui_vendor, is_randomized_mac, hostname, connection_type,
	node_id, interface_name, vlan_id, vlan_name, wireless_vif_id, ssid, bssid,
	signal_dbm, band, channel, tx_rate_mbps, rx_rate_mbps, inactive_ms,
	status, first_seen_at, last_seen_at, last_synced_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			ifaceID, deviceID, mac, obs.OUIVendor, boolToInt(obs.IsRandomizedMAC),
			obs.Hostname, connType, obs.NodeID, obs.InterfaceName, obs.VLANID, obs.VLANName,
			obs.WirelessVIFID, obs.SSID, obs.BSSID, obs.SignalDBm, obs.Band, obs.Channel,
			obs.TXRateMbps, obs.RXRateMbps, obs.InactiveMS, ifaceStatus,
			formatTime(now), formatTime(now), formatTime(now),
		)
		if err != nil {
			return "", fmt.Errorf("insert device_interface: %w", err)
		}
	} else if err != nil {
		return "", fmt.Errorf("lookup device_interface %s: %w", mac, err)
	} else {
		// Preserve last-known values when a partial update omits them.
		hostname := obs.Hostname
		if hostname == "" {
			hostname = existingHost
		}
		vendor := obs.OUIVendor
		if vendor == "" {
			vendor = existingVend
		}
		if connType == "unknown" && existingConn != "" {
			connType = existingConn
		}
		nodeID := obs.NodeID
		ifName := obs.InterfaceName
		// Never let a low-confidence L3 ARP/NDP fallback (e.g., gateway br-lan.38) clobber
		// a previously known L2 physical switch port or Wi-Fi AP attachment when a device
		// temporarily ages out of the AP's bridge FDB or goes idle/offline.
		if obs.AttachmentFromL3 && existingNode != "" && existingIf != "" && !isLogicalBridgeIf(existingIf) {
			nodeID = existingNode
			ifName = existingIf
		} else {
			if nodeID == "" {
				nodeID = existingNode
			}
			if ifName == "" {
				ifName = existingIf
			}
		}
		vlanID := obs.VLANID
		vlanName := obs.VLANName
		if vlanID == 0 {
			vlanID = existingVID
			vlanName = existingVNam
		}
		ssid := obs.SSID
		bssid := obs.BSSID
		band := obs.Band
		channel := obs.Channel
		if connType == "wireless" {
			if ssid == "" {
				ssid = existingSSID
			}
			if bssid == "" {
				bssid = existingBSSD
			}
			if band == "" {
				band = existingBand
			}
			if channel == "" {
				channel = existingChan
			}
		}

		lastSeen := parseTime(existingLast)
		if obs.Online && now.After(lastSeen) {
			lastSeen = now
		}

		_, err = tx.ExecContext(ctx, `
UPDATE device_interfaces SET
	oui_vendor = ?, is_randomized_mac = ?, hostname = ?, connection_type = ?,
	node_id = ?, interface_name = ?, vlan_id = ?, vlan_name = ?, wireless_vif_id = ?,
	ssid = ?, bssid = ?, signal_dbm = ?, band = ?, channel = ?,
	tx_rate_mbps = ?, rx_rate_mbps = ?, inactive_ms = ?,
	status = ?, last_seen_at = ?, last_synced_at = ?
WHERE id = ?`,
			vendor, boolToInt(obs.IsRandomizedMAC), hostname, connType,
			nodeID, ifName, vlanID, vlanName, obs.WirelessVIFID,
			ssid, bssid, obs.SignalDBm, band, channel,
			obs.TXRateMbps, obs.RXRateMbps, obs.InactiveMS,
			ifaceStatus, formatTime(lastSeen), formatTime(now), ifaceID,
		)
		if err != nil {
			return "", fmt.Errorf("update device_interface: %w", err)
		}
	}

	// Upsert observed IP addresses.
	if len(obs.Addresses) > 0 {
		seenIPs := make(map[string]struct{}, len(obs.Addresses))
		for _, a := range obs.Addresses {
			ip := strings.TrimSpace(a.IPAddress)
			if ip == "" {
				continue
			}
			seenIPs[ip] = struct{}{}
			ipVer := a.IPVersion
			if ipVer != 6 {
				if strings.Contains(ip, ":") {
					ipVer = 6
				} else {
					ipVer = 4
				}
			}
			mode := a.AddressMode
			if mode == "" {
				mode = "unknown"
			}
			var lsStr, leStr string
			if a.LeaseStartAt != nil && !a.LeaseStartAt.IsZero() {
				lsStr = formatTime(*a.LeaseStartAt)
			}
			if a.LeaseEndAt != nil && !a.LeaseEndAt.IsZero() {
				leStr = formatTime(*a.LeaseEndAt)
			}
			addrSeen := a.LastSeenAt
			if addrSeen.IsZero() {
				addrSeen = now
			}
			_, err = tx.ExecContext(ctx, `
INSERT INTO device_addresses (
	id, device_interface_id, ip_address, ip_version, address_mode, dhcp_server_id,
	lease_start_at, lease_end_at, lease_start_estimated, is_active, last_seen_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(device_interface_id, ip_address) DO UPDATE SET
	address_mode = CASE WHEN excluded.address_mode != 'unknown' THEN excluded.address_mode WHEN excluded.ip_version = 6 AND device_addresses.address_mode = 'external_dhcp' THEN 'unknown' ELSE device_addresses.address_mode END,
	dhcp_server_id = CASE WHEN excluded.dhcp_server_id != '' THEN excluded.dhcp_server_id ELSE device_addresses.dhcp_server_id END,
	lease_start_at = CASE WHEN excluded.lease_start_at != '' THEN excluded.lease_start_at ELSE device_addresses.lease_start_at END,
	lease_end_at = CASE WHEN excluded.lease_end_at != '' THEN excluded.lease_end_at ELSE device_addresses.lease_end_at END,
	lease_start_estimated = CASE WHEN excluded.lease_start_at != '' THEN excluded.lease_start_estimated ELSE device_addresses.lease_start_estimated END,
	is_active = excluded.is_active,
	last_seen_at = excluded.last_seen_at`,
				newID("daddr"), ifaceID, ip, ipVer, mode, a.DHCPServerID,
				lsStr, leStr, boolToInt(a.LeaseStartEstimated), boolToInt(a.IsActive), formatTime(addrSeen),
			)
			if err != nil {
				return "", fmt.Errorf("upsert device_address %s: %w", ip, err)
			}
		}
		// Mark addresses not in this active observation as inactive if interface is online.
		if obs.Online {
			rows, qErr := tx.QueryContext(ctx, `SELECT id, ip_address FROM device_addresses WHERE device_interface_id = ?`, ifaceID)
			if qErr == nil {
				var staleIDs []string
				for rows.Next() {
					var aid, aip string
					if rows.Scan(&aid, &aip) == nil {
						if _, ok := seenIPs[aip]; !ok {
							staleIDs = append(staleIDs, aid)
						}
					}
				}
				_ = rows.Close()
				for _, aid := range staleIDs {
					_, _ = tx.ExecContext(ctx, `UPDATE device_addresses SET is_active = 0 WHERE id = ?`, aid)
				}
			}
		}
	}

	if err := recomputeDeviceRollupTx(ctx, tx, deviceID, now); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("commit upsert device: %w", err)
	}
	return deviceID, nil
}

// MarkStaleInterfacesOffline transitions online interfaces not seen in activeMACs to offline
// and recomputes their parent devices' roll-up status.
func (s *Store) MarkStaleInterfacesOffline(ctx context.Context, activeMACs map[string]bool, syncTime time.Time) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.QueryContext(ctx, `SELECT id, device_id, mac, last_seen_at FROM device_interfaces WHERE status = 'online'`)
	if err != nil {
		return 0, err
	}
	type staleRow struct {
		id       string
		deviceID string
	}
	var toOffline []staleRow
	affectedDevices := map[string]struct{}{}
	graceCutoff := syncTime.Add(-30 * time.Second)
	for rows.Next() {
		var id, devID, mac, lastSeenStr string
		if err := rows.Scan(&id, &devID, &mac, &lastSeenStr); err != nil {
			_ = rows.Close()
			return 0, err
		}
		if activeMACs[mac] {
			continue
		}
		if parseTime(lastSeenStr).After(graceCutoff) {
			continue
		}
		toOffline = append(toOffline, staleRow{id: id, deviceID: devID})
		affectedDevices[devID] = struct{}{}
	}
	_ = rows.Close()

	for _, r := range toOffline {
		_, _ = tx.ExecContext(ctx, `UPDATE device_interfaces SET status = 'offline', last_synced_at = ? WHERE id = ?`, formatTime(syncTime), r.id)
		_, _ = tx.ExecContext(ctx, `UPDATE device_addresses SET is_active = 0 WHERE device_interface_id = ?`, r.id)
	}
	for devID := range affectedDevices {
		if err := recomputeDeviceRollupTx(ctx, tx, devID, syncTime); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(toOffline), nil
}

// ArchiveAgedDevices moves non-exempt offline devices older than the configured thresholds to archived.
func (s *Store) ArchiveAgedDevices(ctx context.Context, now time.Time) (int, error) {
	settings, err := s.GetDeviceSettings(ctx)
	if err != nil {
		return 0, err
	}
	normalCutoff := now.Add(-time.Duration(settings.ArchiveAfterDays) * 24 * time.Hour)
	randCutoff := now.Add(-time.Duration(settings.ArchiveRandomizedDays) * 24 * time.Hour)

	rows, err := s.db.QueryContext(ctx, `
SELECT d.id, d.last_seen_at,
       COALESCE(MIN(di.is_randomized_mac), 0) AS all_rand
FROM devices d
LEFT JOIN device_interfaces di ON di.device_id = d.id
WHERE d.status = 'offline' AND d.archive_exempt = 0 AND d.watched = 0
GROUP BY d.id`)
	if err != nil {
		return 0, fmt.Errorf("query archive candidates: %w", err)
	}
	var toArchive []string
	for rows.Next() {
		var id, lastSeenStr string
		var allRand int
		if err := rows.Scan(&id, &lastSeenStr, &allRand); err != nil {
			_ = rows.Close()
			return 0, err
		}
		lastSeen := parseTime(lastSeenStr)
		cutoff := normalCutoff
		if allRand != 0 {
			cutoff = randCutoff
		}
		if !lastSeen.IsZero() && lastSeen.Before(cutoff) {
			toArchive = append(toArchive, id)
		}
	}
	_ = rows.Close()

	for _, id := range toArchive {
		_, _ = s.db.ExecContext(ctx, `
UPDATE devices SET status = 'archived', archived_at = ?, updated_at = ?
WHERE id = ? AND status = 'offline'`, formatTime(now), formatTime(now), id)
	}
	return len(toArchive), nil
}

// ListDevices returns logical devices matching filter along with the total archived count.
func (s *Store) ListDevices(ctx context.Context, f DeviceFilter) ([]Device, int, error) {
	all, err := s.loadAllDevices(ctx)
	if err != nil {
		return nil, 0, err
	}

	archivedTotal := 0
	for _, d := range all {
		if d.Status == "archived" {
			archivedTotal++
		}
	}

	out := make([]Device, 0, len(all))
	for _, d := range all {
		if matchesDeviceFilter(d, f) {
			out = append(out, d)
		}
	}

	// Sort results.
	desc := !strings.EqualFold(f.Order, "asc")
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		var less bool
		switch strings.ToLower(f.Sort) {
		case "name":
			less = strings.ToLower(a.DisplayName) < strings.ToLower(b.DisplayName)
		case "first_seen":
			less = a.FirstSeenAt.Before(b.FirstSeenAt)
		case "status":
			less = deviceStatusRank(a.Status) < deviceStatusRank(b.Status)
		case "connection":
			less = strings.ToLower(primarySortKey(a, "connection")) < strings.ToLower(primarySortKey(b, "connection"))
		case "ip":
			less = primarySortKey(a, "ip") < primarySortKey(b, "ip")
		case "vlan":
			less = primaryVLAN(a) < primaryVLAN(b)
		case "vendor":
			less = strings.ToLower(primarySortKey(a, "vendor")) < strings.ToLower(primarySortKey(b, "vendor"))
		default: // last_seen (with online prioritized when desc)
			if a.Status != b.Status && (a.Status == "online" || b.Status == "online") {
				return a.Status == "online"
			}
			less = a.LastSeenAt.Before(b.LastSeenAt)
		}
		if desc {
			return !less
		}
		return less
	})

	return out, archivedTotal, nil
}

// GetDevice returns a single hydrated logical device with all interfaces and addresses.
func (s *Store) GetDevice(ctx context.Context, id string) (Device, error) {
	all, err := s.loadAllDevices(ctx)
	if err != nil {
		return Device{}, err
	}
	for _, d := range all {
		if d.ID == id {
			return d, nil
		}
	}
	return Device{}, ErrNotFound
}

// UpdateDevice modifies user-editable metadata or archives/unarchives a device.
func (s *Store) UpdateDevice(ctx context.Context, id string, upd DeviceUpdateInput) (Device, error) {
	cur, err := s.GetDevice(ctx, id)
	if err != nil {
		return Device{}, err
	}
	if upd.CustomName != nil {
		cur.CustomName = strings.TrimSpace(*upd.CustomName)
	}
	if upd.Category != nil && strings.TrimSpace(*upd.Category) != "" {
		cur.Category = strings.ToLower(strings.TrimSpace(*upd.Category))
	}
	if upd.Notes != nil {
		cur.Notes = strings.TrimSpace(*upd.Notes)
	}
	if upd.ManagementURL != nil {
		normURL, err := NormalizeManagementURL(*upd.ManagementURL)
		if err != nil {
			return Device{}, err
		}
		cur.ManagementURL = normURL
	}
	if upd.ArchiveExempt != nil {
		cur.ArchiveExempt = *upd.ArchiveExempt
	}
	if upd.Watched != nil {
		cur.Watched = *upd.Watched
		if cur.Watched {
			cur.WatchSuggestionDismissed = false
		}
	}
	if upd.WatchSuggestionDismissed != nil {
		cur.WatchSuggestionDismissed = *upd.WatchSuggestionDismissed
	}

	now := time.Now().UTC()
	archivedAtStr := ""
	if cur.ArchivedAt != nil && !cur.ArchivedAt.IsZero() {
		archivedAtStr = formatTime(*cur.ArchivedAt)
	}
	switch strings.ToLower(strings.TrimSpace(upd.Action)) {
	case "archive":
		cur.Status = "archived"
		archivedAtStr = formatTime(now)
	case "unarchive":
		if cur.Status == "archived" {
			cur.Status = "offline"
			for _, iface := range cur.Interfaces {
				if iface.Status == "online" {
					cur.Status = "online"
					break
				}
			}
			archivedAtStr = ""
		}
	}

	_, err = s.db.ExecContext(ctx, `
UPDATE devices SET custom_name = ?, category = ?, notes = ?, management_url = ?, archive_exempt = ?, watched = ?, watch_suggestion_dismissed = ?, status = ?, archived_at = ?, updated_at = ?
WHERE id = ?`,
		cur.CustomName, cur.Category, cur.Notes, cur.ManagementURL, boolToInt(cur.ArchiveExempt), boolToInt(cur.Watched), boolToInt(cur.WatchSuggestionDismissed), cur.Status, archivedAtStr, formatTime(now), id,
	)
	if err != nil {
		return Device{}, fmt.Errorf("update device: %w", err)
	}
	return s.GetDevice(ctx, id)
}

// MergeDevices combines one or more source devices into targetID, keeping all MACs/IPs and roll-up timestamps.
func (s *Store) MergeDevices(ctx context.Context, targetID string, sourceIDs []string) (Device, error) {
	if targetID == "" || len(sourceIDs) == 0 {
		return Device{}, errors.New("target_id and at least one source_id are required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Device{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var targetExists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM devices WHERE id = ?`, targetID).Scan(&targetExists); err != nil || targetExists == 0 {
		return Device{}, ErrNotFound
	}

	now := time.Now().UTC()
	for _, srcID := range sourceIDs {
		if srcID == "" || srcID == targetID {
			continue
		}
		// Move all interfaces to target device.
		if _, err := tx.ExecContext(ctx, `UPDATE device_interfaces SET device_id = ? WHERE device_id = ?`, targetID, srcID); err != nil {
			return Device{}, fmt.Errorf("move interfaces from %s: %w", srcID, err)
		}
		// Mark any pending merge suggestions between them as merged.
		_, _ = tx.ExecContext(ctx, `
UPDATE device_merge_suggestions SET status = 'merged', updated_at = ?
WHERE (device_a_id = ? AND device_b_id = ?) OR (device_a_id = ? AND device_b_id = ?)`,
			formatTime(now), targetID, srcID, srcID, targetID,
		)
		// Preserve custom_name if target doesn't have one.
		var srcName, srcNotes string
		if tx.QueryRowContext(ctx, `SELECT custom_name, notes FROM devices WHERE id = ?`, srcID).Scan(&srcName, &srcNotes) == nil {
			if srcName != "" {
				_, _ = tx.ExecContext(ctx, `UPDATE devices SET custom_name = CASE WHEN custom_name = '' THEN ? ELSE custom_name END WHERE id = ?`, srcName, targetID)
			}
			if srcNotes != "" {
				_, _ = tx.ExecContext(ctx, `UPDATE devices SET notes = CASE WHEN notes = '' THEN ? ELSE notes || char(10) || ? END WHERE id = ?`, srcNotes, srcNotes, targetID)
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM devices WHERE id = ?`, srcID); err != nil {
			return Device{}, fmt.Errorf("delete merged source device %s: %w", srcID, err)
		}
	}

	if err := recomputeDeviceRollupTx(ctx, tx, targetID, now); err != nil {
		return Device{}, err
	}
	if err := tx.Commit(); err != nil {
		return Device{}, err
	}
	return s.GetDevice(ctx, targetID)
}

// SplitDeviceInterface detaches one MAC interface from a multi-interface device into a new standalone device.
func (s *Store) SplitDeviceInterface(ctx context.Context, deviceID, interfaceID string) (Device, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Device{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var ifaceCount int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM device_interfaces WHERE device_id = ?`, deviceID).Scan(&ifaceCount); err != nil {
		return Device{}, err
	}
	if ifaceCount < 2 {
		return Device{}, errors.New("cannot split a device that has fewer than 2 interfaces")
	}

	var firstSeen, lastSeen, status string
	err = tx.QueryRowContext(ctx, `SELECT first_seen_at, last_seen_at, status FROM device_interfaces WHERE id = ? AND device_id = ?`, interfaceID, deviceID).
		Scan(&firstSeen, &lastSeen, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return Device{}, ErrNotFound
	}
	if err != nil {
		return Device{}, err
	}

	now := time.Now().UTC()
	newDevID := newID("dev")
	_, err = tx.ExecContext(ctx, `
INSERT INTO devices (id, custom_name, category, notes, status, archive_exempt, first_seen_at, last_seen_at, archived_at, created_at, updated_at)
VALUES (?, '', 'other', '', ?, 0, ?, ?, '', ?, ?)`,
		newDevID, status, firstSeen, lastSeen, formatTime(now), formatTime(now),
	)
	if err != nil {
		return Device{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE device_interfaces SET device_id = ? WHERE id = ?`, newDevID, interfaceID); err != nil {
		return Device{}, err
	}
	if err := recomputeDeviceRollupTx(ctx, tx, deviceID, now); err != nil {
		return Device{}, err
	}
	if err := tx.Commit(); err != nil {
		return Device{}, err
	}
	return s.GetDevice(ctx, newDevID)
}

// DeleteDevice permanently deletes a device and all its interfaces/addresses.
func (s *Store) DeleteDevice(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM devices WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete device: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// BackfillOUIVendors re-runs offline vendor resolution across all stored interfaces.
func (s *Store) BackfillOUIVendors(ctx context.Context, lookup func(mac string) (string, bool)) (int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, mac, oui_vendor, is_randomized_mac FROM device_interfaces`)
	if err != nil {
		return 0, err
	}
	type row struct {
		id     string
		mac    string
		vendor string
		rand   bool
	}
	var items []row
	for rows.Next() {
		var r row
		var randInt int
		if err := rows.Scan(&r.id, &r.mac, &r.vendor, &randInt); err != nil {
			_ = rows.Close()
			return 0, err
		}
		r.rand = randInt != 0
		items = append(items, r)
	}
	_ = rows.Close()

	updated := 0
	for _, it := range items {
		newVendor, newRand := lookup(it.mac)
		if newVendor != it.vendor || newRand != it.rand {
			if _, err := s.db.ExecContext(ctx, `UPDATE device_interfaces SET oui_vendor = ?, is_randomized_mac = ? WHERE id = ?`, newVendor, boolToInt(newRand), it.id); err == nil {
				updated++
			}
		}
	}
	return updated, nil
}

// ListPendingMergeSuggestions returns non-dismissed candidate device merge pairs.
func (s *Store) ListPendingMergeSuggestions(ctx context.Context) ([]DeviceMergeSuggestion, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, device_a_id, device_b_id, reason, status, created_at
FROM device_merge_suggestions
WHERE status = 'pending'
ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}

	raw := make([]DeviceMergeSuggestion, 0)
	for rows.Next() {
		var m DeviceMergeSuggestion
		var createdAt string
		if err := rows.Scan(&m.ID, &m.DeviceAID, &m.DeviceBID, &m.Reason, &m.Status, &createdAt); err != nil {
			_ = rows.Close()
			return nil, err
		}
		m.CreatedAt = parseTime(createdAt)
		raw = append(raw, m)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	_ = rows.Close()

	if len(raw) == 0 {
		return raw, nil
	}

	devs, err := s.loadAllDevices(ctx)
	if err != nil {
		return nil, err
	}
	nameByID := make(map[string]string, len(devs))
	for _, d := range devs {
		nameByID[d.ID] = d.DisplayName
	}

	out := make([]DeviceMergeSuggestion, 0, len(raw))
	for _, m := range raw {
		m.DeviceAName = nameByID[m.DeviceAID]
		m.DeviceBName = nameByID[m.DeviceBID]
		if m.DeviceAName != "" && m.DeviceBName != "" {
			out = append(out, m)
		}
	}
	return out, nil
}

// UpsertMergeSuggestion records a candidate merge pair unless already dismissed or present.
func (s *Store) UpsertMergeSuggestion(ctx context.Context, devA, devB, reason string) error {
	if devA == "" || devB == "" || devA == devB {
		return nil
	}
	if devA > devB {
		devA, devB = devB, devA
	}
	now := formatTime(time.Now().UTC())
	_, err := s.db.ExecContext(ctx, `
INSERT INTO device_merge_suggestions (id, device_a_id, device_b_id, reason, status, created_at, updated_at)
VALUES (?, ?, ?, ?, 'pending', ?, ?)
ON CONFLICT(device_a_id, device_b_id) DO NOTHING`,
		newID("msug"), devA, devB, reason, now, now,
	)
	return err
}

// DismissMergeSuggestion marks a merge suggestion as dismissed so it won't reappear.
func (s *Store) DismissMergeSuggestion(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE device_merge_suggestions SET status = 'dismissed', updated_at = ? WHERE id = ?`, formatTime(time.Now().UTC()), id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func recomputeDeviceRollupTx(ctx context.Context, tx *sql.Tx, deviceID string, now time.Time) error {
	rows, err := tx.QueryContext(ctx, `SELECT status, first_seen_at, last_seen_at FROM device_interfaces WHERE device_id = ?`, deviceID)
	if err != nil {
		return err
	}
	var (
		anyOnline bool
		minFirst  time.Time
		maxLast   time.Time
	)
	for rows.Next() {
		var st, fs, ls string
		if err := rows.Scan(&st, &fs, &ls); err != nil {
			_ = rows.Close()
			return err
		}
		if st == "online" {
			anyOnline = true
		}
		ft := parseTime(fs)
		lt := parseTime(ls)
		if !ft.IsZero() && (minFirst.IsZero() || ft.Before(minFirst)) {
			minFirst = ft
		}
		if !lt.IsZero() && (maxLast.IsZero() || lt.After(maxLast)) {
			maxLast = lt
		}
	}
	_ = rows.Close()

	var curStatus, curArchived string
	if err := tx.QueryRowContext(ctx, `SELECT status, archived_at FROM devices WHERE id = ?`, deviceID).Scan(&curStatus, &curArchived); err != nil {
		return err
	}

	nextStatus := curStatus
	nextArchived := curArchived
	if anyOnline {
		nextStatus = "online"
		nextArchived = "" // Auto-reactivate if seen again!
	} else if curStatus != "archived" {
		nextStatus = "offline"
	}

	if minFirst.IsZero() {
		minFirst = now
	}
	if maxLast.IsZero() {
		maxLast = now
	}

	_, err = tx.ExecContext(ctx, `
UPDATE devices SET status = ?, first_seen_at = ?, last_seen_at = ?, archived_at = ?, updated_at = ?
WHERE id = ?`,
		nextStatus, formatTime(minFirst), formatTime(maxLast), nextArchived, formatTime(now), deviceID,
	)
	return err
}

func (s *Store) loadAllDevices(ctx context.Context) ([]Device, error) {
	nodeNames := map[string]string{}
	if nRows, err := s.db.QueryContext(ctx, `SELECT id, display_name FROM nodes`); err == nil {
		for nRows.Next() {
			var id, name string
			if nRows.Scan(&id, &name) == nil {
				nodeNames[id] = name
			}
		}
		_ = nRows.Close()
	}

	// Load addresses grouped by device_interface_id.
	addrsByIface := map[string][]DeviceAddress{}
	aRows, err := s.db.QueryContext(ctx, `
SELECT id, device_interface_id, ip_address, ip_version, address_mode, dhcp_server_id,
       lease_start_at, lease_end_at, lease_start_estimated, is_active, last_seen_at
FROM device_addresses
ORDER BY is_active DESC, ip_version ASC, ip_address ASC`)
	if err != nil {
		return nil, fmt.Errorf("load device_addresses: %w", err)
	}
	for aRows.Next() {
		var (
			a           DeviceAddress
			ls, le, lsa string
			est, act    int
		)
		if err := aRows.Scan(&a.ID, &a.DeviceInterfaceID, &a.IPAddress, &a.IPVersion, &a.AddressMode, &a.DHCPServerID, &ls, &le, &est, &act, &lsa); err != nil {
			_ = aRows.Close()
			return nil, err
		}
		if ls != "" {
			t := parseTime(ls)
			if !t.IsZero() {
				a.LeaseStartAt = &t
			}
		}
		if le != "" {
			t := parseTime(le)
			if !t.IsZero() {
				a.LeaseEndAt = &t
			}
		}
		a.LeaseStartEstimated = est != 0
		a.IsActive = act != 0
		a.LastSeenAt = parseTime(lsa)
		addrsByIface[a.DeviceInterfaceID] = append(addrsByIface[a.DeviceInterfaceID], a)
	}
	_ = aRows.Close()

	// Load interfaces grouped by device_id.
	ifacesByDev := map[string][]DeviceInterface{}
	iRows, err := s.db.QueryContext(ctx, `
SELECT id, device_id, mac, oui_vendor, is_randomized_mac, hostname, connection_type,
       node_id, interface_name, vlan_id, vlan_name, wireless_vif_id, ssid, bssid,
       signal_dbm, band, channel, tx_rate_mbps, rx_rate_mbps, inactive_ms,
       status, first_seen_at, last_seen_at, last_synced_at
FROM device_interfaces
ORDER BY status DESC, last_seen_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("load device_interfaces: %w", err)
	}
	for iRows.Next() {
		var (
			di         DeviceInterface
			randInt    int
			fs, ls, sy string
		)
		if err := iRows.Scan(
			&di.ID, &di.DeviceID, &di.MAC, &di.OUIVendor, &randInt, &di.Hostname, &di.ConnectionType,
			&di.NodeID, &di.InterfaceName, &di.VLANID, &di.VLANName, &di.WirelessVIFID, &di.SSID, &di.BSSID,
			&di.SignalDBm, &di.Band, &di.Channel, &di.TXRateMbps, &di.RXRateMbps, &di.InactiveMS,
			&di.Status, &fs, &ls, &sy,
		); err != nil {
			_ = iRows.Close()
			return nil, err
		}
		di.IsRandomizedMAC = randInt != 0
		di.NodeName = nodeNames[di.NodeID]
		di.FirstSeenAt = parseTime(fs)
		di.LastSeenAt = parseTime(ls)
		di.LastSyncedAt = parseTime(sy)
		di.Addresses = addrsByIface[di.ID]
		if di.Addresses == nil {
			di.Addresses = []DeviceAddress{}
		}
		ifacesByDev[di.DeviceID] = append(ifacesByDev[di.DeviceID], di)
	}
	_ = iRows.Close()

	dRows, err := s.db.QueryContext(ctx, `
SELECT id, custom_name, category, notes, management_url, status, archive_exempt, watched, watch_suggestion_dismissed, first_seen_at, last_seen_at, archived_at, created_at, updated_at
FROM devices`)
	if err != nil {
		return nil, fmt.Errorf("load devices: %w", err)
	}
	defer func() { _ = dRows.Close() }()

	out := make([]Device, 0)
	for dRows.Next() {
		var (
			d                                 Device
			exempt, watched, watchDismissed   int
			fs, ls, ar, cr, upd               string
		)
		if err := dRows.Scan(&d.ID, &d.CustomName, &d.Category, &d.Notes, &d.ManagementURL, &d.Status, &exempt, &watched, &watchDismissed, &fs, &ls, &ar, &cr, &upd); err != nil {
			return nil, err
		}
		d.ArchiveExempt = exempt != 0
		d.Watched = watched != 0
		d.WatchSuggestionDismissed = watchDismissed != 0
		d.FirstSeenAt = parseTime(fs)
		d.LastSeenAt = parseTime(ls)
		if ar != "" {
			t := parseTime(ar)
			if !t.IsZero() {
				d.ArchivedAt = &t
			}
		}
		d.CreatedAt = parseTime(cr)
		d.UpdatedAt = parseTime(upd)
		d.Interfaces = ifacesByDev[d.ID]
		if d.Interfaces == nil {
			d.Interfaces = []DeviceInterface{}
		}
		d.DisplayName = computeDeviceDisplayName(d)
		out = append(out, d)
	}
	return out, dRows.Err()
}

func computeDeviceDisplayName(d Device) string {
	if strings.TrimSpace(d.CustomName) != "" {
		return strings.TrimSpace(d.CustomName)
	}
	for _, iface := range d.Interfaces {
		if strings.TrimSpace(iface.Hostname) != "" && iface.Hostname != "*" {
			return strings.TrimSpace(iface.Hostname)
		}
	}
	for _, iface := range d.Interfaces {
		if len(iface.Addresses) > 0 {
			return iface.Addresses[0].IPAddress
		}
	}
	if len(d.Interfaces) > 0 {
		return d.Interfaces[0].MAC
	}
	return d.ID
}

func matchesDeviceFilter(d Device, f DeviceFilter) bool {
	// Archive visibility rules.
	if f.ArchivedOnly {
		if d.Status != "archived" {
			return false
		}
	} else if !f.IncludeArchived && !containsFold(f.Statuses, "archived") {
		if d.Status == "archived" {
			return false
		}
	}

	if len(f.Statuses) > 0 && !containsFold(f.Statuses, d.Status) {
		return false
	}
	if len(f.Categories) > 0 && !containsFold(f.Categories, d.Category) {
		return false
	}
	if f.MultiMACOnly && len(d.Interfaces) < 2 {
		return false
	}
	if f.FirstSeenAfter != nil && d.FirstSeenAt.Before(*f.FirstSeenAfter) {
		return false
	}
	if f.LastSeenAfter != nil && d.LastSeenAt.Before(*f.LastSeenAfter) {
		return false
	}

	// Interface-level multi-select filters (match if ANY linked interface matches).
	if len(f.ConnectionTypes) > 0 {
		ok := false
		for _, iface := range d.Interfaces {
			if containsFold(f.ConnectionTypes, iface.ConnectionType) {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	if len(f.VLANIDs) > 0 {
		ok := false
		for _, iface := range d.Interfaces {
			for _, vid := range f.VLANIDs {
				if iface.VLANID == vid {
					ok = true
					break
				}
			}
			if ok {
				break
			}
		}
		if !ok {
			return false
		}
	}
	if len(f.SSIDs) > 0 {
		ok := false
		for _, iface := range d.Interfaces {
			if containsFold(f.SSIDs, iface.SSID) {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	if len(f.Bands) > 0 {
		ok := false
		for _, iface := range d.Interfaces {
			if containsFold(f.Bands, iface.Band) {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	if len(f.NodeIDs) > 0 {
		ok := false
		for _, iface := range d.Interfaces {
			if containsFold(f.NodeIDs, iface.NodeID) {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	if len(f.Vendors) > 0 {
		ok := false
		for _, iface := range d.Interfaces {
			if containsFold(f.Vendors, iface.OUIVendor) {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	if f.WatchedOnly && !d.Watched {
		return false
	}
	if f.RandomizedOnly {
		ok := false
		for _, iface := range d.Interfaces {
			if iface.IsRandomizedMAC {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	if len(f.AddressModes) > 0 {
		ok := false
		for _, iface := range d.Interfaces {
			for _, a := range iface.Addresses {
				if containsFold(f.AddressModes, a.AddressMode) {
					ok = true
					break
				}
			}
			if ok {
				break
			}
		}
		if !ok {
			return false
		}
	}

	// Free-text query across nickname, hostnames, MACs, IPs, vendor, SSID, notes.
	if q := strings.ToLower(strings.TrimSpace(f.Query)); q != "" {
		hit := strings.Contains(strings.ToLower(d.CustomName), q) ||
			strings.Contains(strings.ToLower(d.DisplayName), q) ||
			strings.Contains(strings.ToLower(d.Notes), q) ||
			strings.Contains(strings.ToLower(d.Category), q)
		if !hit {
			for _, iface := range d.Interfaces {
				if strings.Contains(strings.ToLower(iface.MAC), q) ||
					strings.Contains(strings.ToLower(iface.Hostname), q) ||
					strings.Contains(strings.ToLower(iface.OUIVendor), q) ||
					strings.Contains(strings.ToLower(iface.SSID), q) ||
					strings.Contains(strings.ToLower(iface.NodeName), q) ||
					strings.Contains(strings.ToLower(iface.VLANName), q) {
					hit = true
					break
				}
				for _, a := range iface.Addresses {
					if strings.Contains(strings.ToLower(a.IPAddress), q) {
						hit = true
						break
					}
				}
				if hit {
					break
				}
			}
		}
		if !hit {
			return false
		}
	}
	return true
}

func containsFold(list []string, val string) bool {
	for _, s := range list {
		if strings.EqualFold(strings.TrimSpace(s), strings.TrimSpace(val)) {
			return true
		}
	}
	return false
}

func deviceStatusRank(status string) int {
	switch status {
	case "online":
		return 0
	case "offline":
		return 1
	case "archived":
		return 2
	default:
		return 3
	}
}

func primaryVLAN(d Device) int {
	for _, iface := range d.Interfaces {
		if iface.Status == "online" && iface.VLANID > 0 {
			return iface.VLANID
		}
	}
	for _, iface := range d.Interfaces {
		if iface.VLANID > 0 {
			return iface.VLANID
		}
	}
	return 0
}

func isLogicalBridgeIf(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	return low == "" || strings.HasPrefix(low, "br-") || strings.HasPrefix(low, "vlan")
}

func primarySortKey(d Device, field string) string {
	var p *DeviceInterface
	for i := range d.Interfaces {
		if d.Interfaces[i].Status == "online" {
			p = &d.Interfaces[i]
			break
		}
	}
	if p == nil && len(d.Interfaces) > 0 {
		p = &d.Interfaces[0]
	}
	if p == nil {
		return ""
	}
	switch field {
	case "connection":
		return p.ConnectionType + ":" + p.NodeName + ":" + p.SSID
	case "ip":
		if len(p.Addresses) > 0 {
			return p.Addresses[0].IPAddress
		}
		return ""
	case "vendor":
		if p.IsRandomizedMAC {
			return "zzz_randomized"
		}
		return p.OUIVendor
	default:
		return ""
	}
}

// SuggestWatchedDevices ranks non-watched, non-archived devices that are strong candidates for uptime
// monitoring (servers, network gear, cameras, wired/static-lease hosts, devices with management URLs,
// and smart-home hubs).
func (s *Store) SuggestWatchedDevices(ctx context.Context, limit int) ([]WatchedDeviceSuggestion, error) {
	if limit <= 0 || limit > 50 {
		limit = 8
	}
	devs, _, err := s.ListDevices(ctx, DeviceFilter{IncludeArchived: false})
	if err != nil {
		return nil, err
	}

	infraKeywords := DefaultWatchKeywords()
	if cfg, cErr := s.GetDeviceSettings(ctx); cErr == nil && len(cfg.WatchKeywords) > 0 {
		infraKeywords = cfg.WatchKeywords
	}

	now := time.Now().UTC()
	out := make([]WatchedDeviceSuggestion, 0)
	for _, d := range devs {
		if d.Watched || d.WatchSuggestionDismissed || d.Status == "archived" {
			continue
		}
		score := 0
		var reasons []string

		switch strings.ToLower(d.Category) {
		case "server":
			score += 45
			reasons = append(reasons, "Server / always-on host")
		case "network":
			score += 40
			reasons = append(reasons, "Network infrastructure")
		case "camera":
			score += 35
			reasons = append(reasons, "Security camera / NVR")
		case "printer":
			score += 15
			reasons = append(reasons, "Shared printer")
		}

		if strings.TrimSpace(d.ManagementURL) != "" {
			score += 30
			reasons = append(reasons, "Has a management login URL")
		}

		hasWired := false
		hasStatic := false
		searchBlob := strings.ToLower(d.DisplayName + " " + d.CustomName + " " + d.Notes)
		for _, iface := range d.Interfaces {
			if iface.ConnectionType == "wired" {
				hasWired = true
			}
			searchBlob += " " + strings.ToLower(iface.Hostname+" "+iface.OUIVendor)
			for _, addr := range iface.Addresses {
				if strings.EqualFold(addr.AddressMode, "static") || strings.EqualFold(addr.AddressMode, "dhcp_static") {
					hasStatic = true
				}
			}
		}

		if hasWired {
			score += 20
			reasons = append(reasons, "Wired Ethernet connection")
		}
		if hasStatic {
			score += 20
			reasons = append(reasons, "Static IP / DHCP reservation")
		}

		for _, kw := range infraKeywords {
			if strings.Contains(searchBlob, kw) {
				score += 25
				reasons = append(reasons, "Matches infrastructure/hub profile")
				break
			}
		}

		if d.Status == "online" && !d.FirstSeenAt.IsZero() && now.Sub(d.FirstSeenAt) >= 24*time.Hour {
			score += 10
			if len(reasons) == 0 {
				reasons = append(reasons, "Consistently online device")
			}
		}

		if score >= 20 && len(reasons) > 0 {
			out = append(out, WatchedDeviceSuggestion{
				Device:  d,
				Score:   score,
				Reasons: reasons,
			})
		}
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		if out[i].Device.Status != out[j].Device.Status {
			return out[i].Device.Status == "online"
		}
		return strings.ToLower(out[i].Device.DisplayName) < strings.ToLower(out[j].Device.DisplayName)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
