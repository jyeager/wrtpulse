package backup

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/jyeager/wrtpulse/internal/crypto"
	"github.com/jyeager/wrtpulse/internal/store"
)

func openTestStore(t *testing.T, keySeed string) *store.Store {
	t.Helper()
	dir := t.TempDir()
	c, err := crypto.LoadMasterKey(dir, keySeed, "")
	if err != nil {
		t.Fatalf("LoadMasterKey: %v", err)
	}
	st, err := store.Open(context.Background(), filepath.Join(dir, "wrtpulse.db"), c)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func seedSampleEnvironment(t *testing.T, st *store.Store) (nodeID string, topoDevID string, chanID string) {
	t.Helper()
	ctx := context.Background()

	pass := "router-super-secret-pass"
	node, err := st.CreateNode(ctx, store.NodeInput{
		DisplayName: "gw-router",
		Host:        "192.0.2.1",
		Port:        22,
		Transport:   "ssh",
		Username:    "root",
		AuthMethod:  "password",
		Password:    &pass,
	})
	if err != nil {
		t.Fatalf("CreateNode: %v", err)
	}

	topoDev, err := st.CreateTopologyDevice(ctx, store.TopologyDeviceInput{
		Name:       "Office MoCA Adapter",
		DeviceType: "moca",
		Category:   "infrastructure",
		Location:   "Office",
	})
	if err != nil {
		t.Fatalf("CreateTopologyDevice: %v", err)
	}

	if _, err := st.CreateTopologyLink(ctx, store.TopologyLinkInput{
		SourceKind: "node",
		SourceID:   node.ID,
		TargetKind: "topology_device",
		TargetID:   topoDev.ID,
		Medium:     "wired",
	}); err != nil {
		t.Fatalf("CreateTopologyLink: %v", err)
	}

	ch, err := st.CreateAlertChannel(ctx, store.AlertChannel{
		Name:        "Ops Discord",
		Provider:    "discord",
		MinSeverity: "warning",
		Enabled:     true,
		Config: store.AlertChannelConfig{
			WebhookURL: "https://discord.example/api/webhooks/123456/secret-token",
		},
	})
	if err != nil {
		t.Fatalf("CreateAlertChannel: %v", err)
	}

	return node.ID, topoDev.ID, ch.ID
}

func TestExportAndCrossKeyRestoreRoundTrip(t *testing.T) {
	ctx := context.Background()
	srcStore := openTestStore(t, "source-host-master-key-alpha")
	nodeID, topoDevID, chanID := seedSampleEnvironment(t, srcStore)

	// Export passphrase-protected archive from source host.
	archive, err := ExportArchive(ctx, srcStore, ExportOptions{
		KeyMode:    KeyModePassphrase,
		Passphrase: "migration-passphrase-2026",
	})
	if err != nil {
		t.Fatalf("ExportArchive: %v", err)
	}

	// Spin up a brand-new destination host with a DIFFERENT master key.
	dstStore := openTestStore(t, "destination-host-master-key-beta")

	// Wrong passphrase must fail cleanly.
	if _, err := InspectArchive(ctx, dstStore, archive, "wrong-passphrase", ""); err == nil {
		t.Fatal("expected InspectArchive to fail with wrong passphrase")
	}

	// Tampered archive must fail cleanly.
	tampered := append([]byte(nil), archive...)
	tampered[len(tampered)-20] ^= 0xFF
	if _, err := InspectArchive(ctx, dstStore, tampered, "migration-passphrase-2026", ""); err == nil {
		t.Fatal("expected InspectArchive to fail on tampered archive")
	}

	// Valid dry-run inspect on destination host.
	preview, err := InspectArchive(ctx, dstStore, archive, "migration-passphrase-2026", "")
	if err != nil {
		t.Fatalf("InspectArchive: %v", err)
	}
	if !preview.Compatible {
		t.Fatalf("expected compatible preview, got %+v", preview)
	}
	if preview.SameMasterKey {
		t.Fatal("expected SameMasterKey=false between distinct host keys")
	}

	// Restore onto destination host with automatic pre-restore safety snapshot.
	safetyDir := filepath.Join(t.TempDir(), "backups")
	res, err := RestoreArchive(ctx, dstStore, archive, RestoreOptions{
		Passphrase:      "migration-passphrase-2026",
		SafetyBackupDir: safetyDir,
	})
	if err != nil {
		t.Fatalf("RestoreArchive: %v", err)
	}
	if res.SafetySnapshotPath == "" {
		t.Fatal("expected SafetySnapshotPath to be populated")
	}
	if _, err := os.Stat(res.SafetySnapshotPath); err != nil {
		t.Fatalf("expected safety snapshot file to exist: %v", err)
	}

	// Verify node & re-encrypted password decrypt cleanly on the destination host.
	creds, err := dstStore.GetNodeCredentials(ctx, nodeID)
	if err != nil {
		t.Fatalf("GetNodeCredentials on dstStore: %v", err)
	}
	if creds.Password != "router-super-secret-pass" {
		t.Fatalf("decrypted node password = %q, want %q", creds.Password, "router-super-secret-pass")
	}

	// Verify topology device & link survived intact.
	env, err := dstStore.LoadEnvironment(ctx)
	if err != nil {
		t.Fatalf("LoadEnvironment on dstStore: %v", err)
	}
	if len(env.TopologyDevices) != 1 || env.TopologyDevices[0].ID != topoDevID {
		t.Fatalf("expected restored topology device %s, got %+v", topoDevID, env.TopologyDevices)
	}
	if len(env.TopologyLinks) != 1 {
		t.Fatalf("expected 1 restored topology link, got %d", len(env.TopologyLinks))
	}

	// Verify alert channel webhook URL re-encrypted and decrypts cleanly on destination host.
	ch, err := dstStore.GetAlertChannel(ctx, chanID, true)
	if err != nil {
		t.Fatalf("GetAlertChannel on dstStore: %v", err)
	}
	if ch.Config.WebhookURL != "https://discord.example/api/webhooks/123456/secret-token" {
		t.Fatalf("restored webhook URL = %q", ch.Config.WebhookURL)
	}
}

func TestRedactedExportStripsSecrets(t *testing.T) {
	ctx := context.Background()
	srcStore := openTestStore(t, "redact-source-key")
	nodeID, _, _ := seedSampleEnvironment(t, srcStore)

	archive, err := ExportArchive(ctx, srcStore, ExportOptions{
		KeyMode:       KeyModeMasterKey,
		RedactSecrets: true,
	})
	if err != nil {
		t.Fatalf("ExportArchive(redacted): %v", err)
	}

	dstStore := openTestStore(t, "redact-dest-key")
	srcKeyB64 := srcStore.Cipher().ExportKeyBase64()

	preview, err := InspectArchive(ctx, dstStore, archive, "", srcKeyB64)
	if err != nil {
		t.Fatalf("InspectArchive(master_key): %v", err)
	}
	if !preview.Redacted {
		t.Fatal("expected preview.Redacted=true")
	}

	if _, err := RestoreArchive(ctx, dstStore, archive, RestoreOptions{
		SourceMasterKey: srcKeyB64,
	}); err != nil {
		t.Fatalf("RestoreArchive(redacted): %v", err)
	}

	creds, err := dstStore.GetNodeCredentials(ctx, nodeID)
	if err != nil {
		t.Fatalf("GetNodeCredentials: %v", err)
	}
	if creds.Password != "" {
		t.Fatalf("expected redacted node password to be empty, got %q", creds.Password)
	}
}
