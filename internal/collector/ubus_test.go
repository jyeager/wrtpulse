package collector

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/jyeager/wrtpulse/internal/store"
)

func TestUbusAdapterTestAndDiscover(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req ubusRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		obj, _ := req.Params[1].(string)
		method, _ := req.Params[2].(string)
		args, _ := req.Params[3].(map[string]any)

		writeResult := func(payload any) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result":  []any{0, payload},
			})
		}

		switch obj + "." + method {
		case "session.login":
			writeResult(map[string]any{"ubus_rpc_session": "test-session-token"})
		case "system.board":
			writeResult(map[string]any{
				"hostname":   "ap-office",
				"model":      "Ubiquiti UniFi 6 Lite",
				"board_name": "ubnt,unifi-6-lite",
				"kernel":     "6.6.63",
				"release":    map[string]any{"target": "ramips/mt7621", "version": "24.10.0", "revision": "r1"},
			})
		case "system.info":
			writeResult(map[string]any{"uptime": 4200})
		case "network.interface.dump":
			writeResult(map[string]any{
				"interface": []any{
					map[string]any{
						"interface":    "lan",
						"up":           true,
						"proto":        "dhcp",
						"l3_device":    "br-lan.10",
						"ipv4-address": []any{map[string]any{"address": "192.0.2.2", "mask": 24}},
						"data":         map[string]any{"dhcpserver": "192.0.2.1"},
					},
				},
			})
		case "network.device.status":
			writeResult(map[string]any{
				"br-lan": map[string]any{"macaddr": "02:00:00:00:02:01"},
			})
		case "network.wireless.status":
			writeResult(map[string]any{
				"radio0": map[string]any{
					"disabled": false,
					"config":   map[string]any{"band": "5g", "channel": 44, "htmode": "HE80", "txpower": 18, "country": "US"},
					"interfaces": []any{
						map[string]any{
							"ifname": "phy0-ap0",
							"config": map[string]any{"ssid": "HomeNet", "mode": "ap", "encryption": "sae", "network": []any{"lan"}, "macaddr": "02:00:00:00:02:10"},
						},
					},
				},
			})
		case "uci.get":
			if args["config"] == "network" {
				writeResult(map[string]any{
					"values": map[string]any{
						"cfg01": map[string]any{".type": "bridge-vlan", "device": "br-lan", "vlan": "10", "ports": []any{"lan1:t"}},
					},
				})
				return
			}
			writeResult(map[string]any{"values": map[string]any{}})
		default:
			writeResult(map[string]any{})
		}
	}))
	defer srv.Close()

	host, portStr, _ := net.SplitHostPort(srv.Listener.Addr().String())
	port, _ := strconv.Atoi(portStr)
	node := store.Node{
		ID:        "node_ap",
		Host:      host,
		Port:      port,
		Transport: store.TransportUbus,
	}
	creds := store.NodeCredentials{Username: "root", Password: "pw"}

	adapter := NewUbusAdapter()
	testRes, err := adapter.TestConnection(context.Background(), node, creds)
	if err != nil {
		t.Fatalf("TestConnection: %v", err)
	}
	if !testRes.Reachable || testRes.Hostname != "ap-office" {
		t.Fatalf("unexpected TestResult: %+v", testRes)
	}

	snap, err := adapter.Discover(context.Background(), node, creds)
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if snap.Facts.Hostname != "ap-office" || snap.Facts.InferredRole != "ap" {
		t.Errorf("unexpected facts: %+v", snap.Facts)
	}
	if len(snap.VLANs) != 1 || snap.VLANs[0].VLANID != 10 {
		t.Errorf("unexpected vlans: %+v", snap.VLANs)
	}
	if len(snap.WirelessVIFs) != 1 || snap.WirelessVIFs[0].SSID != "HomeNet" {
		t.Errorf("unexpected wireless vifs: %+v", snap.WirelessVIFs)
	}
	if len(snap.DHCPServers) != 1 || snap.DHCPServers[0].ServerIP != "192.0.2.1" {
		t.Errorf("unexpected observed dhcp servers: %+v", snap.DHCPServers)
	}
	if len(snap.Warnings) == 0 {
		t.Error("expected capability warning for ubus transport")
	}
}
