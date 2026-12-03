import { useCallback, useEffect, useState } from 'react';
import {
  Alert,
  Box,
  Card,
  CardContent,
  Chip,
  CircularProgress,
  FormControlLabel,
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
  useMediaQuery,
  useTheme,
} from '@mui/material';
import ShieldOutlinedIcon from '@mui/icons-material/ShieldOutlined';

import { api, EnvironmentSnapshot, VLAN } from '../api/client';
import { useAuth } from '../context/AuthContext';

export function VLANsPage() {
  const theme = useTheme();
  const isMobile = useMediaQuery(theme.breakpoints.down('md'));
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
      setError(err instanceof Error ? err.message : 'Failed to load VLANs');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const handleToggleTrust = async (v: VLAN) => {
    try {
      await api.updateVLANTrust(v.id, !v.trusted_internal);
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to update VLAN trust');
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
  const vlans = env?.vlans ?? [];

  return (
    <Stack spacing={2.5}>
      <Box>
        <Typography variant="h5">VLAN Setups</Typography>
        <Typography variant="body2" color="text.secondary">
          Discovered OpenWRT bridge-vlan / DSA definitions, port tagging, subnets, and per-VLAN internal trust policy (PRD 0005).
        </Typography>
      </Box>

      {error && <Alert severity="error">{error}</Alert>}

      {vlans.length === 0 ? (
        <Card>
          <CardContent sx={{ textAlign: 'center', py: 5 }}>
            <Typography variant="h6" gutterBottom>
              No VLANs discovered yet
            </Typography>
            <Typography variant="body2" color="text.secondary">
              Add an OpenWRT node and click <strong>Discover</strong> to automatically collect DSA bridge VLANs and subnets.
            </Typography>
          </CardContent>
        </Card>
      ) : isMobile ? (
        <Stack spacing={1.5}>
          {vlans.map((v) => (
            <Card key={v.id}>
              <CardContent>
                <Stack direction="row" justifyContent="space-between" alignItems="center" mb={1}>
                  <Typography variant="subtitle1" fontWeight={600}>
                    VLAN {v.vlan_id} · {v.name}
                  </Typography>
                  <Chip size="small" label={nodeNames.get(v.node_id) ?? v.node_id} variant="outlined" />
                </Stack>
                <Typography variant="body2" color="text.secondary" mb={1}>
                  {v.subnet_cidr || 'L2-only'} {v.gateway_ip ? `· GW ${v.gateway_ip}` : ''}
                </Typography>
                <Stack direction="row" spacing={0.5} flexWrap="wrap" useFlexGap mb={1}>
                  {v.ports.map((p) => (
                    <Chip
                      key={p.port_name}
                      size="small"
                      label={`${p.port_name}:${p.tagged ? 'T' : 'U'}${p.pvid ? '*' : ''}`}
                      color={p.tagged ? 'primary' : 'default'}
                      variant="outlined"
                    />
                  ))}
                </Stack>
                <FormControlLabel
                  control={
                    <Switch
                      size="small"
                      checked={v.trusted_internal}
                      disabled={!canEdit}
                      onChange={() => void handleToggleTrust(v)}
                    />
                  }
                  label={v.trusted_internal ? 'Trusted internal VLAN' : 'Untrusted (OAuth required)'}
                />
              </CardContent>
            </Card>
          ))}
        </Stack>
      ) : (
        <TableContainer component={Paper} variant="outlined" sx={{ borderRadius: 4 }}>
          <Table>
            <TableHead>
              <TableRow>
                <TableCell>VLAN</TableCell>
                <TableCell>OpenWRT Node</TableCell>
                <TableCell>Subnet / Gateway</TableCell>
                <TableCell>Ports (Tagged / Untagged)</TableCell>
                <TableCell align="right">Internal Trust</TableCell>
              </TableRow>
            </TableHead>
            <TableBody>
              {vlans.map((v) => (
                <TableRow key={v.id} hover>
                  <TableCell>
                    <Typography variant="body2" fontWeight={600}>
                      VLAN {v.vlan_id}
                    </Typography>
                    <Typography variant="caption" color="text.secondary">
                      {v.name} {v.bridge_name ? `(${v.bridge_name})` : ''}
                    </Typography>
                  </TableCell>
                  <TableCell>{nodeNames.get(v.node_id) ?? v.node_id}</TableCell>
                  <TableCell>
                    <Typography variant="body2">{v.subnet_cidr || 'L2 Trunk / No L3 IP'}</Typography>
                    {v.gateway_ip && (
                      <Typography variant="caption" color="text.secondary">
                        GW {v.gateway_ip}
                      </Typography>
                    )}
                  </TableCell>
                  <TableCell>
                    <Stack direction="row" spacing={0.5} flexWrap="wrap" useFlexGap>
                      {v.ports.length === 0 ? (
                        <Typography variant="caption" color="text.secondary">
                          —
                        </Typography>
                      ) : (
                        v.ports.map((p) => (
                          <Chip
                            key={p.port_name}
                            size="small"
                            label={`${p.port_name}:${p.tagged ? 'T' : 'U'}${p.pvid ? '*' : ''}`}
                            color={p.tagged ? 'primary' : 'default'}
                            variant="outlined"
                          />
                        ))
                      )}
                    </Stack>
                  </TableCell>
                  <TableCell align="right">
                    <Stack direction="row" spacing={1} justifyContent="flex-end" alignItems="center">
                      <Chip
                        size="small"
                        icon={<ShieldOutlinedIcon />}
                        label={v.trusted_internal ? 'Trusted' : 'Untrusted'}
                        color={v.trusted_internal ? 'success' : 'warning'}
                        variant="outlined"
                      />
                      <Switch
                        size="small"
                        checked={v.trusted_internal}
                        disabled={!canEdit}
                        onChange={() => void handleToggleTrust(v)}
                        inputProps={{ 'aria-label': `Toggle internal trust for VLAN ${v.vlan_id}` }}
                      />
                    </Stack>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </TableContainer>
      )}
    </Stack>
  );
}
