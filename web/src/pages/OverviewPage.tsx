import { useCallback, useEffect, useMemo, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import {
  Alert,
  Box,
  Button,
  Card,
  CardContent,
  Chip,
  CircularProgress,
  Divider,
  Grid2 as Grid,
  IconButton,
  LinearProgress,
  List,
  ListItem,
  ListItemText,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  TableSortLabel,
  ToggleButton,
  ToggleButtonGroup,
  Tooltip,
  Typography,
  useTheme,
} from '@mui/material';
import RouterOutlinedIcon from '@mui/icons-material/RouterOutlined';
import LanOutlinedIcon from '@mui/icons-material/LanOutlined';
import DnsOutlinedIcon from '@mui/icons-material/DnsOutlined';
import WifiOutlinedIcon from '@mui/icons-material/WifiOutlined';
import HubOutlinedIcon from '@mui/icons-material/HubOutlined';
import DevicesOutlinedIcon from '@mui/icons-material/DevicesOutlined';
import PublicOutlinedIcon from '@mui/icons-material/PublicOutlined';
import AddIcon from '@mui/icons-material/Add';
import RefreshIcon from '@mui/icons-material/Refresh';
import ZoomInIcon from '@mui/icons-material/ZoomIn';
import ZoomOutIcon from '@mui/icons-material/ZoomOut';
import CenterFocusStrongIcon from '@mui/icons-material/CenterFocusStrong';
import DashboardCustomizeOutlinedIcon from '@mui/icons-material/DashboardCustomizeOutlined';
import RestartAltIcon from '@mui/icons-material/RestartAlt';
import CheckIcon from '@mui/icons-material/Check';

import { api, EnvironmentChange, EnvironmentSnapshot, FirmwareStatusResponse, NodeFirmwareStatus, OverviewMetrics, SyslogSummary } from '../api/client';
import { useAuth } from '../context/AuthContext';
import { buildVLANColorMap } from '../components/vlanColors';
import { TimeSeriesChart } from '../components/TimeSeriesChart';
import { NodeMetricsDrawer } from '../components/NodeMetricsDrawer';
import { ConnectionMapTile } from '../components/ConnectionMapTile';
import { WiFiAirtimeTile } from '../components/WiFiAirtimeTile';
import { TopDNSTile } from '../components/TopDNSTile';
import { TopConnectionsTile } from '../components/TopConnectionsTile';
import { WANSpeedTestTile } from '../components/WANSpeedTestTile';
import { WatchedDevicesTile } from '../components/WatchedDevicesTile';
import {
  DashboardTileConfig,
  DashboardTileID,
  DashboardTileShell,
  DEFAULT_DASHBOARD_LAYOUT,
  loadDashboardLayout,
  saveDashboardLayout,
  TILE_LABELS,
  TileSpan,
} from '../components/DashboardLayoutControls';

function formatBps(bps: number): string {
  if (!Number.isFinite(bps) || bps <= 0) return '0 bps';
  if (bps >= 1_000_000_000) return `${(bps / 1_000_000_000).toFixed(2)} Gbps`;
  if (bps >= 1_000_000) return `${(bps / 1_000_000).toFixed(2)} Mbps`;
  if (bps >= 1_000) return `${(bps / 1_000).toFixed(1)} Kbps`;
  return `${Math.round(bps)} bps`;
}

function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 B';
  if (bytes >= 1_073_741_824) return `${(bytes / 1_073_741_824).toFixed(2)} GB`;
  if (bytes >= 1_048_576) return `${(bytes / 1_048_576).toFixed(1)} MB`;
  if (bytes >= 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${bytes} B`;
}

function formatUptime(sec: number): string {
  if (!sec || sec <= 0) return '—';
  const d = Math.floor(sec / 86400);
  const h = Math.floor((sec % 86400) / 3600);
  const m = Math.floor((sec % 3600) / 60);
  if (d > 0) return `${d}d ${h}h`;
  if (h > 0) return `${h}h ${m}m`;
  return `${m}m`;
}

function rangeDurationMs(range: string): number {
  switch (range) {
    case '1h':
      return 3_600_000;
    case '6h':
      return 6 * 3_600_000;
    case '12h':
      return 12 * 3_600_000;
    case '24h':
      return 24 * 3_600_000;
    case '7d':
      return 7 * 86_400_000;
    case '30d':
      return 30 * 86_400_000;
    default:
      return 12 * 3_600_000;
  }
}

export function OverviewPage() {
  const navigate = useNavigate();
  const theme = useTheme();
  const { auth } = useAuth();
  const canEdit = auth?.can_edit ?? false;

  const [env, setEnv] = useState<EnvironmentSnapshot | null>(null);
  const [changes, setChanges] = useState<EnvironmentChange[]>([]);
  const [metrics, setMetrics] = useState<OverviewMetrics | null>(null);
  const [logSummary, setLogSummary] = useState<SyslogSummary | null>(null);
  const [fwStatus, setFwStatus] = useState<FirmwareStatusResponse | null>(null);
  const [fwByNode, setFwByNode] = useState<Record<string, NodeFirmwareStatus>>({});
  const [range, setRange] = useState('12h');
  const [zoomWindow, setZoomWindow] = useState<{ start: number; end: number } | null>(null);
  const [syncedHoverMs, setSyncedHoverMs] = useState<number | null>(null);
  const [selectedNodeID, setSelectedNodeID] = useState<string | null>(null);
  const [layout, setLayout] = useState<DashboardTileConfig[]>(() => loadDashboardLayout());
  const [editingLayout, setEditingLayout] = useState(false);
  const [draggedTile, setDraggedTile] = useState<DashboardTileID | null>(null);
  const [dragOverTile, setDragOverTile] = useState<DashboardTileID | null>(null);

  const updateLayout = (updater: (prev: DashboardTileConfig[]) => DashboardTileConfig[]) => {
    setLayout((prev) => {
      const next = updater(prev);
      saveDashboardLayout(next);
      return next;
    });
  };

  const handleResizeTile = (id: DashboardTileID, span: TileSpan) => {
    updateLayout((prev) => prev.map((t) => (t.id === id ? { ...t, span } : t)));
  };

  const handleHideTile = (id: DashboardTileID) => {
    updateLayout((prev) => prev.map((t) => (t.id === id ? { ...t, visible: false } : t)));
  };

  const handleShowTile = (id: DashboardTileID) => {
    updateLayout((prev) => prev.map((t) => (t.id === id ? { ...t, visible: true } : t)));
  };

  const handleMoveTile = (id: DashboardTileID, delta: -1 | 1) => {
    updateLayout((prev) => {
      const visibleIDs = prev.filter((t) => t.visible).map((t) => t.id);
      const visIdx = visibleIDs.indexOf(id);
      const targetVisIdx = visIdx + delta;
      if (visIdx < 0 || targetVisIdx < 0 || targetVisIdx >= visibleIDs.length) return prev;
      const targetID = visibleIDs[targetVisIdx];
      const next = [...prev];
      const i = next.findIndex((t) => t.id === id);
      const j = next.findIndex((t) => t.id === targetID);
      if (i < 0 || j < 0) return prev;
      const [moved] = next.splice(i, 1);
      next.splice(j, 0, moved);
      return next;
    });
  };

  const handleDropTile = (targetID: DashboardTileID) => {
    if (!draggedTile || draggedTile === targetID) {
      setDraggedTile(null);
      setDragOverTile(null);
      return;
    }
    updateLayout((prev) => {
      const next = [...prev];
      const fromIdx = next.findIndex((t) => t.id === draggedTile);
      const toIdx = next.findIndex((t) => t.id === targetID);
      if (fromIdx < 0 || toIdx < 0) return prev;
      const [moved] = next.splice(fromIdx, 1);
      next.splice(toIdx, 0, moved);
      return next;
    });
    setDraggedTile(null);
    setDragOverTile(null);
  };

  const handleResetLayout = () => {
    const fresh = DEFAULT_DASHBOARD_LAYOUT.map((t) => ({ ...t }));
    setLayout(fresh);
    saveDashboardLayout(fresh);
  };
  const [loading, setLoading] = useState(true);
  const [scanning, setScanning] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [vlanSort, setVlanSort] = useState<{ field: 'label' | 'rx' | 'tx' | 'total'; dir: 'asc' | 'desc' }>({
    field: 'total',
    dir: 'desc',
  });
  const [wifiSort, setWifiSort] = useState<{ field: 'label' | 'rx' | 'tx' | 'total'; dir: 'asc' | 'desc' }>({
    field: 'total',
    dir: 'desc',
  });

  const load = useCallback(async () => {
    try {
      setError(null);
      const [envData, chgData, metData, logData, fwData] = await Promise.all([
        api.getEnvironment(),
        api.listChanges(),
        api.getMetricsOverview(range).catch(() => null),
        api.getLogsSummary(24).catch(() => null),
        api.getFirmwareStatus().catch(() => null),
      ]);
      setEnv(envData);
      setChanges(chgData.changes);
      if (metData) setMetrics(metData);
      if (logData) setLogSummary(logData);
      if (fwData) {
        setFwStatus(fwData);
        const fMap: Record<string, NodeFirmwareStatus> = {};
        for (const item of fwData.nodes ?? []) {
          fMap[item.node_id] = item;
        }
        setFwByNode(fMap);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load environment');
    } finally {
      setLoading(false);
    }
  }, [range]);

  useEffect(() => {
    void load();
    const refreshMetrics = () => {
      void api.getMetricsOverview(range).then(setMetrics).catch(() => {});
    };

    // Fallback 10s poll so live data always refreshes quickly even if an SSE connection drops.
    const pollTimer = window.setInterval(refreshMetrics, 10_000);

    // Subscribe to live 30s metrics ticks while Overview is open for immediate updates.
    if (typeof EventSource === 'undefined') {
      return () => window.clearInterval(pollTimer);
    }
    const es = new EventSource('/api/v1/metrics/stream', { withCredentials: true });
    es.onmessage = refreshMetrics;
    return () => {
      es.close();
      window.clearInterval(pollTimer);
    };
  }, [load, range]);

  const vlanColorMap = useMemo(() => {
    const ids = Array.from(new Set((env?.vlans ?? []).map((v) => v.vlan_id).filter((v) => v > 0))).sort((a, b) => a - b);
    return buildVLANColorMap(ids, theme.palette.mode);
  }, [env, theme.palette.mode]);

  const handleRescan = async () => {
    setScanning(true);
    try {
      await api.discoverAll();
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to rescan environment');
    } finally {
      setScanning(false);
    }
  };

  if (loading) {
    return (
      <Box sx={{ display: 'flex', justifyContent: 'center', py: 8 }}>
        <CircularProgress />
      </Box>
    );
  }

  if (error) {
    return <Alert severity="error">{error}</Alert>;
  }

  const cards = [
    { label: 'Nodes', value: env?.nodes.length ?? 0, icon: <RouterOutlinedIcon fontSize="small" color="primary" />, to: '/nodes' },
    {
      label: 'Devices',
      value: metrics?.online_total ?? 0,
      sub: metrics ? `${metrics.online_wifi}W/${metrics.online_wired}E` : undefined,
      icon: <DevicesOutlinedIcon fontSize="small" color="primary" />,
      to: '/devices',
    },
    { label: 'VLANs', value: env?.vlans.length ?? 0, icon: <LanOutlinedIcon fontSize="small" color="primary" />, to: '/vlans' },
    { label: 'DHCP', value: env?.dhcp_servers.length ?? 0, icon: <DnsOutlinedIcon fontSize="small" color="primary" />, to: '/dhcp' },
    { label: 'Wi-Fi', value: env?.wireless_vifs.length ?? 0, icon: <WifiOutlinedIcon fontSize="small" color="primary" />, to: '/wireless' },
    {
      label: 'Topology',
      value: (env?.topology_links ?? []).filter((l) => !l.suppressed).length,
      icon: <HubOutlinedIcon fontSize="small" color="primary" />,
      to: '/topology',
    },
  ];

  const wanSeries = metrics?.wan_traffic_series ?? [];
  const latTargets = metrics?.wan_latency ?? [];
  const latColors = [theme.palette.primary.main, theme.palette.warning.main, theme.palette.secondary.main];

  // Align latency targets onto a shared sorted timestamp axis for synchronized crosshair hover.
  const latTsSet = new Set<string>();
  for (const t of latTargets) {
    for (const p of t.series) latTsSet.add(p.bucket_ts);
  }
  const latTimestamps = Array.from(latTsSet).sort();
  const latChartSeries = latTargets.map((t, idx) => {
    const byTS = new Map<string, number>();
    for (const p of t.series) byTS.set(p.bucket_ts, p.rtt_avg_ms);
    let lastVal = 0;
    const values = latTimestamps.map((ts) => {
      const v = byTS.get(ts);
      if (v !== undefined) {
        lastVal = v;
        return v;
      }
      return lastVal;
    });
    return {
      key: t.target,
      label: t.label || t.target,
      color: latColors[idx % latColors.length],
      values,
    };
  });

  const reachColor =
    metrics?.wan_reachability === 'healthy'
      ? 'success'
      : metrics?.wan_reachability === 'degraded'
        ? 'warning'
        : metrics?.wan_reachability === 'down'
          ? 'error'
          : 'default';

  return (
    <Stack spacing={3}>
      <Stack
        direction={{ xs: 'column', sm: 'row' }}
        justifyContent="space-between"
        alignItems={{ xs: 'stretch', sm: 'center' }}
        spacing={1.5}
      >
        <Box>
          <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap" useFlexGap>
            <Typography variant="h5" fontWeight={700}>
              Environment Overview
            </Typography>
            {metrics?.generated_at && (
              <Chip
                size="small"
                color="success"
                variant="outlined"
                label={`Live · ${new Date(metrics.generated_at).toLocaleTimeString()}`}
              />
            )}
          </Stack>
          <Typography variant="body2" color="text.secondary">
            Live WAN health, throughput, external latency, traffic breakdowns, and inventory.
          </Typography>
        </Box>
        <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap" useFlexGap>
          <ToggleButtonGroup
            size="small"
            exclusive
            value={range}
            onChange={(_, v: string | null) => {
              if (!v) return;
              setRange(v);
              setZoomWindow(null);
            }}
          >
            {['1h', '6h', '12h', '24h', '7d', '30d'].map((r) => (
              <ToggleButton key={r} value={r}>
                {r}
              </ToggleButton>
            ))}
          </ToggleButtonGroup>
          <Button
            variant={editingLayout ? 'contained' : 'outlined'}
            color={editingLayout ? 'secondary' : 'primary'}
            size="small"
            startIcon={editingLayout ? <CheckIcon /> : <DashboardCustomizeOutlinedIcon />}
            onClick={() => setEditingLayout((v) => !v)}
          >
            {editingLayout ? 'Done Customizing' : 'Customize'}
          </Button>
          <Button
            variant="contained"
            size="small"
            startIcon={<PublicOutlinedIcon />}
            onClick={() => navigate('/connections')}
          >
            External Connections Map
          </Button>
          {canEdit && (env?.nodes.length ?? 0) > 0 && (
            <Button variant="outlined" size="small" startIcon={<RefreshIcon />} disabled={scanning} onClick={() => void handleRescan()}>
              {scanning ? 'Rescanning…' : 'Rescan'}
            </Button>
          )}
        </Stack>
      </Stack>

      {(env?.nodes.length ?? 0) === 0 && (
        <Alert
          severity="info"
          action={
            <Button color="inherit" size="small" startIcon={<AddIcon />} onClick={() => navigate('/nodes')}>
              Add Node
            </Button>
          }
        >
          No OpenWRT nodes registered yet. Add your primary router or mount a <code>/data/nodes.yaml</code> seed file to get started.
        </Alert>
      )}

      {editingLayout && (
        <Card variant="outlined" sx={{ bgcolor: 'action.hover', borderStyle: 'dashed' }}>
          <CardContent sx={{ py: 1.25, '&:last-child': { pb: 1.25 } }}>
            <Stack spacing={1}>
              <Stack
                direction={{ xs: 'column', sm: 'row' }}
                justifyContent="space-between"
                alignItems={{ xs: 'flex-start', sm: 'center' }}
                spacing={1}
              >
                <Typography variant="body2">
                  <strong>Customize Dashboard:</strong> Drag tiles to reorder, pick <strong>⅓ / ½ / ⅔ / Full</strong>{' '}
                  width so multiple tiles share a row, or remove tiles you don&apos;t need.
                </Typography>
                <Stack direction="row" spacing={1}>
                  <Button size="small" variant="outlined" startIcon={<RestartAltIcon />} onClick={handleResetLayout}>
                    Reset Default
                  </Button>
                  <Button size="small" variant="contained" startIcon={<CheckIcon />} onClick={() => setEditingLayout(false)}>
                    Done
                  </Button>
                </Stack>
              </Stack>
              {layout.some((t) => !t.visible) && (
                <Stack direction="row" spacing={0.75} alignItems="center" flexWrap="wrap" useFlexGap>
                  <Typography variant="caption" color="text.secondary">
                    Hidden tiles (click to restore):
                  </Typography>
                  {layout
                    .filter((t) => !t.visible)
                    .map((t) => (
                      <Chip
                        key={t.id}
                        size="small"
                        icon={<AddIcon />}
                        label={TILE_LABELS[t.id]}
                        onClick={() => handleShowTile(t.id)}
                        color="primary"
                        variant="outlined"
                      />
                    ))}
                </Stack>
              )}
            </Stack>
          </CardContent>
        </Card>
      )}

      {/* CONFIGURABLE DASHBOARD TILES */}
      {(() => {
        const hasNodes = (env?.nodes.length ?? 0) > 0;

        // Pre-compute WAN chart domain & controls when metrics are loaded.
        const renderWanGraphsCard = () => {
          if (!metrics || !hasNodes) return null;
          let maxDataMs = Date.parse(metrics.generated_at);
          if (!Number.isFinite(maxDataMs)) maxDataMs = Date.now();
          for (const b of wanSeries) {
            const t = Date.parse(b.ts);
            if (Number.isFinite(t) && t > maxDataMs) maxDataMs = t;
          }
          for (const ts of latTimestamps) {
            const t = Date.parse(ts);
            if (Number.isFinite(t) && t > maxDataMs) maxDataMs = t;
          }
          const fullSpan = rangeDurationMs(range);
          const fullEnd = maxDataMs;
          const fullStart = fullEnd - fullSpan;
          const hasDomain = Number.isFinite(fullStart) && Number.isFinite(fullEnd) && fullEnd > fullStart;

          const primarySampleMs = (wanSeries.length >= 5 ? wanSeries.map((b) => Date.parse(b.ts)) : latTimestamps.map((ts) => Date.parse(ts)))
            .filter((t) => Number.isFinite(t))
            .sort((a, b) => a - b);
          const hasEnoughSamples = primarySampleMs.length >= 5;
          const last5Start = hasEnoughSamples ? primarySampleMs[primarySampleMs.length - 5] : fullStart;
          const minZoomSpanMs = hasEnoughSamples ? Math.max(10_000, fullEnd - last5Start) : fullSpan;

          const viewStart = hasDomain && zoomWindow ? Math.max(fullStart, zoomWindow.start) : fullStart;
          const viewEnd = hasDomain && zoomWindow ? Math.min(fullEnd, zoomWindow.end) : fullEnd;
          const curViewSpan = hasDomain ? viewEnd - viewStart : fullSpan;
          const isZoomed = Boolean(hasDomain && zoomWindow && (viewStart > fullStart + 1000 || viewEnd < fullEnd - 1000));
          const atLiveEdge = !hasDomain || Math.abs(fullEnd - viewEnd) < 60_000;
          const canZoomIn = hasDomain && hasEnoughSamples && curViewSpan > minZoomSpanMs + 1000;

          const handleZoomIn = () => {
            if (!canZoomIn) return;
            const nextSpan = Math.max(minZoomSpanMs, curViewSpan * 0.5);
            if (atLiveEdge) {
              setZoomWindow({ start: Math.max(fullStart, fullEnd - nextSpan), end: fullEnd });
              return;
            }
            const center = (viewStart + viewEnd) / 2;
            setZoomWindow({
              start: Math.max(fullStart, center - nextSpan / 2),
              end: Math.min(fullEnd, center + nextSpan / 2),
            });
          };

          const handleZoomOut = () => {
            if (!hasDomain) return;
            const curSpan = viewEnd - viewStart;
            const nextSpan = curSpan * 2;
            if (nextSpan >= fullSpan * 0.98) {
              setZoomWindow(null);
              return;
            }
            const center = (viewStart + viewEnd) / 2;
            let s = center - nextSpan / 2;
            let e = center + nextSpan / 2;
            if (s < fullStart) {
              e = Math.min(fullEnd, e + (fullStart - s));
              s = fullStart;
            }
            if (e > fullEnd) {
              s = Math.max(fullStart, s - (e - fullEnd));
              e = fullEnd;
            }
            setZoomWindow({ start: s, end: e });
          };

          const formatSpanLabel = (ms: number) => {
            const mins = Math.max(1, Math.round(ms / 60_000));
            if (mins >= 60) {
              const h = Math.floor(mins / 60);
              const m = mins % 60;
              return m > 0 ? `${h}h ${m}m` : `${h}h`;
            }
            return `${mins}m`;
          };

          const zoomPresets: { value: string; label: string; ms: number }[] = [
            { value: '24h', label: '24h', ms: 24 * 3_600_000 },
            { value: '12h', label: '12h', ms: 12 * 3_600_000 },
            { value: '6h', label: '6h', ms: 6 * 3_600_000 },
            { value: '1h', label: '1h', ms: 3_600_000 },
          ];
          const activeZoomPreset = atLiveEdge
            ? zoomPresets.find((p) => Math.abs(curViewSpan - p.ms) <= p.ms * 0.02)?.value ?? null
            : null;

          const handleSelectZoomPreset = (presetValue: string | null) => {
            if (!presetValue) return;
            const preset = zoomPresets.find((p) => p.value === presetValue);
            if (!preset) return;
            if (preset.ms > fullSpan) {
              setRange(preset.value);
              setZoomWindow(null);
            } else if (Math.abs(preset.ms - fullSpan) < 1000) {
              setZoomWindow(null);
            } else {
              setZoomWindow({ start: fullEnd - preset.ms, end: fullEnd });
            }
          };

          return (
            <Card variant="outlined" sx={{ height: '100%' }}>
              <CardContent>
                <Stack direction="row" justifyContent="space-between" alignItems="center" flexWrap="wrap" gap={1} sx={{ mb: 1.25 }}>
                  <Stack direction="row" spacing={1} alignItems="baseline" flexWrap="wrap" useFlexGap>
                    <Typography variant="h6">
                      WAN Throughput &amp; Latency ({isZoomed ? formatSpanLabel(viewEnd - viewStart) : range})
                    </Typography>
                    <Typography variant="caption" color="text.secondary">
                      Updated{' '}
                      {new Date(
                        wanSeries.length > 0 ? wanSeries[wanSeries.length - 1].ts : metrics.generated_at,
                      ).toLocaleTimeString()}
                    </Typography>
                  </Stack>
                  <Stack direction="row" spacing={0.75} alignItems="center" flexWrap="wrap" useFlexGap>
                    <Chip size="small" color={reachColor} label={`WAN: ${metrics.wan_reachability}`} />
                    {metrics.wan_status.map((w) => (
                      <Chip
                        key={`${w.node_id}-${w.wan_ifname}`}
                        size="small"
                        variant="outlined"
                        color={w.status === 'up' ? 'success' : 'error'}
                        label={`${w.wan_ifname}: ${w.ipv4 || w.ipv6 || w.status}${w.uptime_sec ? ` · ${formatUptime(w.uptime_sec)}` : ''}`}
                      />
                    ))}
                    <Divider orientation="vertical" flexItem sx={{ mx: 0.5 }} />
                    <ToggleButtonGroup
                      size="small"
                      exclusive
                      value={activeZoomPreset}
                      onChange={(_, v: string | null) => handleSelectZoomPreset(v)}
                      aria-label="Graph zoom presets"
                    >
                      {zoomPresets.map((p) => (
                        <ToggleButton key={p.value} value={p.value} sx={{ px: 1, py: 0.25, fontSize: 12 }}>
                          {p.label}
                        </ToggleButton>
                      ))}
                    </ToggleButtonGroup>
                    <Tooltip title={canZoomIn ? 'Zoom in both graphs (stops at last 5 samples)' : 'At maximum zoom (last 5 samples)'}>
                      <span>
                        <IconButton size="small" onClick={handleZoomIn} disabled={!canZoomIn} aria-label="Zoom in graphs">
                          <ZoomInIcon fontSize="small" />
                        </IconButton>
                      </span>
                    </Tooltip>
                    <Tooltip title="Zoom out both graphs">
                      <span>
                        <IconButton size="small" onClick={handleZoomOut} disabled={!isZoomed} aria-label="Zoom out graphs">
                          <ZoomOutIcon fontSize="small" />
                        </IconButton>
                      </span>
                    </Tooltip>
                    <Tooltip title={`Reset zoom to full ${range}`}>
                      <span>
                        <IconButton
                          size="small"
                          onClick={() => setZoomWindow(null)}
                          disabled={!isZoomed}
                          aria-label="Reset graph zoom"
                        >
                          <CenterFocusStrongIcon fontSize="small" />
                        </IconButton>
                      </span>
                    </Tooltip>
                  </Stack>
                </Stack>

                <Stack spacing={0.5} sx={{ mb: 1.25 }}>
                  <Stack direction="row" spacing={1.25} alignItems="baseline" flexWrap="wrap" useFlexGap>
                    <Box sx={{ width: 9, height: 9, borderRadius: '50%', bgcolor: 'primary.main', alignSelf: 'center' }} />
                    <Typography variant="body2" color="text.secondary" sx={{ minWidth: 100 }}>
                      Download (RX)
                    </Typography>
                    <Typography variant="subtitle2" fontWeight={700} color="primary.main" sx={{ minWidth: 92 }}>
                      {formatBps(metrics.current_wan_rx_bps)}
                    </Typography>
                    <Typography variant="caption" color="text.secondary">
                      Peak {formatBps(metrics.peak_wan_rx_bps)} · Total {formatBytes(metrics.total_wan_rx_bytes)}
                    </Typography>
                  </Stack>
                  <Stack direction="row" spacing={1.25} alignItems="baseline" flexWrap="wrap" useFlexGap>
                    <Box sx={{ width: 9, height: 9, borderRadius: '50%', bgcolor: 'success.main', alignSelf: 'center' }} />
                    <Typography variant="body2" color="text.secondary" sx={{ minWidth: 100 }}>
                      Upload (TX)
                    </Typography>
                    <Typography variant="subtitle2" fontWeight={700} color="success.main" sx={{ minWidth: 92 }}>
                      {formatBps(metrics.current_wan_tx_bps)}
                    </Typography>
                    <Typography variant="caption" color="text.secondary">
                      Peak {formatBps(metrics.peak_wan_tx_bps)} · Total {formatBytes(metrics.total_wan_tx_bytes)}
                    </Typography>
                  </Stack>
                </Stack>

                <TimeSeriesChart
                  timestamps={wanSeries.map((b) => b.ts)}
                  series={[
                    { key: 'rx', label: 'Download (RX)', color: theme.palette.primary.main, values: wanSeries.map((b) => b.rx_bps) },
                    { key: 'tx', label: 'Upload (TX)', color: theme.palette.success.main, values: wanSeries.map((b) => b.tx_bps) },
                  ]}
                  height={165}
                  minMaxY={100_000}
                  formatY={formatBps}
                  range={range}
                  domainStartMs={hasDomain ? viewStart : undefined}
                  domainEndMs={hasDomain ? viewEnd : undefined}
                  hoverTimeMs={syncedHoverMs}
                  onHoverTimeChange={setSyncedHoverMs}
                  onBrushZoom={(s, e) => setZoomWindow({ start: s, end: e })}
                  minBrushSpanMs={minZoomSpanMs}
                  emptyMessage="Collecting live WAN throughput samples…"
                />

                <Divider sx={{ my: 2 }} />

                <Stack direction="row" justifyContent="space-between" alignItems="center" flexWrap="wrap" gap={1} sx={{ mb: 1.25 }}>
                  <Typography variant="subtitle1" fontWeight={600}>
                    External Latency &amp; Packet Loss
                  </Typography>
                  <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
                    {latTargets.length === 0 ? (
                      <Typography variant="caption" color="text.secondary">
                        Running initial latency probes (1.1.1.1, 8.8.8.8)…
                      </Typography>
                    ) : (
                      latTargets.map((t, idx) => (
                        <Chip
                          key={t.target}
                          size="small"
                          variant="outlined"
                          sx={{ borderColor: latColors[idx % latColors.length] }}
                          label={`${t.label || t.target}: ${t.current_rtt_ms.toFixed(1)}ms · jitter ${t.jitter_ms.toFixed(1)}ms · loss ${t.packet_loss_pct.toFixed(0)}%`}
                        />
                      ))
                    )}
                  </Stack>
                </Stack>

                <TimeSeriesChart
                  timestamps={latTimestamps}
                  series={latChartSeries}
                  height={155}
                  minMaxY={25}
                  formatY={(v) => `${v.toFixed(v >= 10 ? 0 : 1)} ms`}
                  formatTooltipValue={(v) => `${v.toFixed(1)} ms`}
                  range={range}
                  domainStartMs={hasDomain ? viewStart : undefined}
                  domainEndMs={hasDomain ? viewEnd : undefined}
                  hoverTimeMs={syncedHoverMs}
                  onHoverTimeChange={setSyncedHoverMs}
                  onBrushZoom={(s, e) => setZoomWindow({ start: s, end: e })}
                  minBrushSpanMs={minZoomSpanMs}
                  emptyMessage="Collecting WAN latency samples…"
                />

                <Typography variant="caption" color="text.secondary" display="block" sx={{ mt: 0.75, textAlign: 'right' }}>
                  Hover to sync crosshair · click &amp; drag across either chart to zoom in
                </Typography>
              </CardContent>
            </Card>
          );
        };

        type SortField = 'label' | 'rx' | 'tx' | 'total';
        const toggleSort = (
          cur: { field: SortField; dir: 'asc' | 'desc' },
          field: SortField,
        ): { field: SortField; dir: 'asc' | 'desc' } =>
          cur.field === field
            ? { field, dir: cur.dir === 'asc' ? 'desc' : 'asc' }
            : { field, dir: field === 'label' ? 'asc' : 'desc' };

        const sortRows = <T extends { label: string; rx_bps: number; tx_bps: number; rx_bytes_sum: number; tx_bytes_sum: number }>(
          rows: T[],
          sort: { field: SortField; dir: 'asc' | 'desc' },
        ): T[] => {
          const mult = sort.dir === 'asc' ? 1 : -1;
          return [...rows].sort((a, b) => {
            switch (sort.field) {
              case 'label':
                return mult * a.label.localeCompare(b.label, undefined, { numeric: true, sensitivity: 'base' });
              case 'rx':
                return mult * (a.rx_bps - b.rx_bps);
              case 'tx':
                return mult * (a.tx_bps - b.tx_bps);
              case 'total':
              default:
                return mult * (a.rx_bytes_sum + a.tx_bytes_sum - (b.rx_bytes_sum + b.tx_bytes_sum));
            }
          });
        };

        const renderTopDevicesCard = (title: string, direction: 'inbound' | 'outbound') => {
          if (!metrics || !hasNodes) return null;
          const isIn = direction === 'inbound';
          const rows = isIn ? (metrics.top_inbound_devices ?? []) : (metrics.top_outbound_devices ?? []);
          const maxVal = Math.max(1, ...rows.map((d) => (isIn ? d.rx_bytes : d.tx_bytes)));
          const accentColor = isIn ? 'primary' : 'success';
          return (
            <Card variant="outlined" sx={{ height: '100%' }}>
              <CardContent>
                <Stack direction="row" justifyContent="space-between" alignItems="center" sx={{ mb: 1 }}>
                  <Typography variant="h6">
                    {title} ({range})
                  </Typography>
                  <Button size="small" onClick={() => navigate('/devices')}>
                    All Devices
                  </Button>
                </Stack>
                {rows.length === 0 ? (
                  <Typography variant="body2" color="text.secondary" sx={{ py: 2 }}>
                    Collecting per-device usage samples (30s intervals)…
                  </Typography>
                ) : (
                  <TableContainer>
                    <Table size="small">
                      <TableHead>
                        <TableRow>
                          <TableCell>Device</TableCell>
                          <TableCell align="right">{isIn ? 'Download' : 'Upload'}</TableCell>
                          <TableCell align="right">Peak</TableCell>
                        </TableRow>
                      </TableHead>
                      <TableBody>
                        {rows.map((d) => {
                          const bytes = isIn ? d.rx_bytes : d.tx_bytes;
                          const peak = isIn ? d.peak_rx_bps : d.peak_tx_bps;
                          const pct = Math.min(100, Math.round((bytes / maxVal) * 100));
                          const vColor = d.vlan_id > 0 ? vlanColorMap.get(d.vlan_id) : undefined;
                          return (
                            <TableRow
                              key={`${direction}-${d.device_id}`}
                              hover
                              onClick={() => navigate(`/devices?device=${encodeURIComponent(d.device_id)}`)}
                              sx={{ cursor: 'pointer' }}
                            >
                              <TableCell sx={{ width: '55%' }}>
                                <Stack spacing={0.5}>
                                  <Stack direction="row" spacing={0.75} alignItems="center" flexWrap="wrap" useFlexGap>
                                    <Typography variant="body2" fontWeight={600} noWrap>
                                      {d.display_name}
                                    </Typography>
                                    {d.connection_type && (
                                      <Chip
                                        size="small"
                                        variant="outlined"
                                        label={d.connection_type === 'wireless' ? 'Wi-Fi' : 'Wired'}
                                        sx={{ height: 18, fontSize: 10 }}
                                      />
                                    )}
                                    {d.vlan_id > 0 && (
                                      <Chip
                                        size="small"
                                        variant="outlined"
                                        label={`V${d.vlan_id}`}
                                        sx={{
                                          height: 18,
                                          fontSize: 10,
                                          ...(vColor ? { borderColor: vColor, color: vColor } : {}),
                                        }}
                                      />
                                    )}
                                  </Stack>
                                  <LinearProgress variant="determinate" value={pct} color={accentColor} sx={{ height: 4, borderRadius: 2 }} />
                                </Stack>
                              </TableCell>
                              <TableCell align="right" sx={{ whiteSpace: 'nowrap', fontWeight: 600 }}>
                                {formatBytes(bytes)}
                              </TableCell>
                              <TableCell align="right" sx={{ whiteSpace: 'nowrap', color: 'text.secondary' }}>
                                {formatBps(peak)}
                              </TableCell>
                            </TableRow>
                          );
                        })}
                      </TableBody>
                    </Table>
                  </TableContainer>
                )}
              </CardContent>
            </Card>
          );
        };

        const renderTile = (tileID: DashboardTileID, tileSpan: TileSpan): React.ReactNode | null => {
          switch (tileID) {
            case 'inventory':
              return (
                <Box
                  sx={{
                    display: 'grid',
                    gridTemplateColumns: {
                      xs: 'repeat(2, minmax(0, 1fr))',
                      sm: 'repeat(3, minmax(0, 1fr))',
                      lg: 'repeat(6, minmax(0, 1fr))',
                    },
                    gap: 1.25,
                  }}
                >
                  {cards.map((c) => (
                    <Card
                      key={c.label}
                      variant="outlined"
                      onClick={() => navigate(c.to)}
                      sx={{
                        cursor: 'pointer',
                        transition: 'border-color 150ms ease, transform 150ms ease',
                        '&:hover': { borderColor: 'primary.main', transform: 'translateY(-1px)' },
                      }}
                    >
                      <CardContent sx={{ py: 0.9, px: 1.25, '&:last-child': { pb: 0.9 } }}>
                        <Stack direction="row" alignItems="center" justifyContent="space-between" spacing={1}>
                          <Stack direction="row" alignItems="center" spacing={0.75} sx={{ minWidth: 0 }}>
                            {c.icon}
                            <Typography variant="body2" color="text.secondary" noWrap>
                              {c.label}
                            </Typography>
                          </Stack>
                          <Stack direction="row" alignItems="baseline" spacing={0.5} sx={{ flexShrink: 0 }}>
                            <Typography variant="subtitle1" fontWeight={700} lineHeight={1}>
                              {c.value}
                            </Typography>
                            {c.sub && (
                              <Typography variant="caption" color="text.secondary" sx={{ fontSize: 10 }}>
                                ({c.sub})
                              </Typography>
                            )}
                          </Stack>
                        </Stack>
                      </CardContent>
                    </Card>
                  ))}
                </Box>
              );

            case 'node_health': {
              if (!metrics || (metrics.node_health?.length ?? 0) === 0) return null;
              const isSkinny = tileSpan <= 6;
              return (
                <Card variant="outlined" sx={{ height: '100%' }}>
                  <CardContent sx={{ py: 1.25, '&:last-child': { pb: 1.25 } }}>
                    <Stack direction="row" justifyContent="space-between" alignItems="center" sx={{ mb: 0.75 }}>
                      <Stack direction="row" spacing={1} alignItems="center">
                        <Typography variant="subtitle1" fontWeight={600}>
                          Node Health
                        </Typography>
                        {(fwStatus?.updates_count ?? 0) > 0 && (
                          <Chip
                            size="small"
                            color="warning"
                            label={`${fwStatus?.updates_count} firmware update${fwStatus?.updates_count === 1 ? '' : 's'}`}
                            onClick={() => navigate('/nodes')}
                            sx={{ height: 20, fontSize: 10.5 }}
                          />
                        )}
                      </Stack>
                      <Button size="small" onClick={() => navigate('/nodes')}>
                        Manage Nodes
                      </Button>
                    </Stack>
                    {isSkinny ? (
                      <Stack divider={<Divider flexItem />} spacing={0.75}>
                        {(metrics.node_health ?? []).map((n) => {
                          const isOnline = n.status === 'online';
                          const loadColor = n.load_1m >= 4 ? 'error.main' : n.load_1m >= 2 ? 'warning.main' : 'text.primary';
                          const cpuColor = n.cpu_pct >= 90 ? 'error.main' : n.cpu_pct >= 75 ? 'warning.main' : 'text.primary';
                          const memColor = n.mem_used_pct >= 90 ? 'error.main' : n.mem_used_pct >= 80 ? 'warning.main' : 'text.primary';
                          return (
                            <Box
                              key={n.node_id}
                              onClick={() => setSelectedNodeID(n.node_id)}
                              sx={{
                                py: 0.5,
                                px: 0.75,
                                borderRadius: 1.5,
                                cursor: 'pointer',
                                '&:hover': { bgcolor: 'action.hover' },
                              }}
                            >
                              {/* Row 1: Node name, status, role, uptime */}
                              <Stack direction="row" alignItems="center" justifyContent="space-between" spacing={1}>
                                <Stack direction="row" spacing={0.75} alignItems="center" sx={{ minWidth: 0 }}>
                                  <Box
                                    sx={{
                                      width: 8,
                                      height: 8,
                                      borderRadius: '50%',
                                      bgcolor: isOnline ? 'success.main' : 'error.main',
                                      flexShrink: 0,
                                    }}
                                  />
                                  <Typography variant="body2" fontWeight={600} noWrap>
                                    {n.display_name}
                                  </Typography>
                                  {n.role && (
                                    <Chip
                                      size="small"
                                      variant="outlined"
                                      color={n.role === 'gateway' ? 'primary' : 'default'}
                                      label={n.role}
                                      sx={{ height: 18, fontSize: 10 }}
                                    />
                                  )}
                                  {fwByNode[n.node_id]?.update_available && (
                                    <Tooltip title={`OpenWRT ${fwByNode[n.node_id].latest_version} available (running ${fwByNode[n.node_id].current_version})`}>
                                      <Chip
                                        size="small"
                                        color="warning"
                                        label={`FW → ${fwByNode[n.node_id].latest_version}`}
                                        onClick={(e) => {
                                          e.stopPropagation();
                                          navigate('/nodes');
                                        }}
                                        sx={{ height: 18, fontSize: 10 }}
                                      />
                                    </Tooltip>
                                  )}
                                </Stack>
                                <Typography variant="caption" color="text.secondary" sx={{ whiteSpace: 'nowrap' }}>
                                  {n.has_metrics ? formatUptime(n.uptime_sec) : '—'}
                                </Typography>
                              </Stack>
                              {/* Row 2: Health metrics */}
                              <Stack
                                direction="row"
                                spacing={1.25}
                                flexWrap="wrap"
                                useFlexGap
                                sx={{ mt: 0.4, pl: 2 }}
                              >
                                <Typography variant="caption" fontFamily="monospace" sx={{ color: n.has_metrics ? loadColor : 'text.secondary' }}>
                                  Load {n.has_metrics ? `${n.load_1m.toFixed(2)}/${n.load_5m.toFixed(2)}/${n.load_15m.toFixed(2)}` : '—'}
                                </Typography>
                                <Typography variant="caption" fontFamily="monospace" sx={{ color: n.has_metrics ? cpuColor : 'text.secondary' }}>
                                  CPU {n.has_metrics ? `${n.cpu_pct.toFixed(0)}%` : '—'}
                                </Typography>
                                <Tooltip
                                  title={
                                    n.has_metrics && n.mem_total_bytes > 0
                                      ? `${formatBytes(n.mem_used_bytes)} / ${formatBytes(n.mem_total_bytes)}`
                                      : ''
                                  }
                                >
                                  <Typography variant="caption" fontFamily="monospace" sx={{ color: n.has_metrics ? memColor : 'text.secondary' }}>
                                    RAM {n.has_metrics && n.mem_total_bytes > 0 ? `${n.mem_used_pct.toFixed(0)}%` : '—'}
                                  </Typography>
                                </Tooltip>
                                {n.has_metrics && n.temp_c && n.temp_c > 0 && (
                                  <Typography variant="caption" fontFamily="monospace" color="text.secondary">
                                    {n.temp_c.toFixed(1)}°C
                                  </Typography>
                                )}
                                <Typography variant="caption" color="text.secondary">
                                  {n.has_metrics ? `${n.clients_wifi}W / ${n.clients_wired}E` : '—'}
                                </Typography>
                              </Stack>
                            </Box>
                          );
                        })}
                      </Stack>
                    ) : (
                      <TableContainer>
                        <Table size="small">
                          <TableHead>
                            <TableRow>
                              <TableCell>Node</TableCell>
                              <TableCell align="right">Load (1/5/15m)</TableCell>
                              <TableCell align="right">CPU</TableCell>
                              <TableCell align="right">RAM</TableCell>
                              <TableCell align="right">Temp</TableCell>
                              <TableCell align="right">Clients</TableCell>
                              <TableCell align="right">Uptime</TableCell>
                            </TableRow>
                          </TableHead>
                          <TableBody>
                            {(metrics.node_health ?? []).map((n) => {
                              const isOnline = n.status === 'online';
                              const loadColor = n.load_1m >= 4 ? 'error.main' : n.load_1m >= 2 ? 'warning.main' : 'text.primary';
                              const cpuColor = n.cpu_pct >= 90 ? 'error.main' : n.cpu_pct >= 75 ? 'warning.main' : 'text.primary';
                              const memColor = n.mem_used_pct >= 90 ? 'error.main' : n.mem_used_pct >= 80 ? 'warning.main' : 'text.primary';
                              return (
                                <TableRow
                                  key={n.node_id}
                                  hover
                                  onClick={() => setSelectedNodeID(n.node_id)}
                                  sx={{ cursor: 'pointer', '& td': { py: 0.65, whiteSpace: 'nowrap' } }}
                                >
                                  <TableCell>
                                    <Stack direction="row" spacing={0.75} alignItems="center">
                                      <Box
                                        sx={{
                                          width: 8,
                                          height: 8,
                                          borderRadius: '50%',
                                          bgcolor: isOnline ? 'success.main' : 'error.main',
                                          flexShrink: 0,
                                        }}
                                      />
                                      <Typography variant="body2" fontWeight={600}>
                                        {n.display_name}
                                      </Typography>
                                      {n.role && (
                                        <Chip
                                          size="small"
                                          variant="outlined"
                                          color={n.role === 'gateway' ? 'primary' : 'default'}
                                          label={n.role}
                                          sx={{ height: 18, fontSize: 10 }}
                                        />
                                      )}
                                      {fwByNode[n.node_id]?.update_available && (
                                        <Tooltip title={`OpenWRT ${fwByNode[n.node_id].latest_version} available (running ${fwByNode[n.node_id].current_version})`}>
                                          <Chip
                                            size="small"
                                            color="warning"
                                            label={`FW → ${fwByNode[n.node_id].latest_version}`}
                                            onClick={(e) => {
                                              e.stopPropagation();
                                              navigate('/nodes');
                                            }}
                                            sx={{ height: 18, fontSize: 10 }}
                                          />
                                        </Tooltip>
                                      )}
                                    </Stack>
                                  </TableCell>
                                  <TableCell align="right">
                                    <Typography variant="body2" fontFamily="monospace" sx={{ color: n.has_metrics ? loadColor : 'text.secondary' }}>
                                      {n.has_metrics ? `${n.load_1m.toFixed(2)} / ${n.load_5m.toFixed(2)} / ${n.load_15m.toFixed(2)}` : '—'}
                                    </Typography>
                                  </TableCell>
                                  <TableCell align="right">
                                    <Typography variant="body2" fontFamily="monospace" sx={{ color: n.has_metrics ? cpuColor : 'text.secondary' }}>
                                      {n.has_metrics ? `${n.cpu_pct.toFixed(0)}%` : '—'}
                                    </Typography>
                                  </TableCell>
                                  <TableCell align="right">
                                    <Tooltip
                                      title={
                                        n.has_metrics && n.mem_total_bytes > 0
                                          ? `${formatBytes(n.mem_used_bytes)} / ${formatBytes(n.mem_total_bytes)}`
                                          : ''
                                      }
                                    >
                                      <Typography variant="body2" fontFamily="monospace" sx={{ color: n.has_metrics ? memColor : 'text.secondary' }}>
                                        {n.has_metrics && n.mem_total_bytes > 0 ? `${n.mem_used_pct.toFixed(0)}%` : '—'}
                                      </Typography>
                                    </Tooltip>
                                  </TableCell>
                                  <TableCell align="right">
                                    <Typography variant="body2" fontFamily="monospace" color="text.secondary">
                                      {n.has_metrics && n.temp_c && n.temp_c > 0 ? `${n.temp_c.toFixed(1)}°C` : '—'}
                                    </Typography>
                                  </TableCell>
                                  <TableCell align="right">
                                    <Typography variant="body2" color="text.secondary">
                                      {n.has_metrics ? `${n.clients_wifi}W / ${n.clients_wired}E` : '—'}
                                    </Typography>
                                  </TableCell>
                                  <TableCell align="right">
                                    <Typography variant="body2" color="text.secondary">
                                      {n.has_metrics ? formatUptime(n.uptime_sec) : '—'}
                                    </Typography>
                                  </TableCell>
                                </TableRow>
                              );
                            })}
                          </TableBody>
                        </Table>
                      </TableContainer>
                    )}
                  </CardContent>
                </Card>
              );
            }

            case 'wan_graphs':
              return renderWanGraphsCard();

            case 'vlan_traffic': {
              if (!metrics || !hasNodes) return null;
              const sortedVLANs = sortRows(metrics.vlan_traffic, vlanSort);
              return (
                <Card variant="outlined" sx={{ height: '100%' }}>
                  <CardContent>
                    <Typography variant="h6" gutterBottom>
                      Traffic by VLAN ({range})
                    </Typography>
                    <TableContainer>
                      <Table size="small">
                        <TableHead>
                          <TableRow>
                            <TableCell sortDirection={vlanSort.field === 'label' ? vlanSort.dir : false}>
                              <TableSortLabel
                                active={vlanSort.field === 'label'}
                                direction={vlanSort.field === 'label' ? vlanSort.dir : 'asc'}
                                onClick={() => setVlanSort((s) => toggleSort(s, 'label'))}
                              >
                                VLAN
                              </TableSortLabel>
                            </TableCell>
                            <TableCell align="right" sortDirection={vlanSort.field === 'rx' ? vlanSort.dir : false}>
                              <TableSortLabel
                                active={vlanSort.field === 'rx'}
                                direction={vlanSort.field === 'rx' ? vlanSort.dir : 'desc'}
                                onClick={() => setVlanSort((s) => toggleSort(s, 'rx'))}
                              >
                                RX Rate
                              </TableSortLabel>
                            </TableCell>
                            <TableCell align="right" sortDirection={vlanSort.field === 'tx' ? vlanSort.dir : false}>
                              <TableSortLabel
                                active={vlanSort.field === 'tx'}
                                direction={vlanSort.field === 'tx' ? vlanSort.dir : 'desc'}
                                onClick={() => setVlanSort((s) => toggleSort(s, 'tx'))}
                              >
                                TX Rate
                              </TableSortLabel>
                            </TableCell>
                            <TableCell align="right" sortDirection={vlanSort.field === 'total' ? vlanSort.dir : false}>
                              <TableSortLabel
                                active={vlanSort.field === 'total'}
                                direction={vlanSort.field === 'total' ? vlanSort.dir : 'desc'}
                                onClick={() => setVlanSort((s) => toggleSort(s, 'total'))}
                              >
                                Total ({range})
                              </TableSortLabel>
                            </TableCell>
                          </TableRow>
                        </TableHead>
                        <TableBody>
                          {sortedVLANs.length === 0 ? (
                            <TableRow>
                              <TableCell colSpan={4} align="center" sx={{ py: 2, color: 'text.secondary' }}>
                                Collecting VLAN interface counters…
                              </TableCell>
                            </TableRow>
                          ) : (
                            sortedVLANs.map((row) => {
                              const c = row.vlan_id ? vlanColorMap.get(row.vlan_id) : undefined;
                              return (
                                <TableRow key={row.key}>
                                  <TableCell>
                                    <Chip
                                      size="small"
                                      label={row.label}
                                      variant="outlined"
                                      sx={c ? { borderColor: c, color: c } : undefined}
                                    />
                                  </TableCell>
                                  <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>{formatBps(row.rx_bps)}</TableCell>
                                  <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>{formatBps(row.tx_bps)}</TableCell>
                                  <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>{formatBytes(row.rx_bytes_sum + row.tx_bytes_sum)}</TableCell>
                                </TableRow>
                              );
                            })
                          )}
                        </TableBody>
                      </Table>
                    </TableContainer>
                  </CardContent>
                </Card>
              );
            }

            case 'wifi_traffic': {
              if (!metrics || !hasNodes) return null;
              const networkRows = sortRows(
                [
                  { ...metrics.wired_traffic, isWired: true, displayLabel: metrics.wired_traffic.label },
                  ...metrics.ssid_traffic.map((r) => ({ ...r, isWired: false, displayLabel: `Wi-Fi: ${r.label}` })),
                ],
                wifiSort,
              );
              return (
                <Card variant="outlined" sx={{ height: '100%' }}>
                  <CardContent>
                    <Typography variant="h6" gutterBottom>
                      Traffic by Wi-Fi SSID &amp; Wired Access ({range})
                    </Typography>
                    <TableContainer>
                      <Table size="small">
                        <TableHead>
                          <TableRow>
                            <TableCell sortDirection={wifiSort.field === 'label' ? wifiSort.dir : false}>
                              <TableSortLabel
                                active={wifiSort.field === 'label'}
                                direction={wifiSort.field === 'label' ? wifiSort.dir : 'asc'}
                                onClick={() => setWifiSort((s) => toggleSort(s, 'label'))}
                              >
                                Network
                              </TableSortLabel>
                            </TableCell>
                            <TableCell align="right" sortDirection={wifiSort.field === 'rx' ? wifiSort.dir : false}>
                              <TableSortLabel
                                active={wifiSort.field === 'rx'}
                                direction={wifiSort.field === 'rx' ? wifiSort.dir : 'desc'}
                                onClick={() => setWifiSort((s) => toggleSort(s, 'rx'))}
                              >
                                RX Rate
                              </TableSortLabel>
                            </TableCell>
                            <TableCell align="right" sortDirection={wifiSort.field === 'tx' ? wifiSort.dir : false}>
                              <TableSortLabel
                                active={wifiSort.field === 'tx'}
                                direction={wifiSort.field === 'tx' ? wifiSort.dir : 'desc'}
                                onClick={() => setWifiSort((s) => toggleSort(s, 'tx'))}
                              >
                                TX Rate
                              </TableSortLabel>
                            </TableCell>
                            <TableCell align="right" sortDirection={wifiSort.field === 'total' ? wifiSort.dir : false}>
                              <TableSortLabel
                                active={wifiSort.field === 'total'}
                                direction={wifiSort.field === 'total' ? wifiSort.dir : 'desc'}
                                onClick={() => setWifiSort((s) => toggleSort(s, 'total'))}
                              >
                                Total ({range})
                              </TableSortLabel>
                            </TableCell>
                          </TableRow>
                        </TableHead>
                        <TableBody>
                          {networkRows.map((row) => (
                            <TableRow key={row.key}>
                              <TableCell sx={row.isWired ? { fontWeight: 600 } : undefined}>
                                {row.displayLabel}
                              </TableCell>
                              <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>{formatBps(row.rx_bps)}</TableCell>
                              <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>{formatBps(row.tx_bps)}</TableCell>
                              <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>
                                {formatBytes(row.rx_bytes_sum + row.tx_bytes_sum)}
                              </TableCell>
                            </TableRow>
                          ))}
                        </TableBody>
                      </Table>
                    </TableContainer>
                  </CardContent>
                </Card>
              );
            }

            case 'top_inbound':
              return renderTopDevicesCard('Top Devices · Inbound', 'inbound');

            case 'top_outbound':
              return renderTopDevicesCard('Top Devices · Outbound', 'outbound');

            case 'connection_map':
              if (!hasNodes) return null;
              return <ConnectionMapTile />;

            case 'syslog_issues':
              if (!logSummary || (logSummary.recent_issues?.length ?? 0) === 0) return null;
              return (
                <Card variant="outlined" sx={{ height: '100%' }}>
                  <CardContent>
                    <Stack direction="row" justifyContent="space-between" alignItems="center" sx={{ mb: 1 }}>
                      <Stack direction="row" spacing={1} alignItems="center">
                        <Typography variant="h6">Recent Syslog Warnings &amp; Errors (24h)</Typography>
                        {logSummary.error_count > 0 && (
                          <Chip size="small" color="error" label={`${logSummary.error_count} Errors`} />
                        )}
                        {logSummary.warning_count > 0 && (
                          <Chip size="small" color="warning" label={`${logSummary.warning_count} Warnings`} />
                        )}
                      </Stack>
                      <Button size="small" onClick={() => navigate('/logs?severity_max=4')}>
                        View All in Log Explorer
                      </Button>
                    </Stack>
                    <List dense disablePadding>
                      {logSummary.recent_issues.slice(0, 6).map((item) => (
                        <ListItem
                          key={item.id}
                          divider
                          disableGutters
                          sx={{ cursor: 'pointer' }}
                          onClick={() => navigate(`/logs?severity_max=4${item.node_id ? `&node_id=${encodeURIComponent(item.node_id)}` : ''}`)}
                        >
                          <ListItemText
                            primary={
                              <Stack direction="row" spacing={1} alignItems="center">
                                <Chip
                                  size="small"
                                  color={item.severity <= 3 ? 'error' : 'warning'}
                                  label={item.severity <= 3 ? 'ERR' : 'WARN'}
                                />
                                <Chip
                                  size="small"
                                  variant="outlined"
                                  label={item.node_name || item.source_host || 'Unassigned'}
                                />
                                <Typography variant="body2" fontFamily="monospace" noWrap>
                                  {item.app_name ? `[${item.app_name}] ` : ''}
                                  {item.message}
                                </Typography>
                              </Stack>
                            }
                            secondary={new Date(item.event_ts || item.received_at).toLocaleString()}
                          />
                        </ListItem>
                      ))}
                    </List>
                  </CardContent>
                </Card>
              );

            case 'wifi_airtime':
              return <WiFiAirtimeTile range={range} />;

            case 'top_dns':
              return <TopDNSTile range={range} />;

            case 'top_connections':
              return <TopConnectionsTile />;

            case 'wan_speedtest':
              return <WANSpeedTestTile />;

            case 'watched_devices':
              return <WatchedDevicesTile />;

            case 'drift_changes':
              if (changes.length === 0) return null;
              return (
                <Card variant="outlined" sx={{ height: '100%' }}>
                  <CardContent>
                    <Typography variant="h6" gutterBottom>
                      Recent Environment Drift &amp; Changes
                    </Typography>
                    <List dense disablePadding>
                      {changes.slice(0, 6).map((ch) => (
                        <ListItem key={ch.id} divider disableGutters>
                          <ListItemText
                            primary={ch.summary}
                            secondary={new Date(ch.detected_at).toLocaleString()}
                          />
                          <Chip size="small" variant="outlined" label={ch.change_type} />
                        </ListItem>
                      ))}
                    </List>
                  </CardContent>
                </Card>
              );

            default:
              return null;
          }
        };

        const activeTiles = layout
          .filter((t) => t.visible)
          .map((tile) => ({ tile, content: renderTile(tile.id, tile.span) }))
          .filter((entry) => entry.content !== null);

        return (
          <Grid container spacing={2.5}>
            {activeTiles.map(({ tile, content }, idx) => (
              <DashboardTileShell
                key={tile.id}
                tile={tile}
                editing={editingLayout}
                index={idx}
                totalVisible={activeTiles.length}
                isDragOver={dragOverTile === tile.id && draggedTile !== tile.id}
                onDragStart={setDraggedTile}
                onDragOver={(e, id) => {
                  e.preventDefault();
                  setDragOverTile(id);
                }}
                onDrop={handleDropTile}
                onDragEnd={() => {
                  setDraggedTile(null);
                  setDragOverTile(null);
                }}
                onMove={handleMoveTile}
                onResize={handleResizeTile}
                onHide={handleHideTile}
              >
                {content}
              </DashboardTileShell>
            ))}
          </Grid>
        );
      })()}
      <NodeMetricsDrawer nodeId={selectedNodeID} onClose={() => setSelectedNodeID(null)} />
    </Stack>
  );
}
