package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jyeager/wrtpulse/internal/store"
)

func (s *Server) handleTrafficAnalysis(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	now := time.Now().UTC()

	var startTime, endTime time.Time
	endTime = now
	if rawEnd := strings.TrimSpace(q.Get("end")); rawEnd != "" {
		if t, err := time.Parse(time.RFC3339, rawEnd); err == nil {
			endTime = t.UTC()
		}
	}

	if rawStart := strings.TrimSpace(q.Get("start")); rawStart != "" {
		if t, err := time.Parse(time.RFC3339, rawStart); err == nil {
			startTime = t.UTC()
		}
	}
	if startTime.IsZero() {
		switch strings.ToLower(strings.TrimSpace(q.Get("range"))) {
		case "1h":
			startTime = endTime.Add(-1 * time.Hour)
		case "6h":
			startTime = endTime.Add(-6 * time.Hour)
		case "24h":
			startTime = endTime.Add(-24 * time.Hour)
		case "7d":
			startTime = endTime.Add(-7 * 24 * time.Hour)
		case "30d":
			startTime = endTime.Add(-30 * 24 * time.Hour)
		case "12h":
			fallthrough
		default:
			startTime = endTime.Add(-12 * time.Hour)
		}
	}
	if !endTime.After(startTime) {
		endTime = startTime.Add(5 * time.Minute)
	}

	// Choose 5m tier when span <= 48h and start is within 48h, otherwise 1h tier.
	tier := "5m"
	if endTime.Sub(startTime) > 48*time.Hour || now.Sub(startTime) > 48*time.Hour {
		tier = "1h"
	}

	vlanID, _ := strconv.Atoi(strings.TrimSpace(q.Get("vlan_id")))
	dstPort, _ := strconv.Atoi(strings.TrimSpace(q.Get("dst_port")))
	limit, _ := strconv.Atoi(strings.TrimSpace(q.Get("limit")))

	query := store.TrafficAnalysisQuery{
		Tier:           tier,
		Start:          startTime,
		End:            endTime,
		GroupBy:        strings.ToLower(strings.TrimSpace(q.Get("group_by"))),
		Direction:      strings.ToLower(strings.TrimSpace(q.Get("direction"))),
		DeviceID:       strings.TrimSpace(q.Get("device_id")),
		DstIP:          strings.TrimSpace(q.Get("dst_ip")),
		ASNOrg:         strings.TrimSpace(q.Get("asn_org")),
		VLANID:         vlanID,
		AppLabel:       strings.TrimSpace(q.Get("app_label")),
		CountryCode:    strings.TrimSpace(q.Get("country_code")),
		SSID:           strings.TrimSpace(q.Get("ssid")),
		ConnectionType: strings.TrimSpace(q.Get("connection_type")),
		Proto:          strings.TrimSpace(q.Get("proto")),
		DstPort:        dstPort,
		Search:         strings.TrimSpace(q.Get("q")),
		Limit:          limit,
	}

	res, err := s.store.QueryTrafficAnalysis(r.Context(), query)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// If flow-level history (Migration v9) hasn't accumulated yet for this window and no
	// flow-only filters (destination/ASN/app/country/proto/port) are active, seamlessly
	// populate the timeline (and device breakdown when group_by=device) from existing
	// interface_traffic_metrics / device_traffic_metrics history so the page shows data immediately.
	hasFlowOnlyFilter := query.DstIP != "" || query.ASNOrg != "" || query.AppLabel != "" ||
		query.CountryCode != "" || query.Proto != "" || query.DstPort > 0 || query.Search != ""

	if len(res.Timeline) == 0 && !hasFlowOnlyFilter {
		fallbackTier := "5m"
		bucketSec := 300.0
		if query.Tier == "1h" {
			fallbackTier = "1h"
			bucketSec = 3600.0
		} else if endTime.Sub(startTime) <= 24*time.Hour && now.Sub(startTime) <= 24*time.Hour {
			fallbackTier = "raw"
			bucketSec = 30.0
		}

		if query.DeviceID != "" {
			if pts, pErr := s.store.QueryDeviceTrafficHistory(r.Context(), query.DeviceID, fallbackTier, startTime); pErr == nil {
				for _, p := range pts {
					if p.BucketTS.After(endTime) {
						continue
					}
					res.Timeline = append(res.Timeline, store.TrafficTimelinePoint{
						TS:      p.BucketTS,
						RXBytes: p.RXBytes,
						TXBytes: p.TXBytes,
						RXBps:   p.RXBps,
						TXBps:   p.TXBps,
					})
					res.TotalRXBytes += p.RXBytes
					res.TotalTXBytes += p.TXBytes
				}
				res.TotalBytes = res.TotalRXBytes + res.TotalTXBytes
			}
		} else if query.VLANID == 0 && query.SSID == "" {
			if pts, pErr := s.store.QueryInterfaceTraffic(r.Context(), "", "wan", fallbackTier, startTime); pErr == nil {
				byTS := make(map[string]*store.TrafficTimelinePoint)
				var order []string
				for _, p := range pts {
					if p.BucketTS.After(endTime) {
						continue
					}
					k := p.BucketTS.UTC().Format(time.RFC3339)
					tp, ok := byTS[k]
					if !ok {
						tp = &store.TrafficTimelinePoint{TS: p.BucketTS}
						byTS[k] = tp
						order = append(order, k)
					}
					tp.RXBytes += int64(p.RXBytesSum)
					tp.TXBytes += int64(p.TXBytesSum)
					tp.RXBps += p.RXBpsAvg
					tp.TXBps += p.TXBpsAvg
				}
				for _, k := range order {
					tp := byTS[k]
					if tp.RXBps == 0 && tp.RXBytes > 0 {
						tp.RXBps = float64(tp.RXBytes*8) / bucketSec
					}
					if tp.TXBps == 0 && tp.TXBytes > 0 {
						tp.TXBps = float64(tp.TXBytes*8) / bucketSec
					}
					res.Timeline = append(res.Timeline, *tp)
					res.TotalRXBytes += tp.RXBytes
					res.TotalTXBytes += tp.TXBytes
				}
				res.TotalBytes = res.TotalRXBytes + res.TotalTXBytes
			}
		}

		// Also fall back to device_traffic_metrics for top Devices breakdown if flow table is still empty.
		if len(res.Breakdown) == 0 && query.GroupBy == "device" && query.VLANID == 0 && query.SSID == "" {
			dir := "inbound"
			if query.Direction == "outbound" {
				dir = "outbound"
			}
			if topDevs, dErr := s.store.QueryTopDeviceUsage(r.Context(), fallbackTier, startTime, dir, query.Limit); dErr == nil && len(topDevs) > 0 {
				var sumAll int64
				for _, d := range topDevs {
					if query.Direction == "inbound" {
						sumAll += d.RXBytes
					} else if query.Direction == "outbound" {
						sumAll += d.TXBytes
					} else {
						sumAll += d.TotalBytes
					}
				}
				for _, d := range topDevs {
					metricVal := d.TotalBytes
					if query.Direction == "inbound" {
						metricVal = d.RXBytes
					} else if query.Direction == "outbound" {
						metricVal = d.TXBytes
					}
					share := 0.0
					if sumAll > 0 {
						share = float64(metricVal) / float64(sumAll) * 100
					}
					res.Breakdown = append(res.Breakdown, store.TrafficBreakdownItem{
						Key:            d.DeviceID,
						Label:          d.DisplayName,
						Sublabel:       d.ConnectionType,
						DeviceID:       d.DeviceID,
						VLANID:         d.VLANID,
						ConnectionType: d.ConnectionType,
						RXBytes:        d.RXBytes,
						TXBytes:        d.TXBytes,
						TotalBytes:     d.TotalBytes,
						SharePct:       share,
					})
				}
			}
		}
	}

	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, res)
}
