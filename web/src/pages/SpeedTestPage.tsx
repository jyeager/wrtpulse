import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Alert,
  Box,
  Button,
  Card,
  CardContent,
  Chip,
  CircularProgress,
  FormControl,
  InputLabel,
  MenuItem,
  Select,
  Stack,
  Switch,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  ToggleButton,
  ToggleButtonGroup,
  Typography,
} from '@mui/material';
import PlayArrowIcon from '@mui/icons-material/PlayArrow';
import RefreshIcon from '@mui/icons-material/Refresh';

import { api, ApiError, SpeedTestHistoryResponse } from '../api/client';
import { TimeSeriesChart } from '../components/TimeSeriesChart';
import { useAuth } from '../context/AuthContext';

export function SpeedTestPage() {
  const { auth } = useAuth();
  const canEdit = auth?.can_edit ?? false;

  const [range, setRange] = useState<'24h' | '7d' | '30d' | '90d'>('7d');
  const [data, setData] = useState<SpeedTestHistoryResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [running, setRunning] = useState(false);
  const [savingSched, setSavingSched] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const load = useCallback(
    async (silent = false) => {
      if (!silent) setLoading(true);
      setError(null);
      try {
        const res = await api.getSpeedTestHistory(range);
        setData(res);
        setRunning(res.running);
      } catch (err) {
        if (!silent) setError(err instanceof ApiError ? err.message : 'Failed to load speed test history');
      } finally {
        if (!silent) setLoading(false);
      }
    },
    [range],
  );

  useEffect(() => {
    void load(false);
  }, [load]);

  const handleRunNow = async () => {
    setRunning(true);
    setError(null);
    setNotice(null);
    try {
      const res = await api.runSpeedTest(range);
      if (res.history) setData(res.history);
      setNotice(
        `Speed test complete: ${res.result.download_mbps.toFixed(1)} Mbps down / ${res.result.upload_mbps.toFixed(1)} Mbps up · ${res.result.ping_ms.toFixed(1)} ms ping`,
      );
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Speed test failed');
      await load(true);
    } finally {
      setRunning(false);
    }
  };

  const handleScheduleChange = async (enabled: boolean, intervalHours: number) => {
    setSavingSched(true);
    setError(null);
    try {
      const res = await api.updateSpeedTestSchedule(enabled, intervalHours);
      setData((prev) => (prev ? { ...prev, schedule: res.schedule } : prev));
      setNotice(enabled ? `Scheduled WAN speed tests every ${intervalHours} hour(s).` : 'Scheduled WAN speed tests disabled.');
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to update schedule');
    } finally {
      setSavingSched(false);
    }
  };

  const okHistory = useMemo(
    () => (data?.history ?? []).filter((r) => r.status === 'ok'),
    [data],
  );
  const latest = data?.latest;
  const summary = data?.summary;
  const schedule = data?.schedule;

  if (loading && !data) {
    return (
      <Box sx={{ display: 'flex', justifyContent: 'center', py: 6 }}>
        <CircularProgress />
      </Box>
    );
  }

  return (
    <Stack spacing={2.5}>
      {/* Header & Controls */}
      <Stack
        direction={{ xs: 'column', sm: 'row' }}
        justifyContent="space-between"
        alignItems={{ xs: 'flex-start', sm: 'center' }}
        spacing={1.5}
      >
        <Box>
          <Typography variant="h5" fontWeight={700}>
            WAN Speed Tests
          </Typography>
          <Typography variant="body2" color="text.secondary">
            On-demand and scheduled ISP download, upload, ping, and jitter benchmarks over time (90-day history).
          </Typography>
        </Box>

        <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap" useFlexGap>
          <ToggleButtonGroup size="small" exclusive value={range} onChange={(_, v) => v && setRange(v)}>
            <ToggleButton value="24h">24h</ToggleButton>
            <ToggleButton value="7d">7d</ToggleButton>
            <ToggleButton value="30d">30d</ToggleButton>
            <ToggleButton value="90d">90d</ToggleButton>
          </ToggleButtonGroup>
          <Button size="small" variant="outlined" startIcon={<RefreshIcon />} onClick={() => void load(false)}>
            Refresh
          </Button>
          {canEdit && (
            <Button
              size="small"
              variant="contained"
              startIcon={running ? <CircularProgress size={14} color="inherit" /> : <PlayArrowIcon />}
              disabled={running}
              onClick={() => void handleRunNow()}
            >
              {running ? 'Running Speed Test…' : 'Run Speed Test'}
            </Button>
          )}
        </Stack>
      </Stack>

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

      {/* Schedule Card */}
      {schedule && (
        <Card variant="outlined">
          <CardContent sx={{ py: 1.5, '&:last-child': { pb: 1.5 } }}>
            <Stack
              direction={{ xs: 'column', sm: 'row' }}
              justifyContent="space-between"
              alignItems={{ xs: 'flex-start', sm: 'center' }}
              spacing={1.5}
            >
              <Box>
                <Typography variant="subtitle2" fontWeight={700}>
                  Scheduled Automatic Speed Tests
                </Typography>
                <Typography variant="caption" color="text.secondary">
                  {schedule.enabled
                    ? `Running automatically every ${schedule.interval_hours} hour(s)${
                        schedule.next_run_at ? ` · Next run: ${new Date(schedule.next_run_at).toLocaleString()}` : ''
                      }`
                    : 'Disabled — run tests manually or enable a periodic schedule to track ISP throughput trends.'}
                </Typography>
              </Box>
              {canEdit && (
                <Stack direction="row" spacing={1.5} alignItems="center">
                  <FormControl size="small" sx={{ minWidth: 130 }}>
                    <InputLabel id="speedtest-interval-label">Interval</InputLabel>
                    <Select
                      labelId="speedtest-interval-label"
                      label="Interval"
                      value={schedule.interval_hours}
                      disabled={savingSched}
                      onChange={(e) => void handleScheduleChange(schedule.enabled, Number(e.target.value))}
                    >
                      <MenuItem value={1}>Every 1h</MenuItem>
                      <MenuItem value={3}>Every 3h</MenuItem>
                      <MenuItem value={6}>Every 6h</MenuItem>
                      <MenuItem value={12}>Every 12h</MenuItem>
                      <MenuItem value={24}>Every 24h</MenuItem>
                    </Select>
                  </FormControl>
                  <Switch
                    checked={schedule.enabled}
                    disabled={savingSched}
                    onChange={(_, checked) => void handleScheduleChange(checked, schedule.interval_hours)}
                  />
                </Stack>
              )}
            </Stack>
          </CardContent>
        </Card>
      )}

      {/* Summary KPIs */}
      <Box
        sx={{
          display: 'grid',
          gridTemplateColumns: { xs: 'repeat(2, 1fr)', md: 'repeat(4, 1fr)' },
          gap: 2,
        }}
      >
        {[
          {
            label: 'Latest Download',
            value: latest ? `${latest.download_mbps.toFixed(1)} Mbps` : '—',
            sub: summary && summary.count > 0 ? `Avg ${summary.avg_download_mbps.toFixed(1)} · Peak ${summary.max_download_mbps.toFixed(1)}` : 'No tests yet',
          },
          {
            label: 'Latest Upload',
            value: latest ? `${latest.upload_mbps.toFixed(1)} Mbps` : '—',
            sub: summary && summary.count > 0 ? `Avg ${summary.avg_upload_mbps.toFixed(1)} · Peak ${summary.max_upload_mbps.toFixed(1)}` : 'No tests yet',
          },
          {
            label: 'Latest Ping',
            value: latest ? `${latest.ping_ms.toFixed(1)} ms` : '—',
            sub: summary && summary.count > 0 ? `Avg ${summary.avg_ping_ms.toFixed(1)} ms (${range})` : '—',
          },
          {
            label: 'Latest Jitter',
            value: latest ? `${latest.jitter_ms.toFixed(1)} ms` : '—',
            sub: latest?.server_name || 'Cloudflare Edge',
          },
        ].map((kpi) => (
          <Card key={kpi.label} variant="outlined">
            <CardContent sx={{ py: 1.5, '&:last-child': { pb: 1.5 } }}>
              <Typography variant="caption" color="text.secondary" fontWeight={600}>
                {kpi.label}
              </Typography>
              <Typography variant="h5" fontWeight={700} fontFamily="monospace" sx={{ my: 0.25 }}>
                {kpi.value}
              </Typography>
              <Typography variant="caption" color="text.secondary">
                {kpi.sub}
              </Typography>
            </CardContent>
          </Card>
        ))}
      </Box>

      {/* Charts */}
      <Box
        sx={{
          display: 'grid',
          gridTemplateColumns: { xs: '1fr', lg: 'repeat(2, 1fr)' },
          gap: 2,
        }}
      >
        <Card variant="outlined">
          <CardContent>
            <Typography variant="subtitle1" fontWeight={700} gutterBottom>
              Download &amp; Upload Throughput ({range})
            </Typography>
            {okHistory.length === 0 ? (
              <Alert severity="info">Run a speed test to start plotting ISP throughput over time.</Alert>
            ) : (
              <TimeSeriesChart
                timestamps={okHistory.map((r) => r.tested_at)}
                series={[
                  { key: 'dl', label: 'Download (Mbps)', color: '#1976d2', values: okHistory.map((r) => r.download_mbps) },
                  { key: 'ul', label: 'Upload (Mbps)', color: '#9c27b0', values: okHistory.map((r) => r.upload_mbps) },
                ]}
                height={220}
                formatY={(v) => `${Math.round(v)} Mbps`}
              />
            )}
          </CardContent>
        </Card>

        <Card variant="outlined">
          <CardContent>
            <Typography variant="subtitle1" fontWeight={700} gutterBottom>
              Latency &amp; Jitter ({range})
            </Typography>
            {okHistory.length === 0 ? (
              <Alert severity="info">Latency and jitter measurements will appear here after your first speed test.</Alert>
            ) : (
              <TimeSeriesChart
                timestamps={okHistory.map((r) => r.tested_at)}
                series={[
                  { key: 'ping', label: 'Ping (ms)', color: '#2e7d32', values: okHistory.map((r) => r.ping_ms) },
                  { key: 'jitter', label: 'Jitter (ms)', color: '#ed6c02', values: okHistory.map((r) => r.jitter_ms) },
                ]}
                height={220}
                formatY={(v) => `${v.toFixed(0)} ms`}
              />
            )}
          </CardContent>
        </Card>
      </Box>

      {/* History Table */}
      <Card variant="outlined">
        <CardContent>
          <Typography variant="subtitle1" fontWeight={700} gutterBottom>
            Speed Test History ({data?.history.length ?? 0})
          </Typography>
          {(data?.history.length ?? 0) === 0 ? (
            <Typography variant="body2" color="text.secondary">
              No speed tests recorded in this time window.
            </Typography>
          ) : (
            <TableContainer>
              <Table size="small" sx={{ minWidth: 720 }}>
                <TableHead>
                  <TableRow>
                    <TableCell>Time</TableCell>
                    <TableCell>Trigger</TableCell>
                    <TableCell align="right">Download</TableCell>
                    <TableCell align="right">Upload</TableCell>
                    <TableCell align="right">Ping</TableCell>
                    <TableCell align="right">Jitter</TableCell>
                    <TableCell>Edge Server</TableCell>
                    <TableCell>Status</TableCell>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {[...(data?.history ?? [])].reverse().map((r) => (
                    <TableRow key={r.id} hover>
                      <TableCell sx={{ whiteSpace: 'nowrap' }}>
                        <Typography variant="caption" color="text.secondary">
                          {new Date(r.tested_at).toLocaleString()}
                        </Typography>
                      </TableCell>
                      <TableCell>
                        <Chip
                          size="small"
                          variant="outlined"
                          color={r.trigger === 'scheduled' ? 'primary' : 'default'}
                          label={r.trigger}
                          sx={{ height: 20, fontSize: 10.5 }}
                        />
                      </TableCell>
                      <TableCell align="right" sx={{ fontFamily: 'monospace', fontWeight: 700 }}>
                        {r.status === 'ok' ? `${r.download_mbps.toFixed(1)} Mbps` : '—'}
                      </TableCell>
                      <TableCell align="right" sx={{ fontFamily: 'monospace', fontWeight: 700 }}>
                        {r.status === 'ok' ? `${r.upload_mbps.toFixed(1)} Mbps` : '—'}
                      </TableCell>
                      <TableCell align="right" sx={{ fontFamily: 'monospace' }}>
                        {r.status === 'ok' ? `${r.ping_ms.toFixed(1)} ms` : '—'}
                      </TableCell>
                      <TableCell align="right" sx={{ fontFamily: 'monospace' }}>
                        {r.status === 'ok' ? `${r.jitter_ms.toFixed(1)} ms` : '—'}
                      </TableCell>
                      <TableCell>{r.server_name || '—'}</TableCell>
                      <TableCell>
                        {r.status === 'ok' ? (
                          <Chip size="small" color="success" variant="outlined" label="OK" sx={{ height: 20, fontSize: 10.5 }} />
                        ) : (
                          <Chip size="small" color="error" label={r.error_message || 'Error'} sx={{ height: 20, fontSize: 10.5 }} />
                        )}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </TableContainer>
          )}
        </CardContent>
      </Card>
    </Stack>
  );
}
