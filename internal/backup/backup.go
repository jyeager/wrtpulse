package backup

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"

	"github.com/jyeager/wrtpulse/internal/crypto"
	"github.com/jyeager/wrtpulse/internal/store"
)

const (
	FormatVersion     = 1
	MaxArchiveBytes   = 64 * 1024 * 1024  // 64 MiB compressed archive limit
	MaxDecompressed   = 256 * 1024 * 1024 // 256 MiB decompressed JSON limit
	argonTime         = 3
	argonMemoryKiB    = 64 * 1024
	argonThreads      = 2
	argonKeyLen       = 32
	argonSaltLen      = 16
	KeyModePassphrase = "passphrase"
	KeyModeMasterKey  = "master_key"
)

// Category defines a logical group of tables in a portable wrtpulse backup.
type Category struct {
	ID             string   `json:"id"`
	Label          string   `json:"label"`
	Description    string   `json:"description"`
	DefaultInclude bool     `json:"default_include"`
	Tables         []string `json:"tables"`
}

// AllCategories lists all supported backup categories in topological restore order.
var AllCategories = []Category{
	{
		ID:             "infrastructure",
		Label:          "Nodes, VLANs, DHCP & Wi-Fi",
		Description:    "OpenWRT nodes, encrypted SSH/ubus credentials, node facts, interfaces, VLANs, DHCP servers/pools, and wireless configs.",
		DefaultInclude: true,
		Tables: []string{
			"nodes",
			"node_facts",
			"interfaces",
			"vlans",
			"vlan_ports",
			"dhcp_servers",
			"dhcp_pools",
			"wireless_radios",
			"wireless_vifs",
		},
	},
	{
		ID:             "topology",
		Label:          "Topology & Custom Layout",
		Description:    "Unmanaged/dumb infrastructure devices, manual/confirmed/suppressed topology links, and saved canvas positions.",
		DefaultInclude: true,
		Tables: []string{
			"topology_devices",
			"topology_links",
			"topology_layout",
		},
	},
	{
		ID:             "devices",
		Label:          "Connected Devices & Labels",
		Description:    "Device inventory, custom names/icons/notes, watched/archived flags, multi-MAC interfaces, IP addresses, and device settings.",
		DefaultInclude: true,
		Tables: []string{
			"devices",
			"device_interfaces",
			"device_addresses",
			"device_settings",
		},
	},
	{
		ID:             "auth",
		Label:          "Auth, Allowlist & Reverse Proxy",
		Description:    "OIDC/GitHub OAuth config, Break-Glass admin hash, allowlist roles, and OpenWRT nginx/ACME/DDNS reverse proxy config.",
		DefaultInclude: true,
		Tables: []string{
			"auth_settings",
			"auth_allowlist",
			"reverse_proxy_config",
		},
	},
	{
		ID:             "syslog_alerts",
		Label:          "Syslog Sources, Alert Channels & Rules",
		Description:    "Syslog listener & external SSH server configs, per-node log file mappings, host aliases, Discord/Pushover/ntfy/Webhook channels, and alert rules.",
		DefaultInclude: true,
		Tables: []string{
			"syslog_settings",
			"syslog_sources",
			"syslog_node_files",
			"syslog_host_aliases",
			"alert_channels",
			"alert_rules",
		},
	},
	{
		ID:             "metrics_settings",
		Label:          "Metrics & Polling Settings",
		Description:    "Polling cadence, WAN latency targets, retention settings, and map origin coordinates.",
		DefaultInclude: true,
		Tables: []string{
			"metrics_settings",
		},
	},
	{
		ID:             "metrics_history",
		Label:          "Historical Metrics (Optional)",
		Description:    "Node CPU/RAM/load history, interface traffic buckets, WAN status snapshots, and external latency series.",
		DefaultInclude: false,
		Tables: []string{
			"node_health_metrics",
			"interface_traffic_metrics",
			"wan_status_snapshots",
			"wan_latency_metrics",
			"device_traffic_metrics",
			"traffic_flow_metrics",
		},
	},
	{
		ID:             "alert_history",
		Label:          "Alert & Drift History (Optional)",
		Description:    "Fired alert events, webhook delivery receipts, and environment drift change log.",
		DefaultInclude: false,
		Tables: []string{
			"alert_events",
			"alert_deliveries",
			"environment_changes",
		},
	},
}

