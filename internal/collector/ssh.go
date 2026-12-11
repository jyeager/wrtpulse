package collector

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/jyeager/wrtpulse/internal/store"
)

var (
	sshPoolMu sync.Mutex
	sshPool   = map[string]*ssh.Client{}
)

// HostKeyMismatchError signals that an SSH node's host key fingerprint changed
// relative to the TOFU fingerprint pinned in SQLite.
type HostKeyMismatchError struct {
	Expected string
	Actual   string
}

func (e *HostKeyMismatchError) Error() string {
	return fmt.Sprintf("SSH host key fingerprint changed (expected %s, got %s)", e.Expected, e.Actual)
}

// SSHAdapter discovers OpenWRT nodes over SSH using strictly read-only commands.
type SSHAdapter struct {
	DialTimeout time.Duration
	CmdTimeout  time.Duration
}

// NewSSHAdapter returns an SSHAdapter with sensible homelab timeouts.
func NewSSHAdapter() *SSHAdapter {
	return &SSHAdapter{
		DialTimeout: 10 * time.Second,
		CmdTimeout:  12 * time.Second,
	}
}

func (a *SSHAdapter) dial(ctx context.Context, node store.Node, creds store.NodeCredentials) (*ssh.Client, string, error) {
	var authMethods []ssh.AuthMethod
	if creds.SSHKey != "" {
		signer, err := ssh.ParsePrivateKey([]byte(creds.SSHKey))
		if err != nil {
			return nil, "", fmt.Errorf("parse SSH private key: %w", err)
		}
		authMethods = append(authMethods, ssh.PublicKeys(signer))
	}
	if creds.Password != "" {
		authMethods = append(authMethods,
			ssh.Password(creds.Password),
			ssh.KeyboardInteractive(func(_, _ string, questions []string, _ []bool) ([]string, error) {
				answers := make([]string, len(questions))
				for i := range questions {
					answers[i] = creds.Password
				}
				return answers, nil
			}),
		)
	}
	if len(authMethods) == 0 {
		return nil, "", errors.New("no SSH password or private key configured for node")
	}

	var observedFP string
	hostKeyCallback := func(_ string, _ net.Addr, key ssh.PublicKey) error {
		observedFP = ssh.FingerprintSHA256(key)
		if node.SSHHostKeyFingerprint != "" && node.SSHHostKeyFingerprint != observedFP {
			return &HostKeyMismatchError{
				Expected: node.SSHHostKeyFingerprint,
				Actual:   observedFP,
			}
		}
		return nil
	}

	user := creds.Username
	if user == "" {
		user = node.Username
	}
	if user == "" {
		user = "root"
	}
	port := node.Port
	if port <= 0 {
		port = 22
	}

	sshCfg := &ssh.ClientConfig{
		User:            user,
		Auth:            authMethods,
		HostKeyCallback: hostKeyCallback,
		Timeout:         a.DialTimeout,
	}

	addr := net.JoinHostPort(node.Host, strconv.Itoa(port))
	dialer := &net.Dialer{Timeout: a.DialTimeout}
	rawConn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, "", fmt.Errorf("dial SSH %s: %w", addr, err)
	}

	c, chans, reqs, err := ssh.NewClientConn(rawConn, addr, sshCfg)
	if err != nil {
		_ = rawConn.Close()
		return nil, "", fmt.Errorf("SSH handshake %s: %w", addr, err)
	}
	return ssh.NewClient(c, chans, reqs), observedFP, nil
}

func (a *SSHAdapter) runCmd(ctx context.Context, client *ssh.Client, command string) (string, error) {
	sess, err := client.NewSession()
	if err != nil {
		return "", fmt.Errorf("new SSH session: %w", err)
	}
	defer func() { _ = sess.Close() }()

	var stdout, stderr bytes.Buffer
	sess.Stdout = &stdout
	sess.Stderr = &stderr

	cmdCtx, cancel := context.WithTimeout(ctx, a.CmdTimeout)
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- sess.Run(command)
	}()

	select {
	case <-cmdCtx.Done():
		_ = sess.Close()
		return "", fmt.Errorf("SSH command %q timed out: %w", command, cmdCtx.Err())
	case err := <-done:
		if err != nil {
			errMsg := strings.TrimSpace(stderr.String())
			if errMsg != "" {
				return stdout.String(), fmt.Errorf("%w: %s", err, errMsg)
			}
			return stdout.String(), err
		}
		return stdout.String(), nil
	}
}

