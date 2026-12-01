package seed

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/jyeager/wrtpulse/internal/crypto"
	"github.com/jyeager/wrtpulse/internal/store"
)

func TestApplyFileIdempotentAndEnvExpansion(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	c, err := crypto.LoadOrCreateMasterKey(dir, "seed-test-key")
	if err != nil {
		t.Fatalf("LoadOrCreateMasterKey: %v", err)
	}
	s, err := store.Open(ctx, filepath.Join(dir, "wrtpulse.db"), c)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = s.Close() }()

	seedPath := filepath.Join(dir, "nodes.yaml")
	yamlContent := `nodes:
  - display_name: Primary Gateway
    host: 192.0.2.1
    transport: ssh
    username: root
    password: "${GW_PASS}"
    role_override: gateway
    tags: [wan, primary]
  - display_name: Office AP
    host: 192.0.2.2
    transport: ubus
    use_tls: true
    tls_skip_verify: true
    username: root
    password: "${AP_PASS}"
`
	if err := os.WriteFile(seedPath, []byte(yamlContent), 0o600); err != nil {
		t.Fatalf("write seed yaml: %v", err)
	}

	env := map[string]string{
		"GW_PASS": "secret-gw",
		"AP_PASS": "secret-ap",
	}
	res1, err := ApplyFile(ctx, seedPath, s, func(k string) string { return env[k] })
	if err != nil {
		t.Fatalf("ApplyFile (first): %v", err)
	}
	if res1.Imported != 2 || res1.Skipped != 0 {
		t.Fatalf("first run = %+v, want imported=2 skipped=0", res1)
	}

	// Simulate a user editing a seeded node in the UI.
	gw, err := s.GetNodeByHost(ctx, "192.0.2.1")
	if err != nil {
		t.Fatalf("GetNodeByHost: %v", err)
	}
	creds, err := s.GetNodeCredentials(ctx, gw.ID)
	if err != nil {
		t.Fatalf("GetNodeCredentials: %v", err)
	}
	if creds.Password != "secret-gw" {
		t.Errorf("expanded password = %q, want secret-gw", creds.Password)
	}
	if _, err := s.UpdateNode(ctx, gw.ID, store.NodeInput{
		DisplayName: "User Customized Gateway",
		Host:        gw.Host,
		Transport:   gw.Transport,
		Port:        gw.Port,
		Username:    gw.Username,
	}); err != nil {
		t.Fatalf("UpdateNode: %v", err)
	}

	// Second startup run must skip existing nodes and preserve UI edits.
	res2, err := ApplyFile(ctx, seedPath, s, func(k string) string { return env[k] })
	if err != nil {
		t.Fatalf("ApplyFile (second): %v", err)
	}
	if res2.Imported != 0 || res2.Skipped != 2 {
		t.Fatalf("second run = %+v, want imported=0 skipped=2", res2)
	}
	gwAfter, err := s.GetNode(ctx, gw.ID)
	if err != nil {
		t.Fatalf("GetNode: %v", err)
	}
	if gwAfter.DisplayName != "User Customized Gateway" {
		t.Errorf("UI edit was overwritten: DisplayName = %q", gwAfter.DisplayName)
	}
}

func TestApplyFileMissingIsNoOp(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	c, _ := crypto.LoadOrCreateMasterKey(dir, "k")
	s, _ := store.Open(ctx, filepath.Join(dir, "wrtpulse.db"), c)
	defer func() { _ = s.Close() }()

	res, err := ApplyFile(ctx, filepath.Join(dir, "does-not-exist.yaml"), s, nil)
	if err != nil {
		t.Fatalf("expected nil error for missing seed file, got %v", err)
	}
	if res.Imported != 0 || res.Skipped != 0 {
		t.Fatalf("expected zero counts, got %+v", res)
	}
}
