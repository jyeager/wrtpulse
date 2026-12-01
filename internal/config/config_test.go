package config

import (
	"path/filepath"
	"testing"
)

func TestLoadFromEnvDefaults(t *testing.T) {
	cfg, err := LoadFromEnv(func(string) string { return "" })
	if err != nil {
		t.Fatalf("LoadFromEnv returned error: %v", err)
	}
	if cfg.ListenAddr != ":8080" {
		t.Errorf("ListenAddr = %q, want :8080", cfg.ListenAddr)
	}
	if cfg.DataDir != "./data" {
		t.Errorf("DataDir = %q, want ./data", cfg.DataDir)
	}
	if cfg.DBPath != filepath.Join("./data", "wrtpulse.db") {
		t.Errorf("DBPath = %q, want ./data/wrtpulse.db", cfg.DBPath)
	}
	if cfg.SeedFile != filepath.Join("./data", "nodes.yaml") {
		t.Errorf("SeedFile = %q, want ./data/nodes.yaml", cfg.SeedFile)
	}
	if len(cfg.InternalCIDRs) != len(DefaultInternalCIDRs) {
		t.Errorf("InternalCIDRs count = %d, want %d", len(cfg.InternalCIDRs), len(DefaultInternalCIDRs))
	}
}

func TestLoadFromEnvCustom(t *testing.T) {
	env := map[string]string{
		"WRTPULSE_LISTEN_ADDR":     "127.0.0.1:9090",
		"WRTPULSE_DATA_DIR":        "/data",
		"WRTPULSE_TRUSTED_PROXIES": "192.168.1.1, 10.0.0.0/24",
		"WRTPULSE_INTERNAL_CIDRS":  "192.168.10.0/24, ::1",
	}
	cfg, err := LoadFromEnv(func(k string) string { return env[k] })
	if err != nil {
		t.Fatalf("LoadFromEnv returned error: %v", err)
	}
	if cfg.ListenAddr != "127.0.0.1:9090" {
		t.Errorf("ListenAddr = %q, want 127.0.0.1:9090", cfg.ListenAddr)
	}
	if len(cfg.TrustedProxies) != 2 {
		t.Fatalf("TrustedProxies len = %d, want 2", len(cfg.TrustedProxies))
	}
	if len(cfg.InternalCIDRs) != 2 {
		t.Fatalf("InternalCIDRs len = %d, want 2", len(cfg.InternalCIDRs))
	}
}

func TestParsePrefixesInvalid(t *testing.T) {
	if _, err := ParsePrefixes("not-an-ip"); err == nil {
		t.Fatal("expected error for invalid IP")
	}
	if _, err := ParsePrefixes("192.168.1.0/99"); err == nil {
		t.Fatal("expected error for invalid CIDR")
	}
}
