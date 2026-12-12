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
	meta := c.Metadata()
	if meta.Source != "env" || !meta.SeparatedFromDB || len(meta.Fingerprint) != 12 {
		t.Fatalf("unexpected env metadata: %+v", meta)
	}
}

func TestLoadMasterKeyFromDockerSecretFileAndExport(t *testing.T) {
	dir := t.TempDir()
	secretDir := t.TempDir()
	secretFile := filepath.Join(secretDir, "wrtpulse_master_key")

	// Start with an auto-generated key, export it, and write it as a Docker secret file.
	orig, err := LoadMasterKey(dir, "", "")
	if err != nil {
		t.Fatalf("LoadMasterKey(data_keyfile): %v", err)
	}
	if orig.Metadata().Source != "data_keyfile" || orig.Metadata().SeparatedFromDB {
		t.Fatalf("expected data_keyfile metadata, got %+v", orig.Metadata())
	}
	enc, err := orig.Encrypt("router-admin-secret")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}

	exported := orig.ExportKeyBase64()
	if err := os.WriteFile(secretFile, []byte(exported+"\n"), 0o600); err != nil {
		t.Fatalf("write secret file: %v", err)
	}

	// Reload from the Docker secret file and confirm it decrypts data encrypted by orig
	// and reports separated_from_db=true with matching fingerprint.
	fromSecret, err := LoadMasterKey(t.TempDir(), "ignored-env-key", secretFile)
	if err != nil {
		t.Fatalf("LoadMasterKey(docker_secret): %v", err)
	}
	meta := fromSecret.Metadata()
	if meta.Source != "docker_secret" || !meta.SeparatedFromDB || meta.KeyPath != secretFile {
		t.Fatalf("unexpected docker_secret metadata: %+v", meta)
	}
	if meta.Fingerprint != orig.Metadata().Fingerprint {
		t.Fatalf("fingerprint mismatch: got %q, want %q", meta.Fingerprint, orig.Metadata().Fingerprint)
	}
	dec, err := fromSecret.Decrypt(enc)
	if err != nil || dec != "router-admin-secret" {
		t.Fatalf("Decrypt with docker secret key = (%q, %v), want %q", dec, err, "router-admin-secret")
	}

	// Missing explicit WRTPULSE_SECRET_KEY_FILE must return an error instead of silently creating a new key.
	if _, err := LoadMasterKey(t.TempDir(), "", filepath.Join(secretDir, "does-not-exist")); err == nil {
		t.Fatal("expected error when explicit secretKeyFile does not exist")
	}
}
