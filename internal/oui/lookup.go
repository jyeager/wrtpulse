package oui

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed baseline_manuf.txt
var baselineManuf []byte

const maxOUIFileBytes = 25 << 20 // 25 MiB safety limit for uploads/downloads

var defaultDownloadURLs = []string{
	"https://www.wireshark.org/download/automated/data/manuf",
	"https://gitlab.com/wireshark/wireshark/-/raw/master/manuf",
}

// Status reports the active offline MAC manufacturer database metadata.
type Status struct {
	Source     string    `json:"source"` // "bundled" or "custom"
	EntryCount int       `json:"entry_count"`
	UpdatedAt  time.Time `json:"updated_at"`
	CustomPath string    `json:"custom_path,omitempty"`
}

type table struct {
	prefix36 map[uint64]string // top 36 bits (MA-S)
	prefix28 map[uint64]string // top 28 bits (MA-M)
	prefix24 map[uint64]string // top 24 bits (MA-L / OUI)
	count    int
}

// Database provides thread-safe, zero-network offline MAC OUI / MA-M / MA-S lookup
// with hot-reload support from <data_dir>/oui/manuf.db.
type Database struct {
	mu         sync.RWMutex
	dataDir    string
	customPath string
	source     string
	updatedAt  time.Time
	tbl        table
}

// Open initializes the offline MAC lookup database, loading <dataDir>/oui/manuf.db
// if present and otherwise falling back to the bundled baseline database.
func Open(dataDir string) (*Database, error) {
	customPath := ""
	if strings.TrimSpace(dataDir) != "" {
		customPath = filepath.Join(dataDir, "oui", "manuf.db")
	}

	db := &Database{
		dataDir:    dataDir,
		customPath: customPath,
	}

	if customPath != "" {
		if f, err := os.Open(customPath); err == nil {
			info, _ := f.Stat()
			tbl, parseErr := parseDatabase(f)
			_ = f.Close()
			if parseErr == nil && tbl.count > 0 {
				db.tbl = tbl
				db.source = "custom"
				if info != nil {
					db.updatedAt = info.ModTime().UTC()
				}
				return db, nil
			}
		}
	}

	tbl, err := parseDatabase(bytes.NewReader(baselineManuf))
	if err != nil {
		return nil, fmt.Errorf("parse bundled baseline manuf db: %w", err)
	}
	db.tbl = tbl
	db.source = "bundled"
	db.updatedAt = time.Now().UTC()
	return db, nil
}

// Status returns metadata about the active offline OUI database.
func (d *Database) Status() Status {
	d.mu.RLock()
	defer d.mu.RUnlock()
	st := Status{
		Source:     d.source,
		EntryCount: d.tbl.count,
		UpdatedAt:  d.updatedAt,
	}
	if d.source == "custom" {
		st.CustomPath = d.customPath
	}
	return st
}

// Lookup resolves a MAC address using longest-prefix matching (36-bit -> 28-bit -> 24-bit)
// and detects locally-administered / randomized unicast MAC addresses.
func (d *Database) Lookup(mac string) (vendor string, isRandomized bool) {
	val, firstOctet, ok := parseMAC48(mac)
	if !ok {
		return "", false
	}
	// Locally-administered unicast bit: bit 1 set, multicast bit 0 clear.
	isRandomized = (firstOctet&0x02) != 0 && (firstOctet&0x01) == 0

	d.mu.RLock()
	defer d.mu.RUnlock()

	if v, ok := d.tbl.prefix36[val>>12]; ok {
		return v, isRandomized
	}
	if v, ok := d.tbl.prefix28[val>>20]; ok {
		return v, isRandomized
	}
	if v, ok := d.tbl.prefix24[val>>24]; ok {
		return v, isRandomized
	}
	return "", isRandomized
}

// Upload validates, persists to <dataDir>/oui/manuf.db, and hot-reloads a user-supplied
// Wireshark manuf file or IEEE OUI/MAM/MAS CSV file.
func (d *Database) Upload(r io.Reader) (Status, error) {
	raw, err := io.ReadAll(io.LimitReader(r, maxOUIFileBytes+1))
	if err != nil {
		return Status{}, fmt.Errorf("read OUI upload: %w", err)
	}
	if len(raw) > maxOUIFileBytes {
		return Status{}, fmt.Errorf("OUI file exceeds maximum allowed size (%d MiB)", maxOUIFileBytes/(1<<20))
	}
	return d.installRaw(raw)
}

// DownloadLatest explicitly downloads the latest public Wireshark manuf database,
// validates it, saves it under <dataDir>/oui/manuf.db, and hot-reloads in memory.
func (d *Database) DownloadLatest(ctx context.Context) (Status, error) {
	client := &http.Client{Timeout: 30 * time.Second}
	var lastErr error
	for _, u := range defaultDownloadURLs {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("User-Agent", "wrtpulse/1.0")
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			lastErr = fmt.Errorf("%s returned HTTP %d", u, resp.StatusCode)
			continue
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, maxOUIFileBytes+1))
		_ = resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if len(raw) > maxOUIFileBytes {
			lastErr = errors.New("downloaded OUI file exceeded size limit")
			continue
		}
		return d.installRaw(raw)
	}
	return Status{}, fmt.Errorf("failed to download OUI database: %w", lastErr)
}

