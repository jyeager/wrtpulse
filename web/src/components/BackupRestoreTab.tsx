import { useEffect, useRef, useState } from 'react';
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
  Divider,
  FormControlLabel,
  IconButton,
  InputAdornment,
  LinearProgress,
  Radio,
  RadioGroup,
  Stack,
  Switch,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  TextField,
  Typography,
} from '@mui/material';
import DownloadOutlinedIcon from '@mui/icons-material/DownloadOutlined';
import UploadFileOutlinedIcon from '@mui/icons-material/UploadFileOutlined';
import FactCheckOutlinedIcon from '@mui/icons-material/FactCheckOutlined';
import RestoreOutlinedIcon from '@mui/icons-material/RestoreOutlined';
import StorageOutlinedIcon from '@mui/icons-material/StorageOutlined';
import VisibilityOutlinedIcon from '@mui/icons-material/VisibilityOutlined';
import VisibilityOffOutlinedIcon from '@mui/icons-material/VisibilityOffOutlined';
import CheckCircleOutlineIcon from '@mui/icons-material/CheckCircleOutline';
import WarningAmberOutlinedIcon from '@mui/icons-material/WarningAmberOutlined';
import SystemUpdateAltOutlinedIcon from '@mui/icons-material/SystemUpdateAltOutlined';
import ContentCopyOutlinedIcon from '@mui/icons-material/ContentCopyOutlined';

import {
  api,
  BackupCategory,
  BackupInspectResult,
  BackupRestoreResult,
  GitHubUpdateCheck,
  SystemUpdateStatus,
  SystemVersionInfo,
} from '../api/client';
import { EncryptionKeyCard } from './EncryptionKeyCard';

interface BackupRestoreTabProps {
  onToast?: (msg: string) => void;
  onRestored?: () => Promise<void> | void;
}

function triggerDownload(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
  URL.revokeObjectURL(url);
}

