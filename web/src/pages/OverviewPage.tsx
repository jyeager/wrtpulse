import { useCallback, useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import {
  Alert,
  Box,
  Button,
  Card,
  CardContent,
  Chip,
  CircularProgress,
  List,
  ListItem,
  ListItemText,
  Stack,
  Typography,
} from '@mui/material';
import RouterOutlinedIcon from '@mui/icons-material/RouterOutlined';
import LanOutlinedIcon from '@mui/icons-material/LanOutlined';
import DnsOutlinedIcon from '@mui/icons-material/DnsOutlined';
import WifiOutlinedIcon from '@mui/icons-material/WifiOutlined';
import HubOutlinedIcon from '@mui/icons-material/HubOutlined';
import AddIcon from '@mui/icons-material/Add';
import RefreshIcon from '@mui/icons-material/Refresh';

import { api, EnvironmentChange, EnvironmentSnapshot } from '../api/client';
import { useAuth } from '../context/AuthContext';

export function OverviewPage() {
  const navigate = useNavigate();
  const { auth } = useAuth();
  const canEdit = auth?.can_edit ?? false;

  const [env, setEnv] = useState<EnvironmentSnapshot | null>(null);
  const [changes, setChanges] = useState<EnvironmentChange[]>([]);
  const [loading, setLoading] = useState(true);
  const [scanning, setScanning] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      setError(null);
      const [envData, chgData] = await Promise.all([api.getEnvironment(), api.listChanges()]);
      setEnv(envData);
      setChanges(chgData.changes);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load environment');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const handleRescan = async () => {
    setScanning(true);
    try {
      await api.discoverAll();
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to rescan environment');
    } finally {
      setScanning(false);
    }
  };

  if (loading) {
    return (
      <Box sx={{ display: 'flex', justifyContent: 'center', py: 8 }}>
        <CircularProgress />
      </Box>
    );
  }

  if (error) {
    return <Alert severity="error">{error}</Alert>;
  }

  const cards = [
    { label: 'OpenWRT Nodes', value: env?.nodes.length ?? 0, icon: <RouterOutlinedIcon color="primary" />, to: '/nodes' },
    { label: 'VLANs', value: env?.vlans.length ?? 0, icon: <LanOutlinedIcon color="primary" />, to: '/vlans' },
    { label: 'DHCP Servers', value: env?.dhcp_servers.length ?? 0, icon: <DnsOutlinedIcon color="primary" />, to: '/dhcp' },
    { label: 'Wi-Fi Networks', value: env?.wireless_vifs.length ?? 0, icon: <WifiOutlinedIcon color="primary" />, to: '/wireless' },
    { label: 'Topology Links', value: (env?.topology_links ?? []).filter((l) => !l.suppressed).length, icon: <HubOutlinedIcon color="primary" />, to: '/topology' },
  ];

  return (
    <Stack spacing={3}>
      <Stack direction={{ xs: 'column', sm: 'row' }} justifyContent="space-between" alignItems={{ xs: 'stretch', sm: 'center' }} spacing={1.5}>
        <Box>
          <Typography variant="h5" gutterBottom>
            Environment Overview
          </Typography>
          <Typography variant="body2" color="text.secondary">
            Hydrated from persistent SQLite storage on startup.
          </Typography>
        </Box>
        {canEdit && (env?.nodes.length ?? 0) > 0 && (
          <Button variant="outlined" startIcon={<RefreshIcon />} disabled={scanning} onClick={() => void handleRescan()}>
            {scanning ? 'Rescanning...' : 'Rescan Environment'}
          </Button>
        )}
      </Stack>

      {(env?.nodes.length ?? 0) === 0 && (
        <Alert
          severity="info"
          action={
            <Button color="inherit" size="small" startIcon={<AddIcon />} onClick={() => navigate('/nodes')}>
              Add Node
            </Button>
          }
        >
          No OpenWRT nodes registered yet. Add your primary router or mount a <code>/data/nodes.yaml</code> seed file to get started.
        </Alert>
      )}

      <Box
        sx={{
          display: 'grid',
          gridTemplateColumns: {
            xs: '1fr',
            sm: 'repeat(2, minmax(0, 1fr))',
            md: 'repeat(3, minmax(0, 1fr))',
            lg: 'repeat(5, minmax(0, 1fr))',
          },
          gap: 2,
        }}
      >
        {cards.map((c) => (
          <Card
            key={c.label}
            onClick={() => navigate(c.to)}
            sx={{
              cursor: 'pointer',
              transition: 'border-color 150ms ease, transform 150ms ease',
              '&:hover': { borderColor: 'primary.main', transform: 'translateY(-1px)' },
            }}
          >
            <CardContent>
              <Stack direction="row" justifyContent="space-between" alignItems="center" mb={1}>
                <Typography variant="body2" color="text.secondary">
                  {c.label}
                </Typography>
                {c.icon}
              </Stack>
              <Typography variant="h4" fontWeight={600}>
                {c.value}
              </Typography>
            </CardContent>
          </Card>
        ))}
      </Box>

      {changes.length > 0 && (
        <Card>
          <CardContent>
            <Typography variant="h6" gutterBottom>
              Recent Environment Drift &amp; Changes
            </Typography>
            <List dense disablePadding>
              {changes.slice(0, 8).map((ch) => (
                <ListItem key={ch.id} divider disableGutters>
                  <ListItemText
                    primary={ch.summary}
                    secondary={new Date(ch.detected_at).toLocaleString()}
                  />
                  <Chip size="small" variant="outlined" label={ch.change_type} />
                </ListItem>
              ))}
            </List>
          </CardContent>
        </Card>
      )}
    </Stack>
  );
}
