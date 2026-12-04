package geoip

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var metadataMarker = []byte("\xab\xcd\xefMaxMind.com")

const maxMMDBBytes = 120 << 20 // 120 MiB cap for City/ASN .mmdb files

// GeoResult holds offline GeoIP + ASN metadata resolved for a public IP address.
type GeoResult struct {
	CountryCode string  `json:"country_code,omitempty"`
	CountryName string  `json:"country_name,omitempty"`
	City        string  `json:"city,omitempty"`
	Lat         float64 `json:"lat,omitempty"`
	Lon         float64 `json:"lon,omitempty"`
	HasCoords   bool    `json:"has_coords"`
	ASN         uint32  `json:"asn,omitempty"`
	ASOrg       string  `json:"as_org,omitempty"`
}

// Status reports the currently loaded offline .mmdb database state in /data/geoip/.
type Status struct {
	CityLoaded   bool      `json:"city_loaded"`
	ASNLoaded    bool      `json:"asn_loaded"`
	CityType     string    `json:"city_type,omitempty"`
	CityBuildAt  time.Time `json:"city_build_at,omitempty"`
	CityFileSize int64     `json:"city_file_size,omitempty"`
	ASNType      string    `json:"asn_type,omitempty"`
	ASNBuildAt   time.Time `json:"asn_build_at,omitempty"`
	ASNFileSize  int64     `json:"asn_file_size,omitempty"`
	GeoIPDir     string    `json:"geoip_dir,omitempty"`
}

// Manager provides thread-safe, strictly offline .mmdb GeoIP & ASN lookups with hot-reload.
type Manager struct {
	mu       sync.RWMutex
	geoipDir string
	cityDB   *mmdbReader
	asnDB    *mmdbReader
}

// Open initializes the offline GeoIP Manager and loads any .mmdb files in <dataDir>/geoip/.
func Open(dataDir string) *Manager {
	dir := ""
	if strings.TrimSpace(dataDir) != "" {
		dir = filepath.Join(dataDir, "geoip")
	}
	m := &Manager{geoipDir: dir}
	if dir != "" {
		_ = m.Reload()
	}
	return m
}

// Reload scans <dataDir>/geoip/*.mmdb and loads City and ASN databases into memory.
func (m *Manager) Reload() error {
	if m.geoipDir == "" {
		return nil
	}
	entries, err := os.ReadDir(m.geoipDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var city, asn *mmdbReader
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".mmdb") {
			continue
		}
		raw, rErr := os.ReadFile(filepath.Join(m.geoipDir, e.Name()))
		if rErr != nil {
			continue
		}
		rdr, pErr := parseMMDB(raw)
		if pErr != nil {
			continue
		}
		lowerType := strings.ToLower(rdr.meta.DatabaseType)
		if strings.Contains(lowerType, "asn") {
			asn = rdr
		} else {
			city = rdr
		}
	}
	m.mu.Lock()
	m.cityDB = city
	m.asnDB = asn
	m.mu.Unlock()
	return nil
}

// Status reports loaded City/ASN .mmdb details.
func (m *Manager) Status() Status {
	m.mu.RLock()
	defer m.mu.RUnlock()
	st := Status{GeoIPDir: m.geoipDir}
	if m.cityDB != nil {
		st.CityLoaded = true
		st.CityType = m.cityDB.meta.DatabaseType
		if m.cityDB.meta.BuildEpoch > 0 {
			st.CityBuildAt = time.Unix(int64(m.cityDB.meta.BuildEpoch), 0).UTC()
		}
		st.CityFileSize = int64(len(m.cityDB.buf))
	}
	if m.asnDB != nil {
		st.ASNLoaded = true
		st.ASNType = m.asnDB.meta.DatabaseType
		if m.asnDB.meta.BuildEpoch > 0 {
			st.ASNBuildAt = time.Unix(int64(m.asnDB.meta.BuildEpoch), 0).UTC()
		}
		st.ASNFileSize = int64(len(m.asnDB.buf))
	}
	return st
}

// Lookup resolves offline GeoIP & ASN metadata for ipStr.
func (m *Manager) Lookup(ipStr string) GeoResult {
	addr, err := netip.ParseAddr(strings.TrimSpace(ipStr))
	if err != nil {
		return GeoResult{}
	}
	addr = addr.Unmap()

	m.mu.RLock()
	cityDB := m.cityDB
	asnDB := m.asnDB
	m.mu.RUnlock()

	var res GeoResult
	if cityDB != nil {
		if rec, ok := cityDB.lookupMap(addr); ok {
			extractCityFields(rec, &res)
		}
	}
	if asnDB != nil {
		if rec, ok := asnDB.lookupMap(addr); ok {
			extractASNFields(rec, &res)
		}
	}
	return res
}

