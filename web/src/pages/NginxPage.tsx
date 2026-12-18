import { useCallback, useEffect, useState } from 'react';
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
  InputLabel,
  MenuItem,
  Select,
  Stack,
  Switch,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  TextField,
  Tooltip,
  Typography,
  useTheme,
} from '@mui/material';
import RefreshIcon from '@mui/icons-material/Refresh';
import AddIcon from '@mui/icons-material/Add';
import EditOutlinedIcon from '@mui/icons-material/EditOutlined';
import DeleteOutlineIcon from '@mui/icons-material/DeleteOutline';
import OpenInNewIcon from '@mui/icons-material/OpenInNew';
import CheckCircleOutlineIcon from '@mui/icons-material/CheckCircleOutline';
import SettingsOutlinedIcon from '@mui/icons-material/SettingsOutlined';
import LockOutlinedIcon from '@mui/icons-material/LockOutlined';

import { api, ApiError, NginxSiteSummary, NginxStatusResponse } from '../api/client';
import { useAuth } from '../context/AuthContext';

interface StreamPreset {
  id: string;
  label: string;
  defaultFilename: string;
  tcpPorts: number[];
  udpPorts: number[];
  allowCustomPublicPort?: boolean;
  defaultPublicPort?: number;
  description: string;
}

const STREAM_PRESETS: StreamPreset[] = [
  {
    id: 'custom',
    label: 'Custom TCP / UDP',
    defaultFilename: '',
    tcpPorts: [],
    udpPorts: [],
    description: 'Specify custom protocol and port(s).',
  },
  {
    id: 'moonlight',
    label: 'Moonlight / Sunshine (Game Streaming)',
    defaultFilename: 'moonlight-sunshine.conf',
    tcpPorts: [47984, 47989, 48010],
    udpPorts: [47998, 47999, 48000],
    allowCustomPublicPort: false,
    description: 'TCP 47984, 47989, 48010 • UDP 47998, 47999, 48000',
  },
  {
    id: 'minecraft-java',
    label: 'Minecraft (Java Edition)',
    defaultFilename: 'minecraft-java.conf',
    tcpPorts: [25565],
    udpPorts: [],
    allowCustomPublicPort: true,
    defaultPublicPort: 25565,
    description: 'TCP 25565',
  },
  {
    id: 'minecraft-bedrock',
    label: 'Minecraft (Bedrock Edition)',
    defaultFilename: 'minecraft-bedrock.conf',
    tcpPorts: [],
    udpPorts: [19132, 19133],
    allowCustomPublicPort: true,
    defaultPublicPort: 19132,
    description: 'UDP 19132, 19133',
  },
  {
    id: 'factorio',
    label: 'Factorio',
    defaultFilename: 'factorio.conf',
    tcpPorts: [],
    udpPorts: [34197],
    allowCustomPublicPort: true,
    defaultPublicPort: 34197,
    description: 'UDP 34197',
  },
  {
    id: 'astroneer',
    label: 'Astroneer',
    defaultFilename: 'astroneer.conf',
    tcpPorts: [],
    udpPorts: [8777],
    allowCustomPublicPort: false,
    description: 'UDP 8777 (default recommended)',
  },
  {
    id: 'valheim',
    label: 'Valheim',
    defaultFilename: 'valheim.conf',
    tcpPorts: [],
    udpPorts: [2456, 2457, 2458],
    allowCustomPublicPort: true,
    defaultPublicPort: 2456,
    description: 'UDP 2456, 2457, 2458',
  },
  {
    id: 'terraria',
    label: 'Terraria',
    defaultFilename: 'terraria.conf',
    tcpPorts: [7777],
    udpPorts: [],
    allowCustomPublicPort: true,
    defaultPublicPort: 7777,
    description: 'TCP 7777',
  },
  {
    id: 'satisfactory',
    label: 'Satisfactory',
    defaultFilename: 'satisfactory.conf',
    tcpPorts: [7777],
    udpPorts: [7777],
    allowCustomPublicPort: true,
    defaultPublicPort: 7777,
    description: 'TCP 7777 • UDP 7777',
  },
  {
    id: 'palworld',
    label: 'Palworld',
    defaultFilename: 'palworld.conf',
    tcpPorts: [],
    udpPorts: [8211],
    allowCustomPublicPort: true,
    defaultPublicPort: 8211,
    description: 'UDP 8211',
  },
];

function buildStreamTemplate(
  targetIP: string,
  protocol: 'tcp' | 'udp' | 'both',
  portsRaw: string,
): string {
  const host = targetIP.trim() || '192.0.2.50';
  const ports = portsRaw
    .split(',')
    .map((p) => p.trim())
    .filter(Boolean);
  if (ports.length === 0) ports.push('47984');

  const blocks: string[] = [];
  for (const p of ports) {
    if (protocol === 'tcp' || protocol === 'both') {
      blocks.push(`server {
    listen ${p};
    listen [::]:${p};
    proxy_pass ${host}:${p};
    proxy_timeout 10m;
    proxy_connect_timeout 5s;
}`);
    }
    if (protocol === 'udp' || protocol === 'both') {
      blocks.push(`server {
    listen ${p} udp;
    listen [::]:${p} udp;
    proxy_pass ${host}:${p};
    proxy_timeout 60s;
}`);
    }
  }
  return `${blocks.join('\n\n')}\n`;
}

