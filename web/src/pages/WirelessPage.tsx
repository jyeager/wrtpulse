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
  Tab,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Tabs,
  Typography,
  useMediaQuery,
  useTheme,
} from '@mui/material';

import {
  api,
  EnvironmentSnapshot,
  OpenWRTNode,
  WirelessRadio,
  WirelessVIF,
} from '../api/client';
import { TopologyIconPreview, resolveTopologyIcon } from '../components/topologyIcons';
import { WiFiHealthPanel } from '../components/WiFiHealthPanel';
import {
  WIFI_SYMBOL_PATH,
  buildVLANColorMap,
  buildWiFiColorMap,
} from '../components/vlanColors';

interface SSIDCluster {
  ssid: string;
  vifs: WirelessVIF[];
  nodeCount: number;
  bands: string[];
  vlanIds: number[];
  encryptions: string[];
  has80211r: boolean;
  allHidden: boolean;
  anyHidden: boolean;
  allDisabled: boolean;
  activeCount: number;
}

export function WirelessPage() {
  const theme = useTheme();
  const isMobile = useMediaQuery(theme.breakpoints.down('md'));
  const [env, setEnv] = useState<EnvironmentSnapshot | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [tab, setTab] = useState(0);

  const load = useCallback(async () => {
    try {
      setError(null);
      setEnv(await api.getEnvironment());
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load wireless networks');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const nodesById = useMemo(
    () => new Map<string, OpenWRTNode>((env?.nodes ?? []).map((n) => [n.id, n])),
    [env?.nodes],
  );

  const radios = env?.wireless_radios ?? [];
  const vifs = env?.wireless_vifs ?? [];

  const radioByNodeAndName = useMemo(() => {
    const map = new Map<string, WirelessRadio>();
    for (const r of radios) {
      map.set(`${r.node_id}|${r.name}`, r);
    }
    return map;
  }, [radios]);

  const vifsByRadioKey = useMemo(() => {
    const map = new Map<string, WirelessVIF[]>();
    for (const vif of vifs) {
      const k = `${vif.node_id}|${vif.radio_name}`;
      map.set(k, [...(map.get(k) ?? []), vif]);
    }
    for (const list of map.values()) {
      list.sort((a, b) => {
        const aMesh = (a.mode ?? '').toLowerCase() === 'mesh' ? 1 : 0;
        const bMesh = (b.mode ?? '').toLowerCase() === 'mesh' ? 1 : 0;
        if (aMesh !== bMesh) return aMesh - bMesh;
        const aName = a.ssid?.trim() || a.mesh_id?.trim() || '';
        const bName = b.ssid?.trim() || b.mesh_id?.trim() || '';
        return aName.localeCompare(bName);
      });
    }
    return map;
  }, [vifs]);

  const radiosByNode = useMemo(() => {
    const grouped = new Map<string, WirelessRadio[]>();
    for (const r of radios) {
      grouped.set(r.node_id, [...(grouped.get(r.node_id) ?? []), r]);
    }
    return [...grouped.entries()]
      .sort(([idA], [idB]) => {
        const na = nodesById.get(idA)?.display_name ?? idA;
        const nb = nodesById.get(idB)?.display_name ?? idB;
        return na.localeCompare(nb);
      })
      .map(([nodeId, list]) => ({
        nodeId,
        node: nodesById.get(nodeId),
        radios: [...list].sort((a, b) => a.name.localeCompare(b.name)),
      }));
  }, [radios, nodesById]);

  const meshVLANsByNode = useMemo(() => {
    const map = new Map<string, number[]>();
    for (const l of env?.topology_links ?? []) {
      if (l.suppressed || (l.medium !== 'wireless_mesh' && l.medium !== 'wireless_backhaul')) continue;
      const addToNode = (nodeId: string) => {
        const existing = new Set(map.get(nodeId) ?? []);
        for (const vid of l.vlan_ids) existing.add(vid);
        map.set(nodeId, [...existing].sort((a, b) => a - b));
      };
      if (l.source_kind === 'node') addToNode(l.source_id);
      if (l.target_kind === 'node') addToNode(l.target_id);
    }
    return map;
  }, [env?.topology_links]);

  const vlanColorMap = useMemo(() => {
    const set = new Set<number>();
    for (const v of env?.vlans ?? []) set.add(v.vlan_id);
    for (const l of env?.topology_links ?? []) {
      if (!l.suppressed) for (const vid of l.vlan_ids) set.add(vid);
    }
    for (const d of env?.topology_devices ?? []) for (const vid of d.vlan_ids) set.add(vid);
    for (const vif of vifs) if (vif.vlan_id) set.add(vif.vlan_id);
    return buildVLANColorMap([...set].sort((a, b) => a - b), theme.palette.mode);
  }, [env?.vlans, env?.topology_links, env?.topology_devices, vifs, theme.palette.mode]);

  // Match TopologyPage's exact active AP SSID ordering so SSID colors stay 1-to-1 with /topology.
  const ssidColorMap = useMemo(() => {
    const activeSet = new Set<string>();
    for (const vif of vifs) {
      if (vif.disabled) continue;
      const mode = (vif.mode ?? '').toLowerCase();
      if (mode !== 'ap' && mode !== '') continue;
      const ssid = vif.ssid?.trim();
      if (ssid) activeSet.add(ssid);
    }
    return buildWiFiColorMap([...activeSet].sort((a, b) => a.localeCompare(b)), theme.palette.mode);
  }, [vifs, theme.palette.mode]);

  const { ssidClusters, meshClusters } = useMemo(() => {
    const buildClusters = (
      items: WirelessVIF[],
      keyFn: (v: WirelessVIF) => string,
      includeMeshLinks: boolean,
    ): SSIDCluster[] => {
      const grouped = new Map<string, WirelessVIF[]>();
      for (const item of items) {
        const key = keyFn(item);
        grouped.set(key, [...(grouped.get(key) ?? []), item]);
      }

      const sortedKeys = [...grouped.keys()].sort((a, b) => a.localeCompare(b));
      return sortedKeys.map((key) => {
        const list = [...grouped.get(key)!].sort((a, b) => {
          const na = nodesById.get(a.node_id)?.display_name ?? a.node_id;
          const nb = nodesById.get(b.node_id)?.display_name ?? b.node_id;
          const cmp = na.localeCompare(nb);
          return cmp !== 0 ? cmp : a.radio_name.localeCompare(b.radio_name);
        });

        const nodeSet = new Set<string>();
        const bandSet = new Set<string>();
        const vlanSet = new Set<number>();
        const encSet = new Set<string>();
        let has80211r = false;
        let allHidden = list.length > 0;
        let anyHidden = false;
        let activeCount = 0;

        for (const vif of list) {
          nodeSet.add(vif.node_id);
          const radio = radioByNodeAndName.get(`${vif.node_id}|${vif.radio_name}`);
          bandSet.add(radio?.band || vif.radio_name);
          if (vif.vlan_id) vlanSet.add(vif.vlan_id);
          if (includeMeshLinks) {
            for (const vid of meshVLANsByNode.get(vif.node_id) ?? []) vlanSet.add(vid);
          }
          encSet.add(vif.encryption || 'open');
          if (vif.roaming_80211r) has80211r = true;
          if (vif.hidden) anyHidden = true;
          else allHidden = false;
          if (!vif.disabled) activeCount++;
        }

        return {
          ssid: key,
          vifs: list,
          nodeCount: nodeSet.size,
          bands: [...bandSet].sort(),
          vlanIds: [...vlanSet].sort((a, b) => a - b),
          encryptions: [...encSet].sort(),
          has80211r,
          allHidden,
          anyHidden,
          allDisabled: activeCount === 0,
          activeCount,
        };
      });
    };

    const clientVIFs = vifs.filter((v) => (v.mode ?? '').toLowerCase() !== 'mesh');
    const meshVIFs = vifs.filter((v) => (v.mode ?? '').toLowerCase() === 'mesh');

    return {
      ssidClusters: buildClusters(clientVIFs, (v) => v.ssid?.trim() || '(unnamed SSID)', false),
      meshClusters: buildClusters(meshVIFs, (v) => v.mesh_id?.trim() || v.ssid?.trim() || '(mesh)', true),
    };
  }, [vifs, nodesById, radioByNodeAndName, meshVLANsByNode]);

  if (loading) {
    return (
      <Box sx={{ display: 'flex', justifyContent: 'center', py: 6 }}>
        <CircularProgress />
      </Box>
    );
  }

  const renderClusterCard = (cluster: SSIDCluster, isMesh: boolean) => {
    const accent = isMesh
      ? theme.palette.secondary.main
      : ssidColorMap.get(cluster.ssid) ?? theme.palette.text.secondary;

    return (
      <Card
        key={`${isMesh ? 'mesh' : 'ssid'}:${cluster.ssid}`}
        variant="outlined"
        sx={{
          borderRadius: 4,
          borderLeft: `5px solid ${accent}`,
          opacity: cluster.allDisabled ? 0.72 : 1,
        }}
      >
        <CardContent>
          <Stack spacing={2}>
            {/* SSID / Mesh Cluster Header */}
            <Stack
              direction={{ xs: 'column', md: 'row' }}
              justifyContent="space-between"
              alignItems={{ xs: 'flex-start', md: 'center' }}
              spacing={1.5}
            >
              <Box>
                <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap" useFlexGap mb={0.5}>
                  <Box
                    sx={{
                      width: 28,
                      height: 28,
                      borderRadius: '50%',
                      bgcolor: accent,
                      display: 'inline-flex',
                      alignItems: 'center',
                      justifyContent: 'center',
                      flexShrink: 0,
                    }}
                  >
                    <svg width={16} height={16} viewBox="0 0 24 24" style={{ display: 'block' }}>
                      <path d={WIFI_SYMBOL_PATH} fill="#ffffff" />
                    </svg>
                  </Box>
                  <Typography variant="h6" component="span" fontWeight={600}>
                    {cluster.ssid}
                  </Typography>
                  <Chip
                    size="small"
                    variant="outlined"
                    label={`${cluster.nodeCount} node${cluster.nodeCount === 1 ? '' : 's'} · ${cluster.vifs.length} radio${cluster.vifs.length === 1 ? '' : 's'}`}
                  />
                  {cluster.bands.map((band) => (
                    <Chip key={band} size="small" label={band} variant="outlined" color="primary" />
                  ))}
                  {cluster.vlanIds.map((vid) => {
                    const vColor = vlanColorMap.get(vid) ?? theme.palette.primary.main;
                    return (
                      <Chip
                        key={vid}
                        size="small"
                        label={`VLAN ${vid}`}
                        sx={{
                          bgcolor: vColor,
                          color: '#ffffff',
                          fontWeight: 600,
                        }}
                      />
                    );
                  })}
                </Stack>
                <Typography variant="body2" color="text.secondary">
                  {isMesh ? '802.11s Mesh Backhaul' : 'Wi-Fi SSID'} · Security:{' '}
                  {cluster.encryptions.join(' / ')}
                </Typography>
              </Box>

              <Stack direction="row" spacing={0.75} flexWrap="wrap" useFlexGap>
                {cluster.has80211r && <Chip size="small" color="primary" variant="outlined" label="802.11r Fast Roaming" />}
                {cluster.anyHidden && (
                  <Chip size="small" variant="outlined" label={cluster.allHidden ? 'Hidden SSID' : 'Partially Hidden'} />
                )}
                {cluster.allDisabled && <Chip size="small" color="warning" variant="outlined" label="Disabled" />}
              </Stack>
            </Stack>

            <Divider />

            {/* Per-Node & Radio Breakdown */}
            {isMobile ? (
              <Stack spacing={1.25}>
                {cluster.vifs.map((v) => {
                  const node = nodesById.get(v.node_id);
                  const role = node?.role_override || node?.facts?.inferred_role || 'node';
                  const iconDef = resolveTopologyIcon(node?.icon, 'openwrt', role);
                  const radio = radioByNodeAndName.get(`${v.node_id}|${v.radio_name}`);
                  const nodeVLANs = isMesh
                    ? [...new Set([...(meshVLANsByNode.get(v.node_id) ?? []), ...(v.vlan_id ? [v.vlan_id] : [])])].sort(
                        (a, b) => a - b,
                      )
                    : v.vlan_id
                      ? [v.vlan_id]
                      : [];

                  return (
                    <Paper key={v.id} variant="outlined" sx={{ p: 1.5, borderRadius: 2.5 }}>
                      <Stack direction="row" spacing={1} alignItems="center" mb={0.5}>
                        <TopologyIconPreview iconId={iconDef.id} color={theme.palette.primary.main} />
                        <Typography variant="subtitle2" fontWeight={600}>
                          {node?.display_name ?? v.node_id}
                        </Typography>
                        <Chip size="small" label={v.mode.toUpperCase()} variant="outlined" />
                      </Stack>
                      <Typography variant="caption" color="text.secondary" display="block" mb={0.75}>
                        {v.radio_name}
                        {radio?.band ? ` · ${radio.band}` : ''}
                        {radio?.channel ? ` · Ch ${radio.channel}` : ''}
                        {radio?.channel_width ? ` (${radio.channel_width})` : ''}
                        {v.bssid ? ` · ${v.bssid}` : ''}
                      </Typography>
                      <Stack direction="row" spacing={0.5} flexWrap="wrap" useFlexGap>
                        {nodeVLANs.map((vid) => (
                          <Chip
                            key={vid}
                            size="small"
                            variant="outlined"
                            label={`VLAN ${vid}`}
                            sx={{ borderColor: vlanColorMap.get(vid) }}
                          />
                        ))}
                        {v.roaming_80211r && <Chip size="small" color="primary" variant="outlined" label="802.11r" />}
                        {v.hidden && <Chip size="small" variant="outlined" label="Hidden" />}
                        {v.disabled && <Chip size="small" color="warning" variant="outlined" label="Disabled" />}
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
                      <TableCell>OpenWRT Node</TableCell>
                      <TableCell>Radio &amp; BSSID</TableCell>
                      <TableCell>Mode &amp; Security</TableCell>
                      <TableCell>VLAN / Network</TableCell>
                      <TableCell>Features</TableCell>
                    </TableRow>
                  </TableHead>
                  <TableBody>
                    {cluster.vifs.map((v) => {
                      const node = nodesById.get(v.node_id);
                      const role = node?.role_override || node?.facts?.inferred_role || 'node';
                      const iconDef = resolveTopologyIcon(node?.icon, 'openwrt', role);
                      const radio = radioByNodeAndName.get(`${v.node_id}|${v.radio_name}`);
                      const nodeVLANs = isMesh
                        ? [
                            ...new Set([...(meshVLANsByNode.get(v.node_id) ?? []), ...(v.vlan_id ? [v.vlan_id] : [])]),
                          ].sort((a, b) => a - b)
                        : v.vlan_id
                          ? [v.vlan_id]
                          : [];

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
                            <Typography variant="body2">
                              {v.radio_name}
                              {radio?.band ? ` · ${radio.band}` : ''}
                              {radio?.channel ? ` · Ch ${radio.channel}` : ''}
                              {radio?.channel_width ? ` (${radio.channel_width})` : ''}
                            </Typography>
                            {(v.bssid || v.ifname) && (
                              <Typography variant="caption" color="text.secondary">
                                {[v.ifname, v.bssid].filter(Boolean).join(' · ')}
                              </Typography>
                            )}
                          </TableCell>
                          <TableCell>
                            <Chip size="small" label={v.mode.toUpperCase()} variant="outlined" sx={{ mr: 0.75 }} />
                            <Typography variant="caption" color="text.secondary">
                              {v.encryption || 'open'}
                            </Typography>
                          </TableCell>
                          <TableCell>
                            {nodeVLANs.length > 0 ? (
                              <Stack direction="row" spacing={0.5} flexWrap="wrap" useFlexGap alignItems="center">
                                {nodeVLANs.map((vid) => (
                                  <Chip
                                    key={vid}
                                    size="small"
                                    variant="outlined"
                                    label={`VLAN ${vid}`}
                                    sx={{ borderColor: vlanColorMap.get(vid) }}
                                  />
                                ))}
                                {v.network_name && (
                                  <Typography variant="caption" color="text.secondary">
                                    ({v.network_name})
                                  </Typography>
                                )}
                              </Stack>
                            ) : (
                              <Typography variant="caption" color="text.secondary">
                                {v.network_name ? `(${v.network_name})` : '—'}
                              </Typography>
                            )}
                          </TableCell>
                          <TableCell>
                            <Stack direction="row" spacing={0.5} flexWrap="wrap" useFlexGap>
                              {v.roaming_80211r && (
                                <Chip size="small" color="primary" variant="outlined" label="802.11r" />
                              )}
                              {isMesh && (
                                <Chip size="small" color="secondary" variant="outlined" label="Mesh Path" />
                              )}
                              {v.hidden && <Chip size="small" variant="outlined" label="Hidden" />}
                              {v.disabled && <Chip size="small" color="warning" variant="outlined" label="Disabled" />}
                            </Stack>
                          </TableCell>
                        </TableRow>
                      );
                    })}
                  </TableBody>
                </Table>
              </TableContainer>
            )}
          </Stack>
        </CardContent>
      </Card>
    );
  };

  return (
    <Stack spacing={3}>
      <Box>
        <Typography variant="h5" fontWeight={700}>
          Wireless &amp; Wi-Fi Health
        </Typography>
        <Typography variant="body2" color="text.secondary">
          Live RF airtime utilization, noise floor, channel &amp; transmit power advisor, 802.11r/k/v roaming audit, and SSID inventory across all OpenWRT APs.
        </Typography>
      </Box>

      <Paper variant="outlined" sx={{ borderRadius: 3 }}>
        <Tabs
          value={tab}
          onChange={(_, v: number) => setTab(v)}
          variant="scrollable"
          scrollButtons="auto"
        >
          <Tab label={`SSIDs & Radios (${ssidClusters.length})`} />
          <Tab label="Wi-Fi Health & RF Advisor" />
          <Tab label="Roaming Log" />
        </Tabs>
      </Paper>

      {error && <Alert severity="error">{error}</Alert>}

      {tab === 1 && <WiFiHealthPanel mode="health" />}
      {tab === 2 && <WiFiHealthPanel mode="roaming" />}

      {tab === 0 && (
        <>
          <Box>
        <Typography variant="h6" gutterBottom>
          Wi-Fi SSIDs ({ssidClusters.length})
        </Typography>
        {ssidClusters.length === 0 ? (
          <Card>
            <CardContent sx={{ py: 4, textAlign: 'center' }}>
              <Typography variant="body2" color="text.secondary">
                No wireless SSIDs discovered yet. Run node discovery to inspect OpenWRT radios and SSIDs.
              </Typography>
            </CardContent>
          </Card>
        ) : (
          <Stack spacing={2.5}>
            {ssidClusters.map((cluster) => renderClusterCard(cluster, false))}
          </Stack>
        )}
      </Box>

      {meshClusters.length > 0 && (
        <Box>
          <Typography variant="h6" gutterBottom>
            Mesh Backhaul Networks ({meshClusters.length})
          </Typography>
          <Stack spacing={2.5}>
            {meshClusters.map((cluster) => renderClusterCard(cluster, true))}
          </Stack>
        </Box>
      )}

      <Box>
        <Typography variant="h6" gutterBottom>
          Physical Radios by Device ({radios.length} across {radiosByNode.length} device{radiosByNode.length === 1 ? '' : 's'})
        </Typography>
        {radiosByNode.length === 0 ? (
          <Card>
            <CardContent sx={{ py: 4, textAlign: 'center' }}>
              <Typography variant="body2" color="text.secondary">
                No physical radios discovered yet.
              </Typography>
            </CardContent>
          </Card>
        ) : (
          <Stack spacing={2.5}>
            {radiosByNode.map(({ nodeId, node, radios: nodeRadios }) => {
              const role = node?.role_override || node?.facts?.inferred_role || 'node';
              const iconDef = resolveTopologyIcon(node?.icon, 'openwrt', role);
              return (
                <Card
                  key={nodeId}
                  variant="outlined"
                  sx={{
                    borderRadius: 4,
                    borderLeft: `5px solid ${theme.palette.primary.main}`,
                  }}
                >
                  <CardContent>
                    <Stack spacing={2}>
                      {/* Device Header */}
                      <Stack
                        direction={{ xs: 'column', sm: 'row' }}
                        justifyContent="space-between"
                        alignItems={{ xs: 'flex-start', sm: 'center' }}
                        spacing={1}
                      >
                        <Box>
                          <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap" useFlexGap mb={0.25}>
                            <TopologyIconPreview iconId={iconDef.id} size={22} color={theme.palette.primary.main} />
                            <Typography variant="h6" component="span" fontWeight={600}>
                              {node?.display_name ?? nodeId}
                            </Typography>
                            <Chip size="small" label={role.toUpperCase()} variant="outlined" color="primary" />
                            <Chip
                              size="small"
                              variant="outlined"
                              label={`${nodeRadios.length} radio${nodeRadios.length === 1 ? '' : 's'}`}
                            />
                          </Stack>
                          {(node?.host || node?.facts?.model) && (
                            <Typography variant="body2" color="text.secondary">
                              {[node.host, node.facts?.model].filter(Boolean).join(' · ')}
                            </Typography>
                          )}
                        </Box>
                      </Stack>

                      <Divider />

                      {/* Radios on this Device */}
                      <Box
                        sx={{
                          display: 'grid',
                          gridTemplateColumns: { xs: '1fr', md: 'repeat(2, 1fr)', lg: 'repeat(3, 1fr)' },
                          gap: 1.5,
                        }}
                      >
                        {nodeRadios.map((r) => {
                          const radioVIFs = vifsByRadioKey.get(`${r.node_id}|${r.name}`) ?? [];
                          return (
                            <Paper
                              key={r.id}
                              variant="outlined"
                              sx={{ p: 1.5, borderRadius: 2.5, opacity: r.disabled ? 0.72 : 1 }}
                            >
                              <Stack direction="row" justifyContent="space-between" alignItems="center" mb={0.75} spacing={1}>
                                <Typography variant="subtitle1" fontWeight={600} noWrap>
                                  {r.name}
                                </Typography>
                                <Stack direction="row" spacing={0.5} alignItems="center" flexShrink={0}>
                                  <Chip size="small" label={r.band || 'Radio'} color="primary" variant="outlined" />
                                  {r.disabled && <Chip size="small" label="Disabled" color="warning" variant="outlined" />}
                                </Stack>
                              </Stack>
                              <Typography variant="body2" color="text.secondary">
                                Ch {r.channel || 'auto'} · {r.channel_width || r.hw_mode || '—'} ·{' '}
                                {r.tx_power_dbm ? `${r.tx_power_dbm} dBm` : 'auto TX'} {r.country ? `· ${r.country}` : ''}
                              </Typography>

                              <Divider sx={{ my: 1.25 }} />

                              {radioVIFs.length === 0 ? (
                                <Typography variant="caption" color="text.secondary">
                                  No wireless networks assigned to this radio
                                </Typography>
                              ) : (
                                <Stack spacing={1}>
                                  {radioVIFs.map((vif) => {
                                    const isMeshVif = (vif.mode ?? '').toLowerCase() === 'mesh';
                                    const netName = isMeshVif
                                      ? vif.mesh_id?.trim() || vif.ssid?.trim() || '(mesh)'
                                      : vif.ssid?.trim() || '(unnamed SSID)';
                                    const netColor = isMeshVif
                                      ? theme.palette.secondary.main
                                      : ssidColorMap.get(netName) ?? theme.palette.text.secondary;
                                    const vifVLANs = isMeshVif
                                      ? [
                                          ...new Set([
                                            ...(meshVLANsByNode.get(vif.node_id) ?? []),
                                            ...(vif.vlan_id ? [vif.vlan_id] : []),
                                          ]),
                                        ].sort((a, b) => a - b)
                                      : vif.vlan_id
                                        ? [vif.vlan_id]
                                        : [];

                                    return (
                                      <Paper key={vif.id} variant="outlined" sx={{ p: 1, borderRadius: 2 }}>
                                        <Stack direction="row" justifyContent="space-between" alignItems="center" spacing={1}>
                                          <Stack direction="row" spacing={0.75} alignItems="center" minWidth={0}>
                                            <svg width={15} height={15} viewBox="0 0 24 24" style={{ display: 'block', flexShrink: 0 }}>
                                              <path d={WIFI_SYMBOL_PATH} fill={netColor} />
                                            </svg>
                                            <Typography variant="body2" fontWeight={600} noWrap>
                                              {netName}
                                            </Typography>
                                          </Stack>
                                          <Stack direction="row" spacing={0.5} alignItems="center" flexShrink={0}>
                                            <Chip size="small" label={vif.mode.toUpperCase()} variant="outlined" />
                                            <Typography variant="caption" color="text.secondary">
                                              {vif.encryption || 'open'}
                                            </Typography>
                                          </Stack>
                                        </Stack>
                                        {(vifVLANs.length > 0 || vif.roaming_80211r || vif.hidden || vif.disabled || vif.ifname || vif.bssid) && (
                                          <Stack direction="row" spacing={0.5} flexWrap="wrap" useFlexGap alignItems="center" mt={0.75}>
                                            {vifVLANs.map((vid) => (
                                              <Chip
                                                key={vid}
                                                size="small"
                                                variant="outlined"
                                                label={`VLAN ${vid}`}
                                                sx={{ borderColor: vlanColorMap.get(vid) }}
                                              />
                                            ))}
                                            {vif.roaming_80211r && <Chip size="small" color="primary" variant="outlined" label="802.11r" />}
                                            {vif.hidden && <Chip size="small" variant="outlined" label="Hidden" />}
                                            {vif.disabled && <Chip size="small" color="warning" variant="outlined" label="Disabled" />}
                                            {(vif.ifname || vif.bssid) && (
                                              <Typography variant="caption" color="text.secondary">
                                                {[vif.ifname, vif.bssid].filter(Boolean).join(' · ')}
                                              </Typography>
                                            )}
                                          </Stack>
                                        )}
                                      </Paper>
                                    );
                                  })}
                                </Stack>
                              )}
                            </Paper>
                          );
                        })}
                      </Box>
                    </Stack>
                  </CardContent>
                </Card>
              );
            })}
          </Stack>
        )}
      </Box>
        </>
      )}
    </Stack>
  );
}
