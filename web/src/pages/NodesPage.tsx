import { useCallback, useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import {
  Alert,
  Box,
  Button,
  Card,
  CardContent,
  Checkbox,
  Chip,
  CircularProgress,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormControlLabel,
  IconButton,
  Paper,
  Snackbar,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Tooltip,
  Typography,
  useMediaQuery,
  useTheme,
} from '@mui/material';
import AddIcon from '@mui/icons-material/Add';
import EditOutlinedIcon from '@mui/icons-material/EditOutlined';
import DeleteOutlineIcon from '@mui/icons-material/DeleteOutline';
import KeyOutlinedIcon from '@mui/icons-material/KeyOutlined';
import LockOutlinedIcon from '@mui/icons-material/LockOutlined';
import RefreshIcon from '@mui/icons-material/Refresh';
import NetworkCheckIcon from '@mui/icons-material/NetworkCheck';
import SpeedIcon from '@mui/icons-material/Speed';
import ArticleOutlinedIcon from '@mui/icons-material/ArticleOutlined';
import WarningAmberOutlinedIcon from '@mui/icons-material/WarningAmberOutlined';
import LoginOutlinedIcon from '@mui/icons-material/LoginOutlined';
import SystemUpdateAltOutlinedIcon from '@mui/icons-material/SystemUpdateAltOutlined';

import { api, FirmwareStatusResponse, NodeFirmwareStatus, NodeHealthSummary, NodeInput, NodeLogCounts, OpenWRTNode } from '../api/client';
import { NodeDialog } from '../components/NodeDialog';
import { NodeMetricsDrawer } from '../components/NodeMetricsDrawer';
import { useAuth } from '../context/AuthContext';

function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 B';
  if (bytes >= 1_073_741_824) return `${(bytes / 1_073_741_824).toFixed(2)} GB`;
  if (bytes >= 1_048_576) return `${(bytes / 1_048_576).toFixed(0)} MB`;
  if (bytes >= 1024) return `${(bytes / 1024).toFixed(0)} KB`;
  return `${Math.round(bytes)} B`;
}

function formatUptime(sec: number): string {
  if (!Number.isFinite(sec) || sec <= 0) return '—';
  const d = Math.floor(sec / 86400);
  const h = Math.floor((sec % 86400) / 3600);
  const m = Math.floor((sec % 3600) / 60);
  if (d > 0) return `${d}d ${h}h`;
  if (h > 0) return `${h}h ${m}m`;
  return `${m}m`;
}

