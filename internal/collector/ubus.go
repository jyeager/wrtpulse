package collector

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jyeager/wrtpulse/internal/store"
)

// UbusAdapter discovers OpenWRT nodes via LuCI's /ubus JSON-RPC HTTP/HTTPS API.
type UbusAdapter struct {
	Timeout time.Duration
}

// NewUbusAdapter constructs a UbusAdapter with sensible request timeouts.
func NewUbusAdapter() *UbusAdapter {
	return &UbusAdapter{Timeout: 12 * time.Second}
}

type ubusRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int    `json:"id"`
	Method  string `json:"method"`
	Params  []any  `json:"params"`
}

type ubusResponse struct {
	Result []json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (a *UbusAdapter) httpClient(node store.Node) *http.Client {
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: node.UseTLS && node.TLSSkipVerify, //nolint:gosec // Explicit per-node opt-in for OpenWRT self-signed uhttpd cert.
		},
	}
	return &http.Client{Timeout: a.Timeout, Transport: tr}
}

func (a *UbusAdapter) endpointURL(node store.Node) string {
	scheme := "http"
	defaultPort := 80
	if node.UseTLS {
		scheme = "https"
		defaultPort = 443
	}
	port := node.Port
	if port <= 0 {
		port = defaultPort
	}
	return fmt.Sprintf("%s://%s/ubus", scheme, net.JoinHostPort(node.Host, strconv.Itoa(port)))
}

func (a *UbusAdapter) call(ctx context.Context, client *http.Client, endpoint, sessionID, object, method string, args map[string]any) (json.RawMessage, error) {
	if args == nil {
		args = map[string]any{}
	}
	body, err := json.Marshal(ubusRequest{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "call",
		Params:  []any{sessionID, object, method, args},
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ubus %s.%s: %w", object, method, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ubus %s.%s HTTP %d", object, method, resp.StatusCode)
	}

	var parsed ubusResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, fmt.Errorf("decode ubus %s.%s response: %w", object, method, err)
	}
	if parsed.Error != nil {
		return nil, fmt.Errorf("ubus %s.%s error %d: %s", object, method, parsed.Error.Code, parsed.Error.Message)
	}
	if len(parsed.Result) == 0 {
		return nil, fmt.Errorf("ubus %s.%s returned empty result", object, method)
	}
	var code int
	if err := json.Unmarshal(parsed.Result[0], &code); err != nil {
		return nil, fmt.Errorf("ubus %s.%s invalid status code: %w", object, method, err)
	}
	if code != 0 {
		return nil, fmt.Errorf("ubus %s.%s returned code %d (permission denied or unavailable)", object, method, code)
	}
	if len(parsed.Result) < 2 {
		return json.RawMessage(`{}`), nil
	}
	return parsed.Result[1], nil
}

func (a *UbusAdapter) login(ctx context.Context, client *http.Client, endpoint string, creds store.NodeCredentials) (string, error) {
	user := creds.Username
	if user == "" {
		user = "root"
	}
	raw, err := a.call(ctx, client, endpoint, "00000000000000000000000000000000", "session", "login", map[string]any{
		"username": user,
		"password": creds.Password,
	})
	if err != nil {
		return "", fmt.Errorf("ubus login: %w", err)
	}
	var loginRes struct {
		UbusRPCSession string `json:"ubus_rpc_session"`
	}
	if err := json.Unmarshal(raw, &loginRes); err != nil {
		return "", fmt.Errorf("decode ubus session: %w", err)
	}
	if loginRes.UbusRPCSession == "" {
		return "", errors.New("ubus login returned empty session token")
	}
	return loginRes.UbusRPCSession, nil
}

// TestConnection verifies ubus JSON-RPC login and reads basic board info.
func (a *UbusAdapter) TestConnection(ctx context.Context, node store.Node, creds store.NodeCredentials) (TestResult, error) {
	start := time.Now()
	client := a.httpClient(node)
	endpoint := a.endpointURL(node)

	sid, err := a.login(ctx, client, endpoint, creds)
	if err != nil {
		return TestResult{Reachable: false, LatencyMS: time.Since(start).Milliseconds()}, err
	}

	res := TestResult{
		Reachable: true,
		LatencyMS: time.Since(start).Milliseconds(),
	}
	if raw, err := a.call(ctx, client, endpoint, sid, "system", "board", nil); err == nil {
		var facts store.NodeFacts
		if ParseSystemBoard(raw, &facts) == nil {
			res.Hostname = facts.Hostname
			res.Model = facts.Model
			res.ReleaseVersion = facts.ReleaseVersion
		}
	}
	return res, nil
}