// EncryptedColumns lists columns decrypted on export and re-encrypted on import with the destination host's master key.
var EncryptedColumns = map[string][]string{
	"nodes":                {"password_enc", "ssh_key_enc"},
	"auth_settings":        {"oidc_client_secret_enc", "github_client_secret_enc"},
	"reverse_proxy_config": {"acme_dns_env_enc", "custom_cert_pem_enc", "custom_key_pem_enc", "ddns_config_enc"},
	"syslog_sources":       {"password_enc", "ssh_key_enc"},
	"alert_channels":       {"config_encrypted"},
}

// KDFParams stores Argon2id parameters when a backup is protected with a passphrase.
type KDFParams struct {
	Algorithm string `json:"algorithm"`
	SaltB64   string `json:"salt_b64"`
	Time      uint32 `json:"time"`
	MemoryKiB uint32 `json:"memory_kib"`
	Threads   uint8  `json:"threads"`
}

// ArchiveEnvelope is the serialized .wrtpulse-backup.enc file format.
type ArchiveEnvelope struct {
	FormatVersion        int        `json:"format_version"`
	SchemaVersion        int        `json:"schema_version"`
	CreatedAt            string     `json:"created_at"`
	KeyMode              string     `json:"key_mode"` // passphrase | master_key
	KDF                  *KDFParams `json:"kdf,omitempty"`
	SourceKeyFingerprint string     `json:"source_key_fingerprint"`
	Redacted             bool       `json:"redacted"`
	Categories           []string   `json:"categories"`
	PayloadSHA256        string     `json:"payload_sha256"`
	CiphertextB64        string     `json:"ciphertext_b64"`
}

// ArchivePayload is the gzipped, AES-256-GCM encrypted inner JSON document.
type ArchivePayload struct {
	FormatVersion int                         `json:"format_version"`
	SchemaVersion int                         `json:"schema_version"`
	CreatedAt     string                      `json:"created_at"`
	Redacted      bool                        `json:"redacted"`
	Categories    []string                    `json:"categories"`
	Tables        map[string][]map[string]any `json:"tables"`
}

// ExportOptions controls what is included in an exported backup archive and how it is protected.
type ExportOptions struct {
	Categories    []string `json:"categories"`
	KeyMode       string   `json:"key_mode"` // passphrase (default) | master_key
	Passphrase    string   `json:"passphrase"`
	RedactSecrets bool     `json:"redact_secrets"`
}

// CategoryPreview summarizes a single category inside an inspected backup archive.
type CategoryPreview struct {
	ID          string         `json:"id"`
	Label       string         `json:"label"`
	Description string         `json:"description"`
	Included    bool           `json:"included"`
	TotalRows   int            `json:"total_rows"`
	TableCounts map[string]int `json:"table_counts"`
}

// DetectedRestoreSettings summarizes key host/deployment settings already present in a backup
// so the interactive installer can automatically skip questions already answered by the archive.
type DetectedRestoreSettings struct {
	HasAuthSettings       bool   `json:"has_auth_settings"`
	AuthConfigured        bool   `json:"auth_configured"`
	TrustedProxies        string `json:"trusted_proxies,omitempty"`
	HasSyslogSettings     bool   `json:"has_syslog_settings"`
	SyslogListenerEnabled bool   `json:"syslog_listener_enabled"`
	SyslogListenerPort    int    `json:"syslog_listener_port,omitempty"`
	NodeCount             int    `json:"node_count"`
}

// InspectResult is returned by InspectArchive without modifying the database.
type InspectResult struct {
	FormatVersion        int                     `json:"format_version"`
	SchemaVersion        int                     `json:"schema_version"`
	CurrentSchemaVersion int                     `json:"current_schema_version"`
	Compatible           bool                    `json:"compatible"`
	CreatedAt            string                  `json:"created_at"`
	KeyMode              string                  `json:"key_mode"`
	SourceKeyFingerprint string                  `json:"source_key_fingerprint"`
	SameMasterKey        bool                    `json:"same_master_key"`
	Redacted             bool                    `json:"redacted"`
	Categories           []CategoryPreview       `json:"categories"`
	Warnings             []string                `json:"warnings"`
	DetectedSettings     DetectedRestoreSettings `json:"detected_settings"`
}

