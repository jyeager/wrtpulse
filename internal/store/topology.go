package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"
)

// TopologyDeviceInput carries create/update fields for unmanaged/"dumb" devices
// or manually placed wired endpoint locations.
type TopologyDeviceInput struct {
	Name           string `json:"name"`
	DeviceType     string `json:"device_type"`
	Category       string `json:"category"` // "infrastructure" or "wired_endpoint"
	LinkedDeviceID string `json:"linked_device_id,omitempty"`
	Manufacturer   string `json:"manufacturer,omitempty"`
	Model          string `json:"model,omitempty"`
	PortCount      int    `json:"port_count,omitempty"`
	Icon           string `json:"icon,omitempty"`
	IPAddress      string `json:"ip_address,omitempty"`
	MACAddress     string `json:"mac_address,omitempty"`
	Location       string `json:"location,omitempty"`
	VLANIDs        []int  `json:"vlan_ids"`
	Notes          string `json:"notes,omitempty"`
	ManagementURL  string `json:"management_url,omitempty"`
}

// NormalizeManagementURL validates and normalizes an optional device login/management URL.
// Only http:// and https:// schemes are permitted.
func NormalizeManagementURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("invalid management URL")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("management URL must use http:// or https://")
	}
	return u.String(), nil
}

// TopologyLinkInput carries create/update fields for manual/confirmed topology links.
type TopologyLinkInput struct {
	SourceKind         string `json:"source_kind"`
	SourceID           string `json:"source_id"`
	SourcePort         string `json:"source_port,omitempty"`
	TargetKind         string `json:"target_kind"`
	TargetID           string `json:"target_id"`
	TargetPort         string `json:"target_port,omitempty"`
	Medium             string `json:"medium"`
	VLANIDs            []int  `json:"vlan_ids"`
	SpeedMbps          int    `json:"speed_mbps,omitempty"`
	PathRole           string `json:"path_role"`
	Confidence         string `json:"confidence"`
	Evidence           string `json:"evidence,omitempty"`
	ManualOverride     bool   `json:"manual_override"`
	Suppressed         bool   `json:"suppressed"`
	Label              string `json:"label,omitempty"`
	ReplaceConflicting bool   `json:"replace_conflicting,omitempty"`
}

// PortConflictError is returned when attempting to wire a physical port that is
// already connected to a different device/port without ReplaceConflicting set.
type PortConflictError struct {
	Conflicts []TopologyLink `json:"conflicts"`
	Message   string         `json:"error"`
}

func (e *PortConflictError) Error() string {
	return e.Message
}

