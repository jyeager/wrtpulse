import { useCallback, useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import {
  Alert,
  Box,
  Button,
  Card,
  CardContent,
  Chip,
  CircularProgress,
  Drawer,
  Grid2 as Grid,
  IconButton,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  ToggleButton,
  ToggleButtonGroup,
  Typography,
  useTheme,
} from '@mui/material';
import CloseIcon from '@mui/icons-material/Close';
import DevicesOutlinedIcon from '@mui/icons-material/DevicesOutlined';

import { api, ApiError, NodeMetricsDetail } from '../api/client';
import { TimeSeriesChart } from './TimeSeriesChart';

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
  if (d > 0) return `${d}d ${h}h ${m}m`;
  if (h > 0) return `${h}h ${m}m`;
  return `${m}m`;
}

interface NodeMetricsDrawerProps {
  nodeId: string | null;
  onClose: () => void;
}

export function NodeMetricsDrawer({ nodeId, onClose }: NodeMetricsDrawerProps) {
  const theme = useTheme();
  const navigate = useNavigate();
  const [range, setRange] = useState('24h');
  const [data, setData] = useState<NodeMetricsDetail | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    if (!nodeId) return;
    setLoading(true);
    setError(null);
    try {
      const res = await api.getNodeMetrics(nodeId, range);
      setData(res);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to load node metrics');
    } finally {
      setLoading(false);
    }
  }, [nodeId, range]);

  useEffect(() => {
    if (!nodeId) {
      setData(null);
      return;
    }
    void load();
    const es = new EventSource('/api/v1/metrics/stream', { withCredentials: true });
    es.onmessage = () => {
      void load();
    };
    return () => es.close();
  }, [nodeId, load]);

  const h = data?.latest_health;
  const memPct = h && h.mem_total_bytes > 0 ? Math.round((h.mem_used_bytes / h.mem_total_bytes) * 100) : 0;
  const series = data?.health_series ?? [];

  return (
    <Drawer
      anchor="right"
      open={Boolean(nodeId)}
      onClose={onClose}
      PaperProps={{ sx: { width: { xs: '100%', md: 720 }, p: { xs: 2, sm: 3 } } }}
    >
      <Stack spacing={2.5}>
        <Stack direction="row" alignItems="center" justifyContent="space-between" spacing={1}>
          <Box>
            <Typography variant="h6" fontWeight={700}>
              {data?.node_name ?? 'Node Telemetry'}
            </Typography>
            <Typography variant="caption" color="text.secondary">
              Per-node CPU, memory, interfaces, VLANs, Wi-Fi SSIDs &amp; direct clients
            </Typography>
          </Box>
          <Stack direction="row" spacing={1} alignItems="center">
            <ToggleButtonGroup
              size="small"
              exclusive
              value={range}
              onChange={(_, v: string | null) => v && setRange(v)}
            >
              {['1h', '6h', '24h', '7d', '30d'].map((r) => (
                <ToggleButton key={r} value={r}>
                  {r}
                </ToggleButton>
              ))}
            </ToggleButtonGroup>
            <IconButton onClick={onClose} aria-label="Close node metrics">
              <CloseIcon />
            </IconButton>
          </Stack>
        </Stack>

        {error && <Alert severity="error">{error}</Alert>}

        {loading && !data ? (
          <Box sx={{ display: 'flex', justifyContent: 'center', py: 6 }}>
            <CircularProgress />
          </Box>
        ) : data ? (
          <>
            {/* Health KPI Cards */}
            <Grid container spacing={1.5}>
              <Grid size={{ xs: 6, sm: 3 }}>
                <Card variant="outlined">
                  <CardContent sx={{ py: 1.5, '&:last-child': { pb: 1.5 } }}>
                    <Typography variant="caption" color="text.secondary">
                      CPU / Load (1m·5m·15m)
                    </Typography>
                    <Typography variant="h6" fontWeight={700}>
                      {h ? `${h.cpu_pct.toFixed(1)}%` : '—'}
                    </Typography>
                    <Typography variant="caption" color="text.secondary">
                      {h ? `${h.load_1m.toFixed(2)} · ${h.load_5m.toFixed(2)} · ${h.load_15m.toFixed(2)}` : 'Waiting for sample'}
                    </Typography>
                  </CardContent>
                </Card>
              </Grid>
              <Grid size={{ xs: 6, sm: 3 }}>
                <Card variant="outlined">
                  <CardContent sx={{ py: 1.5, '&:last-child': { pb: 1.5 } }}>
                    <Typography variant="caption" color="text.secondary">
                      Memory
                    </Typography>
                    <Typography variant="h6" fontWeight={700}>
                      {h && h.mem_total_bytes > 0 ? `${memPct}%` : '—'}
                    </Typography>
                    <Typography variant="caption" color="text.secondary">
                      {h && h.mem_total_bytes > 0
                        ? `${formatBytes(h.mem_used_bytes)} / ${formatBytes(h.mem_total_bytes)}`
                        : '—'}
                    </Typography>
                  </CardContent>
                </Card>
              </Grid>
              <Grid size={{ xs: 6, sm: 3 }}>
                <Card variant="outlined">
                  <CardContent sx={{ py: 1.5, '&:last-child': { pb: 1.5 } }}>
                    <Typography variant="caption" color="text.secondary">
                      Uptime {h?.temp_c ? '· Temp' : ''}
                    </Typography>
                    <Typography variant="h6" fontWeight={700}>
                      {h ? formatUptime(h.uptime_sec) : '—'}
                    </Typography>
                    <Typography variant="caption" color="text.secondary">
                      {h?.temp_c ? `${h.temp_c.toFixed(1)} °C` : 'Thermal sensor N/A'}
                    </Typography>
                  </CardContent>
                </Card>
              </Grid>
              <Grid size={{ xs: 6, sm: 3 }}>
                <Card variant="outlined">
                  <CardContent sx={{ py: 1.5, '&:last-child': { pb: 1.5 } }}>
                    <Typography variant="caption" color="text.secondary">
                      Direct Clients
                    </Typography>
                    <Typography variant="h6" fontWeight={700}>
                      {h ? h.clients_wifi + h.clients_wired : 0}
                    </Typography>
                    <Typography variant="caption" color="text.secondary">
                      {h ? `${h.clients_wifi} Wi-Fi · ${h.clients_wired} Wired` : '—'}
                    </Typography>
                  </CardContent>
                </Card>
              </Grid>
            </Grid>

            <Box>
              <Button
                size="small"
                variant="outlined"
                startIcon={<DevicesOutlinedIcon />}
                onClick={() => {
                  onClose();
                  navigate(`/devices?node_id=${encodeURIComponent(data.node_id)}`);
                }}
              >
                View Connected Devices on {data.node_name}
              </Button>
            </Box>

            {/* CPU Trend Chart */}
            <Card variant="outlined">
              <CardContent>
                <Typography variant="subtitle2" fontWeight={600} gutterBottom>
                  CPU Utilization ({range})
                </Typography>
                <TimeSeriesChart
                  timestamps={series.map((p) => p.bucket_ts)}
                  series={[
                    {
                      key: 'cpu',
                      label: 'CPU',
                      color: theme.palette.primary.main,
                      values: series.map((p) => p.cpu_pct),
                    },
                  ]}
                  height={160}
                  fixedMaxY={100}
                  formatY={(v) => `${Math.round(v)}%`}
                  formatTooltipValue={(v) => `${v.toFixed(1)}%`}
                  range={range}
                  emptyMessage="Collecting CPU utilization samples…"
                />
              </CardContent>
            </Card>

            {/* Per-Interface Traffic Table */}
            <Card variant="outlined">
              <CardContent>
                <Typography variant="subtitle2" fontWeight={600} gutterBottom>
                  Per-Interface Traffic ({range})
                </Typography>
                <TableContainer>
                  <Table size="small">
                    <TableHead>
                      <TableRow>
                        <TableCell>Interface</TableCell>
                        <TableCell>Kind</TableCell>
                        <TableCell align="right">RX Rate</TableCell>
                        <TableCell align="right">TX Rate</TableCell>
                        <TableCell align="right">RX Total</TableCell>
                        <TableCell align="right">TX Total</TableCell>
                        <TableCell align="right">Errors</TableCell>
                      </TableRow>
                    </TableHead>
                    <TableBody>
                      {data.interfaces.length === 0 ? (
                        <TableRow>
                          <TableCell colSpan={7} align="center" sx={{ py: 2, color: 'text.secondary' }}>
                            Collecting initial 30s counter baseline…
                          </TableCell>
                        </TableRow>
                      ) : (
                        data.interfaces.map((row) => (
                          <TableRow key={row.key}>
                            <TableCell sx={{ fontFamily: 'monospace', fontWeight: 600 }}>
                              {row.label}
                              {row.ssid ? ` (${row.ssid})` : ''}
                            </TableCell>
                            <TableCell>
                              <Chip size="small" label={row.kind || 'other'} variant="outlined" />
                            </TableCell>
                            <TableCell align="right">{formatBps(row.rx_bps)}</TableCell>
                            <TableCell align="right">{formatBps(row.tx_bps)}</TableCell>
                            <TableCell align="right">{formatBytes(row.rx_bytes_sum)}</TableCell>
                            <TableCell align="right">{formatBytes(row.tx_bytes_sum)}</TableCell>
                            <TableCell align="right">{(row.rx_errors ?? 0) + (row.tx_errors ?? 0)}</TableCell>
                          </TableRow>
                        ))
                      )}
                    </TableBody>
                  </Table>
                </TableContainer>
              </CardContent>
            </Card>
          </>
        ) : null}
      </Stack>
    </Drawer>
  );
}