export function BackupRestoreTab({ onToast, onRestored }: BackupRestoreTabProps) {
  const [categories, setCategories] = useState<BackupCategory[]>([]);
  const [selectedExportCats, setSelectedExportCats] = useState<string[]>([]);
  const [keyMode, setKeyMode] = useState<'passphrase' | 'master_key'>('passphrase');
  const [exportPassphrase, setExportPassphrase] = useState('');
  const [exportPassConfirm, setExportPassConfirm] = useState('');
  const [showExportPass, setShowExportPass] = useState(false);
  const [redactSecrets, setRedactSecrets] = useState(false);
  const [exporting, setExporting] = useState(false);
  const [snapshotting, setSnapshotting] = useState(false);
  const [exportError, setExportError] = useState<string | null>(null);

  // Restore state
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const [uploadFile, setUploadFile] = useState<File | null>(null);
  const [restoreSecret, setRestoreSecret] = useState('');
  const [showRestoreSecret, setShowRestoreSecret] = useState(false);
  const [inspecting, setInspecting] = useState(false);
  const [inspectError, setInspectError] = useState<string | null>(null);
  const [preview, setPreview] = useState<BackupInspectResult | null>(null);
  const [selectedRestoreCats, setSelectedRestoreCats] = useState<string[]>([]);
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [restoring, setRestoring] = useState(false);
  const [restoreResult, setRestoreResult] = useState<BackupRestoreResult | null>(null);

  // Version & GitHub Update Check state
  const [versionInfo, setVersionInfo] = useState<SystemVersionInfo | null>(null);
  const [checkingUpdate, setCheckingUpdate] = useState(false);
  const [updateResult, setUpdateResult] = useState<GitHubUpdateCheck | null>(null);
  const [updateError, setUpdateError] = useState<string | null>(null);
  const [updateStatus, setUpdateStatus] = useState<SystemUpdateStatus | null>(null);
  const [updateConfirmOpen, setUpdateConfirmOpen] = useState(false);
  const [triggeringUpdate, setTriggeringUpdate] = useState(false);
  const [showUpdateLogs, setShowUpdateLogs] = useState(true);
  const [tailUpdateLog, setTailUpdateLog] = useState(true);
  const updateLogRef = useRef<HTMLPreElement | null>(null);
  const [reconnecting, setReconnecting] = useState(false);
  const [nowTick, setNowTick] = useState(() => Date.now());

  const isUpdateInProgress = Boolean(
    updateStatus &&
      ['queued', 'fetching', 'snapshotting', 'pulling', 'rebuilding', 'verifying'].includes(updateStatus.state),
  );

  useEffect(() => {
    if (!isUpdateInProgress) return;
    const t = window.setInterval(() => setNowTick(Date.now()), 1000);
    return () => window.clearInterval(t);
  }, [isUpdateInProgress]);

  useEffect(() => {
    if (!tailUpdateLog || !showUpdateLogs || !updateLogRef.current) return;
    updateLogRef.current.scrollTop = updateLogRef.current.scrollHeight;
  }, [updateStatus?.log_tail, showUpdateLogs, tailUpdateLog, isUpdateInProgress]);

  useEffect(() => {
    void api
      .listBackupCategories()
      .then((res) => {
        setCategories(res.categories);
        setSelectedExportCats(res.categories.filter((c) => c.default_include).map((c) => c.id));
      })
      .catch((err) => setExportError(err instanceof Error ? err.message : 'Failed to load backup categories'));
    void api.getSystemVersion().then(setVersionInfo).catch(() => {});
    void api.getUpdateStatus().then(setUpdateStatus).catch(() => {});
  }, []);

  // Poll update status every 1.5s while an update is queued or running; refresh once completed.
  useEffect(() => {
    if (!isUpdateInProgress) return;
    const timer = window.setInterval(() => {
      void api
        .getUpdateStatus()
        .then((st) => {
          setReconnecting(false);
          setUpdateStatus(st);
          if (st.state === 'completed') {
            void api.getSystemVersion().then(setVersionInfo).catch(() => {});
            onToast?.(st.message || 'wrtpulse updated successfully — refreshing…');
            window.setTimeout(() => window.location.reload(), 1800);
          }
        })
        .catch(() => {
          // Container is likely restarting during rebuild; keep last logs visible while reconnecting.
          setReconnecting(true);
          setUpdateStatus((prev) =>
            prev
              ? {
                  ...prev,
                  state: 'rebuilding',
                  step_index: Math.max(prev.step_index ?? 5, 5),
                  progress_pct: Math.max(prev.progress_pct ?? 80, 80),
                  message: 'Container is restarting — waiting for updated wrtpulse to come back online…',
                }
              : prev,
          );
        });
    }, 1500);
    return () => window.clearInterval(timer);
  }, [isUpdateInProgress, onToast]);

  const handleCheckUpdate = async () => {
    setCheckingUpdate(true);
    setUpdateError(null);
    try {
      const [res, st] = await Promise.all([api.checkSystemUpdate(), api.getUpdateStatus().catch(() => null)]);
      setUpdateResult(res);
      if (st) setUpdateStatus(st);
    } catch (err) {
      setUpdateError(err instanceof Error ? err.message : 'Failed to check GitHub for updates');
    } finally {
      setCheckingUpdate(false);
    }
  };

  const handleTriggerUpdate = async () => {
    setTriggeringUpdate(true);
    setUpdateError(null);
    try {
      const st = await api.triggerSystemUpdate('main');
      setUpdateStatus(st);
      setUpdateConfirmOpen(false);
      onToast?.('Update queued on host');
    } catch (err) {
      setUpdateError(err instanceof Error ? err.message : 'Failed to trigger update');
      setUpdateConfirmOpen(false);
    } finally {
      setTriggeringUpdate(false);
    }
  };

  const toggleExportCat = (id: string) => {
    setSelectedExportCats((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]));
  };

  const toggleRestoreCat = (id: string) => {
    setSelectedRestoreCats((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]));
  };

  const passMismatch = keyMode === 'passphrase' && exportPassConfirm !== '' && exportPassphrase !== exportPassConfirm;
  const passTooShort = keyMode === 'passphrase' && exportPassphrase.length > 0 && exportPassphrase.length < 8;
  const canExport =
    selectedExportCats.length > 0 &&
    (keyMode === 'master_key' || (exportPassphrase.length >= 8 && exportPassphrase === exportPassConfirm));

  const handleExport = async () => {
    setExportError(null);
    setExporting(true);
    try {
      const { blob, filename } = await api.exportBackup({
        categories: selectedExportCats,
        key_mode: keyMode,
        passphrase: keyMode === 'passphrase' ? exportPassphrase : undefined,
        redact_secrets: redactSecrets,
      });
      triggerDownload(blob, filename);
      onToast?.(`Exported ${filename}`);
      setExportPassphrase('');
      setExportPassConfirm('');
    } catch (err) {
      setExportError(err instanceof Error ? err.message : 'Failed to export backup');
    } finally {
      setExporting(false);
    }
  };

  const handleSnapshot = async () => {
    setExportError(null);
    setSnapshotting(true);
    try {
      const { blob, filename } = await api.downloadSQLiteSnapshot();
      triggerDownload(blob, filename);
      onToast?.(`Downloaded SQLite snapshot ${filename}`);
    } catch (err) {
      setExportError(err instanceof Error ? err.message : 'Failed to download SQLite snapshot');
    } finally {
      setSnapshotting(false);
    }
  };

  const handleInspect = async () => {
    if (!uploadFile) return;
    setInspectError(null);
    setRestoreResult(null);
    setInspecting(true);
    try {
      const res = await api.inspectBackup(uploadFile, restoreSecret, restoreSecret);
      setPreview(res);
      setSelectedRestoreCats(res.categories.filter((c) => c.included).map((c) => c.id));
    } catch (err) {
      setPreview(null);
      setInspectError(err instanceof Error ? err.message : 'Failed to inspect backup archive');
    } finally {
      setInspecting(false);
    }
  };

  const handleRestore = async () => {
    if (!uploadFile || !preview) return;
    setRestoring(true);
    setInspectError(null);
    try {
      const res = await api.restoreBackup(uploadFile, restoreSecret, restoreSecret, selectedRestoreCats);
      setRestoreResult(res);
      setConfirmOpen(false);
      onToast?.(`Restored ${res.total_rows} records across ${res.restored_categories.length} categories`);
      await onRestored?.();
    } catch (err) {
      setConfirmOpen(false);
      setInspectError(err instanceof Error ? err.message : 'Failed to restore backup');
    } finally {
      setRestoring(false);
    }
  };

  return (
    <Stack spacing={2.5}>
      <Alert severity="info">
        Export a portable encrypted archive (<code>.wrtpulse-backup.enc</code>) to back up or seamlessly move{' '}
        <strong>wrtpulse</strong> to a new device. When moving between hosts with different Docker secret master keys,
        secrets are automatically decrypted and re-encrypted under the new host&apos;s master key on import.
      </Alert>

      {/* Master Encryption Key Status & Backup */}
      <EncryptionKeyCard onToast={onToast} />

      {/* EXPORT PORTABLE BACKUP */}
      <Card variant="outlined">
        <CardContent>
          <Stack spacing={2}>
            <Box>
              <Typography variant="h6">Export Portable Backup</Typography>
              <Typography variant="body2" color="text.secondary">
                Select what to include in your encrypted backup archive. Core configuration, nodes, topology, device
                labels, auth/proxy config, and alert rules are pre-selected.
              </Typography>
            </Box>

            {exportError && (
              <Alert severity="error" onClose={() => setExportError(null)}>
                {exportError}
              </Alert>
            )}

            <Stack spacing={0.5}>
              {categories.map((cat) => (
                <FormControlLabel
                  key={cat.id}
                  control={
                    <Checkbox
                      size="small"
                      checked={selectedExportCats.includes(cat.id)}
                      onChange={() => toggleExportCat(cat.id)}
                    />
                  }
                  label={
                    <Box>
                      <Typography variant="body2" fontWeight={600} component="span">
                        {cat.label}
                      </Typography>
                      <Typography variant="caption" color="text.secondary" display="block">
                        {cat.description}
                      </Typography>
                    </Box>
                  }
                  sx={{ alignItems: 'flex-start', '& .MuiCheckbox-root': { pt: 0.25 } }}
                />
              ))}
            </Stack>

            <Divider />

            <Stack spacing={1.5}>
              <Typography variant="subtitle2">Archive Encryption</Typography>
              <RadioGroup
                row
                value={keyMode}
                onChange={(_, v) => setKeyMode(v as 'passphrase' | 'master_key')}
              >
                <FormControlLabel
                  value="passphrase"
                  control={<Radio size="small" />}
                  label="Protect with Backup Passphrase (Recommended for Moving Devices)"
                />
                <FormControlLabel
                  value="master_key"
                  control={<Radio size="small" />}
                  label="Encrypt with Active Master Key"
                />
              </RadioGroup>

              {keyMode === 'passphrase' && (
                <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1.5}>
                  <TextField
                    label="Backup Passphrase (min 8 chars)"
                    size="small"
                    fullWidth
                    type={showExportPass ? 'text' : 'password'}
                    value={exportPassphrase}
                    onChange={(e) => setExportPassphrase(e.target.value)}
                    error={passTooShort}
                    helperText={passTooShort ? 'Passphrase must be at least 8 characters' : 'Derived with Argon2id + AES-256-GCM'}
                    slotProps={{
                      input: {
                        endAdornment: (
                          <InputAdornment position="end">
                            <IconButton size="small" onClick={() => setShowExportPass((v) => !v)} edge="end">
                              {showExportPass ? <VisibilityOffOutlinedIcon fontSize="small" /> : <VisibilityOutlinedIcon fontSize="small" />}
                            </IconButton>
                          </InputAdornment>
                        ),
                      },
                    }}
                  />
                  <TextField
                    label="Confirm Passphrase"
                    size="small"
                    fullWidth
                    type={showExportPass ? 'text' : 'password'}
                    value={exportPassConfirm}
                    onChange={(e) => setExportPassConfirm(e.target.value)}
                    error={passMismatch}
                    helperText={passMismatch ? 'Passphrases do not match' : ' '}
                  />
                </Stack>
              )}

              <FormControlLabel
                control={<Checkbox size="small" checked={redactSecrets} onChange={(e) => setRedactSecrets(e.target.checked)} />}
                label="Redact secrets (strip router passwords, SSH keys, OAuth secrets, and webhook tokens)"
              />
            </Stack>

            <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1.5} alignItems={{ xs: 'stretch', sm: 'center' }}>
              <Button
                variant="contained"
                startIcon={<DownloadOutlinedIcon />}
                disabled={!canExport || exporting}
                onClick={() => void handleExport()}
              >
                {exporting ? 'Exporting…' : 'Download Portable Backup'}
              </Button>
              <Button
                variant="outlined"
                startIcon={<StorageOutlinedIcon />}
                disabled={snapshotting}
                onClick={() => void handleSnapshot()}
              >
                {snapshotting ? 'Creating Snapshot…' : 'Download Full SQLite Snapshot (.db)'}
              </Button>
            </Stack>
          </Stack>
        </CardContent>
      </Card>

      {/* IMPORT & RESTORE */}
      <Card variant="outlined">
        <CardContent>
          <Stack spacing={2}>
            <Box>
              <Typography variant="h6">Import &amp; Restore Backup</Typography>
              <Typography variant="body2" color="text.secondary">
                Upload a <code>.wrtpulse-backup.enc</code> archive to inspect its contents (dry run) before applying. An
                automatic SQLite safety snapshot is saved to <code>/data/backups/</code> before any changes are written.
              </Typography>
            </Box>

            {inspectError && (
              <Alert severity="error" onClose={() => setInspectError(null)}>
                {inspectError}
              </Alert>
            )}

            {restoreResult && (
              <Alert severity="success">
                <strong>Restore complete:</strong> Imported <strong>{restoreResult.total_rows}</strong> records across{' '}
                {restoreResult.restored_categories.join(', ')}.
                {restoreResult.safety_snapshot_path && (
                  <>
                    {' '}
                    Pre-restore safety snapshot saved at <code>{restoreResult.safety_snapshot_path}</code>.
                  </>
                )}
              </Alert>
            )}

            <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1.5} alignItems={{ xs: 'stretch', sm: 'center' }}>
              <input
                ref={fileInputRef}
                type="file"
                accept=".enc,.wrtpulse-backup.enc,application/json,application/octet-stream"
                style={{ display: 'none' }}
                onChange={(e) => {
                  const f = e.target.files?.[0] ?? null;
                  setUploadFile(f);
                  setPreview(null);
                  setInspectError(null);
                  setRestoreResult(null);
                }}
              />
              <Button
                variant="outlined"
                startIcon={<UploadFileOutlinedIcon />}
                onClick={() => fileInputRef.current?.click()}
                sx={{ flexShrink: 0 }}
              >
                {uploadFile ? uploadFile.name : 'Choose Backup File…'}
              </Button>

              <TextField
                label="Backup Passphrase or Source Master Key (leave blank if same host key)"
                size="small"
                fullWidth
                type={showRestoreSecret ? 'text' : 'password'}
                value={restoreSecret}
                onChange={(e) => setRestoreSecret(e.target.value)}
                slotProps={{
                  input: {
                    endAdornment: (
                      <InputAdornment position="end">
                        <IconButton size="small" onClick={() => setShowRestoreSecret((v) => !v)} edge="end">
                          {showRestoreSecret ? <VisibilityOffOutlinedIcon fontSize="small" /> : <VisibilityOutlinedIcon fontSize="small" />}
                        </IconButton>
                      </InputAdornment>
                    ),
                  },
                }}
              />

              <Button
                variant="contained"
                startIcon={<FactCheckOutlinedIcon />}
                disabled={!uploadFile || inspecting}
                onClick={() => void handleInspect()}
                sx={{ flexShrink: 0 }}
              >
                {inspecting ? 'Inspecting…' : 'Inspect (Dry Run)'}
              </Button>
            </Stack>

            {preview && (
              <Stack spacing={1.5} sx={{ pt: 1 }}>
                <Divider />
                <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap alignItems="center">
                  <Chip
                    size="small"
                    icon={preview.compatible ? <CheckCircleOutlineIcon /> : <WarningAmberOutlinedIcon />}
                    color={preview.compatible ? 'success' : 'error'}
                    label={preview.compatible ? `Compatible (Schema v${preview.schema_version})` : `Incompatible (v${preview.schema_version} > v${preview.current_schema_version})`}
                  />
                  <Chip size="small" variant="outlined" label={`Created: ${new Date(preview.created_at).toLocaleString()}`} />
                  <Chip size="small" variant="outlined" label={`Key Mode: ${preview.key_mode}`} />
                  <Chip size="small" variant="outlined" label={`Source Key: ${preview.source_key_fingerprint}`} />
                  {preview.redacted && <Chip size="small" color="warning" label="Secrets Redacted" />}
                </Stack>

                {preview.warnings?.map((w, i) => (
                  <Alert key={i} severity="warning">
                    {w}
                  </Alert>
                ))}

                <TableContainer>
                  <Table size="small">
                    <TableHead>
                      <TableRow>
                        <TableCell padding="checkbox">Restore</TableCell>
                        <TableCell>Category</TableCell>
                        <TableCell align="right">Records</TableCell>
                      </TableRow>
                    </TableHead>
                    <TableBody>
                      {preview.categories
                        .filter((c) => c.included)
                        .map((c) => (
                          <TableRow key={c.id} hover>
                            <TableCell padding="checkbox">
                              <Checkbox
                                size="small"
                                checked={selectedRestoreCats.includes(c.id)}
                                onChange={() => toggleRestoreCat(c.id)}
                              />
                            </TableCell>
                            <TableCell>
                              <Typography variant="body2" fontWeight={600}>
                                {c.label}
                              </Typography>
                              <Typography variant="caption" color="text.secondary">
                                {Object.entries(c.table_counts)
                                  .filter(([, n]) => n > 0)
                                  .map(([t, n]) => `${t}: ${n}`)
                                  .join(' · ') || 'No rows'}
                              </Typography>
                            </TableCell>
                            <TableCell align="right">
                              <Chip size="small" label={c.total_rows} />
                            </TableCell>
                          </TableRow>
                        ))}
                    </TableBody>
                  </Table>
                </TableContainer>

                <Box sx={{ display: 'flex', justifyContent: 'flex-end' }}>
                  <Button
                    variant="contained"
                    color="warning"
                    startIcon={<RestoreOutlinedIcon />}
                    disabled={!preview.compatible || selectedRestoreCats.length === 0 || restoring}
                    onClick={() => setConfirmOpen(true)}
                  >
                    Restore Selected ({selectedRestoreCats.length} categories)
                  </Button>
                </Box>
              </Stack>
            )}
          </Stack>
        </CardContent>
      </Card>

      {/* VERSION & GITHUB UPDATES */}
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
                <SystemUpdateAltOutlinedIcon color="primary" />
                <Typography variant="h6">Version &amp; GitHub Updates</Typography>
              </Stack>
              <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
                <Button
                  size="small"
                  variant="outlined"
                  startIcon={<SystemUpdateAltOutlinedIcon />}
                  disabled={checkingUpdate || isUpdateInProgress}
                  onClick={() => void handleCheckUpdate()}
                >
                  {checkingUpdate ? 'Checking GitHub…' : 'Check for Updates'}
                </Button>
                <Button
                  size="small"
                  variant="contained"
                  color={updateResult?.update_available ? 'primary' : 'inherit'}
                  startIcon={<SystemUpdateAltOutlinedIcon />}
                  disabled={isUpdateInProgress || triggeringUpdate}
                  onClick={() => setUpdateConfirmOpen(true)}
                >
                  {isUpdateInProgress ? 'Updating…' : 'Update Now'}
                </Button>
              </Stack>
            </Stack>

            {versionInfo && (
              <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
                <Chip size="small" variant="outlined" label={`Version: ${versionInfo.version}`} />
                <Chip size="small" variant="outlined" label={`Commit: ${versionInfo.commit}`} />
                {versionInfo.build_time !== 'unknown' && (
                  <Chip size="small" variant="outlined" label={`Built: ${versionInfo.build_time}`} />
                )}
                {updateStatus && (
                  <Chip
                    size="small"
                    color={updateStatus.watcher_active ? 'success' : 'default'}
                    variant={updateStatus.watcher_active ? 'filled' : 'outlined'}
                    label={
                      updateStatus.watcher_active
                        ? 'One-Click Host Updater: Ready'
                        : 'One-Click Host Updater: Not Installed'
                    }
                  />
                )}
              </Stack>
            )}

            {updateError && <Alert severity="error">{updateError}</Alert>}

            {isUpdateInProgress && updateStatus && (() => {
              const steps = [
                { idx: 1, label: 'Queued on host' },
                { idx: 2, label: 'Fetch from GitHub' },
                { idx: 3, label: 'Pre-update SQLite snapshot' },
                { idx: 4, label: 'Pull latest code' },
                { idx: 5, label: 'Rebuild & restart Docker container' },
                { idx: 6, label: 'Verify health & reload' },
              ];
              const activeStep = updateStatus.step_index || 1;
              const pct = Math.min(100, Math.max(5, updateStatus.progress_pct || Math.round((activeStep / 6) * 100)));
              const startedMs = updateStatus.started_at ? Date.parse(updateStatus.started_at) : NaN;
              const elapsedSec = Number.isFinite(startedMs) ? Math.max(0, Math.floor((nowTick - startedMs) / 1000)) : null;
              const elapsedLabel =
                elapsedSec !== null
                  ? elapsedSec >= 60
                    ? `${Math.floor(elapsedSec / 60)}m ${elapsedSec % 60}s`
                    : `${elapsedSec}s`
                  : null;

              return (
                <Card variant="outlined" sx={{ bgcolor: 'action.hover' }}>
                  <CardContent sx={{ py: 1.5, '&:last-child': { pb: 1.5 } }}>
                    <Stack spacing={1.25}>
                      <Stack direction="row" justifyContent="space-between" alignItems="center" flexWrap="wrap" gap={1}>
                        <Stack direction="row" spacing={1} alignItems="center">
                          <CircularProgress size={16} />
                          <Typography variant="subtitle2" fontWeight={700}>
                            Step {activeStep} of 6 · {pct}%
                          </Typography>
                          {updateStatus.from_commit && updateStatus.to_commit && (
                            <Chip
                              size="small"
                              variant="outlined"
                              label={`${updateStatus.from_commit} → ${updateStatus.to_commit}`}
                            />
                          )}
                          {reconnecting && <Chip size="small" color="warning" label="Reconnecting to container…" />}
                        </Stack>
                        <Stack direction="row" spacing={1} alignItems="center">
                          {elapsedLabel && (
                            <Typography variant="caption" color="text.secondary" fontFamily="monospace">
                              Elapsed {elapsedLabel}
                            </Typography>
                          )}
                          {showUpdateLogs && (
                            <FormControlLabel
                              sx={{ mr: 0, ml: 0 }}
                              control={
                                <Switch
                                  size="small"
                                  checked={tailUpdateLog}
                                  onChange={(_, checked) => setTailUpdateLog(checked)}
                                />
                              }
                              label={
                                <Typography variant="caption" color="text.secondary">
                                  Tail log
                                </Typography>
                              }
                            />
                          )}
                          <Button size="small" onClick={() => setShowUpdateLogs((v) => !v)}>
                            {showUpdateLogs ? 'Hide Log' : 'Show Log'}
                          </Button>
                        </Stack>
                      </Stack>

                      <LinearProgress variant="determinate" value={pct} sx={{ height: 6, borderRadius: 3 }} />

                      <Typography variant="body2">
                        {updateStatus.message || 'Running host update workflow…'}
                      </Typography>

                      <Stack direction="row" spacing={0.75} flexWrap="wrap" useFlexGap>
                        {steps.map((st) => {
                          const done = st.idx < activeStep;
                          const current = st.idx === activeStep;
                          return (
                            <Chip
                              key={st.idx}
                              size="small"
                              icon={done ? <CheckCircleOutlineIcon /> : undefined}
                              color={done ? 'success' : current ? 'primary' : 'default'}
                              variant={done || current ? 'filled' : 'outlined'}
                              label={`${st.idx}. ${st.label}`}
                              sx={{ fontSize: 11 }}
                            />
                          );
                        })}
                      </Stack>

                      {!updateStatus.watcher_active && (
                        <Alert severity="warning">
                          Host <code>wrtpulse-updater.path</code> watcher was not detected — run{' '}
                          <code>wrtpulse-update</code> on the host, or enable start-on-boot via{' '}
                          <code>./deploy/install.sh</code> to activate one-click UI updates.
                        </Alert>
                      )}

                      {showUpdateLogs && updateStatus.log_tail && updateStatus.log_tail.length > 0 && (
                        <Box
                          component="pre"
                          ref={updateLogRef}
                          sx={{
                            m: 0,
                            p: 1.25,
                            borderRadius: 1.5,
                            bgcolor: 'background.paper',
                            border: 1,
                            borderColor: 'divider',
                            fontFamily: 'monospace',
                            fontSize: 11.5,
                            lineHeight: 1.45,
                            maxHeight: 200,
                            overflow: 'auto',
                            whiteSpace: 'pre-wrap',
                            wordBreak: 'break-word',
                          }}
                        >
                          {updateStatus.log_tail.join('\n')}
                        </Box>
                      )}
                    </Stack>
                  </CardContent>
                </Card>
              );
            })()}

            {updateStatus && !isUpdateInProgress && updateStatus.state === 'completed' && updateStatus.message && (
              <Stack spacing={1}>
                <Alert severity="success">{updateStatus.message}</Alert>
                {updateStatus.log_tail && updateStatus.log_tail.length > 0 && (
                  <Box>
                    <Button size="small" onClick={() => setShowUpdateLogs((v) => !v)}>
                      {showUpdateLogs ? 'Hide Last Update Log' : 'View Last Update Log'}
                    </Button>
                    {showUpdateLogs && (
                      <Box
                        component="pre"
                        sx={{
                          mt: 0.5,
                          mb: 0,
                          p: 1.25,
                          borderRadius: 1.5,
                          bgcolor: 'action.hover',
                          fontFamily: 'monospace',
                          fontSize: 11.5,
                          maxHeight: 180,
                          overflow: 'auto',
                          whiteSpace: 'pre-wrap',
                        }}
                      >
                        {updateStatus.log_tail.join('\n')}
                      </Box>
                    )}
                  </Box>
                )}
              </Stack>
            )}
            {updateStatus && !isUpdateInProgress && (updateStatus.state === 'rolled_back' || updateStatus.state === 'error') && (
              <Stack spacing={1}>
                <Alert severity="warning">{updateStatus.message || 'Last update did not complete.'}</Alert>
                {updateStatus.log_tail && updateStatus.log_tail.length > 0 && (
                  <Box
                    component="pre"
                    sx={{
                      m: 0,
                      p: 1.25,
                      borderRadius: 1.5,
                      bgcolor: 'action.hover',
                      fontFamily: 'monospace',
                      fontSize: 11.5,
                      maxHeight: 200,
                      overflow: 'auto',
                      whiteSpace: 'pre-wrap',
                    }}
                  >
                    {updateStatus.log_tail.join('\n')}
                  </Box>
                )}
              </Stack>
            )}

            {updateResult && (
              <Alert severity={updateResult.update_available ? 'info' : 'success'}>
                {updateResult.update_available ? (
                  <>
                    <strong>Update available on GitHub:</strong> <code>{updateResult.latest_commit}</code> —{' '}
                    {updateResult.latest_message}
                  </>
                ) : (
                  <>
                    <strong>Up to date</strong> at commit <code>{updateResult.latest_commit}</code>.
                  </>
                )}
              </Alert>
            )}

            <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap" useFlexGap>
              <Typography variant="caption" color="text.secondary">
                Host CLI command (with automatic pre-update snapshot &amp; rollback): <code>wrtpulse-update</code> or{' '}
                <code>./deploy/update.sh</code>
              </Typography>
              <Button
                size="small"
                startIcon={<ContentCopyOutlinedIcon />}
                onClick={() => {
                  void navigator.clipboard?.writeText('wrtpulse-update');
                  onToast?.('Copied update command to clipboard');
                }}
              >
                Copy Command
              </Button>
            </Stack>
          </Stack>
        </CardContent>
      </Card>

      <Dialog open={updateConfirmOpen} onClose={() => !triggeringUpdate && setUpdateConfirmOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>Update wrtpulse from GitHub</DialogTitle>
        <DialogContent>
          <Stack spacing={1.5} sx={{ mt: 0.5 }}>
            <Alert severity="info">
              This triggers the host updater (<code>wrtpulse-updater.service</code>) to:
              <br />1. Create a pre-update SQLite safety snapshot in <code>/data/backups/</code>
              <br />2. Pull the latest changes from GitHub (<code>main</code>)
              <br />3. Rebuild &amp; restart the Docker container cleanly (keeping all data &amp; secrets)
              <br />4. Automatically roll back if the updated container fails health checks
            </Alert>
            {updateStatus && !updateStatus.watcher_active && (
              <Alert severity="warning">
                The host <code>wrtpulse-updater.path</code> watcher was not detected (normal when running locally
                outside Docker). You can still queue the request or run <code>wrtpulse-update</code> directly on the
                Linux host.
              </Alert>
            )}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setUpdateConfirmOpen(false)} disabled={triggeringUpdate}>
            Cancel
          </Button>
          <Button variant="contained" onClick={() => void handleTriggerUpdate()} disabled={triggeringUpdate}>
            {triggeringUpdate ? 'Starting Update…' : 'Confirm & Update Now'}
          </Button>
        </DialogActions>
      </Dialog>

      <Dialog open={confirmOpen} onClose={() => !restoring && setConfirmOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>Confirm Backup Restore</DialogTitle>
        <DialogContent>
          <Stack spacing={1.5} sx={{ mt: 0.5 }}>
            <Alert severity="warning">
              This will atomically replace the selected categories in this <code>wrtpulse</code> instance with the
              contents of <strong>{uploadFile?.name}</strong>. A pre-restore SQLite safety snapshot will be saved to{' '}
              <code>/data/backups/</code> first.
            </Alert>
            <Typography variant="body2">
              Categories to restore: <strong>{selectedRestoreCats.join(', ')}</strong>
            </Typography>
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setConfirmOpen(false)} disabled={restoring}>
            Cancel
          </Button>
          <Button variant="contained" color="warning" onClick={() => void handleRestore()} disabled={restoring}>
            {restoring ? 'Restoring…' : 'Confirm & Restore'}
          </Button>
        </DialogActions>
      </Dialog>
    </Stack>
  );
}
