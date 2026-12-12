package config

import (
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
)

// Config holds runtime settings loaded from environment variables and defaults.
type Config struct {
	ListenAddr     string
	DataDir        string
	DBPath         string
	SeedFile       string
	SecretKey      string
	SecretKeyFile  string
	TrustedProxies []netip.Prefix
	InternalCIDRs  []netip.Prefix
}

// DefaultInternalCIDRs covers loopback and RFC 1918 / ULA private ranges until
// discovered PRD 0001 VLAN subnets and per-VLAN trust overrides refine them.
var DefaultInternalCIDRs = []string{
	"127.0.0.0/8",
	"::1/128",
	"10.0.0.0/8",
	"172.16.0.0/12",
	"192.168.0.0/16",
	"fc00::/7",
}

// Load reads wrtpulse configuration from environment variables with sensible defaults.
func Load() (Config, error) {
	return LoadFromEnv(os.Getenv)
}

// LoadFromEnv loads configuration using the supplied lookup function (test-friendly).
func LoadFromEnv(getenv func(string) string) (Config, error) {
	listenAddr := strings.TrimSpace(getenv("WRTPULSE_LISTEN_ADDR"))
	if listenAddr == "" {
		listenAddr = ":8080"
	}

	dataDir := strings.TrimSpace(getenv("WRTPULSE_DATA_DIR"))
	if dataDir == "" {
		dataDir = "./data"
	}

	dbPath := strings.TrimSpace(getenv("WRTPULSE_DB_PATH"))
	if dbPath == "" {
		dbPath = filepath.Join(dataDir, "wrtpulse.db")
	}

	seedFile := strings.TrimSpace(getenv("WRTPULSE_SEED_FILE"))
	if seedFile == "" {
		seedFile = filepath.Join(dataDir, "nodes.yaml")
	}

	trustedRaw := strings.TrimSpace(getenv("WRTPULSE_TRUSTED_PROXIES"))
	trustedProxies, err := ParsePrefixes(trustedRaw)
	if err != nil {
		return Config{}, fmt.Errorf("parse WRTPULSE_TRUSTED_PROXIES: %w", err)
	}

	internalRaw := strings.TrimSpace(getenv("WRTPULSE_INTERNAL_CIDRS"))
	var internalCIDRs []netip.Prefix
	if internalRaw == "" {
		internalCIDRs, err = ParsePrefixes(strings.Join(DefaultInternalCIDRs, ","))
	} else {
		internalCIDRs, err = ParsePrefixes(internalRaw)
	}
	if err != nil {
		return Config{}, fmt.Errorf("parse WRTPULSE_INTERNAL_CIDRS: %w", err)
	}

	return Config{
		ListenAddr:     listenAddr,
		DataDir:        dataDir,
		DBPath:         dbPath,
		SeedFile:       seedFile,
		SecretKey:      strings.TrimSpace(getenv("WRTPULSE_SECRET_KEY")),
		SecretKeyFile:  strings.TrimSpace(getenv("WRTPULSE_SECRET_KEY_FILE")),
		TrustedProxies: trustedProxies,
		InternalCIDRs:  internalCIDRs,
	}, nil
}

// ParsePrefixes parses a comma-separated list of IP addresses or CIDR blocks.
func ParsePrefixes(raw string) ([]netip.Prefix, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	parts := strings.Split(raw, ",")
	out := make([]netip.Prefix, 0, len(parts))
	for _, part := range parts {
		token := strings.TrimSpace(part)
		if token == "" {
			continue
		}
		if strings.Contains(token, "/") {
			p, err := netip.ParsePrefix(token)
			if err != nil {
				return nil, fmt.Errorf("invalid CIDR %q: %w", token, err)
			}
			out = append(out, p.Masked())
			continue
		}
		addr, err := netip.ParseAddr(token)
		if err != nil {
			return nil, fmt.Errorf("invalid IP %q: %w", token, err)
		}
		addr = addr.Unmap()
		out = append(out, netip.PrefixFrom(addr, addr.BitLen()))
	}
	return out, nil
}
