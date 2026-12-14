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

	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, res)
}
