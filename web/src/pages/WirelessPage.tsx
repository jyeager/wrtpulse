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
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Typography,
} from '@mui/material';

import { api, EnvironmentSnapshot } from '../api/client';

export function WirelessPage() {
  const [env, setEnv] = useState<EnvironmentSnapshot | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      setError(null);
      setEnv(await api.getEnvironment());
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load wireless networks');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  if (loading) {
    return (
      <Box sx={{ display: 'flex', justifyContent: 'center', py: 6 }}>
        <CircularProgress />
      </Box>
    );
  }

  const nodeNames = new Map((env?.nodes ?? []).map((n) => [n.id, n.display_name]));
  const radios = env?.wireless_radios ?? [];
  const vifs = env?.wireless_vifs ?? [];
  const meshVLANsByNode = new Map<string, number[]>();
  for (const l of env?.topology_links ?? []) {
    if (l.suppressed || (l.medium !== 'wireless_mesh' && l.medium !== 'wireless_backhaul')) continue;
    const addToNode = (nodeId: string) => {
      const existing = new Set(meshVLANsByNode.get(nodeId) ?? []);
      for (const vid of l.vlan_ids) existing.add(vid);
      meshVLANsByNode.set(nodeId, [...existing].sort((a, b) => a - b));
    };
    if (l.source_kind === 'node') addToNode(l.source_id);
    if (l.target_kind === 'node') addToNode(l.target_id);
  }

  return (
    <Stack spacing={3}>
      <Box>
        <Typography variant="h5">Wireless Networks (Wi-Fi)</Typography>
        <Typography variant="body2" color="text.secondary">
          Discovered SSIDs, mesh backhauls, VLAN bindings, roaming flags, and physical radios across OpenWRT nodes.
        </Typography>
      </Box>

      {error && <Alert severity="error">{error}</Alert>}

      <Box>
        <Typography variant="h6" gutterBottom>
          SSIDs &amp; Wireless Interfaces ({vifs.length})
        </Typography>
        {vifs.length === 0 ? (
          <Card>
            <CardContent sx={{ py: 4, textAlign: 'center' }}>
              <Typography variant="body2" color="text.secondary">
                No wireless interfaces discovered yet. Run node discovery to inspect OpenWRT radios and SSIDs.
              </Typography>
            </CardContent>
          </Card>
        ) : (
          <TableContainer component={Paper} variant="outlined" sx={{ borderRadius: 4 }}>
            <Table>
              <TableHead>
                <TableRow>
                  <TableCell>SSID / Mesh ID</TableCell>
                  <TableCell>OpenWRT Node</TableCell>
                  <TableCell>Mode &amp; Security</TableCell>
                  <TableCell>VLAN / Network</TableCell>
                  <TableCell>Features</TableCell>
                </TableRow>
              </TableHead>
              <TableBody>
                {vifs.map((v) => (
                  <TableRow key={v.id} hover>
                    <TableCell>
                      <Typography variant="body2" fontWeight={600}>
                        {v.ssid || v.mesh_id || '(unnamed)'}
                      </Typography>
                      {v.bssid && (
                        <Typography variant="caption" color="text.secondary">
                          {v.bssid} · {v.radio_name}
                        </Typography>
                      )}
                    </TableCell>
                    <TableCell>{nodeNames.get(v.node_id) ?? v.node_id}</TableCell>
                    <TableCell>
                      <Chip size="small" label={v.mode.toUpperCase()} variant="outlined" sx={{ mr: 0.75 }} />
                      <Typography variant="caption" color="text.secondary">
                        {v.encryption || 'open'}
                      </Typography>
                    </TableCell>
                    <TableCell>
                      {v.mode === 'mesh' ? (
                        (() => {
                          const vids = new Set<number>(meshVLANsByNode.get(v.node_id) ?? []);
                          if (v.vlan_id) vids.add(v.vlan_id);
                          const sorted = [...vids].sort((a, b) => a - b);
                          return sorted.length > 0 ? (
                            <Stack direction="row" spacing={0.5} flexWrap="wrap" useFlexGap alignItems="center">
                              {sorted.map((vid) => (
                                <Chip key={vid} size="small" variant="outlined" label={`VLAN ${vid}`} />
                              ))}
                              {v.network_name && (
                                <Typography variant="caption" color="text.secondary">
                                  ({v.network_name})
                                </Typography>
                              )}
                            </Stack>
                          ) : (
                            <>— {v.network_name ? `(${v.network_name})` : ''}</>
                          );
                        })()
                      ) : (
                        <>
                          {v.vlan_id ? `VLAN ${v.vlan_id}` : '—'} {v.network_name ? `(${v.network_name})` : ''}
                        </>
                      )}
                    </TableCell>
                    <TableCell>
                      <Stack direction="row" spacing={0.5} flexWrap="wrap" useFlexGap>
                        {v.roaming_80211r && <Chip size="small" color="primary" variant="outlined" label="802.11r" />}
                        {v.mode === 'mesh' && <Chip size="small" color="secondary" variant="outlined" label="Mesh Path" />}
                        {v.hidden && <Chip size="small" variant="outlined" label="Hidden" />}
                        {v.disabled && <Chip size="small" color="warning" variant="outlined" label="Disabled" />}
                      </Stack>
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
          Physical Radios ({radios.length})
        </Typography>
        <Box
          sx={{
            display: 'grid',
            gridTemplateColumns: { xs: '1fr', sm: 'repeat(2, 1fr)', md: 'repeat(3, 1fr)' },
            gap: 2,
          }}
        >
          {radios.map((r) => (
            <Card key={r.id}>
              <CardContent>
                <Stack direction="row" justifyContent="space-between" alignItems="center" mb={1}>
                  <Typography variant="subtitle1" fontWeight={600}>
                    {nodeNames.get(r.node_id) ?? r.node_id} · {r.name}
                  </Typography>
                  <Chip size="small" label={r.band || 'Radio'} color="primary" variant="outlined" />
                </Stack>
                <Typography variant="body2" color="text.secondary">
                  Ch {r.channel || 'auto'} · {r.channel_width || r.hw_mode || '—'} ·{' '}
                  {r.tx_power_dbm ? `${r.tx_power_dbm} dBm` : 'auto TX'} {r.country ? `· ${r.country}` : ''}
                </Typography>
              </CardContent>
            </Card>
          ))}
        </Box>
      </Box>
    </Stack>
  );
}
