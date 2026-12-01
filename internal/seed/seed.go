package seed

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/jyeager/wrtpulse/internal/store"
)

// SeedFile represents the optional YAML seed configuration stored in /data/nodes.yaml.
type SeedFile struct {
	Nodes []SeedNode `yaml:"nodes"`
}

// SeedNode defines a single OpenWRT router/AP entry in the seed YAML.
type SeedNode struct {
	DisplayName   string   `yaml:"display_name"`
	Host          string   `yaml:"host"`
	Transport     string   `yaml:"transport"`
	Port          int      `yaml:"port"`
	UseTLS        bool     `yaml:"use_tls"`
	TLSSkipVerify bool     `yaml:"tls_skip_verify"`
	Username      string   `yaml:"username"`
	AuthMethod    string   `yaml:"auth_method"`
	Password      string   `yaml:"password"`
	SSHKey        string   `yaml:"ssh_key"`
	SSHKeyFile    string   `yaml:"ssh_key_file"`
	RoleOverride  string   `yaml:"role_override"`
	Tags          []string `yaml:"tags"`
	Notes         string   `yaml:"notes"`
}

// Result summarizes how many seeded nodes were imported vs. skipped as already present.
type Result struct {
	Imported int
	Skipped  int
}

var envVarPattern = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// ApplyFile loads an optional seed YAML file (if it exists) and idempotently
// imports any nodes not already present in the store (keyed by host).
// Existing nodes and manual UI edits are never overwritten.
func ApplyFile(ctx context.Context, path string, s *store.Store, getenv func(string) string) (Result, error) {
	if strings.TrimSpace(path) == "" {
		return Result{}, nil
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Result{}, nil
	}
	if err != nil {
		return Result{}, fmt.Errorf("read seed file %q: %w", path, err)
	}
	if getenv == nil {
		getenv = os.Getenv
	}
	expanded := expandEnvVars(string(raw), getenv)

	var sf SeedFile
	if err := yaml.Unmarshal([]byte(expanded), &sf); err != nil {
		return Result{}, fmt.Errorf("parse seed YAML %q: %w", path, err)
	}

	var res Result
	for i, sn := range sf.Nodes {
		host := strings.TrimSpace(sn.Host)
		if host == "" {
			return res, fmt.Errorf("seed node #%d missing required host", i+1)
		}
		if _, err := s.GetNodeByHost(ctx, host); err == nil {
			res.Skipped++
			continue
		} else if !errors.Is(err, store.ErrNotFound) {
			return res, fmt.Errorf("lookup seed node %q: %w", host, err)
		}

		sshKey := sn.SSHKey
		if sshKey == "" && strings.TrimSpace(sn.SSHKeyFile) != "" {
			keyBytes, err := os.ReadFile(strings.TrimSpace(sn.SSHKeyFile))
			if err != nil {
				return res, fmt.Errorf("read ssh_key_file for %q: %w", host, err)
			}
			sshKey = string(keyBytes)
		}

		var passPtr, keyPtr *string
		if sn.Password != "" {
			p := sn.Password
			passPtr = &p
		}
		if sshKey != "" {
			k := sshKey
			keyPtr = &k
		}

		_, err := s.CreateNode(ctx, store.NodeInput{
			DisplayName:   sn.DisplayName,
			Host:          host,
			Transport:     store.TransportType(strings.TrimSpace(sn.Transport)),
			Port:          sn.Port,
			UseTLS:        sn.UseTLS,
			TLSSkipVerify: sn.TLSSkipVerify,
			Username:      sn.Username,
			AuthMethod:    sn.AuthMethod,
			Password:      passPtr,
			SSHKey:        keyPtr,
			RoleOverride:  sn.RoleOverride,
			Tags:          sn.Tags,
			Notes:         sn.Notes,
			Source:        "seed",
		})
		if err != nil {
			return res, fmt.Errorf("import seed node %q: %w", host, err)
		}
		res.Imported++
	}
	return res, nil
}

func expandEnvVars(input string, getenv func(string) string) string {
	return envVarPattern.ReplaceAllStringFunc(input, func(match string) string {
		sub := envVarPattern.FindStringSubmatch(match)
		if len(sub) != 2 {
			return match
		}
		return getenv(sub[1])
	})
}
