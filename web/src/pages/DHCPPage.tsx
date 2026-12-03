import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Alert,
  Box,
  Card,
  CardContent,
  Chip,
  CircularProgress,
  Divider,
  Paper,
  Stack,
  Switch,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Typography,
  useMediaQuery,
  useTheme,
} from '@mui/material';
import WarningAmberOutlinedIcon from '@mui/icons-material/WarningAmberOutlined';

import { api, DHCPPool, DHCPServer, EnvironmentSnapshot, OpenWRTNode } from '../api/client';
import { useAuth } from '../context/AuthContext';
import { TopologyIconPreview, resolveTopologyIcon } from '../components/topologyIcons';
import { buildVLANColorMap } from '../components/vlanColors';

interface CorrelatedIPBinding {
  serverIP: string;
  sourceType: 'openwrt_managed' | 'relay_target' | 'external_observed' | string;
  servingNodeId?: string;
  vlanId?: number;
  subnetCIDR: string;
  expected: boolean;
  observedBy: string[];
  pool?: DHCPPool;
  rawRecords: DHCPServer[];
}

interface DHCPServerGroup {
  key: string;
  title: string;
  subtitle: string;
  sourceType: 'openwrt_managed' | 'relay_target' | 'external_observed' | string;
  servingNode?: OpenWRTNode;
  bindings: CorrelatedIPBinding[];
  allExpected: boolean;
}

function sourcePriority(src: string): number {
  switch (src) {
    case 'openwrt_managed':
      return 3;
    case 'relay_target':
      return 2;
    case 'external_observed':
      return 1;
    default:
      return 0;
  }
}

function sourceLabel(src: string): string {
  switch (src) {
    case 'openwrt_managed':
      return 'OpenWRT Managed';
    case 'relay_target':
      return 'DHCP Relay Target';
    case 'external_observed':
      return 'External / Upstream';
    default:
      return src.replace(/_/g, ' ');
  }
}