func (d *Database) installRaw(raw []byte) (Status, error) {
	tbl, err := parseDatabase(bytes.NewReader(raw))
	if err != nil {
		return Status{}, err
	}
	if tbl.count < 10 {
		return Status{}, fmt.Errorf("parsed only %d OUI entries; file does not appear to be a valid Wireshark manuf or IEEE CSV database", tbl.count)
	}

	if d.customPath != "" {
		if err := os.MkdirAll(filepath.Dir(d.customPath), 0o755); err != nil {
			return Status{}, fmt.Errorf("create oui directory: %w", err)
		}
		tmp := d.customPath + ".tmp"
		if err := os.WriteFile(tmp, raw, 0o644); err != nil {
			return Status{}, fmt.Errorf("write custom OUI file: %w", err)
		}
		if err := os.Rename(tmp, d.customPath); err != nil {
			return Status{}, fmt.Errorf("commit custom OUI file: %w", err)
		}
	}

	now := time.Now().UTC()
	d.mu.Lock()
	d.tbl = tbl
	d.source = "custom"
	d.updatedAt = now
	d.mu.Unlock()
	return d.Status(), nil
}

func parseDatabase(r io.Reader) (table, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return table{}, err
	}
	// Detect IEEE CSV header ("Registry,Assignment,Organization Name,...")
	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(strings.ToLower(trimmed), "registry,assignment,") {
		return parseIEEECSV(bytes.NewReader(raw))
	}
	return parseWiresharkManuf(bytes.NewReader(raw))
}

func parseIEEECSV(r io.Reader) (table, error) {
	tbl := table{
		prefix36: make(map[uint64]string),
		prefix28: make(map[uint64]string),
		prefix24: make(map[uint64]string),
	}
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	headerSkipped := false
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			continue
		}
		if !headerSkipped {
			headerSkipped = true
			continue
		}
		if len(rec) < 3 {
			continue
		}
		assign := strings.TrimSpace(rec[1])
		org := strings.TrimSpace(rec[2])
		if assign == "" || org == "" {
			continue
		}
		hexOnly := cleanHex(assign)
		bits := len(hexOnly) * 4
		val, err := strconv.ParseUint(hexOnly, 16, 64)
		if err != nil {
			continue
		}
		switch bits {
		case 24:
			tbl.prefix24[val] = org
			tbl.count++
		case 28:
			tbl.prefix28[val] = org
			tbl.count++
		case 36:
			tbl.prefix36[val] = org
			tbl.count++
		}
	}
	return tbl, nil
}

func parseWiresharkManuf(r io.Reader) (table, error) {
	tbl := table{
		prefix36: make(map[uint64]string),
		prefix28: make(map[uint64]string),
		prefix24: make(map[uint64]string),
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if idx := strings.IndexByte(line, '#'); idx >= 0 {
			line = strings.TrimSpace(line[:idx])
			if line == "" {
				continue
			}
		}
		fields := strings.Split(line, "\t")
		if len(fields) < 2 {
			fields = strings.Fields(line)
			if len(fields) < 2 {
				continue
			}
		}
		prefixSpec := strings.TrimSpace(fields[0])
		vendor := strings.TrimSpace(fields[1])
		if len(fields) >= 3 && strings.TrimSpace(fields[2]) != "" {
			vendor = strings.TrimSpace(fields[2])
		}
		if prefixSpec == "" || vendor == "" {
			continue
		}

		bits := 24
		rawPrefix := prefixSpec
		if slash := strings.IndexByte(prefixSpec, '/'); slash > 0 {
			rawPrefix = prefixSpec[:slash]
			if parsedBits, err := strconv.Atoi(prefixSpec[slash+1:]); err == nil {
				bits = parsedBits
			}
		}
		hexOnly := cleanHex(rawPrefix)
		if len(hexOnly) < 6 {
			continue
		}
		// Pad right with zeros to full 12 hex digits (48 bits) then shift down.
		for len(hexOnly) < 12 {
			hexOnly += "0"
		}
		val48, err := strconv.ParseUint(hexOnly[:12], 16, 64)
		if err != nil {
			continue
		}
		switch bits {
		case 24:
			tbl.prefix24[val48>>24] = vendor
			tbl.count++
		case 28:
			tbl.prefix28[val48>>20] = vendor
			tbl.count++
		case 36:
			tbl.prefix36[val48>>12] = vendor
			tbl.count++
		}
	}
	return tbl, sc.Err()
}

func parseMAC48(mac string) (val uint64, firstOctet byte, ok bool) {
	h := cleanHex(mac)
	if len(h) != 12 {
		return 0, 0, false
	}
	v, err := strconv.ParseUint(h, 16, 64)
	if err != nil {
		return 0, 0, false
	}
	return v, byte(v >> 40), true
}

func cleanHex(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F') {
			b.WriteRune(r)
		}
	}
	return b.String()
}
