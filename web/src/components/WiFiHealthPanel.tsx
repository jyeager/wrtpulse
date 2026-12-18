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
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  Divider,
  IconButton,
  LinearProgress,
  Paper,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  TextField,
  ToggleButton,
  ToggleButtonGroup,
  Tooltip,
  Typography,
  useTheme,
} from '@mui/material';
import RefreshIcon from '@mui/icons-material/Refresh';
import RadarIcon from '@mui/icons-material/Radar';
import ContentCopyIcon from '@mui/icons-material/ContentCopy';
import CheckIcon from '@mui/icons-material/Check';
import ArrowForwardIcon from '@mui/icons-material/ArrowForward';
import WarningAmberOutlinedIcon from '@mui/icons-material/WarningAmberOutlined';
import ErrorOutlineIcon from '@mui/icons-material/ErrorOutline';
import InfoOutlinedIcon from '@mui/icons-material/InfoOutlined';
import CheckCircleOutlineIcon from '@mui/icons-material/CheckCircleOutline';
import NotificationsOffOutlinedIcon from '@mui/icons-material/NotificationsOffOutlined';
import RestoreOutlinedIcon from '@mui/icons-material/RestoreOutlined';

import { api, ApiError, SSIDRoamingSummary, WiFiHealthResponse, WiFiRecommendation } from '../api/client';
import WiFiSpectrumChart from './WiFiSpectrumChart';
import { useAuth } from '../context/AuthContext';
import { TimeSeriesChart } from './TimeSeriesChart';

interface WiFiHealthPanelProps {
  mode: 'health' | 'roaming';
}

const CHART_PALETTE = ['#3b82f6', '#10b981', '#f59e0b', '#ec4899', '#8b5cf6', '#06b6d4', '#ef4444', '#84cc16'];

