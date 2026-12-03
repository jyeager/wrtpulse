package collector

import "testing"

func TestDeviceParsers(t *testing.T) {
	iwRaw := `Station 02:aa:bb:cc:dd:01 (on phy1-ap0)
	inactive time:	420 ms
	rx bytes:	123456
	rx packets:	900
	tx bytes:	654321
	tx packets:	1200
	signal:  	-58 [-61, -62] dBm
	tx bitrate:	866.7 MBit/s VHT-MCS 9 80MHz short GI VHT-NSS 2
	rx bitrate:	780.0 MBit/s VHT-MCS 8 80MHz VHT-NSS 2
`
	stations := ParseIWStationDump("phy1-ap0", iwRaw)
	if len(stations) != 1 {
		t.Fatalf("stations len = %d, want 1", len(stations))
	}
	if stations[0].MAC != "02:aa:bb:cc:dd:01" || stations[0].SignalDBm != -58 || stations[0].RXBytes != 123456 || stations[0].TXRateMbps < 866 {
		t.Errorf("unexpected parsed station: %+v", stations[0])
	}

	leaseRaw := `1796340000 02:aa:bb:cc:dd:01 192.0.2.50 laptop-wifi 01:02:aa:bb:cc:dd:01
1796343600 02:aa:bb:cc:dd:02 192.0.2.51 * *
`
	leases := ParseDHCPLeases(leaseRaw)
	if len(leases) != 2 || leases[0].Hostname != "laptop-wifi" || leases[1].Hostname != "" {
		t.Fatalf("unexpected parsed leases: %+v", leases)
	}

	odhcpdRaw := `# br-lan 000100012c00000102aabbccdd01 1a2b3c4d laptop-wifi 1796340000 100 128 fd00::123/128 2001:db8::42/128
fd00::123 laptop-wifi
`
	v6Leases := ParseOdhcpdLeases(odhcpdRaw)
	if len(v6Leases) != 2 || v6Leases[0].MAC != "02:aa:bb:cc:dd:01" || v6Leases[1].IP != "2001:db8::42" {
		t.Fatalf("unexpected parsed odhcpd leases: %+v", v6Leases)
	}

	uciDHCP := `dhcp.@host[0]=host
dhcp.@host[0].name='nas-server'
dhcp.@host[0].mac='02:aa:bb:cc:dd:03'
dhcp.@host[0].ip='192.0.2.10'
`
	hosts := ParseUCIStaticHosts(uciDHCP)
	if len(hosts) != 1 || hosts[0].Name != "nas-server" || hosts[0].IP != "192.0.2.10" || len(hosts[0].MACs) != 1 {
		t.Fatalf("unexpected static hosts: %+v", hosts)
	}

	conntrackRaw := `ipv4     2 tcp      6 431999 ESTABLISHED src=192.0.2.50 dst=198.51.100.10 sport=54321 dport=443 packets=10 bytes=2000 src=198.51.100.10 dst=192.0.2.50 sport=443 dport=54321 packets=20 bytes=9000 [ASSURED]
ipv4     2 udp      17 10 src=198.51.100.20 dst=192.0.2.50 sport=53 dport=55555 packets=3 bytes=300 src=192.0.2.50 dst=198.51.100.20 sport=55555 dport=53 packets=2 bytes=150
`
	rxB, txB, rxP, txP := ParseConntrackBytesForIPs(conntrackRaw, map[string]bool{"192.0.2.50": true})
	if rxB != 9300 || txB != 2150 || rxP != 23 || txP != 12 {
		t.Errorf("conntrack sum = (rxB=%d txB=%d rxP=%d txP=%d), want (9300 2150 23 12)", rxB, txB, rxP, txP)
	}

	brctlRaw := `PORT br-lan 0x1 lan1
PORT br-lan 0x2 lan2
MAC br-lan 1 02:aa:bb:cc:dd:99 no
MAC br-lan 2 02:aa:bb:cc:dd:88 yes
`
	fdb := ParseBrctlFDB(brctlRaw)
	if len(fdb) != 2 || fdb[0].Port != "lan1" || fdb[0].Permanent || fdb[1].Port != "lan2" || !fdb[1].Permanent {
		t.Fatalf("unexpected ParseBrctlFDB result: %+v", fdb)
	}
}
