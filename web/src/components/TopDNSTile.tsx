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
import TravelExploreOutlinedIcon from '@mui/icons-material/TravelExploreOutlined';
import ArrowForwardIcon from '@mui/icons-material/ArrowForward';

import { api, DNSAnalyticsSummary, DNSDomainStat } from '../api/client';

interface TopDNSTileProps {
  range: string;
}

export function TopDNSTile({ range }: TopDNSTileProps) {
  const navigate = useNavigate();
  const [summary, setSummary] = useState<DNSAnalyticsSummary | null>(null);
  const [domains, setDomains] = useState<DNSDomainStat[]>([]);
  const [loading, setLoading] = useState(true);

  const apiRange = range === '30d' ? '7d' : range;

  useEffect(() => {
    let active = true;
    const load = async (silent = false) => {
      if (!silent) setLoading(true);
      try {
        const res = await api.getDNSAnalytics({ range: apiRange, limit: 10 });
        if (!active) return;
        setSummary(res.analytics.summary);
        setDomains(res.analytics.top_domains ?? []);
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

  const maxCount = domains[0]?.count || 1;

  return (
    <Card variant="outlined" sx={{ height: '100%' }}>
      <CardContent>
        <Stack direction="row" justifyContent="space-between" alignItems="center" flexWrap="wrap" gap={1} sx={{ mb: 1.5 }}>
          <Stack direction="row" spacing={1} alignItems="center">
            <TravelExploreOutlinedIcon fontSize="small" color="primary" />
            <Typography variant="h6" fontWeight={700}>
              Top DNS Domains
            </Typography>
            {summary && summary.total_queries > 0 && (
              <Chip
                size="small"
                variant="outlined"
                label={`${summary.total_queries.toLocaleString()} queries · ${summary.cache_hit_pct.toFixed(0)}% cached`}
                sx={{ height: 20, fontSize: 10.5 }}
              />
            )}
          </Stack>
          <Button size="small" endIcon={<ArrowForwardIcon />} onClick={() => navigate('/dns')}>
            DNS Visibility
          </Button>
        </Stack>

        {loading && domains.length === 0 ? (
          <Box sx={{ display: 'flex', justifyContent: 'center', py: 3 }}>
            <CircularProgress size={22} />
          </Box>
        ) : domains.length === 0 ? (
          <Stack spacing={1} alignItems="flex-start">
            <Typography variant="body2" color="text.secondary">
              No DNS queries recorded in this window yet. Enable OpenWRT dnsmasq query logging on the DNS page to see top domains here.
            </Typography>
            <Button size="small" variant="outlined" onClick={() => navigate('/dns')}>
              Open DNS Setup
            </Button>
          </Stack>
        ) : (
          <Stack spacing={1.1}>
            {domains.slice(0, 8).map((d) => {
              const pct = (d.count / maxCount) * 100;
              return (
                <Box
                  key={d.domain}
                  onClick={() => navigate('/dns')}
                  sx={{ cursor: 'pointer', '&:hover .dns-dom': { textDecoration: 'underline' } }}
                >
                  <Stack direction="row" justifyContent="space-between" alignItems="center" spacing={1} sx={{ mb: 0.3 }}>
                    <Typography className="dns-dom" variant="body2" fontFamily="monospace" fontSize={12.5} noWrap sx={{ minWidth: 0 }}>
                      {d.domain}
                    </Typography>
                    <Stack direction="row" spacing={1} alignItems="center" sx={{ flexShrink: 0 }}>
                      <Typography variant="caption" color="text.secondary">
                        {d.unique_clients} client{d.unique_clients === 1 ? '' : 's'}
                      </Typography>
                      <Typography variant="body2" fontWeight={700} fontFamily="monospace" sx={{ minWidth: 44, textAlign: 'right' }}>
                        {d.count.toLocaleString()}
                      </Typography>
                    </Stack>
                  </Stack>
                  <LinearProgress
                    variant="determinate"
                    value={pct}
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
