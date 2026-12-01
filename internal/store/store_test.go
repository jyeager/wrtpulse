package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/jyeager/wrtpulse/internal/crypto"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	dir := t.TempDir()
	c, err := crypto.LoadOrCreateMasterKey(dir, "unit-test-master-key")
	if err != nil {
		t.Fatalf("LoadOrCreateMasterKey: %v", err)
	}
	s, err := Open(context.Background(), filepath.Join(dir, "wrtpulse.db"), c)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestNodeCRUDAndCredentialEncryption(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	pass := "router-secret-123"
	created, err := s.CreateNode(ctx, NodeInput{
		DisplayName:  "Main Gateway",
		Host:         "192.0.2.1",
		Transport:    TransportSSH,
		Username:     "root",
		Password:     &pass,
		RoleOverride: "gateway",
		Tags:         []string{"primary", "wan"},
		Notes:        "Primary OpenWRT router",
	})
	if err != nil {
		t.Fatalf("CreateNode: %v", err)
	}
	if created.Port != 22 {
		t.Errorf("default SSH port = %d, want 22", created.Port)
	}
	if !created.HasPassword || created.HasSSHKey {
		t.Errorf("HasPassword=%v HasSSHKey=%v, want true/false", created.HasPassword, created.HasSSHKey)
	}

	// Verify duplicate host returns ErrConflict.
	if _, err := s.CreateNode(ctx, NodeInput{Host: "192.0.2.1"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate CreateNode err = %v, want ErrConflict", err)
	}

	// Verify credentials are encrypted in raw SQLite column and decrypt cleanly.
	var rawPassEnc string
	if err := s.db.QueryRowContext(ctx, `SELECT password_enc FROM nodes WHERE id = ?`, created.ID).Scan(&rawPassEnc); err != nil {
		t.Fatalf("query raw password_enc: %v", err)
	}
	if rawPassEnc == pass {
		t.Fatal("password was stored in plaintext in SQLite")
	}
	creds, err := s.GetNodeCredentials(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetNodeCredentials: %v", err)
	}
	if creds.Password != pass {
		t.Errorf("decrypted password = %q, want %q", creds.Password, pass)
	}

	// Update display name without passing password -> existing password preserved.
	updated, err := s.UpdateNode(ctx, created.ID, NodeInput{
		DisplayName: "Main Router Renamed",
		Host:        "192.0.2.1",
		Transport:   TransportSSH,
		Port:        2222,
		Username:    "root",
	})
	if err != nil {
		t.Fatalf("UpdateNode: %v", err)
	}
	if updated.DisplayName != "Main Router Renamed" || updated.Port != 2222 || !updated.HasPassword {
		t.Errorf("unexpected updated node: %+v", updated)
	}

	// Hydrate full environment snapshot.
	env, err := s.LoadEnvironment(ctx)
	if err != nil {
		t.Fatalf("LoadEnvironment: %v", err)
	}
	if len(env.Nodes) != 1 || env.Nodes[0].ID != created.ID {
		t.Fatalf("LoadEnvironment nodes = %+v, want 1 node", env.Nodes)
	}

	// Delete node.
	if err := s.DeleteNode(ctx, created.ID); err != nil {
		t.Fatalf("DeleteNode: %v", err)
	}
	if _, err := s.GetNode(ctx, created.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetNode after delete err = %v, want ErrNotFound", err)
	}
}
