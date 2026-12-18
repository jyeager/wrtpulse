import { useEffect, useMemo, useState } from 'react';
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
import PublicOutlinedIcon from '@mui/icons-material/PublicOutlined';
import ArrowForwardIcon from '@mui/icons-material/ArrowForward';

import { ExternalConnectionsSnapshot } from '../api/client';

function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 B';
  if (bytes >= 1_073_741_824) return `${(bytes / 1_073_741_824).toFixed(2)} GB`;
  if (bytes >= 1_048_576) return `${(bytes / 1_048_576).toFixed(1)} MB`;
  if (bytes >= 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${bytes} B`;
}

function formatBps(bps: number): string {
  if (!Number.isFinite(bps) || bps <= 0) return '';
  if (bps >= 1_000_000_000) return `${(bps / 1_000_000_000).toFixed(1)} Gbps`;
  if (bps >= 1_000_000) return `${(bps / 1_000_000).toFixed(1)} Mbps`;
  if (bps >= 1_000) return `${(bps / 1_000).toFixed(0)} Kbps`;
  return `${Math.round(bps)} bps`;
}

export function TopConnectionsTile() {
  const navigate = useNavigate();
  const [snapshot, setSnapshot] = useState<ExternalConnectionsSnapshot | null>(null);

  useEffect(() => {
    const es = new EventSource('/api/v1/connections/external/stream', { withCredentials: true });
    es.onmessage = (ev) => {
      try {
        setSnapshot(JSON.parse(ev.data as string) as ExternalConnectionsSnapshot);
      } catch {
        // ignore malformed frame
      }
    };
    return () => es.close();
  }, []);

  const topConns = useMemo(() => {
    const list = snapshot?.connections ?? [];
    return [...list]
      .sort((a, b) => b.rx_bytes + b.tx_bytes - (a.rx_bytes + a.tx_bytes) || b.rx_bps + b.tx_bps - (a.rx_bps + a.tx_bps))
      .slice(0, 8);
  }, [snapshot]);

  const maxBytes = topConns[0] ? Math.max(1, topConns[0].rx_bytes + topConns[0].tx_bytes) : 1;

  return (
    <Card variant="outlined" sx={{ height: '100%' }}>
      <CardContent>
        <Stack direction="row" justifyContent="space-between" alignItems="center" flexWrap="wrap" gap={1} sx={{ mb: 1.5 }}>
          <Stack direction="row" spacing={1} alignItems="center">
            <PublicOutlinedIcon fontSize="small" color="primary" />
            <Typography variant="h6" fontWeight={700}>
              Top External Connections
            </Typography>
            {snapshot && (
              <Chip
                size="small"
                color="primary"
                variant="outlined"
                label={`${snapshot.active_count} active`}
                sx={{ height: 20, fontSize: 10.5 }}
              />
            )}
          </Stack>
          <Button size="small" endIcon={<ArrowForwardIcon />} onClick={() => navigate('/connections')}>
            Connections
          </Button>
        </Stack>

        {!snapshot ? (
          <Box sx={{ display: 'flex', justifyContent: 'center', py: 3 }}>
            <CircularProgress size={22} />
          </Box>
        ) : topConns.length === 0 ? (
          <Typography variant="body2" color="text.secondary">
            {snapshot.notice || 'No active external connections detected right now.'}
          </Typography>
        ) : (
          <Stack spacing={1.15}>
            {topConns.map((c) => {
              const total = c.rx_bytes + c.tx_bytes;
              const rate = c.rx_bps + c.tx_bps;
              const pct = (total / maxBytes) * 100;
              const loc = [c.city, c.country_code].filter(Boolean).join(', ');
              const sub = [c.hostname ? c.remote_ip : '', c.as_org, loc].filter(Boolean).join(' · ');
              return (
                <Box
                  key={c.remote_ip}
                  onClick={() => navigate('/connections')}
                  sx={{
                    cursor: 'pointer',
                    opacity: c.state === 'fading' ? 0.65 : 1,
                    '&:hover .conn-host': { textDecoration: 'underline' },
                  }}
                >
                  <Stack direction="row" justifyContent="space-between" alignItems="center" spacing={1} sx={{ mb: 0.25 }}>
                    <Box sx={{ minWidth: 0 }}>
                      <Typography className="conn-host" variant="body2" fontFamily="monospace" fontWeight={700} fontSize={12.5} noWrap>
                        {c.hostname || c.remote_ip}
                      </Typography>
                      {sub && (
                        <Typography variant="caption" color="text.secondary" noWrap display="block">
                          {sub}
                        </Typography>
                      )}
                    </Box>
                    <Stack alignItems="flex-end" sx={{ flexShrink: 0 }}>
                      <Typography variant="body2" fontWeight={700} fontFamily="monospace" sx={{ whiteSpace: 'nowrap' }}>
                        {formatBytes(total)}
                      </Typography>
                      {rate > 0 && (
                        <Typography variant="caption" color="primary.main" fontFamily="monospace" sx={{ whiteSpace: 'nowrap' }}>
                          {formatBps(rate)}
                        </Typography>
                      )}
                    </Stack>
                  </Stack>
                  <LinearProgress
                    variant="determinate"
                    value={pct}
                    color={c.state === 'fading' ? 'inherit' : 'primary'}
                    sx={{ height: 5, borderRadius: 3, bgcolor: 'action.hover' }}
                  />
                </Box>
              );
            })}
          </Stack>
        )}
      </CardContent>
    </Card>
  );
}
