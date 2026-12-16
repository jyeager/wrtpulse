import { useCallback, useEffect, useMemo, useState } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import {
  Alert,
  Box,
  Button,
  Card,
  CardContent,
  Checkbox,
  Chip,
  CircularProgress,
  FormControl,
  FormControlLabel,
  Grid2 as Grid,
  IconButton,
  InputLabel,
  MenuItem,
  Select,
  Snackbar,
  Stack,
  Switch,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  TableSortLabel,
  TextField,
  Tooltip,
  Typography,
  useTheme,
} from '@mui/material';
import RefreshIcon from '@mui/icons-material/Refresh';
import MergeTypeOutlinedIcon from '@mui/icons-material/MergeTypeOutlined';
import HubOutlinedIcon from '@mui/icons-material/HubOutlined';
import LoginOutlinedIcon from '@mui/icons-material/LoginOutlined';
import WifiOutlinedIcon from '@mui/icons-material/WifiOutlined';
import SettingsEthernetOutlinedIcon from '@mui/icons-material/SettingsEthernetOutlined';
import ClearAllOutlinedIcon from '@mui/icons-material/ClearAllOutlined';
import DevicesOtherOutlinedIcon from '@mui/icons-material/DevicesOtherOutlined';

import {
  api,
  ApiError,
  ConnectedDevice,
  DeviceMergeSuggestion,
  OpenWRTNode,
  VLAN,
  WirelessVIF,
} from '../api/client';
import { useAuth } from '../context/AuthContext';
import { DeviceDetailDrawer } from '../components/DeviceDetailDrawer';
import { buildVLANColorMap } from '../components/vlanColors';

const CATEGORIES = [
  'phone',
  'laptop',
  'desktop',
  'server',
  'iot',
  'camera',
  'tv',
  'printer',
  'gaming',
  'network',
  'other',
];

function formatRelative(iso: string): string {
  const diffSec = Math.max(0, Math.floor((Date.now() - new Date(iso).getTime()) / 1000));
  if (diffSec < 60) return 'just now';
  if (diffSec < 3600) return `${Math.floor(diffSec / 60)}m ago`;
  if (diffSec < 86400) return `${Math.floor(diffSec / 3600)}h ago`;
  return `${Math.floor(diffSec / 86400)}d ago`;
}

