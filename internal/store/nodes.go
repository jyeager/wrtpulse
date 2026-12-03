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

// ValidateNodeInput normalizes defaults and checks required fields on a NodeInput.
func ValidateNodeInput(in *NodeInput) error {
	in.Host = strings.TrimSpace(in.Host)
	if in.Host == "" {
		return errors.New("host is required")
	}
	in.DisplayName = strings.TrimSpace(in.DisplayName)
	if in.DisplayName == "" {
		in.DisplayName = in.Host
	}
	if in.Transport == "" {
		in.Transport = TransportSSH
	}
	if in.Transport != TransportSSH && in.Transport != TransportUbus {
		return fmt.Errorf("unsupported transport %q (want ssh or ubus)", in.Transport)
	}
	if in.Port <= 0 {
		switch {
		case in.Transport == TransportSSH:
			in.Port = 22
		case in.UseTLS:
			in.Port = 443
		default:
			in.Port = 80
		}
	}
	if in.Port > 65535 {
		return fmt.Errorf("invalid port %d", in.Port)
	}
	in.Username = strings.TrimSpace(in.Username)
	if in.Username == "" {
		in.Username = "root"
	}
	if in.AuthMethod == "" {
		if in.SSHKey != nil && strings.TrimSpace(*in.SSHKey) != "" {
			in.AuthMethod = "key"
		} else {
			in.AuthMethod = "password"
		}
	}
	if in.AuthMethod != "password" && in.AuthMethod != "key" {
		return fmt.Errorf("unsupported auth_method %q", in.AuthMethod)
	}
	if in.Transport == TransportUbus && in.AuthMethod == "key" {
		return errors.New("ubus transport only supports password authentication")
	}
	if in.Source == "" {
		in.Source = "ui"
	}
	if in.Tags == nil {
		in.Tags = []string{}
	}
	return nil
}

// CreateNode persists a new OpenWRT node with AES-256-GCM encrypted credentials.
func (s *Store) CreateNode(ctx context.Context, in NodeInput) (Node, error) {
	if err := ValidateNodeInput(&in); err != nil {
		return Node{}, err
	}

	var passwordEnc, sshKeyEnc string
	var err error
	if in.Password != nil && *in.Password != "" {
		if passwordEnc, err = s.cipher.Encrypt(*in.Password); err != nil {
			return Node{}, fmt.Errorf("encrypt node password: %w", err)
		}
	}
	if in.SSHKey != nil && *in.SSHKey != "" {
		if sshKeyEnc, err = s.cipher.Encrypt(*in.SSHKey); err != nil {
			return Node{}, fmt.Errorf("encrypt node ssh key: %w", err)
		}
	}

	tagsJSON, err := json.Marshal(in.Tags)
	if err != nil {
		return Node{}, fmt.Errorf("marshal tags: %w", err)
	}

	now := time.Now().UTC()
	id := newID("node")
	_, err = s.db.ExecContext(ctx, `
INSERT INTO nodes (
	id, display_name, host, transport, port, use_tls, tls_skip_verify,
	username, auth_method, password_enc, ssh_key_enc, role_override,
	port_count, icon, tags_json, notes, source, status, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'pending', ?, ?)`,
		id, in.DisplayName, in.Host, string(in.Transport), in.Port,
		boolToInt(in.UseTLS), boolToInt(in.TLSSkipVerify),
		in.Username, in.AuthMethod, passwordEnc, sshKeyEnc, in.RoleOverride,
		max(0, in.PortCount), strings.TrimSpace(in.Icon), string(tagsJSON), in.Notes, in.Source, formatTime(now), formatTime(now),
	)
	if err != nil {
		if isUniqueViolation(err) {
			return Node{}, fmt.Errorf("%w: node with host %q already exists", ErrConflict, in.Host)
		}
		return Node{}, fmt.Errorf("insert node: %w", err)
	}
	s.notifyChanged()
	return s.GetNode(ctx, id)
}

