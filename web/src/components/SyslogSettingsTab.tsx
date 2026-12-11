import { useCallback, useEffect, useState } from 'react';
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
  TextField,
  Typography,
} from '@mui/material';
import AddIcon from '@mui/icons-material/Add';
import DeleteOutlineIcon from '@mui/icons-material/DeleteOutline';
import EditOutlinedIcon from '@mui/icons-material/EditOutlined';
import ContentCopyOutlinedIcon from '@mui/icons-material/ContentCopyOutlined';
import SearchIcon from '@mui/icons-material/Search';
import NetworkCheckIcon from '@mui/icons-material/NetworkCheck';

import {
  api,
  ApiError,
  SyslogListenerStatus,
  SyslogSettings,
  SyslogSource,
  SyslogSourceInput,
} from '../api/client';

export function SyslogSettingsTab() {
  const [settings, setSettings] = useState<SyslogSettings | null>(null);
  const [listener, setListener] = useState<SyslogListenerStatus | null>(null);
  const [sources, setSources] = useState<SyslogSource[]>([]);
  const [availableBySrc, setAvailableBySrc] = useState<Record<string, string[]>>({});
  const [customPaths, setCustomPaths] = useState<Record<string, string>>({});
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);

  // Add / Edit External SSH Syslog Server dialog
  const [srcOpen, setSrcOpen] = useState(false);
  const [editingSrcId, setEditingSrcId] = useState<string | null>(null);
  const [srcForm, setSrcForm] = useState<SyslogSourceInput>({
    name: '',
    host: '',
    port: 22,
    username: 'root',
    auth_method: 'password',
    password: '',
    ssh_key: '',
    base_dir: '/var/log/openwrt',
    file_pattern: '{hostname}.log',
    poll_interval_sec: 10,
    enabled: true,
  });

  const openAddSource = () => {
    setEditingSrcId(null);
    setSrcForm({
      name: '',
      host: '',
      port: 22,
      username: 'root',
      auth_method: 'password',
      password: '',
      ssh_key: '',
      base_dir: '/var/log/openwrt',
      file_pattern: '{hostname}.log',
      poll_interval_sec: 10,
      enabled: true,
    });
    setSrcOpen(true);
  };

  const openEditSource = (src: SyslogSource) => {
    setEditingSrcId(src.id);
    setSrcForm({
      name: src.name,
      host: src.host,
      port: src.port || 22,
      username: src.username,
      auth_method: src.auth_method,
      password: '',
      ssh_key: '',
      base_dir: src.base_dir || '/var/log/openwrt',
      file_pattern: src.file_pattern || '{hostname}.log',
      poll_interval_sec: src.poll_interval_sec || 10,
      enabled: src.enabled,
    });
    setSrcOpen(true);
  };

  const load = useCallback(async () => {
    setError(null);
    try {
      const [cfg, ls, srcs] = await Promise.all([
        api.getSyslogSettings(),
        api.getSyslogListener(),
        api.listSyslogSources(),
      ]);
      setSettings(cfg);
      setListener(ls);
      setSources(srcs.sources);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to load syslog settings');
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const handleSaveSettings = async () => {
    if (!settings) return;
    setSaving(true);
    setError(null);
    setNotice(null);
    try {
      const saved = await api.updateSyslogSettings(settings);
      const ls = await api.getSyslogListener();
      setSettings(saved);
      setListener(ls);
      setNotice('Syslog listener, retention, and quiet-hours settings saved.');
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to save syslog settings');
    } finally {
      setSaving(false);
    }
  };

  const handleSaveSource = async () => {
    setSaving(true);
    setError(null);
    try {
      if (editingSrcId) {
        const updated = await api.updateSyslogSource(editingSrcId, srcForm);
        setSrcOpen(false);
        setNotice(`Updated external syslog server "${updated.name}".`);
      } else {
        const created = await api.createSyslogSource(srcForm);
        setSrcOpen(false);
        setNotice(`Added external syslog server "${created.name}". Click "Discover Node Files" to map OpenWRT node logs.`);
      }
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to save external syslog server');
    } finally {
      setSaving(false);
    }
  };

  const handleTestSource = async (src: SyslogSource) => {
    setError(null);
    setNotice(null);
    try {
      const res = await api.testSyslogSource(src.id);
      if (res.ok) {
        setNotice(`Connected to ${src.username}@${src.host}:${src.port} — found ${res.files.length} file(s) in ${src.base_dir}.`);
      } else {
        setError(`SSH test to ${src.username}@${src.host}:${src.port} failed: ${res.error || 'unknown error'}`);
      }
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'SSH test failed');
    }
  };

  const handleDiscoverFiles = async (src: SyslogSource) => {
    setError(null);
    setNotice(null);
    try {
      const res = await api.discoverSyslogSourceFiles(src.id);
      setAvailableBySrc((prev) => ({ ...prev, [src.id]: res.available_files }));
      setNotice(`Scanned ${src.base_dir}: found ${res.available_files.length} file(s).`);
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to discover log files');
    }
  };

  const handleSetNodeFile = async (sourceId: string, nodeId: string, filePath: string, status: 'matched' | 'excluded') => {
    setError(null);
    try {
      await api.setSyslogNodeFile(sourceId, nodeId, filePath, status);
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to update node log file');
    }
  };

  if (!settings) return null;

  return (
    <Stack spacing={2.5}>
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

      <Grid container spacing={2.5}>
        {/* Mode A: Direct Built-in Syslog Listener */}
        <Grid size={{ xs: 12, lg: 6 }}>
          <Card variant="outlined" sx={{ height: '100%' }}>
            <CardContent>
              <Stack spacing={2}>
                <Stack direction="row" justifyContent="space-between" alignItems="center">
                  <Typography variant="h6">Mode A — Direct Built-In Syslog Listener</Typography>
                  <Chip
                    size="small"
                    color={listener?.running ? 'success' : 'default'}
                    label={listener?.running ? `Listening :${listener.port}` : 'Disabled (Default)'}
                  />
                </Stack>
                <Typography variant="body2" color="text.secondary">
                  Off by default. When enabled, receives OpenWRT <code>logd</code> remote syslog directly over UDP/TCP (no extra router packages required).
                </Typography>

                <FormControlLabel
                  control={
                    <Switch
                      checked={settings.listener_enabled}
                      onChange={(_, v) => setSettings({ ...settings, listener_enabled: v })}
                    />
                  }
                  label="Enable Built-In Syslog Listener"
                />

                <Stack direction="row" spacing={2}>
                  <FormControlLabel
                    control={
                      <Switch
                        size="small"
                        checked={settings.listener_udp_enabled}
                        onChange={(_, v) => setSettings({ ...settings, listener_udp_enabled: v })}
                      />
                    }
                    label="UDP"
                  />
                  <FormControlLabel
                    control={
                      <Switch
                        size="small"
                        checked={settings.listener_tcp_enabled}
                        onChange={(_, v) => setSettings({ ...settings, listener_tcp_enabled: v })}
                      />
                    }
                    label="TCP"
                  />
                  <TextField
                    size="small"
                    type="number"
                    label="Port"
                    value={settings.listener_port}
                    onChange={(e) => setSettings({ ...settings, listener_port: Number(e.target.value) })}
                    sx={{ width: 110 }}
                  />
                  <TextField
                    size="small"
                    type="number"
                    label="Rate Limit /s"
                    value={settings.rate_limit_per_sec}
                    onChange={(e) => setSettings({ ...settings, rate_limit_per_sec: Number(e.target.value) })}
                    sx={{ width: 130 }}
                  />
                </Stack>

                {listener?.last_error && <Alert severity="error">{listener.last_error}</Alert>}

                {listener && (
                  <Box>
                    <Stack direction="row" justifyContent="space-between" alignItems="center" sx={{ mb: 0.5 }}>
                      <Typography variant="subtitle2">OpenWRT Remote Syslog Setup Helper (UCI)</Typography>
                      <Button
                        size="small"
                        startIcon={<ContentCopyOutlinedIcon />}
                        onClick={() => {
                          void navigator.clipboard.writeText(listener.openwrt_uci_snippet);
                          setNotice('Copied OpenWRT UCI syslog snippet');
                        }}
                      >
                        Copy
                      </Button>
                    </Stack>
                    <Box
                      component="pre"
                      sx={{ p: 1.25, bgcolor: 'action.hover', borderRadius: 1.5, fontSize: 11, overflowX: 'auto', m: 0 }}
                    >
                      {listener.openwrt_uci_snippet}
                    </Box>
                    <Typography variant="caption" color="text.secondary" display="block" sx={{ mt: 0.75 }}>
                      {listener.docker_port_note}
                    </Typography>
                  </Box>
                )}
              </Stack>
            </CardContent>
          </Card>
        </Grid>

        {/* Retention & Quiet Hours */}
        <Grid size={{ xs: 12, lg: 6 }}>
          <Card variant="outlined" sx={{ height: '100%' }}>
            <CardContent>
              <Stack spacing={2}>
                <Typography variant="h6">Log Retention &amp; Alert Quiet Hours</Typography>
                <Grid container spacing={1.5}>
                  <Grid size={{ xs: 6 }}>
                    <TextField
                      size="small"
                      fullWidth
                      type="number"
                      label="Retention Days"
                      helperText="Default 14 days"
                      value={settings.retention_days}
                      onChange={(e) => setSettings({ ...settings, retention_days: Number(e.target.value) })}
                    />
                  </Grid>
                  <Grid size={{ xs: 6 }}>
                    <TextField
                      size="small"
                      fullWidth
                      type="number"
                      label="Max Stored Rows"
                      helperText="Default 500,000 rows"
                      value={settings.max_rows}
                      onChange={(e) => setSettings({ ...settings, max_rows: Number(e.target.value) })}
                    />
                  </Grid>
                </Grid>

                <FormControlLabel
                  control={
                    <Switch
                      checked={settings.quiet_hours_enabled}
                      onChange={(_, v) => setSettings({ ...settings, quiet_hours_enabled: v })}
                    />
                  }
                  label="Enable Alert Quiet Hours (suppress non-critical notifications)"
                />

                {settings.quiet_hours_enabled && (
                  <Stack direction="row" spacing={1.5} alignItems="center" flexWrap="wrap" useFlexGap>
                    <TextField
                      size="small"
                      label="Start (HH:MM)"
                      value={settings.quiet_hours_start}
                      onChange={(e) => setSettings({ ...settings, quiet_hours_start: e.target.value })}
                      sx={{ width: 130 }}
                    />
                    <TextField
                      size="small"
                      label="End (HH:MM)"
                      value={settings.quiet_hours_end}
                      onChange={(e) => setSettings({ ...settings, quiet_hours_end: e.target.value })}
                      sx={{ width: 130 }}
                    />
                    <FormControlLabel
                      control={
                        <Switch
                          size="small"
                          checked={settings.quiet_allow_critical}
                          onChange={(_, v) => setSettings({ ...settings, quiet_allow_critical: v })}
                        />
                      }
                      label="Allow Critical alerts"
                    />
                  </Stack>
                )}

                <Box sx={{ display: 'flex', justifyContent: 'flex-end' }}>
                  <Button variant="contained" onClick={() => void handleSaveSettings()} disabled={saving}>
                    {saving ? 'Saving…' : 'Save Syslog & Retention Settings'}
                  </Button>
                </Box>
              </Stack>
            </CardContent>
          </Card>
        </Grid>

        {/* Mode B: External Linux Syslog Server Pull (SSH) */}
        <Grid size={{ xs: 12 }}>
          <Card variant="outlined">
            <CardContent>
              <Stack direction="row" justifyContent="space-between" alignItems="center" sx={{ mb: 1.5 }}>
                <Box>
                  <Typography variant="h6">Mode B — External Linux Syslog Server Pull (SSH)</Typography>
                  <Typography variant="body2" color="text.secondary">
                    Tail per-node OpenWRT log files from an existing <code>rsyslog</code>/<code>syslog-ng</code> server with rotation-safe inode + byte-offset checkpoints.
                  </Typography>
                </Box>
                <Button variant="contained" size="small" startIcon={<AddIcon />} onClick={openAddSource}>
                  Add Syslog Server
                </Button>
              </Stack>

              {sources.length === 0 ? (
                <Alert severity="info">
                  No external Linux syslog servers configured. Add one if your OpenWRT routers already forward logs to an existing <code>rsyslog</code> or <code>syslog-ng</code> host.
                </Alert>
              ) : (
                <Stack spacing={2}>
                  {sources.map((src) => {
                    const avail = availableBySrc[src.id] ?? [];
                    return (
                      <Card key={src.id} variant="outlined">
                        <CardContent>
                          <Stack direction="row" justifyContent="space-between" alignItems="center" flexWrap="wrap" gap={1} sx={{ mb: 1 }}>
                            <Stack direction="row" spacing={1} alignItems="center">
                              <Typography variant="subtitle1" fontWeight={700}>
                                {src.name}
                              </Typography>
                              <Chip size="small" variant="outlined" label={`${src.username}@${src.host}:${src.port}`} />
                              <Chip size="small" variant="outlined" label={src.base_dir} />
                              <Chip
                                size="small"
                                color={src.last_status === 'connected' ? 'success' : src.last_status === 'error' ? 'error' : 'default'}
                                label={src.last_status}
                              />
                            </Stack>
                            <Stack direction="row" spacing={1}>
                              <Button
                                size="small"
                                variant="outlined"
                                startIcon={<NetworkCheckIcon />}
                                onClick={() => void handleTestSource(src)}
                              >
                                Test SSH
                              </Button>
                              <Button
                                size="small"
                                variant="outlined"
                                startIcon={<SearchIcon />}
                                onClick={() => void handleDiscoverFiles(src)}
                              >
                                Discover Node Files
                              </Button>
                              <IconButton
                                size="small"
                                aria-label={`Edit ${src.name}`}
                                onClick={() => openEditSource(src)}
                              >
                                <EditOutlinedIcon fontSize="small" />
                              </IconButton>
                              <IconButton
                                size="small"
                                color="error"
                                onClick={() => void api.deleteSyslogSource(src.id).then(load)}
                              >
                                <DeleteOutlineIcon fontSize="small" />
                              </IconButton>
                            </Stack>
                          </Stack>

                          {src.last_error && (
                            <Alert severity="error" sx={{ mb: 1 }}>
                              {src.last_error}
                            </Alert>
                          )}

                          {(src.node_files ?? []).length > 0 && (
                            <Stack spacing={1} sx={{ mt: 1 }}>
                              {(src.node_files ?? []).map((nf) => {
                                const key = `${src.id}:${nf.node_id}`;
                                const val = customPaths[key] ?? nf.file_path;
                                return (
                                  <Stack
                                    key={nf.node_id}
                                    direction={{ xs: 'column', sm: 'row' }}
                                    spacing={1}
                                    alignItems={{ xs: 'stretch', sm: 'center' }}
                                  >
                                    <Typography variant="body2" fontWeight={600} sx={{ minWidth: 160 }}>
                                      {nf.node_name || nf.node_id}
                                    </Typography>
                                    <Chip
                                      size="small"
                                      color={nf.status === 'matched' ? 'success' : nf.status === 'needs_path' ? 'warning' : 'default'}
                                      label={nf.status === 'needs_path' ? 'Syslog file not found — specify path' : nf.status}
                                    />
                                    {avail.length > 0 && nf.status !== 'excluded' && (
                                      <FormControl size="small" sx={{ minWidth: 200 }}>
                                        <InputLabel>Pick discovered file</InputLabel>
                                        <Select
                                          label="Pick discovered file"
                                          value={avail.includes(val) ? val : ''}
                                          onChange={(e) => {
                                            const fp = e.target.value;
                                            setCustomPaths((p) => ({ ...p, [key]: fp }));
                                            void handleSetNodeFile(src.id, nf.node_id, fp, 'matched');
                                          }}
                                        >
                                          {avail.map((fp) => (
                                            <MenuItem key={fp} value={fp}>
                                              {fp}
                                            </MenuItem>
                                          ))}
                                        </Select>
                                      </FormControl>
                                    )}
                                    <TextField
                                      size="small"
                                      label="Remote log file path"
                                      value={val}
                                      onChange={(e) => setCustomPaths((p) => ({ ...p, [key]: e.target.value }))}
                                      sx={{ flexGrow: 1 }}
                                    />
                                    <Button
                                      size="small"
                                      variant="outlined"
                                      onClick={() => void handleSetNodeFile(src.id, nf.node_id, val, 'matched')}
                                      disabled={!val.trim()}
                                    >
                                      Save Path
                                    </Button>
                                    <Button
                                      size="small"
                                      color="inherit"
                                      onClick={() => void handleSetNodeFile(src.id, nf.node_id, '', 'excluded')}
                                    >
                                      Exclude
                                    </Button>
                                  </Stack>
                                );
                              })}
                            </Stack>
                          )}
                        </CardContent>
                      </Card>
                    );
                  })}
                </Stack>
              )}
            </CardContent>
          </Card>
        </Grid>
      </Grid>

      {/* Add / Edit External SSH Syslog Server Dialog */}
      <Dialog open={srcOpen} onClose={() => !saving && setSrcOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>{editingSrcId ? 'Edit External Linux Syslog Server (SSH)' : 'Add External Linux Syslog Server (SSH)'}</DialogTitle>
        <DialogContent>
          <Stack spacing={2} sx={{ mt: 1 }}>
            <TextField
              size="small"
              fullWidth
              label="Server Name"
              placeholder="rsyslog-vm"
              value={srcForm.name}
              onChange={(e) => setSrcForm({ ...srcForm, name: e.target.value })}
            />
            <Stack direction="row" spacing={1.5}>
              <TextField
                size="small"
                fullWidth
                label="Host / IP"
                value={srcForm.host}
                onChange={(e) => setSrcForm({ ...srcForm, host: e.target.value })}
              />
              <TextField
                size="small"
                type="number"
                label="SSH Port"
                value={srcForm.port}
                onChange={(e) => setSrcForm({ ...srcForm, port: Number(e.target.value) })}
                sx={{ width: 110 }}
              />
            </Stack>
            <Stack direction="row" spacing={1.5}>
              <TextField
                size="small"
                fullWidth
                label="SSH Username"
                value={srcForm.username}
                onChange={(e) => setSrcForm({ ...srcForm, username: e.target.value })}
              />
              <FormControl size="small" fullWidth>
                <InputLabel>Auth Method</InputLabel>
                <Select
                  label="Auth Method"
                  value={srcForm.auth_method}
                  onChange={(e) => setSrcForm({ ...srcForm, auth_method: e.target.value as 'password' | 'key' })}
                >
                  <MenuItem value="password">Password</MenuItem>
                  <MenuItem value="key">SSH Private Key</MenuItem>
                </Select>
              </FormControl>
            </Stack>
            {srcForm.auth_method === 'password' ? (
              <TextField
                size="small"
                fullWidth
                type="password"
                label="SSH Password"
                placeholder={editingSrcId ? 'Leave blank to keep existing password' : ''}
                value={srcForm.password ?? ''}
                onChange={(e) => setSrcForm({ ...srcForm, password: e.target.value })}
              />
            ) : (
              <TextField
                size="small"
                fullWidth
                multiline
                rows={4}
                label="SSH Private Key (PEM)"
                placeholder={editingSrcId ? 'Leave blank to keep existing SSH key' : ''}
                value={srcForm.ssh_key ?? ''}
                onChange={(e) => setSrcForm({ ...srcForm, ssh_key: e.target.value })}
              />
            )}
            <Stack direction="row" spacing={1.5}>
              <TextField
                size="small"
                fullWidth
                label="Base Log Directory"
                value={srcForm.base_dir}
                onChange={(e) => setSrcForm({ ...srcForm, base_dir: e.target.value })}
              />
              <TextField
                size="small"
                fullWidth
                label="Filename Pattern"
                value={srcForm.file_pattern}
                onChange={(e) => setSrcForm({ ...srcForm, file_pattern: e.target.value })}
              />
            </Stack>
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setSrcOpen(false)} disabled={saving}>
            Cancel
          </Button>
          <Button variant="contained" onClick={() => void handleSaveSource()} disabled={saving || !srcForm.host.trim()}>
            {saving ? 'Saving…' : editingSrcId ? 'Save Changes' : 'Add Server'}
          </Button>
        </DialogActions>
      </Dialog>
    </Stack>
  );
}
