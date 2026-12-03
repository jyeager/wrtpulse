import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Alert,
  Box,
  Card,
  CardContent,
  Chip,
  CircularProgress,
  Divider,
  FormControlLabel,
  Paper,
  Stack,
  Switch,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Tooltip,
  Typography,
  useMediaQuery,
  useTheme,
} from '@mui/material';
import ShieldOutlinedIcon from '@mui/icons-material/ShieldOutlined';
import InfoOutlinedIcon from '@mui/icons-material/InfoOutlined';
import WifiIcon from '@mui/icons-material/Wifi';

import { api, EnvironmentSnapshot, OpenWRTNode, TopologyDevice, VLAN } from '../api/client';
import { useAuth } from '../context/AuthContext';
import { TopologyIconPreview, resolveTopologyIcon } from '../components/topologyIcons';
import { buildVLANColorMap } from '../components/vlanColors';

interface TopoDeviceEntry {
  device: TopologyDevice;
  ports: string[];
}

interface VLANCluster {
  vlanId: number;
  names: string[];
  subnets: string[];
  gateways: string[];
  trustedInternal: boolean;
  hasMixedTrust: boolean;
  nodeVLANs: VLAN[];
  topoDevices: TopoDeviceEntry[];
  ssidsByNode: Map<string, string[]>;
  allSSIDs: string[];
}