export function NodesPage() {
  const theme = useTheme();
  const navigate = useNavigate();
  const isMobile = useMediaQuery(theme.breakpoints.down('md'));
  const { auth } = useAuth();
  const canEdit = auth?.can_edit ?? false;

  const [nodes, setNodes] = useState<OpenWRTNode[]>([]);
  const [logCounts, setLogCounts] = useState<Record<string, NodeLogCounts>>({});
  const [healthByNode, setHealthByNode] = useState<Record<string, NodeHealthSummary>>({});
  const [fwStatus, setFwStatus] = useState<FirmwareStatusResponse | null>(null);
  const [fwByNode, setFwByNode] = useState<Record<string, NodeFirmwareStatus>>({});
  const [checkingFw, setCheckingFw] = useState(false);
  const [loading, setLoading] = useState(true);
  const [busyId, setBusyId] = useState<string | null>(null);
  const [scanningAll, setScanningAll] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [dialogOpen, setDialogOpen] = useState(false);
  const [editing, setEditing] = useState<OpenWRTNode | null>(null);
  const [metricsNodeID, setMetricsNodeID] = useState<string | null>(null);
  const [snack, setSnack] = useState<string | null>(null);

  // Explicit user-confirmed conntrack accounting enablement modal (PRD 0001 + PRD 0002).
  const [conntrackNode, setConntrackNode] = useState<OpenWRTNode | null>(null);
  const [persistSysctl, setPersistSysctl] = useState(true);
  const [enablingConntrack, setEnablingConntrack] = useState(false);

  const loadNodes = useCallback(async () => {
    try {
      setError(null);
      const [data, sum, ov, fw] = await Promise.all([
        api.listNodes(),
        api.getLogsSummary(24).catch(() => null),
        api.getMetricsOverview('1h').catch(() => null),
        api.getFirmwareStatus().catch(() => null),
      ]);
      setNodes(data.nodes);
      if (fw) {
        setFwStatus(fw);
        const fMap: Record<string, NodeFirmwareStatus> = {};
        for (const item of fw.nodes ?? []) {
          fMap[item.node_id] = item;
        }
        setFwByNode(fMap);
      }
      if (sum && Array.isArray(sum.by_node)) {
        const map: Record<string, NodeLogCounts> = {};
        for (const c of sum.by_node) {
          if (c.node_id) map[c.node_id] = c;
        }
        setLogCounts(map);
      }
      if (ov && Array.isArray(ov.node_health)) {
        const hMap: Record<string, NodeHealthSummary> = {};
        for (const h of ov.node_health) {
          if (h.node_id) hMap[h.node_id] = h;
        }
        setHealthByNode(hMap);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load nodes');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadNodes();
    const timer = window.setInterval(() => {
      void loadNodes();
    }, 30_000);
    return () => window.clearInterval(timer);
  }, [loadNodes]);

  const renderNodeHealth = (nodeID: string) => {
    const h = healthByNode[nodeID];
    if (!h || !h.has_metrics) {
      return (
        <Typography variant="caption" color="text.secondary">
          No telemetry yet
        </Typography>
      );
    }
    const loadColor = h.load_1m >= 4 ? 'error.main' : h.load_1m >= 2 ? 'warning.main' : 'text.primary';
    const cpuColor = h.cpu_pct >= 90 ? 'error.main' : h.cpu_pct >= 75 ? 'warning.main' : 'text.primary';
    const memColor = h.mem_used_pct >= 90 ? 'error.main' : h.mem_used_pct >= 80 ? 'warning.main' : 'text.primary';
    return (
      <Stack
        spacing={0.25}
        onClick={() => setMetricsNodeID(nodeID)}
        sx={{ cursor: 'pointer', '&:hover': { opacity: 0.85 } }}
      >
        <Stack direction="row" spacing={1.25} flexWrap="wrap" useFlexGap>
          <Typography variant="caption" fontFamily="monospace" sx={{ color: loadColor }}>
            Load {h.load_1m.toFixed(2)}/{h.load_5m.toFixed(2)}/{h.load_15m.toFixed(2)}
          </Typography>
          <Typography variant="caption" fontFamily="monospace" sx={{ color: cpuColor }}>
            CPU {h.cpu_pct.toFixed(0)}%
          </Typography>
          <Tooltip
            title={
              h.mem_total_bytes > 0
                ? `${formatBytes(h.mem_used_bytes)} / ${formatBytes(h.mem_total_bytes)}`
                : ''
            }
          >
            <Typography variant="caption" fontFamily="monospace" sx={{ color: memColor }}>
              RAM {h.mem_total_bytes > 0 ? `${h.mem_used_pct.toFixed(0)}%` : '—'}
            </Typography>
          </Tooltip>
        </Stack>
        <Stack direction="row" spacing={1.25} flexWrap="wrap" useFlexGap>
          {h.temp_c && h.temp_c > 0 ? (
            <Typography variant="caption" fontFamily="monospace" color="text.secondary">
              {h.temp_c.toFixed(1)}°C
            </Typography>
          ) : null}
          <Typography variant="caption" color="text.secondary">
            {h.clients_wifi}W / {h.clients_wired}E clients
          </Typography>
          <Typography variant="caption" color="text.secondary">
            Up {formatUptime(h.uptime_sec)}
          </Typography>
        </Stack>
      </Stack>
    );
  };

  const handleSave = async (input: NodeInput) => {
    if (editing) {
      await api.updateNode(editing.id, input);
      setSnack(`Updated ${input.display_name}`);
    } else {
      const created = await api.createNode(input);
      setSnack(`Added ${created.display_name} — click Discover to pull VLANs, DHCP & Wi-Fi`);
    }
    await loadNodes();
  };

  const handleTest = async (node: OpenWRTNode) => {
    setBusyId(node.id);
    try {
      const res = await api.testNode(node.id);
      if (res.reachable) {
        setSnack(
          `Connected to ${res.hostname || node.display_name} (${res.release_version || 'OpenWRT'}) in ${res.latency_ms}ms`,
        );
      } else {
        setError(`Test failed for ${node.display_name}: ${res.error || 'unreachable'}`);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Connection test failed');
    } finally {
      setBusyId(null);
    }
  };

  const handleDiscover = async (node: OpenWRTNode) => {
    setBusyId(node.id);
    setError(null);
    try {
      const res = await api.discoverNode(node.id);
      const warnNote = res.warnings.length > 0 ? ` (${res.warnings.length} warning(s))` : '';
      setSnack(`Discovered ${node.display_name} in ${res.duration_ms}ms${warnNote}`);
      await loadNodes();
    } catch (err) {
      setError(err instanceof Error ? err.message : `Discovery failed for ${node.display_name}`);
      await loadNodes();
    } finally {
      setBusyId(null);
    }
  };

  const handleDiscoverAll = async () => {
    setScanningAll(true);
    setError(null);
    try {
      const res = await api.discoverAll();
      const okCount = res.results.filter((r) => r.status === 'ok').length;
      setSnack(`Environment rescan finished: ${okCount}/${res.results.length} nodes discovered`);
      await loadNodes();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Rescan failed');
    } finally {
      setScanningAll(false);
    }
  };

  const handleCheckFirmware = async () => {
    setCheckingFw(true);
    setError(null);
    try {
      const fw = await api.checkFirmwareUpdates();
      setFwStatus(fw);
      const fMap: Record<string, NodeFirmwareStatus> = {};
      for (const item of fw.nodes ?? []) {
        fMap[item.node_id] = item;
      }
      setFwByNode(fMap);
      if (fw.last_error) {
        setError(`Firmware check failed: ${fw.last_error}`);
      } else if (fw.updates_count > 0) {
        setSnack(`OpenWRT ${fw.latest_stable} available for ${fw.updates_count} node(s).`);
      } else {
        setSnack(`All nodes are up to date (latest OpenWRT: ${fw.latest_stable || 'checked'}).`);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Firmware check failed');
    } finally {
      setCheckingFw(false);
    }
  };

  const handleEnableConntrack = async () => {
    if (!conntrackNode) return;
    setEnablingConntrack(true);
    try {
      await api.enableConntrackAcct(conntrackNode.id, persistSysctl);
      setSnack(`Enabled nf_conntrack_acct on ${conntrackNode.display_name}`);
      setConntrackNode(null);
      await loadNodes();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to enable conntrack accounting');
    } finally {
      setEnablingConntrack(false);
    }
  };

  const handleDelete = async (node: OpenWRTNode) => {
    if (!window.confirm(`Remove OpenWRT node "${node.display_name}" (${node.host})?`)) {
      return;
    }
    try {
      await api.deleteNode(node.id);
      setSnack(`Removed ${node.display_name}`);
      await loadNodes();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to delete node');
    }
  };

  const statusColor = (status: OpenWRTNode['status']) => {
    switch (status) {
      case 'online':
        return 'success';
      case 'error':
      case 'offline':
        return 'error';
      default:
        return 'default';
    }
  };

  const renderCapabilities = (node: OpenWRTNode) => (
    <Stack direction="row" spacing={0.5} flexWrap="wrap" useFlexGap mt={0.5}>
      {fwByNode[node.id]?.update_available && (
        <Tooltip
          title={`OpenWRT ${fwByNode[node.id].latest_version} is available (running ${fwByNode[node.id].current_version}). Click to open OpenWRT Firmware Selector.`}
        >
          <Chip
            size="small"
            color="warning"
            icon={<SystemUpdateAltOutlinedIcon />}
            label={`Update → ${fwByNode[node.id].latest_version}`}
            component="a"
            href={fwByNode[node.id].download_url || 'https://firmware-selector.openwrt.org/'}
            target="_blank"
            rel="noopener noreferrer"
            clickable
          />
        </Tooltip>
      )}
      {fwByNode[node.id]?.status === 'up_to_date' && (
        <Tooltip title={`Running latest stable OpenWRT (${fwByNode[node.id].latest_version})`}>
          <Chip size="small" color="success" variant="outlined" label="Firmware Current" />
        </Tooltip>
      )}
      {fwByNode[node.id]?.status === 'snapshot' && (
        <Chip size="small" variant="outlined" label="Snapshot" />
      )}
      {node.facts?.nf_conntrack_acct === true && (
        <Chip size="small" color="success" variant="outlined" icon={<SpeedIcon />} label="Conntrack Acct" />
      )}
      {node.facts?.nf_conntrack_acct === false && (
        <Chip
          size="small"
          color="warning"
          variant="outlined"
          icon={<SpeedIcon />}
          label="Enable Conntrack Acct"
          onClick={canEdit ? () => setConntrackNode(node) : undefined}
        />
      )}
      {node.facts?.flow_offloading === true && (
        <Tooltip title="OpenWRT Flow Offloading is active; offloaded wired flows may bypass netfilter byte counters">
          <Chip size="small" color="info" variant="outlined" label="Flow Offload" />
        </Tooltip>
      )}
      {(node.facts?.warnings?.length ?? 0) > 0 && (
        <Tooltip title={node.facts?.warnings.join(' | ') ?? ''}>
          <Chip
            size="small"
            color="warning"
            variant="outlined"
            icon={<WarningAmberOutlinedIcon />}
            label={`${node.facts?.warnings.length} warning(s)`}
          />
        </Tooltip>
      )}
    </Stack>
  );

  return (
    <Stack spacing={2.5}>
      <Stack
        direction={{ xs: 'column', sm: 'row' }}
        justifyContent="space-between"
        alignItems={{ xs: 'stretch', sm: 'center' }}
        spacing={1.5}
      >
        <Box>
          <Typography variant="h5">OpenWRT Nodes</Typography>
          <Typography variant="body2" color="text.secondary">
            Manage registered OpenWRT routers and access points (SSH or ubus HTTP/HTTPS) and run environment discovery.
          </Typography>
        </Box>
        <Stack direction="row" spacing={1}>
          {canEdit && nodes.length > 0 && (
            <>
              <Tooltip
                title={
                  fwStatus?.checked_at
                    ? `Latest stable OpenWRT: ${fwStatus.latest_stable || '—'} · checked ${new Date(fwStatus.checked_at).toLocaleTimeString()}`
                    : 'Check official OpenWRT stable releases'
                }
              >
                <Button
                  variant="outlined"
                  startIcon={checkingFw ? <CircularProgress size={14} /> : <SystemUpdateAltOutlinedIcon />}
                  disabled={checkingFw}
                  onClick={() => void handleCheckFirmware()}
                >
                  {checkingFw ? 'Checking…' : 'Check Firmware'}
                </Button>
              </Tooltip>
              <Button
                variant="outlined"
                startIcon={<RefreshIcon />}
                disabled={scanningAll}
                onClick={() => void handleDiscoverAll()}
              >
                {scanningAll ? 'Scanning...' : 'Rescan All'}
              </Button>
            </>
          )}
          <Tooltip title={canEdit ? '' : 'Sign in as Admin to add or edit nodes'}>
            <span>
              <Button
                variant="contained"
                startIcon={canEdit ? <AddIcon /> : <LockOutlinedIcon />}
                disabled={!canEdit}
                onClick={() => {
                  setEditing(null);
                  setDialogOpen(true);
                }}
              >
                Add Node
              </Button>
            </span>
          </Tooltip>
        </Stack>
      </Stack>

      {error && <Alert severity="error">{error}</Alert>}

      {loading ? (
        <Box sx={{ display: 'flex', justifyContent: 'center', py: 6 }}>
          <CircularProgress />
        </Box>
      ) : nodes.length === 0 ? (
        <Card>
          <CardContent sx={{ textAlign: 'center', py: 5 }}>
            <Typography variant="h6" gutterBottom>
              No OpenWRT nodes yet
            </Typography>
            <Typography variant="body2" color="text.secondary" sx={{ mb: 2 }}>
              Add your gateway router or access points here, or place a <code>nodes.yaml</code> seed file in your mounted <code>/data</code> volume.
            </Typography>
            {canEdit && (
              <Button
                variant="contained"
                startIcon={<AddIcon />}
                onClick={() => {
                  setEditing(null);
                  setDialogOpen(true);
                }}
              >
                Add First Node
              </Button>
            )}
          </CardContent>
        </Card>
      ) : isMobile ? (
        <Stack spacing={1.5}>
          {nodes.map((node) => (
            <Card key={node.id}>
              <CardContent>
                <Stack direction="row" justifyContent="space-between" alignItems="flex-start" mb={1}>
                  <Box>
                    <Typography variant="subtitle1" fontWeight={600}>
                      {node.display_name}
                    </Typography>
                    <Typography variant="body2" color="text.secondary">
                      {node.host}:{node.port} ({node.transport.toUpperCase()})
                    </Typography>
                    {node.facts?.model && (
                      <Typography variant="caption" color="text.secondary">
                        {node.facts.model} · OpenWRT {node.facts.release_version}
                      </Typography>
                    )}
                  </Box>
                  <Chip size="small" label={node.status} color={statusColor(node.status)} />
                </Stack>
                {node.last_error && (
                  <Alert severity="error" sx={{ mb: 1, py: 0 }}>
                    {node.last_error}
                  </Alert>
                )}
                <Box sx={{ mb: 1 }}>{renderNodeHealth(node.id)}</Box>
                {renderCapabilities(node)}
                {canEdit && (
                  <Stack direction="row" spacing={1} justifyContent="flex-end" mt={1.5} flexWrap="wrap" useFlexGap>
                    <Button size="small" disabled={busyId === node.id} onClick={() => void handleTest(node)}>
                      Test
                    </Button>
                    <Button
                      size="small"
                      variant="outlined"
                      disabled={busyId === node.id}
                      onClick={() => void handleDiscover(node)}
                    >
                      {busyId === node.id ? 'Working...' : 'Discover'}
                    </Button>
                    <Button
                      size="small"
                      onClick={() => {
                        setEditing(node);
                        setDialogOpen(true);
                      }}
                    >
                      Edit
                    </Button>
                    <Button size="small" color="error" onClick={() => void handleDelete(node)}>
                      Remove
                    </Button>
                  </Stack>
                )}
              </CardContent>
            </Card>
          ))}
        </Stack>
      ) : (
        <TableContainer component={Paper} variant="outlined" sx={{ borderRadius: 4 }}>
          <Table>
            <TableHead>
              <TableRow>
                <TableCell>Node &amp; Hardware</TableCell>
                <TableCell>Host &amp; Transport</TableCell>
                <TableCell>Role</TableCell>
                <TableCell>Health</TableCell>
                <TableCell>Status &amp; Capabilities</TableCell>
                <TableCell align="right">Actions</TableCell>
              </TableRow>
            </TableHead>
            <TableBody>
              {nodes.map((node) => (
                <TableRow key={node.id} hover>
                  <TableCell>
                    <Typography variant="body2" fontWeight={600}>
                      {node.display_name}
                    </Typography>
                    {node.facts?.model ? (
                      <Typography variant="caption" color="text.secondary" display="block">
                        {node.facts.model} · OpenWRT {node.facts.release_version || 'unknown'}
                      </Typography>
                    ) : (
                      <Typography variant="caption" color="text.secondary" display="block">
                        Not discovered yet
                      </Typography>
                    )}
                    {node.tags.length > 0 && (
                      <Stack direction="row" spacing={0.5} mt={0.5}>
                        {node.tags.map((tag) => (
                          <Chip key={tag} size="small" label={tag} variant="outlined" />
                        ))}
                      </Stack>
                    )}
                  </TableCell>
                  <TableCell>
                    <Typography variant="body2">
                      {node.host}:{node.port}
                    </Typography>
                    <Stack direction="row" spacing={0.5} alignItems="center" mt={0.25}>
                      <Typography variant="caption" color="text.secondary">
                        {node.transport.toUpperCase()}
                        {node.transport === 'ubus' && node.use_tls ? ' (HTTPS)' : ''} · {node.username}
                      </Typography>
                      {(node.has_password || node.has_ssh_key) && <KeyOutlinedIcon fontSize="inherit" color="action" />}
                    </Stack>
                  </TableCell>
                  <TableCell>{node.role_override || node.facts?.inferred_role || 'Auto'}</TableCell>
                  <TableCell>{renderNodeHealth(node.id)}</TableCell>
                  <TableCell>
                    <Stack direction="row" spacing={0.5} flexWrap="wrap" useFlexGap alignItems="center">
                      <Chip size="small" label={node.status} color={statusColor(node.status)} />
                      {(logCounts[node.id]?.error_count ?? 0) > 0 && (
                        <Chip
                          size="small"
                          color="error"
                          variant="outlined"
                          label={`${logCounts[node.id].error_count} err`}
                          onClick={() => navigate(`/logs?node_id=${encodeURIComponent(node.id)}&severity_max=3`)}
                        />
                      )}
                      {(logCounts[node.id]?.warning_count ?? 0) > 0 && (
                        <Chip
                          size="small"
                          color="warning"
                          variant="outlined"
                          label={`${logCounts[node.id].warning_count} warn`}
                          onClick={() => navigate(`/logs?node_id=${encodeURIComponent(node.id)}&severity_max=4`)}
                        />
                      )}
                    </Stack>
                    {node.last_error && (
                      <Typography variant="caption" color="error" display="block" mt={0.5}>
                        {node.last_error}
                      </Typography>
                    )}
                    {renderCapabilities(node)}
                  </TableCell>
                  <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>
                    {node.host && (
                      <Tooltip title={`Open login (${node.use_tls ? 'https' : 'http'}://${node.host})`}>
                        <IconButton
                          aria-label={`Login ${node.display_name}`}
                          color="primary"
                          component="a"
                          href={`${node.use_tls ? 'https' : 'http'}://${node.host}`}
                          target="_blank"
                          rel="noopener noreferrer"
                        >
                          <LoginOutlinedIcon />
                        </IconButton>
                      </Tooltip>
                    )}
                    <Tooltip title="View node CPU, RAM, interfaces & client metrics">
                      <IconButton
                        aria-label={`Metrics ${node.display_name}`}
                        color="primary"
                        onClick={() => setMetricsNodeID(node.id)}
                      >
                        <SpeedIcon />
                      </IconButton>
                    </Tooltip>
                    <Tooltip title="View syslog entries for this node">
                      <IconButton
                        aria-label={`Logs ${node.display_name}`}
                        onClick={() => navigate(`/logs?node_id=${encodeURIComponent(node.id)}`)}
                      >
                        <ArticleOutlinedIcon />
                      </IconButton>
                    </Tooltip>
                    <Tooltip title="Test connection">
                      <span>
                        <IconButton
                          aria-label={`Test ${node.display_name}`}
                          disabled={!canEdit || busyId === node.id}
                          onClick={() => void handleTest(node)}
                        >
                          <NetworkCheckIcon />
                        </IconButton>
                      </span>
                    </Tooltip>
                    <Tooltip title="Run discovery now">
                      <span>
                        <IconButton
                          aria-label={`Discover ${node.display_name}`}
                          color="primary"
                          disabled={!canEdit || busyId === node.id}
                          onClick={() => void handleDiscover(node)}
                        >
                          <RefreshIcon />
                        </IconButton>
                      </span>
                    </Tooltip>
                    <Tooltip title="Edit node">
                      <span>
                        <IconButton
                          aria-label={`Edit ${node.display_name}`}
                          disabled={!canEdit}
                          onClick={() => {
                            setEditing(node);
                            setDialogOpen(true);
                          }}
                        >
                          <EditOutlinedIcon />
                        </IconButton>
                      </span>
                    </Tooltip>
                    <Tooltip title="Delete node">
                      <span>
                        <IconButton
                          aria-label={`Delete ${node.display_name}`}
                          color="error"
                          disabled={!canEdit}
                          onClick={() => void handleDelete(node)}
                        >
                          <DeleteOutlineIcon />
                        </IconButton>
                      </span>
                    </Tooltip>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </TableContainer>
      )}

      <NodeDialog
        open={dialogOpen}
        editing={editing}
        onClose={() => setDialogOpen(false)}
        onSave={handleSave}
      />

      {/* Explicit user-confirmed SSH conntrack accounting modal */}
      <Dialog open={Boolean(conntrackNode)} onClose={() => setConntrackNode(null)} fullWidth maxWidth="sm">
        <DialogTitle>Enable Wired Traffic Accounting (`nf_conntrack_acct`)</DialogTitle>
        <DialogContent dividers>
          <Stack spacing={2}>
            <Typography variant="body2">
              Enabling <code>net.netfilter.nf_conntrack_acct=1</code> on <strong>{conntrackNode?.display_name}</strong> allows wired per-device live traffic counters with minimal router overhead.
            </Typography>
            <Paper variant="outlined" sx={{ p: 1.5, fontFamily: 'monospace', fontSize: 12.5 }}>
              sysctl -w net.netfilter.nf_conntrack_acct=1
              {persistSysctl && (
                <>
                  <br />
                  printf &apos;net.netfilter.nf_conntrack_acct=1\n&apos; &gt; /etc/sysctl.d/99-wrtpulse.conf
                </>
              )}
            </Paper>
            {conntrackNode?.transport === 'ssh' ? (
              <FormControlLabel
                control={<Checkbox checked={persistSysctl} onChange={(e) => setPersistSysctl(e.target.checked)} />}
                label="Persist across reboots (/etc/sysctl.d/99-wrtpulse.conf)"
              />
            ) : (
              <Alert severity="info">
                This node uses <code>ubus</code> transport. Copy and run the command above via SSH on the router directly.
              </Alert>
            )}
          </Stack>
        </DialogContent>
        <DialogActions sx={{ px: 3, py: 2 }}>
          <Button onClick={() => setConntrackNode(null)}>Cancel</Button>
          {conntrackNode?.transport === 'ssh' && (
            <Button variant="contained" disabled={enablingConntrack} onClick={() => void handleEnableConntrack()}>
              {enablingConntrack ? 'Enabling...' : 'Enable on Router'}
            </Button>
          )}
        </DialogActions>
      </Dialog>

      <NodeMetricsDrawer nodeId={metricsNodeID} onClose={() => setMetricsNodeID(null)} />

      <Snackbar
        open={Boolean(snack)}
        autoHideDuration={4000}
        onClose={() => setSnack(null)}
        message={snack}
      />
    </Stack>
  );
}