// CreateTopologyDevice adds an unmanaged/"dumb" device (e.g., MoCA adapter, unmanaged switch,
// ONT) or a pinned wired endpoint to the topology.
func (s *Store) CreateTopologyDevice(ctx context.Context, in TopologyDeviceInput) (TopologyDevice, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return TopologyDevice{}, errors.New("name is required")
	}
	in.DeviceType = strings.TrimSpace(in.DeviceType)
	if in.DeviceType == "" {
		in.DeviceType = "other"
	}
	if in.Category == "" {
		in.Category = "infrastructure"
	}
	if in.Category != "infrastructure" && in.Category != "wired_endpoint" {
		return TopologyDevice{}, fmt.Errorf("invalid category %q", in.Category)
	}
	if in.VLANIDs == nil {
		in.VLANIDs = []int{}
	}
	mgmtURL, err := NormalizeManagementURL(in.ManagementURL)
	if err != nil {
		return TopologyDevice{}, err
	}
	vlansJSON, _ := json.Marshal(in.VLANIDs)
	now := time.Now().UTC()
	id := newID("tdev")

	_, err = s.db.ExecContext(ctx, `
INSERT INTO topology_devices (
	id, name, device_type, category, linked_device_id, manufacturer, model,
	port_count, icon, ip_address, mac_address, location, vlan_ids_json, notes, management_url, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, in.Name, in.DeviceType, in.Category, in.LinkedDeviceID,
		in.Manufacturer, in.Model, in.PortCount, strings.TrimSpace(in.Icon), in.IPAddress,
		strings.ToLower(strings.TrimSpace(in.MACAddress)), in.Location,
		string(vlansJSON), in.Notes, mgmtURL, formatTime(now), formatTime(now),
	)
	if err != nil {
		return TopologyDevice{}, fmt.Errorf("insert topology_device: %w", err)
	}
	s.notifyChanged()
	return s.GetTopologyDevice(ctx, id)
}

// GetTopologyDevice fetches a single unmanaged/dumb topology device by ID.
func (s *Store) GetTopologyDevice(ctx context.Context, id string) (TopologyDevice, error) {
	devices, err := s.ListTopologyDevices(ctx)
	if err != nil {
		return TopologyDevice{}, err
	}
	for _, d := range devices {
		if d.ID == id {
			return d, nil
		}
	}
	return TopologyDevice{}, ErrNotFound
}

// UpdateTopologyDevice edits a user-added unmanaged/dumb topology device.
func (s *Store) UpdateTopologyDevice(ctx context.Context, id string, in TopologyDeviceInput) (TopologyDevice, error) {
	if _, err := s.GetTopologyDevice(ctx, id); err != nil {
		return TopologyDevice{}, err
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return TopologyDevice{}, errors.New("name is required")
	}
	if in.Category == "" {
		in.Category = "infrastructure"
	}
	if in.VLANIDs == nil {
		in.VLANIDs = []int{}
	}
	mgmtURL, err := NormalizeManagementURL(in.ManagementURL)
	if err != nil {
		return TopologyDevice{}, err
	}
	vlansJSON, _ := json.Marshal(in.VLANIDs)

	_, err = s.db.ExecContext(ctx, `
UPDATE topology_devices SET
	name = ?, device_type = ?, category = ?, linked_device_id = ?,
	manufacturer = ?, model = ?, port_count = ?, icon = ?, ip_address = ?,
	mac_address = ?, location = ?, vlan_ids_json = ?, notes = ?, management_url = ?, updated_at = ?
WHERE id = ?`,
		in.Name, in.DeviceType, in.Category, in.LinkedDeviceID,
		in.Manufacturer, in.Model, in.PortCount, strings.TrimSpace(in.Icon), in.IPAddress,
		strings.ToLower(strings.TrimSpace(in.MACAddress)), in.Location,
		string(vlansJSON), in.Notes, mgmtURL, formatTime(time.Now().UTC()), id,
	)
	if err != nil {
		return TopologyDevice{}, fmt.Errorf("update topology_device: %w", err)
	}
	s.notifyChanged()
	return s.GetTopologyDevice(ctx, id)
}

// DeleteTopologyDevice removes a dumb device and cleans up any links referencing it.
func (s *Store) DeleteTopologyDevice(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	_, _ = tx.ExecContext(ctx, `
DELETE FROM topology_links
WHERE (source_kind = 'topology_device' AND source_id = ?)
   OR (target_kind = 'topology_device' AND target_id = ?)`, id, id)

	res, err := tx.ExecContext(ctx, `DELETE FROM topology_devices WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.notifyChanged()
	return nil
}

