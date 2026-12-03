import { useCallback, useEffect, useState } from 'react';
import {
  Alert,
  Box,
  Card,
  CardContent,
  Chip,
  CircularProgress,
  Paper,
  Stack,
  Switch,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Typography,
} from '@mui/material';
import WarningAmberOutlinedIcon from '@mui/icons-material/WarningAmberOutlined';

import { api, DHCPServer, EnvironmentSnapshot } from '../api/client';
import { useAuth } from '../context/AuthContext';

export function DHCPPage() {
  const { auth } = useAuth();
  const canEdit = auth?.can_edit ?? false;

  const [env, setEnv] = useState<EnvironmentSnapshot | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      setError(null);
      setEnv(await api.getEnvironment());
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load DHCP data');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const handleToggleExpected = async (srv: DHCPServer) => {
    try {
      await api.updateDHCPServer(srv.id, !srv.expected, srv.notes ?? '');
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to update DHCP server');
    }
  };

  if (loading) {
    return (
      <Box sx={{ display: 'flex', justifyContent: 'center', py: 6 }}>
        <CircularProgress />
      </Box>
    );
  }

  const nodeNames = new Map((env?.nodes ?? []).map((n) => [n.id, n.display_name]));
  const servers = env?.dhcp_servers ?? [];
  const pools = env?.dhcp_pools ?? [];

  const unexpectedServers = servers.filter((s) => !s.expected);
  const serversBySubnet = new Map<string, number>();
  for (const s of servers) {
    if (s.subnet_cidr) {
      serversBySubnet.set(s.subnet_cidr, (serversBySubnet.get(s.subnet_cidr) ?? 0) + 1);
    }
  }
  const conflictSubnets = [...serversBySubnet.entries()].filter(([, count]) => count > 1).map(([sub]) => sub);

  return (
    <Stack spacing={3}>
      <Box>
        <Typography variant="h5">DHCP Servers &amp; Pools</Typography>
        <Typography variant="body2" color="text.secondary">
          Detected OpenWRT-hosted, relay, and external DHCP servers across your network plus OpenWRT pool settings.
        </Typography>
      </Box>

      {error && <Alert severity="error">{error}</Alert>}

      {unexpectedServers.length > 0 && (
        <Alert severity="error" icon={<WarningAmberOutlinedIcon />}>
          {unexpectedServers.length} unexpected (potential rogue) DHCP server(s) flagged.
        </Alert>
      )}
      {conflictSubnets.length > 0 && (
        <Alert severity="warning">
          Multiple DHCP servers detected on subnet(s): {conflictSubnets.join(', ')}.
        </Alert>
      )}

      <Box>
        <Typography variant="h6" gutterBottom>
          Detected DHCP Servers ({servers.length})
        </Typography>
        {servers.length === 0 ? (
          <Card>
            <CardContent sx={{ py: 4, textAlign: 'center' }}>
              <Typography variant="body2" color="text.secondary">
                No DHCP servers detected yet. Run node discovery to inspect OpenWRT DHCP configs and upstream leases.
              </Typography>
            </CardContent>
          </Card>
        ) : (
          <TableContainer component={Paper} variant="outlined" sx={{ borderRadius: 4 }}>
            <Table>
              <TableHead>
                <TableRow>
                  <TableCell>Server IP</TableCell>
                  <TableCell>Source</TableCell>
                  <TableCell>VLAN / Subnet</TableCell>
                  <TableCell>Observed On</TableCell>
                  <TableCell align="right">Expected</TableCell>
                </TableRow>
              </TableHead>
              <TableBody>
                {servers.map((srv) => (
                  <TableRow key={srv.id} hover>
                    <TableCell>
                      <Typography variant="body2" fontWeight={600}>
                        {srv.server_ip}
                      </Typography>
                      {srv.notes && (
                        <Typography variant="caption" color="text.secondary">
                          {srv.notes}
                        </Typography>
                      )}
                    </TableCell>
                    <TableCell>
                      <Chip size="small" label={srv.source_type} variant="outlined" />
                    </TableCell>
                    <TableCell>
                      {srv.vlan_id ? `VLAN ${srv.vlan_id}` : '—'}
                      {srv.subnet_cidr ? ` · ${srv.subnet_cidr}` : ''}
                    </TableCell>
                    <TableCell>{srv.node_id ? nodeNames.get(srv.node_id) ?? srv.node_id : 'Network'}</TableCell>
                    <TableCell align="right">
                      <Chip
                        size="small"
                        label={srv.expected ? 'Expected' : 'Unexpected'}
                        color={srv.expected ? 'success' : 'error'}
                        variant="outlined"
                        sx={{ mr: 1 }}
                      />
                      <Switch
                        size="small"
                        checked={srv.expected}
                        disabled={!canEdit}
                        onChange={() => void handleToggleExpected(srv)}
                        inputProps={{ 'aria-label': `Mark DHCP server ${srv.server_ip} expected` }}
                      />
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </TableContainer>
        )}
      </Box>

      <Box>
        <Typography variant="h6" gutterBottom>
          OpenWRT DHCP Pools ({pools.length})
        </Typography>
        {pools.length === 0 ? (
          <Card>
            <CardContent sx={{ py: 3, textAlign: 'center' }}>
              <Typography variant="body2" color="text.secondary">
                No OpenWRT DHCP pools discovered yet.
              </Typography>
            </CardContent>
          </Card>
        ) : (
          <TableContainer component={Paper} variant="outlined" sx={{ borderRadius: 4 }}>
            <Table>
              <TableHead>
                <TableRow>
                  <TableCell>Node</TableCell>
                  <TableCell>Interface / VLAN</TableCell>
                  <TableCell>IPv4 Pool</TableCell>
                  <TableCell>Lease Time</TableCell>
                  <TableCell>DHCPv6 / RA</TableCell>
                  <TableCell>Status</TableCell>
                </TableRow>
              </TableHead>
              <TableBody>
                {pools.map((p) => (
                  <TableRow key={p.id} hover>
                    <TableCell>{nodeNames.get(p.node_id) ?? p.node_id}</TableCell>
                    <TableCell>
                      {p.interface_name} {p.vlan_id ? `(VLAN ${p.vlan_id})` : ''}
                    </TableCell>
                    <TableCell>
                      {p.limit_count > 0 ? `start ${p.start_offset}, limit ${p.limit_count}` : '—'}
                    </TableCell>
                    <TableCell>{p.lease_time || '—'}</TableCell>
                    <TableCell>
                      {p.dhcpv6_mode || 'off'} / {p.ra_mode || 'off'}
                    </TableCell>
                    <TableCell>
                      <Chip
                        size="small"
                        label={p.enabled ? 'Enabled' : 'Ignored'}
                        color={p.enabled ? 'success' : 'default'}
                        variant="outlined"
                      />
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </TableContainer>
        )}
      </Box>
    </Stack>
  );
}
