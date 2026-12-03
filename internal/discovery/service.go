package discovery

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jyeager/wrtpulse/internal/collector"
	"github.com/jyeager/wrtpulse/internal/store"
	"github.com/jyeager/wrtpulse/internal/topology"
)

// NodeRunResult summarizes one node's discovery outcome.
type NodeRunResult struct {
	NodeID        string                    `json:"node_id"`
	DisplayName   string                    `json:"display_name"`
	Status        string                    `json:"status"`
	Warnings      []string                  `json:"warnings"`
	Changes       []store.EnvironmentChange `json:"changes"`
	Error         string                    `json:"error,omitempty"`
	DurationMS    int64                     `json:"duration_ms"`
}

// Service coordinates OpenWRT node testing, discovery, topology inference,
// explicit SSH capability helpers, and optional periodic drift refresh.
type Service struct {
	store       *store.Store
	sshAdapter  *collector.SSHAdapter
	ubusAdapter *collector.UbusAdapter
	logger      *slog.Logger

	mu        sync.RWMutex
	snapshots map[string]collector.NodeSnapshot
}

// NewService constructs a discovery Service backed by SSH and ubus adapters.
func NewService(s *store.Store, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		store:       s,
		sshAdapter:  collector.NewSSHAdapter(),
		ubusAdapter: collector.NewUbusAdapter(),
		logger:      logger,
		snapshots:   make(map[string]collector.NodeSnapshot),
	}
}

func (svc *Service) adapterFor(node store.Node) collector.DiscoveryAdapter {
	if node.Transport == store.TransportUbus {
		return svc.ubusAdapter
	}
	return svc.sshAdapter
}

// TestNode tests connectivity and credentials against a registered node.
func (svc *Service) TestNode(ctx context.Context, nodeID string) (collector.TestResult, error) {
	node, err := svc.store.GetNode(ctx, nodeID)
	if err != nil {
		return collector.TestResult{}, err
	}
	creds, err := svc.store.GetNodeCredentials(ctx, nodeID)
	if err != nil {
		return collector.TestResult{}, err
	}
	return svc.adapterFor(node).TestConnection(ctx, node, creds)
}

