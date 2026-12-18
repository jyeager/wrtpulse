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
  FormControl,
  IconButton,
  InputAdornment,
  InputLabel,
  LinearProgress,
  MenuItem,
  Select,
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
import SearchIcon from '@mui/icons-material/Search';
import ClearIcon from '@mui/icons-material/Clear';
import OpenInNewIcon from '@mui/icons-material/OpenInNew';
import CheckCircleOutlineIcon from '@mui/icons-material/CheckCircleOutline';
import SettingsInputAntennaIcon from '@mui/icons-material/SettingsInputAntenna';

import { api, ApiError, DNSAnalyticsResponse, NodeDNSLoggingStatus } from '../api/client';
import { TimeSeriesChart } from '../components/TimeSeriesChart';
import { useAuth } from '../context/AuthContext';

export function DNSPage() {
  const theme = useTheme();
  const navigate = useNavigate();
  const { auth } = useAuth();
  const canEdit = auth?.can_edit ?? false;

  const [range, setRange] = useState<'1h' | '6h' | '12h' | '24h' | '7d'>('24h');
  const [searchInput, setSearchInput] = useState('');
  const [search, setSearch] = useState('');
  const [domainFilter, setDomainFilter] = useState('');
  const [clientFilter, setClientFilter] = useState('');
  const [actionFilter, setActionFilter] = useState('');
  const [qtypeFilter, setQtypeFilter] = useState('');

  const [data, setData] = useState<DNSAnalyticsResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const [toggleTarget, setToggleTarget] = useState<{ node: NodeDNSLoggingStatus; enable: boolean } | null>(null);
  const [toggling, setToggling] = useState(false);

  // Debounce free-text search
  useEffect(() => {
    const t = window.setTimeout(() => setSearch(searchInput.trim()), 280);
    return () => window.clearTimeout(t);
  }, [searchInput]);

  const load = useCallback(
    async (silent = false) => {
      if (!silent) setLoading(true);
      setError(null);
      try {
        const res = await api.getDNSAnalytics({
          range,
          q: search || undefined,
          domain: domainFilter || undefined,
          client_ip: clientFilter || undefined,
          action: actionFilter || undefined,
          qtype: qtypeFilter || undefined,
          limit: 150,
        });
        setData(res);
      } catch (err) {
        if (!silent) setError(err instanceof ApiError ? err.message : 'Failed to load DNS analytics');
      } finally {
        if (!silent) setLoading(false);
      }
    },
    [range, search, domainFilter, clientFilter, actionFilter, qtypeFilter],
  );

  useEffect(() => {
    void load(false);
    const t = window.setInterval(() => {
      void load(true);
    }, 15_000);
    return () => window.clearInterval(t);
  }, [load]);

  const handleConfirmToggleLogging = async () => {
    if (!toggleTarget) return;
    setToggling(true);
    setError(null);
    setNotice(null);
    try {
      const res = await api.setDNSLogging(toggleTarget.node.node_id, toggleTarget.enable);
      setNotice(
        res.status.log_queries
          ? `Enabled dnsmasq query logging on ${res.status.node_name} and reloaded dnsmasq. Live DNS queries will appear within seconds as clients make lookups.`
          : `Disabled dnsmasq query logging on ${res.status.node_name}.`,
      );
      setToggleTarget(null);
      await load(true);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to update dnsmasq logging');
    } finally {
      setToggling(false);
    }
  };

  const chartData = useMemo(() => {
    const series = data?.analytics.series ?? [];
    return {
      timestamps: series.map((b) => b.bucket_ts),
      lines: [
        { key: 'total', label: 'Total Queries', color: '#1976d2', values: series.map((b) => b.total) },
        { key: 'forwarded', label: 'Forwarded', color: '#0288d1', values: series.map((b) => b.forwarded) },
        { key: 'cached', label: 'Cached', color: '#2e7d32', values: series.map((b) => b.cached) },
        {
          key: 'blocked',
          label: 'Blocked / NXDOMAIN',
          color: '#d32f2f',
          values: series.map((b) => b.blocked + b.nxdomain),
        },
      ],
    };
  }, [data]);

  const summary = data?.analytics.summary;
  const topDomains = data?.analytics.top_domains ?? [];
  const topBlocked = data?.analytics.top_blocked ?? [];
  const topClients = data?.analytics.top_clients ?? [];
  const queryTypes = data?.analytics.query_types ?? [];
  const upstreams = data?.analytics.upstreams ?? [];
  const recentQueries = data?.analytics.recent_queries ?? [];
  const nodes = data?.nodes ?? [];

  const anyLoggingEnabled = nodes.some((n) => n.log_queries);
  const hasFilters = Boolean(search || domainFilter || clientFilter || actionFilter || qtypeFilter);

  const actionChip = (action: string) => {
    switch (action) {
      case 'cached':
        return <Chip size="small" color="success" variant="outlined" label="Cached" sx={{ height: 20, fontSize: 10.5 }} />;
      case 'forwarded':
        return <Chip size="small" color="primary" variant="outlined" label="Forwarded" sx={{ height: 20, fontSize: 10.5 }} />;
      case 'blocked':
        return <Chip size="small" color="error" label="Blocked" sx={{ height: 20, fontSize: 10.5 }} />;
      case 'nxdomain':
        return <Chip size="small" color="warning" variant="outlined" label="NXDOMAIN" sx={{ height: 20, fontSize: 10.5 }} />;
      case 'local':
        return <Chip size="small" color="secondary" variant="outlined" label="Local" sx={{ height: 20, fontSize: 10.5 }} />;
      default:
        return <Chip size="small" variant="outlined" label="Queried" sx={{ height: 20, fontSize: 10.5 }} />;
    }
  };

  if (loading && !data) {
    return (
      <Box sx={{ display: 'flex', justifyContent: 'center', py: 6 }}>
        <CircularProgress />
      </Box>
    );
  }

  return (
    <Stack spacing={2.5}>
      {/* Page Header & Range Controls */}
      <Stack
        direction={{ xs: 'column', sm: 'row' }}
        justifyContent="space-between"
        alignItems={{ xs: 'flex-start', sm: 'center' }}
        spacing={1.5}
      >
        <Box>
          <Typography variant="h5" fontWeight={700}>
            DNS Query Visibility
          </Typography>
          <Typography variant="body2" color="text.secondary">
            Live DNS traffic, top queried &amp; blocked domains, client lookup volume, cache hit rate, and searchable query log.
          </Typography>
        </Box>

        <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap" useFlexGap>
          <ToggleButtonGroup size="small" exclusive value={range} onChange={(_, v) => v && setRange(v)}>
            <ToggleButton value="1h">1h</ToggleButton>
            <ToggleButton value="6h">6h</ToggleButton>
            <ToggleButton value="12h">12h</ToggleButton>
            <ToggleButton value="24h">24h</ToggleButton>
            <ToggleButton value="7d">7d</ToggleButton>
          </ToggleButtonGroup>
          <Button size="small" variant="outlined" startIcon={<RefreshIcon />} onClick={() => void load(false)}>
            Refresh
          </Button>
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

      {/* OpenWRT dnsmasq Query Logging Status Banner */}
      {nodes.length > 0 && (
        <Card variant="outlined">
          <CardContent sx={{ py: 1.5, '&:last-child': { pb: 1.5 } }}>
            <Stack
              direction={{ xs: 'column', md: 'row' }}
              justifyContent="space-between"
              alignItems={{ xs: 'flex-start', md: 'center' }}
              spacing={1.25}
            >
              <Stack direction="row" spacing={1} alignItems="center">
                {anyLoggingEnabled ? (
                  <CheckCircleOutlineIcon color="success" fontSize="small" />
                ) : (
                  <SettingsInputAntennaIcon color="warning" fontSize="small" />
                )}
                <Box>
                  <Typography variant="subtitle2" fontWeight={700}>
                    {anyLoggingEnabled ? 'OpenWRT DNS Query Logging Active' : 'Enable OpenWRT DNS Query Logging'}
                  </Typography>
                  <Typography variant="caption" color="text.secondary">
                    {anyLoggingEnabled
                      ? 'dnsmasq query logging is enabled — DNS queries forwarded via syslog are parsed into analytics automatically (7-day retention).'
                      : 'OpenWRT disables dnsmasq query logging by default. Enable logqueries on your DNS router so queries stream into wrtpulse via syslog.'}
                  </Typography>
                </Box>
              </Stack>

              <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
                {nodes.map((node) => (
                  <Stack key={node.node_id} direction="row" spacing={0.75} alignItems="center">
                    <Chip
                      size="small"
                      color={node.log_queries ? 'success' : 'default'}
                      variant={node.log_queries ? 'filled' : 'outlined'}
                      label={`${node.node_name}: ${node.log_queries ? 'Logging On' : 'Off'}`}
                    />
                    {canEdit && node.reachable && (
                      <Button
                        size="small"
                        variant={node.log_queries ? 'text' : 'contained'}
                        color={node.log_queries ? 'inherit' : 'primary'}
                        onClick={() => setToggleTarget({ node, enable: !node.log_queries })}
                      >
                        {node.log_queries ? 'Disable' : 'Enable'}
                      </Button>
                    )}
                  </Stack>
                ))}
              </Stack>
            </Stack>
          </CardContent>
        </Card>
      )}

      {/* Active Filter Chips */}
      {hasFilters && (
        <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap" useFlexGap>
          <Typography variant="caption" color="text.secondary" fontWeight={600}>
            Active Filters:
          </Typography>
          {domainFilter && (
            <Chip size="small" color="primary" label={`Domain: ${domainFilter}`} onDelete={() => setDomainFilter('')} />
          )}
          {clientFilter && (
            <Chip size="small" color="primary" label={`Client: ${clientFilter}`} onDelete={() => setClientFilter('')} />
          )}
          {actionFilter && (
            <Chip size="small" color="primary" label={`Action: ${actionFilter}`} onDelete={() => setActionFilter('')} />
          )}
          {qtypeFilter && (
            <Chip size="small" color="primary" label={`Type: ${qtypeFilter}`} onDelete={() => setQtypeFilter('')} />
          )}
          {search && (
            <Chip
              size="small"
              color="primary"
              label={`Search: ${search}`}
              onDelete={() => {
                setSearchInput('');
                setSearch('');
              }}
            />
          )}
          <Button
            size="small"
            onClick={() => {
              setSearchInput('');
              setSearch('');
              setDomainFilter('');
              setClientFilter('');
              setActionFilter('');
              setQtypeFilter('');
            }}
          >
            Clear All
          </Button>
        </Stack>
      )}

      {/* Summary KPI Cards */}
      <Box
        sx={{
          display: 'grid',
          gridTemplateColumns: { xs: 'repeat(2, 1fr)', sm: 'repeat(3, 1fr)', md: 'repeat(5, 1fr)' },
          gap: 2,
        }}
      >
        {[
          {
            label: 'Total Queries',
            value: (summary?.total_queries ?? 0).toLocaleString(),
            sub: `${(summary?.forwarded_count ?? 0).toLocaleString()} forwarded`,
          },
          {
            label: 'Unique Domains',
            value: (summary?.unique_domains ?? 0).toLocaleString(),
            sub: `across ${range}`,
          },
          {
            label: 'Active Clients',
            value: (summary?.unique_clients ?? 0).toLocaleString(),
            sub: 'devices querying DNS',
          },
          {
            label: 'Cache Hit Rate',
            value: `${(summary?.cache_hit_pct ?? 0).toFixed(1)}%`,
            sub: `${(summary?.cached_count ?? 0).toLocaleString()} cached replies`,
          },
          {
            label: 'Blocked / NXDOMAIN',
            value: `${(summary?.blocked_pct ?? 0).toFixed(1)}%`,
            sub: `${((summary?.blocked_count ?? 0) + (summary?.nxdomain_count ?? 0)).toLocaleString()} queries`,
          },
        ].map((kpi) => (
          <Card key={kpi.label} variant="outlined" sx={{ height: '100%' }}>
            <CardContent sx={{ py: 1.5, '&:last-child': { pb: 1.5 } }}>
              <Typography variant="caption" color="text.secondary" fontWeight={600}>
                {kpi.label}
              </Typography>
              <Typography variant="h5" fontWeight={700} sx={{ my: 0.25 }}>
                {kpi.value}
              </Typography>
              <Typography variant="caption" color="text.secondary">
                {kpi.sub}
              </Typography>
            </CardContent>
          </Card>
        ))}
      </Box>

      {/* DNS Traffic Over Time */}
      <Card variant="outlined">
        <CardContent>
          <Typography variant="subtitle1" fontWeight={700} gutterBottom>
            DNS Query Traffic Over Time ({range})
          </Typography>
          {chartData.timestamps.length === 0 ? (
            <Alert severity="info">
              No DNS queries recorded in this time window yet.
              {!anyLoggingEnabled && ' Enable OpenWRT DNS Query Logging above to start capturing live DNS traffic.'}
            </Alert>
          ) : (
            <TimeSeriesChart
              timestamps={chartData.timestamps}
              series={chartData.lines}
              height={220}
              formatY={(v) => `${Math.round(v)}`}
            />
          )}
        </CardContent>
      </Card>

      {/* Top Domains & Top Clients */}
      <Box
        sx={{
          display: 'grid',
          gridTemplateColumns: { xs: '1fr', lg: 'repeat(2, 1fr)' },
          gap: 2,
        }}
      >
        <Card variant="outlined" sx={{ height: '100%' }}>
            <CardContent>
              <Typography variant="subtitle1" fontWeight={700} gutterBottom>
                Top Queried Domains
              </Typography>
              {topDomains.length === 0 ? (
                <Typography variant="body2" color="text.secondary">
                  No domain data in this window.
                </Typography>
              ) : (
                <TableContainer>
                  <Table size="small" sx={{ minWidth: 420 }}>
                    <TableHead>
                      <TableRow>
                        <TableCell>Domain</TableCell>
                        <TableCell align="right">Clients</TableCell>
                        <TableCell align="right">Queries</TableCell>
                      </TableRow>
                    </TableHead>
                    <TableBody>
                      {topDomains.slice(0, 12).map((d) => {
                        const pct = topDomains[0]?.count ? (d.count / topDomains[0].count) * 100 : 0;
                        return (
                          <TableRow
                            key={d.domain}
                            hover
                            selected={domainFilter === d.domain}
                            sx={{ cursor: 'pointer' }}
                            onClick={() => setDomainFilter(domainFilter === d.domain ? '' : d.domain)}
                          >
                            <TableCell>
                              <Typography variant="body2" fontFamily="monospace" fontSize={12.5} noWrap sx={{ maxWidth: 280 }}>
                                {d.domain}
                              </Typography>
                              <LinearProgress
                                variant="determinate"
                                value={pct}
                                sx={{ height: 4, borderRadius: 2, mt: 0.4, bgcolor: 'action.hover' }}
                              />
                            </TableCell>
                            <TableCell align="right">{d.unique_clients}</TableCell>
                            <TableCell align="right" sx={{ fontFamily: 'monospace', fontWeight: 700 }}>
                              {d.count.toLocaleString()}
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

        <Card variant="outlined" sx={{ height: '100%' }}>
            <CardContent>
              <Typography variant="subtitle1" fontWeight={700} gutterBottom>
                Top Querying Client Devices
              </Typography>
              {topClients.length === 0 ? (
                <Typography variant="body2" color="text.secondary">
                  No client DNS data in this window.
                </Typography>
              ) : (
                <TableContainer>
                  <Table size="small" sx={{ minWidth: 420 }}>
                    <TableHead>
                      <TableRow>
                        <TableCell>Client Device</TableCell>
                        <TableCell align="right">Domains</TableCell>
                        <TableCell align="right">Queries</TableCell>
                        <TableCell align="right" sx={{ width: 40 }} />
                      </TableRow>
                    </TableHead>
                    <TableBody>
                      {topClients.slice(0, 12).map((c) => {
                        const pct = topClients[0]?.count ? (c.count / topClients[0].count) * 100 : 0;
                        return (
                          <TableRow
                            key={c.client_ip}
                            hover
                            selected={clientFilter === c.client_ip}
                            sx={{ cursor: 'pointer' }}
                            onClick={() => setClientFilter(clientFilter === c.client_ip ? '' : c.client_ip)}
                          >
                            <TableCell>
                              <Typography variant="body2" fontWeight={600}>
                                {c.device_name || c.client_ip}
                              </Typography>
                              {c.device_name && (
                                <Typography variant="caption" fontFamily="monospace" color="text.secondary">
                                  {c.client_ip}
                                </Typography>
                              )}
                              <LinearProgress
                                variant="determinate"
                                value={pct}
                                color="secondary"
                                sx={{ height: 4, borderRadius: 2, mt: 0.4, bgcolor: 'action.hover' }}
                              />
                            </TableCell>
                            <TableCell align="right">{c.unique_domains}</TableCell>
                            <TableCell align="right" sx={{ fontFamily: 'monospace', fontWeight: 700 }}>
                              {c.count.toLocaleString()}
                            </TableCell>
                            <TableCell align="right">
                              <Tooltip title="Inspect device">
                                <IconButton
                                  size="small"
                                  onClick={(e) => {
                                    e.stopPropagation();
                                    navigate(`/devices?q=${encodeURIComponent(c.client_ip)}`);
                                  }}
                                >
                                  <OpenInNewIcon fontSize="inherit" />
                                </IconButton>
                              </Tooltip>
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

        {/* Top Blocked / NXDOMAIN + Query Types & Upstreams */}
        <Card variant="outlined" sx={{ height: '100%' }}>
            <CardContent>
              <Typography variant="subtitle1" fontWeight={700} gutterBottom>
                Top Blocked &amp; NXDOMAIN Domains
              </Typography>
              {topBlocked.length === 0 ? (
                <Typography variant="body2" color="text.secondary">
                  No blocked or NXDOMAIN queries recorded in this window.
                </Typography>
              ) : (
                <TableContainer>
                  <Table size="small" sx={{ minWidth: 380 }}>
                    <TableHead>
                      <TableRow>
                        <TableCell>Domain</TableCell>
                        <TableCell align="right">Clients</TableCell>
                        <TableCell align="right">Count</TableCell>
                      </TableRow>
                    </TableHead>
                    <TableBody>
                      {topBlocked.slice(0, 10).map((d) => (
                        <TableRow
                          key={d.domain}
                          hover
                          sx={{ cursor: 'pointer' }}
                          onClick={() => setDomainFilter(domainFilter === d.domain ? '' : d.domain)}
                        >
                          <TableCell sx={{ fontFamily: 'monospace', fontSize: 12.5 }}>{d.domain}</TableCell>
                          <TableCell align="right">{d.unique_clients}</TableCell>
                          <TableCell align="right" sx={{ fontFamily: 'monospace', fontWeight: 700, color: 'error.main' }}>
                            {d.count.toLocaleString()}
                          </TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                </TableContainer>
              )}
            </CardContent>
          </Card>

        <Card variant="outlined" sx={{ height: '100%' }}>
            <CardContent>
              <Typography variant="subtitle1" fontWeight={700} gutterBottom>
                Query Types &amp; Resolution Paths
              </Typography>
              <Stack spacing={2}>
                <Box>
                  <Typography variant="caption" color="text.secondary" fontWeight={600} display="block" sx={{ mb: 0.75 }}>
                    Query Types (click to filter)
                  </Typography>
                  <Stack direction="row" spacing={0.75} flexWrap="wrap" useFlexGap>
                    {queryTypes.length === 0 ? (
                      <Typography variant="body2" color="text.secondary">
                        —
                      </Typography>
                    ) : (
                      queryTypes.map((qt) => (
                        <Chip
                          key={qt.key}
                          size="small"
                          color={qtypeFilter === qt.key ? 'primary' : 'default'}
                          variant={qtypeFilter === qt.key ? 'filled' : 'outlined'}
                          label={`${qt.key}: ${qt.count.toLocaleString()}`}
                          onClick={() => setQtypeFilter(qtypeFilter === qt.key ? '' : qt.key)}
                        />
                      ))
                    )}
                  </Stack>
                </Box>

                <Box>
                  <Typography variant="caption" color="text.secondary" fontWeight={600} display="block" sx={{ mb: 0.75 }}>
                    Upstream Resolvers &amp; Cache
                  </Typography>
                  <Stack direction="row" spacing={0.75} flexWrap="wrap" useFlexGap>
                    {upstreams.length === 0 ? (
                      <Typography variant="body2" color="text.secondary">
                        —
                      </Typography>
                    ) : (
                      upstreams.map((up) => (
                        <Chip
                          key={up.key}
                          size="small"
                          variant="outlined"
                          label={`${up.key}: ${up.count.toLocaleString()}`}
                          sx={{ fontFamily: 'monospace', fontSize: 11.5 }}
                        />
                      ))
                    )}
                  </Stack>
                </Box>
              </Stack>
            </CardContent>
          </Card>
      </Box>

      {/* Live / Searchable Recent DNS Queries Table */}
      <Card variant="outlined">
        <CardContent>
          <Stack
            direction={{ xs: 'column', md: 'row' }}
            justifyContent="space-between"
            alignItems={{ xs: 'stretch', md: 'center' }}
            spacing={1.25}
            sx={{ mb: 1.5 }}
          >
            <Typography variant="subtitle1" fontWeight={700}>
              Recent DNS Queries ({recentQueries.length})
            </Typography>
            <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1}>
              <TextField
                size="small"
                placeholder="Search domain, client IP, device, answer…"
                value={searchInput}
                onChange={(e) => setSearchInput(e.target.value)}
                sx={{ minWidth: 260 }}
                InputProps={{
                  startAdornment: (
                    <InputAdornment position="start">
                      <SearchIcon fontSize="small" />
                    </InputAdornment>
                  ),
                  endAdornment: searchInput ? (
                    <InputAdornment position="end">
                      <IconButton
                        size="small"
                        onClick={() => {
                          setSearchInput('');
                          setSearch('');
                        }}
                      >
                        <ClearIcon fontSize="small" />
                      </IconButton>
                    </InputAdornment>
                  ) : null,
                }}
              />
              <FormControl size="small" sx={{ minWidth: 130 }}>
                <InputLabel id="dns-action-filter">Action</InputLabel>
                <Select
                  labelId="dns-action-filter"
                  label="Action"
                  value={actionFilter}
                  onChange={(e) => setActionFilter(e.target.value)}
                >
                  <MenuItem value="">All</MenuItem>
                  <MenuItem value="forwarded">Forwarded</MenuItem>
                  <MenuItem value="cached">Cached</MenuItem>
                  <MenuItem value="blocked">Blocked</MenuItem>
                  <MenuItem value="nxdomain">NXDOMAIN</MenuItem>
                  <MenuItem value="local">Local</MenuItem>
                </Select>
              </FormControl>
            </Stack>
          </Stack>

          {recentQueries.length === 0 ? (
            <Alert severity="info">No DNS queries match the current filters.</Alert>
          ) : (
            <TableContainer>
              <Table size="small" sx={{ minWidth: 780 }}>
                <TableHead>
                  <TableRow>
                    <TableCell>Time</TableCell>
                    <TableCell>Client</TableCell>
                    <TableCell>Domain</TableCell>
                    <TableCell>Type</TableCell>
                    <TableCell>Action</TableCell>
                    <TableCell>Upstream / Answer</TableCell>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {recentQueries.map((q) => (
                    <TableRow key={q.id} hover>
                      <TableCell sx={{ whiteSpace: 'nowrap' }}>
                        <Typography variant="caption" color="text.secondary">
                          {new Date(q.queried_at).toLocaleTimeString()}
                        </Typography>
                      </TableCell>
                      <TableCell sx={{ whiteSpace: 'nowrap' }}>
                        <Typography
                          variant="body2"
                          fontWeight={600}
                          sx={{ cursor: 'pointer', '&:hover': { textDecoration: 'underline' } }}
                          onClick={() => setClientFilter(q.client_ip)}
                        >
                          {q.device_name || q.client_ip}
                        </Typography>
                        {q.device_name && (
                          <Typography variant="caption" fontFamily="monospace" color="text.secondary" display="block">
                            {q.client_ip}
                          </Typography>
                        )}
                      </TableCell>
                      <TableCell>
                        <Typography
                          variant="body2"
                          fontFamily="monospace"
                          fontSize={12.5}
                          sx={{ cursor: 'pointer', '&:hover': { textDecoration: 'underline' } }}
                          onClick={() => setDomainFilter(q.domain)}
                        >
                          {q.domain}
                        </Typography>
                      </TableCell>
                      <TableCell>
                        <Chip size="small" variant="outlined" label={q.query_type} sx={{ height: 20, fontSize: 10.5 }} />
                      </TableCell>
                      <TableCell>{actionChip(q.action)}</TableCell>
                      <TableCell sx={{ fontFamily: 'monospace', fontSize: 12 }}>
                        {[q.upstream, q.answer].filter(Boolean).join(' → ') || '—'}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </TableContainer>
          )}
        </CardContent>
      </Card>

      {/* Confirm Enable/Disable OpenWRT dnsmasq Query Logging */}
      <Dialog open={Boolean(toggleTarget)} onClose={() => !toggling && setToggleTarget(null)} maxWidth="sm" fullWidth>
        <DialogTitle>
          {toggleTarget?.enable ? 'Enable' : 'Disable'} DNS Query Logging on {toggleTarget?.node.node_name}
        </DialogTitle>
        <DialogContent>
          {toggleTarget && (
            <Stack spacing={1.5} sx={{ mt: 0.5 }}>
              <Typography variant="body2">
                {toggleTarget.enable
                  ? 'This will enable dnsmasq query logging on your OpenWRT router over SSH and reload dnsmasq so DNS queries stream into wrtpulse via syslog:'
                  : 'This will disable dnsmasq query logging on your OpenWRT router over SSH and reload dnsmasq:'}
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
                {`uci set dhcp.@dnsmasq[0].logqueries='${toggleTarget.enable ? '1' : '0'}'\nuci commit dhcp\n/etc/init.d/dnsmasq reload`}
              </Box>
              <Typography variant="caption" color="text.secondary">
                Reloading dnsmasq takes less than a second and does not drop active network connections.
              </Typography>
            </Stack>
          )}
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setToggleTarget(null)} disabled={toggling}>
            Cancel
          </Button>
          <Button
            variant="contained"
            disabled={toggling}
            startIcon={toggling ? <CircularProgress size={14} color="inherit" /> : undefined}
            onClick={() => void handleConfirmToggleLogging()}
          >
            {toggling ? 'Applying…' : toggleTarget?.enable ? 'Enable Query Logging' : 'Disable Query Logging'}
          </Button>
        </DialogActions>
      </Dialog>
    </Stack>
  );
}