// CreateTopologyLink creates a manual or inferred topology link.
// - If an active physical link already exists between the exact same two devices on
//   the same port(s), it updates that single connection in place instead of creating a duplicate.
// - If a specified physical port is already occupied by a different connection, it returns
//   *PortConflictError unless in.ReplaceConflicting is true (which disconnects the conflicting link(s)).
// - When an active manual link is saved, any non-manual inferred link that it directly or
//   transitively (via unmanaged topology_devices) supersedes is removed.
func (s *Store) CreateTopologyLink(ctx context.Context, in TopologyLinkInput) (TopologyLink, error) {
	if err := validateTopologyLinkInput(&in); err != nil {
		return TopologyLink{}, err
	}
	in.SourcePort = strings.TrimSpace(in.SourcePort)
	in.TargetPort = strings.TrimSpace(in.TargetPort)
	now := time.Now().UTC()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return TopologyLink{}, err
	}
	defer func() { _ = tx.Rollback() }()

	mergeTarget, err := resolvePortConflictsTx(ctx, tx, "", in)
	if err != nil {
		return TopologyLink{}, err
	}

	var id string
	if mergeTarget != nil {
		id = mergeTarget.ID
		mergedVLANs := mergeSortedVLANs(mergeTarget.VLANIDs, in.VLANIDs)
		// Preserve any existing port on the side left unspecified in the new request.
		srcPort := in.SourcePort
		dstPort := in.TargetPort
		sameDir := mergeTarget.SourceKind == in.SourceKind && mergeTarget.SourceID == in.SourceID
		if srcPort == "" {
			if sameDir {
				srcPort = mergeTarget.SourcePort
			} else {
				srcPort = mergeTarget.TargetPort
			}
		}
		if dstPort == "" {
			if sameDir {
				dstPort = mergeTarget.TargetPort
			} else {
				dstPort = mergeTarget.SourcePort
			}
		}
		vlansJSON, _ := json.Marshal(mergedVLANs)
		_, err = tx.ExecContext(ctx, `
UPDATE topology_links SET
	source_kind = ?, source_id = ?, source_port = ?,
	target_kind = ?, target_id = ?, target_port = ?,
	medium = ?, vlan_ids_json = ?, speed_mbps = ?, path_role = ?,
	confidence = ?, evidence = ?, manual_override = ?, suppressed = ?,
	label = ?, updated_at = ?
WHERE id = ?`,
			in.SourceKind, in.SourceID, srcPort,
			in.TargetKind, in.TargetID, dstPort,
			in.Medium, string(vlansJSON), in.SpeedMbps, in.PathRole,
			in.Confidence, in.Evidence, boolToInt(in.ManualOverride || mergeTarget.ManualOverride),
			boolToInt(in.Suppressed), in.Label, formatTime(now), id,
		)
		if err != nil {
			return TopologyLink{}, fmt.Errorf("merge existing topology_link: %w", err)
		}
	} else {
		id = newID("link")
		vlansJSON, _ := json.Marshal(in.VLANIDs)
		_, err = tx.ExecContext(ctx, `
INSERT INTO topology_links (
	id, source_kind, source_id, source_port, target_kind, target_id, target_port,
	medium, vlan_ids_json, speed_mbps, path_role, confidence, evidence,
	manual_override, suppressed, label, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, in.SourceKind, in.SourceID, in.SourcePort,
			in.TargetKind, in.TargetID, in.TargetPort, in.Medium,
			string(vlansJSON), in.SpeedMbps, in.PathRole, in.Confidence,
			in.Evidence, boolToInt(in.ManualOverride), boolToInt(in.Suppressed),
			in.Label, formatTime(now),
		)
		if err != nil {
			return TopologyLink{}, fmt.Errorf("insert topology_link: %w", err)
		}
	}

	if in.ManualOverride && !in.Suppressed {
		if err := pruneSupersededInferredLinksTx(ctx, tx); err != nil {
			return TopologyLink{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return TopologyLink{}, err
	}
	s.notifyChanged()
	return s.GetTopologyLink(ctx, id)
}

// GetTopologyLink fetches one link by ID.
func (s *Store) GetTopologyLink(ctx context.Context, id string) (TopologyLink, error) {
	links, err := s.ListTopologyLinks(ctx)
	if err != nil {
		return TopologyLink{}, err
	}
	for _, l := range links {
		if l.ID == id {
			return l, nil
		}
	}
	return TopologyLink{}, ErrNotFound
}

// UpdateTopologyLink updates a topology link (confirming, editing VLANs/medium/ports, or suppressing).
func (s *Store) UpdateTopologyLink(ctx context.Context, id string, in TopologyLinkInput) (TopologyLink, error) {
	if _, err := s.GetTopologyLink(ctx, id); err != nil {
		return TopologyLink{}, err
	}
	if err := validateTopologyLinkInput(&in); err != nil {
		return TopologyLink{}, err
	}
	in.SourcePort = strings.TrimSpace(in.SourcePort)
	in.TargetPort = strings.TrimSpace(in.TargetPort)
	vlansJSON, _ := json.Marshal(in.VLANIDs)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return TopologyLink{}, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := resolvePortConflictsTx(ctx, tx, id, in); err != nil {
		return TopologyLink{}, err
	}

	_, err = tx.ExecContext(ctx, `
UPDATE topology_links SET
	source_kind = ?, source_id = ?, source_port = ?,
	target_kind = ?, target_id = ?, target_port = ?,
	medium = ?, vlan_ids_json = ?, speed_mbps = ?, path_role = ?,
	confidence = ?, evidence = ?, manual_override = ?, suppressed = ?,
	label = ?, updated_at = ?
WHERE id = ?`,
		in.SourceKind, in.SourceID, in.SourcePort,
		in.TargetKind, in.TargetID, in.TargetPort,
		in.Medium, string(vlansJSON), in.SpeedMbps, in.PathRole,
		in.Confidence, in.Evidence, boolToInt(in.ManualOverride), boolToInt(in.Suppressed),
		in.Label, formatTime(time.Now().UTC()), id,
	)
	if err != nil {
		return TopologyLink{}, fmt.Errorf("update topology_link: %w", err)
	}
	if in.ManualOverride && !in.Suppressed {
		if err := pruneSupersededInferredLinksTx(ctx, tx); err != nil {
			return TopologyLink{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return TopologyLink{}, err
	}
	s.notifyChanged()
	return s.GetTopologyLink(ctx, id)
}

func isSharedBusPort(medium, port string) bool {
	switch medium {
	case "moca", "powerline", "wireless_mesh", "wireless_backhaul":
		return true
	}
	return strings.EqualFold(strings.TrimSpace(port), "coax")
}

func resolvePortConflictsTx(ctx context.Context, tx *sql.Tx, excludeID string, in TopologyLinkInput) (*TopologyLink, error) {
	if in.Suppressed || linkMediumFamily(in.Medium) != "physical" {
		return nil, nil
	}
	srcPort := strings.TrimSpace(in.SourcePort)
	dstPort := strings.TrimSpace(in.TargetPort)
	if srcPort == "" && dstPort == "" && in.Medium != "moca" {
		return nil, nil
	}

	existing, err := listTopologyLinksTx(ctx, tx)
	if err != nil {
		return nil, err
	}

	inSrcKey := in.SourceKind + ":" + in.SourceID
	inDstKey := in.TargetKind + ":" + in.TargetID

	var mergeTarget *TopologyLink
	if excludeID == "" {
		for i := range existing {
			l := existing[i]
			if l.Suppressed || linkMediumFamily(l.Medium) != "physical" {
				continue
			}
			lSrcKey := l.SourceKind + ":" + l.SourceID
			lDstKey := l.TargetKind + ":" + l.TargetID
			sameDir := lSrcKey == inSrcKey && lDstKey == inDstKey
			revDir := lSrcKey == inDstKey && lDstKey == inSrcKey
			if !sameDir && !revDir {
				continue
			}
			// Deduplicate MoCA coax links between the exact same two MoCA adapters.
			if in.Medium == "moca" && l.Medium == "moca" {
				lCopy := l
				mergeTarget = &lCopy
				break
			}
			ePortOnSrc := strings.TrimSpace(l.SourcePort)
			ePortOnDst := strings.TrimSpace(l.TargetPort)
			if revDir {
				ePortOnSrc, ePortOnDst = ePortOnDst, ePortOnSrc
			}
			srcMatch := srcPort != "" && strings.EqualFold(ePortOnSrc, srcPort)
			dstMatch := dstPort != "" && strings.EqualFold(ePortOnDst, dstPort)
			srcConflict := srcPort != "" && ePortOnSrc != "" && !strings.EqualFold(ePortOnSrc, srcPort)
			dstConflict := dstPort != "" && ePortOnDst != "" && !strings.EqualFold(ePortOnDst, dstPort)
			if (srcMatch || dstMatch) && !srcConflict && !dstConflict {
				lCopy := l
				mergeTarget = &lCopy
				break
			}
		}
	}

	// Shared coax/MoCA bus ports can connect to one or more peer adapters simultaneously.
	srcIsShared := isSharedBusPort(in.Medium, srcPort)
	dstIsShared := isSharedBusPort(in.Medium, dstPort)

	conflicts := make([]TopologyLink, 0)
	for _, l := range existing {
		if l.Suppressed || l.ID == excludeID || linkMediumFamily(l.Medium) != "physical" {
			continue
		}
		if mergeTarget != nil && l.ID == mergeTarget.ID {
			continue
		}
		lSrcKey := l.SourceKind + ":" + l.SourceID
		lDstKey := l.TargetKind + ":" + l.TargetID
		lSrcPort := strings.TrimSpace(l.SourcePort)
		lDstPort := strings.TrimSpace(l.TargetPort)

		// An inferred link for the exact same pair is automatically superseded by a manual link.
		samePair := (lSrcKey == inSrcKey && lDstKey == inDstKey) || (lSrcKey == inDstKey && lDstKey == inSrcKey)
		if samePair && !l.ManualOverride && in.ManualOverride {
			continue
		}

		srcOccupied := !srcIsShared && srcPort != "" &&
			((lSrcKey == inSrcKey && !isSharedBusPort(l.Medium, lSrcPort) && strings.EqualFold(lSrcPort, srcPort)) ||
				(lDstKey == inSrcKey && !isSharedBusPort(l.Medium, lDstPort) && strings.EqualFold(lDstPort, srcPort)))
		dstOccupied := !dstIsShared && dstPort != "" &&
			((lSrcKey == inDstKey && !isSharedBusPort(l.Medium, lSrcPort) && strings.EqualFold(lSrcPort, dstPort)) ||
				(lDstKey == inDstKey && !isSharedBusPort(l.Medium, lDstPort) && strings.EqualFold(lDstPort, dstPort)))
		if srcOccupied || dstOccupied {
			conflicts = append(conflicts, l)
		}
	}

	if len(conflicts) > 0 {
		if !in.ReplaceConflicting {
			return nil, &PortConflictError{
				Conflicts: conflicts,
				Message:   fmt.Sprintf("physical port is already connected on %d existing link(s); disconnect the existing connection first or confirm replacement", len(conflicts)),
			}
		}
		for _, c := range conflicts {
			if _, err := tx.ExecContext(ctx, `DELETE FROM topology_links WHERE id = ?`, c.ID); err != nil {
				return nil, fmt.Errorf("delete conflicting topology_link: %w", err)
			}
		}
	}
	return mergeTarget, nil
}

// DeleteTopologyLink deletes a topology link.
func (s *Store) DeleteTopologyLink(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM topology_links WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	s.notifyChanged()
	return nil
}

// InsertIntermediateDevice splits an existing link A -> B into A -> D and D -> B,
// preserving supported VLANs and ports cleanly (e.g., inserting a MoCA adapter or switch).
func (s *Store) InsertIntermediateDevice(ctx context.Context, linkID, deviceID, medium string) ([]TopologyLink, error) {
	orig, err := s.GetTopologyLink(ctx, linkID)
	if err != nil {
		return nil, err
	}
	if _, err := s.GetTopologyDevice(ctx, deviceID); err != nil {
		return nil, err
	}
	if medium == "" {
		medium = orig.Medium
	}

	// Remove the original direct link and replace it with two manual chained links.
	// While this manual path through the intermediate device exists, ReconcileInferredLinks
	// will not resurrect the direct inferred link; if the device is later removed, rescanning
	// cleanly restores the discovered direct link.
	if err := s.DeleteTopologyLink(ctx, orig.ID); err != nil {
		return nil, err
	}

	l1, err := s.CreateTopologyLink(ctx, TopologyLinkInput{
		SourceKind:     orig.SourceKind,
		SourceID:       orig.SourceID,
		SourcePort:     orig.SourcePort,
		TargetKind:     "topology_device",
		TargetID:       deviceID,
		Medium:         medium,
		VLANIDs:        orig.VLANIDs,
		SpeedMbps:      orig.SpeedMbps,
		PathRole:       orig.PathRole,
		Confidence:     "manual",
		Evidence:       "Inserted intermediate topology device",
		ManualOverride: true,
	})
	if err != nil {
		return nil, err
	}
	l2, err := s.CreateTopologyLink(ctx, TopologyLinkInput{
		SourceKind:     "topology_device",
		SourceID:       deviceID,
		TargetKind:     orig.TargetKind,
		TargetID:       orig.TargetID,
		TargetPort:     orig.TargetPort,
		Medium:         medium,
		VLANIDs:        orig.VLANIDs,
		SpeedMbps:      orig.SpeedMbps,
		PathRole:       orig.PathRole,
		Confidence:     "manual",
		Evidence:       "Inserted intermediate topology device",
		ManualOverride: true,
	})
	if err != nil {
		return nil, err
	}
	return []TopologyLink{l1, l2}, nil
}

// ReconcileInferredLinks merges newly inferred topology links into SQLite while:
//  1. Strictly preserving all manual overrides, user-added links, and explicit rejections.
//  2. Preserving previously discovered inferred links across restarts and single-node rescans
//     (never wiping existing inferred links simply because a partial scan omitted them).
//  3. Removing/skipping inferred links that are superseded by a direct manual link or a
//     transitive manual physical path through unmanaged topology devices.
func (s *Store) ReconcileInferredLinks(ctx context.Context, inferred []TopologyLink) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	existing, err := listTopologyLinksTx(ctx, tx)
	if err != nil {
		return err
	}

	cov := buildTopologyCoverage(existing)
	existingInferredByFamily := make(map[string]TopologyLink)
	for _, l := range existing {
		if l.ManualOverride || l.Suppressed {
			continue
		}
		if cov.isSuperseded(l) {
			if _, err := tx.ExecContext(ctx, `DELETE FROM topology_links WHERE id = ?`, l.ID); err != nil {
				return fmt.Errorf("delete superseded inferred topology_link: %w", err)
			}
			continue
		}
		fk := linkPairKey(l.SourceKind, l.SourceID, l.TargetKind, l.TargetID, linkMediumFamily(l.Medium))
		if prev, exists := existingInferredByFamily[fk]; exists {
			// Deduplicate any historical duplicate inferred rows for the same pair+family.
			if linkConfidenceRank(l.Confidence) > linkConfidenceRank(prev.Confidence) {
				_, _ = tx.ExecContext(ctx, `DELETE FROM topology_links WHERE id = ?`, prev.ID)
				existingInferredByFamily[fk] = l
			} else {
				_, _ = tx.ExecContext(ctx, `DELETE FROM topology_links WHERE id = ?`, l.ID)
			}
			continue
		}
		existingInferredByFamily[fk] = l
	}

	nowStr := formatTime(time.Now().UTC())
	for _, l := range inferred {
		if cov.isSuppressed(l) || cov.isSuperseded(l) {
			continue
		}
		fk := linkPairKey(l.SourceKind, l.SourceID, l.TargetKind, l.TargetID, linkMediumFamily(l.Medium))
		if prev, ok := existingInferredByFamily[fk]; ok {
			mergedVLANs := mergeSortedVLANs(prev.VLANIDs, l.VLANIDs)
			if linkConfidenceRank(l.Confidence) >= linkConfidenceRank(prev.Confidence) {
				vlansJSON, _ := json.Marshal(mergedVLANs)
				if _, err := tx.ExecContext(ctx, `
UPDATE topology_links SET
	source_kind = ?, source_id = ?, source_port = ?,
	target_kind = ?, target_id = ?, target_port = ?,
	medium = ?, vlan_ids_json = ?, speed_mbps = ?, path_role = ?,
	confidence = ?, evidence = ?, label = ?, updated_at = ?
WHERE id = ?`,
					l.SourceKind, l.SourceID, l.SourcePort,
					l.TargetKind, l.TargetID, l.TargetPort,
					l.Medium, string(vlansJSON), l.SpeedMbps, l.PathRole,
					l.Confidence, l.Evidence, l.Label, nowStr, prev.ID,
				); err != nil {
					return fmt.Errorf("update inferred topology_link: %w", err)
				}
				l.ID = prev.ID
				l.VLANIDs = mergedVLANs
				existingInferredByFamily[fk] = l
			} else if len(mergedVLANs) != len(prev.VLANIDs) {
				vlansJSON, _ := json.Marshal(mergedVLANs)
				if _, err := tx.ExecContext(ctx, `
UPDATE topology_links SET vlan_ids_json = ?, updated_at = ? WHERE id = ?`,
					string(vlansJSON), nowStr, prev.ID,
				); err != nil {
					return fmt.Errorf("merge vlans on inferred topology_link: %w", err)
				}
				prev.VLANIDs = mergedVLANs
				existingInferredByFamily[fk] = prev
			}
			continue
		}

		vlansJSON, _ := json.Marshal(mergeSortedVLANs(nil, l.VLANIDs))
		newLinkID := newID("link")
		if _, err := tx.ExecContext(ctx, `
INSERT INTO topology_links (
	id, source_kind, source_id, source_port, target_kind, target_id, target_port,
	medium, vlan_ids_json, speed_mbps, path_role, confidence, evidence,
	manual_override, suppressed, label, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 0, ?, ?)`,
			newLinkID, l.SourceKind, l.SourceID, l.SourcePort,
			l.TargetKind, l.TargetID, l.TargetPort, l.Medium,
			string(vlansJSON), l.SpeedMbps, l.PathRole, l.Confidence,
			l.Evidence, l.Label, nowStr,
		); err != nil {
			return fmt.Errorf("insert inferred topology_link: %w", err)
		}
		l.ID = newLinkID
		existingInferredByFamily[fk] = l
	}

	if err := tx.Commit(); err != nil {
		return err
	}
	s.notifyChanged()
	return nil
}

type topologyCoverage struct {
	suppressedExact          map[string]bool
	suppressedFamily         map[string]bool
	manualDirectFamily       map[string]bool
	manualTransitivePhysical map[string]bool
}

func buildTopologyCoverage(links []TopologyLink) topologyCoverage {
	cov := topologyCoverage{
		suppressedExact:          make(map[string]bool),
		suppressedFamily:         make(map[string]bool),
		manualDirectFamily:       make(map[string]bool),
		manualTransitivePhysical: make(map[string]bool),
	}

	// Adjacency list of active manual physical links for detecting transitive paths
	// between two OpenWRT nodes through unmanaged topology_device hops.
	physAdj := make(map[string][]string)
	nodeKeys := make(map[string]bool)

	for _, l := range links {
		fam := linkMediumFamily(l.Medium)
		if l.Suppressed {
			cov.suppressedExact[linkPairKey(l.SourceKind, l.SourceID, l.TargetKind, l.TargetID, l.Medium)] = true
			cov.suppressedFamily[linkPairKey(l.SourceKind, l.SourceID, l.TargetKind, l.TargetID, fam)] = true
			continue
		}
		if !l.ManualOverride {
			continue
		}
		cov.manualDirectFamily[linkPairKey(l.SourceKind, l.SourceID, l.TargetKind, l.TargetID, fam)] = true
		if fam == "physical" {
			sk := l.SourceKind + ":" + l.SourceID
			tk := l.TargetKind + ":" + l.TargetID
			physAdj[sk] = append(physAdj[sk], tk)
			physAdj[tk] = append(physAdj[tk], sk)
			if l.SourceKind == "node" {
				nodeKeys[sk] = true
			}
			if l.TargetKind == "node" {
				nodeKeys[tk] = true
			}
		}
	}

	// BFS from each OpenWRT node traversing ONLY through topology_device hops.
	for startKey := range nodeKeys {
		startID := strings.TrimPrefix(startKey, "node:")
		type qItem struct {
			key  string
			hops int
		}
		queue := []qItem{{key: startKey, hops: 0}}
		visited := map[string]bool{startKey: true}
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			for _, next := range physAdj[cur.key] {
				if strings.HasPrefix(next, "topology_device:") {
					if !visited[next] {
						visited[next] = true
						queue = append(queue, qItem{key: next, hops: cur.hops + 1})
					}
				} else if strings.HasPrefix(next, "node:") && cur.hops > 0 && next != startKey {
					otherID := strings.TrimPrefix(next, "node:")
					cov.manualTransitivePhysical[linkPairKey("node", startID, "node", otherID, "physical")] = true
				}
			}
		}
	}

	return cov
}

func (c topologyCoverage) isSuppressed(l TopologyLink) bool {
	if c.suppressedExact[linkPairKey(l.SourceKind, l.SourceID, l.TargetKind, l.TargetID, l.Medium)] {
		return true
	}
	fam := linkMediumFamily(l.Medium)
	return c.suppressedFamily[linkPairKey(l.SourceKind, l.SourceID, l.TargetKind, l.TargetID, fam)]
}

func (c topologyCoverage) isSuperseded(l TopologyLink) bool {
	fam := linkMediumFamily(l.Medium)
	pk := linkPairKey(l.SourceKind, l.SourceID, l.TargetKind, l.TargetID, fam)
	if c.manualDirectFamily[pk] {
		return true
	}
	if fam == "physical" && l.SourceKind == "node" && l.TargetKind == "node" && c.manualTransitivePhysical[pk] {
		return true
	}
	return false
}

func pruneSupersededInferredLinksTx(ctx context.Context, tx *sql.Tx) error {
	links, err := listTopologyLinksTx(ctx, tx)
	if err != nil {
		return err
	}
	cov := buildTopologyCoverage(links)
	for _, l := range links {
		if l.ManualOverride || l.Suppressed {
			continue
		}
		if cov.isSuperseded(l) {
			if _, err := tx.ExecContext(ctx, `DELETE FROM topology_links WHERE id = ?`, l.ID); err != nil {
				return fmt.Errorf("prune superseded inferred link: %w", err)
			}
		}
	}
	return nil
}

func listTopologyLinksTx(ctx context.Context, tx *sql.Tx) ([]TopologyLink, error) {
	rows, err := tx.QueryContext(ctx, `
SELECT id, source_kind, source_id, source_port, target_kind, target_id, target_port,
       medium, vlan_ids_json, speed_mbps, path_role, confidence, evidence,
       manual_override, suppressed, label, updated_at
FROM topology_links
ORDER BY updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]TopologyLink, 0)
	for rows.Next() {
		var (
			l         TopologyLink
			vlansJSON string
			manual    int
			suppr     int
			updatedAt string
		)
		if err := rows.Scan(
			&l.ID, &l.SourceKind, &l.SourceID, &l.SourcePort,
			&l.TargetKind, &l.TargetID, &l.TargetPort, &l.Medium,
			&vlansJSON, &l.SpeedMbps, &l.PathRole, &l.Confidence,
			&l.Evidence, &manual, &suppr, &l.Label, &updatedAt,
		); err != nil {
			return nil, err
		}
		l.VLANIDs = []int{}
		_ = json.Unmarshal([]byte(vlansJSON), &l.VLANIDs)
		l.ManualOverride = manual != 0
		l.Suppressed = suppr != 0
		l.UpdatedAt = parseTime(updatedAt)
		out = append(out, l)
	}
	return out, rows.Err()
}