// DiscoverNode discovers a single OpenWRT node, saves its facts/VLANs/DHCP/Wi-Fi,
// logs configuration drift, and reconciles inferred topology links.
func (svc *Service) DiscoverNode(ctx context.Context, nodeID string) (NodeRunResult, error) {
	started := time.Now()
	node, err := svc.store.GetNode(ctx, nodeID)
	if err != nil {
		return NodeRunResult{}, err
	}
	creds, err := svc.store.GetNodeCredentials(ctx, nodeID)
	if err != nil {
		return NodeRunResult{}, err
	}

	snap, err := svc.adapterFor(node).Discover(ctx, node, creds)
	if err != nil {
		_ = svc.store.MarkNodeDiscoveryError(ctx, nodeID, err.Error())
		_ = svc.store.RecordDiscoveryRun(ctx, nodeID, "error", "discovery failed", err.Error(), started)
		return NodeRunResult{
			NodeID:      node.ID,
			DisplayName: node.DisplayName,
			Status:      "error",
			Warnings:    []string{},
			Changes:     []store.EnvironmentChange{},
			Error:       err.Error(),
			DurationMS:  time.Since(started).Milliseconds(),
		}, err
	}

	ifaces := make([]store.DiscoveredInterface, 0, len(snap.Interfaces))
	for _, inf := range snap.Interfaces {
		ifaces = append(ifaces, store.DiscoveredInterface{
			Name:   inf.Name,
			Device: inf.Device,
			Proto:  inf.Proto,
			MAC:    inf.MAC,
			IPv4:   inf.IPv4,
			IPv6:   inf.IPv6,
			Up:     inf.Up,
		})
	}

	changes, err := svc.store.SaveNodeDiscovery(ctx, store.NodeDiscoveryPayload{
		NodeID:                node.ID,
		SSHHostKeyFingerprint: snap.SSHHostKeyFingerprint,
		Facts:                 snap.Facts,
		Interfaces:            ifaces,
		VLANs:                 snap.VLANs,
		DHCPServers:           snap.DHCPServers,
		DHCPPools:             snap.DHCPPools,
		WirelessRadios:        snap.WirelessRadios,
		WirelessVIFs:          snap.WirelessVIFs,
	})
	if err != nil {
		_ = svc.store.RecordDiscoveryRun(ctx, nodeID, "error", "save failed", err.Error(), started)
		return NodeRunResult{}, err
	}

	svc.mu.Lock()
	svc.snapshots[node.ID] = snap
	snapCopy := make(map[string]collector.NodeSnapshot, len(svc.snapshots))
	for k, v := range svc.snapshots {
		snapCopy[k] = v
	}
	svc.mu.Unlock()

	if nodes, listErr := svc.store.ListNodes(ctx); listErr == nil {
		inferred := topology.Infer(nodes, snapCopy)
		if recErr := svc.store.ReconcileInferredLinks(ctx, inferred); recErr != nil {
			svc.logger.Warn("failed to reconcile inferred topology links", "err", recErr)
		}
	}

	summary := fmt.Sprintf("Discovered %d VLANs, %d DHCP servers, %d Wi-Fi VIFs", len(snap.VLANs), len(snap.DHCPServers), len(snap.WirelessVIFs))
	_ = svc.store.RecordDiscoveryRun(ctx, nodeID, "ok", summary, "", started)

	warnings := snap.Warnings
	if warnings == nil {
		warnings = []string{}
	}
	if changes == nil {
		changes = []store.EnvironmentChange{}
	}
	return NodeRunResult{
		NodeID:      node.ID,
		DisplayName: node.DisplayName,
		Status:      "ok",
		Warnings:    warnings,
		Changes:     changes,
		DurationMS:  time.Since(started).Milliseconds(),
	}, nil
}

// DiscoverAll scans all registered OpenWRT nodes with bounded concurrency (max 4).
func (svc *Service) DiscoverAll(ctx context.Context) ([]NodeRunResult, error) {
	nodes, err := svc.store.ListNodes(ctx)
	if err != nil {
		return nil, err
	}
	results := make([]NodeRunResult, len(nodes))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup

	for i, n := range nodes {
		wg.Add(1)
		go func(idx int, node store.Node) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			res, _ := svc.DiscoverNode(ctx, node.ID)
			results[idx] = res
		}(i, n)
	}
	wg.Wait()
	return results, nil
}

// EnableConntrackAcct explicitly enables net.netfilter.nf_conntrack_acct=1 on an SSH node
// after user confirmation and updates cached node_facts.
func (svc *Service) EnableConntrackAcct(ctx context.Context, nodeID string, persist bool) error {
	node, err := svc.store.GetNode(ctx, nodeID)
	if err != nil {
		return err
	}
	if node.Transport != store.TransportSSH {
		return errors.New("automatic conntrack accounting setup requires SSH transport; run 'sysctl -w net.netfilter.nf_conntrack_acct=1' manually on ubus-only routers")
	}
	creds, err := svc.store.GetNodeCredentials(ctx, nodeID)
	if err != nil {
		return err
	}
	if err := svc.sshAdapter.EnableConntrackAcct(ctx, node, creds, persist); err != nil {
		return err
	}
	return svc.store.SetNodeConntrackAcct(ctx, nodeID, true)
}

// StartPeriodicRefresh runs optional background drift discovery when interval > 0.
func (svc *Service) StartPeriodicRefresh(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		return
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				svc.logger.Info("running scheduled environment drift refresh")
				if _, err := svc.DiscoverAll(ctx); err != nil {
					svc.logger.Warn("scheduled drift refresh failed", "err", err)
				}
			}
		}
	}()
}