// RestoreOptions controls how an uploaded archive is decrypted and applied.
type RestoreOptions struct {
	Passphrase      string
	SourceMasterKey string
	Categories      []string // empty => restore all categories present in archive
	SafetyBackupDir string
}

// RestoreResult reports the outcome of an atomic restore operation.
type RestoreResult struct {
	RestoredCategories []string       `json:"restored_categories"`
	TableCounts        map[string]int `json:"table_counts"`
	TotalRows          int            `json:"total_rows"`
	SafetySnapshotPath string         `json:"safety_snapshot_path,omitempty"`
	Redacted           bool           `json:"redacted"`
	AuthConfigured     bool           `json:"auth_configured"`
}

// DefaultCategoryIDs returns the IDs of categories included by default in portable backups.
func DefaultCategoryIDs() []string {
	var out []string
	for _, c := range AllCategories {
		if c.DefaultInclude {
			out = append(out, c.ID)
		}
	}
	return out
}

func resolveCategories(requested []string) ([]Category, error) {
	if len(requested) == 0 {
		requested = DefaultCategoryIDs()
	}
	reqSet := make(map[string]bool, len(requested))
	for _, id := range requested {
		trimmed := strings.TrimSpace(id)
		if trimmed != "" {
			reqSet[trimmed] = true
		}
	}
	var selected []Category
	for _, cat := range AllCategories {
		if reqSet[cat.ID] {
			selected = append(selected, cat)
			delete(reqSet, cat.ID)
		}
	}
	if len(reqSet) > 0 {
		var unknown []string
		for k := range reqSet {
			unknown = append(unknown, k)
		}
		return nil, fmt.Errorf("unknown backup categories: %s", strings.Join(unknown, ", "))
	}
	if len(selected) == 0 {
		return nil, errors.New("at least one backup category must be selected")
	}
	return selected, nil
}

// ExportArchive dumps the selected categories from st, compresses, and seals them into an
// authenticated .wrtpulse-backup.enc envelope.
func ExportArchive(ctx context.Context, st *store.Store, opts ExportOptions) ([]byte, error) {
	if st == nil || st.Cipher() == nil {
		return nil, errors.New("store and cipher are required")
	}

	selectedCats, err := resolveCategories(opts.Categories)
	if err != nil {
		return nil, err
	}

	keyMode := strings.TrimSpace(opts.KeyMode)
	if keyMode == "" {
		keyMode = KeyModePassphrase
	}
	if keyMode != KeyModePassphrase && keyMode != KeyModeMasterKey {
		return nil, fmt.Errorf("unsupported key_mode %q (expected passphrase or master_key)", keyMode)
	}

	var encKey []byte
	var kdf *KDFParams
	if keyMode == KeyModePassphrase {
		if len(opts.Passphrase) < 8 {
			return nil, errors.New("backup passphrase must be at least 8 characters")
		}
		salt := make([]byte, argonSaltLen)
		if _, err := io.ReadFull(rand.Reader, salt); err != nil {
			return nil, fmt.Errorf("generate kdf salt: %w", err)
		}
		encKey = argon2.IDKey([]byte(opts.Passphrase), salt, argonTime, argonMemoryKiB, argonThreads, argonKeyLen)
		kdf = &KDFParams{
			Algorithm: "argon2id",
			SaltB64:   base64.StdEncoding.EncodeToString(salt),
			Time:      argonTime,
			MemoryKiB: argonMemoryKiB,
			Threads:   argonThreads,
		}
	} else {
		encKey = st.Cipher().ExportRawKey()
	}

	var tables []string
	var catIDs []string
	for _, cat := range selectedCats {
		catIDs = append(catIDs, cat.ID)
		tables = append(tables, cat.Tables...)
	}

	schemaVer, err := st.SchemaVersion(ctx)
	if err != nil {
		return nil, err
	}

	dumped, err := st.DumpTables(ctx, tables, EncryptedColumns, opts.RedactSecrets)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC().Format(time.RFC3339)
	payload := ArchivePayload{
		FormatVersion: FormatVersion,
		SchemaVersion: schemaVer,
		CreatedAt:     now,
		Redacted:      opts.RedactSecrets,
		Categories:    catIDs,
		Tables:        dumped,
	}

	rawJSON, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal backup payload: %w", err)
	}

	var gzBuf bytes.Buffer
	gzw := gzip.NewWriter(&gzBuf)
	if _, err := gzw.Write(rawJSON); err != nil {
		_ = gzw.Close()
		return nil, fmt.Errorf("compress backup payload: %w", err)
	}
	if err := gzw.Close(); err != nil {
		return nil, fmt.Errorf("finalize gzip backup payload: %w", err)
	}
	compressed := gzBuf.Bytes()
	sum := sha256.Sum256(compressed)

	sealed, err := crypto.EncryptWithRawKey(encKey, compressed)
	if err != nil {
		return nil, fmt.Errorf("encrypt backup archive: %w", err)
	}

	env := ArchiveEnvelope{
		FormatVersion:        FormatVersion,
		SchemaVersion:        schemaVer,
		CreatedAt:            now,
		KeyMode:              keyMode,
		KDF:                  kdf,
		SourceKeyFingerprint: st.Cipher().Metadata().Fingerprint,
		Redacted:             opts.RedactSecrets,
		Categories:           catIDs,
		PayloadSHA256:        hex.EncodeToString(sum[:]),
		CiphertextB64:        base64.StdEncoding.EncodeToString(sealed),
	}

	out, err := json.MarshalIndent(env, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal archive envelope: %w", err)
	}
	return append(out, '\n'), nil
}

