import { Fragment, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import {
  Alert,
  Box,
  Button,
  Card,
  CardContent,
  Chip,
  Collapse,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormControl,
  IconButton,
  InputLabel,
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
} from '@mui/material';
import ArticleOutlinedIcon from '@mui/icons-material/ArticleOutlined';
import WarningAmberOutlinedIcon from '@mui/icons-material/WarningAmberOutlined';
import NotificationsActiveOutlinedIcon from '@mui/icons-material/NotificationsActiveOutlined';
import PlayArrowOutlinedIcon from '@mui/icons-material/PlayArrowOutlined';
import PauseOutlinedIcon from '@mui/icons-material/PauseOutlined';
import RefreshIcon from '@mui/icons-material/Refresh';
import SettingsOutlinedIcon from '@mui/icons-material/SettingsOutlined';
import ExpandMoreIcon from '@mui/icons-material/ExpandMore';
import ExpandLessIcon from '@mui/icons-material/ExpandLess';
import ChevronLeftIcon from '@mui/icons-material/ChevronLeft';
import ChevronRightIcon from '@mui/icons-material/ChevronRight';
import FirstPageIcon from '@mui/icons-material/FirstPage';
import ClearIcon from '@mui/icons-material/Clear';

import {
  AlertChannel,
  api,
  ApiError,
  OpenWRTNode,
  RulePreviewResult,
  SyslogEntry,
  SyslogSummary,
} from '../api/client';
import { useAuth } from '../context/AuthContext';

const SEVERITY_LABELS: Record<number, { label: string; color: 'error' | 'warning' | 'info' | 'default' }> = {
  0: { label: 'EMERG', color: 'error' },
  1: { label: 'ALERT', color: 'error' },
  2: { label: 'CRIT', color: 'error' },
  3: { label: 'ERROR', color: 'error' },
  4: { label: 'WARN', color: 'warning' },
  5: { label: 'NOTICE', color: 'info' },
  6: { label: 'INFO', color: 'default' },
  7: { label: 'DEBUG', color: 'default' },
};

export function LogsPage() {
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const { auth } = useAuth();
  const canEdit = auth?.can_edit ?? false;

  const [nodes, setNodes] = useState<OpenWRTNode[]>([]);
  const [summary, setSummary] = useState<SyslogSummary | null>(null);
  const [entries, setEntries] = useState<SyslogEntry[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  // Filters synced with URL query params (so Per-Node links & Overview click-throughs work seamlessly)
  const [q, setQ] = useState(searchParams.get('q') ?? '');
  const [regex, setRegex] = useState(searchParams.get('regex') ?? '');
  const [exclude, setExclude] = useState(searchParams.get('exclude') ?? '');
  const [nodeFilter, setNodeFilter] = useState(searchParams.get('node_id') ?? '');
  const [appFilter, setAppFilter] = useState(searchParams.get('app_name') ?? '');
  const [sevMode, setSevMode] = useState<'all' | 'warn_err' | 'err_only'>(
    searchParams.get('severity_max') === '3'
      ? 'err_only'
      : searchParams.get('severity_max') === '4'
        ? 'warn_err'
        : 'all',
  );
  const [range, setRange] = useState(searchParams.get('range') ?? '24h');
  const [liveTail, setLiveTail] = useState(true);
  const [compact, setCompact] = useState(true);
  const [hideSelfSSH, setHideSelfSSH] = useState(true);
  const [expandedId, setExpandedId] = useState<number | null>(null);
  const [pageSize, setPageSize] = useState(50);
  const [page, setPage] = useState(0);
  const [pageCursors, setPageCursors] = useState<(number | undefined)[]>([undefined]);
  const [hasMore, setHasMore] = useState(false);
  const [nextBeforeId, setNextBeforeId] = useState<number | undefined>(undefined);

  // Unassigned host alias helper dialog
  const [aliasHost, setAliasHost] = useState<string | null>(null);
  const [aliasNodeId, setAliasNodeId] = useState('');

  // Create Alert Rule from Current Query dialog
  const [ruleOpen, setRuleOpen] = useState(false);
  const [ruleName, setRuleName] = useState('');
  const [ruleSeverity, setRuleSeverity] = useState<'info' | 'warning' | 'critical'>('warning');
  const [ruleThreshold, setRuleThreshold] = useState(1);
  const [ruleWindowMin, setRuleWindowMin] = useState(5);
  const [ruleCooldownMin, setRuleCooldownMin] = useState(15);
  const [ruleChannels, setRuleChannels] = useState<string[]>([]);
  const [channels, setChannels] = useState<AlertChannel[]>([]);
  const [preview, setPreview] = useState<RulePreviewResult | null>(null);
  const [savingRule, setSavingRule] = useState(false);

  const buildQueryParams = useCallback(
    (beforeId?: number) => {
      const p = new URLSearchParams();
      if (q.trim()) p.set('q', q.trim());
      if (regex.trim()) p.set('regex', regex.trim());
      if (exclude.trim()) p.set('exclude', exclude.trim());
      if (nodeFilter) p.set('node_id', nodeFilter);
      if (appFilter.trim()) p.set('app_name', appFilter.trim());
      if (sevMode === 'warn_err') p.set('severity_max', '4');
      if (sevMode === 'err_only') p.set('severity_max', '3');
      if (hideSelfSSH) p.set('hide_self_ssh', '1');
      if (range) p.set('range', range);
      if (beforeId) p.set('before_id', String(beforeId));
      p.set('limit', String(pageSize));
      return p;
    },
    [q, regex, exclude, nodeFilter, appFilter, sevMode, hideSelfSSH, range, pageSize],
  );

  // Reset to page 1 whenever filters or page size change.
  useEffect(() => {
    setPage(0);
    setPageCursors([undefined]);
  }, [q, regex, exclude, nodeFilter, appFilter, sevMode, hideSelfSSH, range, pageSize]);

  const activeCursor = pageCursors[page];
  const reqSeqRef = useRef(0);

  const load = useCallback(async () => {
    const seq = ++reqSeqRef.current;
    setLoading(true);
    setError(null);
    try {
      const [nodeRes, sumRes, logRes] = await Promise.all([
        api.listNodes(),
        api.getLogsSummary(24),
        api.queryLogs(buildQueryParams(activeCursor)),
      ]);
      if (seq !== reqSeqRef.current) return;
      setNodes(nodeRes.nodes);
      setSummary(sumRes);
      setEntries(logRes.entries);
      setHasMore(Boolean(logRes.has_more));
      setNextBeforeId(logRes.next_before_id || undefined);
    } catch (err) {
      if (seq !== reqSeqRef.current) return;
      setError(err instanceof ApiError ? err.message : 'Failed to load logs');
    } finally {
      if (seq === reqSeqRef.current) {
        setLoading(false);
      }
    }
  }, [buildQueryParams, activeCursor]);

  useEffect(() => {
    void load();
  }, [load]);

  // Keep URL query params in sync when nodeFilter or sevMode changes
  useEffect(() => {
    const next = new URLSearchParams();
    if (nodeFilter) next.set('node_id', nodeFilter);
    if (sevMode === 'warn_err') next.set('severity_max', '4');
    if (sevMode === 'err_only') next.set('severity_max', '3');
    if (q.trim()) next.set('q', q.trim());
    setSearchParams(next, { replace: true });
  }, [nodeFilter, sevMode, q, setSearchParams]);

  // Live Tail SSE stream honoring active filters (only prepends while viewing Page 1)
  useEffect(() => {
    if (!liveTail || page !== 0 || typeof EventSource === 'undefined') return;
    const p = buildQueryParams();
    p.delete('range');
    p.delete('limit');
    p.delete('before_id');
    const es = new EventSource(`/api/v1/logs/stream?${p.toString()}`, { withCredentials: true });
    es.onmessage = (ev) => {
      try {
        const entry = JSON.parse(ev.data as string) as SyslogEntry;
        setEntries((prev) => {
          if (prev.some((x) => x.id === entry.id)) return prev;
          const next = [entry, ...prev];
          if (next.length > pageSize) {
            setHasMore(true);
            setNextBeforeId(next[pageSize - 1].id);
            return next.slice(0, pageSize);
          }
          return next;
        });
      } catch {
        // ignore malformed frame
      }
    };
    return () => es.close();
  }, [liveTail, page, pageSize, buildQueryParams]);

  const currentCondition = useMemo(() => {
    const cond: Record<string, unknown> = {
      threshold_count: ruleThreshold,
      window_min: ruleWindowMin,
    };
    if (q.trim()) cond.q = q.trim();
    if (regex.trim()) cond.regex = regex.trim();
    if (exclude.trim()) cond.exclude = exclude.trim();
    if (nodeFilter === 'unassigned') {
      cond.include_unassigned = true;
    } else if (nodeFilter) {
      cond.node_ids = [nodeFilter];
    }
    if (appFilter.trim()) {
      cond.app_names = appFilter
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean);
    }
    if (sevMode === 'warn_err') cond.severity_max = 4;
    if (sevMode === 'err_only') cond.severity_max = 3;
    return cond;
  }, [q, regex, exclude, nodeFilter, appFilter, sevMode, ruleThreshold, ruleWindowMin]);

  const openCreateRuleDialog = async (overrideQ?: string, overrideApp?: string) => {
    const nextQ = overrideQ !== undefined ? overrideQ : q;
    const nextApp = overrideApp !== undefined ? overrideApp : appFilter;
    if (overrideQ !== undefined) setQ(overrideQ);
    if (overrideApp !== undefined) setAppFilter(overrideApp);

    const suggestedName = [
      nextApp ? `${nextApp}` : 'Syslog',
      nextQ ? `"${nextQ.slice(0, 32)}"` : sevMode === 'err_only' ? 'Errors' : sevMode === 'warn_err' ? 'Warnings & Errors' : 'Pattern',
    ].join(' — ');
    setRuleName(suggestedName);
    setRuleSeverity(sevMode === 'err_only' ? 'critical' : 'warning');
    setRuleThreshold(1);
    setRuleWindowMin(5);
    setRuleCooldownMin(15);
    setRuleOpen(true);

    try {
      const [chRes, prevRes] = await Promise.all([
        api.listAlertChannels(),
        api.previewAlertRule({
          ...currentCondition,
          ...(overrideQ !== undefined ? { q: overrideQ } : {}),
          ...(overrideApp !== undefined ? { app_names: overrideApp ? [overrideApp] : [] } : {}),
        }),
      ]);
      setChannels(chRes.channels);
      setRuleChannels(chRes.channels.filter((c) => c.enabled).map((c) => c.id));
      setPreview(prevRes);
    } catch {
      setPreview(null);
    }
  };

  const handleSaveRule = async () => {
    setSavingRule(true);
    setError(null);
    try {
      await api.createAlertRule({
        name: ruleName.trim() || 'Custom Syslog Alert',
        category: 'syslog',
        severity: ruleSeverity,
        condition: currentCondition,
        channel_ids: ruleChannels,
        cooldown_sec: ruleCooldownMin * 60,
        notify_recovery: false,
        enabled: true,
      });
      setRuleOpen(false);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to create alert rule');
    } finally {
      setSavingRule(false);
    }
  };

  const handleMapAlias = async () => {
    if (!aliasHost || !aliasNodeId) return;
    try {
      await api.createSyslogAlias(aliasHost, aliasNodeId);
      setAliasHost(null);
      setAliasNodeId('');
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to map host alias');
    }
  };

  const sevInfo = (sev: number) => SEVERITY_LABELS[sev] ?? { label: `S${sev}`, color: 'default' as const };

  return (
    <Stack spacing={2.5}>
      <Stack
        direction={{ xs: 'column', sm: 'row' }}
        justifyContent="space-between"
        alignItems={{ xs: 'flex-start', sm: 'center' }}
        spacing={1.5}
      >
        <Box>
          <Typography variant="h5" fontWeight={700} sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
            <ArticleOutlinedIcon color="primary" />
            Syslog Explorer
          </Typography>
          <Typography variant="body2" color="text.secondary">
            Full-text FTS5 search, live tail, per-node attribution, and one-click alert rule creation.
          </Typography>
        </Box>
        <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap alignItems="center">
          {canEdit && (
            <Button
              size="small"
              variant="contained"
              startIcon={<NotificationsActiveOutlinedIcon />}
              onClick={() => void openCreateRuleDialog()}
            >
              Create Alert Rule
            </Button>
          )}
          <Tooltip title={liveTail ? 'Pause live tail' : 'Resume live tail'}>
            <Button
              size="small"
              variant={liveTail ? 'outlined' : 'text'}
              color={liveTail ? 'success' : 'inherit'}
              startIcon={liveTail ? <PauseOutlinedIcon /> : <PlayArrowOutlinedIcon />}
              onClick={() => setLiveTail((v) => !v)}
            >
              {liveTail ? 'Live Tail' : 'Paused'}
            </Button>
          </Tooltip>
          <IconButton size="small" onClick={() => void load()} aria-label="Refresh logs">
            <RefreshIcon fontSize="small" />
          </IconButton>
          <Button
            size="small"
            variant="outlined"
            startIcon={<SettingsOutlinedIcon />}
            onClick={() => navigate('/settings')}
          >
            Syslog Setup
          </Button>
        </Stack>
      </Stack>

      {error && (
        <Alert severity="error" onClose={() => setError(null)}>
          {error}
        </Alert>
      )}

      {/* 24h Severity Counter Strip + One-Click Warnings & Errors Toggle */}
      <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap alignItems="center">
        <ToggleButtonGroup
          size="small"
          exclusive
          value={sevMode}
          onChange={(_, v: 'all' | 'warn_err' | 'err_only' | null) => v && setSevMode(v)}
        >
          <ToggleButton value="all">
            All ({summary?.total_count ?? 0})
          </ToggleButton>
          <ToggleButton value="warn_err" color="warning">
            <WarningAmberOutlinedIcon fontSize="small" sx={{ mr: 0.5 }} />
            Warnings &amp; Errors ({(summary?.error_count ?? 0) + (summary?.warning_count ?? 0)})
          </ToggleButton>
          <ToggleButton value="err_only" color="error">
            Errors / Crit ({summary?.error_count ?? 0})
          </ToggleButton>
        </ToggleButtonGroup>

        <ToggleButtonGroup
          size="small"
          exclusive
          value={range}
          onChange={(_, v: string | null) => {
            if (!v) return;
            setPage(0);
            setPageCursors([undefined]);
            setRange(v);
          }}
        >
          {['15m', '1h', '6h', '24h', '7d', '14d'].map((r) => (
            <ToggleButton key={r} value={r}>
              {r}
            </ToggleButton>
          ))}
        </ToggleButtonGroup>

        <ToggleButtonGroup
          size="small"
          exclusive
          value={compact ? 'compact' : 'detailed'}
          onChange={(_, v: 'compact' | 'detailed' | null) => v && setCompact(v === 'compact')}
        >
          <ToggleButton value="compact">Compact</ToggleButton>
          <ToggleButton value="detailed">Detailed</ToggleButton>
        </ToggleButtonGroup>

        <Tooltip title="Hide routine dropbear/sshd connect & auth-succeeded polling lines from wrtpulse (SSH auth failures are always shown)">
          <Chip
            size="small"
            clickable
            color={hideSelfSSH ? 'primary' : 'default'}
            variant={hideSelfSSH ? 'filled' : 'outlined'}
            label={hideSelfSSH ? 'Hiding wrtpulse SSH' : 'Showing wrtpulse SSH'}
            onClick={() => setHideSelfSSH((v) => !v)}
          />
        </Tooltip>
      </Stack>

      {/* Multi-Criteria & FTS5 Filter Bar */}
      <Card variant="outlined">
        <CardContent sx={{ py: 1.5, '&:last-child': { pb: 1.5 } }}>
          <Stack direction={{ xs: 'column', md: 'row' }} spacing={1.25}>
            <TextField
              size="small"
              fullWidth
              label="Full-text search (FTS5)"
              placeholder="e.g. DHCPACK, Bad password, link is down"
              value={q}
              onChange={(e) => setQ(e.target.value)}
            />
            <FormControl size="small" sx={{ minWidth: 180 }}>
              <InputLabel>OpenWRT Node</InputLabel>
              <Select
                label="OpenWRT Node"
                value={nodeFilter}
                onChange={(e) => setNodeFilter(e.target.value)}
              >
                <MenuItem value="">All Nodes</MenuItem>
                {nodes.map((n) => (
                  <MenuItem key={n.id} value={n.id}>
                    {n.display_name}
                  </MenuItem>
                ))}
                <MenuItem value="unassigned">Unassigned</MenuItem>
              </Select>
            </FormControl>
            <TextField
              size="small"
              label="Daemon / App"
              placeholder="dnsmasq-dhcp, hostapd"
              value={appFilter}
              onChange={(e) => setAppFilter(e.target.value)}
              sx={{ minWidth: 170 }}
            />
            <TextField
              size="small"
              label="Exclude terms"
              placeholder="debug, cron"
              value={exclude}
              onChange={(e) => setExclude(e.target.value)}
              sx={{ minWidth: 140 }}
            />
            <TextField
              size="small"
              label="Regex (optional)"
              value={regex}
              onChange={(e) => setRegex(e.target.value)}
              sx={{ minWidth: 140 }}
            />
            <Button
              size="small"
              variant="outlined"
              color="inherit"
              startIcon={<ClearIcon />}
              disabled={!q && !regex && !exclude && !nodeFilter && !appFilter && sevMode === 'all' && range === '24h'}
              onClick={() => {
                setQ('');
                setRegex('');
                setExclude('');
                setNodeFilter('');
                setAppFilter('');
                setSevMode('all');
                setRange('24h');
              }}
              sx={{ whiteSpace: 'nowrap', flexShrink: 0 }}
            >
              Clear Filters
            </Button>
          </Stack>
        </CardContent>
      </Card>

      {/* Log Entries Table */}
      <Card variant="outlined">
        <TableContainer>
          <Table size="small" sx={compact ? { tableLayout: 'fixed' } : undefined}>
            <TableHead>
              <TableRow>
                <TableCell sx={{ width: compact ? 28 : 32, py: compact ? 0.5 : undefined, px: compact ? 0.5 : undefined }} />
                <TableCell sx={{ width: compact ? 68 : 82, py: compact ? 0.5 : undefined, px: compact ? 0.75 : undefined }}>Sev</TableCell>
                <TableCell sx={{ width: compact ? 136 : 165, py: compact ? 0.5 : undefined, px: compact ? 0.75 : undefined }}>Time</TableCell>
                <TableCell sx={{ width: compact ? 135 : 165, py: compact ? 0.5 : undefined, px: compact ? 0.75 : undefined }}>Node</TableCell>
                <TableCell sx={{ width: compact ? 115 : 135, py: compact ? 0.5 : undefined, px: compact ? 0.75 : undefined }}>Daemon</TableCell>
                <TableCell sx={{ py: compact ? 0.5 : undefined, px: compact ? 0.75 : undefined }}>Message (click row for details)</TableCell>
              </TableRow>
            </TableHead>
            <TableBody>
              {entries.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={6} align="center" sx={{ py: 4, color: 'text.secondary' }}>
                    {loading
                      ? 'Loading logs…'
                      : 'No syslog entries match your current filters. Enable the built-in Syslog Listener or configure an external SSH syslog server in Settings → Syslog & Retention.'}
                  </TableCell>
                </TableRow>
              ) : (
                entries.map((entry) => {
                  const sev = sevInfo(entry.severity);
                  const isExp = expandedId === entry.id;
                  const rowBg =
                    entry.severity <= 3
                      ? 'rgba(239, 68, 68, 0.08)'
                      : entry.severity === 4
                        ? 'rgba(245, 158, 11, 0.08)'
                        : undefined;
                  const cellPad = compact ? { py: 0.35, px: 0.75 } : undefined;
                  const tsObj = new Date(entry.event_ts || entry.received_at);
                  return (
                    <Fragment key={entry.id}>
                      <TableRow
                        hover
                        onClick={() => setExpandedId(isExp ? null : entry.id)}
                        sx={{ cursor: 'pointer', bgcolor: rowBg }}
                      >
                        <TableCell sx={{ px: 0.25, py: compact ? 0.2 : undefined }}>
                          <IconButton size="small" sx={compact ? { p: 0.25 } : undefined}>
                            {isExp ? <ExpandLessIcon fontSize="small" /> : <ExpandMoreIcon fontSize="small" />}
                          </IconButton>
                        </TableCell>
                        <TableCell sx={cellPad}>
                          <Chip
                            size="small"
                            label={sev.label}
                            color={sev.color}
                            variant={entry.severity <= 4 ? 'filled' : 'outlined'}
                            sx={compact ? { height: 18, fontSize: 10, '& .MuiChip-label': { px: 0.75 } } : undefined}
                          />
                        </TableCell>
                        <TableCell
                          sx={{
                            ...cellPad,
                            fontFamily: 'monospace',
                            fontSize: compact ? 11.5 : 12,
                            whiteSpace: 'nowrap',
                            color: 'text.secondary',
                          }}
                          title={tsObj.toLocaleString()}
                        >
                          {compact
                            ? tsObj.toLocaleString(undefined, {
                                month: '2-digit',
                                day: '2-digit',
                                hour: '2-digit',
                                minute: '2-digit',
                                second: '2-digit',
                                hour12: false,
                              })
                            : tsObj.toLocaleString()}
                        </TableCell>
                        <TableCell
                          sx={{ ...cellPad, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}
                          onClick={(e) => e.stopPropagation()}
                        >
                          {compact ? (
                            <Typography
                              variant="caption"
                              fontWeight={600}
                              color={entry.node_id ? 'primary.main' : 'text.secondary'}
                              sx={{ cursor: 'pointer', '&:hover': { textDecoration: 'underline' } }}
                              noWrap
                              onClick={() => {
                                if (entry.node_id) {
                                  setNodeFilter(entry.node_id);
                                } else if (canEdit) {
                                  setAliasHost(entry.source_host || entry.source_ip || '');
                                }
                              }}
                            >
                              {entry.node_id ? entry.node_name || entry.node_id : entry.source_host || entry.source_ip || 'Unassigned'}
                            </Typography>
                          ) : entry.node_id ? (
                            <Chip
                              size="small"
                              variant="outlined"
                              color="primary"
                              label={entry.node_name || entry.node_id}
                              onClick={() => setNodeFilter(entry.node_id ?? '')}
                            />
                          ) : (
                            <Chip
                              size="small"
                              variant="outlined"
                              label={`Unassigned (${entry.source_host || entry.source_ip || '?'})`}
                              onClick={() => {
                                if (canEdit) {
                                  setAliasHost(entry.source_host || entry.source_ip || '');
                                }
                              }}
                            />
                          )}
                        </TableCell>
                        <TableCell
                          sx={{
                            ...cellPad,
                            fontFamily: 'monospace',
                            fontSize: compact ? 11.5 : 12,
                            overflow: 'hidden',
                            textOverflow: 'ellipsis',
                            whiteSpace: 'nowrap',
                          }}
                          title={entry.app_name || ''}
                        >
                          {entry.app_name || '—'}
                        </TableCell>
                        <TableCell
                          sx={{
                            ...cellPad,
                            fontFamily: 'monospace',
                            fontSize: compact ? 11.5 : 12,
                            ...(compact
                              ? { overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }
                              : { wordBreak: 'break-word' }),
                          }}
                        >
                          {entry.message}
                        </TableCell>
                      </TableRow>
                      {isExp && (
                        <TableRow>
                          <TableCell colSpan={6} sx={{ py: 0 }}>
                            <Collapse in={isExp} timeout="auto" unmountOnExit>
                              <Box sx={{ p: 1.5, bgcolor: 'action.hover' }}>
                                <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap sx={{ mb: 1 }}>
                                  <Chip size="small" label={`Time: ${tsObj.toLocaleString()}`} variant="outlined" />
                                  <Chip size="small" label={`Facility: ${entry.facility}`} variant="outlined" />
                                  {entry.source_ip && <Chip size="small" label={`Source IP: ${entry.source_ip}`} variant="outlined" />}
                                  {entry.source_host && <Chip size="small" label={`Host: ${entry.source_host}`} variant="outlined" />}
                                  {entry.pid && <Chip size="small" label={`PID: ${entry.pid}`} variant="outlined" />}
                                  {entry.event_type && <Chip size="small" color="info" label={`Event: ${entry.event_type}`} variant="outlined" />}
                                </Stack>
                                <Typography variant="body2" fontFamily="monospace" display="block" sx={{ mb: 1, whiteSpace: 'pre-wrap', wordBreak: 'break-word' }}>
                                  {entry.message}
                                </Typography>
                                {entry.raw_line && entry.raw_line !== entry.message && (
                                  <Typography variant="caption" color="text.secondary" fontFamily="monospace" display="block" sx={{ mb: 1, whiteSpace: 'pre-wrap', wordBreak: 'break-word' }}>
                                    Raw: {entry.raw_line}
                                  </Typography>
                                )}
                                <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
                                  {entry.node_id && (
                                    <Button size="small" variant="outlined" onClick={() => setNodeFilter(entry.node_id!)}>
                                      Filter by Node
                                    </Button>
                                  )}
                                  {entry.app_name && (
                                    <Button size="small" variant="outlined" onClick={() => setAppFilter(entry.app_name!)}>
                                      Filter by Daemon
                                    </Button>
                                  )}
                                  {canEdit && (
                                    <Button
                                      size="small"
                                      variant="contained"
                                      startIcon={<NotificationsActiveOutlinedIcon />}
                                      onClick={() => void openCreateRuleDialog(entry.message.slice(0, 60), entry.app_name || '')}
                                    >
                                      Create Alert Rule from Pattern
                                    </Button>
                                  )}
                                </Stack>
                              </Box>
                            </Collapse>
                          </TableCell>
                        </TableRow>
                      )}
                    </Fragment>
                  );
                })
              )}
            </TableBody>
          </Table>
        </TableContainer>

        {/* Cursor Pagination Bar */}
        <Stack
          direction={{ xs: 'column', sm: 'row' }}
          alignItems="center"
          justifyContent="space-between"
          spacing={1.5}
          sx={{ px: 2, py: 1, borderTop: 1, borderColor: 'divider' }}
        >
          <Stack direction="row" spacing={1.25} alignItems="center">
            <Typography variant="caption" color="text.secondary">
              Rows per page:
            </Typography>
            <Select
              size="small"
              value={pageSize}
              onChange={(e) => setPageSize(Number(e.target.value))}
              sx={{ '& .MuiSelect-select': { py: 0.4, fontSize: 13 } }}
            >
              {[25, 50, 100, 200].map((sz) => (
                <MenuItem key={sz} value={sz}>
                  {sz}
                </MenuItem>
              ))}
            </Select>
          </Stack>
          <Stack direction="row" spacing={1} alignItems="center">
            <Typography variant="caption" color="text.secondary">
              Page {page + 1} ·{' '}
              {entries.length === 0
                ? '0 items'
                : `Showing ${page * pageSize + 1}–${page * pageSize + entries.length}${hasMore ? '+' : ''}`}
            </Typography>
            <Tooltip title="First page (live)">
              <span>
                <IconButton
                  size="small"
                  disabled={page === 0}
                  onClick={() => {
                    setPage(0);
                    setExpandedId(null);
                  }}
                >
                  <FirstPageIcon fontSize="small" />
                </IconButton>
              </span>
            </Tooltip>
            <Tooltip title="Newer logs (Previous page)">
              <span>
                <IconButton
                  size="small"
                  disabled={page === 0}
                  onClick={() => {
                    setPage((p) => Math.max(0, p - 1));
                    setExpandedId(null);
                  }}
                >
                  <ChevronLeftIcon fontSize="small" />
                </IconButton>
              </span>
            </Tooltip>
            <Tooltip title="Older logs (Next page)">
              <span>
                <IconButton
                  size="small"
                  disabled={!hasMore || !nextBeforeId}
                  onClick={() => {
                    if (!nextBeforeId) return;
                    setPageCursors((prev) => {
                      const next = prev.slice(0, page + 1);
                      next[page + 1] = nextBeforeId;
                      return next;
                    });
                    setPage((p) => p + 1);
                    setExpandedId(null);
                  }}
                >
                  <ChevronRightIcon fontSize="small" />
                </IconButton>
              </span>
            </Tooltip>
          </Stack>
        </Stack>
      </Card>

      {/* Map Unassigned Source Host/IP -> OpenWRT Node Dialog */}
      <Dialog open={Boolean(aliasHost)} onClose={() => setAliasHost(null)} maxWidth="xs" fullWidth>
        <DialogTitle>Map Syslog Host to OpenWRT Node</DialogTitle>
        <DialogContent>
          <Typography variant="body2" color="text.secondary" sx={{ mb: 2 }}>
            Assign logs from <strong>{aliasHost}</strong> to one of your registered OpenWRT nodes (this also updates existing unassigned logs).
          </Typography>
          <FormControl fullWidth size="small">
            <InputLabel>OpenWRT Node</InputLabel>
            <Select label="OpenWRT Node" value={aliasNodeId} onChange={(e) => setAliasNodeId(e.target.value)}>
              {nodes.map((n) => (
                <MenuItem key={n.id} value={n.id}>
                  {n.display_name} ({n.host})
                </MenuItem>
              ))}
            </Select>
          </FormControl>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setAliasHost(null)}>Cancel</Button>
          <Button variant="contained" disabled={!aliasNodeId} onClick={() => void handleMapAlias()}>
            Save Mapping
          </Button>
        </DialogActions>
      </Dialog>

      {/* Create Alert Rule from Current Query + 24h Historical Backtest Preview */}
      <Dialog open={ruleOpen} onClose={() => !savingRule && setRuleOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>Create Syslog Alert Rule from Query</DialogTitle>
        <DialogContent>
          <Stack spacing={2} sx={{ mt: 1 }}>
            <TextField
              size="small"
              fullWidth
              label="Rule Name"
              value={ruleName}
              onChange={(e) => setRuleName(e.target.value)}
            />
            <Stack direction="row" spacing={1.5}>
              <FormControl size="small" fullWidth>
                <InputLabel>Alert Severity</InputLabel>
                <Select
                  label="Alert Severity"
                  value={ruleSeverity}
                  onChange={(e) => setRuleSeverity(e.target.value as 'info' | 'warning' | 'critical')}
                >
                  <MenuItem value="info">Info</MenuItem>
                  <MenuItem value="warning">Warning</MenuItem>
                  <MenuItem value="critical">Critical</MenuItem>
                </Select>
              </FormControl>
              <TextField
                size="small"
                type="number"
                label="Match Count"
                helperText="1 = instant"
                value={ruleThreshold}
                onChange={(e) => setRuleThreshold(Math.max(1, Number(e.target.value)))}
                sx={{ width: 130 }}
              />
              <TextField
                size="small"
                type="number"
                label="Window (min)"
                value={ruleWindowMin}
                onChange={(e) => setRuleWindowMin(Math.max(1, Number(e.target.value)))}
                sx={{ width: 130 }}
              />
              <TextField
                size="small"
                type="number"
                label="Cooldown (min)"
                value={ruleCooldownMin}
                onChange={(e) => setRuleCooldownMin(Math.max(1, Number(e.target.value)))}
                sx={{ width: 140 }}
              />
            </Stack>

            {channels.length > 0 && (
              <FormControl size="small" fullWidth>
                <InputLabel>Target Channels (empty = all enabled)</InputLabel>
                <Select
                  multiple
                  label="Target Channels (empty = all enabled)"
                  value={ruleChannels}
                  onChange={(e) => setRuleChannels(e.target.value as string[])}
                >
                  {channels.map((ch) => (
                    <MenuItem key={ch.id} value={ch.id}>
                      {ch.name} ({ch.provider})
                    </MenuItem>
                  ))}
                </Select>
              </FormControl>
            )}

            {preview && (
              <Alert severity={preview.match_count > 50 ? 'warning' : 'info'}>
                <strong>24h Backtest Preview:</strong> {preview.match_count} stored log
                {preview.match_count === 1 ? '' : 's'} matched this query over the last 24 hours.
                {preview.samples.length > 0 && (
                  <Box sx={{ mt: 1, maxHeight: 120, overflow: 'auto', fontFamily: 'monospace', fontSize: 11 }}>
                    {preview.samples.slice(0, 5).map((s) => (
                      <div key={s.id}>
                        [{s.node_name || s.source_host || '?'}] {s.app_name}: {s.message}
                      </div>
                    ))}
                  </Box>
                )}
              </Alert>
            )}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setRuleOpen(false)} disabled={savingRule}>
            Cancel
          </Button>
          <Button variant="contained" onClick={() => void handleSaveRule()} disabled={savingRule}>
            {savingRule ? 'Saving…' : 'Save & Enable Rule'}
          </Button>
        </DialogActions>
      </Dialog>
    </Stack>
  );
}
