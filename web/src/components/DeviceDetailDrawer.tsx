import { useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import {
  Alert,
  Box,
  Button,
  Card,
  CardContent,
  Checkbox,
  Chip,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  Divider,
  Drawer,
  FormControl,
  FormControlLabel,
  Grid2 as Grid,
  IconButton,
  InputLabel,
  MenuItem,
  Select,
  Stack,
  Switch,
  TextField,
  ToggleButton,
  ToggleButtonGroup,
  Tooltip,
  Typography,
  useTheme,
} from '@mui/material';
import CloseIcon from '@mui/icons-material/Close';
import HubOutlinedIcon from '@mui/icons-material/HubOutlined';
import LoginOutlinedIcon from '@mui/icons-material/LoginOutlined';
import ArchiveOutlinedIcon from '@mui/icons-material/ArchiveOutlined';
import UnarchiveOutlinedIcon from '@mui/icons-material/UnarchiveOutlined';
import DeleteOutlineIcon from '@mui/icons-material/DeleteOutline';
import CallSplitOutlinedIcon from '@mui/icons-material/CallSplitOutlined';
import PauseOutlinedIcon from '@mui/icons-material/PauseOutlined';
import PlayArrowOutlinedIcon from '@mui/icons-material/PlayArrowOutlined';
import WifiOutlinedIcon from '@mui/icons-material/WifiOutlined';
import SettingsEthernetOutlinedIcon from '@mui/icons-material/SettingsEthernetOutlined';
import ArrowForwardIcon from '@mui/icons-material/ArrowForward';
import ZoomInIcon from '@mui/icons-material/ZoomIn';
import ZoomOutIcon from '@mui/icons-material/ZoomOut';
import CenterFocusStrongIcon from '@mui/icons-material/CenterFocusStrong';

import {
  api,
  ApiError,
  ConnectedDevice,
  DeviceTrafficHistoryResponse,
  DeviceWANPathResult,
  TrafficSample,
  UsageTrackerStatus,
} from '../api/client';
import { useAuth } from '../context/AuthContext';
import { vlanColor } from './vlanColors';
import { TimeSeriesChart } from './TimeSeriesChart';

const CATEGORIES = [
  'phone',
  'laptop',
  'desktop',
  'server',
  'iot',
  'camera',
  'tv',
  'printer',
  'gaming',
  'network',
  'other',
];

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

function formatAddressMode(mode: string, ipVersion?: number): string {
  switch (mode) {
    case 'dhcp_dynamic':
      return ipVersion === 6 ? 'DHCPv6 Dynamic' : 'DHCP Dynamic';
    case 'dhcp_static':
      return ipVersion === 6 ? 'DHCPv6 Static' : 'DHCP Static';
    case 'static_manual':
      return 'Static IP';
    case 'external_dhcp':
      return 'External DHCP';
    default:
      return ipVersion === 6 ? 'SLAAC / Auto' : 'Unknown';
  }
}

interface DeviceDetailDrawerProps {
  deviceId: string | null;
  vlanColorMap?: Map<number, string>;
  watchSuggestionReasons?: string[];
  onClose: () => void;
  onChanged: () => void;
}

export function DeviceDetailDrawer({
  deviceId,
  vlanColorMap,
  watchSuggestionReasons,
  onClose,
  onChanged,
}: DeviceDetailDrawerProps) {
  const { auth } = useAuth();
  const navigate = useNavigate();
  const theme = useTheme();
  const canEdit = auth?.can_edit ?? false;

  const [device, setDevice] = useState<ConnectedDevice | null>(null);
  const [wanPath, setWanPath] = useState<DeviceWANPathResult | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);

  // Editable fields
  const [customName, setCustomName] = useState('');
  const [category, setCategory] = useState('other');
  const [notes, setNotes] = useState('');
  const [managementURL, setManagementURL] = useState('');
  const [archiveExempt, setArchiveExempt] = useState(false);
  const [watched, setWatched] = useState(false);

  // Live traffic SSE stream
  const [samples, setSamples] = useState<TrafficSample[]>([]);
  const [paused, setPaused] = useState(false);
  const [trafficRange, setTrafficRange] = useState<'live' | '1h' | '6h' | '12h' | '24h' | '7d' | '30d'>('live');
  const [history, setHistory] = useState<DeviceTrafficHistoryResponse | null>(null);
  const [trackerStatus, setTrackerStatus] = useState<UsageTrackerStatus | null>(null);
  const [installDialogOpen, setInstallDialogOpen] = useState(false);
  const [installingNLBW, setInstallingNLBW] = useState(false);
  const [installNotice, setInstallNotice] = useState<string | null>(null);
  const [zoomWindow, setZoomWindow] = useState<{ start: number; end: number } | null>(null);

  // One-click conntrack_acct modal
  const [conntrackDialogOpen, setConntrackDialogOpen] = useState(false);
  const [conntrackPersist, setConntrackPersist] = useState(true);
  const [enablingConntrack, setEnablingConntrack] = useState(false);

  useEffect(() => {
    if (!deviceId) {
      setDevice(null);
      setWanPath(null);
      setSamples([]);
      return;
    }
    let cancelled = false;
    setError(null);
    setSamples([]);
    setHistory(null);
    setPaused(false);
    setZoomWindow(null);
    setInstallNotice(null);
    void (async () => {
      try {
        const res = await api.getDevice(deviceId);
        if (cancelled) return;
        setDevice(res.device);
        setWanPath(res.path);
        setCustomName(res.device.custom_name ?? '');
        setCategory(res.device.category || 'other');
        setNotes(res.device.notes ?? '');
        setManagementURL(res.device.management_url ?? '');
        setArchiveExempt(res.device.archive_exempt);
        setWatched(Boolean(res.device.watched));
      } catch (err) {
        if (!cancelled) {
          setError(err instanceof ApiError ? err.message : 'Failed to load device details');
        }
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [deviceId]);

  // Load historical per-device usage data (used both for historical ranges and to seed Live view).
  useEffect(() => {
    if (!deviceId) return;
    let cancelled = false;
    const queryRange = trafficRange === 'live' ? '1h' : trafficRange;
    void api
      .getDeviceTrafficHistory(deviceId, queryRange)
      .then((res) => {
        if (cancelled) return;
        setHistory(res);
        setTrackerStatus(res.tracker_status);
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [deviceId, trafficRange]);

  // Strict on-demand SSE subscription: connects only while drawer is open and unpaused.
  useEffect(() => {
    if (!deviceId || paused) return;
    const es = new EventSource(`/api/v1/devices/${encodeURIComponent(deviceId)}/traffic/stream`, {
      withCredentials: true,
    });
    es.onmessage = (ev) => {
      try {
        const sample = JSON.parse(ev.data as string) as TrafficSample;
        setSamples((prev) => [...prev.slice(-299), sample]);
      } catch {
        // ignore malformed frame
      }
    };
    return () => {
      es.close();
    };
  }, [deviceId, paused]);

  const latestSample = samples.length > 0 ? samples[samples.length - 1] : null;

  const handleSave = async () => {
    if (!device) return;
    setSaving(true);
    setError(null);
    try {
      const updated = await api.patchDevice(device.id, {
        custom_name: customName,
        category,
        notes,
        management_url: managementURL,
        archive_exempt: archiveExempt,
        watched,
      });
      setDevice(updated);
      onChanged();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to save changes');
    } finally {
      setSaving(false);
    }
  };

  const handleArchiveToggle = async () => {
    if (!device) return;
    try {
      const action = device.status === 'archived' ? 'unarchive' : 'archive';
      const updated = await api.patchDevice(device.id, { action });
      setDevice(updated);
      onChanged();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to update archive status');
    }
  };

  const handleQuickWatchToggle = async (nextWatched: boolean) => {
    if (!device) return;
    setSaving(true);
    setError(null);
    try {
      const updated = await api.patchDevice(device.id, { watched: nextWatched });
      setDevice(updated);
      setWatched(Boolean(updated.watched));
      onChanged();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to update watched status');
    } finally {
      setSaving(false);
    }
  };

  const handleDismissWatchSuggestion = async () => {
    if (!device) return;
    setSaving(true);
    setError(null);
    try {
      const updated = await api.patchDevice(device.id, { watch_suggestion_dismissed: true });
      setDevice(updated);
      onChanged();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to dismiss watch suggestion');
    } finally {
      setSaving(false);
    }
  };

  const handleDelete = async () => {
    if (!device) return;
    if (!window.confirm(`Permanently delete "${device.display_name}" from device history?`)) return;
    try {
      await api.deleteDevice(device.id);
      onChanged();
      onClose();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to delete device');
    }
  };

  const handleSplit = async (ifaceId: string, mac: string) => {
    if (!device) return;
    if (!window.confirm(`Split interface ${mac} out into its own standalone device?`)) return;
    try {
      await api.splitDevice(device.id, ifaceId);
      const res = await api.getDevice(device.id);
      setDevice(res.device);
      setWanPath(res.path);
      onChanged();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to split interface');
    }
  };

  const handleEnableConntrack = async () => {
    if (!latestSample?.gateway_node_id) return;
    setEnablingConntrack(true);
    try {
      await api.enableConntrackAcct(latestSample.gateway_node_id, conntrackPersist);
      setConntrackDialogOpen(false);
      // Reset stream so it picks up the newly enabled conntrack accounting.
      setPaused(true);
      setTimeout(() => setPaused(false), 250);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to enable nf_conntrack_acct');
    } finally {
      setEnablingConntrack(false);
    }
  };

  const handleInstallNLBWMon = async () => {
    setInstallingNLBW(true);
    setError(null);
    try {
      const res = await api.installNLBWMon();
      setTrackerStatus(res.status);
      setInstallDialogOpen(false);
      setInstallNotice(
        `nlbwmon installed and running on ${res.status.gateway_node_name || 'gateway'} — exact per-device usage tracking is now active!`,
      );
      // Reconnect live traffic stream so it immediately switches to nlbwmon.
      setPaused(true);
      setTimeout(() => setPaused(false), 300);
      if (deviceId) {
        const queryRange = trafficRange === 'live' ? '1h' : trafficRange;
        void api.getDeviceTrafficHistory(deviceId, queryRange).then(setHistory).catch(() => {});
      }
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to install nlbwmon on gateway router');
    } finally {
      setInstallingNLBW(false);
    }
  };

  const rxColor = theme.palette.primary.main;
  const txColor = theme.palette.success.main;

  // Merge recent historical buckets + live SSE samples in Live mode, or show full historical series.
  const chartPoints = (() => {
    const histPts = (history?.series ?? []).map((p) => ({
      ts: p.ts,
      rx_bps: p.rx_bps,
      tx_bps: p.tx_bps,
    }));
    if (trafficRange !== 'live') {
      return histPts;
    }
    const livePts = samples.map((s) => ({
      ts: s.ts,
      rx_bps: s.rx_bps,
      tx_bps: s.tx_bps,
    }));
    if (histPts.length === 0) return livePts;
    if (livePts.length === 0) return histPts;
    const firstLiveMs = Date.parse(livePts[0].ts);
    const earlierHist = histPts.filter((p) => Date.parse(p.ts) < firstLiveMs - 1000);
    return [...earlierHist, ...livePts];
  })();

  const rangeDurationMs = (r: string): number => {
    switch (r) {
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
        return 0;
    }
  };

  // Compute time domain & zoom bounds (Zoom In stops at last 5 samples).
  const sampleMs = chartPoints.map((s) => Date.parse(s.ts)).filter((t) => Number.isFinite(t));
  let fullStart = sampleMs.length > 0 ? sampleMs[0] : 0;
  let fullEnd = sampleMs.length > 0 ? sampleMs[sampleMs.length - 1] : 0;
  if (trafficRange !== 'live') {
    const endAnchor = Math.max(Date.parse(history?.generated_at || '') || Date.now(), fullEnd || 0);
    fullEnd = endAnchor;
    fullStart = endAnchor - rangeDurationMs(trafficRange);
  }
  const hasDomain = (trafficRange !== 'live' && fullEnd > fullStart) || (sampleMs.length >= 2 && fullEnd > fullStart);
  const fullSpan = hasDomain ? fullEnd - fullStart : 0;
  const hasEnoughSamples = sampleMs.length >= 5;
  const last5Start = hasEnoughSamples ? sampleMs[sampleMs.length - 5] : fullStart;
  const minZoomSpanMs = hasEnoughSamples ? Math.max(4_000, fullEnd - last5Start) : fullSpan;

  const viewStart = hasDomain && zoomWindow ? Math.max(fullStart, zoomWindow.start) : fullStart;
  const viewEnd = hasDomain && zoomWindow ? Math.min(fullEnd, zoomWindow.end) : fullEnd;
  const curViewSpan = hasDomain ? viewEnd - viewStart : 0;
  const isZoomed = Boolean(hasDomain && zoomWindow && (viewStart > fullStart + 500 || viewEnd < fullEnd - 500));
  const atLiveEdge = !hasDomain || Math.abs(fullEnd - viewEnd) < 5_000;
  const canZoomIn = hasDomain && hasEnoughSamples && curViewSpan > minZoomSpanMs + 500;

  const handleZoomIn = () => {
    if (!canZoomIn) return;
    const nextSpan = Math.max(minZoomSpanMs, curViewSpan * 0.5);
    if (atLiveEdge) {
      setZoomWindow({
        start: Math.max(fullStart, fullEnd - nextSpan),
        end: fullEnd,
      });
      return;
    }
    const center = (viewStart + viewEnd) / 2;
    setZoomWindow({
      start: Math.max(fullStart, center - nextSpan / 2),
      end: Math.min(fullEnd, center + nextSpan / 2),
    });
  };

  const handleZoomOut = () => {
    if (!hasDomain || !isZoomed) return;
    const nextSpan = curViewSpan * 2;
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

  return (
    <Drawer
      anchor="right"
      open={Boolean(deviceId)}
      onClose={onClose}
      PaperProps={{ sx: { width: { xs: '100%', md: 680 }, p: { xs: 2, sm: 3 } } }}
    >
      {device ? (
        <Stack spacing={2.5}>
          {/* Header */}
          <Stack direction="row" alignItems="flex-start" justifyContent="space-between" spacing={1}>
            <Box sx={{ minWidth: 0 }}>
              <Stack direction="row" alignItems="center" spacing={1} flexWrap="wrap" useFlexGap>
                <Typography variant="h6" fontWeight={700} noWrap>
                  {device.display_name}
                </Typography>
                <Chip
                  size="small"
                  label={device.status}
                  color={device.status === 'online' ? 'success' : device.status === 'archived' ? 'warning' : 'default'}
                />
                {device.interfaces.length > 1 && (
                  <Chip size="small" variant="outlined" label={`${device.interfaces.length} MACs`} />
                )}
              </Stack>
              <Typography variant="caption" color="text.secondary">
                First seen {new Date(device.first_seen_at).toLocaleString()} · Last active {new Date(device.last_seen_at).toLocaleString()}
              </Typography>
            </Box>
            <Stack direction="row" spacing={0.5} alignItems="center">
              {device.management_url && (
                <Tooltip title={`Open login (${device.management_url})`}>
                  <IconButton
                    component="a"
                    href={device.management_url}
                    target="_blank"
                    rel="noopener noreferrer"
                    color="primary"
                    aria-label={`Open login for ${device.display_name}`}
                  >
                    <LoginOutlinedIcon />
                  </IconButton>
                </Tooltip>
              )}
              <IconButton onClick={onClose} aria-label="Close device details">
                <CloseIcon />
              </IconButton>
            </Stack>
          </Stack>

          {error && (
            <Alert severity="error" onClose={() => setError(null)}>
              {error}
            </Alert>
          )}

          {watchSuggestionReasons &&
            watchSuggestionReasons.length > 0 &&
            !device.watched &&
            !device.watch_suggestion_dismissed && (
              <Alert
                severity="info"
                action={
                  canEdit ? (
                    <Stack direction="row" spacing={0.75} alignItems="center">
                      <Button
                        size="small"
                        variant="contained"
                        disabled={saving}
                        onClick={() => void handleQuickWatchToggle(true)}
                      >
                        Watch
                      </Button>
                      <Button
                        size="small"
                        variant="outlined"
                        color="inherit"
                        disabled={saving}
                        onClick={() => void handleDismissWatchSuggestion()}
                      >
                        Dismiss
                      </Button>
                    </Stack>
                  ) : undefined
                }
              >
                <strong>Suggested to Watch:</strong> {watchSuggestionReasons.join(' · ')}
              </Alert>
            )}

          {/* Action Buttons */}
          <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
            <Button
              variant="contained"
              size="small"
              startIcon={<HubOutlinedIcon />}
              onClick={() => {
                onClose();
                navigate(`/topology?highlightDevice=${encodeURIComponent(device.id)}`);
              }}
            >
              Show Path on Topology
            </Button>
            {canEdit && (
              <>
                <Button
                  variant="outlined"
                  size="small"
                  startIcon={device.status === 'archived' ? <UnarchiveOutlinedIcon /> : <ArchiveOutlinedIcon />}
                  onClick={handleArchiveToggle}
                >
                  {device.status === 'archived' ? 'Unarchive' : 'Archive'}
                </Button>
                <Button
                  variant="outlined"
                  color="error"
                  size="small"
                  startIcon={<DeleteOutlineIcon />}
                  onClick={handleDelete}
                >
                  Delete
                </Button>
              </>
            )}
          </Stack>

          {/* LIVE & HISTORICAL TRAFFIC USAGE GRAPH */}
          <Card variant="outlined">
            <CardContent sx={{ pb: 2 }}>
              <Stack direction="row" alignItems="center" justifyContent="space-between" flexWrap="wrap" gap={1} sx={{ mb: 1 }}>
                <Stack direction="row" alignItems="center" spacing={1} flexWrap="wrap" useFlexGap>
                  <Typography variant="subtitle1" fontWeight={600}>
                    Traffic &amp; Usage
                  </Typography>
                  {(() => {
                    const src = latestSample?.source || trackerStatus?.active_source || '';
                    if (!src) return null;
                    const isExact = src === 'nlbwmon';
                    return (
                      <Chip
                        size="small"
                        color={isExact ? 'success' : 'default'}
                        variant={isExact ? 'filled' : 'outlined'}
                        label={
                          isExact
                            ? 'nlbwmon (Exact)'
                            : src === 'iw_station'
                              ? 'Fallback · Wi-Fi Station'
                              : src === 'nf_conntrack'
                                ? 'Fallback · Conntrack'
                                : src === 'fallback'
                                  ? 'Fallback · Wi-Fi / Conntrack'
                                  : src
                        }
                      />
                    );
                  })()}
                </Stack>
                <Stack direction="row" alignItems="center" spacing={0.25}>
                  <Tooltip title={canZoomIn ? 'Zoom in (stops at last 5 samples)' : 'At maximum zoom (or need 5+ samples)'}>
                    <span>
                      <IconButton size="small" onClick={handleZoomIn} disabled={!canZoomIn} aria-label="Zoom in live traffic">
                        <ZoomInIcon fontSize="small" />
                      </IconButton>
                    </span>
                  </Tooltip>
                  <Tooltip title="Zoom out">
                    <span>
                      <IconButton size="small" onClick={handleZoomOut} disabled={!isZoomed} aria-label="Zoom out live traffic">
                        <ZoomOutIcon fontSize="small" />
                      </IconButton>
                    </span>
                  </Tooltip>
                  <Tooltip title="Reset zoom">
                    <span>
                      <IconButton size="small" onClick={() => setZoomWindow(null)} disabled={!isZoomed} aria-label="Reset live traffic zoom">
                        <CenterFocusStrongIcon fontSize="small" />
                      </IconButton>
                    </span>
                  </Tooltip>
                  {trafficRange === 'live' && (
                    <Tooltip title={paused ? 'Resume live polling' : 'Pause live polling'}>
                      <IconButton size="small" onClick={() => setPaused((p) => !p)}>
                        {paused ? <PlayArrowOutlinedIcon fontSize="small" /> : <PauseOutlinedIcon fontSize="small" />}
                      </IconButton>
                    </Tooltip>
                  )}
                </Stack>
              </Stack>

              {/* Range / Mode Switcher */}
              <Box sx={{ mb: 1.25 }}>
                <ToggleButtonGroup
                  size="small"
                  exclusive
                  value={trafficRange}
                  onChange={(_, v: 'live' | '1h' | '6h' | '12h' | '24h' | '7d' | '30d' | null) => {
                    if (!v) return;
                    setTrafficRange(v);
                    setZoomWindow(null);
                  }}
                >
                  {(['live', '1h', '6h', '12h', '24h', '7d', '30d'] as const).map((r) => (
                    <ToggleButton key={r} value={r} sx={{ px: 1, py: 0.25, fontSize: 12 }}>
                      {r === 'live' ? 'Live' : r}
                    </ToggleButton>
                  ))}
                </ToggleButtonGroup>
              </Box>

              {installNotice && (
                <Alert severity="success" onClose={() => setInstallNotice(null)} sx={{ mb: 1.25 }}>
                  {installNotice}
                </Alert>
              )}

              {trackerStatus && !trackerStatus.nlbwmon_running && (
                <Alert
                  severity="info"
                  sx={{ mb: 1.25 }}
                  action={
                    canEdit && trackerStatus.can_install ? (
                      <Button size="small" color="inherit" variant="outlined" onClick={() => setInstallDialogOpen(true)}>
                        Install nlbwmon
                      </Button>
                    ) : undefined
                  }
                >
                  Using fallback counters (Wi-Fi / Conntrack). Install OpenWRT&apos;s lightweight{' '}
                  <code>nlbwmon</code> package on <strong>{trackerStatus.gateway_node_name || 'your gateway'}</strong>{' '}
                  for packet-exact per-device historical &amp; live tracking.
                </Alert>
              )}

              <Stack direction="row" spacing={2.5} flexWrap="wrap" useFlexGap sx={{ mb: 1.25 }}>
                <Box>
                  <Typography variant="caption" color="text.secondary" display="block">
                    {trafficRange === 'live' ? 'Download (RX)' : `Peak Download (${trafficRange})`}
                  </Typography>
                  <Typography variant="subtitle2" fontWeight={700} sx={{ color: rxColor }}>
                    {formatBps(trafficRange === 'live' ? (latestSample?.rx_bps ?? 0) : (history?.peak_rx_bps ?? 0))}
                  </Typography>
                </Box>
                <Box>
                  <Typography variant="caption" color="text.secondary" display="block">
                    {trafficRange === 'live' ? 'Upload (TX)' : `Peak Upload (${trafficRange})`}
                  </Typography>
                  <Typography variant="subtitle2" fontWeight={700} sx={{ color: txColor }}>
                    {formatBps(trafficRange === 'live' ? (latestSample?.tx_bps ?? 0) : (history?.peak_tx_bps ?? 0))}
                  </Typography>
                </Box>
                {trafficRange === 'live' && (
                  <Box>
                    <Typography variant="caption" color="text.secondary" display="block">
                      Packets/s
                    </Typography>
                    <Typography variant="subtitle2">
                      {Math.round((latestSample?.rx_pps ?? 0) + (latestSample?.tx_pps ?? 0))} pps
                    </Typography>
                  </Box>
                )}
                <Box>
                  <Typography variant="caption" color="text.secondary" display="block">
                    {trafficRange === 'live' ? 'Usage (1h) / Counter' : `Total Usage (${trafficRange})`}
                  </Typography>
                  <Typography variant="caption">
                    ↓{' '}
                    {formatBytes(
                      trafficRange === 'live'
                        ? (history?.total_rx_bytes || latestSample?.total_rx_bytes || 0)
                        : (history?.total_rx_bytes ?? 0),
                    )}{' '}
                    · ↑{' '}
                    {formatBytes(
                      trafficRange === 'live'
                        ? (history?.total_tx_bytes || latestSample?.total_tx_bytes || 0)
                        : (history?.total_tx_bytes ?? 0),
                    )}
                  </Typography>
                </Box>
              </Stack>

              <TimeSeriesChart
                timestamps={chartPoints.map((s) => s.ts)}
                series={[
                  {
                    key: 'rx',
                    label: 'Download (RX)',
                    color: rxColor,
                    values: chartPoints.map((s) => s.rx_bps),
                  },
                  {
                    key: 'tx',
                    label: 'Upload (TX)',
                    color: txColor,
                    values: chartPoints.map((s) => s.tx_bps),
                  },
                ]}
                height={175}
                minMaxY={10_000}
                formatY={formatBps}
                domainStartMs={hasDomain ? viewStart : undefined}
                domainEndMs={hasDomain ? viewEnd : undefined}
                onBrushZoom={(s, e) => setZoomWindow({ start: s, end: e })}
                minBrushSpanMs={Math.max(4_000, minZoomSpanMs)}
                emptyMessage={
                  trafficRange === 'live'
                    ? 'Collecting live traffic samples…'
                    : `Collecting ${trafficRange} historical usage samples (30s intervals)…`
                }
              />
              <Typography variant="caption" color="text.secondary" display="block" sx={{ mt: 0.5, textAlign: 'right' }}>
                Hover to inspect values · click &amp; drag across chart to zoom in
              </Typography>

              {latestSample?.notice && (
                <Alert
                  severity={latestSample.conntrack_acct_enabled === false ? 'warning' : 'info'}
                  sx={{ mt: 1.25 }}
                  action={
                    canEdit &&
                    latestSample.conntrack_acct_enabled === false &&
                    latestSample.gateway_transport === 'ssh' &&
                    latestSample.gateway_node_id ? (
                      <Button size="small" color="inherit" onClick={() => setConntrackDialogOpen(true)}>
                        Enable on Gateway
                      </Button>
                    ) : undefined
                  }
                >
                  {latestSample.notice}
                </Alert>
              )}
            </CardContent>
          </Card>

          {/* NETWORK PATH TO WAN SUMMARY */}
          {wanPath && wanPath.paths.length > 0 && (
            <Card variant="outlined">
              <CardContent>
                <Typography variant="subtitle1" fontWeight={600} gutterBottom>
                  Network Path to WAN
                </Typography>
                <Stack spacing={1.25}>
                  {wanPath.paths.map((p) => {
                    const formatMedium = (m?: string): { label: string; isWifi: boolean } | null => {
                      switch (m) {
                        case 'wireless':
                          return { label: 'Wi-Fi', isWifi: true };
                        case 'wireless_mesh':
                          return { label: 'Wi-Fi Mesh', isWifi: true };
                        case 'wireless_backhaul':
                          return { label: 'Wi-Fi Backhaul', isWifi: true };
                        case 'wired':
                          return { label: 'Wired', isWifi: false };
                        case 'moca':
                          return { label: 'MoCA', isWifi: false };
                        case 'fiber':
                          return { label: 'Fiber', isWifi: false };
                        case 'wan':
                          return { label: 'WAN', isWifi: false };
                        default:
                          return null;
                      }
                    };
                    return (
                      <Box key={p.interface_id}>
                        <Stack direction="row" alignItems="center" spacing={0.75} flexWrap="wrap" useFlexGap>
                          {p.hops.map((h, idx) => {
                            const edgeMedium = idx === 1
                              ? formatMedium(p.hops[0]?.medium || p.connection_type)
                              : idx > 1
                                ? formatMedium(h.medium)
                                : null;
                            return (
                              <Stack key={`${h.kind}-${h.id}-${idx}`} direction="row" alignItems="center" spacing={0.5}>
                                {idx > 0 && (
                                  <Stack direction="row" alignItems="center" spacing={0.25} sx={{ color: 'text.secondary' }}>
                                    {edgeMedium && (
                                      <Typography
                                        variant="caption"
                                        sx={{
                                          display: 'inline-flex',
                                          alignItems: 'center',
                                          gap: 0.25,
                                          fontSize: 10.5,
                                          fontWeight: 600,
                                          color: edgeMedium.isWifi ? 'primary.main' : 'text.secondary',
                                        }}
                                      >
                                        {edgeMedium.isWifi ? (
                                          <WifiOutlinedIcon sx={{ fontSize: 12 }} />
                                        ) : edgeMedium.label !== 'WAN' ? (
                                          <SettingsEthernetOutlinedIcon sx={{ fontSize: 12 }} />
                                        ) : null}
                                        {edgeMedium.label}
                                      </Typography>
                                    )}
                                    <ArrowForwardIcon sx={{ fontSize: 14, color: 'text.secondary' }} />
                                  </Stack>
                                )}
                                <Tooltip title={h.detail || ''}>
                                  <Chip
                                    size="small"
                                    label={h.label}
                                    color={h.kind === 'wan' ? 'success' : h.kind === 'device' ? 'primary' : 'default'}
                                    variant={h.kind === 'node' ? 'filled' : 'outlined'}
                                  />
                                </Tooltip>
                              </Stack>
                            );
                          })}
                        </Stack>
                        {p.note && (
                          <Typography variant="caption" color="warning.main" display="block" sx={{ mt: 0.5 }}>
                            {p.note}
                          </Typography>
                        )}
                      </Box>
                    );
                  })}
                </Stack>
              </CardContent>
            </Card>
          )}

          {/* INTERFACES & DHCP LEASES */}
          <Card variant="outlined">
            <CardContent>
              <Typography variant="subtitle1" fontWeight={600} gutterBottom>
                Network Interfaces &amp; DHCP Leases
              </Typography>
              <Stack spacing={2} divider={<Divider />}>
                {device.interfaces.map((iface) => (
                  <Stack key={iface.id} spacing={1}>
                    <Stack direction="row" alignItems="center" justifyContent="space-between" flexWrap="wrap" gap={1}>
                      <Stack direction="row" alignItems="center" spacing={1} flexWrap="wrap" useFlexGap>
                        {iface.connection_type === 'wireless' ? (
                          <WifiOutlinedIcon fontSize="small" color="primary" />
                        ) : (
                          <SettingsEthernetOutlinedIcon fontSize="small" color="action" />
                        )}
                        <Typography variant="body2" fontFamily="monospace" fontWeight={600}>
                          {iface.mac}
                        </Typography>
                        <Chip
                          size="small"
                          label={iface.status}
                          color={iface.status === 'online' ? 'success' : 'default'}
                          variant="outlined"
                        />
                        {iface.is_randomized_mac ? (
                          <Chip size="small" label="Randomized MAC" color="warning" variant="outlined" />
                        ) : (
                          iface.oui_vendor && <Chip size="small" label={iface.oui_vendor} variant="outlined" />
                        )}
                        {iface.vlan_id ? (
                          <Chip
                            size="small"
                            label={`VLAN ${iface.vlan_id}${iface.vlan_name ? ` (${iface.vlan_name})` : ''}`}
                            sx={{
                              borderColor: vlanColorMap?.get(iface.vlan_id) ?? vlanColor(iface.vlan_id, theme.palette.mode),
                              color: vlanColorMap?.get(iface.vlan_id) ?? vlanColor(iface.vlan_id, theme.palette.mode),
                            }}
                            variant="outlined"
                          />
                        ) : null}
                      </Stack>
                      {canEdit && device.interfaces.length > 1 && (
                        <Button
                          size="small"
                          startIcon={<CallSplitOutlinedIcon />}
                          onClick={() => handleSplit(iface.id, iface.mac)}
                        >
                          Split MAC
                        </Button>
                      )}
                    </Stack>

                    <Typography variant="caption" color="text.secondary">
                      {iface.node_name ? `Attached to ${iface.node_name}` : 'Attachment node unknown'}
                      {iface.interface_name ? ` (${iface.interface_name})` : ''}
                      {iface.connection_type === 'wireless' && iface.ssid ? ` · SSID: ${iface.ssid}` : ''}
                      {iface.band ? ` · ${iface.band}` : ''}
                      {iface.channel ? ` Ch ${iface.channel}` : ''}
                      {iface.signal_dbm ? ` · ${iface.signal_dbm} dBm` : ''}
                      {iface.tx_rate_mbps || iface.rx_rate_mbps
                        ? ` · PHY ${Math.round(iface.tx_rate_mbps || 0)}/${Math.round(iface.rx_rate_mbps || 0)} Mbps`
                        : ''}
                    </Typography>

                    {iface.addresses.length > 0 && (
                      <Stack spacing={0.75}>
                        {iface.addresses.map((a) => (
                          <Box
                            key={a.id}
                            sx={{
                              p: 1,
                              borderRadius: 1.5,
                              bgcolor: 'action.hover',
                              display: 'flex',
                              flexWrap: 'wrap',
                              alignItems: 'center',
                              justifyContent: 'space-between',
                              gap: 1,
                            }}
                          >
                            <Stack direction="row" alignItems="center" spacing={1}>
                              <Typography variant="body2" fontFamily="monospace" fontWeight={600}>
                                {a.ip_address}
                              </Typography>
                              <Chip size="small" label={formatAddressMode(a.address_mode, a.ip_version)} variant="outlined" />
                            </Stack>
                            <Typography variant="caption" color="text.secondary">
                              {a.address_mode === 'static_manual'
                                ? 'N/A (Static)'
                                : a.address_mode === 'external_dhcp'
                                  ? 'External DHCP'
                                  : a.lease_end_at
                                    ? `Lease: ${a.lease_start_at ? new Date(a.lease_start_at).toLocaleTimeString() : '—'}${a.lease_start_estimated ? ' (est)' : ''} → ${new Date(a.lease_end_at).toLocaleString()}`
                                    : a.ip_version === 6
                                      ? 'SLAAC / Link-Local'
                                      : 'No active lease'}
                            </Typography>
                          </Box>
                        ))}
                      </Stack>
                    )}
                  </Stack>
                ))}
              </Stack>
            </CardContent>
          </Card>

          {/* EDITABLE METADATA */}
          <Card variant="outlined">
            <CardContent>
              <Typography variant="subtitle1" fontWeight={600} gutterBottom>
                Device Details &amp; Notes
              </Typography>
              <Grid container spacing={1.5}>
                <Grid size={{ xs: 12, sm: 7 }}>
                  <TextField
                    label="Custom Nickname"
                    size="small"
                    fullWidth
                    disabled={!canEdit}
                    value={customName}
                    onChange={(e) => setCustomName(e.target.value)}
                  />
                </Grid>
                <Grid size={{ xs: 12, sm: 5 }}>
                  <FormControl size="small" fullWidth disabled={!canEdit}>
                    <InputLabel>Category</InputLabel>
                    <Select label="Category" value={category} onChange={(e) => setCategory(e.target.value)}>
                      {CATEGORIES.map((c) => (
                        <MenuItem key={c} value={c}>
                          {c.charAt(0).toUpperCase() + c.slice(1)}
                        </MenuItem>
                      ))}
                    </Select>
                  </FormControl>
                </Grid>
                <Grid size={{ xs: 12 }}>
                  <TextField
                    label="Login / Management URL (optional)"
                    placeholder="https://192.168.1.50 or http://device.local:8006"
                    size="small"
                    fullWidth
                    disabled={!canEdit}
                    value={managementURL}
                    onChange={(e) => setManagementURL(e.target.value)}
                  />
                </Grid>
                <Grid size={{ xs: 12 }}>
                  <TextField
                    label="Notes"
                    size="small"
                    fullWidth
                    multiline
                    minRows={2}
                    disabled={!canEdit}
                    value={notes}
                    onChange={(e) => setNotes(e.target.value)}
                  />
                </Grid>
                <Grid size={{ xs: 12 }}>
                  <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1} alignItems={{ xs: 'flex-start', sm: 'center' }} flexWrap="wrap">
                    <FormControlLabel
                      control={
                        <Switch
                          checked={watched}
                          disabled={!canEdit}
                          onChange={(e) => setWatched(e.target.checked)}
                        />
                      }
                      label="Watch Device (monitor on Overview widget & alert if offline for > 5m)"
                    />
                    {watchSuggestionReasons &&
                      watchSuggestionReasons.length > 0 &&
                      !device.watched &&
                      !device.watch_suggestion_dismissed && (
                        <Typography variant="caption" color="info.main" sx={{ fontWeight: 500 }}>
                          Suggested because: {watchSuggestionReasons.join(' · ')}
                        </Typography>
                      )}
                  </Stack>
                </Grid>
                <Grid size={{ xs: 12 }}>
                  <FormControlLabel
                    control={
                      <Switch
                        checked={archiveExempt}
                        disabled={!canEdit}
                        onChange={(e) => setArchiveExempt(e.target.checked)}
                      />
                    }
                    label="Never Auto-Archive (keep visible even when offline for extended periods)"
                  />
                </Grid>
              </Grid>
              {canEdit && (
                <Box sx={{ display: 'flex', justifyContent: 'flex-end', mt: 1.5 }}>
                  <Button variant="contained" size="small" onClick={handleSave} disabled={saving}>
                    {saving ? 'Saving…' : 'Save Details'}
                  </Button>
                </Box>
              )}
            </CardContent>
          </Card>
        </Stack>
      ) : null}

      {/* One-Click SSH nf_conntrack_acct Enablement Dialog */}
      <Dialog open={conntrackDialogOpen} onClose={() => !enablingConntrack && setConntrackDialogOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>Enable Conntrack Byte Accounting on Gateway</DialogTitle>
        <DialogContent>
          <Stack spacing={1.5} sx={{ mt: 0.5 }}>
            <Typography variant="body2">
              To measure live wired device traffic on <strong>{latestSample?.gateway_node_name}</strong>, wrtpulse will run:
            </Typography>
            <Box component="pre" sx={{ m: 0, p: 1.5, bgcolor: 'action.hover', borderRadius: 1.5, fontSize: 12 }}>
              sysctl -w net.netfilter.nf_conntrack_acct=1
            </Box>
            <FormControlLabel
              control={<Checkbox checked={conntrackPersist} onChange={(e) => setConntrackPersist(e.target.checked)} />}
              label="Persist across router reboots (/etc/sysctl.d/99-wrtpulse.conf)"
            />
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setConntrackDialogOpen(false)} disabled={enablingConntrack}>
            Cancel
          </Button>
          <Button variant="contained" onClick={handleEnableConntrack} disabled={enablingConntrack}>
            {enablingConntrack ? 'Enabling…' : 'Confirm & Enable'}
          </Button>
        </DialogActions>
      </Dialog>
      {/* Confirm Install nlbwmon Dialog */}
      <Dialog open={installDialogOpen} onClose={() => !installingNLBW && setInstallDialogOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>Install nlbwmon on {trackerStatus?.gateway_node_name || 'Gateway Router'}</DialogTitle>
        <DialogContent>
          <Stack spacing={1.5} sx={{ mt: 0.5 }}>
            <Typography variant="body2">
              This will connect to <strong>{trackerStatus?.gateway_node_name || 'your gateway router'}</strong> over SSH
              and install OpenWRT&apos;s official lightweight <code>nlbwmon</code> package (auto-detecting{' '}
              <code>opkg</code> or <code>apk</code>), enable it on boot, and start it:
            </Typography>
            <Box
              component="pre"
              sx={{
                p: 1.25,
                borderRadius: 1,
                bgcolor: 'action.hover',
                fontSize: 12,
                overflowX: 'auto',
                m: 0,
              }}
            >
              {trackerStatus?.install_command ||
                'opkg update && opkg install nlbwmon && /etc/init.d/nlbwmon enable && /etc/init.d/nlbwmon start'}
            </Box>
            <Typography variant="caption" color="text.secondary">
              Once installed, wrtpulse automatically switches both background historical usage tracking (30s rollups)
              and live device inspection to <code>nlbwmon</code>.
            </Typography>
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setInstallDialogOpen(false)} disabled={installingNLBW}>
            Cancel
          </Button>
          <Button variant="contained" onClick={() => void handleInstallNLBWMon()} disabled={installingNLBW}>
            {installingNLBW ? 'Installing on Router…' : 'Confirm & Install nlbwmon'}
          </Button>
        </DialogActions>
      </Dialog>
    </Drawer>
  );
}