func openArchive(st *store.Store, archiveBytes []byte, passphrase, sourceMasterKey string) (ArchiveEnvelope, ArchivePayload, error) {
	if len(archiveBytes) == 0 {
		return ArchiveEnvelope{}, ArchivePayload{}, errors.New("backup archive is empty")
	}
	if len(archiveBytes) > MaxArchiveBytes {
		return ArchiveEnvelope{}, ArchivePayload{}, fmt.Errorf("backup archive exceeds maximum allowed size (%d MiB)", MaxArchiveBytes/(1024*1024))
	}

	var env ArchiveEnvelope
	if err := json.Unmarshal(archiveBytes, &env); err != nil {
		return ArchiveEnvelope{}, ArchivePayload{}, fmt.Errorf("invalid backup archive format: %w", err)
	}
	if env.FormatVersion != FormatVersion {
		return ArchiveEnvelope{}, ArchivePayload{}, fmt.Errorf("unsupported backup format version %d", env.FormatVersion)
	}
	if env.CiphertextB64 == "" {
		return ArchiveEnvelope{}, ArchivePayload{}, errors.New("backup archive missing encrypted payload")
	}

	sealed, err := base64.StdEncoding.DecodeString(env.CiphertextB64)
	if err != nil {
		return ArchiveEnvelope{}, ArchivePayload{}, fmt.Errorf("decode archive ciphertext: %w", err)
	}

	var decKey []byte
	switch env.KeyMode {
	case KeyModePassphrase:
		if passphrase == "" {
			return ArchiveEnvelope{}, ArchivePayload{}, errors.New("this backup is passphrase-protected — please enter the backup passphrase")
		}
		if env.KDF == nil || env.KDF.Algorithm != "argon2id" {
			return ArchiveEnvelope{}, ArchivePayload{}, errors.New("backup archive missing valid argon2id KDF parameters")
		}
		salt, err := base64.StdEncoding.DecodeString(env.KDF.SaltB64)
		if err != nil || len(salt) == 0 {
			return ArchiveEnvelope{}, ArchivePayload{}, errors.New("invalid backup KDF salt")
		}
		// Guard against malicious KDF parameters causing OOM/CPU DoS.
		if env.KDF.MemoryKiB == 0 || env.KDF.MemoryKiB > 512*1024 || env.KDF.Time == 0 || env.KDF.Time > 20 || env.KDF.Threads == 0 || env.KDF.Threads > 16 {
			return ArchiveEnvelope{}, ArchivePayload{}, errors.New("backup KDF parameters out of safe bounds")
		}
		decKey = argon2.IDKey([]byte(passphrase), salt, env.KDF.Time, env.KDF.MemoryKiB, env.KDF.Threads, argonKeyLen)
	case KeyModeMasterKey:
		if strings.TrimSpace(sourceMasterKey) != "" {
			decKey = crypto.DeriveKey(sourceMasterKey)
		} else if strings.TrimSpace(passphrase) != "" {
			// Allow users to paste the source master key into either input field.
			decKey = crypto.DeriveKey(passphrase)
		} else {
			decKey = st.Cipher().ExportRawKey()
		}
	default:
		return ArchiveEnvelope{}, ArchivePayload{}, fmt.Errorf("unsupported backup key_mode %q", env.KeyMode)
	}

	compressed, err := crypto.DecryptWithRawKey(decKey, sealed)
	if err != nil {
		if env.KeyMode == KeyModePassphrase {
			return ArchiveEnvelope{}, ArchivePayload{}, errors.New("failed to decrypt backup — check your backup passphrase or file integrity")
		}
		return ArchiveEnvelope{}, ArchivePayload{}, errors.New("failed to decrypt backup — this backup was encrypted with a different master key; provide the source host's master key")
	}

	if env.PayloadSHA256 != "" {
		sum := sha256.Sum256(compressed)
		if hex.EncodeToString(sum[:]) != env.PayloadSHA256 {
			return ArchiveEnvelope{}, ArchivePayload{}, errors.New("backup archive integrity check failed (SHA-256 mismatch)")
		}
	}

	gzr, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return ArchiveEnvelope{}, ArchivePayload{}, fmt.Errorf("open gzip backup payload: %w", err)
	}
	defer func() { _ = gzr.Close() }()

	limited := io.LimitReader(gzr, MaxDecompressed+1)
	rawJSON, err := io.ReadAll(limited)
	if err != nil {
		return ArchiveEnvelope{}, ArchivePayload{}, fmt.Errorf("decompress backup payload: %w", err)
	}
	if len(rawJSON) > MaxDecompressed {
		return ArchiveEnvelope{}, ArchivePayload{}, errors.New("decompressed backup payload exceeds maximum allowed size")
	}

	var payload ArchivePayload
	if err := json.Unmarshal(rawJSON, &payload); err != nil {
		return ArchiveEnvelope{}, ArchivePayload{}, fmt.Errorf("parse backup payload JSON: %w", err)
	}
	return env, payload, nil
}