export function DevicesPage() {
  const { auth } = useAuth();
  const theme = useTheme();
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const canEdit = auth?.can_edit ?? false;

  // URL-synced multi-criteria filter & sort state
  const q = searchParams.get('q') ?? '';
  const statusFilter = searchParams.get('status') ?? '';
  const includeArchived = searchParams.get('include_archived') === '1';
  const archivedOnly = searchParams.get('archived_only') === '1';
  const connType = searchParams.get('connection_type') ?? '';
  const vlanFilter = searchParams.get('vlan_id') ?? '';
  const ssidFilter = searchParams.get('ssid') ?? '';
  const nodeFilter = searchParams.get('node_id') ?? '';
  const addrMode = searchParams.get('address_mode') ?? '';
  const categoryFilter = searchParams.get('category') ?? '';
  const randomizedOnly = searchParams.get('randomized_mac') === '1';
  const multiMacOnly = searchParams.get('multi_mac') === '1';
  const activeWindow = searchParams.get('last_seen_after') ?? '';
  const sortField = searchParams.get('sort') ?? 'last_seen';
  const sortOrder = (searchParams.get('order') === 'asc' ? 'asc' : 'desc') as 'asc' | 'desc';

  const [devices, setDevices] = useState<ConnectedDevice[]>([]);
  const [archivedCount, setArchivedCount] = useState(0);
  const [suggestions, setSuggestions] = useState<DeviceMergeSuggestion[]>([]);
  const [nodes, setNodes] = useState<OpenWRTNode[]>([]);
  const [vlans, setVlans] = useState<VLAN[]>([]);
  const [vifs, setVifs] = useState<WirelessVIF[]>([]);

  const [loading, setLoading] = useState(true);
  const [loadingMessage, setLoadingMessage] = useState('Loading device inventory…');
  const [syncing, setSyncing] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [toast, setToast] = useState<string | null>(null);

  const [selectedIDs, setSelectedIDs] = useState<string[]>([]);
  const deviceParam = searchParams.get('device');
  const [detailDeviceID, setDetailDeviceID] = useState<string | null>(deviceParam);

  useEffect(() => {
    if (deviceParam) {
      setDetailDeviceID(deviceParam);
    }
  }, [deviceParam]);

  const updateParam = (key: string, value: string) => {
    const next = new URLSearchParams(searchParams);
    if (!value) {
      next.delete(key);
    } else {
      next.set(key, value);
    }
    setSearchParams(next, { replace: true });
  };

  const clearFilters = () => {
    setSearchParams(new URLSearchParams(), { replace: true });
  };

  const handleSort = (field: string) => {
    const next = new URLSearchParams(searchParams);
    if (sortField === field) {
      next.set('order', sortOrder === 'asc' ? 'desc' : 'asc');
    } else {
      next.set('sort', field);
      next.set('order', field === 'last_seen' ? 'desc' : 'asc');
    }
    setSearchParams(next, { replace: true });
  };

  const loadMetadata = useCallback(async () => {
    try {
      const [nResp, vResp, wResp] = await Promise.all([
        api.listNodes(),
        api.listVLANs(),
        api.listWireless(),
      ]);
      setNodes(nResp.nodes);
      setVlans(vResp.vlans);
      setVifs(wResp.vifs);
    } catch {
      // non-fatal filter dropdown metadata
    }
  }, []);

  const loadDevices = useCallback(async () => {
    setLoading(true);
    setLoadingMessage('Loading connected devices from database…');
    setError(null);
    try {
      const devResp = await api.listDevices(searchParams);
      setDevices(devResp.devices);
      setArchivedCount(devResp.archived_count);
      // Fetch merge suggestions independently so they never block the main table.
      api
        .listMergeSuggestions()
        .then(setSuggestions)
        .catch(() => {});
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to load connected devices');
    } finally {
      setLoading(false);
    }
  }, [searchParams]);

  useEffect(() => {
    void loadMetadata();
  }, [loadMetadata]);

  useEffect(() => {
    void loadDevices();
  }, [loadDevices]);

  const uniqueVLANs = useMemo(() => {
    const map = new Map<number, string>();
    for (const v of vlans) {
      if (v.vlan_id > 0 && !map.has(v.vlan_id)) {
        map.set(v.vlan_id, v.name || `VLAN ${v.vlan_id}`);
      }
    }
    return Array.from(map.entries()).sort((a, b) => a[0] - b[0]);
  }, [vlans]);

  const vlanColorMap = useMemo(
    () => buildVLANColorMap(uniqueVLANs.map(([vid]) => vid), theme.palette.mode),
    [uniqueVLANs, theme.palette.mode],
  );

  const uniqueSSIDs = useMemo(() => {
    const set = new Set<string>();
    for (const v of vifs) {
      if (v.ssid && v.mode === 'ap') set.add(v.ssid);
    }
    return Array.from(set).sort();
  }, [vifs]);

  const onlineCount = useMemo(() => devices.filter((d) => d.status === 'online').length, [devices]);
  const offlineCount = useMemo(() => devices.filter((d) => d.status === 'offline').length, [devices]);

  const hasFilters = Array.from(searchParams.keys()).length > 0;

  const handleSyncNow = async () => {
    setSyncing(true);
    setError(null);
    try {
      const res = await api.syncDevices();
      await loadDevices();
      setToast(`Synced ${res.nodes_polled} node(s): ${res.active_clients} active client(s)`);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Device sync failed');
    } finally {
      setSyncing(false);
    }
  };

  const toggleSelect = (id: string) => {
    setSelectedIDs((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]));
  };

  const handleMergeSelected = async () => {
    if (selectedIDs.length < 2) return;
    const [target, ...sources] = selectedIDs;
    try {
      await api.mergeDevices(target, sources);
      setSelectedIDs([]);
      await loadDevices();
      setToast(`Merged ${selectedIDs.length} devices into one logical device`);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Merge failed');
    }
  };

  const handleAcceptSuggestion = async (s: DeviceMergeSuggestion) => {
    try {
      await api.mergeDevices(s.device_a_id, [s.device_b_id]);
      await loadDevices();
      setToast(`Merged ${s.device_a_name} and ${s.device_b_name}`);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Merge failed');
    }
  };

  const handleDismissSuggestion = async (id: string) => {
    try {
      await api.dismissMergeSuggestion(id);
      setSuggestions((prev) => prev.filter((s) => s.id !== id));
    } catch {
      // ignore
    }
  };

  return (
    <Stack spacing={2.5}>
      {/* Header */}
      <Stack
        direction={{ xs: 'column', sm: 'row' }}
        alignItems={{ xs: 'flex-start', sm: 'center' }}
        justifyContent="space-between"
        spacing={1.5}
      >
        <Box>
          <Typography variant="h5" fontWeight={700}>
            Connected Devices
          </Typography>
          <Stack direction="row" spacing={1} sx={{ mt: 0.75 }} flexWrap="wrap" useFlexGap>
            <Chip size="small" color="success" label={`${onlineCount} Online`} />
            <Chip size="small" label={`${offlineCount} Offline`} variant="outlined" />
            <Chip size="small" color="warning" label={`${archivedCount} Archived`} variant="outlined" />
          </Stack>
        </Box>

        <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap" useFlexGap>
          <FormControlLabel
            control={
              <Switch
                size="small"
                checked={includeArchived || archivedOnly}
                onChange={(e) => {
                  const next = new URLSearchParams(searchParams);
                  if (e.target.checked) {
                    next.set('include_archived', '1');
                  } else {
                    next.delete('include_archived');
                    next.delete('archived_only');
                  }
                  setSearchParams(next, { replace: true });
                }}
              />
            }
            label={`Show Archived (${archivedCount})`}
          />
          {canEdit && (
            <Button
              variant="contained"
              size="small"
              startIcon={<RefreshIcon />}
              onClick={handleSyncNow}
              disabled={syncing}
            >
              {syncing ? 'Syncing…' : 'Sync Now'}
            </Button>
          )}
        </Stack>
      </Stack>

      {error && (
        <Alert severity="error" onClose={() => setError(null)}>
          {error}
        </Alert>
      )}

      {syncing && (
        <Alert severity="info" icon={<CircularProgress size={18} />}>
          Syncing wireless stations, bridge FDB, ARP neighbors, and DHCP leases across {nodes.length || 'your'} OpenWRT node(s)…
        </Alert>
      )}

      {/* Safe Merge Suggestions */}
      {canEdit && suggestions.length > 0 && (
        <Stack spacing={1}>
          {suggestions.slice(0, 3).map((s) => (
            <Alert
              key={s.id}
              severity="info"
              icon={<MergeTypeOutlinedIcon />}
              action={
                <Stack direction="row" spacing={1}>
                  <Button size="small" variant="contained" onClick={() => handleAcceptSuggestion(s)}>
                    Merge
                  </Button>
                  <Button size="small" color="inherit" onClick={() => handleDismissSuggestion(s.id)}>
                    Dismiss
                  </Button>
                </Stack>
              }
            >
              <strong>Suggested Merge:</strong> {s.device_a_name} + {s.device_b_name} — {s.reason}
            </Alert>
          ))}
        </Stack>
      )}

      {/* Multi-Criteria Search & Filter Bar */}
      <Card variant="outlined">
        <CardContent sx={{ py: 1.75, '&:last-child': { pb: 1.75 } }}>
          <Stack spacing={1.5}>
            <Grid container spacing={1.25} alignItems="center">
              <Grid size={{ xs: 12, md: 4 }}>
                <TextField
                  size="small"
                  fullWidth
                  label="Search name, MAC, IP, vendor, SSID, notes"
                  value={q}
                  onChange={(e) => updateParam('q', e.target.value)}
                />
              </Grid>
              <Grid size={{ xs: 6, sm: 4, md: 2 }}>
                <FormControl size="small" fullWidth>
                  <InputLabel>Status</InputLabel>
                  <Select
                    label="Status"
                    value={archivedOnly ? 'archived_only' : statusFilter}
                    onChange={(e) => {
                      const val = e.target.value;
                      const next = new URLSearchParams(searchParams);
                      if (val === 'archived_only') {
                        next.set('archived_only', '1');
                        next.delete('status');
                      } else {
                        next.delete('archived_only');
                        if (val) next.set('status', val);
                        else next.delete('status');
                      }
                      setSearchParams(next, { replace: true });
                    }}
                  >
                    <MenuItem value="">All Active</MenuItem>
                    <MenuItem value="online">Online</MenuItem>
                    <MenuItem value="offline">Offline</MenuItem>
                    <MenuItem value="archived_only">Archived Only</MenuItem>
                  </Select>
                </FormControl>
              </Grid>
              <Grid size={{ xs: 6, sm: 4, md: 2 }}>
                <FormControl size="small" fullWidth>
                  <InputLabel>Connection</InputLabel>
                  <Select
                    label="Connection"
                    value={connType}
                    onChange={(e) => updateParam('connection_type', e.target.value)}
                  >
                    <MenuItem value="">All</MenuItem>
                    <MenuItem value="wireless">Wireless</MenuItem>
                    <MenuItem value="wired">Wired</MenuItem>
                  </Select>
                </FormControl>
              </Grid>
              <Grid size={{ xs: 6, sm: 4, md: 2 }}>
                <FormControl size="small" fullWidth>
                  <InputLabel>VLAN</InputLabel>
                  <Select label="VLAN" value={vlanFilter} onChange={(e) => updateParam('vlan_id', e.target.value)}>
                    <MenuItem value="">All VLANs</MenuItem>
                    {uniqueVLANs.map(([vid, name]) => (
                      <MenuItem key={vid} value={String(vid)}>
                        VLAN {vid} ({name})
                      </MenuItem>
                    ))}
                  </Select>
                </FormControl>
              </Grid>
              <Grid size={{ xs: 6, sm: 4, md: 2 }}>
                <FormControl size="small" fullWidth>
                  <InputLabel>OpenWRT Node</InputLabel>
                  <Select label="OpenWRT Node" value={nodeFilter} onChange={(e) => updateParam('node_id', e.target.value)}>
                    <MenuItem value="">All Nodes</MenuItem>
                    {nodes.map((n) => (
                      <MenuItem key={n.id} value={n.id}>
                        {n.display_name}
                      </MenuItem>
                    ))}
                  </Select>
                </FormControl>
              </Grid>
              <Grid size={{ xs: 6, sm: 4, md: 3 }}>
                <FormControl size="small" fullWidth>
                  <InputLabel>Wi-Fi SSID</InputLabel>
                  <Select label="Wi-Fi SSID" value={ssidFilter} onChange={(e) => updateParam('ssid', e.target.value)}>
                    <MenuItem value="">All SSIDs</MenuItem>
                    {uniqueSSIDs.map((s) => (
                      <MenuItem key={s} value={s}>
                        {s}
                      </MenuItem>
                    ))}
                  </Select>
                </FormControl>
              </Grid>
              <Grid size={{ xs: 6, sm: 4, md: 3 }}>
                <FormControl size="small" fullWidth>
                  <InputLabel>Addressing</InputLabel>
                  <Select label="Addressing" value={addrMode} onChange={(e) => updateParam('address_mode', e.target.value)}>
                    <MenuItem value="">All</MenuItem>
                    <MenuItem value="dhcp_dynamic">DHCP Dynamic</MenuItem>
                    <MenuItem value="dhcp_static">DHCP Static</MenuItem>
                    <MenuItem value="static_manual">Static IP</MenuItem>
                    <MenuItem value="external_dhcp">External DHCP</MenuItem>
                  </Select>
                </FormControl>
              </Grid>
              <Grid size={{ xs: 6, sm: 4, md: 3 }}>
                <FormControl size="small" fullWidth>
                  <InputLabel>Category</InputLabel>
                  <Select label="Category" value={categoryFilter} onChange={(e) => updateParam('category', e.target.value)}>
                    <MenuItem value="">All Categories</MenuItem>
                    {CATEGORIES.map((c) => (
                      <MenuItem key={c} value={c}>
                        {c.charAt(0).toUpperCase() + c.slice(1)}
                      </MenuItem>
                    ))}
                  </Select>
                </FormControl>
              </Grid>
              <Grid size={{ xs: 6, sm: 4, md: 3 }}>
                <FormControl size="small" fullWidth>
                  <InputLabel>Activity Window</InputLabel>
                  <Select
                    label="Activity Window"
                    value={activeWindow}
                    onChange={(e) => updateParam('last_seen_after', e.target.value)}
                  >
                    <MenuItem value="">Any time</MenuItem>
                    <MenuItem value="1h">Active last 1h</MenuItem>
                    <MenuItem value="24h">Active last 24h</MenuItem>
                    <MenuItem value="7d">Active last 7d</MenuItem>
                    <MenuItem value="30d">Active last 30d</MenuItem>
                  </Select>
                </FormControl>
              </Grid>
            </Grid>

            <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap" useFlexGap>
              <Chip
                size="small"
                label="Randomized MACs"
                color={randomizedOnly ? 'warning' : 'default'}
                variant={randomizedOnly ? 'filled' : 'outlined'}
                onClick={() => updateParam('randomized_mac', randomizedOnly ? '' : '1')}
              />
              <Chip
                size="small"
                label="Multi-MAC Devices"
                color={multiMacOnly ? 'primary' : 'default'}
                variant={multiMacOnly ? 'filled' : 'outlined'}
                onClick={() => updateParam('multi_mac', multiMacOnly ? '' : '1')}
              />
              {hasFilters && (
                <Button size="small" startIcon={<ClearAllOutlinedIcon />} onClick={clearFilters}>
                  Clear Filters
                </Button>
              )}
            </Stack>
          </Stack>
        </CardContent>
      </Card>

      {/* Multi-Select Merge Toolbar */}
      {canEdit && selectedIDs.length >= 2 && (
        <Alert
          severity="info"
          action={
            <Stack direction="row" spacing={1}>
              <Button size="small" variant="contained" startIcon={<MergeTypeOutlinedIcon />} onClick={handleMergeSelected}>
                Merge {selectedIDs.length} Devices
              </Button>
              <Button size="small" color="inherit" onClick={() => setSelectedIDs([])}>
                Cancel
              </Button>
            </Stack>
          }
        >
          <strong>{selectedIDs.length} devices selected.</strong> Merge them into a single logical device (preserving all MACs, IPs, and earliest first-seen timestamp).
        </Alert>
      )}

      {/* Devices Table */}
      <Card variant="outlined">
        {loading ? (
          <Stack alignItems="center" justifyContent="center" spacing={1.5} sx={{ py: 6 }}>
            <CircularProgress size={32} />
            <Typography variant="body2" color="text.secondary">
              {loadingMessage}
            </Typography>
          </Stack>
        ) : devices.length === 0 ? (
          <CardContent sx={{ textAlign: 'center', py: 6 }}>
            <DevicesOtherOutlinedIcon sx={{ fontSize: 44, color: 'text.secondary', mb: 1 }} />
            <Typography variant="h6" gutterBottom>
              No matching devices
            </Typography>
            <Typography variant="body2" color="text.secondary">
              {hasFilters
                ? 'Try adjusting or clearing your active filters.'
                : 'Click Sync Now to discover connected wired and wireless clients across your OpenWRT nodes.'}
            </Typography>
          </CardContent>
        ) : (
          <TableContainer>
            <Table size="small" sx={{ minWidth: 860 }}>
              <TableHead>
                <TableRow>
                  {canEdit && <TableCell padding="checkbox" />}
                  <TableCell sortDirection={sortField === 'name' ? sortOrder : false}>
                    <TableSortLabel active={sortField === 'name'} direction={sortField === 'name' ? sortOrder : 'asc'} onClick={() => handleSort('name')}>
                      Device
                    </TableSortLabel>
                  </TableCell>
                  <TableCell sortDirection={sortField === 'status' ? sortOrder : false}>
                    <TableSortLabel active={sortField === 'status'} direction={sortField === 'status' ? sortOrder : 'asc'} onClick={() => handleSort('status')}>
                      Status
                    </TableSortLabel>
                  </TableCell>
                  <TableCell sortDirection={sortField === 'connection' ? sortOrder : false}>
                    <TableSortLabel active={sortField === 'connection'} direction={sortField === 'connection' ? sortOrder : 'asc'} onClick={() => handleSort('connection')}>
                      Connection &amp; Attachment
                    </TableSortLabel>
                  </TableCell>
                  <TableCell sortDirection={sortField === 'ip' ? sortOrder : false}>
                    <TableSortLabel active={sortField === 'ip'} direction={sortField === 'ip' ? sortOrder : 'asc'} onClick={() => handleSort('ip')}>
                      IP Address(es)
                    </TableSortLabel>
                  </TableCell>
                  <TableCell sortDirection={sortField === 'vlan' ? sortOrder : false}>
                    <TableSortLabel active={sortField === 'vlan'} direction={sortField === 'vlan' ? sortOrder : 'asc'} onClick={() => handleSort('vlan')}>
                      VLAN
                    </TableSortLabel>
                  </TableCell>
                  <TableCell sortDirection={sortField === 'vendor' ? sortOrder : false}>
                    <TableSortLabel active={sortField === 'vendor'} direction={sortField === 'vendor' ? sortOrder : 'asc'} onClick={() => handleSort('vendor')}>
                      Vendor / MAC
                    </TableSortLabel>
                  </TableCell>
                  <TableCell sortDirection={sortField === 'last_seen' ? sortOrder : false}>
                    <TableSortLabel active={sortField === 'last_seen'} direction={sortField === 'last_seen' ? sortOrder : 'desc'} onClick={() => handleSort('last_seen')}>
                      Last Active
                    </TableSortLabel>
                  </TableCell>
                  <TableCell align="right">Path</TableCell>
                </TableRow>
              </TableHead>
              <TableBody>
                {devices.map((d) => {
                  const primaryIf = d.interfaces.find((i) => i.status === 'online') ?? d.interfaces[0];
                  const ips = d.interfaces.flatMap((i) => i.addresses.map((a) => a.ip_address));
                  const vlanIDs = Array.from(new Set(d.interfaces.map((i) => i.vlan_id).filter((v): v is number => Boolean(v))));
                  const hasWiFi = d.interfaces.some((i) => i.connection_type === 'wireless');
                  const hasWired = d.interfaces.some((i) => i.connection_type === 'wired');

                  return (
                    <TableRow
                      key={d.id}
                      hover
                      onClick={() => setDetailDeviceID(d.id)}
                      sx={{ cursor: 'pointer' }}
                    >
                      {canEdit && (
                        <TableCell padding="checkbox" onClick={(e) => e.stopPropagation()}>
                          <Checkbox
                            size="small"
                            checked={selectedIDs.includes(d.id)}
                            onChange={() => toggleSelect(d.id)}
                          />
                        </TableCell>
                      )}
                      <TableCell>
                        <Typography variant="body2" fontWeight={600}>
                          {d.display_name}
                        </Typography>
                        <Stack direction="row" spacing={0.5} sx={{ mt: 0.25 }}>
                          {d.category && d.category !== 'other' && (
                            <Chip size="small" label={d.category} variant="outlined" sx={{ height: 18, fontSize: 10 }} />
                          )}
                          {d.interfaces.length > 1 && (
                            <Chip size="small" label={`${d.interfaces.length} MACs`} color="primary" variant="outlined" sx={{ height: 18, fontSize: 10 }} />
                          )}
                        </Stack>
                      </TableCell>
                      <TableCell>
                        <Chip
                          size="small"
                          label={d.status}
                          color={d.status === 'online' ? 'success' : d.status === 'archived' ? 'warning' : 'default'}
                        />
                      </TableCell>
                      <TableCell>
                        <Stack direction="row" alignItems="center" spacing={0.75}>
                          {hasWiFi && <WifiOutlinedIcon fontSize="small" color="primary" />}
                          {hasWired && <SettingsEthernetOutlinedIcon fontSize="small" color="action" />}
                          <Box>
                            <Typography variant="body2">
                              {primaryIf?.node_name || '—'}
                              {primaryIf?.ssid ? ` · ${primaryIf.ssid}` : ''}
                            </Typography>
                            <Typography variant="caption" color="text.secondary">
                              {primaryIf?.connection_type === 'wireless'
                                ? `${primaryIf.band || 'Wi-Fi'}${primaryIf.signal_dbm ? ` · ${primaryIf.signal_dbm} dBm` : ''}`
                                : primaryIf?.interface_name || primaryIf?.connection_type || '—'}
                            </Typography>
                          </Box>
                        </Stack>
                      </TableCell>
                      <TableCell sx={{ fontFamily: 'monospace', fontSize: 12 }}>
                        {ips.length > 0 ? ips.slice(0, 2).join(', ') : '—'}
                        {ips.length > 2 ? ` +${ips.length - 2}` : ''}
                      </TableCell>
                      <TableCell>
                        <Stack direction="row" spacing={0.5} flexWrap="wrap" useFlexGap>
                          {vlanIDs.length === 0 ? (
                            <Typography variant="caption" color="text.secondary">—</Typography>
                          ) : (
                            vlanIDs.map((vid) => {
                              const c = vlanColorMap.get(vid) ?? theme.palette.primary.main;
                              return (
                                <Chip
                                  key={vid}
                                  size="small"
                                  label={`VLAN ${vid}`}
                                  variant="outlined"
                                  sx={{ borderColor: c, color: c, height: 22 }}
                                />
                              );
                            })
                          )}
                        </Stack>
                      </TableCell>
                      <TableCell>
                        {primaryIf?.is_randomized_mac ? (
                          <Chip size="small" label="Randomized" color="warning" variant="outlined" sx={{ height: 20, fontSize: 11 }} />
                        ) : (
                          <Typography variant="body2" noWrap sx={{ maxWidth: 160 }}>
                            {primaryIf?.oui_vendor || 'Unknown'}
                          </Typography>
                        )}
                        <Typography variant="caption" fontFamily="monospace" color="text.secondary" display="block">
                          {primaryIf?.mac || '—'}
                        </Typography>
                      </TableCell>
                      <TableCell sx={{ whiteSpace: 'nowrap' }}>
                        <Tooltip title={new Date(d.last_seen_at).toLocaleString()}>
                          <span>{formatRelative(d.last_seen_at)}</span>
                        </Tooltip>
                      </TableCell>
                      <TableCell align="right" sx={{ whiteSpace: 'nowrap' }} onClick={(e) => e.stopPropagation()}>
                        {d.management_url && (
                          <Tooltip title={`Open login (${d.management_url})`}>
                            <IconButton
                              size="small"
                              color="primary"
                              component="a"
                              href={d.management_url}
                              target="_blank"
                              rel="noopener noreferrer"
                              aria-label={`Login to ${d.display_name}`}
                            >
                              <LoginOutlinedIcon fontSize="small" />
                            </IconButton>
                          </Tooltip>
                        )}
                        <Tooltip title="Highlight WAN Path on Topology">
                          <IconButton
                            size="small"
                            onClick={() => navigate(`/topology?highlightDevice=${encodeURIComponent(d.id)}`)}
                          >
                            <HubOutlinedIcon fontSize="small" />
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
      </Card>

      <DeviceDetailDrawer
        deviceId={detailDeviceID}
        vlanColorMap={vlanColorMap}
        onClose={() => {
          setDetailDeviceID(null);
          if (searchParams.has('device')) {
            const next = new URLSearchParams(searchParams);
            next.delete('device');
            setSearchParams(next, { replace: true });
          }
        }}
        onChanged={() => {
          void loadDevices();
        }}
      />

      <Snackbar open={!!toast} autoHideDuration={3500} onClose={() => setToast(null)} message={toast} />
    </Stack>
  );
}
