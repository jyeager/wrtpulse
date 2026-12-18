import { useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import {
  Box,
  Button,
  Card,
  CardContent,
  Chip,
  CircularProgress,
  LinearProgress,
  Stack,
  Typography,
} from '@mui/material';
import WifiOutlinedIcon from '@mui/icons-material/WifiOutlined';
import ArrowForwardIcon from '@mui/icons-material/ArrowForward';

import { api, WiFiRadioHealthSummary } from '../api/client';

interface WiFiAirtimeTileProps {
  range: string;
}

export function WiFiAirtimeTile({ range }: WiFiAirtimeTileProps) {
  const navigate = useNavigate();
  const [radios, setRadios] = useState<WiFiRadioHealthSummary[]>([]);
  const [loading, setLoading] = useState(true);

  const apiRange = range === '30d' ? '7d' : range;

  useEffect(() => {
    let active = true;
    const load = async (silent = false) => {
      if (!silent) setLoading(true);
      try {
        const res = await api.getWiFiHealth(apiRange);
        if (!active) return;
        const sorted = [...(res.radios ?? [])]
          .filter((r) => !r.disabled)
          .sort((a, b) => b.busy_pct - a.busy_pct || a.node_name.localeCompare(b.node_name));
        setRadios(sorted);
      } catch {
        // Keep previous state on transient poll error
      } finally {
        if (active && !silent) setLoading(false);
      }
    };
    void load(false);
    const t = window.setInterval(() => void load(true), 30_000);
    return () => {
      active = false;
      window.clearInterval(t);
    };
  }, [apiRange]);

  const busyColor = (pct: number): 'success' | 'warning' | 'error' => {
    if (pct >= 65) return 'error';
    if (pct >= 40) return 'warning';
    return 'success';
  };

  return (
    <Card variant="outlined" sx={{ height: '100%' }}>
      <CardContent>
        <Stack direction="row" justifyContent="space-between" alignItems="center" sx={{ mb: 1.5 }}>
          <Stack direction="row" spacing={1} alignItems="center">
            <WifiOutlinedIcon fontSize="small" color="primary" />
            <Typography variant="h6" fontWeight={700}>
              Wi-Fi Airtime Utilization
            </Typography>
          </Stack>
          <Button size="small" endIcon={<ArrowForwardIcon />} onClick={() => navigate('/wireless')}>
            Wi-Fi Health
          </Button>
        </Stack>

        {loading && radios.length === 0 ? (
          <Box sx={{ display: 'flex', justifyContent: 'center', py: 3 }}>
            <CircularProgress size={22} />
          </Box>
        ) : radios.length === 0 ? (
          <Typography variant="body2" color="text.secondary">
            No active OpenWRT Wi-Fi radios discovered yet.
          </Typography>
        ) : (
          <Stack spacing={1.25}>
            {radios.map((r) => (
              <Box key={`${r.node_id}-${r.radio_name}`}>
                <Stack direction="row" justifyContent="space-between" alignItems="center" spacing={1} sx={{ mb: 0.35 }}>
                  <Stack direction="row" spacing={0.75} alignItems="center" sx={{ minWidth: 0 }}>
                    <Typography variant="body2" fontWeight={600} noWrap>
                      {r.node_name}
                    </Typography>
                    <Chip size="small" variant="outlined" label={`${r.band} · Ch ${r.channel || '?'}`} sx={{ height: 18, fontSize: 10 }} />
                    {r.is_mesh && <Chip size="small" color="secondary" variant="outlined" label="Mesh" sx={{ height: 18, fontSize: 10 }} />}
                  </Stack>
                  <Stack direction="row" spacing={1} alignItems="center" sx={{ flexShrink: 0 }}>
                    <Typography variant="caption" color="text.secondary" fontFamily="monospace">
                      {r.has_telemetry ? `${r.noise_dbm} dBm · ${r.client_count} sta` : 'no survey'}
                    </Typography>
                    <Typography
                      variant="body2"
                      fontWeight={700}
                      fontFamily="monospace"
                      color={`${busyColor(r.busy_pct)}.main`}
                      sx={{ minWidth: 42, textAlign: 'right' }}
                    >
                      {r.has_telemetry ? `${r.busy_pct.toFixed(0)}%` : '—'}
                    </Typography>
                  </Stack>
                </Stack>
                <LinearProgress
                  variant="determinate"
                  value={r.has_telemetry ? Math.min(100, Math.max(0, r.busy_pct)) : 0}
                  color={busyColor(r.busy_pct)}
                  sx={{ height: 6, borderRadius: 3, bgcolor: 'action.hover' }}
                />
              </Box>
            ))}
          </Stack>
        )}
      </CardContent>
    </Card>
  );
}