// Upload validates an uploaded .mmdb (or .mmdb.gz), writes it to /data/geoip/, and hot-reloads.
func (m *Manager) Upload(filename string, r io.Reader) (Status, error) {
	raw, err := io.ReadAll(io.LimitReader(r, maxMMDBBytes+1))
	if err != nil {
		return Status{}, fmt.Errorf("read geoip upload: %w", err)
	}
	if len(raw) > maxMMDBBytes {
		return Status{}, fmt.Errorf("file exceeds %d MiB limit", maxMMDBBytes/(1<<20))
	}
	// Transparently gunzip if gzipped.
	if len(raw) >= 2 && raw[0] == 0x1f && raw[1] == 0x8b {
		gz, gErr := gzip.NewReader(bytes.NewReader(raw))
		if gErr != nil {
			return Status{}, fmt.Errorf("invalid gzip archive: %w", gErr)
		}
		raw, err = io.ReadAll(io.LimitReader(gz, maxMMDBBytes+1))
		_ = gz.Close()
		if err != nil {
			return Status{}, fmt.Errorf("decompress geoip archive: %w", err)
		}
		if len(raw) > maxMMDBBytes {
			return Status{}, fmt.Errorf("decompressed .mmdb exceeds %d MiB limit", maxMMDBBytes/(1<<20))
		}
	}
	return m.installMMDB(raw)
}

// DownloadFreeDBIP explicitly downloads the free account-less DB-IP City Lite (.mmdb.gz)
// and ASN Lite (.mmdb.gz) databases into /data/geoip/ and hot-reloads them.
func (m *Manager) DownloadFreeDBIP(ctx context.Context) (Status, error) {
	client := &http.Client{Timeout: 60 * time.Second}
	now := time.Now().UTC()
	months := []string{
		now.Format("2006-01"),
		now.AddDate(0, -1, 0).Format("2006-01"),
	}

	downloadOne := func(prefix string) error {
		var lastErr error
		for _, ym := range months {
			u := fmt.Sprintf("https://download.db-ip.com/free/%s-%s.mmdb.gz", prefix, ym)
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
			_, upErr := m.Upload(prefix+".mmdb.gz", resp.Body)
			_ = resp.Body.Close()
			if upErr == nil {
				return nil
			}
			lastErr = upErr
		}
		return lastErr
	}

	if err := downloadOne("dbip-city-lite"); err != nil {
		return Status{}, fmt.Errorf("download DB-IP City Lite: %w", err)
	}
	// ASN Lite is optional bonus enrichment; ignore non-fatal errors if unavailable.
	_ = downloadOne("dbip-asn-lite")
	return m.Status(), nil
}

func (m *Manager) installMMDB(raw []byte) (Status, error) {
	rdr, err := parseMMDB(raw)
	if err != nil {
		return Status{}, err
	}
	isASN := strings.Contains(strings.ToLower(rdr.meta.DatabaseType), "asn")
	destName := "city.mmdb"
	if isASN {
		destName = "asn.mmdb"
	}

	if m.geoipDir != "" {
		if err := os.MkdirAll(m.geoipDir, 0o755); err != nil {
			return Status{}, fmt.Errorf("create geoip directory: %w", err)
		}
		dest := filepath.Join(m.geoipDir, destName)
		tmp := dest + ".tmp"
		if err := os.WriteFile(tmp, raw, 0o644); err != nil {
			return Status{}, fmt.Errorf("write %s: %w", destName, err)
		}
		if err := os.Rename(tmp, dest); err != nil {
			return Status{}, fmt.Errorf("commit %s: %w", destName, err)
		}
	}

	m.mu.Lock()
	if isASN {
		m.asnDB = rdr
	} else {
		m.cityDB = rdr
	}
	m.mu.Unlock()
	return m.Status(), nil
}

// --- Pure-Go MaxMind DB v2 (.mmdb) Binary Reader ---

type mmdbMetadata struct {
	NodeCount    uint32
	RecordSize   uint16
	IPVersion    uint16
	DatabaseType string
	BuildEpoch   uint64
}

type mmdbReader struct {
	buf           []byte
	meta          mmdbMetadata
	nodeByteSize  uint32
	treeSize      uint32
	dataStart     uint32
	ipv4StartNode uint32
}