function buildStreamPresetTemplate(preset: StreamPreset, targetIP: string, publicBasePortRaw?: string): string {
  const host = targetIP.trim() || '192.0.2.50';
  const parsedPub = publicBasePortRaw ? Number.parseInt(publicBasePortRaw.trim(), 10) : NaN;
  const baseDef = preset.defaultPublicPort ?? preset.tcpPorts[0] ?? preset.udpPorts[0] ?? 0;
  const offset =
    preset.allowCustomPublicPort && baseDef > 0 && Number.isInteger(parsedPub) && parsedPub >= 1 && parsedPub <= 65535
      ? parsedPub - baseDef
      : 0;

  const blocks: string[] = [`# ${preset.label}`];
  for (const p of preset.tcpPorts) {
    const listenPort = p + offset;
    blocks.push(`server {
    listen ${listenPort};
    proxy_pass ${host}:${p};
    proxy_timeout 10m;
    proxy_connect_timeout 5s;
}`);
  }
  for (const p of preset.udpPorts) {
    const listenPort = p + offset;
    blocks.push(`server {
    listen ${listenPort} udp;
    proxy_pass ${host}:${p};
    proxy_timeout 60s;
}`);
  }
  return `${blocks.join('\n\n')}\n`;
}

function buildProxyTemplate(domain: string, listenPort: string, upstream: string, sslCert: string, sslKey: string): string {
  const port = listenPort.trim() || '8443';
  const hasTLS = Boolean(sslCert.trim() && sslKey.trim());
  const listenLine = hasTLS ? `    listen ${port} ssl;\n    listen [::]:${port} ssl;` : `    listen ${port};\n    listen [::]:${port};`;
  const tlsLines = hasTLS
    ? `\n    ssl_certificate ${sslCert.trim()};\n    ssl_certificate_key ${sslKey.trim()};\n`
    : '';
  const proto = hasTLS ? 'https' : '$scheme';

  return `server {
${listenLine}
    server_name ${domain.trim() || 'app.example.com'};
${tlsLines}
    location / {
        proxy_pass ${upstream.trim() || 'http://192.0.2.10:8080'};
        proxy_http_version 1.1;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_set_header Host $http_host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto ${proto};
        proxy_read_timeout 3600s;
        proxy_buffering off;
    }
}
`;
}