func linkMediumFamily(medium string) string {
	switch medium {
	case "wireless_mesh":
		return "wireless_mesh"
	case "wireless_backhaul":
		return "wireless_backhaul"
	default:
		return "physical"
	}
}

func linkConfidenceRank(c string) int {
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

func mergeSortedVLANs(a, b []int) []int {
	seen := make(map[int]bool, len(a)+len(b))
	out := make([]int, 0, len(a)+len(b))
	for _, v := range a {
		if v > 0 && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	for _, v := range b {
		if v > 0 && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	sort.Ints(out)
	return out
}

func validateTopologyLinkInput(in *TopologyLinkInput) error {
	if in.SourceKind == "" {
		in.SourceKind = "node"
	}
	if in.TargetKind == "" {
		in.TargetKind = "node"
	}
	if (in.SourceKind != "node" && in.SourceKind != "topology_device") ||
		(in.TargetKind != "node" && in.TargetKind != "topology_device") {
		return errors.New("source_kind and target_kind must be 'node' or 'topology_device'")
	}
	if strings.TrimSpace(in.SourceID) == "" || strings.TrimSpace(in.TargetID) == "" {
		return errors.New("source_id and target_id are required")
	}
	if in.SourceKind == in.TargetKind && in.SourceID == in.TargetID {
		return errors.New("source and target cannot be identical")
	}
	if in.Medium == "" {
		in.Medium = "wired"
	}
	if in.PathRole == "" {
		if in.Medium == "wireless_mesh" {
			in.PathRole = "mesh_peer"
		} else {
			in.PathRole = "primary"
		}
	}
	if in.Confidence == "" {
		in.Confidence = "manual"
	}
	if in.VLANIDs == nil {
		in.VLANIDs = []int{}
	}
	return nil
}

// GetTopologyLayout loads the persisted user-arranged topology layout, if any.
func (s *Store) GetTopologyLayout(ctx context.Context) (*TopologyLayout, error) {
	var (
		sig       string
		posJSON   string
		updatedAt string
	)
	err := s.db.QueryRowContext(ctx, `SELECT roster_signature, positions_json, updated_at FROM topology_layout WHERE id = 1`).
		Scan(&sig, &posJSON, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get topology_layout: %w", err)
	}
	positions := make(map[string]TopologyPosition)
	_ = json.Unmarshal([]byte(posJSON), &positions)
	return &TopologyLayout{
		RosterSignature: sig,
		Positions:       positions,
		UpdatedAt:       parseTime(updatedAt),
	}, nil
}

// SaveTopologyLayout persists custom dragged device coordinates keyed by the current device roster signature.
func (s *Store) SaveTopologyLayout(ctx context.Context, sig string, positions map[string]TopologyPosition) (TopologyLayout, error) {
	if positions == nil {
		positions = map[string]TopologyPosition{}
	}
	posJSON, err := json.Marshal(positions)
	if err != nil {
		return TopologyLayout{}, fmt.Errorf("marshal topology positions: %w", err)
	}
	now := time.Now().UTC()
	_, err = s.db.ExecContext(ctx, `
INSERT INTO topology_layout (id, roster_signature, positions_json, updated_at)
VALUES (1, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	roster_signature = excluded.roster_signature,
	positions_json = excluded.positions_json,
	updated_at = excluded.updated_at`,
		strings.TrimSpace(sig), string(posJSON), formatTime(now),
	)
	if err != nil {
		return TopologyLayout{}, fmt.Errorf("save topology_layout: %w", err)
	}
	s.notifyChanged()
	return TopologyLayout{
		RosterSignature: strings.TrimSpace(sig),
		Positions:       positions,
		UpdatedAt:       now,
	}, nil
}

// ClearTopologyLayout deletes the saved custom topology layout so auto-layout takes over.
func (s *Store) ClearTopologyLayout(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM topology_layout WHERE id = 1`); err != nil {
		return fmt.Errorf("clear topology_layout: %w", err)
	}
	s.notifyChanged()
	return nil
}

func linkPairKey(sk, sid, tk, tid, medium string) string {
	a := sk + ":" + sid
	b := tk + ":" + tid
	if a > b {
		a, b = b, a
	}
	return a + "|" + b + "|" + medium
}