// Discover queries standard read-only ubus RPC methods and records clear warnings
// for SSH-only L2 signals (bridge FDB / LLDP / sysctl) unavailable via default rpcd ACLs.
func (a *UbusAdapter) Discover(ctx context.Context, node store.Node, creds store.NodeCredentials) (NodeSnapshot, error) {
	client := a.httpClient(node)
	endpoint := a.endpointURL(node)

	sid, err := a.login(ctx, client, endpoint, creds)
	if err != nil {
		return NodeSnapshot{}, err
	}

	now := time.Now().UTC()
	snap := NodeSnapshot{
		NodeID: node.ID,
		Facts: store.NodeFacts{
			NodeID:       node.ID,
			MACAddresses: []string{},
			Warnings:     []string{},
			UpdatedAt:    now,
		},
	}

	addWarning := func(msg string) {
		snap.Warnings = append(snap.Warnings, msg)
		snap.Facts.Warnings = append(snap.Facts.Warnings, msg)
	}

	if raw, err := a.call(ctx, client, endpoint, sid, "system", "board", nil); err != nil {
		addWarning("ubus system.board unavailable: " + err.Error())
	} else if err := ParseSystemBoard(raw, &snap.Facts); err != nil {
		addWarning(err.Error())
	}

	if raw, err := a.call(ctx, client, endpoint, sid, "system", "info", nil); err == nil {
		_ = ParseSystemInfo(raw, &snap.Facts)
	}

	var observedDHCP []store.DHCPServer
	if raw, err := a.call(ctx, client, endpoint, sid, "network.interface", "dump", nil); err != nil {
		addWarning("ubus network.interface.dump unavailable: " + err.Error())
	} else if ifaces, obs, pErr := ParseNetworkInterfaceDump(raw); pErr != nil {
		addWarning(pErr.Error())
	} else {
		snap.Interfaces = ifaces
		observedDHCP = obs
	}

	if raw, err := a.call(ctx, client, endpoint, sid, "network.device", "status", nil); err == nil {
		if devMACs, allMACs, pErr := ParseNetworkDeviceStatus(raw); pErr == nil {
			snap.Facts.MACAddresses = allMACs
			for i := range snap.Interfaces {
				if m, ok := devMACs[snap.Interfaces[i].Device]; ok {
					snap.Interfaces[i].MAC = m
				}
			}
		}
	}

	// UCI network & dhcp via ubus uci.get -> flattened to UCI text format for shared parser reuse.
	netToVLAN := map[string]int{}
	if raw, err := a.call(ctx, client, endpoint, sid, "uci", "get", map[string]any{"config": "network"}); err == nil {
		snap.VLANs, netToVLAN = ParseUCINetwork(node.ID, ubusUCIToText("network", raw), snap.Interfaces)
	} else {
		addWarning("ubus uci.get(network) restricted; using interface-level VLAN fallback")
		snap.VLANs, netToVLAN = ParseUCINetwork(node.ID, "", snap.Interfaces)
	}

	if raw, err := a.call(ctx, client, endpoint, sid, "uci", "get", map[string]any{"config": "dhcp"}); err == nil {
		pools, servers := ParseUCIDHCP(node.ID, ubusUCIToText("dhcp", raw), netToVLAN, snap.Interfaces)
		snap.DHCPPools = pools
		snap.DHCPServers = append(snap.DHCPServers, servers...)
	}
	for i := range observedDHCP {
		observedDHCP[i].NodeID = node.ID
	}
	snap.DHCPServers = append(snap.DHCPServers, observedDHCP...)

	if raw, err := a.call(ctx, client, endpoint, sid, "network.wireless", "status", nil); err == nil {
		if radios, vifs, pErr := ParseWirelessStatus(node.ID, raw, netToVLAN); pErr == nil {
			snap.WirelessRadios = radios
			snap.WirelessVIFs = vifs
		}
	}

	if raw, err := a.call(ctx, client, endpoint, sid, "uci", "get", map[string]any{"config": "firewall"}); err == nil {
		if strings.Contains(ubusUCIToText("firewall", raw), ".flow_offloading='1'") {
			v := true
			snap.Facts.FlowOffloading = &v
		}
	}

	addWarning("ubus transport does not expose bridge FDB, LLDP, or sysctl capabilities; switch to SSH for full L2 topology and conntrack checks")
	snap.Facts.InferredRole = InferNodeRole(snap.Interfaces, snap.DHCPPools, snap.WirelessVIFs)
	return snap, nil
}

// ubusUCIToText converts `ubus call uci get '{"config":"..."}'` JSON into
// `uci show` line format so both SSH and ubus share one battle-tested parser.
func ubusUCIToText(cfgName string, raw json.RawMessage) string {
	var wrapper struct {
		Values map[string]map[string]any `json:"values"`
	}
	if err := json.Unmarshal(raw, &wrapper); err != nil {
		return ""
	}
	var b strings.Builder
	for secName, opts := range wrapper.Values {
		if typ, ok := opts[".type"].(string); ok {
			fmt.Fprintf(&b, "%s.%s=%s\n", cfgName, secName, typ)
		}
		for k, v := range opts {
			if strings.HasPrefix(k, ".") {
				continue
			}
			switch tv := v.(type) {
			case string:
				fmt.Fprintf(&b, "%s.%s.%s='%s'\n", cfgName, secName, k, tv)
			case []any:
				parts := make([]string, 0, len(tv))
				for _, item := range tv {
					parts = append(parts, fmt.Sprintf("'%v'", item))
				}
				fmt.Fprintf(&b, "%s.%s.%s=%s\n", cfgName, secName, k, strings.Join(parts, " "))
			default:
				fmt.Fprintf(&b, "%s.%s.%s='%v'\n", cfgName, secName, k, tv)
			}
		}
	}
	return b.String()
}