// ListNodes returns all registered OpenWRT nodes with hydrated facts (secrets masked).
func (s *Store) ListNodes(ctx context.Context) ([]Node, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT
	id, display_name, host, transport, port, use_tls, tls_skip_verify,
	username, auth_method, password_enc != '', ssh_key_enc != '',
	ssh_host_key_fingerprint, role_override, port_count, icon, tags_json, notes, source,
	status, last_error, last_discovered_at, created_at, updated_at
FROM nodes
ORDER BY created_at ASC, display_name ASC`)
	if err != nil {
		return nil, fmt.Errorf("list nodes: %w", err)
	}
	defer rows.Close()

	nodes := make([]Node, 0)
	for rows.Next() {
		n, err := scanNode(rows)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, n)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate nodes: %w", err)
	}

	factsMap, err := s.loadAllNodeFacts(ctx)
	if err != nil {
		return nil, err
	}
	for i := range nodes {
		if f, ok := factsMap[nodes[i].ID]; ok {
			fCopy := f
			nodes[i].Facts = &fCopy
		}
	}
	return nodes, nil
}

// GetNode fetches a single OpenWRT node by ID (secrets masked).
func (s *Store) GetNode(ctx context.Context, id string) (Node, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT
	id, display_name, host, transport, port, use_tls, tls_skip_verify,
	username, auth_method, password_enc != '', ssh_key_enc != '',
	ssh_host_key_fingerprint, role_override, port_count, icon, tags_json, notes, source,
	status, last_error, last_discovered_at, created_at, updated_at
FROM nodes WHERE id = ?`, id)
	n, err := scanNode(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Node{}, ErrNotFound
	}
	if err != nil {
		return Node{}, err
	}
	factsMap, err := s.loadAllNodeFacts(ctx)
	if err != nil {
		return Node{}, err
	}
	if f, ok := factsMap[n.ID]; ok {
		fCopy := f
		n.Facts = &fCopy
	}
	return n, nil
}

