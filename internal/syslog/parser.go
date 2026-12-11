package syslog

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ParsedEvent holds structured OpenWRT daemon fields extracted from a syslog message.
type ParsedEvent struct {
	EventType string // dhcp_ack, wifi_connect, wifi_disconnect, ssh_auth_fail, ssh_auth_ok, wan_link, kernel_oom, firewall_drop
	MAC       string
	IP        string
	Hostname  string
	Interface string
}

// ParsedLog represents one normalized RFC 3164 / RFC 5424 / rsyslog line.
type ParsedLog struct {
	ReceivedAt time.Time
	EventTS    time.Time
	SourceIP   string
	SourceHost string
	Facility   int
	Severity   int // 0 Emergency .. 7 Debug
	AppName    string
	PID        string
	Message    string
	RawLine    string
	Event      ParsedEvent
}

var (
	priPrefixRE   = regexp.MustCompile(`^<(\d{1,3})>(.*)$`)
	rfc3164RE     = regexp.MustCompile(`^([A-Z][a-z]{2}\s+\d{1,2}\s+\d{2}:\d{2}:\d{2})\s+(\S+)\s+(.*)$`)
	isoFileLineRE = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:?\d{2})?)\s+(\S+)\s+(.*)$`)
	tagPIDRE      = regexp.MustCompile(`^([A-Za-z0-9_.\-/]+?)(?:\[(\d+)\])?:\s*(.*)$`)

	dhcpAckRE    = regexp.MustCompile(`(?i)DHCPACK\(([^)]+)\)\s+([0-9a-fA-F:.]+)\s+([0-9a-fA-F:]{17})(?:\s+(\S+))?`)
	hostapdStaRE = regexp.MustCompile(`(?i)(AP-STA-CONNECTED|AP-STA-DISCONNECTED)\s+([0-9a-fA-F:]{17})`)
	macAnywhere  = regexp.MustCompile(`(?i)\b([0-9a-f]{2}(?::[0-9a-f]{2}){5})\b`)
)

// ParseLine parses an RFC 5424, RFC 3164, or ISO-timestamped rsyslog/syslog-ng line.
func ParseLine(raw, sourceIP string, now time.Time) ParsedLog {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	trimmed := strings.TrimRight(raw, "\r\n")
	out := ParsedLog{
		ReceivedAt: now.UTC(),
		EventTS:    now.UTC(),
		SourceIP:   strings.TrimSpace(sourceIP),
		Facility:   1, // user-level default
		Severity:   6, // info default
		RawLine:    trimmed,
	}

	rest := strings.TrimSpace(trimmed)
	hasPRI := false
	if m := priPrefixRE.FindStringSubmatch(rest); len(m) == 3 {
		if pri, err := strconv.Atoi(m[1]); err == nil && pri >= 0 && pri <= 191 {
			out.Facility = pri / 8
			out.Severity = pri % 8
			hasPRI = true
		}
		rest = strings.TrimSpace(m[2])
	}

	// RFC 5424: VERSION(1) SP TIMESTAMP SP HOSTNAME SP APP-NAME SP PROCID SP MSGID SP SD SP MSG
	if strings.HasPrefix(rest, "1 ") {
		if parsed, ok := parseRFC5424(rest[2:], out); ok {
			parsed.Event = ExtractOpenWRTEvent(parsed.AppName, parsed.Message)
			return parsed
		}
	}

	// ISO-8601 rsyslog file format: 2026-06-01T12:00:00Z host tag[pid]: msg
	if m := isoFileLineRE.FindStringSubmatch(rest); len(m) == 4 {
		if ts, ok := parseISOTimestamp(m[1]); ok {
			out.EventTS = ts
		}
		out.SourceHost = m[2]
		rest = m[3]
	} else if m := rfc3164RE.FindStringSubmatch(rest); len(m) == 4 {
		// RFC 3164: Mmm dd hh:mm:ss host tag[pid]: msg
		if ts, ok := parseRFC3164Timestamp(m[1], now); ok {
			out.EventTS = ts
		}
		out.SourceHost = m[2]
		rest = m[3]
	}

	if m := tagPIDRE.FindStringSubmatch(rest); len(m) == 4 {
		out.AppName = m[1]
		out.PID = m[2]
		out.Message = strings.TrimSpace(m[3])
	} else {
		out.Message = strings.TrimSpace(rest)
	}

	// Infer severity from message/daemon keywords when <PRI> was stripped by file logger.
	if !hasPRI {
		out.Severity = inferSeverity(out.AppName, out.Message)
	}

	out.Event = ExtractOpenWRTEvent(out.AppName, out.Message)
	return out
}

func parseRFC5424(body string, base ParsedLog) (ParsedLog, bool) {
	fields := strings.SplitN(body, " ", 7)
	if len(fields) < 6 {
		return base, false
	}
	if fields[0] != "-" {
		if ts, ok := parseISOTimestamp(fields[0]); ok {
			base.EventTS = ts
		}
	}
	if fields[1] != "-" {
		base.SourceHost = fields[1]
	}
	if fields[2] != "-" {
		base.AppName = fields[2]
	}
	if fields[3] != "-" {
		base.PID = fields[3]
	}
	// fields[4] = MSGID, fields[5] = SD (or SD + MSG)
	if len(fields) == 7 {
		msg := fields[6]
		// Handle structured data blocks [...] when SD contained spaces.
		if strings.HasPrefix(fields[5], "[") {
			combined := fields[5] + " " + fields[6]
			if idx := strings.LastIndex(combined, "] "); idx >= 0 {
				msg = combined[idx+2:]
			}
		}
		base.Message = strings.TrimSpace(strings.TrimPrefix(msg, "\xef\xbb\xbf"))
	} else if len(fields) == 6 && fields[5] != "-" {
		base.Message = strings.TrimSpace(fields[5])
	}
	return base, true
}

func parseISOTimestamp(raw string) (time.Time, bool) {
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

func parseRFC3164Timestamp(raw string, ref time.Time) (time.Time, bool) {
	// Normalize double spaces ("Jun  1" -> "Jun 1").
	norm := strings.Join(strings.Fields(raw), " ")
	t, err := time.ParseInLocation("Jan 2 15:04:05", norm, ref.Location())
	if err != nil {
		return time.Time{}, false
	}
	t = time.Date(ref.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, ref.Location())
	// Handle Dec 31 -> Jan 1 year rollover.
	if t.Sub(ref) > 48*time.Hour {
		t = t.AddDate(-1, 0, 0)
	}
	return t.UTC(), true
}

func inferSeverity(appName, msg string) int {
	lower := strings.ToLower(appName + " " + msg)
	switch {
	case strings.Contains(lower, "panic") || strings.Contains(lower, "emerg"):
		return 0
	case strings.Contains(lower, "out of memory") || strings.Contains(lower, "oom-killer") || strings.Contains(lower, "crit"):
		return 2
	case strings.Contains(lower, "error") || strings.Contains(lower, " err:") || strings.Contains(lower, "failed") || strings.Contains(lower, "bad password"):
		return 3
	case strings.Contains(lower, "warn") || strings.Contains(lower, "timeout") || strings.Contains(lower, "disconnected") || strings.Contains(lower, "reject"):
		return 4
	case strings.Contains(lower, "debug"):
		return 7
	default:
		return 6
	}
}

// ExtractOpenWRTEvent parses high-value structured events from OpenWRT daemons.
func ExtractOpenWRTEvent(appName, msg string) ParsedEvent {
	app := strings.ToLower(appName)
	lower := strings.ToLower(msg)

	if strings.Contains(app, "dnsmasq") {
		if m := dhcpAckRE.FindStringSubmatch(msg); len(m) >= 4 {
			host := ""
			if len(m) >= 5 {
				host = strings.TrimSpace(m[4])
			}
			return ParsedEvent{
				EventType: "dhcp_ack",
				Interface: m[1],
				IP:        m[2],
				MAC:       strings.ToLower(m[3]),
				Hostname:  host,
			}
		}
	}

	if strings.Contains(app, "hostapd") {
		if m := hostapdStaRE.FindStringSubmatch(msg); len(m) == 3 {
			evType := "wifi_connect"
			if strings.EqualFold(m[1], "AP-STA-DISCONNECTED") {
				evType = "wifi_disconnect"
			}
			iface := ""
			if idx := strings.IndexByte(msg, ':'); idx > 0 && idx < 24 && !strings.Contains(msg[:idx], " ") {
				iface = strings.TrimSpace(msg[:idx])
			}
			return ParsedEvent{
				EventType: evType,
				MAC:       strings.ToLower(m[2]),
				Interface: iface,
			}
		}
	}

	if strings.Contains(app, "dropbear") {
		if strings.Contains(lower, "bad password") || strings.Contains(lower, "login attempt for nonexistent") || strings.Contains(lower, "auth fail") {
			return ParsedEvent{EventType: "ssh_auth_fail"}
		}
		if strings.Contains(lower, "password auth succeeded") || strings.Contains(lower, "pubkey auth succeeded") {
			return ParsedEvent{EventType: "ssh_auth_ok"}
		}
	}

	if strings.Contains(app, "netifd") || strings.Contains(app, "pppd") {
		if strings.Contains(lower, "interface 'wan") || strings.Contains(lower, "link is down") || strings.Contains(lower, "link is up") {
			return ParsedEvent{EventType: "wan_link"}
		}
	}

	if strings.Contains(app, "kernel") {
		if strings.Contains(lower, "out of memory") || strings.Contains(lower, "oom-killer") {
			return ParsedEvent{EventType: "kernel_oom"}
		}
		if strings.Contains(lower, "reject") || strings.Contains(lower, "drop") {
			return ParsedEvent{EventType: "firewall_drop"}
		}
	}

	if m := macAnywhere.FindStringSubmatch(msg); len(m) == 2 {
		return ParsedEvent{MAC: strings.ToLower(m[1])}
	}
	return ParsedEvent{}
}

// ComputeRotationReadRange determines the next byte offset to read given the previous checkpoint
// and current remote file (inode, size). Handles logrotate truncation/rename cleanly.
func ComputeRotationReadRange(prevInode uint64, prevOffset int64, hasCheckpoint bool, curInode uint64, curSize int64, initialTailBytes int64) (startOffset int64, rotated bool) {
	if initialTailBytes <= 0 {
		initialTailBytes = 65536
	}
	if !hasCheckpoint {
		if curSize > initialTailBytes {
			return curSize - initialTailBytes, false
		}
		return 0, false
	}
	if curInode != prevInode || curSize < prevOffset {
		// File was rotated or truncated: read from byte 0 of the new file.
		return 0, true
	}
	return prevOffset, false
}
