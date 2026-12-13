package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// SchemaVersion returns the highest applied SQLite schema migration version.
func (s *Store) SchemaVersion(ctx context.Context) (int, error) {
	var v sql.NullInt64
	if err := s.db.QueryRowContext(ctx, `SELECT MAX(version) FROM schema_migrations`).Scan(&v); err != nil {
		return 0, fmt.Errorf("query schema version: %w", err)
	}
	if !v.Valid {
		return 0, nil
	}
	return int(v.Int64), nil
}

// SnapshotToFile creates a consistent hot SQLite backup at destPath using VACUUM INTO.
func (s *Store) SnapshotToFile(ctx context.Context, destPath string) error {
	if err := os.MkdirAll(filepath.Dir(destPath), 0o700); err != nil {
		return fmt.Errorf("create snapshot dir: %w", err)
	}
	_ = os.Remove(destPath)
	// SQLite VACUUM INTO requires a string literal or bound parameter.
	if _, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, destPath); err != nil {
		return fmt.Errorf("sqlite vacuum into %q: %w", destPath, err)
	}
	_ = os.Chmod(destPath, 0o600)
	return nil
}

// CreatePreRestoreSafetySnapshot writes a timestamped safety copy of SQLite into backupDir
// and prunes older pre-restore snapshots, keeping the 3 most recent.
func (s *Store) CreatePreRestoreSafetySnapshot(ctx context.Context, backupDir string) (string, error) {
	if strings.TrimSpace(backupDir) == "" {
		return "", nil
	}
	name := fmt.Sprintf("pre-restore-%s.db", time.Now().UTC().Format("20060102-150405"))
	dest := filepath.Join(backupDir, name)
	if err := s.SnapshotToFile(ctx, dest); err != nil {
		return "", err
	}
	// Prune older pre-restore snapshots, keeping latest 3.
	entries, err := os.ReadDir(backupDir)
	if err == nil {
		var snaps []string
		for _, e := range entries {
			if !e.IsDir() && strings.HasPrefix(e.Name(), "pre-restore-") && strings.HasSuffix(e.Name(), ".db") {
				snaps = append(snaps, e.Name())
			}
		}
		sort.Strings(snaps)
		for len(snaps) > 3 {
			_ = os.Remove(filepath.Join(backupDir, snaps[0]))
			snaps = snaps[1:]
		}
	}
	return dest, nil
}

// DumpTables exports all rows from the specified SQLite tables as generic JSON-friendly maps.
// Columns listed in encryptedCols[table] are decrypted (or stripped to "" when redactSecrets is true).
func (s *Store) DumpTables(
	ctx context.Context,
	tables []string,
	encryptedCols map[string][]string,
	redactSecrets bool,
) (map[string][]map[string]any, error) {
	out := make(map[string][]map[string]any, len(tables))

	for _, table := range tables {
		if !isSafeSQLIdentifier(table) {
			return nil, fmt.Errorf("invalid table name %q", table)
		}
		encSet := make(map[string]bool)
		for _, col := range encryptedCols[table] {
			encSet[col] = true
		}

		rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`SELECT * FROM "%s"`, table))
		if err != nil {
			return nil, fmt.Errorf("dump table %s: %w", table, err)
		}
		cols, err := rows.Columns()
		if err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("columns for %s: %w", table, err)
		}

		tableRows := make([]map[string]any, 0)
		for rows.Next() {
			rawVals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range rawVals {
				ptrs[i] = &rawVals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("scan row in %s: %w", table, err)
			}
			rowMap := make(map[string]any, len(cols))
			for i, col := range cols {
				v := rawVals[i]
				if b, ok := v.([]byte); ok {
					v = string(b)
				}
				if encSet[col] {
					strVal, _ := v.(string)
					if strVal != "" {
						if redactSecrets {
							v = ""
						} else {
							dec, decErr := s.cipher.Decrypt(strVal)
							if decErr != nil {
								_ = rows.Close()
								return nil, fmt.Errorf("decrypt %s.%s: %w", table, col, decErr)
							}
							v = dec
						}
					}
				}
				rowMap[col] = v
			}
			tableRows = append(tableRows, rowMap)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("iterate %s: %w", table, err)
		}
		_ = rows.Close()
		out[table] = tableRows
	}
	return out, nil
}