// GetNodeByHost looks up a node by its unique host/IP address.
func (s *Store) GetNodeByHost(ctx context.Context, host string) (Node, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT
	id, display_name, host, transport, port, use_tls, tls_skip_verify,
	username, auth_method, password_enc != '', ssh_key_enc != '',
	ssh_host_key_fingerprint, role_override, port_count, icon, tags_json, notes, source,
	status, last_error, last_discovered_at, created_at, updated_at
FROM nodes WHERE host = ?`, strings.TrimSpace(host))
	n, err := scanNode(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Node{}, ErrNotFound
	}
	return n, err
}

// UpdateNode modifies an existing node. Nil Password/SSHKey preserves stored encrypted secrets.
func (s *Store) UpdateNode(ctx context.Context, id string, in NodeInput) (Node, error) {
	if _, err := s.GetNode(ctx, id); err != nil {
		return Node{}, err
	}
	if err := ValidateNodeInput(&in); err != nil {
		return Node{}, err
	}

	var existingPass, existingKey string
	if err := s.db.QueryRowContext(ctx, `SELECT password_enc, ssh_key_enc FROM nodes WHERE id = ?`, id).Scan(&existingPass, &existingKey); err != nil {
		return Node{}, fmt.Errorf("load existing credentials: %w", err)
	}

	passwordEnc := existingPass
	if in.Password != nil {
		if *in.Password == "" {
			passwordEnc = ""
		} else {
			enc, err := s.cipher.Encrypt(*in.Password)
			if err != nil {
				return Node{}, fmt.Errorf("encrypt node password: %w", err)
			}
			passwordEnc = enc
		}
	}

	sshKeyEnc := existingKey
	if in.SSHKey != nil {
		if *in.SSHKey == "" {
			sshKeyEnc = ""
		} else {
			enc, err := s.cipher.Encrypt(*in.SSHKey)
			if err != nil {
				return Node{}, fmt.Errorf("encrypt node ssh key: %w", err)
			}
			sshKeyEnc = enc
		}
	}

	tagsJSON, err := json.Marshal(in.Tags)
	if err != nil {
		return Node{}, fmt.Errorf("marshal tags: %w", err)
	}

	now := time.Now().UTC()
	_, err = s.db.ExecContext(ctx, `
UPDATE nodes SET
	display_name = ?, host = ?, transport = ?, port = ?,
	use_tls = ?, tls_skip_verify = ?, username = ?, auth_method = ?,
	password_enc = ?, ssh_key_enc = ?, role_override = ?, port_count = ?,
	icon = CASE WHEN ? != '' THEN ? ELSE icon END,
	tags_json = ?, notes = ?, updated_at = ?
WHERE id = ?`,
		in.DisplayName, in.Host, string(in.Transport), in.Port,
		boolToInt(in.UseTLS), boolToInt(in.TLSSkipVerify),
		in.Username, in.AuthMethod, passwordEnc, sshKeyEnc,
		in.RoleOverride, max(0, in.PortCount),
		strings.TrimSpace(in.Icon), strings.TrimSpace(in.Icon),
		string(tagsJSON), in.Notes, formatTime(now), id,
	)
	if err != nil {
		if isUniqueViolation(err) {
			return Node{}, fmt.Errorf("%w: node with host %q already exists", ErrConflict, in.Host)
		}
		return Node{}, fmt.Errorf("update node: %w", err)
	}
	s.notifyChanged()
	return s.GetNode(ctx, id)
}

// UpdateNodePortCount sets the physical port count for an OpenWRT node from the topology UI.
func (s *Store) UpdateNodePortCount(ctx context.Context, id string, portCount int) (Node, error) {
	if portCount < 0 || portCount > 64 {
		return Node{}, errors.New("port_count must be between 0 and 64")
	}
	res, err := s.db.ExecContext(ctx, `UPDATE nodes SET port_count = ?, updated_at = ? WHERE id = ?`,
		portCount, formatTime(time.Now().UTC()), id)
	if err != nil {
		return Node{}, fmt.Errorf("update node port_count: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Node{}, ErrNotFound
	}
	s.notifyChanged()
	return s.GetNode(ctx, id)
}

// UpdateNodeIcon sets or clears (empty string = default) the topology icon key for an OpenWRT node.
func (s *Store) UpdateNodeIcon(ctx context.Context, id string, icon string) (Node, error) {
	icon = strings.TrimSpace(icon)
	if len(icon) > 64 {
		return Node{}, errors.New("icon name too long")
	}
	res, err := s.db.ExecContext(ctx, `UPDATE nodes SET icon = ?, updated_at = ? WHERE id = ?`,
		icon, formatTime(time.Now().UTC()), id)
	if err != nil {
		return Node{}, fmt.Errorf("update node icon: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Node{}, ErrNotFound
	}
	s.notifyChanged()
	return s.GetNode(ctx, id)
}

// DeleteNode removes a node and cascades to its discovered child records and topology links.
func (s *Store) DeleteNode(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	_, _ = tx.ExecContext(ctx, `
DELETE FROM topology_links
WHERE (source_kind = 'node' AND source_id = ?)
   OR (target_kind = 'node' AND target_id = ?)`, id, id)

	res, err := tx.ExecContext(ctx, `DELETE FROM nodes WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete node: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("check deleted rows: %w", err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.notifyChanged()
	return nil
}

// GetNodeCredentials decrypts router credentials strictly for internal collector execution.
func (s *Store) GetNodeCredentials(ctx context.Context, id string) (NodeCredentials, error) {
	var username, passEnc, keyEnc string
	err := s.db.QueryRowContext(ctx, `SELECT username, password_enc, ssh_key_enc FROM nodes WHERE id = ?`, id).
		Scan(&username, &passEnc, &keyEnc)
	if errors.Is(err, sql.ErrNoRows) {
		return NodeCredentials{}, ErrNotFound
	}
	if err != nil {
		return NodeCredentials{}, fmt.Errorf("query node credentials: %w", err)
	}
	pass, err := s.cipher.Decrypt(passEnc)
	if err != nil {
		return NodeCredentials{}, fmt.Errorf("decrypt password: %w", err)
	}
	key, err := s.cipher.Decrypt(keyEnc)
	if err != nil {
		return NodeCredentials{}, fmt.Errorf("decrypt ssh key: %w", err)
	}
	return NodeCredentials{
		Username: username,
		Password: pass,
		SSHKey:   key,
	}, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanNode(sc rowScanner) (Node, error) {
	var (
		n                Node
		transport        string
		useTLS           int
		tlsSkipVerify    int
		hasPass          int
		hasKey           int
		tagsJSON         string
		lastDiscoveredAt sql.NullString
		createdAt        string
		updatedAt        string
	)
	if err := sc.Scan(
		&n.ID, &n.DisplayName, &n.Host, &transport, &n.Port,
		&useTLS, &tlsSkipVerify, &n.Username, &n.AuthMethod,
		&hasPass, &hasKey, &n.SSHHostKeyFingerprint, &n.RoleOverride, &n.PortCount, &n.Icon,
		&tagsJSON, &n.Notes, &n.Source, &n.Status, &n.LastError,
		&lastDiscoveredAt, &createdAt, &updatedAt,
	); err != nil {
		return Node{}, err
	}
	n.Transport = TransportType(transport)
	n.UseTLS = useTLS != 0
	n.TLSSkipVerify = tlsSkipVerify != 0
	n.HasPassword = hasPass != 0
	n.HasSSHKey = hasKey != 0
	n.Tags = []string{}
	if tagsJSON != "" {
		_ = json.Unmarshal([]byte(tagsJSON), &n.Tags)
	}
	if lastDiscoveredAt.Valid && lastDiscoveredAt.String != "" {
		t := parseTime(lastDiscoveredAt.String)
		n.LastDiscoveredAt = &t
	}
	n.CreatedAt = parseTime(createdAt)
	n.UpdatedAt = parseTime(updatedAt)
	return n, nil
}

func (s *Store) loadAllNodeFacts(ctx context.Context) (map[string]NodeFacts, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT node_id, hostname, model, board_name, target, release_version,
       release_revision, kernel_version, uptime_sec, inferred_role,
       mac_addresses_json, nf_conntrack_acct, flow_offloading, warnings_json, updated_at
FROM node_facts`)
	if err != nil {
		return nil, fmt.Errorf("load node_facts: %w", err)
	}
	defer rows.Close()

	out := make(map[string]NodeFacts)
	for rows.Next() {
		var (
			f         NodeFacts
			macsJSON  string
			conntrack sql.NullInt64
			offload   sql.NullInt64
			warnJSON  string
			updatedAt string
		)
		if err := rows.Scan(
			&f.NodeID, &f.Hostname, &f.Model, &f.BoardName, &f.Target,
			&f.ReleaseVersion, &f.ReleaseRevision, &f.KernelVersion,
			&f.UptimeSec, &f.InferredRole, &macsJSON, &conntrack,
			&offload, &warnJSON, &updatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan node_facts: %w", err)
		}
		f.MACAddresses = []string{}
		_ = json.Unmarshal([]byte(macsJSON), &f.MACAddresses)
		f.Warnings = []string{}
		_ = json.Unmarshal([]byte(warnJSON), &f.Warnings)
		if conntrack.Valid {
			v := conntrack.Int64 != 0
			f.NFConntrackAcct = &v
		}
		if offload.Valid {
			v := offload.Int64 != 0
			f.FlowOffloading = &v
		}
		f.UpdatedAt = parseTime(updatedAt)
		out[f.NodeID] = f
	}
	return out, rows.Err()
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint failed")
}