func parseMMDB(buf []byte) (*mmdbReader, error) {
	idx := bytes.LastIndex(buf, metadataMarker)
	if idx < 0 {
		return nil, errors.New("invalid .mmdb file: MaxMind metadata marker not found")
	}
	metaStart := idx + len(metadataMarker)
	val, _, err := decodeValue(buf, metaStart, metaStart)
	if err != nil {
		return nil, fmt.Errorf("decode .mmdb metadata: %w", err)
	}
	metaMap, ok := val.(map[string]any)
	if !ok {
		return nil, errors.New("invalid .mmdb metadata root")
	}

	meta := mmdbMetadata{
		NodeCount:    uint32(asUint64(metaMap["node_count"])),
		RecordSize:   uint16(asUint64(metaMap["record_size"])),
		IPVersion:    uint16(asUint64(metaMap["ip_version"])),
		DatabaseType: asString(metaMap["database_type"]),
		BuildEpoch:   asUint64(metaMap["build_epoch"]),
	}
	if meta.NodeCount == 0 || (meta.RecordSize != 24 && meta.RecordSize != 28 && meta.RecordSize != 32) {
		return nil, fmt.Errorf("unsupported .mmdb structure (nodes=%d record_size=%d)", meta.NodeCount, meta.RecordSize)
	}

	nodeByteSize := uint32(meta.RecordSize) / 4
	treeSize := meta.NodeCount * nodeByteSize
	dataStart := treeSize + 16
	if int(dataStart) >= len(buf) {
		return nil, errors.New("truncated .mmdb file")
	}

	rdr := &mmdbReader{
		buf:          buf,
		meta:         meta,
		nodeByteSize: nodeByteSize,
		treeSize:     treeSize,
		dataStart:    dataStart,
	}

	// Precompute IPv4 start node (96 zero bits in IPv6 tree).
	if meta.IPVersion == 6 {
		node := uint32(0)
		for i := 0; i < 96 && node < meta.NodeCount; i++ {
			node = rdr.readNode(node, 0)
		}
		rdr.ipv4StartNode = node
	}
	return rdr, nil
}

func (r *mmdbReader) lookupMap(addr netip.Addr) (map[string]any, bool) {
	var ipBytes []byte
	var node uint32
	if addr.Is4() {
		a4 := addr.As4()
		ipBytes = a4[:]
		if r.meta.IPVersion == 6 {
			node = r.ipv4StartNode
		}
	} else {
		if r.meta.IPVersion != 6 {
			return nil, false
		}
		a16 := addr.As16()
		ipBytes = a16[:]
	}

	bitCount := len(ipBytes) * 8
	for i := 0; i < bitCount; i++ {
		if node >= r.meta.NodeCount {
			break
		}
		bit := (ipBytes[i>>3] >> (7 - uint(i&7))) & 1
		node = r.readNode(node, bit)
	}
	if node == r.meta.NodeCount {
		return nil, false // not found
	}
	if node < r.meta.NodeCount {
		return nil, false
	}
	offset := int(node-r.meta.NodeCount) - 16 + int(r.dataStart)
	if offset < int(r.dataStart) || offset >= len(r.buf) {
		return nil, false
	}
	val, _, err := decodeValue(r.buf, offset, int(r.dataStart))
	if err != nil {
		return nil, false
	}
	m, ok := val.(map[string]any)
	return m, ok
}

func (r *mmdbReader) readNode(nodeNum uint32, bit byte) uint32 {
	base := nodeNum * r.nodeByteSize
	switch r.meta.RecordSize {
	case 24:
		off := base + uint32(bit)*3
		return uint32(r.buf[off])<<16 | uint32(r.buf[off+1])<<8 | uint32(r.buf[off+2])
	case 28:
		mid := r.buf[base+3]
		if bit == 0 {
			return uint32(mid>>4)<<24 | uint32(r.buf[base])<<16 | uint32(r.buf[base+1])<<8 | uint32(r.buf[base+2])
		}
		return uint32(mid&0x0f)<<24 | uint32(r.buf[base+4])<<16 | uint32(r.buf[base+5])<<8 | uint32(r.buf[base+6])
	case 32:
		off := base + uint32(bit)*4
		return binary.BigEndian.Uint32(r.buf[off : off+4])
	default:
		return r.meta.NodeCount
	}
}

