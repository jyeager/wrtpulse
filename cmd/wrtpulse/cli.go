package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/jyeager/wrtpulse/internal/backup"
	"github.com/jyeager/wrtpulse/internal/config"
	"github.com/jyeager/wrtpulse/internal/crypto"
	"github.com/jyeager/wrtpulse/internal/store"
	"github.com/jyeager/wrtpulse/internal/version"
)

// runCLI handles non-server subcommands (`version`, `backup ...`).
// Returns (handled, err).
func runCLI(args []string) (bool, error) {
	if len(args) == 0 {
		return false, nil
	}
	switch args[0] {
	case "version", "--version", "-v":
		return true, runVersionCLI(args[1:])
	case "backup":
		return true, runBackupCLI(args[1:])
	default:
		return false, nil
	}
}

func runVersionCLI(args []string) error {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "output build metadata as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	info := version.Info()
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(info)
	}
	fmt.Printf("wrtpulse %s (commit %s, built %s)\n", info.Version, info.Commit, info.BuildTime)
	return nil
}

func runBackupCLI(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: wrtpulse backup <inspect|restore|export|snapshot> [flags]")
	}
	switch args[0] {
	case "inspect":
		return runBackupInspectCLI(args[1:])
	case "restore":
		return runBackupRestoreCLI(args[1:])
	case "export":
		return runBackupExportCLI(args[1:])
	case "snapshot":
		return runBackupSnapshotCLI(args[1:])
	default:
		return fmt.Errorf("unknown backup subcommand %q (expected inspect, restore, export, or snapshot)", args[0])
	}
}

func openStoreForCLI(ctx context.Context) (config.Config, *store.Store, error) {
	cfg, err := config.Load()
	if err != nil {
		return cfg, nil, err
	}
	c, err := crypto.LoadMasterKey(cfg.DataDir, cfg.SecretKey, cfg.SecretKeyFile)
	if err != nil {
		return cfg, nil, err
	}
	st, err := store.Open(ctx, cfg.DBPath, c)
	if err != nil {
		return cfg, nil, err
	}
	return cfg, st, nil
}

func readSecretOption(envName, filePath string) (string, error) {
	if strings.TrimSpace(filePath) != "" {
		raw, err := os.ReadFile(filePath)
		if err != nil {
			return "", fmt.Errorf("read secret file %q: %w", filePath, err)
		}
		return strings.TrimSpace(string(raw)), nil
	}
	if strings.TrimSpace(envName) != "" {
		return strings.TrimSpace(os.Getenv(envName)), nil
	}
	return "", nil
}

func runBackupInspectCLI(args []string) error {
	fs := flag.NewFlagSet("backup inspect", flag.ContinueOnError)
	filePath := fs.String("file", "", "path to .wrtpulse-backup.enc archive")
	passEnv := fs.String("passphrase-env", "", "env var holding backup passphrase")
	passFile := fs.String("passphrase-file", "", "file holding backup passphrase")
	srcKeyEnv := fs.String("source-key-env", "", "env var holding source host master key")
	srcKeyFile := fs.String("source-key-file", "", "file holding source host master key")
	asJSON := fs.Bool("json", false, "output inspection summary as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*filePath) == "" {
		return errors.New("--file is required")
	}
	archiveBytes, err := os.ReadFile(*filePath)
	if err != nil {
		return fmt.Errorf("read archive %q: %w", *filePath, err)
	}
	passphrase, err := readSecretOption(*passEnv, *passFile)
	if err != nil {
		return err
	}
	srcKey, err := readSecretOption(*srcKeyEnv, *srcKeyFile)
	if err != nil {
		return err
	}

	ctx := context.Background()
	_, st, err := openStoreForCLI(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	res, err := backup.InspectArchive(ctx, st, archiveBytes, passphrase, srcKey)
	if err != nil {
		return err
	}
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(res)
	}
	fmt.Printf("Archive schema: v%d (current v%d, compatible=%v)\n", res.SchemaVersion, res.CurrentSchemaVersion, res.Compatible)
	fmt.Printf("Created: %s | Key mode: %s | Redacted: %v\n", res.CreatedAt, res.KeyMode, res.Redacted)
	for _, cat := range res.Categories {
		if cat.Included {
			fmt.Printf("  - %s: %d rows\n", cat.Label, cat.TotalRows)
		}
	}
	for _, w := range res.Warnings {
		fmt.Printf("WARNING: %s\n", w)
	}
	return nil
}