export function NginxPage() {
  const theme = useTheme();
  const { auth } = useAuth();
  const isInternal = auth?.zone === 'internal';
  const canEdit = auth?.can_edit ?? false;

  const [selectedNodeID, setSelectedNodeID] = useState<string>('');
  const [status, setStatus] = useState<NginxStatusResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  // Raw config editor modal
  const [editOpen, setEditOpen] = useState(false);
  const [editName, setEditName] = useState('');
  const [editScope, setEditScope] = useState<'conf.d' | 'stream.d'>('conf.d');
  const [editContent, setEditContent] = useState('');
  const [savingEdit, setSavingEdit] = useState(false);

  // Stream module install state
  const [installingStream, setInstallingStream] = useState(false);
  const [streamInstallMsg, setStreamInstallMsg] = useState<{ ok: boolean; text: string } | null>(null);

  // Nginx install & syslog toggle state
  const [installingNginx, setInstallingNginx] = useState(false);
  const [nginxInstallMsg, setNginxInstallMsg] = useState<{ ok: boolean; text: string } | null>(null);
  const [togglingSyslog, setTogglingSyslog] = useState(false);

  // New Site wizard (HTTP Reverse Proxy or Game Stream TCP/UDP)
  const [addOpen, setAddOpen] = useState(false);
  const [newSiteKind, setNewSiteKind] = useState<'http' | 'stream'>('http');
  const [newFilename, setNewFilename] = useState('');
  const [newDomain, setNewDomain] = useState('');
  const [newPort, setNewPort] = useState('8443');
  const [newUpstream, setNewUpstream] = useState('http://');
  const [newCert, setNewCert] = useState('');
  const [newKey, setNewKey] = useState('');
  const [streamProto, setStreamProto] = useState<'tcp' | 'udp' | 'both'>('both');
  const [streamTargetIP, setStreamTargetIP] = useState('');
  const [streamPorts, setStreamPorts] = useState('47984, 47989, 48010');
  const [streamPresetID, setStreamPresetID] = useState<string>('custom');
  const [streamPublicPort, setStreamPublicPort] = useState('');

  // External 3rd-party Nginx UI link settings
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [extURL, setExtURL] = useState('');
  const [extLabel, setExtLabel] = useState('Nginx UI');
  const [defaultNode, setDefaultNode] = useState('');
  const [savingSettings, setSavingSettings] = useState(false);

  const load = useCallback(
    async (nodeOverride?: string) => {
      if (!isInternal) {
        setLoading(false);
        return;
      }
      setLoading(true);
      setError(null);
      try {
        const res = await api.getNginxStatus(nodeOverride ?? (selectedNodeID || undefined));
        setStatus(res);
        if (!selectedNodeID && res.node_id) {
          setSelectedNodeID(res.node_id);
        }
        setExtURL(res.settings.external_ui_url ?? '');
        setExtLabel(res.settings.external_ui_label || 'Nginx UI');
        setDefaultNode(res.settings.default_node_id || res.node_id || '');
      } catch (err) {
        setError(err instanceof ApiError ? err.message : 'Failed to load OpenWRT nginx status');
      } finally {
        setLoading(false);
      }
    },
    [isInternal, selectedNodeID],
  );

  useEffect(() => {
    void load();
  }, [load]);

  if (!isInternal) {
    return (
      <Card variant="outlined">
        <CardContent sx={{ py: 5, textAlign: 'center' }}>
          <LockOutlinedIcon color="warning" sx={{ fontSize: 40, mb: 1 }} />
          <Typography variant="h6" fontWeight={700} gutterBottom>
            Internal Network Only
          </Typography>
          <Typography variant="body2" color="text.secondary">
            The OpenWRT Nginx Manager and any linked 3rd-party Nginx UI are strictly restricted to clients on your internal LAN.
          </Typography>
        </CardContent>
      </Card>
    );
  }

  const handleOpenEdit = async (site: NginxSiteSummary) => {
    if (!status) return;
    setError(null);
    const scope = site.scope === 'stream.d' ? 'stream.d' : 'conf.d';
    try {
      const res = await api.getNginxSite(status.node_id, site.name, scope);
      setEditName(res.name);
      setEditScope(scope);
      setEditContent(res.content);
      setEditOpen(true);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to read site config');
    }
  };

  const handleSaveEdit = async () => {
    if (!status || !editName.trim()) return;
    setSavingEdit(true);
    setError(null);
    setNotice(null);
    try {
      const res = await api.saveNginxSite(status.node_id, editName.trim(), editContent, editScope);
      if (!res.ok) {
        setError(`nginx -t failed (changes rolled back):\n${res.output}`);
      } else {
        setNotice(`Saved ${editScope}/${res.name}, validated with nginx -t, and reloaded nginx.`);
        setEditOpen(false);
        await load(status.node_id);
      }
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to save config');
    } finally {
      setSavingEdit(false);
    }
  };

  const handleInstallNginx = async () => {
    if (!status) return;
    setInstallingNginx(true);
    setNginxInstallMsg(null);
    setError(null);
    setNotice(null);
    try {
      const res = await api.installNginx(status.node_id);
      setNginxInstallMsg({
        ok: res.ok,
        text: res.output || (res.ok ? 'nginx installed and started with syslog forwarding enabled.' : 'Installation failed.'),
      });
      if (res.ok) {
        setNotice(`Installed and started nginx on ${status.node_name} (syslog forwarding enabled).`);
      }
      await load(status.node_id);
    } catch (err) {
      setNginxInstallMsg({
        ok: false,
        text: err instanceof ApiError ? err.message : 'Failed to install nginx',
      });
    } finally {
      setInstallingNginx(false);
    }
  };

  const handleToggleSyslog = async (nextEnabled: boolean) => {
    if (!status) return;
    setTogglingSyslog(true);
    setError(null);
    setNotice(null);
    try {
      const res = await api.setNginxSyslog(status.node_id, nextEnabled);
      if (!res.ok) {
        setError(`Failed to update syslog forwarding (reverted):\n${res.output}`);
      } else {
        setNotice(
          nextEnabled
            ? 'Enabled nginx error_log forwarding to OpenWRT syslog (tag: nginx).'
            : 'Disabled nginx error_log forwarding to syslog.',
        );
        await load(status.node_id);
      }
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to update syslog setting');
    } finally {
      setTogglingSyslog(false);
    }
  };

  const handleInstallStream = async () => {
    if (!status) return;
    setInstallingStream(true);
    setStreamInstallMsg(null);
    setError(null);
    try {
      const res = await api.installNginxStreamSupport(status.node_id);
      setStreamInstallMsg({ ok: res.ok, text: res.output || (res.ok ? 'Stream support installed.' : 'Installation failed.') });
      await load(status.node_id);
    } catch (err) {
      setStreamInstallMsg({
        ok: false,
        text: err instanceof ApiError ? err.message : 'Failed to install nginx stream support',
      });
    } finally {
      setInstallingStream(false);
    }
  };

  const handleCreateSite = async () => {
    if (!status) return;
    let fname = newFilename.trim();
    if (!fname) {
      setError('Config name is required.');
      return;
    }
    if (!fname.endsWith('.conf')) fname += '.conf';

    const selectedPreset = STREAM_PRESETS.find((p) => p.id === streamPresetID) ?? STREAM_PRESETS[0];
    const scope: 'conf.d' | 'stream.d' = newSiteKind === 'stream' ? 'stream.d' : 'conf.d';
    const content =
      newSiteKind === 'stream'
        ? selectedPreset.id !== 'custom'
          ? buildStreamPresetTemplate(selectedPreset, streamTargetIP, streamPublicPort)
          : buildStreamTemplate(streamTargetIP, streamProto, streamPorts)
        : buildProxyTemplate(newDomain, newPort, newUpstream, newCert, newKey);

    setSavingEdit(true);
    setError(null);
    setNotice(null);
    try {
      const res = await api.saveNginxSite(status.node_id, fname, content, scope);
      if (!res.ok) {
        setError(`nginx -t failed (file not kept):\n${res.output}`);
      } else {
        setNotice(`Created /etc/nginx/${scope}/${res.name} and reloaded nginx.`);
        setAddOpen(false);
        setNewFilename('');
        setNewDomain('');
        setNewUpstream('http://');
        setStreamTargetIP('');
        setStreamPresetID('custom');
        setStreamPublicPort('');
        setStreamInstallMsg(null);
        await load(status.node_id);
      }
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to create site');
    } finally {
      setSavingEdit(false);
    }
  };

  const handleToggleSite = async (site: NginxSiteSummary) => {
    if (!status) return;
    const scope = site.scope === 'stream.d' ? 'stream.d' : 'conf.d';
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const res = await api.toggleNginxSite(status.node_id, site.name, !site.enabled, scope);
      if (!res.ok) {
        setError(`Failed to toggle ${site.name} (reverted):\n${res.output}`);
      } else {
        setNotice(`${!site.enabled ? 'Enabled' : 'Disabled'} ${site.name} and reloaded nginx.`);
        await load(status.node_id);
      }
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to toggle site');
    } finally {
      setBusy(false);
    }
  };

  const handleDeleteSite = async (site: NginxSiteSummary) => {
    const scope = site.scope === 'stream.d' ? 'stream.d' : 'conf.d';
    if (!status || !window.confirm(`Delete ${site.name} from /etc/nginx/${scope}/ on ${status.node_name}?`)) return;
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const res = await api.deleteNginxSite(status.node_id, site.name, scope);
      if (!res.ok) {
        setError(`Failed to delete ${site.name} (restored):\n${res.output}`);
      } else {
        setNotice(`Deleted ${site.name} and reloaded nginx.`);
        await load(status.node_id);
      }
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to delete site');
    } finally {
      setBusy(false);
    }
  };

  const handleTestOrReload = async (reload: boolean) => {
    if (!status) return;
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const res = await api.reloadNginx(status.node_id, reload);
      if (!res.ok) {
        setError(`nginx -t failed:\n${res.output}`);
      } else {
        setNotice(reload ? 'Configuration valid — nginx reloaded.' : `Configuration valid: ${res.output}`);
      }
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Action failed');
    } finally {
      setBusy(false);
    }
  };

  const handleSaveSettings = async () => {
    setSavingSettings(true);
    setError(null);
    setNotice(null);
    try {
      await api.updateNginxSettings({
        default_node_id: defaultNode,
        external_ui_url: extURL.trim(),
        external_ui_label: extLabel.trim() || 'Nginx UI',
      });
      setSettingsOpen(false);
      setNotice('Saved Nginx Manager settings.');
      await load(defaultNode || undefined);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to save settings');
    } finally {
      setSavingSettings(false);
    }
  };

  return (
    <Stack spacing={2.5}>
      {/* Header Toolbar */}
      <Stack
        direction={{ xs: 'column', md: 'row' }}
        justifyContent="space-between"
        alignItems={{ xs: 'flex-start', md: 'center' }}
        spacing={1.5}
      >
        <Box>
          <Stack direction="row" spacing={1} alignItems="center">
            <Typography variant="h5" fontWeight={700}>
              OpenWRT Nginx Manager
            </Typography>
            <Chip size="small" color="info" variant="outlined" icon={<LockOutlinedIcon />} label="LAN Only" />
            {status?.installed && (
              <Chip
                size="small"
                color={status.running ? 'success' : 'error'}
                label={status.running ? 'Running' : 'Stopped'}
              />
            )}
          </Stack>
          <Typography variant="body2" color="text.secondary">
            Manage <code>/etc/nginx/conf.d/*.conf</code> sites over SSH with automatic <code>nginx -t</code> validation and rollback.
            {status?.version ? ` (${status.version})` : ''}
          </Typography>
        </Box>

        <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap" useFlexGap>
          {status && status.nodes.length > 0 && (
            <FormControl size="small" sx={{ minWidth: 160 }}>
              <InputLabel id="nginx-node-label">Router</InputLabel>
              <Select
                labelId="nginx-node-label"
                label="Router"
                value={selectedNodeID}
                onChange={(e) => {
                  setSelectedNodeID(e.target.value);
                  void load(e.target.value);
                }}
              >
                {status.nodes.map((n) => (
                  <MenuItem key={n.id} value={n.id}>
                    {n.name}
                  </MenuItem>
                ))}
              </Select>
            </FormControl>
          )}

          {status?.settings.external_ui_url && (
            <Button
              size="small"
              variant="outlined"
              color="secondary"
              endIcon={<OpenInNewIcon />}
              component="a"
              href={status.settings.external_ui_url}
              target="_blank"
              rel="noopener noreferrer"
            >
              Open {status.settings.external_ui_label || 'Nginx UI'}
            </Button>
          )}

          <Button size="small" variant="outlined" startIcon={<RefreshIcon />} onClick={() => void load()} disabled={loading || busy}>
            Refresh
          </Button>

          {canEdit && (
            <>
              <Button
                size="small"
                variant="outlined"
                startIcon={<CheckCircleOutlineIcon />}
                disabled={busy || !status?.installed}
                onClick={() => void handleTestOrReload(false)}
              >
                Test Config
              </Button>
              <Button
                size="small"
                variant="outlined"
                disabled={busy || !status?.installed}
                onClick={() => void handleTestOrReload(true)}
              >
                Reload
              </Button>
              <Button
                size="small"
                variant="contained"
                startIcon={<AddIcon />}
                disabled={busy || !status?.installed}
                onClick={() => setAddOpen(true)}
              >
                Add Site
              </Button>
              <Tooltip title="Configure 3rd-party Nginx UI link (e.g. 0xJacky/nginx-ui) & default router">
                <IconButton size="small" onClick={() => setSettingsOpen(true)} aria-label="Nginx Manager settings">
                  <SettingsOutlinedIcon fontSize="small" />
                </IconButton>
              </Tooltip>
            </>
          )}
        </Stack>
      </Stack>

      {error && (
        <Alert severity="error" onClose={() => setError(null)} sx={{ whiteSpace: 'pre-wrap' }}>
          {error}
        </Alert>
      )}
      {notice && (
        <Alert severity="success" onClose={() => setNotice(null)}>
          {notice}
        </Alert>
      )}
      {status?.error && <Alert severity="warning">{status.error}</Alert>}

      {loading && !status ? (
        <Box sx={{ display: 'flex', justifyContent: 'center', py: 6 }}>
          <CircularProgress />
        </Box>
      ) : status && !status.installed ? (
        <Card variant="outlined">
          <CardContent sx={{ py: 4 }}>
            <Stack spacing={2} alignItems="flex-start">
              <Box>
                <Typography variant="h6" fontWeight={700} gutterBottom>
                  Install Nginx on {status.node_name}
                </Typography>
                <Typography variant="body2" color="text.secondary">
                  <code>nginx</code> is not currently installed on <strong>{status.node_name}</strong>. Installing it via{' '}
                  <code>{status.stream_package_manager || 'opkg / apk'}</code> will install <code>nginx-ssl</code>, create a
                  non-conflicting <code>/etc/nginx/nginx.conf</code> (with <code>/etc/nginx/conf.d/*.conf</code> and{' '}
                  <code>/etc/nginx/stream.d</code>), and enable <strong>forwarding nginx error logs to Syslog by default</strong>.
                </Typography>
              </Box>
              {canEdit ? (
                <Stack direction="row" spacing={1.5} alignItems="center" flexWrap="wrap" useFlexGap>
                  <Button
                    variant="contained"
                    startIcon={installingNginx ? <CircularProgress size={16} color="inherit" /> : <AddIcon />}
                    disabled={installingNginx}
                    onClick={() => void handleInstallNginx()}
                  >
                    {installingNginx ? 'Installing Nginx…' : 'Install Nginx'}
                  </Button>
                  <Button size="small" variant="outlined" onClick={() => setSettingsOpen(true)}>
                    Or Link External Nginx UI
                  </Button>
                </Stack>
              ) : (
                <Alert severity="info">Sign in as an Admin to install nginx on {status.node_name}.</Alert>
              )}
              {nginxInstallMsg && (
                <Alert
                  severity={nginxInstallMsg.ok ? 'success' : 'error'}
                  onClose={() => setNginxInstallMsg(null)}
                  sx={{ width: '100%', whiteSpace: 'pre-wrap', fontFamily: 'monospace', fontSize: 12 }}
                >
                  {nginxInstallMsg.text}
                </Alert>
              )}
            </Stack>
          </CardContent>
        </Card>
      ) : (
        <>
          {/* Configured Sites Table */}
          <Card variant="outlined">
            <CardContent>
              <Typography variant="subtitle1" fontWeight={700} gutterBottom>
                Reverse Proxy Sites ({status?.sites.length ?? 0})
              </Typography>
              {(status?.sites.length ?? 0) === 0 ? (
                <Typography variant="body2" color="text.secondary">
                  No <code>*.conf</code> files found in <code>/etc/nginx/conf.d/</code>.
                </Typography>
              ) : (
                <TableContainer>
                  <Table size="small" sx={{ minWidth: 720 }}>
                    <TableHead>
                      <TableRow>
                        <TableCell>Config File</TableCell>
                        <TableCell>Domain(s)</TableCell>
                        <TableCell>Listen</TableCell>
                        <TableCell>Upstream (proxy_pass)</TableCell>
                        <TableCell>TLS</TableCell>
                        <TableCell align="center">Enabled</TableCell>
                        <TableCell align="right">Actions</TableCell>
                      </TableRow>
                    </TableHead>
                    <TableBody>
                      {status?.sites.map((site) => (
                        <TableRow key={`${site.scope ?? 'conf.d'}:${site.name}`} hover sx={{ opacity: site.enabled ? 1 : 0.6 }}>
                          <TableCell sx={{ fontFamily: 'monospace', fontWeight: 600 }}>
                            {site.scope === 'stream.d' ? `stream.d/${site.name}` : site.name}
                          </TableCell>
                          <TableCell>{site.server_names.join(', ') || '—'}</TableCell>
                          <TableCell sx={{ fontFamily: 'monospace', fontSize: 12 }}>
                            {site.listens.join(', ') || '—'}
                          </TableCell>
                          <TableCell sx={{ fontFamily: 'monospace', fontSize: 12 }}>
                            {site.upstreams.join(', ') || '—'}
                          </TableCell>
                          <TableCell>
                            {site.kind === 'stream' ? (
                              <Chip size="small" color="secondary" variant="outlined" label="STREAM" sx={{ height: 20, fontSize: 10.5 }} />
                            ) : site.has_tls ? (
                              <Chip size="small" color="success" variant="outlined" label="SSL" sx={{ height: 20, fontSize: 10.5 }} />
                            ) : (
                              <Chip size="small" variant="outlined" label="HTTP" sx={{ height: 20, fontSize: 10.5 }} />
                            )}
                          </TableCell>
                          <TableCell align="center">
                            <Switch
                              size="small"
                              checked={site.enabled}
                              disabled={!canEdit || busy}
                              onChange={() => void handleToggleSite(site)}
                            />
                          </TableCell>
                          <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>
                            <Tooltip title="View / Edit config">
                              <IconButton size="small" onClick={() => void handleOpenEdit(site)}>
                                <EditOutlinedIcon fontSize="small" />
                              </IconButton>
                            </Tooltip>
                            {canEdit && (
                              <Tooltip title="Delete site">
                                <IconButton
                                  size="small"
                                  color="error"
                                  disabled={busy}
                                  onClick={() => void handleDeleteSite(site)}
                                >
                                  <DeleteOutlineIcon fontSize="small" />
                                </IconButton>
                              </Tooltip>
                            )}
                          </TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                </TableContainer>
              )}
            </CardContent>
          </Card>

          {/* Error Log Tail & Syslog Forwarding Toggle */}
          <Card variant="outlined">
            <CardContent>
              <Stack
                direction={{ xs: 'column', sm: 'row' }}
                justifyContent="space-between"
                alignItems={{ xs: 'flex-start', sm: 'center' }}
                spacing={1}
                sx={{ mb: 1.25 }}
              >
                <Box>
                  <Typography variant="subtitle1" fontWeight={700}>
                    Recent Nginx Error Log (<code>/var/log/nginx/error.log</code>)
                  </Typography>
                  <Typography variant="caption" color="text.secondary">
                    Forward warnings &amp; errors to OpenWRT syslog (<code>tag=nginx</code>) so they appear in the Syslog review tab.
                  </Typography>
                </Box>
                <Stack direction="row" spacing={1} alignItems="center">
                  <Chip
                    size="small"
                    variant="outlined"
                    color={status?.syslog_enabled ? 'success' : 'default'}
                    label={status?.syslog_enabled ? 'Syslog ON' : 'Syslog OFF'}
                  />
                  <Switch
                    size="small"
                    checked={Boolean(status?.syslog_enabled)}
                    disabled={!canEdit || busy || togglingSyslog}
                    onChange={(e) => void handleToggleSyslog(e.target.checked)}
                    inputProps={{ 'aria-label': 'Send nginx logs to syslog' }}
                  />
                </Stack>
              </Stack>
              {(status?.error_log.length ?? 0) === 0 ? (
                <Typography variant="body2" color="text.secondary">
                  No recent entries in <code>/var/log/nginx/error.log</code>.
                </Typography>
              ) : (
                <Box
                  sx={{
                    p: 1.25,
                    borderRadius: 1.5,
                    bgcolor: theme.palette.mode === 'dark' ? 'rgba(255,255,255,0.04)' : 'rgba(0,0,0,0.04)',
                    fontFamily: 'monospace',
                    fontSize: 11.5,
                    maxHeight: 280,
                    overflow: 'auto',
                    whiteSpace: 'pre-wrap',
                    wordBreak: 'break-word',
                  }}
                >
                  {status?.error_log.join('\n')}
                </Box>
              )}
            </CardContent>
          </Card>
        </>
      )}

      {/* Raw Config Editor Dialog */}
      <Dialog open={editOpen} onClose={() => !savingEdit && setEditOpen(false)} maxWidth="md" fullWidth>
        <DialogTitle>
          {canEdit ? 'Edit' : 'View'} /etc/nginx/{editScope}/{editName}
        </DialogTitle>
        <DialogContent>
          <TextField
            fullWidth
            multiline
            minRows={16}
            maxRows={28}
            value={editContent}
            disabled={!canEdit || savingEdit}
            onChange={(e) => setEditContent(e.target.value)}
            InputProps={{
              sx: { fontFamily: 'monospace', fontSize: 12.5 },
            }}
            sx={{ mt: 1 }}
          />
          <Typography variant="caption" color="text.secondary" display="block" sx={{ mt: 1 }}>
            Saving automatically runs <code>nginx -t</code> first — if validation fails, the previous file is restored immediately.
          </Typography>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setEditOpen(false)} disabled={savingEdit}>
            Close
          </Button>
          {canEdit && (
            <Button variant="contained" onClick={() => void handleSaveEdit()} disabled={savingEdit}>
              {savingEdit ? 'Validating & Saving…' : 'Save & Reload'}
            </Button>
          )}
        </DialogActions>
      </Dialog>

      {/* Add Site Dialog (HTTP Reverse Proxy or Game Stream TCP/UDP) */}
      <Dialog open={addOpen} onClose={() => !savingEdit && setAddOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>Add Nginx Site</DialogTitle>
        <DialogContent>
          <Stack spacing={1.5} sx={{ mt: 1 }}>
            <FormControl size="small" fullWidth>
              <InputLabel id="nginx-site-kind-label">Site Type</InputLabel>
              <Select
                labelId="nginx-site-kind-label"
                label="Site Type"
                value={newSiteKind}
                onChange={(e) => setNewSiteKind(e.target.value as 'http' | 'stream')}
              >
                <MenuItem value="http">HTTP / HTTPS Reverse Proxy</MenuItem>
                <MenuItem value="stream">Game Stream / L4 Proxy (TCP / UDP)</MenuItem>
              </Select>
            </FormControl>

            <TextField
              size="small"
              required
              label="Config Name (filename)"
              placeholder={newSiteKind === 'stream' ? 'e.g. astroneer.conf' : 'e.g. myapp.conf'}
              helperText={
                newSiteKind === 'stream'
                  ? 'Saved to /etc/nginx/stream.d/<name>.conf (.conf is added automatically).'
                  : 'Saved to /etc/nginx/conf.d/<name>.conf (.conf is added automatically).'
              }
              value={newFilename}
              onChange={(e) => setNewFilename(e.target.value)}
            />

            {newSiteKind === 'http' ? (
              <>
                <TextField
                  size="small"
                  required
                  label="Domain (server_name)"
                  placeholder="e.g. myapp.example.duckdns.org"
                  value={newDomain}
                  onChange={(e) => setNewDomain(e.target.value)}
                />
                <TextField
                  size="small"
                  label="Listen Port"
                  value={newPort}
                  onChange={(e) => setNewPort(e.target.value)}
                />
                <TextField
                  size="small"
                  required
                  label="Upstream URL (proxy_pass)"
                  placeholder="http://192.0.2.10:8080"
                  value={newUpstream}
                  onChange={(e) => setNewUpstream(e.target.value)}
                />
                <TextField
                  size="small"
                  label="SSL Certificate Path (optional)"
                  placeholder="/etc/ssl/acme/example.crt"
                  value={newCert}
                  onChange={(e) => setNewCert(e.target.value)}
                />
                <TextField
                  size="small"
                  label="SSL Key Path (optional)"
                  placeholder="/etc/ssl/acme/example.key"
                  value={newKey}
                  onChange={(e) => setNewKey(e.target.value)}
                />
              </>
            ) : (
              <>
                {status?.stream_supported ? (
                  <Alert severity="success">
                    Stream support is ready on <strong>{status.node_name}</strong> (<code>nginx-mod-stream</code> and <code>/etc/nginx/stream.d/*.conf</code> configured).
                  </Alert>
                ) : (
                  <Alert
                    severity="warning"
                    action={
                      canEdit ? (
                        <Button
                          color="inherit"
                          size="small"
                          variant="outlined"
                          disabled={installingStream}
                          onClick={() => void handleInstallStream()}
                        >
                          {installingStream ? 'Installing…' : 'Install Stream Support'}
                        </Button>
                      ) : undefined
                    }
                  >
                    <strong>Stream support is not ready on {status?.node_name ?? 'this router'}.</strong>{' '}
                    {status?.stream_detail || 'Install nginx-mod-stream and add a top-level stream.d include to use TCP/UDP stream sites.'}
                    {status?.stream_package_manager ? ` (Will use ${status.stream_package_manager}.)` : ''}
                  </Alert>
                )}
                {streamInstallMsg && (
                  <Alert
                    severity={streamInstallMsg.ok ? 'success' : 'error'}
                    onClose={() => setStreamInstallMsg(null)}
                    sx={{ whiteSpace: 'pre-wrap', fontFamily: 'monospace', fontSize: 12 }}
                  >
                    {streamInstallMsg.text}
                  </Alert>
                )}
                <FormControl size="small" fullWidth>
                  <InputLabel id="stream-preset-label">Game / Stream Preset</InputLabel>
                  <Select
                    labelId="stream-preset-label"
                    label="Game / Stream Preset"
                    value={streamPresetID}
                    onChange={(e) => {
                      const nextID = e.target.value;
                      setStreamPresetID(nextID);
                      const preset = STREAM_PRESETS.find((p) => p.id === nextID);
                      if (preset && preset.defaultFilename && !newFilename.trim()) {
                        setNewFilename(preset.defaultFilename);
                      }
                      setStreamPublicPort(preset?.allowCustomPublicPort && preset.defaultPublicPort ? String(preset.defaultPublicPort) : '');
                    }}
                  >
                    {STREAM_PRESETS.map((p) => (
                      <MenuItem key={p.id} value={p.id}>
                        {p.label}
                      </MenuItem>
                    ))}
                  </Select>
                </FormControl>
                {streamPresetID !== 'custom' && (
                  <Typography variant="caption" color="text.secondary">
                    Default internal ports: {STREAM_PRESETS.find((p) => p.id === streamPresetID)?.description}
                  </Typography>
                )}
                {(() => {
                  const preset = STREAM_PRESETS.find((p) => p.id === streamPresetID);
                  if (!preset?.allowCustomPublicPort) return null;
                  const portCount = Math.max(preset.tcpPorts.length, preset.udpPorts.length);
                  return (
                    <TextField
                      size="small"
                      type="number"
                      label={portCount > 1 ? 'Public Port (base)' : 'Public Port'}
                      placeholder={String(preset.defaultPublicPort ?? '')}
                      helperText={
                        portCount > 1
                          ? `Additional preset ports offset automatically from this base port (forwards to internal ${preset.description}).`
                          : `Leave as ${preset.defaultPublicPort} or pick another public port to forward to internal ${preset.description}.`
                      }
                      inputProps={{ min: 1, max: 65535 }}
                      value={streamPublicPort}
                      onChange={(e) => setStreamPublicPort(e.target.value)}
                    />
                  );
                })()}
                <TextField
                  size="small"
                  required
                  label="Target Host / Gaming PC IP"
                  placeholder="192.0.2.50"
                  value={streamTargetIP}
                  onChange={(e) => setStreamTargetIP(e.target.value)}
                />
                {streamPresetID === 'custom' && (
                  <>
                    <FormControl size="small" fullWidth>
                      <InputLabel id="stream-proto-label">Protocol</InputLabel>
                      <Select
                        labelId="stream-proto-label"
                        label="Protocol"
                        value={streamProto}
                        onChange={(e) => setStreamProto(e.target.value as 'tcp' | 'udp' | 'both')}
                      >
                        <MenuItem value="both">TCP + UDP</MenuItem>
                        <MenuItem value="tcp">TCP Only</MenuItem>
                        <MenuItem value="udp">UDP Only</MenuItem>
                      </Select>
                    </FormControl>
                    <TextField
                      size="small"
                      required
                      label="Port(s) (comma-separated)"
                      placeholder="47984, 47989, 48010"
                      value={streamPorts}
                      onChange={(e) => setStreamPorts(e.target.value)}
                    />
                  </>
                )}
              </>
            )}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setAddOpen(false)} disabled={savingEdit}>
            Cancel
          </Button>
          <Button
            variant="contained"
            onClick={() => void handleCreateSite()}
            disabled={
              savingEdit ||
              installingStream ||
              !newFilename.trim() ||
              (newSiteKind === 'http'
                ? !newDomain.trim() || !newUpstream.trim()
                : !streamTargetIP.trim() || !status?.stream_supported)
            }
          >
            {savingEdit ? 'Creating…' : 'Create & Reload'}
          </Button>
        </DialogActions>
      </Dialog>

      {/* External 3rd-Party Nginx UI Link Settings Dialog */}
      <Dialog open={settingsOpen} onClose={() => !savingSettings && setSettingsOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>Nginx Manager &amp; 3rd-Party UI Link</DialogTitle>
        <DialogContent>
          <Stack spacing={1.5} sx={{ mt: 1 }}>
            <Typography variant="body2" color="text.secondary">
              Link an optional external nginx management UI (such as{' '}
              <a href="https://github.com/0xJacky/nginx-ui" target="_blank" rel="noopener noreferrer">
                nginx-ui
              </a>
              ) to jump to full advanced controls directly from this page (LAN-only).
            </Typography>
            <TextField
              size="small"
              label="External Nginx UI URL"
              placeholder="http://192.0.2.20:9000"
              value={extURL}
              onChange={(e) => setExtURL(e.target.value)}
            />
            <TextField
              size="small"
              label="Button Label"
              placeholder="Nginx UI"
              value={extLabel}
              onChange={(e) => setExtLabel(e.target.value)}
            />
            {status && status.nodes.length > 0 && (
              <FormControl size="small" fullWidth>
                <InputLabel id="nginx-default-node-label">Default OpenWRT Router</InputLabel>
                <Select
                  labelId="nginx-default-node-label"
                  label="Default OpenWRT Router"
                  value={defaultNode}
                  onChange={(e) => setDefaultNode(e.target.value)}
                >
                  {status.nodes.map((n) => (
                    <MenuItem key={n.id} value={n.id}>
                      {n.name}
                    </MenuItem>
                  ))}
                </Select>
              </FormControl>
            )}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setSettingsOpen(false)} disabled={savingSettings}>
            Cancel
          </Button>
          <Button variant="contained" onClick={() => void handleSaveSettings()} disabled={savingSettings}>
            {savingSettings ? 'Saving…' : 'Save Settings'}
          </Button>
        </DialogActions>
      </Dialog>
    </Stack>
  );
}