export function DHCPPage() {
  const theme = useTheme();
  const isMobile = useMediaQuery(theme.breakpoints.down('md'));
  const { auth } = useAuth();
  const canEdit = auth?.can_edit ?? false;

  const [env, setEnv] = useState<EnvironmentSnapshot | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [savingKey, setSavingKey] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      setError(null);
      setEnv(await api.getEnvironment());
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load DHCP data');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const handleToggleBindingExpected = async (binding: CorrelatedIPBinding) => {
    const nextExpected = !binding.expected;
    setSavingKey(binding.serverIP);
    try {
      await Promise.all(
        binding.rawRecords.map((srv) => api.updateDHCPServer(srv.id, nextExpected, srv.notes ?? '')),
      );
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to update DHCP server');
    } finally {
      setSavingKey(null);
    }
  };

  const nodesById = useMemo(
    () => new Map<string, OpenWRTNode>((env?.nodes ?? []).map((n) => [n.id, n])),
    [env?.nodes],
  );

  const pools = env?.dhcp_pools ?? [];
  const servers = env?.dhcp_servers ?? [];

  const vlanColorMap = useMemo(() => {
    const set = new Set<number>();
    for (const v of env?.vlans ?? []) set.add(v.vlan_id);
    for (const l of env?.topology_links ?? []) {
      if (!l.suppressed) for (const vid of l.vlan_ids) set.add(vid);
    }
    for (const d of env?.topology_devices ?? []) for (const vid of d.vlan_ids) set.add(vid);
    for (const s of servers) if (s.vlan_id) set.add(s.vlan_id);
    for (const p of pools) if (p.vlan_id) set.add(p.vlan_id);
    return buildVLANColorMap([...set].sort((a, b) => a - b), theme.palette.mode);
  }, [env?.vlans, env?.topology_links, env?.topology_devices, servers, pools, theme.palette.mode]);

  const { serverGroups, conflictSubnets, unexpectedBindingsCount } = useMemo(() => {
    // Map gateway IPs and node management hosts to OpenWRT node IDs so even external_observed rows
    // can be attributed to the exact OpenWRT node serving them.
    const nodeByIP = new Map<string, string>();
    const vlanBySubnet = new Map<string, number>();
    for (const n of env?.nodes ?? []) {
      if (n.host) nodeByIP.set(n.host.trim(), n.id);
    }
    for (const v of env?.vlans ?? []) {
      if (v.gateway_ip) nodeByIP.set(v.gateway_ip.trim(), v.node_id);
      if (v.subnet_cidr && !vlanBySubnet.has(v.subnet_cidr)) {
        vlanBySubnet.set(v.subnet_cidr, v.vlan_id);
      }
    }

    // Index enabled OpenWRT DHCP pools by (node_id, vlan_id) to enrich served IP rows.
    const enabledPoolByNodeVLAN = new Map<string, DHCPPool>();
    for (const p of pools) {
      if (p.enabled && p.vlan_id) {
        enabledPoolByNodeVLAN.set(`${p.node_id}|${p.vlan_id}`, p);
      }
    }

    // Step 1: Correlate all dhcp_servers rows by server_ip.
    const byIP = new Map<string, DHCPServer[]>();
    for (const srv of servers) {
      const ip = srv.server_ip.trim();
      if (!ip) continue;
      byIP.set(ip, [...(byIP.get(ip) ?? []), srv]);
    }

    const bindings: CorrelatedIPBinding[] = [];
    for (const [serverIP, records] of byIP.entries()) {
      let bestSource = records[0].source_type;
      let servingNodeId: string | undefined;
      let vlanId: number | undefined;
      let subnetCIDR = '';
      let allExpected = true;
      const observedSet = new Set<string>();

      for (const r of records) {
        if (sourcePriority(r.source_type) > sourcePriority(bestSource)) {
          bestSource = r.source_type;
        }
        if (r.source_type === 'openwrt_managed' && r.node_id) {
          servingNodeId = r.node_id;
        }
        if (!vlanId && r.vlan_id) {
          vlanId = r.vlan_id;
        }
        if (!subnetCIDR && r.subnet_cidr) {
          subnetCIDR = r.subnet_cidr;
        }
        if (!r.expected) {
          allExpected = false;
        }
        if (r.source_type === 'external_observed' && r.node_id) {
          const nName = nodesById.get(r.node_id)?.display_name ?? r.node_id;
          observedSet.add(nName);
        } else if (r.source_type === 'relay_target' && r.node_id) {
          const nName = nodesById.get(r.node_id)?.display_name ?? r.node_id;
          observedSet.add(`${nName} (relay)`);
        }
      }

      if (!servingNodeId && nodeByIP.has(serverIP)) {
        servingNodeId = nodeByIP.get(serverIP);
        if (bestSource === 'external_observed') {
          bestSource = 'openwrt_managed';
        }
      }
      if (!vlanId && subnetCIDR && vlanBySubnet.has(subnetCIDR)) {
        vlanId = vlanBySubnet.get(subnetCIDR);
      }

      // Remove the serving node itself from "Observed by" peers.
      if (servingNodeId) {
        const selfName = nodesById.get(servingNodeId)?.display_name;
        if (selfName) observedSet.delete(selfName);
      }

      const pool =
        servingNodeId && vlanId ? enabledPoolByNodeVLAN.get(`${servingNodeId}|${vlanId}`) : undefined;

      bindings.push({
        serverIP,
        sourceType: bestSource,
        servingNodeId,
        vlanId,
        subnetCIDR,
        expected: allExpected,
        observedBy: [...observedSet].sort((a, b) => a.localeCompare(b)),
        pool,
        rawRecords: records,
      });
    }

    // Step 2: Detect real multi-server subnet conflicts using DISTINCT server_ips per subnet.
    const distinctIPsBySubnet = new Map<string, Set<string>>();
    for (const b of bindings) {
      if (!b.subnetCIDR) continue;
      if (!distinctIPsBySubnet.has(b.subnetCIDR)) distinctIPsBySubnet.set(b.subnetCIDR, new Set());
      distinctIPsBySubnet.get(b.subnetCIDR)!.add(b.serverIP);
    }
    const conflicts = [...distinctIPsBySubnet.entries()]
      .filter(([, ips]) => ips.size > 1)
      .map(([sub]) => sub)
      .sort();

    // Step 3: Group correlated bindings by DHCP server (OpenWRT serving node when known, otherwise by server IP).
    const groupedMap = new Map<string, CorrelatedIPBinding[]>();
    for (const b of bindings) {
      const gKey = b.servingNodeId ? `node:${b.servingNodeId}` : `ip:${b.serverIP}`;
      groupedMap.set(gKey, [...(groupedMap.get(gKey) ?? []), b]);
    }

    const groups: DHCPServerGroup[] = [...groupedMap.entries()].map(([gKey, list]) => {
      const sortedBindings = [...list].sort((a, b) => {
        const va = a.vlanId ?? 99999;
        const vb = b.vlanId ?? 99999;
        if (va !== vb) return va - vb;
        return a.serverIP.localeCompare(b.serverIP);
      });
      const servingNode = gKey.startsWith('node:')
        ? nodesById.get(gKey.slice('node:'.length))
        : undefined;
      const primarySource = sortedBindings.reduce(
        (best, b) => (sourcePriority(b.sourceType) > sourcePriority(best) ? b.sourceType : best),
        sortedBindings[0].sourceType,
      );
      const allExpected = sortedBindings.every((b) => b.expected);
      const allObservers = new Set<string>();
      for (const b of sortedBindings) for (const obs of b.observedBy) allObservers.add(obs);

      const title = servingNode ? servingNode.display_name : sortedBindings[0].serverIP;
      const subtitle = servingNode
        ? `Served by OpenWRT node ${servingNode.display_name} (${servingNode.host}) · ${sortedBindings.length} subnet${sortedBindings.length === 1 ? '' : 's'}${
            allObservers.size > 0 ? ` · Observed by ${[...allObservers].sort().join(', ')}` : ''
          }`
        : `${sourceLabel(primarySource)}${
            allObservers.size > 0 ? ` · Observed on ${[...allObservers].sort().join(', ')}` : ''
          }`;

      return {
        key: gKey,
        title,
        subtitle,
        sourceType: primarySource,
        servingNode,
        bindings: sortedBindings,
        allExpected,
      };
    });

    // Sort OpenWRT-hosted servers first, then relay, then external/upstream.
    groups.sort((a, b) => {
      const pDiff = sourcePriority(b.sourceType) - sourcePriority(a.sourceType);
      if (pDiff !== 0) return pDiff;
      return a.title.localeCompare(b.title);
    });

    const unexpectedCount = bindings.filter((b) => !b.expected).length;
    return {
      serverGroups: groups,
      conflictSubnets: conflicts,
      unexpectedBindingsCount: unexpectedCount,
    };
  }, [env?.nodes, env?.vlans, servers, pools, nodesById]);

  if (loading) {
    return (
      <Box sx={{ display: 'flex', justifyContent: 'center', py: 6 }}>
        <CircularProgress />
      </Box>
    );
  }

  return (
    <Stack spacing={3}>
      <Box>
        <Typography variant="h5">DHCP Servers &amp; Pools</Typography>
        <Typography variant="body2" color="text.secondary">
          Correlated by server IP and grouped by DHCP server across OpenWRT nodes, upstream leases, and configured pools.
        </Typography>
      </Box>

      {error && <Alert severity="error">{error}</Alert>}

      {unexpectedBindingsCount > 0 && (
        <Alert severity="error" icon={<WarningAmberOutlinedIcon />}>
          {unexpectedBindingsCount} unexpected (potential rogue) DHCP server IP(s) flagged.
        </Alert>
      )}
      {conflictSubnets.length > 0 && (
        <Alert severity="warning">
          Multiple distinct DHCP server IPs detected on subnet(s): {conflictSubnets.join(', ')}.
        </Alert>
      )}

      {/* Correlated & Grouped DHCP Servers */}
      <Box>
        <Typography variant="h6" gutterBottom>
          DHCP Servers ({serverGroups.length})
        </Typography>
        {serverGroups.length === 0 ? (
          <Card>
            <CardContent sx={{ py: 4, textAlign: 'center' }}>
              <Typography variant="body2" color="text.secondary">
                No DHCP servers detected yet. Run node discovery to inspect OpenWRT DHCP configs and upstream leases.
              </Typography>
            </CardContent>
          </Card>
        ) : (
          <Stack spacing={2.5}>
            {serverGroups.map((group) => {
              const role = group.servingNode?.role_override || group.servingNode?.facts?.inferred_role || 'gateway';
              const iconDef = group.servingNode
                ? resolveTopologyIcon(group.servingNode.icon, 'openwrt', role)
                : resolveTopologyIcon('server', 'infrastructure', 'dhcp_dns_server');
              const accent = !group.allExpected
                ? theme.palette.error.main
                : group.servingNode
                  ? theme.palette.primary.main
                  : theme.palette.info.main;

              return (
                <Card
                  key={group.key}
                  variant="outlined"
                  sx={{
                    borderRadius: 4,
                    borderLeft: `5px solid ${accent}`,
                  }}
                >
                  <CardContent>
                    <Stack spacing={2}>
                      {/* Server Group Header */}
                      <Stack
                        direction={{ xs: 'column', md: 'row' }}
                        justifyContent="space-between"
                        alignItems={{ xs: 'flex-start', md: 'center' }}
                        spacing={1}
                      >
                        <Box>
                          <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap" useFlexGap mb={0.5}>
                            <TopologyIconPreview iconId={iconDef.id} size={22} color={accent} />
                            <Typography variant="h6" component="span" fontWeight={600}>
                              {group.title}
                            </Typography>
                            <Chip
                              size="small"
                              label={sourceLabel(group.sourceType)}
                              color={group.servingNode ? 'primary' : 'default'}
                              variant="outlined"
                            />
                            {group.servingNode && (
                              <Chip size="small" label={`Serving Node: ${group.servingNode.display_name}`} variant="outlined" />
                            )}
                            {!group.allExpected && (
                              <Chip size="small" color="error" variant="outlined" label="Unexpected IP Flagged" />
                            )}
                          </Stack>
                          <Typography variant="body2" color="text.secondary">
                            {group.subtitle}
                          </Typography>
                        </Box>
                      </Stack>

                      <Divider />

                      {/* Correlated Server IP / Subnet Bindings */}
                      {isMobile ? (
                        <Stack spacing={1.25}>
                          {group.bindings.map((b) => (
                            <Paper key={b.serverIP} variant="outlined" sx={{ p: 1.5, borderRadius: 2.5 }}>
                              <Stack direction="row" justifyContent="space-between" alignItems="center" mb={0.5}>
                                <Typography variant="subtitle2" fontWeight={600}>
                                  {b.serverIP}
                                </Typography>
                                <Switch
                                  size="small"
                                  checked={b.expected}
                                  disabled={!canEdit || savingKey === b.serverIP}
                                  onChange={() => void handleToggleBindingExpected(b)}
                                  inputProps={{ 'aria-label': `Mark DHCP server ${b.serverIP} expected` }}
                                />
                              </Stack>
                              <Stack direction="row" spacing={0.5} flexWrap="wrap" useFlexGap mb={0.75}>
                                {b.vlanId && (
                                  <Chip
                                    size="small"
                                    label={`VLAN ${b.vlanId}`}
                                    sx={{
                                      bgcolor: vlanColorMap.get(b.vlanId) ?? theme.palette.primary.main,
                                      color: '#ffffff',
                                      fontWeight: 600,
                                    }}
                                  />
                                )}
                                {b.subnetCIDR && <Chip size="small" variant="outlined" label={b.subnetCIDR} />}
                                <Chip
                                  size="small"
                                  label={b.expected ? 'Expected' : 'Unexpected'}
                                  color={b.expected ? 'success' : 'error'}
                                  variant="outlined"
                                />
                              </Stack>
                              {b.pool && (
                                <Typography variant="caption" color="text.secondary" display="block">
                                  Pool ({b.pool.interface_name}): start {b.pool.start_offset}, limit {b.pool.limit_count}
                                  {b.pool.lease_time ? ` · ${b.pool.lease_time}` : ''}
                                </Typography>
                              )}
                              {b.observedBy.length > 0 && (
                                <Typography variant="caption" color="text.secondary" display="block">
                                  Observed by: {b.observedBy.join(', ')}
                                </Typography>
                              )}
                            </Paper>
                          ))}
                        </Stack>
                      ) : (
                        <TableContainer component={Paper} variant="outlined" sx={{ borderRadius: 2.5 }}>
                          <Table size="small">
                            <TableHead>
                              <TableRow>
                                <TableCell>Server IP</TableCell>
                                <TableCell>VLAN / Subnet</TableCell>
                                <TableCell>Pool &amp; Lease</TableCell>
                                <TableCell>Observed By</TableCell>
                                <TableCell align="right">Expected</TableCell>
                              </TableRow>
                            </TableHead>
                            <TableBody>
                              {group.bindings.map((b) => (
                                <TableRow key={b.serverIP} hover>
                                  <TableCell>
                                    <Typography variant="body2" fontWeight={600}>
                                      {b.serverIP}
                                    </Typography>
                                    {b.pool && (
                                      <Typography variant="caption" color="text.secondary">
                                        interface {b.pool.interface_name}
                                      </Typography>
                                    )}
                                  </TableCell>
                                  <TableCell>
                                    <Stack direction="row" spacing={0.75} alignItems="center" flexWrap="wrap" useFlexGap>
                                      {b.vlanId && (
                                        <Chip
                                          size="small"
                                          label={`VLAN ${b.vlanId}`}
                                          sx={{
                                            bgcolor: vlanColorMap.get(b.vlanId) ?? theme.palette.primary.main,
                                            color: '#ffffff',
                                            fontWeight: 600,
                                          }}
                                        />
                                      )}
                                      <Typography variant="body2" color={b.subnetCIDR ? 'text.primary' : 'text.secondary'}>
                                        {b.subnetCIDR || '—'}
                                      </Typography>
                                    </Stack>
                                  </TableCell>
                                  <TableCell>
                                    {b.pool ? (
                                      <>
                                        <Typography variant="body2">
                                          start {b.pool.start_offset}, limit {b.pool.limit_count}
                                          {b.pool.lease_time ? ` · ${b.pool.lease_time}` : ''}
                                        </Typography>
                                        <Typography variant="caption" color="text.secondary">
                                          DHCPv6: {b.pool.dhcpv6_mode || 'off'} · RA: {b.pool.ra_mode || 'off'}
                                        </Typography>
                                      </>
                                    ) : (
                                      <Typography variant="caption" color="text.secondary">
                                        {group.servingNode ? 'OpenWRT managed' : 'External / upstream'}
                                      </Typography>
                                    )}
                                  </TableCell>
                                  <TableCell>
                                    {b.observedBy.length > 0 ? (
                                      <Stack direction="row" spacing={0.5} flexWrap="wrap" useFlexGap>
                                        {b.observedBy.map((obs) => (
                                          <Chip key={obs} size="small" variant="outlined" label={obs} />
                                        ))}
                                      </Stack>
                                    ) : (
                                      <Typography variant="caption" color="text.secondary">
                                        {group.servingNode ? 'Local config' : '—'}
                                      </Typography>
                                    )}
                                  </TableCell>
                                  <TableCell align="right">
                                    <Chip
                                      size="small"
                                      label={b.expected ? 'Expected' : 'Unexpected'}
                                      color={b.expected ? 'success' : 'error'}
                                      variant="outlined"
                                      sx={{ mr: 1 }}
                                    />
                                    <Switch
                                      size="small"
                                      checked={b.expected}
                                      disabled={!canEdit || savingKey === b.serverIP}
                                      onChange={() => void handleToggleBindingExpected(b)}
                                      inputProps={{ 'aria-label': `Mark DHCP server ${b.serverIP} expected` }}
                                    />
                                  </TableCell>
                                </TableRow>
                              ))}
                            </TableBody>
                          </Table>
                        </TableContainer>
                      )}
                    </Stack>
                  </CardContent>
                </Card>
              );
            })}
          </Stack>
        )}
      </Box>

      {/* OpenWRT DHCP Pools (including ignored interfaces on APs/mesh nodes) */}
      <Box>
        <Typography variant="h6" gutterBottom>
          OpenWRT DHCP Interface Configs ({pools.length})
        </Typography>
        <Typography variant="caption" color="text.secondary" display="block" mb={1}>
          Interfaces marked <strong>Ignored</strong> have OpenWRT DHCP disabled (<code>option ignore &apos;1&apos;</code>) and do not serve leases.
        </Typography>
        {pools.length === 0 ? (
          <Card>
            <CardContent sx={{ py: 3, textAlign: 'center' }}>
              <Typography variant="body2" color="text.secondary">
                No OpenWRT DHCP pools discovered yet.
              </Typography>
            </CardContent>
          </Card>
        ) : (
          <TableContainer component={Paper} variant="outlined" sx={{ borderRadius: 4 }}>
            <Table size="small">
              <TableHead>
                <TableRow>
                  <TableCell>Node</TableCell>
                  <TableCell>Interface / VLAN</TableCell>
                  <TableCell>IPv4 Pool</TableCell>
                  <TableCell>Lease Time</TableCell>
                  <TableCell>DHCPv6 / RA</TableCell>
                  <TableCell>Status</TableCell>
                </TableRow>
              </TableHead>
              <TableBody>
                {pools.map((p) => {
                  const node = nodesById.get(p.node_id);
                  const role = node?.role_override || node?.facts?.inferred_role || 'node';
                  const iconDef = resolveTopologyIcon(node?.icon, 'openwrt', role);
                  return (
                    <TableRow key={p.id} hover sx={{ opacity: p.enabled ? 1 : 0.72 }}>
                      <TableCell>
                        <Stack direction="row" spacing={1} alignItems="center">
                          <TopologyIconPreview iconId={iconDef.id} color={theme.palette.primary.main} />
                          <Typography variant="body2" fontWeight={p.enabled ? 600 : 400}>
                            {node?.display_name ?? p.node_id}
                          </Typography>
                        </Stack>
                      </TableCell>
                      <TableCell>
                        <Stack direction="row" spacing={0.75} alignItems="center">
                          <Typography variant="body2">{p.interface_name}</Typography>
                          {p.vlan_id ? (
                            <Chip
                              size="small"
                              variant="outlined"
                              label={`VLAN ${p.vlan_id}`}
                              sx={{ borderColor: vlanColorMap.get(p.vlan_id) }}
                            />
                          ) : null}
                        </Stack>
                      </TableCell>
                      <TableCell>
                        {p.limit_count > 0 ? `start ${p.start_offset}, limit ${p.limit_count}` : '—'}
                      </TableCell>
                      <TableCell>{p.lease_time || '—'}</TableCell>
                      <TableCell>
                        {p.dhcpv6_mode || 'off'} / {p.ra_mode || 'off'}
                      </TableCell>
                      <TableCell>
                        <Chip
                          size="small"
                          label={p.enabled ? 'Serving' : 'Ignored'}
                          color={p.enabled ? 'success' : 'default'}
                          variant="outlined"
                        />
                      </TableCell>
                    </TableRow>
                  );
                })}
              </TableBody>
            </Table>
          </TableContainer>
        )}
      </Box>
    </Stack>
  );
}
