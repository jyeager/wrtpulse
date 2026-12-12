import { useEffect, useState } from 'react';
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
  IconButton,
  InputAdornment,
  Stack,
  TextField,
  Tooltip,
  Typography,
} from '@mui/material';
import KeyOutlinedIcon from '@mui/icons-material/KeyOutlined';
import ContentCopyOutlinedIcon from '@mui/icons-material/ContentCopyOutlined';
import DownloadOutlinedIcon from '@mui/icons-material/DownloadOutlined';
import VisibilityOutlinedIcon from '@mui/icons-material/VisibilityOutlined';
import VisibilityOffOutlinedIcon from '@mui/icons-material/VisibilityOffOutlined';
import CheckCircleOutlineIcon from '@mui/icons-material/CheckCircleOutline';
import WarningAmberOutlinedIcon from '@mui/icons-material/WarningAmberOutlined';

import { api, EncryptionKeyBackup, EncryptionKeyStatus } from '../api/client';

interface EncryptionKeyCardProps {
  onToast?: (msg: string) => void;
}

export function EncryptionKeyCard({ onToast }: EncryptionKeyCardProps) {
  const [status, setStatus] = useState<EncryptionKeyStatus | null>(null);
  const [error, setError] = useState<string | null>(null);

  const [dialogOpen, setDialogOpen] = useState(false);
  const [retrieving, setRetrieving] = useState(false);
  const [backup, setBackup] = useState<EncryptionKeyBackup | null>(null);
  const [showKey, setShowKey] = useState(false);

  useEffect(() => {
    void api
      .getEncryptionStatus()
      .then(setStatus)
      .catch((err) => setError(err instanceof Error ? err.message : 'Failed to load encryption status'));
  }, []);

  const handleClose = () => {
    setDialogOpen(false);
    setBackup(null);
    setShowKey(false);
  };

  const handleRetrieve = async () => {
    setRetrieving(true);
    setError(null);
    try {
      const res = await api.retrieveEncryptionKeyBackup();
      setBackup(res);
      setShowKey(false);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to retrieve master key');
    } finally {
      setRetrieving(false);
    }
  };

  const handleCopy = async () => {
    if (!backup) return;
    try {
      await navigator.clipboard.writeText(backup.master_key_base64);
      onToast?.('Master encryption key copied to clipboard');
    } catch {
      onToast?.('Failed to copy key — select and copy manually');
    }
  };

  const handleDownload = () => {
    if (!backup) return;
    const blob = new Blob([`${backup.master_key_base64}\n`], { type: 'text/plain;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = backup.filename || 'wrtpulse_master_key';
    document.body.appendChild(a);
    a.click();
    document.body.removeChild(a);
    URL.revokeObjectURL(url);
    onToast?.(`Downloaded ${backup.filename || 'wrtpulse_master_key'}`);
  };

  const sourceLabel = (src: string) => {
    switch (src) {
      case 'docker_secret':
        return 'Separated · Docker Secret';
      case 'env':
        return 'Separated · Env Variable';
      case 'data_keyfile':
        return 'Stored Alongside DB';
      default:
        return src;
    }
  };

  return (
    <>
      <Card variant="outlined">
        <CardContent>
          <Stack spacing={1.5}>
            <Stack
              direction={{ xs: 'column', sm: 'row' }}
              justifyContent="space-between"
              alignItems={{ xs: 'flex-start', sm: 'center' }}
              spacing={1}
            >
              <Stack direction="row" spacing={1} alignItems="center">
                <KeyOutlinedIcon color="primary" />
                <Typography variant="h6">Master Encryption Key &amp; Backup</Typography>
              </Stack>
              <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap" useFlexGap>
                {status && (
                  <Chip
                    size="small"
                    icon={status.separated_from_db ? <CheckCircleOutlineIcon /> : <WarningAmberOutlinedIcon />}
                    color={status.separated_from_db ? 'success' : 'warning'}
                    label={sourceLabel(status.source)}
                  />
                )}
                <Button
                  size="small"
                  variant="outlined"
                  startIcon={<DownloadOutlinedIcon />}
                  onClick={() => setDialogOpen(true)}
                  disabled={!status}
                >
                  Retrieve Key for Backup
                </Button>
              </Stack>
            </Stack>

            <Typography variant="body2" color="text.secondary">
              Router credentials, external syslog SSH secrets, OAuth client secrets, and alert webhook tokens are
              encrypted at rest with <strong>{status?.algorithm ?? 'AES-256-GCM'}</strong>. Admin login passwords use
              one-way salted <strong>Argon2id</strong> hashes and cannot be decrypted.
            </Typography>

            {error && <Alert severity="error">{error}</Alert>}

            {status && (
              <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
                <Chip size="small" variant="outlined" label={`Fingerprint: ${status.fingerprint}`} />
                {status.key_path && <Chip size="small" variant="outlined" label={`Path: ${status.key_path}`} />}
              </Stack>
            )}

            {status && !status.separated_from_db && (
              <Alert severity="warning">
                The master key is currently stored in <code>/data/.master.key</code> alongside{' '}
                <code>wrtpulse.db</code>. For Docker deployments, retrieve a backup copy below and mount it as a
                separate Docker secret at <code>deploy/secrets/wrtpulse_master_key</code> (or run{' '}
                <code>./deploy/install.sh</code>) so database backups and encryption keys stay isolated.
              </Alert>
            )}
          </Stack>
        </CardContent>
      </Card>

      <Dialog open={dialogOpen} onClose={handleClose} maxWidth="sm" fullWidth>
        <DialogTitle>Retrieve Master Encryption Key for Backup</DialogTitle>
        <DialogContent>
          <Stack spacing={2} sx={{ mt: 0.5 }}>
            <Alert severity="warning">
              Anyone with both this master key and your <code>wrtpulse.db</code> file can decrypt stored router,
              syslog, OAuth, and alert webhook credentials. Store it offline in a password manager. This retrieval is
              recorded in the Security Audit Log.
            </Alert>

            {!backup ? (
              <Typography variant="body2" color="text.secondary">
                Click <strong>Retrieve Key</strong> below to fetch the active 256-bit base64 master key for backup or
                Docker secret migration (<code>deploy/secrets/wrtpulse_master_key</code>).
              </Typography>
            ) : (
              <Stack spacing={1.5}>
                <TextField
                  label="Master Encryption Key (Base64)"
                  fullWidth
                  size="small"
                  type={showKey ? 'text' : 'password'}
                  value={backup.master_key_base64}
                  slotProps={{
                    input: {
                      readOnly: true,
                      sx: { fontFamily: 'monospace' },
                      endAdornment: (
                        <InputAdornment position="end">
                          <Tooltip title={showKey ? 'Hide key' : 'Reveal key'}>
                            <IconButton size="small" onClick={() => setShowKey((v) => !v)} edge="end">
                              {showKey ? <VisibilityOffOutlinedIcon fontSize="small" /> : <VisibilityOutlinedIcon fontSize="small" />}
                            </IconButton>
                          </Tooltip>
                          <Tooltip title="Copy to clipboard">
                            <IconButton size="small" onClick={() => void handleCopy()} edge="end">
                              <ContentCopyOutlinedIcon fontSize="small" />
                            </IconButton>
                          </Tooltip>
                        </InputAdornment>
                      ),
                    },
                  }}
                />
                <Box sx={{ display: 'flex', gap: 1, flexWrap: 'wrap' }}>
                  <Button variant="contained" size="small" startIcon={<DownloadOutlinedIcon />} onClick={handleDownload}>
                    Download {backup.filename}
                  </Button>
                  <Button variant="outlined" size="small" startIcon={<ContentCopyOutlinedIcon />} onClick={() => void handleCopy()}>
                    Copy Key
                  </Button>
                </Box>
                <Typography variant="caption" color="text.secondary">
                  Fingerprint: <code>{backup.fingerprint}</code> · Save as{' '}
                  <code>deploy/secrets/wrtpulse_master_key</code> (mode <code>0600</code>) for Docker Compose secret
                  separation.
                </Typography>
              </Stack>
            )}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={handleClose}>Close</Button>
          {!backup && (
            <Button variant="contained" color="warning" onClick={() => void handleRetrieve()} disabled={retrieving}>
              {retrieving ? 'Retrieving…' : 'Retrieve Key'}
            </Button>
          )}
        </DialogActions>
      </Dialog>
    </>
  );
}