// InspectArchive decrypts and validates an uploaded backup archive in memory without touching SQLite.
func InspectArchive(ctx context.Context, st *store.Store, archiveBytes []byte, passphrase, sourceMasterKey string) (InspectResult, error) {
	env, payload, err := openArchive(st, archiveBytes, passphrase, sourceMasterKey)
	if err != nil {
		return InspectResult{}, err
	}
	curSchema, err := st.SchemaVersion(ctx)
	if err != nil {
		return InspectResult{}, err
	}

	includedSet := make(map[string]bool, len(payload.Categories))
	for _, id := range payload.Categories {
		includedSet[id] = true
	}

	previews := make([]CategoryPreview, 0, len(AllCategories))
	for _, cat := range AllCategories {
		tableCounts := make(map[string]int, len(cat.Tables))
		total := 0
		for _, t := range cat.Tables {
			cnt := len(payload.Tables[t])
			tableCounts[t] = cnt
			total += cnt
		}
		previews = append(previews, CategoryPreview{
			ID:          cat.ID,
			Label:       cat.Label,
			Description: cat.Description,
			Included:    includedSet[cat.ID],
			TotalRows:   total,
			TableCounts: tableCounts,
		})
	}

	compatible := env.SchemaVersion <= curSchema
	var warnings []string
	if !compatible {
		warnings = append(warnings, fmt.Sprintf("Backup was created on a newer schema version (v%d > current v%d). Upgrade wrtpulse before restoring.", env.SchemaVersion, curSchema))
	}
	if env.Redacted || payload.Redacted {
		warnings = append(warnings, "Secrets were redacted during export. Node SSH/ubus passwords, syslog credentials, OAuth client secrets, and alert webhook tokens will need to be re-entered after restore.")
	}
	sameKey := st.Cipher().Metadata().Fingerprint == env.SourceKeyFingerprint
	if !sameKey && !env.Redacted {
		warnings = append(warnings, "Backup was created with a different master key — all credentials and secrets will be automatically re-encrypted under this host's active master key during restore.")
	}

	detected := extractDetectedSettings(payload.Tables)

	return InspectResult{
		FormatVersion:        env.FormatVersion,
		SchemaVersion:        env.SchemaVersion,
		CurrentSchemaVersion: curSchema,
		Compatible:           compatible,
		CreatedAt:            env.CreatedAt,
		KeyMode:              env.KeyMode,
		SourceKeyFingerprint: env.SourceKeyFingerprint,
		SameMasterKey:        sameKey,
		Redacted:             env.Redacted || payload.Redacted,
		Categories:           previews,
		Warnings:             warnings,
		DetectedSettings:     detected,
	}, nil
}