export function VLANsPage() {
  const theme = useTheme();
  const isMobile = useMediaQuery(theme.breakpoints.down('md'));
  const { auth } = useAuth();
  const canEdit = auth?.can_edit ?? false;

  const [env, setEnv] = useState<EnvironmentSnapshot | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [savingVLANId, setSavingVLANId] = useState<number | null>(null);

  const load = useCallback(async () => {
    try {
      setError(null);
      setEnv(await api.getEnvironment());
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load VLANs');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const handleToggleClusterTrust = async (cluster: VLANCluster) => {
    if (cluster.nodeVLANs.length === 0) return;
    const nextTrusted = !cluster.trustedInternal;
    setSavingVLANId(cluster.vlanId);
    try {
      await Promise.all(cluster.nodeVLANs.map((v) => api.updateVLANTrust(v.id, nextTrusted)));
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to update VLAN trust');
    } finally {
      setSavingVLANId(null);
    }
  };

  const nodesById = useMemo(
    () => new Map<string, OpenWRTNode>((env?.nodes ?? []).map((n) => [n.id, n])),
    [env?.nodes],
  );

  const clusters = useMemo<VLANCluster[]>(() => {
    const vlans = env?.vlans ?? [];
    const topoDevices = env?.topology_devices ?? [];
    const activeLinks = (env?.topology_links ?? []).filter((l) => !l.suppressed);
    const vifs = (env?.wireless_vifs ?? []).filter((v) => !v.disabled);

    const topoById = new Map(topoDevices.map((d) => [d.id, d]));

    // Collect every VLAN ID present across OpenWRT nodes, topology devices, and active links.
    const allVIDs = new Set<number>();
    for (const v of vlans) allVIDs.add(v.vlan_id);
    for (const d of topoDevices) for (const vid of d.vlan_ids) allVIDs.add(vid);
    for (const l of activeLinks) for (const vid of l.vlan_ids) allVIDs.add(vid);

    const sortedVIDs = [...allVIDs].sort((a, b) => a - b);

    return sortedVIDs.map((vid) => {
      const nodeVLANs = vlans
        .filter((v) => v.vlan_id === vid)
        .sort((a, b) => {
          const na = nodesById.get(a.node_id)?.display_name ?? a.node_id;
          const nb = nodesById.get(b.node_id)?.display_name ?? b.node_id;
          return na.localeCompare(nb);
        });

      const nameSet = new Set<string>();
      const subnetSet = new Set<string>();
      const gwSet = new Set<string>();
      let allTrusted = nodeVLANs.length > 0;
      let anyTrusted = false;

      for (const v of nodeVLANs) {
        const cleanName = v.name?.trim();
        if (cleanName && cleanName.toLowerCase() !== `vlan ${vid}`) nameSet.add(cleanName);
        if (v.subnet_cidr) subnetSet.add(v.subnet_cidr);
        if (v.gateway_ip) gwSet.add(v.gateway_ip);
        if (v.trusted_internal) anyTrusted = true;
        else allTrusted = false;
      }

      // Collect topology devices (dumb switches, MoCA adapters, wired devices) associated with this VLAN
      // either directly via device.vlan_ids or via an active link carrying this VLAN.
      const topoPortsById = new Map<string, Set<string>>();
      for (const d of topoDevices) {
        if (d.vlan_ids.includes(vid)) {
          if (!topoPortsById.has(d.id)) topoPortsById.set(d.id, new Set());
        }
      }
      for (const l of activeLinks) {
        if (!l.vlan_ids.includes(vid)) continue;
        if (l.source_kind === 'topology_device' && topoById.has(l.source_id)) {
          if (!topoPortsById.has(l.source_id)) topoPortsById.set(l.source_id, new Set());
          if (l.source_port) topoPortsById.get(l.source_id)!.add(l.source_port);
        }
        if (l.target_kind === 'topology_device' && topoById.has(l.target_id)) {
          if (!topoPortsById.has(l.target_id)) topoPortsById.set(l.target_id, new Set());
          if (l.target_port) topoPortsById.get(l.target_id)!.add(l.target_port);
        }
      }

      const topoEntries: TopoDeviceEntry[] = [...topoPortsById.entries()]
        .map(([id, ports]) => ({
          device: topoById.get(id)!,
          ports: [...ports].sort(),
        }))
        .sort((a, b) => a.device.name.localeCompare(b.device.name));

      // Collect Wi-Fi SSIDs bound to this VLAN (per node & overall).
      const ssidsByNode = new Map<string, string[]>();
      const allSSIDSet = new Set<string>();
      for (const vif of vifs) {
        if (vif.vlan_id !== vid || !vif.ssid?.trim()) continue;
        allSSIDSet.add(vif.ssid.trim());
        const existing = ssidsByNode.get(vif.node_id) ?? [];
        if (!existing.includes(vif.ssid.trim())) {
          ssidsByNode.set(vif.node_id, [...existing, vif.ssid.trim()].sort());
        }
      }

      return {
        vlanId: vid,
        names: [...nameSet],
        subnets: [...subnetSet],
        gateways: [...gwSet],
        trustedInternal: allTrusted,
        hasMixedTrust: anyTrusted && !allTrusted,
        nodeVLANs,
        topoDevices: topoEntries,
        ssidsByNode,
        allSSIDs: [...allSSIDSet].sort(),
      };
    });
  }, [env, nodesById]);

  const vlanColorMap = useMemo(
    () => buildVLANColorMap(clusters.map((c) => c.vlanId), theme.palette.mode),
    [clusters, theme.palette.mode],
  );

  if (loading) {
    return (
      <Box sx={{ display: 'flex', justifyContent: 'center', py: 6 }}>
        <CircularProgress />
      </Box>
    );
  }

  return (
    <Stack spacing={2.5}>
      <Box>
        <Typography variant="h5">VLAN Setups</Typography>
        <Typography variant="body2" color="text.secondary">
          Grouped by VLAN ID across all OpenWRT nodes, unmanaged/dumb infrastructure devices, wired devices, and Wi-Fi SSIDs.
        </Typography>
      </Box>

      <Alert severity="info" icon={<InfoOutlinedIcon fontSize="inherit" />} sx={{ borderRadius: 3 }}>
        <strong>What does Trusted Internal mean?</strong> Devices on a <strong>Trusted</strong> VLAN can view wrtpulse
        read-only from your LAN without logging in. Mark Guest or IoT VLANs as <strong>Untrusted</strong> so devices on
        those VLANs are treated like external visitors and must authenticate before seeing your dashboard.
      </Alert>

      {error && <Alert severity="error">{error}</Alert>}

      {clusters.length === 0 ? (
        <Card>
          <CardContent sx={{ textAlign: 'center', py: 5 }}>
            <Typography variant="h6" gutterBottom>
              No VLANs discovered yet
            </Typography>
            <Typography variant="body2" color="text.secondary">
              Add an OpenWRT node and click <strong>Discover</strong> to automatically collect DSA bridge VLANs and subnets.
            </Typography>
          </CardContent>
        </Card>
      ) : (
        <Stack spacing={2.5}>
          {clusters.map((cluster) => {
            const accent = vlanColorMap.get(cluster.vlanId) ?? theme.palette.primary.main;
            const totalDevices = cluster.nodeVLANs.length + cluster.topoDevices.length;
            const isSaving = savingVLANId === cluster.vlanId;

            return (
              <Card
                key={cluster.vlanId}
                variant="outlined"
                sx={{
                  borderRadius: 4,
                  borderLeft: `5px solid ${accent}`,
                }}
              >
                <CardContent>
                  <Stack spacing={2}>
                    {/* Cluster Header */}
                    <Stack
                      direction={{ xs: 'column', md: 'row' }}
                      justifyContent="space-between"
                      alignItems={{ xs: 'flex-start', md: 'center' }}
                      spacing={1.5}
                    >
                      <Box>
                        <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap" useFlexGap mb={0.5}>
                          <Chip
                            size="small"
                            label={`VLAN ${cluster.vlanId}`}
                            sx={{
                              bgcolor: accent,
                              color: '#ffffff',
                              fontWeight: 700,
                            }}
                          />
                          {cluster.names.length > 0 && (
                            <Typography variant="h6" component="span" fontWeight={600}>
                              {cluster.names.join(' / ')}
                            </Typography>
                          )}
                          <Chip
                            size="small"
                            variant="outlined"
                            label={`${totalDevices} device${totalDevices === 1 ? '' : 's'}`}
                          />
                          {cluster.allSSIDs.map((ssid) => (
                            <Chip
                              key={ssid}
                              size="small"
                              icon={<WifiIcon />}
                              label={ssid}
                              variant="outlined"
                              color="secondary"
                            />
                          ))}
                        </Stack>
                        <Typography variant="body2" color="text.secondary">
                          {cluster.subnets.length > 0
                            ? `Subnet: ${cluster.subnets.join(', ')}${cluster.gateways.length > 0 ? ` · Gateway: ${cluster.gateways.join(', ')}` : ''}`
                            : 'L2-only / Trunk VLAN (no L3 IP interface discovered)'}
                        </Typography>
                      </Box>

                      {/* Unified Per-VLAN Internal Trust Control */}
                      {cluster.nodeVLANs.length > 0 && (
                        <Tooltip title="Trusted: devices on this VLAN get read-only LAN access without login. Untrusted (e.g., Guest/IoT): authentication is required.">
                          <Stack direction="row" spacing={1} alignItems="center">
                            <Chip
                              size="small"
                              icon={<ShieldOutlinedIcon />}
                              label={
                                cluster.hasMixedTrust
                                  ? 'Mixed Trust'
                                  : cluster.trustedInternal
                                    ? 'Trusted Internal'
                                    : 'Untrusted (Login Required)'
                              }
                              color={cluster.trustedInternal ? 'success' : 'warning'}
                              variant="outlined"
                            />
                            <FormControlLabel
                              sx={{ m: 0 }}
                              control={
                                <Switch
                                  size="small"
                                  checked={cluster.trustedInternal}
                                  disabled={!canEdit || isSaving}
                                  onChange={() => void handleToggleClusterTrust(cluster)}
                                  inputProps={{ 'aria-label': `Toggle internal trust for VLAN ${cluster.vlanId}` }}
                                />
                              }
                              label=""
                            />
                          </Stack>
                        </Tooltip>
                      )}
                    </Stack>

                    <Divider />

                    {/* OpenWRT Nodes on this VLAN */}
                    {cluster.nodeVLANs.length > 0 && (
                      <Box>
                        <Typography variant="overline" color="text.secondary" display="block" mb={0.75}>
                          OpenWRT Nodes ({cluster.nodeVLANs.length})
                        </Typography>
                        {isMobile ? (
                          <Stack spacing={1.25}>
                            {cluster.nodeVLANs.map((v) => {
                              const node = nodesById.get(v.node_id);
                              const role = node?.role_override || node?.facts?.inferred_role || 'node';
                              const iconDef = resolveTopologyIcon(node?.icon, 'openwrt', role);
                              const nodeSSIDs = cluster.ssidsByNode.get(v.node_id) ?? [];
                              return (
                                <Paper key={v.id} variant="outlined" sx={{ p: 1.5, borderRadius: 2.5 }}>
                                  <Stack direction="row" spacing={1} alignItems="center" mb={0.5}>
                                    <TopologyIconPreview iconId={iconDef.id} color={theme.palette.primary.main} />
                                    <Typography variant="subtitle2" fontWeight={600}>
                                      {node?.display_name ?? v.node_id}
                                    </Typography>
                                    <Chip size="small" label={role.toUpperCase()} variant="outlined" />
                                  </Stack>
                                  <Typography variant="caption" color="text.secondary" display="block" mb={0.75}>
                                    {v.bridge_name ? `${v.bridge_name} · ` : ''}
                                    {v.subnet_cidr || 'L2 Trunk'}
                                    {v.gateway_ip ? ` · GW ${v.gateway_ip}` : ''}
                                  </Typography>
                                  <Stack direction="row" spacing={0.5} flexWrap="wrap" useFlexGap>
                                    {v.ports.map((p) => (
                                      <Chip
                                        key={p.port_name}
                                        size="small"
                                        label={`${p.port_name}:${p.tagged ? 'T' : 'U'}${p.pvid ? '*' : ''}`}
                                        color={p.tagged ? 'primary' : 'default'}
                                        variant="outlined"
                                      />
                                    ))}
                                    {nodeSSIDs.map((s) => (
                                      <Chip key={s} size="small" icon={<WifiIcon />} label={s} variant="outlined" color="secondary" />
                                    ))}
                                  </Stack>
                                </Paper>
                              );
                            })}
                          </Stack>
                        ) : (
                          <TableContainer component={Paper} variant="outlined" sx={{ borderRadius: 2.5 }}>
                            <Table size="small">
                              <TableHead>
                                <TableRow>
                                  <TableCell>Device</TableCell>
                                  <TableCell>Bridge / Interface</TableCell>
                                  <TableCell>Subnet / Gateway</TableCell>
                                  <TableCell>Ports (T=Tagged, U=Untagged, *=PVID)</TableCell>
                                </TableRow>
                              </TableHead>
                              <TableBody>
                                {cluster.nodeVLANs.map((v) => {
                                  const node = nodesById.get(v.node_id);
                                  const role = node?.role_override || node?.facts?.inferred_role || 'node';
                                  const iconDef = resolveTopologyIcon(node?.icon, 'openwrt', role);
                                  const nodeSSIDs = cluster.ssidsByNode.get(v.node_id) ?? [];
                                  return (
                                    <TableRow key={v.id} hover>
                                      <TableCell>
                                        <Stack direction="row" spacing={1} alignItems="center">
                                          <TopologyIconPreview iconId={iconDef.id} color={theme.palette.primary.main} />
                                          <Box>
                                            <Typography variant="body2" fontWeight={600}>
                                              {node?.display_name ?? v.node_id}
                                            </Typography>
                                            <Typography variant="caption" color="text.secondary">
                                              {role.toUpperCase()}
                                              {node?.host ? ` · ${node.host}` : ''}
                                            </Typography>
                                          </Box>
                                        </Stack>
                                      </TableCell>
                                      <TableCell>
                                        <Typography variant="body2">{v.interface_name || v.name || '—'}</Typography>
                                        {v.bridge_name && (
                                          <Typography variant="caption" color="text.secondary">
                                            {v.bridge_name}
                                          </Typography>
                                        )}
                                      </TableCell>
                                      <TableCell>
                                        <Typography variant="body2">{v.subnet_cidr || 'L2 Trunk'}</Typography>
                                        {v.gateway_ip && (
                                          <Typography variant="caption" color="text.secondary">
                                            GW {v.gateway_ip}
                                          </Typography>
                                        )}
                                      </TableCell>
                                      <TableCell>
                                        <Stack direction="row" spacing={0.5} flexWrap="wrap" useFlexGap>
                                          {v.ports.length === 0 && nodeSSIDs.length === 0 ? (
                                            <Typography variant="caption" color="text.secondary">
                                              —
                                            </Typography>
                                          ) : (
                                            <>
                                              {v.ports.map((p) => (
                                                <Chip
                                                  key={p.port_name}
                                                  size="small"
                                                  label={`${p.port_name}:${p.tagged ? 'T' : 'U'}${p.pvid ? '*' : ''}`}
                                                  color={p.tagged ? 'primary' : 'default'}
                                                  variant="outlined"
                                                />
                                              ))}
                                              {nodeSSIDs.map((s) => (
                                                <Chip
                                                  key={s}
                                                  size="small"
                                                  icon={<WifiIcon />}
                                                  label={s}
                                                  variant="outlined"
                                                  color="secondary"
                                                />
                                              ))}
                                            </>
                                          )}
                                        </Stack>
                                      </TableCell>
                                    </TableRow>
                                  );
                                })}
                              </TableBody>
                            </Table>
                          </TableContainer>
                        )}
                      </Box>
                    )}

                    {/* Unmanaged / Dumb & Wired Topology Devices Carrying This VLAN */}
                    {cluster.topoDevices.length > 0 && (
                      <Box>
                        <Typography variant="overline" color="text.secondary" display="block" mb={0.75}>
                          Unmanaged &amp; Wired Topology Devices ({cluster.topoDevices.length})
                        </Typography>
                        <Box
                          sx={{
                            display: 'grid',
                            gridTemplateColumns: { xs: '1fr', sm: 'repeat(2, 1fr)', lg: 'repeat(3, 1fr)' },
                            gap: 1.25,
                          }}
                        >
                          {cluster.topoDevices.map(({ device, ports }) => {
                            const iconDef = resolveTopologyIcon(device.icon, device.category, device.device_type);
                            const iconColor =
                              device.category === 'wired_endpoint'
                                ? theme.palette.secondary.main
                                : theme.palette.info.main;
                            return (
                              <Paper key={device.id} variant="outlined" sx={{ p: 1.5, borderRadius: 2.5 }}>
                                <Stack direction="row" spacing={1} alignItems="center" mb={0.5}>
                                  <TopologyIconPreview iconId={iconDef.id} color={iconColor} />
                                  <Box sx={{ minWidth: 0 }}>
                                    <Typography variant="body2" fontWeight={600} noWrap>
                                      {device.name}
                                    </Typography>
                                    <Typography variant="caption" color="text.secondary" noWrap display="block">
                                      {device.device_type.replace(/_/g, ' ')}
                                      {device.location ? ` · ${device.location}` : ''}
                                    </Typography>
                                  </Box>
                                </Stack>
                                {ports.length > 0 && (
                                  <Stack direction="row" spacing={0.5} flexWrap="wrap" useFlexGap mt={0.75}>
                                    {ports.map((p) => (
                                      <Chip key={p} size="small" label={p} variant="outlined" />
                                    ))}
                                  </Stack>
                                )}
                              </Paper>
                            );
                          })}
                        </Box>
                      </Box>
                    )}
                  </Stack>
                </CardContent>
              </Card>
            );
          })}
        </Stack>
      )}
    </Stack>
  );
}