// RestoreTables atomically replaces the specified tables in topological order inside a single SQLite
// transaction, re-encrypting any columns listed in encryptedCols with this store's active cipher.
func (s *Store) RestoreTables(
	ctx context.Context,
	data map[string][]map[string]any,
	tableOrder []string,
	encryptedCols map[string][]string,
) (map[string]int, error) {
	// Validate identifiers first.
	for _, table := range tableOrder {
		if !isSafeSQLIdentifier(table) {
			return nil, fmt.Errorf("invalid table name %q", table)
		}
	}

	// Pin a single connection so PRAGMA foreign_keys = OFF scopes cleanly to this transaction.
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("acquire sqlite conn: %w", err)
	}
	defer func() {
		_, _ = conn.ExecContext(context.Background(), `PRAGMA foreign_keys = ON;`)
		_ = conn.Close()
	}()

	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = OFF;`); err != nil {
		return nil, fmt.Errorf("disable foreign keys: %w", err)
	}
	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE;`); err != nil {
		return nil, fmt.Errorf("begin restore tx: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.Background(), `ROLLBACK;`)
		}
	}()

	// Discover actual columns in destination tables so older backups restore cleanly.
	destCols := make(map[string]map[string]bool, len(tableOrder))
	for _, table := range tableOrder {
		rows, err := conn.QueryContext(ctx, fmt.Sprintf(`PRAGMA table_info("%s")`, table))
		if err != nil {
			return nil, fmt.Errorf("table_info %s: %w", table, err)
		}
		colSet := make(map[string]bool)
		for rows.Next() {
			var cid int
			var name, ctype string
			var notnull, pk int
			var dflt any
			if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("scan table_info %s: %w", table, err)
			}
			colSet[name] = true
		}
		_ = rows.Close()
		destCols[table] = colSet
	}

	// Delete existing rows in reverse topological order.
	for i := len(tableOrder) - 1; i >= 0; i-- {
		table := tableOrder[i]
		if _, err := conn.ExecContext(ctx, fmt.Sprintf(`DELETE FROM "%s"`, table)); err != nil {
			return nil, fmt.Errorf("clear table %s: %w", table, err)
		}
	}

	// Insert rows in forward topological order, re-encrypting secret columns.
	counts := make(map[string]int, len(tableOrder))
	for _, table := range tableOrder {
		rows := data[table]
		if len(rows) == 0 {
			counts[table] = 0
			continue
		}
		encSet := make(map[string]bool)
		for _, col := range encryptedCols[table] {
			encSet[col] = true
		}
		validCols := destCols[table]

		for _, rowMap := range rows {
			cols := make([]string, 0, len(rowMap))
			for k := range rowMap {
				if validCols[k] {
					cols = append(cols, k)
				}
			}
			if len(cols) == 0 {
				continue
			}
			sort.Strings(cols)

			quotedCols := make([]string, len(cols))
			placeholders := make([]string, len(cols))
			args := make([]any, len(cols))
			for idx, col := range cols {
				quotedCols[idx] = `"` + col + `"`
				placeholders[idx] = "?"
				val := rowMap[col]
				// JSON decoding turns integers into float64; preserve exact ints when whole.
				if f, ok := val.(float64); ok && f == float64(int64(f)) {
					val = int64(f)
				}
				if encSet[col] {
					if strVal, ok := val.(string); ok && strVal != "" {
						enc, encErr := s.cipher.Encrypt(strVal)
						if encErr != nil {
							return nil, fmt.Errorf("re-encrypt %s.%s: %w", table, col, encErr)
						}
						val = enc
					}
				}
				args[idx] = val
			}

			query := fmt.Sprintf(
				`INSERT INTO "%s" (%s) VALUES (%s)`,
				table,
				strings.Join(quotedCols, ", "),
				strings.Join(placeholders, ", "),
			)
			if _, err := conn.ExecContext(ctx, query, args...); err != nil {
				return nil, fmt.Errorf("insert into %s: %w", table, err)
			}
			counts[table]++
		}
	}

	// Commit transaction and re-enable foreign keys.
	if _, err := conn.ExecContext(ctx, `COMMIT;`); err != nil {
		return nil, fmt.Errorf("commit restore tx: %w", err)
	}
	committed = true

	s.notifyChanged()
	return counts, nil
}

func isSafeSQLIdentifier(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_') {
			return false
		}
	}
	return true
}
