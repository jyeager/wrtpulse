package collector

import (
	"testing"

	"github.com/jyeager/wrtpulse/internal/store"
)

func TestParseSystemBoardAndInfo(t *testing.T) {
	boardJSON := []byte(`{
		"kernel": "6.6.63",
		"hostname": "gw-main",
		"model": "GL.iNet GL-MT6000",
		"board_name": "glinet,gl-mt6000",
		"release": {
			"target": "mediatek/filogic",
			"version": "24.10.0",
			"revision": "r28427-6df0e3d02a"
		}
	}`)
	infoJSON := []byte(`{"uptime": 86400}`)

	var facts store.NodeFacts
	if err := ParseSystemBoard(boardJSON, &facts); err != nil {
		t.Fatalf("ParseSystemBoard: %v", err)
	}
	if err := ParseSystemInfo(infoJSON, &facts); err != nil {
		t.Fatalf("ParseSystemInfo: %v", err)
	}
	if facts.Hostname != "gw-main" || facts.ReleaseVersion != "24.10.0" || facts.UptimeSec != 86400 {
		t.Fatalf("unexpected facts: %+v", facts)
	}
}

func TestParseUCINetworkVLANsDHCPAndWireless(t *testing.T) {
	ifaceDump := []byte(`{
		"interface": [
			{
				"interface": "wan",
				"up": true,
				"proto": "dhcp",
				"l3_device": "eth1",
				"ipv4-address": [{"address": "203.0.113.10", "mask": 24}],
				"route": [{"target": "0.0.0.0", "mask": 0, "nexthop": "203.0.113.1"}],
				"data": {"dhcpserver": "203.0.113.1"}
			},
			{
				"interface": "lan",
				"up": true,
				"proto": "static",
				"l3_device": "br-lan.10",
				"ipv4-address": [{"address": "192.0.2.1", "mask": 24}]
			},
			{
				"interface": "iot",
				"up": true,
				"proto": "static",
				"l3_device": "br-lan.20",
				"ipv4-address": [{"address": "198.51.100.1", "mask": 24}]
			}
		]
	}`)

	ifaces, obsDHCP, err := ParseNetworkInterfaceDump(ifaceDump)
	if err != nil {
		t.Fatalf("ParseNetworkInterfaceDump: %v", err)
	}
	if len(ifaces) != 3 {
		t.Fatalf("len(ifaces) = %d, want 3", len(ifaces))
	}
	if len(obsDHCP) != 1 || obsDHCP[0].ServerIP != "203.0.113.1" || obsDHCP[0].SourceType != "external_observed" {
		t.Fatalf("unexpected observed DHCP servers: %+v", obsDHCP)
	}

	uciNet := `
network.@bridge-vlan[0]=bridge-vlan
network.@bridge-vlan[0].device='br-lan'
network.@bridge-vlan[0].vlan='10'
network.@bridge-vlan[0].ports='lan1:u*' 'lan2:t'
network.@bridge-vlan[1]=bridge-vlan
network.@bridge-vlan[1].device='br-lan'
network.@bridge-vlan[1].vlan='20'
network.@bridge-vlan[1].ports='lan2:t' 'lan3:u*'
`
	vlans, netToVLAN := ParseUCINetwork("node_gw", uciNet, ifaces)
	if len(vlans) != 2 {
		t.Fatalf("len(vlans) = %d, want 2", len(vlans))
	}
	if vlans[0].VLANID != 10 || vlans[0].SubnetCIDR != "192.0.2.0/24" || len(vlans[0].Ports) != 2 {
		t.Errorf("unexpected VLAN 10: %+v", vlans[0])
	}
	if netToVLAN["lan"] != 10 || netToVLAN["iot"] != 20 {
		t.Errorf("unexpected netToVLAN: %+v", netToVLAN)
	}

	uciDHCP := `
dhcp.lan=dhcp
dhcp.lan.interface='lan'
dhcp.lan.start='100'
dhcp.lan.limit='150'
dhcp.lan.leasetime='12h'
dhcp.lan.dhcpv6='server'
dhcp.lan.ra='server'
dhcp.iot=dhcp
dhcp.iot.interface='iot'
dhcp.iot.ignore='1'
dhcp.@relay[0]=relay
dhcp.@relay[0].interface='iot'
dhcp.@relay[0].server_addr='198.51.100.53'
dhcp.@host[0]=host
dhcp.@host[0].name='nas'
`
	pools, dhcpServers := ParseUCIDHCP("node_gw", uciDHCP, netToVLAN, ifaces)
	if len(pools) != 2 {
		t.Fatalf("len(pools) = %d, want 2", len(pools))
	}
	if len(dhcpServers) != 2 {
		t.Fatalf("len(dhcpServers) = %d, want 2 (openwrt_managed + relay_target)", len(dhcpServers))
	}

	wirelessJSON := []byte(`{
		"radio0": {
			"disabled": false,
			"config": {"band": "5g", "channel": 36, "htmode": "HE80", "txpower": 20, "country": "US"},
			"interfaces": [
				{
					"ifname": "phy0-ap0",
					"config": {"ssid": "HomeNet", "mode": "ap", "encryption": "sae-mixed", "network": ["lan"], "ieee80211r": true, "macaddr": "02:00:00:00:01:10"}
				},
				{
					"ifname": "phy0-mesh0",
					"config": {"mode": "mesh", "mesh_id": "wrt-backhaul", "network": ["lan"], "macaddr": "02:00:00:00:01:11"}
				}
			]
		}
	}`)
	radios, vifs, err := ParseWirelessStatus("node_gw", wirelessJSON, netToVLAN)
	if err != nil {
		t.Fatalf("ParseWirelessStatus: %v", err)
	}
	if len(radios) != 1 || radios[0].Band != "5 GHz" || radios[0].ChannelWidth != "80 MHz" {
		t.Fatalf("unexpected radios: %+v", radios)
	}
	if len(vifs) != 2 || vifs[0].VLANID != 10 || vifs[1].MeshID != "wrt-backhaul" {
		t.Fatalf("unexpected vifs: %+v", vifs)
	}
}

func TestParseBridgeFDBAndMeshStations(t *testing.T) {
	fdbRaw := `
02:00:00:00:02:01 dev lan2 vlan 10 master br-lan
02:00:00:00:02:01 dev lan2 vlan 20 master br-lan
02:00:00:00:01:01 dev lan1 master br-lan permanent
`
	entries := ParseBridgeFDB(fdbRaw)
	if len(entries) != 3 {
		t.Fatalf("len(entries) = %d, want 3", len(entries))
	}
	if entries[0].Port != "lan2" || entries[0].VLANID != 10 || entries[0].Permanent {
		t.Errorf("unexpected fdb entry 0: %+v", entries[0])
	}
	if !entries[2].Permanent {
		t.Errorf("expected entry 2 permanent=true")
	}

	iwRaw := `Station 02:00:00:00:02:11 (on phy0-mesh0)
	inactive time:	120 ms
	signal:  	-58 dBm
`
	peers := ParseMeshStations("phy0-mesh0", iwRaw)
	if len(peers) != 1 || peers[0].PeerMAC != "02:00:00:00:02:11" || peers[0].SignalDBm != -58 {
		t.Fatalf("unexpected mesh peers: %+v", peers)
	}
}
