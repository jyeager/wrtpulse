import React, { useEffect, useState } from 'react';
import {
  Alert,
  Box,
  Button,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormControl,
  FormControlLabel,
  InputLabel,
  MenuItem,
  Select,
  Stack,
  Switch,
  TextField,
  useMediaQuery,
  useTheme,
} from '@mui/material';
import { NodeInput, OpenWRTNode, TransportType } from '../api/client';

interface NodeDialogProps {
  open: boolean;
  editing: OpenWRTNode | null;
  onClose: () => void;
  onSave: (input: NodeInput) => Promise<void>;
}

export function NodeDialog({ open, editing, onClose, onSave }: NodeDialogProps) {
  const theme = useTheme();
  const isMobile = useMediaQuery(theme.breakpoints.down('sm'));

  const [displayName, setDisplayName] = useState('');
  const [host, setHost] = useState('');
  const [transport, setTransport] = useState<TransportType>('ssh');
  const [port, setPort] = useState('22');
  const [useTLS, setUseTLS] = useState(false);
  const [tlsSkipVerify, setTLSSkipVerify] = useState(true);
  const [username, setUsername] = useState('root');
  const [authMethod, setAuthMethod] = useState<'password' | 'key'>('password');
  const [password, setPassword] = useState('');
  const [sshKey, setSSHKey] = useState('');
  const [roleOverride, setRoleOverride] = useState('');
  const [portCount, setPortCount] = useState('');
  const [tagsRaw, setTagsRaw] = useState('');
  const [notes, setNotes] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!open) return;
    setError(null);
    if (editing) {
      setDisplayName(editing.display_name);
      setHost(editing.host);
      setTransport(editing.transport);
      setPort(String(editing.port));
      setUseTLS(editing.use_tls);
      setTLSSkipVerify(editing.tls_skip_verify);
      setUsername(editing.username);
      setAuthMethod(editing.auth_method);
      setPassword('');
      setSSHKey('');
      setRoleOverride(editing.role_override ?? '');
      setPortCount(editing.port_count ? String(editing.port_count) : '');
      setTagsRaw(editing.tags.join(', '));
      setNotes(editing.notes ?? '');
    } else {
      setDisplayName('');
      setHost('');
      setTransport('ssh');
      setPort('22');
      setUseTLS(false);
      setTLSSkipVerify(true);
      setUsername('root');
      setAuthMethod('password');
      setPassword('');
      setSSHKey('');
      setRoleOverride('');
      setPortCount('');
      setTagsRaw('');
      setNotes('');
    }
  }, [open, editing]);

  const handleTransportChange = (next: TransportType) => {
    setTransport(next);
    if (next === 'ssh') {
      setPort('22');
    } else {
      setAuthMethod('password');
      setPort(useTLS ? '443' : '80');
    }
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    setSubmitting(true);
    try {
      const parsedPort = Number.parseInt(port, 10);
      const parsedPortCount = Number.parseInt(portCount, 10);
      const tags = tagsRaw
        .split(',')
        .map((t) => t.trim())
        .filter(Boolean);

      const input: NodeInput = {
        display_name: displayName.trim() || host.trim(),
        host: host.trim(),
        transport,
        port: Number.isNaN(parsedPort) ? undefined : parsedPort,
        use_tls: transport === 'ubus' ? useTLS : false,
        tls_skip_verify: transport === 'ubus' && useTLS ? tlsSkipVerify : false,
        username: username.trim() || 'root',
        auth_method: transport === 'ubus' ? 'password' : authMethod,
        role_override: roleOverride,
        port_count: Number.isNaN(parsedPortCount) ? 0 : Math.max(0, parsedPortCount),
        tags,
        notes: notes.trim(),
      };
      if (password !== '') {
        input.password = password;
      }
      if (transport === 'ssh' && authMethod === 'key' && sshKey !== '') {
        input.ssh_key = sshKey;
      }

      await onSave(input);
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to save OpenWRT node');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Dialog open={open} onClose={onClose} fullScreen={isMobile} fullWidth maxWidth="sm">
      <form onSubmit={handleSubmit}>
        <DialogTitle>{editing ? 'Edit OpenWRT Node' : 'Add OpenWRT Node'}</DialogTitle>
        <DialogContent dividers>
          <Stack spacing={2} sx={{ pt: 0.5 }}>
            {error && <Alert severity="error">{error}</Alert>}

            <TextField
              label="Host / IP Address"
              placeholder="192.168.1.1"
              value={host}
              onChange={(e) => setHost(e.target.value)}
              required
              fullWidth
            />
            <TextField
              label="Display Name"
              placeholder="Main Gateway Router"
              value={displayName}
              onChange={(e) => setDisplayName(e.target.value)}
              fullWidth
            />

            <Box sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', sm: '1fr 120px' }, gap: 2 }}>
              <FormControl fullWidth>
                <InputLabel id="transport-label">Transport</InputLabel>
                <Select
                  labelId="transport-label"
                  label="Transport"
                  value={transport}
                  onChange={(e) => handleTransportChange(e.target.value as TransportType)}
                >
                  <MenuItem value="ssh">SSH (Dropbear / OpenSSH)</MenuItem>
                  <MenuItem value="ubus">ubus JSON-RPC (HTTP / HTTPS)</MenuItem>
                </Select>
              </FormControl>
              <TextField
                label="Port"
                type="number"
                value={port}
                onChange={(e) => setPort(e.target.value)}
                inputProps={{ min: 1, max: 65535 }}
                fullWidth
              />
            </Box>

            {transport === 'ubus' && (
              <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
                <FormControlLabel
                  control={
                    <Switch
                      checked={useTLS}
                      onChange={(e) => {
                        setUseTLS(e.target.checked);
                        setPort(e.target.checked ? '443' : '80');
                      }}
                    />
                  }
                  label="Use HTTPS"
                />
                {useTLS && (
                  <FormControlLabel
                    control={
                      <Switch
                        checked={tlsSkipVerify}
                        onChange={(e) => setTLSSkipVerify(e.target.checked)}
                      />
                    }
                    label="Allow self-signed cert"
                  />
                )}
              </Stack>
            )}

            <Box sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', sm: '1fr 1fr' }, gap: 2 }}>
              <TextField
                label="Username"
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                required
                fullWidth
              />
              {transport === 'ssh' && (
                <FormControl fullWidth>
                  <InputLabel id="auth-method-label">SSH Auth</InputLabel>
                  <Select
                    labelId="auth-method-label"
                    label="SSH Auth"
                    value={authMethod}
                    onChange={(e) => setAuthMethod(e.target.value as 'password' | 'key')}
                  >
                    <MenuItem value="password">Password</MenuItem>
                    <MenuItem value="key">SSH Private Key</MenuItem>
                  </Select>
                </FormControl>
              )}
            </Box>

            {authMethod === 'password' || transport === 'ubus' ? (
              <TextField
                label="Password"
                type="password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                helperText={
                  editing?.has_password
                    ? 'Leave blank to keep the stored encrypted password.'
                    : 'Stored encrypted at rest with AES-256-GCM.'
                }
                fullWidth
              />
            ) : (
              <TextField
                label="SSH Private Key (PEM)"
                multiline
                minRows={3}
                value={sshKey}
                onChange={(e) => setSSHKey(e.target.value)}
                helperText={
                  editing?.has_ssh_key
                    ? 'Leave blank to keep the stored encrypted SSH key.'
                    : 'Stored encrypted at rest with AES-256-GCM.'
                }
                fullWidth
              />
            )}

            <Box sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', sm: '1fr 120px 1fr' }, gap: 2 }}>
              <FormControl fullWidth>
                <InputLabel id="role-override-label">Role Override</InputLabel>
                <Select
                  labelId="role-override-label"
                  label="Role Override"
                  value={roleOverride}
                  onChange={(e) => setRoleOverride(e.target.value)}
                >
                  <MenuItem value="">Auto-detect</MenuItem>
                  <MenuItem value="gateway">Gateway / Main Router</MenuItem>
                  <MenuItem value="ap">Access Point (Dumb AP)</MenuItem>
                  <MenuItem value="mesh">Mesh Node</MenuItem>
                  <MenuItem value="switch">Switch / Bridge</MenuItem>
                  <MenuItem value="other">Other</MenuItem>
                </Select>
              </FormControl>
              <TextField
                label="Physical Ports"
                type="number"
                placeholder="5"
                value={portCount}
                onChange={(e) => setPortCount(e.target.value)}
                inputProps={{ min: 0, max: 64 }}
                fullWidth
              />
              <TextField
                label="Tags"
                placeholder="wan, upstairs"
                value={tagsRaw}
                onChange={(e) => setTagsRaw(e.target.value)}
                fullWidth
              />
            </Box>

            <TextField
              label="Notes"
              multiline
              minRows={2}
              value={notes}
              onChange={(e) => setNotes(e.target.value)}
              fullWidth
            />
          </Stack>
        </DialogContent>
        <DialogActions sx={{ px: 3, py: 2 }}>
          <Button onClick={onClose} disabled={submitting}>
            Cancel
          </Button>
          <Button type="submit" variant="contained" disabled={submitting}>
            {submitting ? 'Saving...' : editing ? 'Save Changes' : 'Add Node'}
          </Button>
        </DialogActions>
      </form>
    </Dialog>
  );
}
