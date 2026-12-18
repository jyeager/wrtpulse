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
  Stack,
  Typography,
} from '@mui/material';
import SpeedOutlinedIcon from '@mui/icons-material/SpeedOutlined';
import PlayArrowIcon from '@mui/icons-material/PlayArrow';
import ArrowForwardIcon from '@mui/icons-material/ArrowForward';

import { api, ApiError, SpeedTestHistoryResponse } from '../api/client';
import { TimeSeriesChart } from './TimeSeriesChart';
import { useAuth } from '../context/AuthContext';

export function WANSpeedTestTile() {
  const navigate = useNavigate();
  const { auth } = useAuth();
  const canEdit = auth?.can_edit ?? false;

  const [data, setData] = useState<SpeedTestHistoryResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [running, setRunning] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async (silent = false) => {
    if (!silent) setLoading(true);
    try {
      const res = await api.getSpeedTestHistory('7d');
      setData(res);
      setRunning(res.running);
    } catch {
      // Keep previous state on transient poll error
    } finally {
      if (!silent) setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load(false);
    const t = window.setInterval(() => void load(true), 60_000);
    return () => window.clearInterval(t);
  }, [load]);

  const handleRun = async () => {
    setRunning(true);
    setError(null);
    try {
      const res = await api.runSpeedTest('7d');
      if (res.history) setData(res.history);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Speed test failed');
    } finally {
      setRunning(false);
    }
  };

  const okHistory = useMemo(
    () => (data?.history ?? []).filter((r) => r.status === 'ok'),
    [data],
  );

  const latest = data?.latest;

  return (
    <Card variant="outlined" sx={{ height: '100%' }}>
      <CardContent>
        <Stack direction="row" justifyContent="space-between" alignItems="center" flexWrap="wrap" gap={1} sx={{ mb: 1.5 }}>
          <Stack direction="row" spacing={1} alignItems="center">
            <SpeedOutlinedIcon fontSize="small" color="primary" />
            <Typography variant="h6" fontWeight={700}>
              WAN Speed Test
            </Typography>
            {data?.schedule.enabled && (
              <Chip
                size="small"
                variant="outlined"
                color="primary"
                label={`Every ${data.schedule.interval_hours}h`}
                sx={{ height: 20, fontSize: 10.5 }}
              />
            )}
          </Stack>
          <Stack direction="row" spacing={0.75} alignItems="center">
            {canEdit && (
              <Button
                size="small"
                variant="outlined"
                startIcon={running ? <CircularProgress size={13} /> : <PlayArrowIcon />}
                disabled={running}
                onClick={() => void handleRun()}
              >
                {running ? 'Testing…' : 'Run Now'}
              </Button>
            )}
            <Button size="small" endIcon={<ArrowForwardIcon />} onClick={() => navigate('/speedtest')}>
              History
            </Button>
          </Stack>
        </Stack>

        {error && (
          <Alert severity="error" sx={{ mb: 1.5 }} onClose={() => setError(null)}>
            {error}
          </Alert>
        )}

        {loading && !data ? (
          <Box sx={{ display: 'flex', justifyContent: 'center', py: 3 }}>
            <CircularProgress size={22} />
          </Box>
        ) : !latest ? (
          <Stack spacing={1} alignItems="flex-start">
            <Typography variant="body2" color="text.secondary">
              No WAN speed tests recorded yet. Click <strong>Run Now</strong> to benchmark your ISP download, upload, and latency.
            </Typography>
          </Stack>
        ) : (
          <Stack spacing={1.5}>
            <Box
              sx={{
                display: 'grid',
                gridTemplateColumns: 'repeat(3, 1fr)',
                gap: 1.5,
              }}
            >
              <Box>
                <Typography variant="caption" color="text.secondary" fontWeight={600}>
                  Download
                </Typography>
                <Typography variant="h6" fontWeight={700} color="primary.main" fontFamily="monospace">
                  {latest.download_mbps.toFixed(1)} <Typography component="span" variant="caption">Mbps</Typography>
                </Typography>
              </Box>
              <Box>
                <Typography variant="caption" color="text.secondary" fontWeight={600}>
                  Upload
                </Typography>
                <Typography variant="h6" fontWeight={700} color="secondary.main" fontFamily="monospace">
                  {latest.upload_mbps.toFixed(1)} <Typography component="span" variant="caption">Mbps</Typography>
                </Typography>
              </Box>
              <Box>
                <Typography variant="caption" color="text.secondary" fontWeight={600}>
                  Ping / Jitter
                </Typography>
                <Typography variant="h6" fontWeight={700} fontFamily="monospace">
                  {latest.ping_ms.toFixed(1)} <Typography component="span" variant="caption">ms</Typography>
                </Typography>
                <Typography variant="caption" color="text.secondary" display="block">
                  ±{latest.jitter_ms.toFixed(1)} ms jitter
                </Typography>
              </Box>
            </Box>

            <Typography variant="caption" color="text.secondary">
              Last tested {new Date(latest.tested_at).toLocaleString()}
              {latest.server_name ? ` · ${latest.server_name}` : ''}
            </Typography>

            {okHistory.length >= 2 && (
              <TimeSeriesChart
                timestamps={okHistory.map((r) => r.tested_at)}
                series={[
                  { key: 'dl', label: 'Download (Mbps)', color: '#1976d2', values: okHistory.map((r) => r.download_mbps) },
                  { key: 'ul', label: 'Upload (Mbps)', color: '#9c27b0', values: okHistory.map((r) => r.upload_mbps) },
                ]}
                height={145}
                formatY={(v) => `${Math.round(v)}`}
              />
            )}
          </Stack>
        )}
      </CardContent>
    </Card>
  );
}
