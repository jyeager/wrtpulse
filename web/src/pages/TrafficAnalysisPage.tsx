import React, { useCallback, useEffect, useMemo, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import {
  Alert,
  Box,
  Button,
  Card,
  CardContent,
  Chip,
  CircularProgress,
  Collapse,
  IconButton,
  InputAdornment,
  LinearProgress,
  Stack,
  Tab,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Tabs,
  TextField,
  ToggleButton,
  ToggleButtonGroup,
  Tooltip,
  Typography,
  useTheme,
} from '@mui/material';
import SearchIcon from '@mui/icons-material/Search';
import ClearIcon from '@mui/icons-material/Clear';
import FilterAltOutlinedIcon from '@mui/icons-material/FilterAltOutlined';
import KeyboardArrowDownIcon from '@mui/icons-material/KeyboardArrowDown';
import KeyboardArrowRightIcon from '@mui/icons-material/KeyboardArrowRight';
import OpenInNewIcon from '@mui/icons-material/OpenInNew';
import RefreshIcon from '@mui/icons-material/Refresh';
import ZoomOutIcon from '@mui/icons-material/ZoomOut';
import CenterFocusStrongIcon from '@mui/icons-material/CenterFocusStrong';

import { api, TrafficAnalysisResult, TrafficBreakdownItem } from '../api/client';
import { TimeSeriesChart } from '../components/TimeSeriesChart';
import { buildVLANColorMap } from '../components/vlanColors';

type DimensionID = 'device' | 'destination' | 'asn' | 'vlan' | 'app' | 'country' | 'network';

const DIMENSIONS: { id: DimensionID; label: string; param: string }[] = [
  { id: 'device', label: 'Devices', param: 'device_id' },
  { id: 'destination', label: 'Destinations', param: 'dst_ip' },
  { id: 'asn', label: 'Organizations (ASN)', param: 'asn_org' },
  { id: 'vlan', label: 'VLANs', param: 'vlan_id' },
  { id: 'app', label: 'Apps & Ports', param: 'app_label' },
  { id: 'country', label: 'Countries', param: 'country_code' },
  { id: 'network', label: 'Wi-Fi / Wired', param: 'ssid' },
];

interface ActiveFilter {
  dim: DimensionID;
  param: string;
  value: string;
  label: string;
}

function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 B';
  if (bytes >= 1_073_741_824) return `${(bytes / 1_073_741_824).toFixed(2)} GB`;
  if (bytes >= 1_048_576) return `${(bytes / 1_048_576).toFixed(1)} MB`;
  if (bytes >= 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${Math.round(bytes)} B`;
}

function formatBps(bps: number): string {
  if (!Number.isFinite(bps) || bps <= 0) return '0 bps';
  if (bps >= 1_000_000_000) return `${(bps / 1_000_000_000).toFixed(2)} Gbps`;
  if (bps >= 1_000_000) return `${(bps / 1_000_000).toFixed(2)} Mbps`;
  if (bps >= 1_000) return `${(bps / 1_000).toFixed(1)} Kbps`;
  return `${Math.round(bps)} bps`;
}

export function TrafficAnalysisPage() {
  const theme = useTheme();
  const navigate = useNavigate();

  const [range, setRange] = useState<'1h' | '6h' | '12h' | '24h' | '7d' | '30d'>('12h');
  const [customWindow, setCustomWindow] = useState<{ start: number; end: number } | null>(null);
  const [groupBy, setGroupBy] = useState<DimensionID>('device');
  const [direction, setDirection] = useState<'total' | 'inbound' | 'outbound'>('total');
  const [search, setSearch] = useState('');
  const [filters, setFilters] = useState<ActiveFilter[]>([]);
  const [vlanIDs, setVlanIDs] = useState<number[]>([]);

  const [data, setData] = useState<TrafficAnalysisResult | null>(null);
  const [loading, setLoading] = useState(true);
  const [lastUpdated, setLastUpdated] = useState<Date | null>(null);
  const [error, setError] = useState<string | null>(null);

  // Inline nested drill-down state
  const [expandedKey, setExpandedKey] = useState<string | null>(null);
  const [subDim, setSubDim] = useState<DimensionID>('asn');
  const [subData, setSubData] = useState<TrafficBreakdownItem[]>([]);
  const [subLoading, setSubLoading] = useState(false);

  useEffect(() => {
    void api
      .getEnvironment()
      .then((env) => {
        const ids = Array.from(new Set((env.vlans ?? []).map((v) => v.vlan_id).filter((v) => v > 0))).sort((a, b) => a - b);
        setVlanIDs(ids);
      })
      .catch(() => {});
  }, []);

  const vlanColorMap = useMemo(() => buildVLANColorMap(vlanIDs, theme.palette.mode), [vlanIDs, theme.palette.mode]);

  const buildQueryParams = useCallback(
    (targetGroup: DimensionID, extraFilter?: ActiveFilter, limit = 30) => {
      const params = new URLSearchParams();
      params.set('group_by', targetGroup);
      params.set('direction', direction);
      params.set('limit', String(limit));
      if (customWindow) {
        params.set('start', new Date(customWindow.start).toISOString());
        params.set('end', new Date(customWindow.end).toISOString());
      } else {
        params.set('range', range);
      }
      if (search.trim()) {
        params.set('q', search.trim());
      }
      const allFilters = extraFilter ? [...filters.filter((f) => f.dim !== extraFilter.dim), extraFilter] : filters;
      for (const f of allFilters) {
        params.set(f.param, f.value);
      }
      return params;
    },
    [direction, customWindow, range, search, filters],
  );

  const loadAnalysis = useCallback(async (silent = false) => {
    if (!silent) setLoading(true);
    setError(null);
    try {
      const res = await api.getTrafficAnalysis(buildQueryParams(groupBy, undefined, 40));
      setData(res);
      setLastUpdated(new Date());
    } catch (err) {
      if (!silent) {
        setError(err instanceof Error ? err.message : 'Failed to load traffic analysis');
      }
    } finally {
      if (!silent) setLoading(false);
    }
  }, [buildQueryParams, groupBy]);

  useEffect(() => {
    void loadAnalysis(false);
  }, [loadAnalysis]);

  // Auto-refresh every 15s while viewing a live rolling range (pauses when inspecting a fixed brushed window).
  useEffect(() => {
    if (customWindow) return;
    const timer = window.setInterval(() => {
      void loadAnalysis(true);
    }, 15_000);
    return () => window.clearInterval(timer);
  }, [customWindow, loadAnalysis]);

  // Reset expanded drill-down when primary dimension or filters change.
  useEffect(() => {
    setExpandedKey(null);
    setSubData([]);
    // Pick a sensible default secondary dimension different from groupBy.
    if (groupBy === 'device') setSubDim('asn');
    else if (groupBy === 'vlan' || groupBy === 'network') setSubDim('device');
    else if (groupBy === 'asn' || groupBy === 'country' || groupBy === 'app') setSubDim('device');
    else setSubDim('device');
  }, [groupBy, filters, customWindow, range, direction]);

  const makeFilterFromRow = (dim: DimensionID, row: TrafficBreakdownItem): ActiveFilter => {
    const dimDef = DIMENSIONS.find((d) => d.id === dim)!;
    const val = dim === 'vlan' ? String(row.vlan_id || row.key) : row.key;
    return {
      dim,
      param: dimDef.param,
      value: val,
      label: `${dimDef.label}: ${row.label}`,
    };
  };

  const addFilter = (dim: DimensionID, row: TrafficBreakdownItem) => {
    const f = makeFilterFromRow(dim, row);
    setFilters((prev) => [...prev.filter((x) => x.dim !== dim), f]);
  };

  const removeFilter = (dim: DimensionID) => {
    setFilters((prev) => prev.filter((x) => x.dim !== dim));
  };

  const loadDrillDown = useCallback(
    async (row: TrafficBreakdownItem, targetSubDim: DimensionID) => {
      setSubLoading(true);
      try {
        const parentFilter = makeFilterFromRow(groupBy, row);
        const res = await api.getTrafficAnalysis(buildQueryParams(targetSubDim, parentFilter, 12));
        setSubData(res.breakdown);
      } catch {
        setSubData([]);
      } finally {
        setSubLoading(false);
      }
    },
    [buildQueryParams, groupBy],
  );

  const handleToggleExpand = (row: TrafficBreakdownItem) => {
    if (expandedKey === row.key) {
      setExpandedKey(null);
      setSubData([]);
      return;
    }
    setExpandedKey(row.key);
    void loadDrillDown(row, subDim);
  };

  const handleSubDimChange = (row: TrafficBreakdownItem, nextDim: DimensionID) => {
    setSubDim(nextDim);
    void loadDrillDown(row, nextDim);
  };

  const domainStartMs = data ? Date.parse(data.start) : undefined;
  const domainEndMs = data ? Date.parse(data.end) : undefined;

  const handleZoomOutWindow = () => {
    if (!customWindow) return;
    const span = customWindow.end - customWindow.start;
    const center = (customWindow.start + customWindow.end) / 2;
    const nextSpan = span * 2;
    const now = Date.now();
    const newEnd = Math.min(now, center + nextSpan / 2);
    const newStart = newEnd - nextSpan;
    setCustomWindow({ start: newStart, end: newEnd });
  };

  const breakdownRows = data?.breakdown ?? [];
  const maxMetric = Math.max(
    1,
    ...breakdownRows.map((r) => (direction === 'inbound' ? r.rx_bytes : direction === 'outbound' ? r.tx_bytes : r.total_bytes)),
  );

  return (
    <Stack spacing={2.5}>
      {/* Header */}
      <Stack
        direction={{ xs: 'column', md: 'row' }}
        justifyContent="space-between"
        alignItems={{ xs: 'stretch', md: 'center' }}
        spacing={1.5}
      >
        <Box>
          <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap" useFlexGap>
            <Typography variant="h5" fontWeight={700}>
              Traffic Analysis Explorer
            </Typography>
            {lastUpdated && !customWindow && (
              <Chip
                size="small"
                color="success"
                variant="outlined"
                label={`Live · ${lastUpdated.toLocaleTimeString()}`}
              />
            )}
          </Stack>
          <Typography variant="body2" color="text.secondary">
            Brush any time window to inspect traffic by Device, Destination, Organization (ASN), VLAN, App/Port, Country, or Wi-Fi/Wired.
          </Typography>
        </Box>
        <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap" useFlexGap>
          <ToggleButtonGroup
            size="small"
            exclusive
            value={customWindow ? null : range}
            onChange={(_, v: '1h' | '6h' | '12h' | '24h' | '7d' | '30d' | null) => {
              if (!v) return;
              setRange(v);
              setCustomWindow(null);
            }}
          >
            {(['1h', '6h', '12h', '24h', '7d', '30d'] as const).map((r) => (
              <ToggleButton key={r} value={r}>
                {r}
              </ToggleButton>
            ))}
          </ToggleButtonGroup>
          <ToggleButtonGroup
            size="small"
            exclusive
            value={direction}
            onChange={(_, v: 'total' | 'inbound' | 'outbound' | null) => {
              if (v) setDirection(v);
            }}
          >
            <ToggleButton value="total">Total</ToggleButton>
            <ToggleButton value="inbound">Inbound</ToggleButton>
            <ToggleButton value="outbound">Outbound</ToggleButton>
          </ToggleButtonGroup>
          <IconButton size="small" onClick={() => void loadAnalysis()} aria-label="Refresh traffic analysis">
            <RefreshIcon fontSize="small" />
          </IconButton>
        </Stack>
      </Stack>

      {error && (
        <Alert severity="error" onClose={() => setError(null)}>
          {error}
        </Alert>
      )}

      {/* Interactive Brush-to-Zoom Timeline */}
      <Card variant="outlined">
        <CardContent>
          <Stack
            direction={{ xs: 'column', sm: 'row' }}
            justifyContent="space-between"
            alignItems={{ xs: 'flex-start', sm: 'center' }}
            spacing={1}
            sx={{ mb: 1.25 }}
          >
            <Stack direction="row" spacing={1.25} alignItems="center" flexWrap="wrap" useFlexGap>
              <Typography variant="subtitle1" fontWeight={700}>
                Traffic Timeline
              </Typography>
              {data && (
                <>
                  <Chip size="small" color="primary" variant="outlined" label={`↓ ${formatBytes(data.total_rx_bytes)}`} />
                  <Chip size="small" color="success" variant="outlined" label={`↑ ${formatBytes(data.total_tx_bytes)}`} />
                  <Chip size="small" variant="outlined" label={`Total ${formatBytes(data.total_bytes)}`} />
                </>
              )}
              {customWindow && (
                <Chip
                  size="small"
                  color="secondary"
                  label={`Window: ${new Date(customWindow.start).toLocaleTimeString()} – ${new Date(customWindow.end).toLocaleTimeString()}`}
                  onDelete={() => setCustomWindow(null)}
                />
              )}
            </Stack>
            <Stack direction="row" spacing={0.5} alignItems="center">
              <Tooltip title="Zoom out time window">
                <span>
                  <IconButton size="small" disabled={!customWindow} onClick={handleZoomOutWindow}>
                    <ZoomOutIcon fontSize="small" />
                  </IconButton>
                </span>
              </Tooltip>
              <Tooltip title={`Reset to full ${range}`}>
                <span>
                  <IconButton size="small" disabled={!customWindow} onClick={() => setCustomWindow(null)}>
                    <CenterFocusStrongIcon fontSize="small" />
                  </IconButton>
                </span>
              </Tooltip>
            </Stack>
          </Stack>

          <TimeSeriesChart
            timestamps={(data?.timeline ?? []).map((p) => p.ts)}
            series={[
              {
                key: 'rx',
                label: 'Inbound (RX)',
                color: theme.palette.primary.main,
                values: (data?.timeline ?? []).map((p) => p.rx_bps),
              },
              {
                key: 'tx',
                label: 'Outbound (TX)',
                color: theme.palette.success.main,
                values: (data?.timeline ?? []).map((p) => p.tx_bps),
              },
            ]}
            height={175}
            minMaxY={10_000}
            formatY={formatBps}
            domainStartMs={domainStartMs}
            domainEndMs={domainEndMs}
            onBrushZoom={(s, e) => setCustomWindow({ start: s, end: e })}
            minBrushSpanMs={5 * 60_000}
            emptyMessage="Collecting 5-minute gateway flow rollups (first data appears within ~2 minutes)…"
          />
          <Typography variant="caption" color="text.secondary" display="block" sx={{ mt: 0.5, textAlign: 'right' }}>
            Click &amp; drag across any time slice on the chart to focus all breakdowns below onto that exact window
          </Typography>
        </CardContent>
      </Card>

      {/* Active Cross-Filters & Search */}
      <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1.25} alignItems={{ xs: 'stretch', sm: 'center' }} justifyContent="space-between">
        <Stack direction="row" spacing={0.75} alignItems="center" flexWrap="wrap" useFlexGap>
          <FilterAltOutlinedIcon fontSize="small" color="action" />
          {filters.length === 0 ? (
            <Typography variant="body2" color="text.secondary">
              No active filters — click <strong>Filter</strong> on any row below to cross-filter across dimensions.
            </Typography>
          ) : (
            <>
              {filters.map((f) => (
                <Chip
                  key={f.dim}
                  size="small"
                  color="primary"
                  label={f.label}
                  onDelete={() => removeFilter(f.dim)}
                />
              ))}
              <Button size="small" onClick={() => setFilters([])}>
                Clear Filters
              </Button>
            </>
          )}
        </Stack>
        <TextField
          size="small"
          placeholder="Search IP, org, app, SSID, device…"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
          sx={{ minWidth: { xs: '100%', sm: 260 } }}
          slotProps={{
            input: {
              startAdornment: (
                <InputAdornment position="start">
                  <SearchIcon fontSize="small" />
                </InputAdornment>
              ),
              endAdornment: search ? (
                <InputAdornment position="end">
                  <IconButton size="small" onClick={() => setSearch('')}>
                    <ClearIcon fontSize="small" />
                  </IconButton>
                </InputAdornment>
              ) : undefined,
            },
          }}
        />
      </Stack>

      {/* Primary Breakdown Tabs + Nested Drill-Down Table */}
      <Card variant="outlined">
        <Box sx={{ borderBottom: 1, borderColor: 'divider' }}>
          <Tabs
            value={groupBy}
            onChange={(_, v: DimensionID) => setGroupBy(v)}
            variant="scrollable"
            scrollButtons="auto"
          >
            {DIMENSIONS.map((d) => (
              <Tab key={d.id} value={d.id} label={d.label} />
            ))}
          </Tabs>
        </Box>

        <CardContent sx={{ p: 0, '&:last-child': { pb: 0 } }}>
          {loading ? (
            <Box sx={{ display: 'flex', justifyContent: 'center', py: 6 }}>
              <CircularProgress size={28} />
            </Box>
          ) : breakdownRows.length === 0 ? (
            <Box sx={{ py: 5, px: 3, textAlign: 'center' }}>
              <Typography variant="body2" color="text.secondary">
                No flow data recorded for this time window and filter combination yet.
                Gateway flows are rolled up every 60 seconds into 5-minute buckets.
              </Typography>
            </Box>
          ) : (
            <TableContainer>
              <Table size="small" sx={{ minWidth: 680 }}>
                <TableHead>
                  <TableRow>
                    <TableCell sx={{ width: 40 }} />
                    <TableCell>{DIMENSIONS.find((d) => d.id === groupBy)?.label}</TableCell>
                    <TableCell align="right">Inbound (RX)</TableCell>
                    <TableCell align="right">Outbound (TX)</TableCell>
                    <TableCell align="right">Total</TableCell>
                    <TableCell align="right">Share</TableCell>
                    <TableCell align="right">Actions</TableCell>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {breakdownRows.map((row) => {
                    const isExpanded = expandedKey === row.key;
                    const metricBytes =
                      direction === 'inbound' ? row.rx_bytes : direction === 'outbound' ? row.tx_bytes : row.total_bytes;
                    const barPct = Math.min(100, Math.round((metricBytes / maxMetric) * 100));
                    const vColor = row.vlan_id && row.vlan_id > 0 ? vlanColorMap.get(row.vlan_id) : undefined;
                    const barColor = direction === 'outbound' ? 'success' : 'primary';

                    return (
                      <React.Fragment key={row.key}>
                        <TableRow hover>
                          <TableCell sx={{ pr: 0 }}>
                            <Tooltip title="Drill down into nested breakdown">
                              <IconButton size="small" onClick={() => handleToggleExpand(row)}>
                                {isExpanded ? <KeyboardArrowDownIcon fontSize="small" /> : <KeyboardArrowRightIcon fontSize="small" />}
                              </IconButton>
                            </Tooltip>
                          </TableCell>
                          <TableCell sx={{ width: '42%' }}>
                            <Stack spacing={0.4}>
                              <Stack direction="row" spacing={0.75} alignItems="center" flexWrap="wrap" useFlexGap>
                                <Typography variant="body2" fontWeight={600}>
                                  {row.label}
                                </Typography>
                                {row.vlan_id && row.vlan_id > 0 ? (
                                  <Chip
                                    size="small"
                                    variant="outlined"
                                    label={`V${row.vlan_id}`}
                                    sx={{
                                      height: 18,
                                      fontSize: 10,
                                      ...(vColor ? { borderColor: vColor, color: vColor } : {}),
                                    }}
                                  />
                                ) : null}
                                {row.country_code && (
                                  <Chip size="small" variant="outlined" label={row.country_code} sx={{ height: 18, fontSize: 10 }} />
                                )}
                                {row.sublabel && (
                                  <Typography variant="caption" color="text.secondary" noWrap>
                                    {row.sublabel}
                                  </Typography>
                                )}
                              </Stack>
                              <LinearProgress
                                variant="determinate"
                                value={barPct}
                                color={barColor}
                                sx={{ height: 4, borderRadius: 2 }}
                              />
                            </Stack>
                          </TableCell>
                          <TableCell align="right" sx={{ whiteSpace: 'nowrap', color: 'primary.main' }}>
                            {formatBytes(row.rx_bytes)}
                          </TableCell>
                          <TableCell align="right" sx={{ whiteSpace: 'nowrap', color: 'success.main' }}>
                            {formatBytes(row.tx_bytes)}
                          </TableCell>
                          <TableCell align="right" sx={{ whiteSpace: 'nowrap', fontWeight: 700 }}>
                            {formatBytes(row.total_bytes)}
                          </TableCell>
                          <TableCell align="right" sx={{ whiteSpace: 'nowrap', color: 'text.secondary' }}>
                            {row.share_pct.toFixed(1)}%
                          </TableCell>
                          <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>
                            <Stack direction="row" spacing={0.5} justifyContent="flex-end">
                              <Tooltip title="Add as cross-filter">
                                <Button size="small" variant="outlined" onClick={() => addFilter(groupBy, row)} sx={{ minWidth: 0, px: 1 }}>
                                  Filter
                                </Button>
                              </Tooltip>
                              {groupBy === 'device' && row.device_id && row.device_id.startsWith('dev_') && (
                                <Tooltip title="Open Device Detail">
                                  <IconButton
                                    size="small"
                                    onClick={() => navigate(`/devices?device=${encodeURIComponent(row.device_id!)}`)}
                                  >
                                    <OpenInNewIcon fontSize="small" />
                                  </IconButton>
                                </Tooltip>
                              )}
                            </Stack>
                          </TableCell>
                        </TableRow>

                        {/* Inline Nested Breakdown Row */}
                        <TableRow>
                          <TableCell colSpan={7} sx={{ py: 0, borderBottom: isExpanded ? undefined : 'none' }}>
                            <Collapse in={isExpanded} timeout="auto" unmountOnExit>
                              <Box sx={{ py: 1.5, px: 2, my: 0.75, borderRadius: 2, bgcolor: 'action.hover' }}>
                                <Stack
                                  direction={{ xs: 'column', sm: 'row' }}
                                  justifyContent="space-between"
                                  alignItems={{ xs: 'flex-start', sm: 'center' }}
                                  spacing={1}
                                  sx={{ mb: 1 }}
                                >
                                  <Typography variant="caption" fontWeight={700}>
                                    Breakdown inside &ldquo;{row.label}&rdquo; by:
                                  </Typography>
                                  <ToggleButtonGroup
                                    size="small"
                                    exclusive
                                    value={subDim}
                                    onChange={(_, v: DimensionID | null) => {
                                      if (v) handleSubDimChange(row, v);
                                    }}
                                  >
                                    {DIMENSIONS.filter((d) => d.id !== groupBy).map((d) => (
                                      <ToggleButton key={d.id} value={d.id} sx={{ px: 1, py: 0.2, fontSize: 11 }}>
                                        {d.label}
                                      </ToggleButton>
                                    ))}
                                  </ToggleButtonGroup>
                                </Stack>

                                {subLoading ? (
                                  <Box sx={{ display: 'flex', justifyContent: 'center', py: 2 }}>
                                    <CircularProgress size={20} />
                                  </Box>
                                ) : subData.length === 0 ? (
                                  <Typography variant="caption" color="text.secondary">
                                    No nested records found.
                                  </Typography>
                                ) : (
                                  <TableContainer>
                                    <Table size="small" sx={{ minWidth: 520 }}>
                                    <TableHead>
                                      <TableRow>
                                        <TableCell>{DIMENSIONS.find((d) => d.id === subDim)?.label}</TableCell>
                                        <TableCell align="right">Inbound</TableCell>
                                        <TableCell align="right">Outbound</TableCell>
                                        <TableCell align="right">Total</TableCell>
                                        <TableCell align="right">Share</TableCell>
                                        <TableCell align="right" />
                                      </TableRow>
                                    </TableHead>
                                    <TableBody>
                                      {subData.map((sub) => (
                                        <TableRow key={sub.key} hover>
                                          <TableCell>
                                            <Typography variant="body2" fontWeight={500}>
                                              {sub.label}
                                            </Typography>
                                            {sub.sublabel && (
                                              <Typography variant="caption" color="text.secondary" display="block">
                                                {sub.sublabel}
                                              </Typography>
                                            )}
                                          </TableCell>
                                          <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>{formatBytes(sub.rx_bytes)}</TableCell>
                                          <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>{formatBytes(sub.tx_bytes)}</TableCell>
                                          <TableCell align="right" sx={{ whiteSpace: 'nowrap', fontWeight: 600 }}>{formatBytes(sub.total_bytes)}</TableCell>
                                          <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>{sub.share_pct.toFixed(1)}%</TableCell>
                                          <TableCell align="right">
                                            <Button
                                              size="small"
                                              onClick={() => {
                                                addFilter(groupBy, row);
                                                addFilter(subDim, sub);
                                              }}
                                            >
                                              Filter
                                            </Button>
                                          </TableCell>
                                        </TableRow>
                                      ))}
                                    </TableBody>
                                  </Table>
                                  </TableContainer>
                                )}
                              </Box>
                            </Collapse>
                          </TableCell>
                        </TableRow>
                      </React.Fragment>
                    );
                  })}
                </TableBody>
              </Table>
            </TableContainer>
          )}
        </CardContent>
      </Card>
    </Stack>
  );
}