func extractDetectedSettings(tables map[string][]map[string]any) DetectedRestoreSettings {
	var d DetectedRestoreSettings
	d.NodeCount = len(tables["nodes"])

	if rows := tables["auth_settings"]; len(rows) > 0 {
		d.HasAuthSettings = true
		row := rows[0]
		if v, ok := row["auth_configured"]; ok {
			d.AuthConfigured = toBool(v)
		}
		if v, ok := row["trusted_proxies"].(string); ok {
			d.TrustedProxies = strings.TrimSpace(v)
		}
	}
	if rows := tables["syslog_settings"]; len(rows) > 0 {
		d.HasSyslogSettings = true
		row := rows[0]
		if v, ok := row["listener_enabled"]; ok {
			d.SyslogListenerEnabled = toBool(v)
		}
		if v, ok := row["listener_port"]; ok {
			d.SyslogListenerPort = toInt(v)
		}
	}
	return d
}

func toBool(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case float64:
		return x != 0
	case int64:
		return x != 0
	case int:
		return x != 0
	default:
		return false
	}
}

func toInt(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case int64:
		return int(x)
	case int:
		return x
	default:
		return 0
	}
}

// RestoreArchive decrypts, validates, takes an automatic pre-restore safety snapshot, and atomically
// restores the selected categories into st, re-encrypting all secrets with st's active master key.
func RestoreArchive(ctx context.Context, st *store.Store, archiveBytes []byte, opts RestoreOptions) (RestoreResult, error) {
	env, payload, err := openArchive(st, archiveBytes, opts.Passphrase, opts.SourceMasterKey)
	if err != nil {
		return RestoreResult{}, err
	}
	curSchema, err := st.SchemaVersion(ctx)
	if err != nil {
		return RestoreResult{}, err
	}
	if env.SchemaVersion > curSchema {
		return RestoreResult{}, fmt.Errorf("backup schema version v%d is newer than this wrtpulse instance (v%d) — upgrade wrtpulse first", env.SchemaVersion, curSchema)
	}

	// Determine which categories to restore (default: all categories present in the archive).
	requested := opts.Categories
	if len(requested) == 0 {
		requested = payload.Categories
	}
	selectedCats, err := resolveCategories(requested)
	if err != nil {
		return RestoreResult{}, err
	}

	archiveCatSet := make(map[string]bool, len(payload.Categories))
	for _, id := range payload.Categories {
		archiveCatSet[id] = true
	}

	var tablesToRestore []string
	var restoredCatIDs []string
	for _, cat := range selectedCats {
		if !archiveCatSet[cat.ID] {
			continue
		}
		restoredCatIDs = append(restoredCatIDs, cat.ID)
		tablesToRestore = append(tablesToRestore, cat.Tables...)
	}
	if len(tablesToRestore) == 0 {
		return RestoreResult{}, errors.New("none of the selected categories are present in this backup archive")
	}

	// Create automatic pre-restore safety snapshot before modifying SQLite.
	var safetyPath string
	if strings.TrimSpace(opts.SafetyBackupDir) != "" {
		safetyPath, err = st.CreatePreRestoreSafetySnapshot(ctx, opts.SafetyBackupDir)
		if err != nil {
			return RestoreResult{}, fmt.Errorf("create pre-restore safety snapshot: %w", err)
		}
	}

	tableCounts, err := st.RestoreTables(ctx, payload.Tables, tablesToRestore, EncryptedColumns)
	if err != nil {
		return RestoreResult{}, err
	}

	totalRows := 0
	for _, cnt := range tableCounts {
		totalRows += cnt
	}

	authCfg, _ := st.GetAuthSettings(ctx)

	return RestoreResult{
		RestoredCategories: restoredCatIDs,
		TableCounts:        tableCounts,
		TotalRows:          totalRows,
		SafetySnapshotPath: safetyPath,
		Redacted:           env.Redacted || payload.Redacted,
		AuthConfigured:     authCfg.AuthConfigured,
	}, nil
}