func runBackupRestoreCLI(args []string) error {
	fs := flag.NewFlagSet("backup restore", flag.ContinueOnError)
	filePath := fs.String("file", "", "path to .wrtpulse-backup.enc archive")
	passEnv := fs.String("passphrase-env", "", "env var holding backup passphrase")
	passFile := fs.String("passphrase-file", "", "file holding backup passphrase")
	srcKeyEnv := fs.String("source-key-env", "", "env var holding source host master key")
	srcKeyFile := fs.String("source-key-file", "", "file holding source host master key")
	catsCSV := fs.String("categories", "", "optional comma-separated list of category IDs to restore")
	asJSON := fs.Bool("json", false, "output restore summary as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*filePath) == "" {
		return errors.New("--file is required")
	}
	archiveBytes, err := os.ReadFile(*filePath)
	if err != nil {
		return fmt.Errorf("read archive %q: %w", *filePath, err)
	}
	passphrase, err := readSecretOption(*passEnv, *passFile)
	if err != nil {
		return err
	}
	srcKey, err := readSecretOption(*srcKeyEnv, *srcKeyFile)
	if err != nil {
		return err
	}
	var cats []string
	if strings.TrimSpace(*catsCSV) != "" {
		for _, p := range strings.Split(*catsCSV, ",") {
			if t := strings.TrimSpace(p); t != "" {
				cats = append(cats, t)
			}
		}
	}

	ctx := context.Background()
	cfg, st, err := openStoreForCLI(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	res, err := backup.RestoreArchive(ctx, st, archiveBytes, backup.RestoreOptions{
		Passphrase:      passphrase,
		SourceMasterKey: srcKey,
		Categories:      cats,
		SafetyBackupDir: filepath.Join(cfg.DataDir, "backups"),
	})
	if err != nil {
		return err
	}
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(res)
	}
	fmt.Printf("Restored %d records across %d categories (%s)\n", res.TotalRows, len(res.RestoredCategories), strings.Join(res.RestoredCategories, ", "))
	if res.SafetySnapshotPath != "" {
		fmt.Printf("Safety snapshot: %s\n", res.SafetySnapshotPath)
	}
	return nil
}

func runBackupExportCLI(args []string) error {
	fs := flag.NewFlagSet("backup export", flag.ContinueOnError)
	outPath := fs.String("out", "", "output file path for .wrtpulse-backup.enc")
	passEnv := fs.String("passphrase-env", "", "env var holding backup passphrase")
	passFile := fs.String("passphrase-file", "", "file holding backup passphrase")
	useMasterKey := fs.Bool("master-key", false, "encrypt using the active master encryption key instead of a passphrase")
	catsCSV := fs.String("categories", "", "optional comma-separated list of category IDs")
	redact := fs.Bool("redact", false, "strip secrets from exported archive")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*outPath) == "" {
		return errors.New("--out is required")
	}

	keyMode := backup.KeyModePassphrase
	var passphrase string
	if *useMasterKey {
		keyMode = backup.KeyModeMasterKey
	} else {
		var err error
		passphrase, err = readSecretOption(*passEnv, *passFile)
		if err != nil {
			return err
		}
	}
	var cats []string
	if strings.TrimSpace(*catsCSV) != "" {
		for _, p := range strings.Split(*catsCSV, ",") {
			if t := strings.TrimSpace(p); t != "" {
				cats = append(cats, t)
			}
		}
	}

	ctx := context.Background()
	_, st, err := openStoreForCLI(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	data, err := backup.ExportArchive(ctx, st, backup.ExportOptions{
		Categories:    cats,
		KeyMode:       keyMode,
		Passphrase:    passphrase,
		RedactSecrets: *redact,
	})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(*outPath), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(*outPath, data, 0o600); err != nil {
		return err
	}
	fmt.Printf("Exported backup archive to %s (%d bytes)\n", *outPath, len(data))
	return nil
}

func runBackupSnapshotCLI(args []string) error {
	fs := flag.NewFlagSet("backup snapshot", flag.ContinueOnError)
	outPath := fs.String("out", "", "destination SQLite snapshot file path")
	keep := fs.Int("keep", 0, "optional max number of sibling snapshots with matching prefix to keep")
	prunePrefix := fs.String("prune-prefix", "", "optional filename prefix for --keep pruning (e.g. pre-update-)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*outPath) == "" {
		return errors.New("--out is required")
	}

	ctx := context.Background()
	_, st, err := openStoreForCLI(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	if err := st.SnapshotToFile(ctx, *outPath); err != nil {
		return err
	}
	if *keep > 0 && strings.TrimSpace(*prunePrefix) != "" {
		dir := filepath.Dir(*outPath)
		entries, err := os.ReadDir(dir)
		if err == nil {
			var matches []string
			for _, e := range entries {
				if !e.IsDir() && strings.HasPrefix(e.Name(), *prunePrefix) && strings.HasSuffix(e.Name(), ".db") {
					matches = append(matches, e.Name())
				}
			}
			sort.Strings(matches)
			for len(matches) > *keep {
				_ = os.Remove(filepath.Join(dir, matches[0]))
				matches = matches[1:]
			}
		}
	}
	fmt.Printf("Created SQLite snapshot at %s\n", *outPath)
	return nil
}