// TestConnection verifies SSH reachability and returns board metadata + TOFU fingerprint.
func (a *SSHAdapter) TestConnection(ctx context.Context, node store.Node, creds store.NodeCredentials) (TestResult, error) {
	start := time.Now()
	client, fp, err := a.dial(ctx, node, creds)
	if err != nil {
		return TestResult{Reachable: false, LatencyMS: time.Since(start).Milliseconds()}, err
	}
	defer func() { _ = client.Close() }()

	res := TestResult{
		Reachable:             true,
		SSHHostKeyFingerprint: fp,
		LatencyMS:             time.Since(start).Milliseconds(),
	}
	if out, err := a.runCmd(ctx, client, "ubus call system board"); err == nil {
		var facts store.NodeFacts
		if ParseSystemBoard([]byte(out), &facts) == nil {
			res.Hostname = facts.Hostname
			res.Model = facts.Model
			res.ReleaseVersion = facts.ReleaseVersion
		}
	}
	return res, nil
}

// Discover executes strictly read-only OpenWRT commands over SSH to build a full NodeSnapshot.
func (a *SSHAdapter) Discover(ctx context.Context, node store.Node, creds store.NodeCredentials) (NodeSnapshot, error) {
	client, fp, err := a.dial(ctx, node, creds)
	if err != nil {
		return NodeSnapshot{}, err
	}
	defer func() { _ = client.Close() }()

	now := time.Now().UTC()
	snap := NodeSnapshot{
		NodeID:                node.ID,
		SSHHostKeyFingerprint: fp,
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

	if out, err := a.runCmd(ctx, client, "ubus call system board"); err != nil {
		addWarning("system board unavailable: " + err.Error())
	} else if err := ParseSystemBoard([]byte(out), &snap.Facts); err != nil {
		addWarning(err.Error())
	}

	if out, err := a.runCmd(ctx, client, "ubus call system info"); err == nil {
		_ = ParseSystemInfo([]byte(out), &snap.Facts)
	}

	var observedDHCP []store.DHCPServer
	if out, err := a.runCmd(ctx, client, "ubus call network.interface dump"); err != nil {
		addWarning("network.interface dump unavailable: " + err.Error())
	} else if ifaces, obs, pErr := ParseNetworkInterfaceDump([]byte(out)); pErr != nil {
		addWarning(pErr.Error())
	} else {
		snap.Interfaces = ifaces
		observedDHCP = obs
	}

	if out, err := a.runCmd(ctx, client, "ubus call network.device status"); err == nil {
		if devMACs, allMACs, pErr := ParseNetworkDeviceStatus([]byte(out)); pErr == nil {
			snap.Facts.MACAddresses = allMACs
			for i := range snap.Interfaces {
				if m, ok := devMACs[snap.Interfaces[i].Device]; ok {
					snap.Interfaces[i].MAC = m
				}
			}
		}
	}

	// VLANs via UCI network + live `bridge vlan show` enrichment.
	var netToVLAN map[string]int
	if out, err := a.runCmd(ctx, client, "uci show network"); err != nil {
		addWarning("uci show network unavailable: " + err.Error())
		snap.VLANs, netToVLAN = ParseUCINetwork(node.ID, "", snap.Interfaces)
	} else {
		snap.VLANs, netToVLAN = ParseUCINetwork(node.ID, out, snap.Interfaces)
	}

	if out, err := a.runCmd(ctx, client, "bridge vlan show"); err == nil {
		bridgePorts := ParseBridgeVLAN(out)
		for i := range snap.VLANs {
			if bp, ok := bridgePorts[snap.VLANs[i].VLANID]; ok {
				snap.VLANs[i].Ports = mergeVLANPorts(snap.VLANs[i].Ports, bp)
			}
		}
	}

	// DHCP pools + OpenWRT/relay/observed DHCP servers.
	if out, err := a.runCmd(ctx, client, "uci show dhcp"); err == nil {
		pools, servers := ParseUCIDHCP(node.ID, out, netToVLAN, snap.Interfaces)
		snap.DHCPPools = pools
		snap.DHCPServers = append(snap.DHCPServers, servers...)
	}
	for i := range observedDHCP {
		observedDHCP[i].NodeID = node.ID
	}
	snap.DHCPServers = append(snap.DHCPServers, observedDHCP...)

	// Wireless radios & VIFs + 802.11s/WDS mesh peer discovery.
	if out, err := a.runCmd(ctx, client, "ubus call network.wireless status"); err == nil {
		if radios, vifs, pErr := ParseWirelessStatus(node.ID, []byte(out), netToVLAN); pErr == nil {
			snap.WirelessRadios = radios
			snap.WirelessVIFs = vifs
		}
	}
	for _, vif := range snap.WirelessVIFs {
		if vif.Ifname != "" && (vif.Mode == "mesh" || vif.Mode == "wds" || vif.Mode == "sta") {
			if out, err := a.runCmd(ctx, client, "iw dev "+shellSafeIfname(vif.Ifname)+" station dump"); err == nil {
				snap.MeshPeers = append(snap.MeshPeers, ParseMeshStations(vif.Ifname, out)...)
			}
		}
	}

	// L2/L3 topology signals: FDB, ARP/NDP, routes, and optional LLDP.
	if out, err := a.runCmd(ctx, client, "bridge fdb show"); err == nil {
		snap.FDBEntries = ParseBridgeFDB(out)
	}
	if out, err := a.runCmd(ctx, client, "ip -j neigh show"); err == nil {
		snap.Neighbors = ParseIPNeighbors([]byte(out))
	}
	if out, err := a.runCmd(ctx, client, "ip -j route show"); err == nil {
		snap.Routes = ParseIPRoutes([]byte(out))
	}
	if out, err := a.runCmd(ctx, client, "command -v lldpctl >/dev/null 2>&1 && lldpctl -f json"); err == nil && strings.TrimSpace(out) != "" {
		snap.LLDPNeighbors = parseLLDPJSON([]byte(out))
	}

	// Telemetry capabilities (PRD 0001 + PRD 0002): nf_conntrack_acct & flow_offloading.
	if out, err := a.runCmd(ctx, client, "sysctl -n net.netfilter.nf_conntrack_acct"); err == nil {
		v := strings.TrimSpace(out) == "1"
		snap.Facts.NFConntrackAcct = &v
	}
	if out, err := a.runCmd(ctx, client, "uci -q get firewall.@defaults[0].flow_offloading"); err == nil {
		v := strings.TrimSpace(out) == "1"
		snap.Facts.FlowOffloading = &v
	}

	snap.Facts.InferredRole = InferNodeRole(snap.Interfaces, snap.DHCPPools, snap.WirelessVIFs)
	return snap, nil
}

// EnableConntrackAcct explicitly enables net.netfilter.nf_conntrack_acct=1 via SSH
// after user confirmation, optionally persisting across reboots in /etc/sysctl.d/99-wrtpulse.conf.
func (a *SSHAdapter) EnableConntrackAcct(ctx context.Context, node store.Node, creds store.NodeCredentials, persist bool) error {
	client, _, err := a.dial(ctx, node, creds)
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()

	if _, err := a.runCmd(ctx, client, "sysctl -w net.netfilter.nf_conntrack_acct=1"); err != nil {
		return fmt.Errorf("enable nf_conntrack_acct: %w", err)
	}
	if persist {
		const persistCmd = "mkdir -p /etc/sysctl.d && printf 'net.netfilter.nf_conntrack_acct=1\\n' > /etc/sysctl.d/99-wrtpulse.conf"
		if _, err := a.runCmd(ctx, client, persistCmd); err != nil {
			return fmt.Errorf("persist nf_conntrack_acct in /etc/sysctl.d/99-wrtpulse.conf: %w", err)
		}
	}
	out, err := a.runCmd(ctx, client, "sysctl -n net.netfilter.nf_conntrack_acct")
	if err != nil || strings.TrimSpace(out) != "1" {
		return fmt.Errorf("verify nf_conntrack_acct failed (output=%q, err=%v)", strings.TrimSpace(out), err)
	}
	return nil
}

// RunCommand executes a single command or POSIX shell script over SSH using a
// persistent per-host pooled connection (reconnecting automatically on drop) so
// frequent telemetry polls do not spam OpenWRT Dropbear auth/exit syslog lines.
func (a *SSHAdapter) RunCommand(ctx context.Context, node store.Node, creds store.NodeCredentials, command string) (string, error) {
	user := creds.Username
	if user == "" {
		user = node.Username
	}
	if user == "" {
		user = "root"
	}
	port := node.Port
	if port <= 0 {
		port = 22
	}
	poolKey := fmt.Sprintf("%s|%s:%d|%s", node.ID, node.Host, port, user)

	sshPoolMu.Lock()
	client := sshPool[poolKey]
	sshPoolMu.Unlock()

	if client != nil {
		out, err := a.runCmd(ctx, client, command)
		if err == nil {
			return out, nil
		}
		var exitErr *ssh.ExitError
		if errors.As(err, &exitErr) {
			return out, err
		}
		// Transport error / EOF: evict stale client and reconnect once.
		sshPoolMu.Lock()
		if sshPool[poolKey] == client {
			delete(sshPool, poolKey)
		}
		sshPoolMu.Unlock()
		_ = client.Close()
	}

	fresh, _, err := a.dial(ctx, node, creds)
	if err != nil {
		return "", err
	}
	sshPoolMu.Lock()
	if prev := sshPool[poolKey]; prev != nil && prev != fresh {
		_ = prev.Close()
	}
	sshPool[poolKey] = fresh
	sshPoolMu.Unlock()

	return a.runCmd(ctx, fresh, command)
}

func shellSafeIfname(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func parseLLDPJSON(raw []byte) []LLDPNeighbor {
	var payload struct {
		LLDP struct {
			Interface any `json:"interface"`
		} `json:"lldp"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil
	}
	// lldpctl -f json emits either an array of maps or a single map keyed by local interface name.
	var maps []map[string]any
	switch v := payload.LLDP.Interface.(type) {
	case []any:
		for _, item := range v {
			if m, ok := item.(map[string]any); ok {
				maps = append(maps, m)
			}
		}
	case map[string]any:
		maps = append(maps, v)
	}

	out := make([]LLDPNeighbor, 0)
	for _, m := range maps {
		for localPort, rawVal := range m {
			entry, ok := rawVal.(map[string]any)
			if !ok {
				continue
			}
			var n LLDPNeighbor
			n.LocalPort = localPort
			if chassis, ok := entry["chassis"].(map[string]any); ok {
				for sysName, cRaw := range chassis {
					n.RemoteSysName = sysName
					if cm, ok := cRaw.(map[string]any); ok {
						if idMap, ok := cm["id"].(map[string]any); ok {
							if val, ok := idMap["value"].(string); ok {
								n.RemoteChassis = normalizeMAC(val)
							}
						}
						switch mgmt := cm["mgmt-ip"].(type) {
						case string:
							n.RemoteMgmtIPs = append(n.RemoteMgmtIPs, mgmt)
						case []any:
							for _, ip := range mgmt {
								if s, ok := ip.(string); ok {
									n.RemoteMgmtIPs = append(n.RemoteMgmtIPs, s)
								}
							}
						}
					}
					break
				}
			}
			if portMap, ok := entry["port"].(map[string]any); ok {
				if idMap, ok := portMap["id"].(map[string]any); ok {
					if val, ok := idMap["value"].(string); ok {
						n.RemotePort = val
					}
				}
			}
			if n.RemoteSysName != "" || n.RemoteChassis != "" {
				out = append(out, n)
			}
		}
	}
	return out
}
