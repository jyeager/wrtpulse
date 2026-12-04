package metrics

import (
	"context"
	"math"
	"net"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jyeager/wrtpulse/internal/store"
)

var (
	pingLossRE = regexp.MustCompile(`(\d+(?:\.\d+)?)%\s+packet\s+loss`)
	pingRTTRE  = regexp.MustCompile(`=\s*([\d.]+)/([\d.]+)/([\d.]+)(?:/([\d.]+))?\s*ms`)
)

// ComputeSafeByteDelta computes wrap-safe, reboot-safe byte delta and bps rate.
// Handles 32-bit counter wraps and resets without producing negative rates or artificial spikes.
func ComputeSafeByteDelta(prev, cur uint64, dtSec float64) (deltaBytes uint64, bps float64) {
	if dtSec <= 0.1 {
		return 0, 0
	}
	if cur >= prev {
		deltaBytes = cur - prev
	} else if prev < (1<<32) && prev > (1<<31) && cur < (1<<31) {
		// 32-bit unsigned counter wrap on 32-bit OpenWRT MIPS/ARM kernels.
		deltaBytes = ((1 << 32) - prev) + cur
	} else {
		// Router reboot or interface reset — treat as 0 delta instead of a huge spike.
		return 0, 0
	}
	bps = float64(deltaBytes*8) / dtSec
	// Guard against implausible > 100 Gbps spikes from counter resets.
	if bps > 100_000_000_000 {
		return 0, 0
	}
	return deltaBytes, bps
}

// ProbeWANTarget runs a lightweight 3-packet latency & packet-loss probe from the host
// (ICMP ping primary, TCP connect fallback on port 53/443 if ICMP is unavailable).
func ProbeWANTarget(ctx context.Context, target, label string) store.WANLatencyPoint {
	now := time.Now().UTC()
	if pt, ok := probeICMP(ctx, target, label, now); ok {
		return pt
	}
	return probeTCPFallback(ctx, target, label, now)
}

func probeICMP(ctx context.Context, target, label string, now time.Time) (store.WANLatencyPoint, bool) {
	if strings.ContainsAny(target, " ;|&$`'\"\\") {
		return store.WANLatencyPoint{}, false
	}
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	cmd := exec.CommandContext(pingCtx, "ping", "-c", "3", "-i", "0.2", "-W", "1", "-q", target)
	outBytes, err := cmd.CombinedOutput()
	out := string(outBytes)
	if err != nil && !strings.Contains(out, "packet loss") {
		return store.WANLatencyPoint{}, false
	}

	pt := store.WANLatencyPoint{
		Target:        target,
		Label:         label,
		Tier:          "raw",
		BucketTS:      now,
		PacketLossPct: 100,
		Samples:       3,
	}
	if m := pingLossRE.FindStringSubmatch(out); len(m) == 2 {
		if v, pErr := strconv.ParseFloat(m[1], 64); pErr == nil {
			pt.PacketLossPct = v
		}
	}
	if m := pingRTTRE.FindStringSubmatch(out); len(m) >= 4 {
		pt.RTTMinMS, _ = strconv.ParseFloat(m[1], 64)
		pt.RTTAvgMS, _ = strconv.ParseFloat(m[2], 64)
		pt.RTTMaxMS, _ = strconv.ParseFloat(m[3], 64)
		if len(m) >= 5 && m[4] != "" {
			pt.JitterMS, _ = strconv.ParseFloat(m[4], 64)
		} else if pt.RTTMaxMS >= pt.RTTMinMS {
			pt.JitterMS = (pt.RTTMaxMS - pt.RTTMinMS) / 2
		}
	}
	return pt, true
}

func probeTCPFallback(ctx context.Context, target, label string, now time.Time) store.WANLatencyPoint {
	const attempts = 3
	var rtts []float64
	dialer := &net.Dialer{Timeout: 1500 * time.Millisecond}

	for i := 0; i < attempts; i++ {
		start := time.Now()
		conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(target, "53"))
		if err != nil {
			start = time.Now()
			conn, err = dialer.DialContext(ctx, "tcp", net.JoinHostPort(target, "443"))
		}
		if err == nil {
			rtts = append(rtts, float64(time.Since(start).Microseconds())/1000.0)
			_ = conn.Close()
		}
	}

	pt := store.WANLatencyPoint{
		Target:   target,
		Label:    label,
		Tier:     "raw",
		BucketTS: now,
		Samples:  attempts,
	}
	if len(rtts) == 0 {
		pt.PacketLossPct = 100
		return pt
	}
	pt.PacketLossPct = float64(attempts-len(rtts)) / float64(attempts) * 100
	minV, maxV, sum := rtts[0], rtts[0], 0.0
	for _, r := range rtts {
		sum += r
		if r < minV {
			minV = r
		}
		if r > maxV {
			maxV = r
		}
	}
	avg := sum / float64(len(rtts))
	var jitterSum float64
	for i := 1; i < len(rtts); i++ {
		jitterSum += math.Abs(rtts[i] - rtts[i-1])
	}
	pt.RTTMinMS = round2(minV)
	pt.RTTAvgMS = round2(avg)
	pt.RTTMaxMS = round2(maxV)
	if len(rtts) > 1 {
		pt.JitterMS = round2(jitterSum / float64(len(rtts)-1))
	}
	return pt
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
