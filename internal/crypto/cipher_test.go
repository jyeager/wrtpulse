package crypto

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadOrCreateMasterKeyAndRoundTrip(t *testing.T) {
	dir := t.TempDir()

	c1, err := LoadOrCreateMasterKey(dir, "")
	if err != nil {
		t.Fatalf("LoadOrCreateMasterKey (create): %v", err)
	}

	keyPath := filepath.Join(dir, ".master.key")
	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatalf("stat master key: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("master key permissions = %o, want 0600", perm)
	}

	secret := "super-secret-router-password"
	enc, err := c1.Encrypt(secret)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if enc == secret || enc == "" {
		t.Fatalf("expected encrypted payload, got %q", enc)
	}

	c2, err := LoadOrCreateMasterKey(dir, "")
	if err != nil {
		t.Fatalf("LoadOrCreateMasterKey (reload): %v", err)
	}
	dec, err := c2.Decrypt(enc)
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if dec != secret {
		t.Errorf("Decrypt = %q, want %q", dec, secret)
	}
}

func TestEnvKeyAndEmptyString(t *testing.T) {
	c, err := LoadOrCreateMasterKey(t.TempDir(), "test-passphrase-for-unit-tests")
	if err != nil {
		t.Fatalf("LoadOrCreateMasterKey(env): %v", err)
	}
	enc, err := c.Encrypt("")
	if err != nil || enc != "" {
		t.Fatalf("expected empty encrypt to return empty string, got (%q, %v)", enc, err)
	}
	dec, err := c.Decrypt("")
	if err != nil || dec != "" {
		t.Fatalf("expected empty decrypt to return empty string, got (%q, %v)", dec, err)
	}
}
