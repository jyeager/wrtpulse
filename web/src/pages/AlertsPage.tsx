import { useCallback, useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import {
  Alert,
  Box,
  Button,
  Card,
  CardContent,
  Chip,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormControl,
  FormControlLabel,
  Grid2 as Grid,
  IconButton,
  InputLabel,
  MenuItem,
  Select,
  Stack,
  Switch,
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
} from '@mui/material';
import NotificationsActiveOutlinedIcon from '@mui/icons-material/NotificationsActiveOutlined';
import AddIcon from '@mui/icons-material/Add';
import DeleteOutlineIcon from '@mui/icons-material/DeleteOutline';
import EditOutlinedIcon from '@mui/icons-material/EditOutlined';
import SendOutlinedIcon from '@mui/icons-material/SendOutlined';
import CheckCircleOutlineIcon from '@mui/icons-material/CheckCircleOutline';
import DoneAllIcon from '@mui/icons-material/DoneAll';
import RefreshIcon from '@mui/icons-material/Refresh';
import DownloadOutlinedIcon from '@mui/icons-material/DownloadOutlined';

import {
  AlertChannel,
  AlertChannelConfig,
  AlertEvent,
  AlertRule,
  api,
  ApiError,
  RulePreviewResult,
} from '../api/client';
import { useAuth } from '../context/AuthContext';

export function AlertsPage() {
  const navigate = useNavigate();
  const { auth } = useAuth();
  const canEdit = auth?.can_edit ?? false;

  const [tab, setTab] = useState(0);
  const [events, setEvents] = useState<AlertEvent[]>([]);
  const [rules, setRules] = useState<AlertRule[]>([]);
  const [channels, setChannels] = useState<AlertChannel[]>([]);
  const [statusFilter, setStatusFilter] = useState<'all' | 'firing' | 'acknowledged' | 'resolved'>('all');
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  // Channel modal state
  const [chOpen, setChOpen] = useState(false);
  const [editingCh, setEditingCh] = useState<AlertChannel | null>(null);
  const [chName, setChName] = useState('');
  const [chProvider, setChProvider] = useState<'discord' | 'pushover' | 'ntfy' | 'webhook'>('discord');
  const [chMinSev, setChMinSev] = useState<'info' | 'warning' | 'critical'>('warning');
  const [chEnabled, setChEnabled] = useState(true);
  const [chCfg, setChCfg] = useState<AlertChannelConfig>({});
  const [savingCh, setSavingCh] = useState(false);

  // Rule modal state
  const [ruleOpen, setRuleOpen] = useState(false);
  const [editingRule, setEditingRule] = useState<AlertRule | null>(null);
  const [rName, setRName] = useState('');
  const [rDesc, setRDesc] = useState('');
  const [rCategory, setRCategory] = useState<'syslog' | 'wan' | 'node' | 'dhcp' | 'device'>('syslog');
  const [rSev, setRSev] = useState<'info' | 'warning' | 'critical'>('warning');
  const [rCooldownMin, setRCooldownMin] = useState(15);
  const [rNotifyRecovery, setRNotifyRecovery] = useState(false);
  const [rEnabled, setREnabled] = useState(true);
  const [rChannelIDs, setRChannelIDs] = useState<string[]>([]);
  const [rQuery, setRQuery] = useState('');
  const [rApp, setRApp] = useState('');
  const [rSevMax, setRSevMax] = useState<string>('4');
  const [rThreshold, setRThreshold] = useState(1);
  const [rWindowMin, setRWindowMin] = useState(5);
  const [rTrigger, setRTrigger] = useState('wan_down');
  const [rMaxCpuPct, setRMaxCpuPct] = useState(85);
  const [rMaxMemPct, setRMaxMemPct] = useState(85);
  const [rMaxLoad1m, setRMaxLoad1m] = useState(3.0);
  const [rConsecutiveChecks, setRConsecutiveChecks] = useState(3);
  const [preview, setPreview] = useState<RulePreviewResult | null>(null);
  const [savingRule, setSavingRule] = useState(false);

  const loadAll = useCallback(async () => {
    setError(null);
    try {
      const p = new URLSearchParams();
      if (statusFilter !== 'all') p.set('status', statusFilter);
      const [evRes, rRes, chRes] = await Promise.all([
        api.listAlertEvents(p),
        api.listAlertRules(),
        api.listAlertChannels(),
      ]);
      setEvents(evRes.events);
      setRules(rRes.rules);
      setChannels(chRes.channels);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to load alerting data');
    }
  }, [statusFilter]);

  useEffect(() => {
    void loadAll();
  }, [loadAll]);

  const openChannelModal = (ch?: AlertChannel) => {
    if (ch) {
      setEditingCh(ch);
      setChName(ch.name);
      setChProvider(ch.provider);
      setChMinSev(ch.min_severity);
      setChEnabled(ch.enabled);
      setChCfg({ ...ch.config });
    } else {
      setEditingCh(null);
      setChName('');
      setChProvider('discord');
      setChMinSev('warning');
      setChEnabled(true);
      setChCfg({ server_url: 'https://ntfy.sh', method: 'POST' });
    }
    setChOpen(true);
  };

  const handleSaveChannel = async () => {
    setSavingCh(true);
    setError(null);
    try {
      const payload: Partial<AlertChannel> = {
        name: chName.trim(),
        provider: chProvider,
        min_severity: chMinSev,
        enabled: chEnabled,
        config: chCfg,
      };
      if (editingCh) {
        await api.updateAlertChannel(editingCh.id, payload);
        setNotice(`Updated channel "${payload.name}"`);
      } else {
        await api.createAlertChannel(payload);
        setNotice(`Created channel "${payload.name}"`);
      }
      setChOpen(false);
      await loadAll();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to save channel');
    } finally {
      setSavingCh(false);
    }
  };

  const handleTestChannel = async (ch: AlertChannel) => {
    setError(null);
    setNotice(null);
    try {
      const res = await api.testAlertChannel(ch.id);
      if (res.ok) {
        setNotice(`Test notification sent to "${ch.name}" (HTTP ${res.http_status ?? 200}).`);
      } else {
        setError(`Test notification to "${ch.name}" failed: ${res.error || `HTTP ${res.http_status}`}`);
      }
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Test send failed');
    }
  };

  const openRuleModal = (r?: AlertRule) => {
    setPreview(null);
    if (r) {
      setEditingRule(r);
      setRName(r.name);
      setRDesc(r.description ?? '');
      setRCategory(r.category);
      setRSev(r.severity);
      setRCooldownMin(Math.max(1, Math.round((r.cooldown_sec || 900) / 60)));
      setRNotifyRecovery(r.notify_recovery);
      setREnabled(r.enabled);
      setRChannelIDs(r.channel_ids ?? []);
      setRQuery(typeof r.condition?.q === 'string' ? r.condition.q : '');
      const apps = Array.isArray(r.condition?.app_names) ? (r.condition.app_names as string[]).join(', ') : '';
      setRApp(apps);
      setRSevMax(r.condition?.severity_max !== undefined ? String(r.condition.severity_max) : '');
      setRThreshold(typeof r.condition?.threshold_count === 'number' ? r.condition.threshold_count : 1);
      setRWindowMin(typeof r.condition?.window_min === 'number' ? r.condition.window_min : 5);
      setRTrigger(
        typeof r.condition?.trigger === 'string'
          ? r.condition.trigger
          : r.category === 'node'
            ? 'node_offline'
            : 'wan_down',
      );
      setRMaxCpuPct(typeof r.condition?.max_cpu_pct === 'number' ? r.condition.max_cpu_pct : 85);
      setRMaxMemPct(typeof r.condition?.max_mem_pct === 'number' ? r.condition.max_mem_pct : 85);
      setRMaxLoad1m(typeof r.condition?.max_load_1m === 'number' ? r.condition.max_load_1m : 3.0);
      setRConsecutiveChecks(typeof r.condition?.consecutive_checks === 'number' ? r.condition.consecutive_checks : 3);
    } else {
      setEditingRule(null);
      setRName('');
      setRDesc('');
      setRCategory('syslog');
      setRSev('warning');
      setRCooldownMin(15);
      setRNotifyRecovery(false);
      setREnabled(true);
      setRChannelIDs([]);
      setRQuery('');
      setRApp('');
      setRSevMax('4');
      setRThreshold(1);
      setRWindowMin(5);
      setRTrigger('wan_down');
      setRMaxCpuPct(85);
      setRMaxMemPct(85);
      setRMaxLoad1m(3.0);
      setRConsecutiveChecks(3);
    }
    setRuleOpen(true);
  };

  const buildRuleCondition = (): Record<string, unknown> => {
    if (rCategory === 'syslog') {
      const cond: Record<string, unknown> = {
        threshold_count: rThreshold,
        window_min: rWindowMin,
      };
      if (rQuery.trim()) cond.q = rQuery.trim();
      if (rApp.trim()) {
        cond.app_names = rApp
          .split(',')
          .map((s) => s.trim())
          .filter(Boolean);
      }
      if (rSevMax !== '') cond.severity_max = Number(rSevMax);
      return cond;
    }
    if (rCategory === 'wan') {
      if (rTrigger === 'wan_degraded') {
        return {
          trigger: 'wan_degraded',
          max_rtt_ms: 120,
          max_loss_pct: 5,
          consecutive_checks: rConsecutiveChecks,
        };
      }
      return { trigger: 'wan_down', consecutive_checks: rConsecutiveChecks };
    }
    if (rCategory === 'node') {
      if (rTrigger === 'node_high_utilization') {
        return {
          trigger: 'node_high_utilization',
          max_cpu_pct: rMaxCpuPct,
          max_mem_pct: rMaxMemPct,
          max_load_1m: rMaxLoad1m,
        };
      }
      return { trigger: 'node_offline' };
    }
    if (rCategory === 'dhcp') return { trigger: 'rogue_dhcp' };
    return { trigger: 'new_device' };
  };

  const handleSaveRule = async () => {
    setSavingRule(true);
    setError(null);
    try {
      const payload: Partial<AlertRule> = {
        name: rName.trim(),
        description: rDesc.trim(),
        category: rCategory,
        severity: rSev,
        condition: buildRuleCondition(),
        channel_ids: rChannelIDs,
        cooldown_sec: rCooldownMin * 60,
        notify_recovery: rNotifyRecovery,
        enabled: rEnabled,
      };
      if (editingRule) {
        await api.updateAlertRule(editingRule.id, payload);
      } else {
        await api.createAlertRule(payload);
      }
      setRuleOpen(false);
      await loadAll();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to save rule');
    } finally {
      setSavingRule(false);
    }
  };

  const handleToggleRule = async (r: AlertRule, enabled: boolean) => {
    try {
      await api.updateAlertRule(r.id, { ...r, enabled });
      await loadAll();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to toggle rule');
    }
  };

  const enabledRuleCount = rules.filter((r) => r.enabled).length;
  const disabledBuiltins = rules.filter((r) => r.is_builtin && !r.enabled);
  const firingCount = events.filter((e) => e.status === 'firing').length;

  const sevColor = (s: string): 'error' | 'warning' | 'info' =>
    s === 'critical' ? 'error' : s === 'warning' ? 'warning' : 'info';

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
            <NotificationsActiveOutlinedIcon color="primary" />
            Unified Alerts &amp; Notifications
          </Typography>
          <Typography variant="body2" color="text.secondary">
            Manage Discord, Pushover, ntfy, and Webhook channels, unified rules across Syslog / WAN / Nodes / DHCP / Devices, and alert history.
          </Typography>
        </Box>
        <Stack direction="row" spacing={1}>
          {firingCount > 0 && <Chip color="error" size="small" label={`${firingCount} Firing`} />}
          <IconButton size="small" onClick={() => void loadAll()} aria-label="Refresh alerts">
            <RefreshIcon fontSize="small" />
          </IconButton>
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
      {!canEdit && (
        <Alert
          severity="info"
          action={
            <Button color="inherit" size="small" variant="outlined" onClick={() => navigate('/login?next=%2Falerts')}>
              Sign In
            </Button>
          }
        >
          <strong>Read-Only Mode:</strong> Sign in as an Admin to enable/edit alert rules, configure notification channels, or acknowledge alerts.
        </Alert>
      )}

      <Tabs value={tab} onChange={(_, v: number) => setTab(v)}>
        <Tab label={`Alert History (${events.length})`} />
        <Tab label={`Alert Rules (${enabledRuleCount}/${rules.length})`} />
        <Tab label={`Notification Channels (${channels.length})`} />
      </Tabs>

      {/* TAB 0: ALERT HISTORY */}
      {tab === 0 && (
        <Card variant="outlined">
          <CardContent>
            <Stack direction="row" justifyContent="space-between" alignItems="center" sx={{ mb: 1.5 }}>
              <ToggleButtonGroup
                size="small"
                exclusive
                value={statusFilter}
                onChange={(_, v: 'all' | 'firing' | 'acknowledged' | 'resolved' | null) => v && setStatusFilter(v)}
              >
                <ToggleButton value="all">All</ToggleButton>
                <ToggleButton value="firing">Firing</ToggleButton>
                <ToggleButton value="acknowledged">Acknowledged</ToggleButton>
                <ToggleButton value="resolved">Resolved</ToggleButton>
              </ToggleButtonGroup>
            </Stack>
            <TableContainer>
              <Table size="small">
                <TableHead>
                  <TableRow>
                    <TableCell>Status</TableCell>
                    <TableCell>Severity</TableCell>
                    <TableCell>Alert &amp; Summary</TableCell>
                    <TableCell>Deliveries</TableCell>
                    <TableCell>Last Triggered</TableCell>
                    {canEdit && <TableCell align="right">Actions</TableCell>}
                  </TableRow>
                </TableHead>
                <TableBody>
                  {events.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={canEdit ? 6 : 5} align="center" sx={{ py: 4, color: 'text.secondary' }}>
                        No alert events recorded yet.
                      </TableCell>
                    </TableRow>
                  ) : (
                    events.map((ev) => (
                      <TableRow key={ev.id}>
                        <TableCell>
                          <Chip
                            size="small"
                            label={ev.status}
                            color={ev.status === 'firing' ? 'error' : ev.status === 'acknowledged' ? 'warning' : 'success'}
                            variant={ev.status === 'resolved' ? 'outlined' : 'filled'}
                          />
                        </TableCell>
                        <TableCell>
                          <Chip size="small" label={ev.severity} color={sevColor(ev.severity)} variant="outlined" />
                        </TableCell>
                        <TableCell>
                          <Typography variant="body2" fontWeight={600}>
                            {ev.title}
                          </Typography>
                          <Typography variant="caption" color="text.secondary" display="block">
                            {ev.summary}
                          </Typography>
                        </TableCell>
                        <TableCell>
                          <Stack direction="row" spacing={0.5} flexWrap="wrap" useFlexGap>
                            {(ev.deliveries ?? []).length === 0 ? (
                              <Typography variant="caption" color="text.secondary">
                                —
                              </Typography>
                            ) : (
                              (ev.deliveries ?? []).map((d) => (
                                <Tooltip
                                  key={d.id}
                                  title={d.error_message || `HTTP ${d.http_status ?? 200} (${d.attempts} attempt)`}
                                >
                                  <Chip
                                    size="small"
                                    label={`${d.channel_name}: ${d.status}`}
                                    color={d.status === 'sent' ? 'success' : 'error'}
                                    variant="outlined"
                                  />
                                </Tooltip>
                              ))
                            )}
                          </Stack>
                        </TableCell>
                        <TableCell sx={{ whiteSpace: 'nowrap', fontSize: 12 }}>
                          {new Date(ev.last_triggered_at).toLocaleString()}
                        </TableCell>
                        {canEdit && (
                          <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>
                            {ev.status === 'firing' && (
                              <Tooltip title="Acknowledge">
                                <IconButton
                                  size="small"
                                  onClick={() => void api.ackAlertEvent(ev.id).then(loadAll)}
                                >
                                  <CheckCircleOutlineIcon fontSize="small" />
                                </IconButton>
                              </Tooltip>
                            )}
                            {ev.status !== 'resolved' && (
                              <Tooltip title="Resolve">
                                <IconButton
                                  size="small"
                                  color="success"
                                  onClick={() => void api.resolveAlertEvent(ev.id).then(loadAll)}
                                >
                                  <DoneAllIcon fontSize="small" />
                                </IconButton>
                              </Tooltip>
                            )}
                          </TableCell>
                        )}
                      </TableRow>
                    ))
                  )}
                </TableBody>
              </Table>
            </TableContainer>
          </CardContent>
        </Card>
      )}

      {/* TAB 1: ALERT RULES */}
      {tab === 1 && (
        <Stack spacing={2}>
          {canEdit && enabledRuleCount === 0 && disabledBuiltins.length > 0 && (
            <Alert severity="info">
              <strong>Suggested Starter Rules:</strong> Built-in alert rules are pre-created in a disabled state so you never get unexpected noise. Toggle any recommended rule below to enable it!
            </Alert>
          )}
          <Stack direction="row" justifyContent="flex-end">
            {canEdit && (
              <Button variant="contained" size="small" startIcon={<AddIcon />} onClick={() => openRuleModal()}>
                New Alert Rule
              </Button>
            )}
          </Stack>
          <Card variant="outlined">
            <TableContainer>
              <Table size="small">
                <TableHead>
                  <TableRow>
                    <TableCell>Enabled</TableCell>
                    <TableCell>Rule</TableCell>
                    <TableCell>Category</TableCell>
                    <TableCell>Severity</TableCell>
                    <TableCell>Cooldown</TableCell>
                    {canEdit && <TableCell align="right">Actions</TableCell>}
                  </TableRow>
                </TableHead>
                <TableBody>
                  {rules.map((r) => (
                    <TableRow key={r.id}>
                      <TableCell>
                        <Tooltip title={canEdit ? '' : 'Sign in as Admin to enable or disable rules'}>
                          <span>
                            <Switch
                              size="small"
                              checked={r.enabled}
                              disabled={!canEdit}
                              onChange={(_, checked) => void handleToggleRule(r, checked)}
                            />
                          </span>
                        </Tooltip>
                      </TableCell>
                      <TableCell>
                        <Stack direction="row" spacing={0.75} alignItems="center">
                          <Typography variant="body2" fontWeight={600}>
                            {r.name}
                          </Typography>
                          {r.is_builtin && <Chip size="small" label="Starter" variant="outlined" />}
                        </Stack>
                        {r.description && (
                          <Typography variant="caption" color="text.secondary" display="block">
                            {r.description}
                          </Typography>
                        )}
                      </TableCell>
                      <TableCell>
                        <Chip size="small" label={r.category} variant="outlined" />
                      </TableCell>
                      <TableCell>
                        <Chip size="small" label={r.severity} color={sevColor(r.severity)} />
                      </TableCell>
                      <TableCell>{Math.round(r.cooldown_sec / 60)}m</TableCell>
                      {canEdit && (
                        <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>
                          <IconButton size="small" onClick={() => openRuleModal(r)}>
                            <EditOutlinedIcon fontSize="small" />
                          </IconButton>
                          {!r.is_builtin && (
                            <IconButton
                              size="small"
                              color="error"
                              onClick={() => void api.deleteAlertRule(r.id).then(loadAll)}
                            >
                              <DeleteOutlineIcon fontSize="small" />
                            </IconButton>
                          )}
                        </TableCell>
                      )}
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </TableContainer>
          </Card>
        </Stack>
      )}

      {/* TAB 2: NOTIFICATION CHANNELS */}
      {tab === 2 && (
        <Stack spacing={2}>
          <Stack direction="row" justifyContent="space-between" alignItems="center">
            <Typography variant="body2" color="text.secondary">
              Secrets (webhook URLs, API tokens, headers) are encrypted at rest with AES-256-GCM and masked in API responses.
            </Typography>
            {canEdit && (
              <Button variant="contained" size="small" startIcon={<AddIcon />} onClick={() => openChannelModal()}>
                Add Channel
              </Button>
            )}
          </Stack>
          <Grid container spacing={2}>
            {channels.length === 0 ? (
              <Grid size={{ xs: 12 }}>
                <Alert severity="info">
                  No notification channels configured yet. Add a <strong>Discord</strong>, <strong>Pushover</strong>, <strong>ntfy</strong>, or <strong>Generic Webhook</strong> channel to receive alerts.
                </Alert>
              </Grid>
            ) : (
              channels.map((ch) => (
                <Grid key={ch.id} size={{ xs: 12, md: 6 }}>
                  <Card variant="outlined">
                    <CardContent>
                      <Stack direction="row" justifyContent="space-between" alignItems="flex-start">
                        <Box>
                          <Stack direction="row" spacing={1} alignItems="center">
                            <Typography variant="subtitle1" fontWeight={700}>
                              {ch.name}
                            </Typography>
                            <Chip size="small" label={ch.provider.toUpperCase()} color="primary" variant="outlined" />
                            <Chip size="small" label={ch.enabled ? 'Enabled' : 'Disabled'} color={ch.enabled ? 'success' : 'default'} />
                          </Stack>
                          <Typography variant="caption" color="text.secondary" display="block" sx={{ mt: 0.5 }}>
                            Min severity: {ch.min_severity}
                            {ch.provider === 'ntfy' && ch.config.topic ? ` · ${ch.config.server_url || 'https://ntfy.sh'}/${ch.config.topic}` : ''}
                            {ch.provider === 'webhook' && ch.config.url ? ` · ${ch.config.url}` : ''}
                          </Typography>
                        </Box>
                        {canEdit && (
                          <Stack direction="row" spacing={0.5}>
                            <Tooltip title="Send test notification">
                              <IconButton size="small" color="primary" onClick={() => void handleTestChannel(ch)}>
                                <SendOutlinedIcon fontSize="small" />
                              </IconButton>
                            </Tooltip>
                            <IconButton size="small" onClick={() => openChannelModal(ch)}>
                              <EditOutlinedIcon fontSize="small" />
                            </IconButton>
                            <IconButton
                              size="small"
                              color="error"
                              onClick={() => void api.deleteAlertChannel(ch.id).then(loadAll)}
                            >
                              <DeleteOutlineIcon fontSize="small" />
                            </IconButton>
                          </Stack>
                        )}
                      </Stack>
                    </CardContent>
                  </Card>
                </Grid>
              ))
            )}
          </Grid>
        </Stack>
      )}

      {/* Channel Create/Edit Modal */}
      <Dialog open={chOpen} onClose={() => !savingCh && setChOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>{editingCh ? 'Edit Notification Channel' : 'Add Notification Channel'}</DialogTitle>
        <DialogContent>
          <Stack spacing={2} sx={{ mt: 1 }}>
            <TextField size="small" fullWidth label="Channel Name" value={chName} onChange={(e) => setChName(e.target.value)} />
            <Stack direction="row" spacing={1.5}>
              <FormControl size="small" fullWidth>
                <InputLabel>Provider</InputLabel>
                <Select
                  label="Provider"
                  value={chProvider}
                  onChange={(e) => setChProvider(e.target.value as 'discord' | 'pushover' | 'ntfy' | 'webhook')}
                >
                  <MenuItem value="discord">Discord Webhook</MenuItem>
                  <MenuItem value="pushover">Pushover</MenuItem>
                  <MenuItem value="ntfy">ntfy</MenuItem>
                  <MenuItem value="webhook">Generic HTTP Webhook</MenuItem>
                </Select>
              </FormControl>
              <FormControl size="small" fullWidth>
                <InputLabel>Minimum Severity</InputLabel>
                <Select
                  label="Minimum Severity"
                  value={chMinSev}
                  onChange={(e) => setChMinSev(e.target.value as 'info' | 'warning' | 'critical')}
                >
                  <MenuItem value="info">Info &amp; above</MenuItem>
                  <MenuItem value="warning">Warning &amp; Critical</MenuItem>
                  <MenuItem value="critical">Critical only</MenuItem>
                </Select>
              </FormControl>
            </Stack>

            {chProvider === 'discord' && (
              <>
                <TextField
                  size="small"
                  fullWidth
                  label="Discord Webhook URL"
                  type="password"
                  value={chCfg.webhook_url ?? ''}
                  onChange={(e) => setChCfg({ ...chCfg, webhook_url: e.target.value })}
                />
                <TextField
                  size="small"
                  fullWidth
                  label="Bot Username (optional)"
                  placeholder="wrtpulse"
                  value={chCfg.username ?? ''}
                  onChange={(e) => setChCfg({ ...chCfg, username: e.target.value })}
                />
              </>
            )}

            {chProvider === 'pushover' && (
              <>
                <TextField
                  size="small"
                  fullWidth
                  label="Application API Token"
                  type="password"
                  value={chCfg.app_token ?? ''}
                  onChange={(e) => setChCfg({ ...chCfg, app_token: e.target.value })}
                />
                <TextField
                  size="small"
                  fullWidth
                  label="User / Group Key"
                  type="password"
                  value={chCfg.user_key ?? ''}
                  onChange={(e) => setChCfg({ ...chCfg, user_key: e.target.value })}
                />
                <Stack direction="row" spacing={1.5}>
                  <TextField
                    size="small"
                    fullWidth
                    label="Sound (optional)"
                    value={chCfg.sound ?? ''}
                    onChange={(e) => setChCfg({ ...chCfg, sound: e.target.value })}
                  />
                  <TextField
                    size="small"
                    fullWidth
                    label="Device Name (optional)"
                    value={chCfg.device ?? ''}
                    onChange={(e) => setChCfg({ ...chCfg, device: e.target.value })}
                  />
                </Stack>
              </>
            )}

            {chProvider === 'ntfy' && (
              <>
                <TextField
                  size="small"
                  fullWidth
                  label="ntfy Server URL"
                  placeholder="https://ntfy.sh"
                  value={chCfg.server_url ?? 'https://ntfy.sh'}
                  onChange={(e) => setChCfg({ ...chCfg, server_url: e.target.value })}
                />
                <TextField
                  size="small"
                  fullWidth
                  label="Topic"
                  placeholder="wrtpulse-home-alerts"
                  value={chCfg.topic ?? ''}
                  onChange={(e) => setChCfg({ ...chCfg, topic: e.target.value })}
                />
                <TextField
                  size="small"
                  fullWidth
                  label="Auth Token (optional)"
                  type="password"
                  value={chCfg.auth_token ?? ''}
                  onChange={(e) => setChCfg({ ...chCfg, auth_token: e.target.value })}
                />
              </>
            )}

            {chProvider === 'webhook' && (
              <>
                <TextField
                  size="small"
                  fullWidth
                  label="Webhook URL"
                  value={chCfg.url ?? ''}
                  onChange={(e) => setChCfg({ ...chCfg, url: e.target.value })}
                />
                <TextField
                  size="small"
                  fullWidth
                  multiline
                  rows={3}
                  label="Custom Go-Template JSON Body (optional)"
                  placeholder='{"text":"[{{.Severity}}] {{.Title}}: {{.Summary}}"}'
                  value={chCfg.body_template ?? ''}
                  onChange={(e) => setChCfg({ ...chCfg, body_template: e.target.value })}
                />
              </>
            )}

            {/* Provider-specific Bot / App Icon Downloads */}
            {(() => {
              const iconMeta: Record<
                'discord' | 'pushover' | 'ntfy' | 'webhook',
                {
                  title: string;
                  hint: string;
                  round?: boolean;
                  files: { label: string; href: string; filename: string; preview: string }[];
                }
              > = {
                discord: {
                  title: 'Discord Webhook Avatar (Round PNG)',
                  hint: 'Discord requires PNG/JPG (SVG not supported) and crops avatars to a circle — 512×512 PNG pre-padded for round framing:',
                  round: true,
                  files: [
                    { label: 'Light PNG (512px)', href: '/brand/wrtpulse-discord-light.png', filename: 'wrtpulse-discord-light.png', preview: '/brand/wrtpulse-discord-light.png' },
                    { label: 'Dark PNG (512px)', href: '/brand/wrtpulse-discord-dark.png', filename: 'wrtpulse-discord-dark.png', preview: '/brand/wrtpulse-discord-dark.png' },
                  ],
                },
                pushover: {
                  title: 'Pushover Application Icon (72×72 PNG)',
                  hint: 'Pushover recommends a 72×72 PNG icon when registering your wrtpulse application:',
                  files: [
                    { label: 'Light PNG (72px)', href: '/brand/wrtpulse-pushover-light.png', filename: 'wrtpulse-pushover-light.png', preview: '/brand/wrtpulse-pushover-light.png' },
                    { label: 'Dark PNG (72px)', href: '/brand/wrtpulse-pushover-dark.png', filename: 'wrtpulse-pushover-dark.png', preview: '/brand/wrtpulse-pushover-dark.png' },
                  ],
                },
                ntfy: {
                  title: 'ntfy Notification Icon (256×256 PNG)',
                  hint: 'Use a 256×256 PNG icon for best compatibility across ntfy mobile and web clients:',
                  files: [
                    { label: 'Light PNG (256px)', href: '/brand/wrtpulse-icon-light-256.png', filename: 'wrtpulse-icon-light-256.png', preview: '/brand/wrtpulse-icon-light-256.png' },
                    { label: 'Dark PNG (256px)', href: '/brand/wrtpulse-icon-dark-256.png', filename: 'wrtpulse-icon-dark-256.png', preview: '/brand/wrtpulse-icon-dark-256.png' },
                  ],
                },
                webhook: {
                  title: 'Webhook / Bot Icons (PNG & SVG)',
                  hint: 'Download a 256×256 PNG or scalable SVG icon for Slack, Gotify, Home Assistant, or custom receivers:',
                  files: [
                    { label: 'Light PNG', href: '/brand/wrtpulse-icon-light-256.png', filename: 'wrtpulse-icon-light-256.png', preview: '/brand/wrtpulse-icon-light-256.png' },
                    { label: 'Dark PNG', href: '/brand/wrtpulse-icon-dark-256.png', filename: 'wrtpulse-icon-dark-256.png', preview: '/brand/wrtpulse-icon-dark-256.png' },
                    { label: 'Light SVG', href: '/brand/wrtpulse-icon-light.svg', filename: 'wrtpulse-icon-light.svg', preview: '/brand/wrtpulse-icon-light.svg' },
                    { label: 'Dark SVG', href: '/brand/wrtpulse-icon-dark.svg', filename: 'wrtpulse-icon-dark.svg', preview: '/brand/wrtpulse-icon-dark.svg' },
                  ],
                },
              };
              const meta = iconMeta[chProvider];
              return (
                <Box sx={{ p: 1.5, borderRadius: 2, border: 1, borderColor: 'divider', bgcolor: 'action.hover' }}>
                  <Typography variant="subtitle2" fontWeight={600}>
                    {meta.title}
                  </Typography>
                  <Typography variant="caption" color="text.secondary" display="block" sx={{ mb: 1.25 }}>
                    {meta.hint}
                  </Typography>
                  <Stack direction="row" spacing={1.5} flexWrap="wrap" useFlexGap alignItems="center">
                    {meta.files.map((f) => (
                      <Stack key={f.filename} direction="row" spacing={0.75} alignItems="center">
                        <Box
                          component="img"
                          src={f.preview}
                          alt={f.label}
                          sx={{
                            width: 28,
                            height: 28,
                            borderRadius: meta.round ? '50%' : 1,
                            display: 'block',
                          }}
                        />
                        <Button
                          size="small"
                          variant="outlined"
                          component="a"
                          href={f.href}
                          download={f.filename}
                          startIcon={<DownloadOutlinedIcon fontSize="small" />}
                        >
                          {f.label}
                        </Button>
                      </Stack>
                    ))}
                  </Stack>
                </Box>
              );
            })()}

            <FormControlLabel
              control={<Switch checked={chEnabled} onChange={(_, v) => setChEnabled(v)} />}
              label="Channel Enabled"
            />
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setChOpen(false)} disabled={savingCh}>
            Cancel
          </Button>
          <Button variant="contained" onClick={() => void handleSaveChannel()} disabled={savingCh || !chName.trim()}>
            {savingCh ? 'Saving…' : 'Save Channel'}
          </Button>
        </DialogActions>
      </Dialog>

      {/* Rule Create/Edit Modal */}
      <Dialog open={ruleOpen} onClose={() => !savingRule && setRuleOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>{editingRule ? 'Edit Alert Rule' : 'Create Alert Rule'}</DialogTitle>
        <DialogContent>
          <Stack spacing={2} sx={{ mt: 1 }}>
            <TextField size="small" fullWidth label="Rule Name" value={rName} onChange={(e) => setRName(e.target.value)} />
            <TextField size="small" fullWidth label="Description (optional)" value={rDesc} onChange={(e) => setRDesc(e.target.value)} />
            <Stack direction="row" spacing={1.5}>
              <FormControl size="small" fullWidth>
                <InputLabel>Category</InputLabel>
                <Select
                  label="Category"
                  value={rCategory}
                  onChange={(e) => {
                    const next = e.target.value as 'syslog' | 'wan' | 'node' | 'dhcp' | 'device';
                    setRCategory(next);
                    if (next === 'node' && rTrigger !== 'node_offline' && rTrigger !== 'node_high_utilization') {
                      setRTrigger('node_offline');
                    } else if (next === 'wan' && rTrigger !== 'wan_down' && rTrigger !== 'wan_degraded') {
                      setRTrigger('wan_down');
                    }
                  }}
                >
                  <MenuItem value="syslog">Syslog Query</MenuItem>
                  <MenuItem value="wan">WAN &amp; Latency</MenuItem>
                  <MenuItem value="node">OpenWRT Node Health</MenuItem>
                  <MenuItem value="dhcp">Rogue DHCP</MenuItem>
                  <MenuItem value="device">Connected Devices</MenuItem>
                </Select>
              </FormControl>
              <FormControl size="small" fullWidth>
                <InputLabel>Severity</InputLabel>
                <Select
                  label="Severity"
                  value={rSev}
                  onChange={(e) => setRSev(e.target.value as 'info' | 'warning' | 'critical')}
                >
                  <MenuItem value="info">Info</MenuItem>
                  <MenuItem value="warning">Warning</MenuItem>
                  <MenuItem value="critical">Critical</MenuItem>
                </Select>
              </FormControl>
            </Stack>

            {rCategory === 'syslog' && (
              <>
                <TextField size="small" fullWidth label="Search Text (FTS5)" value={rQuery} onChange={(e) => setRQuery(e.target.value)} />
                <Stack direction="row" spacing={1.5}>
                  <TextField size="small" fullWidth label="Daemon(s) (comma-separated)" value={rApp} onChange={(e) => setRApp(e.target.value)} />
                  <FormControl size="small" sx={{ minWidth: 160 }}>
                    <InputLabel>Max Severity</InputLabel>
                    <Select label="Max Severity" value={rSevMax} onChange={(e) => setRSevMax(e.target.value)}>
                      <MenuItem value="">Any</MenuItem>
                      <MenuItem value="3">Error / Crit (&lt;=3)</MenuItem>
                      <MenuItem value="4">Warning &amp; above (&lt;=4)</MenuItem>
                    </Select>
                  </FormControl>
                </Stack>
                <Stack direction="row" spacing={1.5} alignItems="center">
                  <TextField
                    size="small"
                    type="number"
                    label="Matches"
                    value={rThreshold}
                    onChange={(e) => setRThreshold(Math.max(1, Number(e.target.value)))}
                    sx={{ width: 110 }}
                  />
                  <TextField
                    size="small"
                    type="number"
                    label="Window (min)"
                    value={rWindowMin}
                    onChange={(e) => setRWindowMin(Math.max(1, Number(e.target.value)))}
                    sx={{ width: 120 }}
                  />
                  <Button
                    size="small"
                    variant="outlined"
                    onClick={() => void api.previewAlertRule(buildRuleCondition()).then(setPreview)}
                  >
                    Preview 24h Matches
                  </Button>
                </Stack>
                {preview && (
                  <Alert severity="info">
                    <strong>24h Preview:</strong> {preview.match_count} matching log(s) found.
                  </Alert>
                )}
              </>
            )}

            {rCategory === 'wan' && (
              <>
                <FormControl size="small" fullWidth>
                  <InputLabel>WAN Trigger</InputLabel>
                  <Select label="WAN Trigger" value={rTrigger} onChange={(e) => setRTrigger(e.target.value)}>
                    <MenuItem value="wan_down">WAN Down / All Probes Unreachable</MenuItem>
                    <MenuItem value="wan_degraded">WAN High Latency (&gt;120ms) or Loss (&gt;5%)</MenuItem>
                  </Select>
                </FormControl>
                <TextField
                  size="small"
                  type="number"
                  fullWidth
                  label="Consecutive Failed Checks Before Alerting (30s each)"
                  helperText={`Requires ${rConsecutiveChecks} consecutive 30s check${rConsecutiveChecks === 1 ? '' : 's'} (~${rConsecutiveChecks * 30}s) to avoid single-blip false alarms`}
                  value={rConsecutiveChecks}
                  onChange={(e) => setRConsecutiveChecks(Math.max(1, Math.min(20, Number(e.target.value))))}
                  inputProps={{ min: 1, max: 20, step: 1 }}
                />
              </>
            )}

            {rCategory === 'node' && (
              <>
                <FormControl size="small" fullWidth>
                  <InputLabel>Node Trigger</InputLabel>
                  <Select
                    label="Node Trigger"
                    value={rTrigger === 'node_high_utilization' ? 'node_high_utilization' : 'node_offline'}
                    onChange={(e) => setRTrigger(e.target.value)}
                  >
                    <MenuItem value="node_offline">Node Unreachable / Offline</MenuItem>
                    <MenuItem value="node_high_utilization">Node High Utilization (CPU, RAM, or Load)</MenuItem>
                  </Select>
                </FormControl>
                {rTrigger === 'node_high_utilization' && (
                  <Stack direction="row" spacing={1.5}>
                    <TextField
                      size="small"
                      type="number"
                      fullWidth
                      label="Max CPU (%)"
                      value={rMaxCpuPct}
                      onChange={(e) => setRMaxCpuPct(Math.max(1, Math.min(100, Number(e.target.value))))}
                      inputProps={{ min: 1, max: 100, step: 1 }}
                    />
                    <TextField
                      size="small"
                      type="number"
                      fullWidth
                      label="Max RAM (%)"
                      value={rMaxMemPct}
                      onChange={(e) => setRMaxMemPct(Math.max(1, Math.min(100, Number(e.target.value))))}
                      inputProps={{ min: 1, max: 100, step: 1 }}
                    />
                    <TextField
                      size="small"
                      type="number"
                      fullWidth
                      label="Max 1m Load"
                      value={rMaxLoad1m}
                      onChange={(e) => setRMaxLoad1m(Math.max(0.1, Number(e.target.value)))}
                      inputProps={{ min: 0.1, step: 0.1 }}
                    />
                  </Stack>
                )}
              </>
            )}

            <Stack direction="row" spacing={1.5} alignItems="center">
              <TextField
                size="small"
                type="number"
                label="Cooldown (min)"
                value={rCooldownMin}
                onChange={(e) => setRCooldownMin(Math.max(1, Number(e.target.value)))}
                sx={{ width: 150 }}
              />
              <FormControlLabel
                control={<Switch checked={rNotifyRecovery} onChange={(_, v) => setRNotifyRecovery(v)} />}
                label="Notify on Recovery"
              />
              <FormControlLabel
                control={<Switch checked={rEnabled} onChange={(_, v) => setREnabled(v)} />}
                label="Enabled"
              />
            </Stack>
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setRuleOpen(false)} disabled={savingRule}>
            Cancel
          </Button>
          <Button variant="contained" onClick={() => void handleSaveRule()} disabled={savingRule || !rName.trim()}>
            {savingRule ? 'Saving…' : 'Save Rule'}
          </Button>
        </DialogActions>
      </Dialog>
    </Stack>
  );
}
