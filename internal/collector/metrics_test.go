package collector

import (
	"math"
	"testing"
)

func TestParseProcNetDev(t *testing.T) {
	raw := `Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo:   12345     100    0    0    0     0          0         0    12345     100    0    0    0     0       0          0
  eth0: 1000000    1200    2    3    0     0          0         0  2000000    1500    1    4    0     0       0          0
br-lan.10: 500000     600    0    0    0     0          0         0   750000     700    0    0    0     0       0          0
`
	devs := ParseProcNetDev(raw)
	if len(devs) != 2 {
		t.Fatalf("expected 2 non-lo interfaces, got %d", len(devs))
	}
	if devs[0].Ifname != "eth0" || devs[0].RXBytes != 1000000 || devs[0].TXBytes != 2000000 || devs[0].RXErrors != 5 || devs[0].TXErrors != 5 {
		t.Fatalf("unexpected eth0 counter: %+v", devs[0])
	}
	if devs[1].Ifname != "br-lan.10" || devs[1].RXBytes != 500000 || devs[1].TXBytes != 750000 {
		t.Fatalf("unexpected br-lan.10 counter: %+v", devs[1])
	}
}

func TestParseProcLoadavgStatMeminfoUptimeTemp(t *testing.T) {
	l1, l5, l15 := ParseProcLoadavg("0.42 0.35 0.28 1/120 4567\n")
	if math.Abs(l1-0.42) > 0.001 || math.Abs(l5-0.35) > 0.001 || math.Abs(l15-0.28) > 0.001 {
		t.Fatalf("unexpected loadavg: %v %v %v", l1, l5, l15)
	}

	total, idle := ParseProcStatCPU("cpu  100 20 30 400 50 10 5 0 0 0\ncpu0 50 10 15 200 25 5 2 0 0 0\n")
	if total != 615 || idle != 450 {
		t.Fatalf("expected total=615 idle=450, got total=%d idle=%d", total, idle)
	}

	used, memTotal := ParseProcMeminfo("MemTotal:        524288 kB\nMemFree:         100000 kB\nMemAvailable:    262144 kB\n")
	if memTotal != 524288*1024 || used != (524288-262144)*1024 {
		t.Fatalf("unexpected meminfo with MemAvailable: used=%d total=%d", used, memTotal)
	}

	usedNoAvail, memTotal2 := ParseProcMeminfo("MemTotal:        1000 kB\nMemFree:          200 kB\nBuffers:          100 kB\nCached:           300 kB\n")
	if memTotal2 != 1000*1024 || usedNoAvail != 400*1024 {
		t.Fatalf("unexpected meminfo without MemAvailable: used=%d total=%d", usedNoAvail, memTotal2)
	}

	if up := ParseProcUptime("86412.75 12345.00\n"); up != 86412 {
		t.Fatalf("expected uptime 86412, got %d", up)
	}

	if temp := ParseThermalTemps("48500\n53200\n49100\n"); math.Abs(temp-53.2) > 0.01 {
		t.Fatalf("expected max thermal temp 53.2C, got %v", temp)
	}
}

func TestParseConntrackFlows(t *testing.T) {
	// Anonymized RFC 1918 + RFC 5737 TEST-NET-1/2 addresses
	raw := `ipv4     2 tcp      6 431999 ESTABLISHED src=192.0.2.10 dst=198.51.100.44 sport=51234 dport=443 packets=20 bytes=12000 src=198.51.100.44 dst=203.0.113.5 sport=443 dport=51234 packets=35 bytes=48000 [ASSURED] mark=0 use=2
ipv4     2 udp      17 29 src=192.0.2.11 dst=198.51.100.53 sport=40000 dport=53 packets=1 bytes=72 src=198.51.100.53 dst=203.0.113.5 sport=53 dport=40000 packets=1 bytes=140 mark=0 use=2
`
	flows := ParseConntrackFlows(raw)
	if len(flows) != 2 {
		t.Fatalf("expected 2 flows, got %d", len(flows))
	}
	if flows[0].Protocol != "tcp" || flows[0].State != "ESTABLISHED" || flows[0].SrcIP != "192.0.2.10" || flows[0].DstIP != "198.51.100.44" || flows[0].DstPort != 443 || flows[0].TXBytes != 12000 || flows[0].RXBytes != 48000 {
		t.Fatalf("unexpected tcp flow: %+v", flows[0])
	}
	if flows[1].Protocol != "udp" || flows[1].DstPort != 53 || flows[1].TXBytes != 72 || flows[1].RXBytes != 140 {
		t.Fatalf("unexpected udp flow: %+v", flows[1])
	}
}