func decodeValue(buf []byte, offset, dataStart int) (any, int, error) {
	if offset >= len(buf) {
		return nil, offset, io.ErrUnexpectedEOF
	}
	ctrl := buf[offset]
	offset++
	typ := ctrl >> 5
	if typ == 1 { // Pointer
		ptrSize := ((ctrl >> 3) & 0x03)
		var ptr int
		switch ptrSize {
		case 0:
			ptr = int(ctrl&0x07)<<8 | int(buf[offset])
			offset++
		case 1:
			ptr = (int(ctrl&0x07)<<16 | int(buf[offset])<<8 | int(buf[offset+1])) + 2048
			offset += 2
		case 2:
			ptr = (int(ctrl&0x07)<<24 | int(buf[offset])<<16 | int(buf[offset+1])<<8 | int(buf[offset+2])) + 526336
			offset += 3
		case 3:
			ptr = int(binary.BigEndian.Uint32(buf[offset : offset+4]))
			offset += 4
		}
		val, _, err := decodeValue(buf, dataStart+ptr, dataStart)
		return val, offset, err
	}

	if typ == 0 { // Extended type
		typ = buf[offset] + 7
		offset++
	}

	size := int(ctrl & 0x1f)
	switch size {
	case 29:
		size = 29 + int(buf[offset])
		offset++
	case 30:
		size = 285 + int(binary.BigEndian.Uint16(buf[offset:offset+2]))
		offset += 2
	case 31:
		size = 65821 + (int(buf[offset])<<16 | int(buf[offset+1])<<8 | int(buf[offset+2]))
		offset += 3
	}

	switch typ {
	case 2: // UTF-8 string
		s := string(buf[offset : offset+size])
		return s, offset + size, nil
	case 3: // Double
		bits := binary.BigEndian.Uint64(buf[offset : offset+8])
		return math.Float64frombits(bits), offset + 8, nil
	case 4: // Bytes
		b := append([]byte(nil), buf[offset:offset+size]...)
		return b, offset + size, nil
	case 5, 6, 9, 10: // uint16, uint32, uint64, uint128
		var v uint64
		for i := 0; i < size && i < 8; i++ {
			v = (v << 8) | uint64(buf[offset+i])
		}
		return v, offset + size, nil
	case 7: // Map
		m := make(map[string]any, size)
		for i := 0; i < size; i++ {
			kVal, nextOff, err := decodeValue(buf, offset, dataStart)
			if err != nil {
				return nil, nextOff, err
			}
			vVal, nextOff2, err := decodeValue(buf, nextOff, dataStart)
			if err != nil {
				return nil, nextOff2, err
			}
			if ks, ok := kVal.(string); ok {
				m[ks] = vVal
			}
			offset = nextOff2
		}
		return m, offset, nil
	case 8: // int32
		var v int32
		for i := 0; i < size; i++ {
			v = (v << 8) | int32(buf[offset+i])
		}
		return int64(v), offset + size, nil
	case 11: // Array
		arr := make([]any, 0, size)
		for i := 0; i < size; i++ {
			vVal, nextOff, err := decodeValue(buf, offset, dataStart)
			if err != nil {
				return nil, nextOff, err
			}
			arr = append(arr, vVal)
			offset = nextOff
		}
		return arr, offset, nil
	case 14: // Boolean
		return size != 0, offset, nil
	case 15: // Float
		bits := binary.BigEndian.Uint32(buf[offset : offset+4])
		return float64(math.Float32frombits(bits)), offset + 4, nil
	default:
		return nil, offset + size, nil
	}
}

func extractCityFields(rec map[string]any, res *GeoResult) {
	if c, ok := rec["country"].(map[string]any); ok {
		res.CountryCode = asString(c["iso_code"])
		if names, ok := c["names"].(map[string]any); ok {
			res.CountryName = asString(names["en"])
		}
	}
	if city, ok := rec["city"].(map[string]any); ok {
		if names, ok := city["names"].(map[string]any); ok {
			res.City = asString(names["en"])
		}
	}
	if loc, ok := rec["location"].(map[string]any); ok {
		lat, okLat := loc["latitude"].(float64)
		lon, okLon := loc["longitude"].(float64)
		if okLat && okLon && (lat != 0 || lon != 0) {
			res.Lat = lat
			res.Lon = lon
			res.HasCoords = true
		}
	}
}

func extractASNFields(rec map[string]any, res *GeoResult) {
	if n := asUint64(rec["autonomous_system_number"]); n > 0 {
		res.ASN = uint32(n)
	}
	if org := asString(rec["autonomous_system_organization"]); org != "" {
		res.ASOrg = org
	}
}

func asString(v any) string {
	s, _ := v.(string)
	return s
}

func asUint64(v any) uint64 {
	switch n := v.(type) {
	case uint64:
		return n
	case int64:
		if n > 0 {
			return uint64(n)
		}
	case float64:
		if n > 0 {
			return uint64(n)
		}
	}
	return 0
}