export function WiFiHealthPanel({ mode }: WiFiHealthPanelProps) {
  const theme = useTheme();
  const navigate = useNavigate();
  const { auth } = useAuth();
  const canEdit = auth?.can_edit ?? false;

  const [range, setRange] = useState<'1h' | '6h' | '12h' | '24h' | '7d'>('24h');
  const [data, setData] = useState<WiFiHealthResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [polling, setPolling] = useState(false);
  const [scanning, setScanning] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [catFilter, setCatFilter] = useState<'all' | 'channel' | 'txpower' | 'roaming_80211r'>('all');
  const [copiedId, setCopiedId] = useState<string | null>(null);
  const [silenceTarget, setSilenceTarget] = useState<WiFiRecommendation | null>(null);
  const [silenceReason, setSilenceReason] = useState('');
  const [silencing, setSilencing] = useState(false);
  const [roamingSetupTarget, setRoamingSetupTarget] = useState<SSIDRoamingSummary | null>(null);
  const [settingUpRoaming, setSettingUpRoaming] = useState(false);

  const load = useCallback(async (silent = false) => {
    if (!silent) setLoading(true);
    setError(null);
    try {
      const res = await api.getWiFiHealth(range);
      setData(res);
    } catch (err) {
      if (!silent) setError(err instanceof ApiError ? err.message : 'Failed to load Wi-Fi health data');
    } finally {
      if (!silent) setLoading(false);
    }
  }, [range]);

  useEffect(() => {
    void load(false);
    const t = window.setInterval(() => {
      void load(true);
    }, 30_000);
    return () => window.clearInterval(t);
  }, [load]);

  const handlePollNow = async () => {
    setPolling(true);
    setError(null);
    setNotice(null);
    try {
      const res = await api.pollWiFiHealth(range);
      setData(res.health);
      setNotice(`Polled RF telemetry from ${res.collected_radios} active radio(s).`);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'RF poll failed');
    } finally {
      setPolling(false);
    }
  };

  const handleScanNeighbors = async () => {
    setScanning(true);
    setError(null);
    setNotice(null);
    try {
      const res = await api.scanWiFiNeighbors(range);
      setData(res.health);
      setNotice(`Neighbor scan complete: detected ${res.neighbor_count} neighboring AP(s).`);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Neighbor scan failed');
    } finally {
      setScanning(false);
    }
  };

  const handleCopySnippet = (id: string, lines: string[]) => {
    void navigator.clipboard?.writeText(lines.join('\n'));
    setCopiedId(id);
    window.setTimeout(() => setCopiedId((cur) => (cur === id ? null : cur)), 2000);
  };

  const handleConfirmSilence = async () => {
    if (!silenceTarget || !silenceReason.trim()) return;
    setSilencing(true);
    setError(null);
    try {
      await api.silenceWiFiRecommendation({
        rec_id: silenceTarget.id,
        title: silenceTarget.title,
        category: silenceTarget.category,
        reason: silenceReason.trim(),
      });
      setSilenceTarget(null);
      setSilenceReason('');
      await load(true);
      setNotice('Recommendation silenced.');
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to silence recommendation');
    } finally {
      setSilencing(false);
    }
  };

  const handleUnsilence = async (recId: string) => {
    setError(null);
    try {
      await api.unsilenceWiFiRecommendation(recId);
      await load(true);
      setNotice('Recommendation restored.');
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to restore recommendation');
    }
  };

  const handleConfirmRoamingSetup = async () => {
    if (!roamingSetupTarget) return;
    setSettingUpRoaming(true);
    setError(null);
    setNotice(null);
    try {
      const res = await api.setupWiFiRoaming(roamingSetupTarget.ssid, range);
      if (res.health) setData(res.health);
      const okNodes = res.result.nodes.filter((n) => n.success).map((n) => n.node_name);
      const failedNodes = res.result.nodes.filter((n) => !n.success);
      if (failedNodes.length > 0) {
        setError(
          `Updated ${okNodes.length}/${res.result.nodes.length} AP(s) for "${res.result.ssid}". Failed: ${failedNodes
            .map((n) => `${n.node_name} (${n.error || 'error'})`)
            .join(', ')}`,
        );
      } else {
        setNotice(
          `Enabled 802.11r/k/v roaming for "${res.result.ssid}" (Mobility Domain ${res.result.mobility_domain}) on ${okNodes.join(', ')} and reloaded Wi-Fi.`,
        );
      }
      setRoamingSetupTarget(null);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to configure fast roaming');
    } finally {
      setSettingUpRoaming(false);
    }
  };

  // Build channel utilization time-series per AP/radio
  const utilChart = useMemo(() => {
    const hist = data?.history ?? [];
    if (hist.length === 0) return { timestamps: [] as string[], series: [] as { key: string; label: string; color: string; values: number[] }[] };
    const tsSet = new Set<string>();
    const radioKeys = new Set<string>();
    const byKeyTS = new Map<string, number>();
    const nameByKey = new Map<string, string>();
    const nodeNameByID = new Map<string, string>();
    for (const r of data?.radios ?? []) {
      nodeNameByID.set(r.node_id, r.node_name);
    }
    for (const m of hist) {
      tsSet.add(m.bucket_ts);
      const rk = `${m.node_id}|${m.radio_name}`;
      radioKeys.add(rk);
      byKeyTS.set(`${rk}|${m.bucket_ts}`, m.busy_pct);
      if (!nameByKey.has(rk)) {
        const nn = nodeNameByID.get(m.node_id) || m.node_id;
        nameByKey.set(rk, `${nn} · ${m.band} (ch ${m.channel || '?'})`);
      }
    }
    const timestamps = Array.from(tsSet).sort();
    const keys = Array.from(radioKeys).sort();
    const series = keys.map((rk, idx) => ({
      key: rk,
      label: nameByKey.get(rk) || rk,
      color: CHART_PALETTE[idx % CHART_PALETTE.length],
      values: timestamps.map((ts) => byKeyTS.get(`${rk}|${ts}`) ?? 0),
    }));
    return { timestamps, series };
  }, [data]);

  const filteredRecs = useMemo(() => {
    const all = data?.recommendations ?? [];
    if (catFilter === 'all') return all;
    return all.filter((r) => r.category === catFilter);
  }, [data, catFilter]);

  const sevMeta = (sev: WiFiRecommendation['severity']) => {
    switch (sev) {
      case 'critical':
        return { color: 'error' as const, icon: <ErrorOutlineIcon fontSize="small" color="error" /> };
      case 'warning':
        return { color: 'warning' as const, icon: <WarningAmberOutlinedIcon fontSize="small" color="warning" /> };
      case 'good':
        return { color: 'success' as const, icon: <CheckCircleOutlineIcon fontSize="small" color="success" /> };
      default:
        return { color: 'info' as const, icon: <InfoOutlinedIcon fontSize="small" color="info" /> };
    }
  };

  const categoryLabel = (cat: WiFiRecommendation['category']) => {
    switch (cat) {
      case 'channel':
        return 'Channel Selection';
      case 'txpower':
        return 'Transmit Power';
      case 'roaming_80211r':
        return '802.11r / k / v';
    }
  };

  if (loading && !data) {
    return (
      <Box sx={{ display: 'flex', justifyContent: 'center', py: 6 }}>
        <CircularProgress />
      </Box>
    );
  }

  if (mode === 'roaming') {
    const events = data?.roaming_events ?? [];
    const roamingSSIDs = data?.roaming_ssids ?? [];
    return (
      <Stack spacing={2.5}>
        {error && (
          <Alert severity="error" onClose={() => setError(null)}>
            {error}
          </Alert>
        )}
        {notice && (
          <Alert severity="success" onClose={() => setNotice(null)}>
            {notice}
          </Alert>
        )}

        {/* Per-SSID Fast Roaming (802.11r/k/v) Status & Setup */}
        <Card variant="outlined">
          <CardContent>
            <Stack direction="row" justifyContent="space-between" alignItems="center" flexWrap="wrap" gap={1} sx={{ mb: 1.5 }}>
              <Box>
                <Typography variant="subtitle1" fontWeight={700}>
                  Fast Roaming Status by SSID (802.11r / k / v)
                </Typography>
                <Typography variant="caption" color="text.secondary">
                  Shows whether fast roaming is enabled across your OpenWRT APs for each Wi-Fi network and lets you configure it per SSID where multi-AP roaming makes sense.
                </Typography>
              </Box>
              <Button size="small" startIcon={<RefreshIcon />} onClick={() => void load(false)}>
                Refresh
              </Button>
            </Stack>

            {roamingSSIDs.length === 0 ? (
              <Alert severity="info">No active Wi-Fi SSIDs discovered yet.</Alert>
            ) : (
              <TableContainer>
                <Table size="small" sx={{ minWidth: 760 }}>
                  <TableHead>
                    <TableRow>
                      <TableCell>SSID</TableCell>
                      <TableCell>Access Points</TableCell>
                      <TableCell>Roaming Status</TableCell>
                      <TableCell>Details</TableCell>
                      {canEdit && <TableCell align="right">Action</TableCell>}
                    </TableRow>
                  </TableHead>
                  <TableBody>
                    {roamingSSIDs.map((item) => {
                      const statusChip = (() => {
                        if (item.status === 'enabled') {
                          return <Chip size="small" color="success" label="Enabled (802.11r/k/v)" />;
                        }
                        if (item.status === 'partial') {
                          return <Chip size="small" color="warning" label="Partial / Needs Fix" />;
                        }
                        if (item.status === 'single_ap') {
                          return <Chip size="small" variant="outlined" label="Single AP (N/A)" />;
                        }
                        if (item.is_iot) {
                          return <Chip size="small" color="info" variant="outlined" label="Off (IoT Recommended)" />;
                        }
                        return <Chip size="small" color="default" variant="outlined" label="Not Enabled" />;
                      })();

                      const canOfferSetup = canEdit && item.ap_count >= 2 && (item.status === 'disabled' || item.status === 'partial');
                      return (
                        <TableRow key={item.ssid} hover>
                          <TableCell>
                            <Typography variant="body2" fontWeight={700}>
                              {item.ssid}
                            </Typography>
                            <Stack direction="row" spacing={0.5} sx={{ mt: 0.25 }} flexWrap="wrap" useFlexGap>
                              {item.bands.map((b) => (
                                <Chip key={b} size="small" variant="outlined" label={b} sx={{ height: 18, fontSize: 10 }} />
                              ))}
                              {item.mobility_domains && item.mobility_domains.length > 0 && (
                                <Chip
                                  size="small"
                                  variant="outlined"
                                  label={`MD: ${item.mobility_domains.join(', ')}`}
                                  sx={{ height: 18, fontSize: 10, fontFamily: 'monospace' }}
                                />
                              )}
                            </Stack>
                          </TableCell>
                          <TableCell>
                            <Typography variant="body2">
                              {item.node_names.join(', ')}
                            </Typography>
                            <Typography variant="caption" color="text.secondary">
                              {item.ap_count} AP{item.ap_count === 1 ? '' : 's'} · {item.vif_count} interface{item.vif_count === 1 ? '' : 's'}
                            </Typography>
                          </TableCell>
                          <TableCell sx={{ whiteSpace: 'nowrap' }}>{statusChip}</TableCell>
                          <TableCell>
                            <Typography variant="caption" color="text.secondary">
                              {item.status_reason}
                            </Typography>
                          </TableCell>
                          {canEdit && (
                            <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>
                              {canOfferSetup ? (
                                <Button
                                  size="small"
                                  variant={item.recommended || item.status === 'partial' ? 'contained' : 'outlined'}
                                  color={item.status === 'partial' ? 'warning' : 'primary'}
                                  onClick={() => setRoamingSetupTarget(item)}
                                >
                                  {item.status === 'partial'
                                    ? 'Complete Setup'
                                    : item.is_iot
                                      ? 'Enable Anyway'
                                      : 'Set Up Roaming'}
                                </Button>
                              ) : (
                                <Typography variant="caption" color="text.disabled">
                                  {item.status === 'enabled' ? 'Configured' : '—'}
                                </Typography>
                              )}
                            </TableCell>
                          )}
                        </TableRow>
                      );
                    })}
                  </TableBody>
                </Table>
              </TableContainer>
            )}
          </CardContent>
        </Card>

        <Card variant="outlined">
          <CardContent>
            <Stack direction="row" justifyContent="space-between" alignItems="center" flexWrap="wrap" gap={1} sx={{ mb: 1.5 }}>
              <Box>
                <Typography variant="subtitle1" fontWeight={700}>
                  Client Roaming History (Last 7 Days)
                </Typography>
                <Typography variant="caption" color="text.secondary">
                  Automatically recorded whenever a wireless client transitions between APs or BSSIDs on the same SSID.
                </Typography>
              </Box>
            </Stack>

            {events.length === 0 ? (
              <Alert severity="info">
                No AP-to-AP roaming transitions recorded yet. As phones and laptops move between your OpenWRT access points during device syncs, each roam will appear here with before/after signal strength.
              </Alert>
            ) : (
              <TableContainer>
                <Table size="small" sx={{ minWidth: 720 }}>
                  <TableHead>
                    <TableRow>
                      <TableCell>Time</TableCell>
                      <TableCell>Device</TableCell>
                      <TableCell>SSID</TableCell>
                      <TableCell>From AP</TableCell>
                      <TableCell />
                      <TableCell>To AP</TableCell>
                      <TableCell>Roam Type</TableCell>
                      <TableCell align="right">Signal Delta</TableCell>
                    </TableRow>
                  </TableHead>
                  <TableBody>
                    {events.map((ev) => {
                      const hasDelta = Boolean(ev.from_signal_dbm && ev.to_signal_dbm);
                      const delta = hasDelta ? (ev.to_signal_dbm ?? 0) - (ev.from_signal_dbm ?? 0) : 0;
                      return (
                        <TableRow
                          key={ev.id}
                          hover
                          sx={{ cursor: 'pointer' }}
                          onClick={() => navigate(`/devices?q=${encodeURIComponent(ev.mac)}`)}
                        >
                          <TableCell sx={{ whiteSpace: 'nowrap' }}>
                            <Typography variant="caption" color="text.secondary">
                              {new Date(ev.roamed_at).toLocaleString()}
                            </Typography>
                          </TableCell>
                          <TableCell>
                            <Typography variant="body2" fontWeight={600}>
                              {ev.display_name || ev.mac}
                            </Typography>
                            <Typography variant="caption" fontFamily="monospace" color="text.secondary">
                              {ev.mac}
                            </Typography>
                          </TableCell>
                          <TableCell>
                            <Chip size="small" variant="outlined" label={ev.ssid} />
                          </TableCell>
                          <TableCell>
                            <Typography variant="body2">{ev.from_node_name || ev.from_node_id || '—'}</Typography>
                            <Typography variant="caption" color="text.secondary">
                              {[ev.from_band, ev.from_channel ? `Ch ${ev.from_channel}` : '', ev.from_signal_dbm ? `${ev.from_signal_dbm} dBm` : '']
                                .filter(Boolean)
                                .join(' · ')}
                            </Typography>
                          </TableCell>
                          <TableCell align="center" sx={{ px: 0.5 }}>
                            <ArrowForwardIcon fontSize="small" color="action" />
                          </TableCell>
                          <TableCell>
                            <Typography variant="body2" fontWeight={600}>
                              {ev.to_node_name || ev.to_node_id || '—'}
                            </Typography>
                            <Typography variant="caption" color="text.secondary">
                              {[ev.to_band, ev.to_channel ? `Ch ${ev.to_channel}` : '', ev.to_signal_dbm ? `${ev.to_signal_dbm} dBm` : '']
                                .filter(Boolean)
                                .join(' · ')}
                            </Typography>
                          </TableCell>
                          <TableCell sx={{ whiteSpace: 'nowrap' }}>
                            {ev.roam_type === 'ft_80211r' ? (
                              <Tooltip title="Verified via hostapd syslog (802.11r Fast Transition)">
                                <Chip size="small" color="success" label="802.11r FT" sx={{ height: 20, fontSize: 10.5 }} />
                              </Tooltip>
                            ) : ev.roam_type === 'standard' ? (
                              <Tooltip title="Verified via hostapd syslog (standard WPA2/WPA3 re-authentication)">
                                <Chip size="small" variant="outlined" label="Standard" sx={{ height: 20, fontSize: 10.5 }} />
                              </Tooltip>
                            ) : (
                              <Tooltip title="No matching hostapd syslog entry found for this roam">
                                <Typography variant="caption" color="text.disabled">
                                  Unknown
                                </Typography>
                              </Tooltip>
                            )}
                          </TableCell>
                          <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>
                            {hasDelta ? (
                              <Chip
                                size="small"
                                color={delta >= 3 ? 'success' : delta <= -5 ? 'warning' : 'default'}
                                variant="outlined"
                                label={`${delta > 0 ? '+' : ''}${delta} dB`}
                              />
                            ) : (
                              '—'
                            )}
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

        {/* Confirm Per-SSID 802.11r/k/v Roaming Setup Dialog */}
        <Dialog
          open={Boolean(roamingSetupTarget)}
          onClose={() => !settingUpRoaming && setRoamingSetupTarget(null)}
          maxWidth="sm"
          fullWidth
        >
          <DialogTitle>
            Set Up Fast Roaming for &ldquo;{roamingSetupTarget?.ssid}&rdquo;
          </DialogTitle>
          <DialogContent>
            {roamingSetupTarget && (
              <Stack spacing={1.5} sx={{ mt: 0.5 }}>
                {roamingSetupTarget.is_iot && (
                  <Alert severity="warning">
                    <strong>IoT Compatibility Notice:</strong> This SSID looks like an IoT or guest network. Many legacy smart devices (ESP8266/ESP32, smart plugs, older printers) fail to associate when 802.11r is enabled. Only proceed if you have verified your devices support 802.11r.
                  </Alert>
                )}
                <Typography variant="body2">
                  This will configure consistent <strong>802.11r, 802.11k, and 802.11v</strong> fast roaming via SSH across all{' '}
                  <strong>{roamingSetupTarget.ap_count} OpenWRT APs</strong> broadcasting{' '}
                  <strong>{roamingSetupTarget.ssid}</strong> ({roamingSetupTarget.node_names.join(', ')}):
                </Typography>
                <Box
                  sx={{
                    p: 1.25,
                    borderRadius: 1.5,
                    bgcolor: theme.palette.mode === 'dark' ? 'rgba(255,255,255,0.04)' : 'rgba(0,0,0,0.04)',
                    fontFamily: 'monospace',
                    fontSize: 12,
                    whiteSpace: 'pre-wrap',
                  }}
                >
                  {[
                    `ieee80211r='1'`,
                    `mobility_domain='${roamingSetupTarget.target_mobility_domain}'`,
                    `ft_over_ds='0'`,
                    ...(roamingSetupTarget.is_psk ? [`ft_psk_generate_local='1'`] : []),
                    `ieee80211k='1'`,
                    `bss_transition='1'`,
                    `uci commit wireless && wifi reload`,
                  ].join('\n')}
                </Box>
                <Typography variant="caption" color="text.secondary">
                  Reloading Wi-Fi on these APs will briefly disconnect wireless clients for ~5–15 seconds while the updated configuration takes effect.
                </Typography>
              </Stack>
            )}
          </DialogContent>
          <DialogActions>
            <Button onClick={() => setRoamingSetupTarget(null)} disabled={settingUpRoaming}>
              Cancel
            </Button>
            <Button
              variant="contained"
              color={roamingSetupTarget?.is_iot ? 'warning' : 'primary'}
              disabled={settingUpRoaming}
              startIcon={settingUpRoaming ? <CircularProgress size={14} color="inherit" /> : undefined}
              onClick={() => void handleConfirmRoamingSetup()}
            >
              {settingUpRoaming ? 'Applying & Reloading Wi-Fi…' : 'Apply & Reload Wi-Fi'}
            </Button>
          </DialogActions>
        </Dialog>
      </Stack>
    );
  }

  const radios = data?.radios ?? [];
  const neighbors = data?.neighbors ?? [];
  const ownAPSignals = data?.own_ap_signals ?? [];

  return (
    <Stack spacing={2.5}>
      {error && (
        <Alert severity="error" onClose={() => setError(null)}>
          {error}
        </Alert>
      )}
      {notice && (
        <Alert severity="success" onClose={() => setNotice(null)}>
          {notice}
        </Alert>
      )}

      {/* Top Controls */}
      <Stack direction={{ xs: 'column', sm: 'row' }} justifyContent="space-between" alignItems={{ xs: 'flex-start', sm: 'center' }} spacing={1.5}>
        <ToggleButtonGroup
          size="small"
          exclusive
          value={range}
          onChange={(_, v) => v && setRange(v)}
        >
          <ToggleButton value="1h">1h</ToggleButton>
          <ToggleButton value="6h">6h</ToggleButton>
          <ToggleButton value="12h">12h</ToggleButton>
          <ToggleButton value="24h">24h</ToggleButton>
          <ToggleButton value="7d">7d</ToggleButton>
        </ToggleButtonGroup>

        {canEdit && (
          <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
            <Button
              size="small"
              variant="outlined"
              startIcon={polling ? <CircularProgress size={14} /> : <RefreshIcon />}
              disabled={polling}
              onClick={() => void handlePollNow()}
            >
              {polling ? 'Polling RF…' : 'Poll RF Now'}
            </Button>
            <Tooltip title="Runs an on-demand iwinfo neighbor scan across your OpenWRT APs to detect neighboring channel congestion">
              <Button
                size="small"
                variant="contained"
                startIcon={scanning ? <CircularProgress size={14} color="inherit" /> : <RadarIcon />}
                disabled={scanning}
                onClick={() => void handleScanNeighbors()}
              >
                {scanning ? 'Scanning Neighbors…' : 'Scan Neighbors'}
              </Button>
            </Tooltip>
          </Stack>
        )}
      </Stack>

      {/* Live Radio RF Health Table */}
      <Card variant="outlined">
        <CardContent>
          <Typography variant="subtitle1" fontWeight={700} gutterBottom>
            Radio RF Health &amp; Airtime Utilization
          </Typography>
          <TableContainer>
            <Table size="small" sx={{ minWidth: 760 }}>
              <TableHead>
                <TableRow>
                  <TableCell>AP / Radio</TableCell>
                  <TableCell>Band</TableCell>
                  <TableCell>Channel &amp; Width</TableCell>
                  <TableCell align="right">TX Power</TableCell>
                  <TableCell sx={{ minWidth: 150 }}>Channel Busy</TableCell>
                  <TableCell align="right">Noise Floor</TableCell>
                  <TableCell align="right">Clients (Weak)</TableCell>
                  <TableCell align="right">Avg Signal</TableCell>
                </TableRow>
              </TableHead>
              <TableBody>
                {radios.map((r) => {
                  const busyColor = r.busy_pct >= 65 ? 'error' : r.busy_pct >= 40 ? 'warning' : 'success';
                  return (
                    <TableRow key={`${r.node_id}-${r.radio_name}`} hover sx={{ opacity: r.disabled ? 0.55 : 1 }}>
                      <TableCell>
                        <Typography variant="body2" fontWeight={600}>
                          {r.node_name || r.node_id}
                        </Typography>
                        <Typography variant="caption" color="text.secondary" fontFamily="monospace">
                          {r.radio_name}
                          {r.ifname ? ` (${r.ifname})` : ''}
                        </Typography>
                      </TableCell>
                      <TableCell>
                        <Stack direction="row" spacing={0.5} alignItems="center" flexWrap="wrap" useFlexGap>
                          <Chip size="small" variant="outlined" label={r.band || 'Unknown'} />
                          {r.is_mesh && (
                            <Tooltip title={`802.11s Mesh Backhaul${r.mesh_id ? `: ${r.mesh_id}` : ''}`}>
                              <Chip
                                size="small"
                                color="secondary"
                                variant="outlined"
                                label="Mesh"
                                sx={{ height: 20, fontSize: 10.5 }}
                              />
                            </Tooltip>
                          )}
                        </Stack>
                      </TableCell>
                      <TableCell>
                        <Typography variant="body2" fontFamily="monospace">
                          Ch {r.channel || 'auto'}
                          {r.channel_width ? ` · ${r.channel_width}` : ''}
                        </Typography>
                      </TableCell>
                      <TableCell align="right" sx={{ fontFamily: 'monospace' }}>
                        {r.tx_power_dbm > 0 ? `${r.tx_power_dbm} dBm` : 'Auto'}
                      </TableCell>
                      <TableCell>
                        {r.has_telemetry ? (
                          <Stack spacing={0.35}>
                            <Stack direction="row" justifyContent="space-between">
                              <Typography variant="caption" fontFamily="monospace" fontWeight={600}>
                                {r.busy_pct.toFixed(1)}%
                              </Typography>
                              <Typography variant="caption" color="text.secondary" fontSize={10.5}>
                                RX {r.rx_busy_pct.toFixed(0)}% / TX {r.tx_busy_pct.toFixed(0)}%
                              </Typography>
                            </Stack>
                            <LinearProgress
                              variant="determinate"
                              value={Math.min(100, r.busy_pct)}
                              color={busyColor}
                              sx={{ height: 5, borderRadius: 2 }}
                            />
                          </Stack>
                        ) : (
                          <Typography variant="caption" color="text.secondary">
                            Awaiting RF poll
                          </Typography>
                        )}
                      </TableCell>
                      <TableCell align="right" sx={{ fontFamily: 'monospace' }}>
                        {r.has_telemetry && r.noise_dbm < 0 ? `${r.noise_dbm} dBm` : '—'}
                      </TableCell>
                      <TableCell align="right">
                        {r.has_telemetry ? (
                          <Stack direction="row" spacing={0.5} justifyContent="flex-end" alignItems="center">
                            <Typography variant="body2">{r.client_count}</Typography>
                            {r.weak_client_count > 0 && (
                              <Chip size="small" color="warning" variant="outlined" label={`${r.weak_client_count} weak`} sx={{ height: 18, fontSize: 10 }} />
                            )}
                          </Stack>
                        ) : (
                          '—'
                        )}
                      </TableCell>
                      <TableCell align="right" sx={{ fontFamily: 'monospace' }}>
                        {r.has_telemetry && r.avg_signal_dbm < 0 ? `${r.avg_signal_dbm.toFixed(0)} dBm` : '—'}
                      </TableCell>
                    </TableRow>
                  );
                })}
              </TableBody>
            </Table>
          </TableContainer>
        </CardContent>
      </Card>

      {/* Channel Utilization Time-Series Chart */}
      <Card variant="outlined">
        <CardContent>
          <Typography variant="subtitle1" fontWeight={700} gutterBottom>
            Channel Airtime Utilization Over Time ({range})
          </Typography>
          <TimeSeriesChart
            timestamps={utilChart.timestamps}
            series={utilChart.series}
            height={190}
            minMaxY={25}
            formatY={(v) => `${v.toFixed(0)}%`}
            formatTooltipValue={(v) => `${v.toFixed(1)}% busy`}
            range={range}
            emptyMessage="Collecting per-radio RF survey samples (polls every 60s, or click Poll RF Now)…"
          />
        </CardContent>
      </Card>

      {/* RF, TX Power & 802.11r Advisor */}
      <Card variant="outlined">
        <CardContent>
          <Stack direction={{ xs: 'column', sm: 'row' }} justifyContent="space-between" alignItems={{ xs: 'flex-start', sm: 'center' }} spacing={1} sx={{ mb: 1.5 }}>
            <Box>
              <Typography variant="subtitle1" fontWeight={700}>
                Channel, Transmit Power &amp; 802.11r Roaming Advisor
              </Typography>
              <Typography variant="caption" color="text.secondary">
                Automated RF audit across your OpenWRT radios and multi-AP SSIDs with copyable UCI commands.
              </Typography>
            </Box>
            <ToggleButtonGroup
              size="small"
              exclusive
              value={catFilter}
              onChange={(_, v) => v && setCatFilter(v)}
            >
              <ToggleButton value="all">All</ToggleButton>
              <ToggleButton value="channel">Channels</ToggleButton>
              <ToggleButton value="txpower">TX Power</ToggleButton>
              <ToggleButton value="roaming_80211r">802.11r/k/v</ToggleButton>
            </ToggleButtonGroup>
          </Stack>

          <Stack spacing={1.25}>
            {filteredRecs
              .filter((r) => !r.silenced)
              .map((rec) => {
                const meta = sevMeta(rec.severity);
                return (
                  <Paper
                    key={rec.id}
                    variant="outlined"
                    sx={{
                      p: 1.5,
                      borderRadius: 2,
                      borderLeft: 4,
                      borderLeftColor: `${meta.color}.main`,
                    }}
                  >
                    <Stack spacing={0.75}>
                      <Stack direction="row" justifyContent="space-between" alignItems="flex-start" spacing={1}>
                        <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap" useFlexGap>
                          {meta.icon}
                          <Typography variant="subtitle2" fontWeight={700}>
                            {rec.title}
                          </Typography>
                          <Chip size="small" variant="outlined" label={categoryLabel(rec.category)} sx={{ height: 20, fontSize: 10.5 }} />
                          {rec.band && <Chip size="small" variant="outlined" label={rec.band} sx={{ height: 20, fontSize: 10.5 }} />}
                        </Stack>
                        {canEdit && rec.severity !== 'good' && (
                          <Tooltip title="Silence this recommendation with a reason">
                            <IconButton
                              size="small"
                              aria-label="Silence recommendation"
                              onClick={() => {
                                setSilenceTarget(rec);
                                setSilenceReason('');
                              }}
                            >
                              <NotificationsOffOutlinedIcon fontSize="small" />
                            </IconButton>
                          </Tooltip>
                        )}
                      </Stack>
                      <Typography variant="body2" color="text.secondary">
                        {rec.summary}
                      </Typography>
                      {rec.action === 'scan_neighbors' && canEdit && (
                        <Box>
                          <Button
                            size="small"
                            variant="outlined"
                            startIcon={scanning ? <CircularProgress size={13} /> : <RadarIcon />}
                            disabled={scanning}
                            onClick={() => void handleScanNeighbors()}
                          >
                            {scanning ? 'Scanning Neighbors…' : 'Run Neighbor Scan'}
                          </Button>
                        </Box>
                      )}
                      {rec.uci_snippet && rec.uci_snippet.length > 0 && (
                        <Box
                          sx={{
                            position: 'relative',
                            p: 1,
                            pr: 5,
                            borderRadius: 1.5,
                            bgcolor: theme.palette.mode === 'dark' ? 'rgba(255,255,255,0.04)' : 'rgba(0,0,0,0.04)',
                            fontFamily: 'monospace',
                            fontSize: 11.5,
                            whiteSpace: 'pre-wrap',
                            wordBreak: 'break-all',
                          }}
                        >
                          {rec.uci_snippet.join('\n')}
                          <Tooltip title={copiedId === rec.id ? 'Copied!' : 'Copy UCI commands'}>
                            <IconButton
                              size="small"
                              onClick={() => handleCopySnippet(rec.id, rec.uci_snippet!)}
                              sx={{ position: 'absolute', top: 4, right: 4 }}
                            >
                              {copiedId === rec.id ? <CheckIcon fontSize="small" color="success" /> : <ContentCopyIcon fontSize="small" />}
                            </IconButton>
                          </Tooltip>
                        </Box>
                      )}
                    </Stack>
                  </Paper>
                );
              })}
            {filteredRecs.filter((r) => !r.silenced).length === 0 && (
              <Alert severity="success">No active recommendations in this category.</Alert>
            )}
          </Stack>

          {filteredRecs.some((r) => r.silenced) && (
            <Box sx={{ mt: 2.5 }}>
              <Divider sx={{ mb: 1.5 }} />
              <Typography variant="subtitle2" color="text.secondary" fontWeight={700} gutterBottom>
                Silenced Recommendations ({filteredRecs.filter((r) => r.silenced).length})
              </Typography>
              <Stack spacing={1}>
                {filteredRecs
                  .filter((r) => r.silenced)
                  .map((rec) => (
                    <Paper
                      key={`sil-${rec.id}`}
                      variant="outlined"
                      sx={{
                        p: 1.25,
                        borderRadius: 2,
                        bgcolor: 'action.hover',
                        opacity: 0.85,
                      }}
                    >
                      <Stack direction={{ xs: 'column', sm: 'row' }} justifyContent="space-between" alignItems={{ xs: 'flex-start', sm: 'center' }} spacing={1}>
                        <Box sx={{ minWidth: 0 }}>
                          <Stack direction="row" spacing={0.75} alignItems="center" flexWrap="wrap" useFlexGap>
                            <NotificationsOffOutlinedIcon sx={{ fontSize: 15, color: 'text.secondary' }} />
                            <Typography variant="body2" fontWeight={600}>
                              {rec.title}
                            </Typography>
                            <Chip size="small" variant="outlined" label={categoryLabel(rec.category)} sx={{ height: 18, fontSize: 10 }} />
                          </Stack>
                          <Typography variant="caption" color="text.primary" display="block" sx={{ mt: 0.35 }}>
                            <strong>Reason:</strong> {rec.silenced_reason || 'No reason provided'}
                            {rec.silenced_at ? ` · silenced ${new Date(rec.silenced_at).toLocaleDateString()}` : ''}
                          </Typography>
                        </Box>
                        {canEdit && (
                          <Button
                            size="small"
                            variant="outlined"
                            startIcon={<RestoreOutlinedIcon fontSize="small" />}
                            onClick={() => void handleUnsilence(rec.id)}
                            sx={{ flexShrink: 0 }}
                          >
                            Restore
                          </Button>
                        )}
                      </Stack>
                    </Paper>
                  ))}
              </Stack>
            </Box>
          )}
        </CardContent>
      </Card>

      {/* Graphical RF Channel Spectrum & Neighbor Overlap */}
      {radios.length > 0 && (
        <WiFiSpectrumChart
          radios={radios}
          neighbors={neighbors}
          ownAPSignals={ownAPSignals}
          lastScanAt={data?.last_scan_at}
          canEdit={canEdit}
          scanning={scanning}
          onScanNeighbors={() => void handleScanNeighbors()}
        />
      )}

      {/* Own-AP RF Visibility Matrix (from Scan Neighbors) */}
      {ownAPSignals.length > 0 && (
        <Card variant="outlined">
          <CardContent>
            <Stack direction="row" justifyContent="space-between" alignItems="center" sx={{ mb: 1 }}>
              <Box>
                <Typography variant="subtitle1" fontWeight={700}>
                  Own-AP RF Visibility (Inter-AP Signal Strength)
                </Typography>
                <Typography variant="caption" color="text.secondary">
                  How loudly each of your OpenWRT APs hears your other APs — used to detect RF overlap and pick the best shared channel.
                </Typography>
              </Box>
              {data?.last_scan_at && (
                <Typography variant="caption" color="text.secondary">
                  Scanned {new Date(data.last_scan_at).toLocaleTimeString()}
                </Typography>
              )}
            </Stack>
            <TableContainer>
              <Table size="small" sx={{ minWidth: 620 }}>
                <TableHead>
                  <TableRow>
                    <TableCell>Observer AP</TableCell>
                    <TableCell>Heard AP</TableCell>
                    <TableCell>Band</TableCell>
                    <TableCell align="right">Channel</TableCell>
                    <TableCell align="right">Signal</TableCell>
                    <TableCell>Cell Overlap</TableCell>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {ownAPSignals.map((p, idx) => {
                    const overlap =
                      p.signal_dbm >= -62
                        ? { label: 'Strong overlap', color: 'warning' as const }
                        : p.signal_dbm >= -76
                          ? { label: 'Healthy overlap', color: 'success' as const }
                          : { label: 'Well isolated', color: 'default' as const };
                    return (
                      <TableRow key={`${p.node_id}-${p.peer_node_id}-${p.band}-${idx}`} hover>
                        <TableCell>{p.node_name}</TableCell>
                        <TableCell>
                          <Typography variant="body2" fontWeight={600}>
                            {p.peer_node_name || p.ssid}
                          </Typography>
                        </TableCell>
                        <TableCell>{p.band}</TableCell>
                        <TableCell align="right" sx={{ fontFamily: 'monospace' }}>
                          {p.channel}
                        </TableCell>
                        <TableCell align="right" sx={{ fontFamily: 'monospace', fontWeight: 600 }}>
                          {p.signal_dbm} dBm
                        </TableCell>
                        <TableCell>
                          <Chip size="small" color={overlap.color} variant="outlined" label={overlap.label} sx={{ height: 20, fontSize: 10.5 }} />
                        </TableCell>
                      </TableRow>
                    );
                  })}
                </TableBody>
              </Table>
            </TableContainer>
          </CardContent>
        </Card>
      )}

      {/* Neighboring APs (from on-demand Neighbor Scan) */}
      {neighbors.length > 0 && (
        <Card variant="outlined">
          <CardContent>
            <Stack direction="row" justifyContent="space-between" alignItems="center" sx={{ mb: 1 }}>
              <Typography variant="subtitle1" fontWeight={700}>
                Detected Neighboring APs ({neighbors.length})
              </Typography>
              {data?.last_scan_at && (
                <Typography variant="caption" color="text.secondary">
                  Scanned {new Date(data.last_scan_at).toLocaleTimeString()}
                </Typography>
              )}
            </Stack>
            <TableContainer>
              <Table size="small" sx={{ minWidth: 600 }}>
                <TableHead>
                  <TableRow>
                    <TableCell>Seen By AP</TableCell>
                    <TableCell>Neighbor SSID</TableCell>
                    <TableCell>BSSID</TableCell>
                    <TableCell>Band</TableCell>
                    <TableCell align="right">Channel</TableCell>
                    <TableCell align="right">Signal</TableCell>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {neighbors.slice(0, 30).map((nb, idx) => (
                    <TableRow key={`${nb.node_id}-${nb.bssid}-${idx}`} hover>
                      <TableCell>{nb.node_name}</TableCell>
                      <TableCell>{nb.ssid || <em>(Hidden)</em>}</TableCell>
                      <TableCell sx={{ fontFamily: 'monospace', fontSize: 12 }}>{nb.bssid}</TableCell>
                      <TableCell>{nb.band}</TableCell>
                      <TableCell align="right" sx={{ fontFamily: 'monospace' }}>
                        {nb.channel}
                      </TableCell>
                      <TableCell align="right" sx={{ fontFamily: 'monospace' }}>
                        {nb.signal_dbm} dBm
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </TableContainer>
          </CardContent>
        </Card>
      )}
      {/* Silence Recommendation Dialog */}
      <Dialog open={Boolean(silenceTarget)} onClose={() => !silencing && setSilenceTarget(null)} maxWidth="sm" fullWidth>
        <DialogTitle>Silence Recommendation</DialogTitle>
        <DialogContent>
          <Stack spacing={1.5} sx={{ mt: 0.5 }}>
            <Typography variant="body2" fontWeight={600}>
              {silenceTarget?.title}
            </Typography>
            <Typography variant="caption" color="text.secondary">
              Silenced recommendations move to the bottom section so you can review or restore them anytime.
            </Typography>
            <TextField
              autoFocus
              fullWidth
              size="small"
              multiline
              minRows={2}
              label="Reason for silencing"
              placeholder="e.g., IOTMonkey and SockMonkey serve separate devices; intentional channel plan"
              value={silenceReason}
              onChange={(e) => setSilenceReason(e.target.value)}
            />
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setSilenceTarget(null)} disabled={silencing}>
            Cancel
          </Button>
          <Button
            variant="contained"
            onClick={() => void handleConfirmSilence()}
            disabled={silencing || !silenceReason.trim()}
          >
            {silencing ? 'Silencing…' : 'Silence'}
          </Button>
        </DialogActions>
      </Dialog>
    </Stack>
  );
}
