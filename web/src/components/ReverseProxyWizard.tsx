import { useEffect, useState } from 'react';
import {
  Alert,
  Box,
  Button,
  Card,
  CardActionArea,
  CardContent,
  Checkbox,
  Chip,
  CircularProgress,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  Divider,
  FormControl,
  FormControlLabel,
  Grid2 as Grid,
  IconButton,
  InputAdornment,
  InputLabel,
  MenuItem,
  Select,
  Stack,
  Step,
  StepLabel,
  Stepper,
  Switch,
  TextField,
  Tooltip,
  Typography,
} from '@mui/material';
import AutoFixHighOutlinedIcon from '@mui/icons-material/AutoFixHighOutlined';
import CheckCircleOutlineIcon from '@mui/icons-material/CheckCircleOutline';
import ContentCopyOutlinedIcon from '@mui/icons-material/ContentCopyOutlined';
import FactCheckOutlinedIcon from '@mui/icons-material/FactCheckOutlined';
import RocketLaunchOutlinedIcon from '@mui/icons-material/RocketLaunchOutlined';
import VerifiedUserOutlinedIcon from '@mui/icons-material/VerifiedUserOutlined';
import VisibilityOutlinedIcon from '@mui/icons-material/VisibilityOutlined';
import VisibilityOffOutlinedIcon from '@mui/icons-material/VisibilityOffOutlined';
import WarningAmberOutlinedIcon from '@mui/icons-material/WarningAmberOutlined';

import {
  api,
  ApiError,
  OpenWRTNode,
  ReverseProxyConfig,
  ReverseProxyDeployStep,
  ReverseProxyPreflight,
  ReverseProxyPreview,
  ReverseProxyVerify,
} from '../api/client';
import { DeployProgressPanel } from './DeployProgressPanel';

type DDNSPresetID = 'duckdns.org' | 'cloudflare.com-v4' | 'freedns.afraid.org' | 'porkbun.com' | 'no-ip.com' | 'custom';
type ACMEPresetID = 'dns_cf' | 'dns_duckdns' | 'dns_porkbun' | 'dns_aws' | 'custom';

interface DDNSPreset {
  id: DDNSPresetID;
  title: string;
  subtitle: string;
  usernameLabel: string;
  passwordLabel: string;
  hint: string;
}

const DDNS_PRESETS: DDNSPreset[] = [
  {
    id: 'duckdns.org',
    title: 'DuckDNS',
    subtitle: 'Free dynamic subdomain (*.duckdns.org)',
    usernameLabel: 'Subdomain (e.g. myhome)',
    passwordLabel: 'DuckDNS API Token',
    hint: 'Copy your token from https://www.duckdns.org after signing in.',
  },
  {
    id: 'cloudflare.com-v4',
    title: 'Cloudflare',
    subtitle: 'Custom domain managed by Cloudflare DNS',
    usernameLabel: 'Bearer (enter "Bearer" for API Token, or email)',
    passwordLabel: 'Cloudflare API Token (Zone:DNS:Edit)',
    hint: 'Create a scoped API Token in Cloudflare with Zone → DNS → Edit permission.',
  },
  {
    id: 'freedns.afraid.org',
    title: 'FreeDNS (afraid.org)',
    subtitle: 'Free dynamic DNS via afraid.org',
    usernameLabel: 'FreeDNS Username',
    passwordLabel: 'FreeDNS Password / Update Token',
    hint: 'Use your afraid.org credentials or Direct URL token.',
  },
  {
    id: 'porkbun.com',
    title: 'Porkbun',
    subtitle: 'Custom domain registered at Porkbun',
    usernameLabel: 'API Key',
    passwordLabel: 'Secret API Key',
    hint: 'Enable API Access on your domain in Porkbun and create an API key pair.',
  },
  {
    id: 'no-ip.com',
    title: 'No-IP',
    subtitle: 'No-IP dynamic hostname',
    usernameLabel: 'No-IP Username / DDNS Key',
    passwordLabel: 'No-IP Password',
    hint: 'Create a DDNS Key in No-IP dashboard for safer router credentials.',
  },
  {
    id: 'custom',
    title: 'Custom URL',
    subtitle: 'Any provider with an HTTP update URL',
    usernameLabel: 'Username (optional)',
    passwordLabel: 'Password / Token (optional)',
    hint: 'Use [DOMAIN] and [IP] placeholders in the update URL.',
  },
];

interface ACMEPreset {
  id: ACMEPresetID;
  title: string;
  subtitle: string;
  fields: { key: string; label: string; secret?: boolean; placeholder?: string }[];
  hint: string;
}

const ACME_PRESETS: ACMEPreset[] = [
  {
    id: 'dns_cf',
    title: 'Cloudflare (dns_cf)',
    subtitle: 'Scoped Cloudflare Zone:DNS:Edit API Token',
    fields: [
      { key: 'CF_Token', label: 'CF_Token (API Token)', secret: true, placeholder: 'your_cloudflare_api_token' },
      { key: 'CF_Account_ID', label: 'CF_Account_ID (optional)', placeholder: '32-char account ID' },
    ],
    hint: 'Create a Cloudflare API Token with Zone → DNS → Edit for your domain.',
  },
  {
    id: 'dns_duckdns',
    title: 'DuckDNS (dns_duckdns)',
    subtitle: 'Automatic TLS for *.duckdns.org',
    fields: [
      { key: 'DuckDNS_Token', label: 'DuckDNS_Token', secret: true, placeholder: 'xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx' },
    ],
    hint: 'Uses the same DuckDNS token from https://www.duckdns.org.',
  },
  {
    id: 'dns_porkbun',
    title: 'Porkbun (dns_porkbun)',
    subtitle: 'Porkbun API Key + Secret',
    fields: [
      { key: 'PORKBUN_API_KEY', label: 'PORKBUN_API_KEY', secret: true },
      { key: 'PORKBUN_SECRET_API_KEY', label: 'PORKBUN_SECRET_API_KEY', secret: true },
    ],
    hint: 'Enable API Access on your Porkbun domain and paste both keys.',
  },
  {
    id: 'dns_aws',
    title: 'AWS Route53 (dns_aws)',
    subtitle: 'IAM user with Route53 ChangeResourceRecordSets',
    fields: [
      { key: 'AWS_ACCESS_KEY_ID', label: 'AWS_ACCESS_KEY_ID' },
      { key: 'AWS_SECRET_ACCESS_KEY', label: 'AWS_SECRET_ACCESS_KEY', secret: true },
    ],
    hint: 'Scope the IAM policy to your hosted zone ID only.',
  },
  {
    id: 'custom',
    title: 'Other acme.sh DNS Plugin',
    subtitle: 'Any of 100+ acme.sh dnsapi providers',
    fields: [],
    hint: 'Enter the acme.sh provider name (e.g. dns_do, dns_linode, dns_hetzner) and KEY=VALUE lines.',
  },
];

const STEPS = [
  'Gateway & Endpoint',
  'Dynamic DNS (Optional)',
  'TLS & Let’s Encrypt',
  'Preview & Deploy',
  'Verify HTTPS',
];

interface ReverseProxyWizardProps {
  open: boolean;
  onClose: () => void;
  nodes: OpenWRTNode[];
  currentConfig: ReverseProxyConfig | null;
  onComplete: (message: string) => Promise<void>;
}

export function ReverseProxyWizard({
  open,
  onClose,
  nodes,
  currentConfig,
  onComplete,
}: ReverseProxyWizardProps) {
  const [step, setStep] = useState(0);
  const [error, setError] = useState<string | null>(null);
  const [copied, setCopied] = useState<string | null>(null);

  // Step 0: Gateway & Endpoint
  const [nodeID, setNodeID] = useState('');
  const [hostname, setHostname] = useState('');
  const [externalPort, setExternalPort] = useState(8443);
  const [upstreamURL, setUpstreamURL] = useState('');
  const [preflight, setPreflight] = useState<ReverseProxyPreflight | null>(null);
  const [runningPreflight, setRunningPreflight] = useState(false);

  // Step 1: Optional DDNS
  const [ddnsEnabled, setDdnsEnabled] = useState(false);
  const [ddnsProvider, setDdnsProvider] = useState<DDNSPresetID>('duckdns.org');
  const [ddnsServiceName, setDdnsServiceName] = useState('wrtpulse_ddns');
  const [ddnsUsername, setDdnsUsername] = useState('');
  const [ddnsPassword, setDdnsPassword] = useState('');
  const [ddnsUpdateURL, setDdnsUpdateURL] = useState('');
  const [showDdnsSecret, setShowDdnsSecret] = useState(false);

  // Step 2: TLS & Let's Encrypt
  const [tlsMode, setTlsMode] = useState<'acme_dns' | 'custom_pem'>('acme_dns');
  const [acmePreset, setAcmePreset] = useState<ACMEPresetID>('dns_cf');
  const [customAcmePlugin, setCustomAcmePlugin] = useState('');
  const [acmeFieldValues, setAcmeFieldValues] = useState<Record<string, string>>({});
  const [acmeRawEnv, setAcmeRawEnv] = useState('');
  const [acmeStaging, setAcmeStaging] = useState(false);
  const [showAcmeSecret, setShowAcmeSecret] = useState(false);
  const [customCert, setCustomCert] = useState('');
  const [customKey, setCustomKey] = useState('');

  // Step 3: Preview & Deploy
  const [savingAndPreviewing, setSavingAndPreviewing] = useState(false);
  const [preview, setPreview] = useState<ReverseProxyPreview | null>(null);
  const [confirmDeploy, setConfirmDeploy] = useState(false);
  const [deploying, setDeploying] = useState(false);
  const [deploySteps, setDeploySteps] = useState<ReverseProxyDeployStep[]>([]);
  const [deployFailedStep, setDeployFailedStep] = useState<string | null>(null);
  const [deployError, setDeployError] = useState<string | null>(null);
  const [deployOutput, setDeployOutput] = useState<string | null>(null);
  const [deployedOK, setDeployedOK] = useState(false);

  // Step 4: Verify
  const [verifying, setVerifying] = useState(false);
  const [verifyRes, setVerifyRes] = useState<ReverseProxyVerify | null>(null);

  useEffect(() => {
    if (!open) return;
    setError(null);
    setStep(0);
    setConfirmDeploy(false);
    setDeploySteps([]);
    setDeployFailedStep(null);
    setDeployError(null);
    setDeployOutput(null);
    setDeployedOK(false);
    setVerifyRes(null);
    setPreflight(null);

    const defaultGW =
      nodes.find((n) => n.transport === 'ssh' && (n.role_override || n.facts?.inferred_role) === 'gateway') ??
      nodes.find((n) => n.transport === 'ssh');

    setNodeID(currentConfig?.node_id || defaultGW?.id || '');
    setHostname(currentConfig?.dns_hostname || '');
    setExternalPort(currentConfig?.external_port || 8443);
    setUpstreamURL(currentConfig?.upstream_url || `http://${window.location.hostname}:${window.location.port || '8080'}`);
    setDdnsEnabled(currentConfig?.ddns_enabled ?? false);
    if (currentConfig?.ddns_provider && DDNS_PRESETS.some((p) => p.id === currentConfig.ddns_provider)) {
      setDdnsProvider(currentConfig.ddns_provider as DDNSPresetID);
    }
    setDdnsServiceName(currentConfig?.ddns_service_name || 'wrtpulse_ddns');
    setTlsMode(currentConfig?.tls_mode || 'acme_dns');
    setAcmeStaging(currentConfig?.acme_staging ?? false);
    if (currentConfig?.acme_dns_provider) {
      if (ACME_PRESETS.some((p) => p.id === currentConfig.acme_dns_provider)) {
        setAcmePreset(currentConfig.acme_dns_provider as ACMEPresetID);
      } else {
        setAcmePreset('custom');
        setCustomAcmePlugin(currentConfig.acme_dns_provider);
      }
    }
  }, [open, currentConfig, nodes]);

  const portBlocked = externalPort === 80 || externalPort === 443 || externalPort < 1024 || externalPort > 65535;
  const selectedNode = nodes.find((n) => n.id === nodeID);
  const ddnsPresetObj = DDNS_PRESETS.find((p) => p.id === ddnsProvider) ?? DDNS_PRESETS[0];
  const acmePresetObj = ACME_PRESETS.find((p) => p.id === acmePreset) ?? ACME_PRESETS[0];

  const handleCopy = async (text: string, label: string) => {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(label);
      setTimeout(() => setCopied(null), 2000);
    } catch {
      setError('Copy failed — select and copy manually.');
    }
  };

  const runPreflight = async () => {
    if (!nodeID || portBlocked) return;
    setRunningPreflight(true);
    setError(null);
    try {
      const res = await api.preflightReverseProxy(nodeID, externalPort);
      setPreflight(res);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Pre-flight check failed');
    } finally {
      setRunningPreflight(false);
    }
  };

  const buildAcmeEnvString = (): string | undefined => {
    if (tlsMode !== 'acme_dns') return undefined;
    if (acmePreset === 'custom') {
      return acmeRawEnv.trim() || undefined;
    }
    const lines: string[] = [];
    for (const f of acmePresetObj.fields) {
      const v = (acmeFieldValues[f.key] ?? '').trim();
      if (v) lines.push(`${f.key}=${v}`);
    }
    return lines.length > 0 ? lines.join('\n') : undefined;
  };

  const saveAndLoadPreview = async (): Promise<boolean> => {
    setSavingAndPreviewing(true);
    setError(null);
    try {
      const ddnsPayload =
        ddnsEnabled && (ddnsUsername.trim() || ddnsPassword.trim() || ddnsUpdateURL.trim())
          ? JSON.stringify({
              username: ddnsUsername.trim(),
              password: ddnsPassword.trim(),
              domain: hostname.trim(),
              lookup_host: hostname.trim(),
              update_url: ddnsUpdateURL.trim(),
            })
          : undefined;

      const providerStr = acmePreset === 'custom' ? customAcmePlugin.trim() : acmePreset;
      const acmeEnv = buildAcmeEnvString();

      await api.updateReverseProxyConfig({
        node_id: nodeID,
        dns_hostname: hostname.trim(),
        external_port: externalPort,
        upstream_url: upstreamURL.trim(),
        tls_mode: tlsMode,
        acme_staging: acmeStaging,
        acme_dns_provider: providerStr,
        ...(acmeEnv ? { acme_dns_env: acmeEnv } : {}),
        ...(customCert.trim() ? { custom_cert_pem: customCert.trim() } : {}),
        ...(customKey.trim() ? { custom_key_pem: customKey.trim() } : {}),
        ddns_enabled: ddnsEnabled,
        ddns_provider: ddnsProvider,
        ddns_service_name: ddnsServiceName.trim() || 'wrtpulse_ddns',
        ...(ddnsPayload ? { ddns_config: ddnsPayload } : {}),
      });

      const bundle = await api.previewReverseProxy();
      setPreview(bundle);
      return true;
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to save and preview configuration');
      return false;
    } finally {
      setSavingAndPreviewing(false);
    }
  };

  const handleNext = async () => {
    setError(null);
    // Auto-sync DuckDNS token from Step 1 to Step 2 if user chose DuckDNS DDNS.
    if (step === 1 && ddnsEnabled && ddnsProvider === 'duckdns.org') {
      setAcmePreset('dns_duckdns');
      if (ddnsPassword.trim() && !acmeFieldValues.DuckDNS_Token) {
        setAcmeFieldValues((prev) => ({ ...prev, DuckDNS_Token: ddnsPassword.trim() }));
      }
    }
    if (step === 1 && ddnsEnabled && ddnsProvider === 'cloudflare.com-v4') {
      setAcmePreset('dns_cf');
      if (ddnsPassword.trim() && !acmeFieldValues.CF_Token) {
        setAcmeFieldValues((prev) => ({ ...prev, CF_Token: ddnsPassword.trim() }));
      }
    }
    if (step === 2) {
      const ok = await saveAndLoadPreview();
      if (!ok) return;
    }
    setStep((s) => Math.min(STEPS.length - 1, s + 1));
  };

  const upsertDeployStep = (ev: ReverseProxyDeployStep) => {
    setDeploySteps((prev) => {
      const idx = prev.findIndex((s) => s.step_id === ev.step_id);
      if (idx === -1) return [...prev, ev];
      const next = [...prev];
      next[idx] = ev;
      return next;
    });
  };

  const handleDeploy = async () => {
    if (!confirmDeploy) return;
    setDeploying(true);
    setError(null);
    setDeploySteps([]);
    setDeployFailedStep(null);
    setDeployError(null);
    try {
      const { result } = await api.deployReverseProxyStream(true, upsertDeployStep);
      setDeploySteps(result.steps);
      setDeployOutput(result.output || null);
      if (result.status === 'deployed') {
        setDeployedOK(true);
        setStep(4);
      } else {
        setDeployFailedStep(result.failed_step ?? null);
        setDeployError(result.error || 'Deployment failed');
      }
    } catch (err) {
      setDeployError(err instanceof ApiError ? err.message : 'Deployment failed');
    } finally {
      setDeploying(false);
    }
  };

  const handleVerify = async () => {
    setVerifying(true);
    setError(null);
    try {
      const res = await api.verifyReverseProxy();
      setVerifyRes(res);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Verification failed');
    } finally {
      setVerifying(false);
    }
  };

  const handleFinish = async () => {
    await onComplete(deployedOK ? 'Reverse proxy deployed and configured' : 'Reverse proxy configuration saved');
    onClose();
  };

  const canNextStep0 = Boolean(nodeID && hostname.trim() && upstreamURL.trim() && !portBlocked);

  return (
    <Dialog open={open} onClose={() => !deploying && onClose()} maxWidth="md" fullWidth>
      <DialogTitle sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
        <AutoFixHighOutlinedIcon color="primary" />
        Reverse Proxy, Let&apos;s Encrypt &amp; DDNS Setup Wizard
      </DialogTitle>
      <DialogContent dividers>
        <Stack spacing={3}>
          <Stepper activeStep={step} alternativeLabel>
            {STEPS.map((label) => (
              <Step key={label}>
                <StepLabel>{label}</StepLabel>
              </Step>
            ))}
          </Stepper>

          {error && <Alert severity="error">{error}</Alert>}

          {/* STEP 0: GATEWAY & ENDPOINT */}
          {step === 0 && (
            <Stack spacing={2}>
              <Alert severity="info">
                Deploys a dedicated <code>nginx-ssl</code> reverse proxy on your primary WAN OpenWRT router using a non-standard HTTPS port (default <code>8443</code>). Ports <code>80</code> and <code>443</code> are hard-blocked so LuCI (<code>uhttpd</code>) remains strictly internal-only.
              </Alert>

              <FormControl size="small" fullWidth>
                <InputLabel>Primary WAN OpenWRT Gateway (SSH)</InputLabel>
                <Select
                  label="Primary WAN OpenWRT Gateway (SSH)"
                  value={nodeID}
                  onChange={(e) => setNodeID(e.target.value)}
                >
                  {nodes.map((n) => (
                    <MenuItem key={n.id} value={n.id} disabled={n.transport !== 'ssh'}>
                      {n.display_name} ({n.host}) {n.transport !== 'ssh' ? '— requires SSH' : ''}
                    </MenuItem>
                  ))}
                </Select>
              </FormControl>

              <Grid container spacing={2}>
                <Grid size={{ xs: 12, sm: 8 }}>
                  <TextField
                    label="Public DNS Hostname (FQDN)"
                    size="small"
                    fullWidth
                    required
                    placeholder="pulse.example.com or myhome.duckdns.org"
                    value={hostname}
                    onChange={(e) => setHostname(e.target.value)}
                  />
                </Grid>
                <Grid size={{ xs: 12, sm: 4 }}>
                  <TextField
                    label="External HTTPS Port"
                    type="number"
                    size="small"
                    fullWidth
                    required
                    error={portBlocked}
                    helperText={portBlocked ? '80/443 blocked; use 1024–65535' : 'Default: 8443'}
                    value={externalPort}
                    onChange={(e) => setExternalPort(Number(e.target.value))}
                  />
                </Grid>
              </Grid>

              <TextField
                label="Upstream wrtpulse LAN URL"
                size="small"
                fullWidth
                required
                placeholder="http://192.168.1.50:8080"
                helperText="LAN IP and port where your OpenWRT router can reach this wrtpulse instance."
                value={upstreamURL}
                onChange={(e) => setUpstreamURL(e.target.value)}
              />

              <Stack direction="row" spacing={1.5} alignItems="center">
                <Button
                  variant="outlined"
                  size="small"
                  startIcon={<FactCheckOutlinedIcon />}
                  onClick={runPreflight}
                  disabled={runningPreflight || !nodeID || portBlocked}
                >
                  {runningPreflight ? 'Checking Router…' : 'Run Read-Only Pre-Flight Check'}
                </Button>
                <Typography variant="caption" color="text.secondary">
                  Checks /overlay free space, apk/opkg, and existing packages without modifying anything.
                </Typography>
              </Stack>

              {preflight && (
                <Card variant="outlined" sx={{ bgcolor: 'action.hover' }}>
                  <CardContent sx={{ py: 1.5, '&:last-child': { pb: 1.5 } }}>
                    <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
                      <Chip size="small" label={`Pkg: ${preflight.package_manager}`} />
                      <Chip
                        size="small"
                        color={preflight.overlay_sufficient ? 'success' : 'warning'}
                        label={`/overlay free: ${preflight.overlay_free_kb} KB`}
                      />
                      <Chip
                        size="small"
                        icon={preflight.nginx_ssl_installed ? <CheckCircleOutlineIcon /> : <WarningAmberOutlinedIcon />}
                        color={preflight.nginx_ssl_installed ? 'success' : 'default'}
                        label={preflight.nginx_ssl_installed ? 'nginx installed' : 'nginx will be installed'}
                      />
                      <Chip
                        size="small"
                        color={preflight.acme_installed ? 'success' : 'default'}
                        label={preflight.acme_installed ? 'acme installed' : 'acme will be installed'}
                      />
                      {preflight.uhttpd_listening && (
                        <Chip size="small" color="info" label="LuCI (uhttpd) detected — untouched" />
                      )}
                    </Stack>
                    {preflight.warnings.map((w, i) => (
                      <Alert key={i} severity="warning" sx={{ mt: 1 }}>
                        {w}
                      </Alert>
                    ))}
                  </CardContent>
                </Card>
              )}
            </Stack>
          )}

          {/* STEP 1: DYNAMIC DNS (OPTIONAL) */}
          {step === 1 && (
            <Stack spacing={2}>
              <FormControlLabel
                control={<Switch checked={ddnsEnabled} onChange={(e) => setDdnsEnabled(e.target.checked)} />}
                label={
                  <Typography variant="subtitle1" fontWeight={600}>
                    Configure OpenWRT Dynamic DNS (ddns-scripts)
                  </Typography>
                }
              />
              <Typography variant="body2" color="text.secondary">
                Recommended if your ISP assigns a changing public IP. Skip this step if you already have DDNS running on your router or a static WAN IP.
              </Typography>

              {ddnsEnabled && (
                <>
                  <Grid container spacing={1.5}>
                    {DDNS_PRESETS.map((p) => {
                      const selected = p.id === ddnsProvider;
                      return (
                        <Grid key={p.id} size={{ xs: 12, sm: 4 }}>
                          <Card
                            variant="outlined"
                            sx={{
                              height: '100%',
                              borderColor: selected ? 'primary.main' : 'divider',
                              borderWidth: selected ? 2 : 1,
                              bgcolor: selected ? 'action.selected' : 'background.paper',
                            }}
                          >
                            <CardActionArea onClick={() => setDdnsProvider(p.id)} sx={{ height: '100%' }}>
                              <CardContent sx={{ py: 1.5 }}>
                                <Typography variant="subtitle2" fontWeight={600}>
                                  {p.title}
                                </Typography>
                                <Typography variant="caption" color="text.secondary">
                                  {p.subtitle}
                                </Typography>
                              </CardContent>
                            </CardActionArea>
                          </Card>
                        </Grid>
                      );
                    })}
                  </Grid>

                  <Alert severity="info">{ddnsPresetObj.hint}</Alert>

                  <Grid container spacing={1.5}>
                    <Grid size={{ xs: 12, sm: 6 }}>
                      <TextField
                        label={ddnsPresetObj.usernameLabel}
                        size="small"
                        fullWidth
                        value={ddnsUsername}
                        onChange={(e) => setDdnsUsername(e.target.value)}
                      />
                    </Grid>
                    <Grid size={{ xs: 12, sm: 6 }}>
                      <TextField
                        label={
                          currentConfig?.has_ddns_config
                            ? `${ddnsPresetObj.passwordLabel} (saved — blank to keep)`
                            : ddnsPresetObj.passwordLabel
                        }
                        type={showDdnsSecret ? 'text' : 'password'}
                        size="small"
                        fullWidth
                        value={ddnsPassword}
                        onChange={(e) => setDdnsPassword(e.target.value)}
                        slotProps={{
                          input: {
                            endAdornment: (
                              <InputAdornment position="end">
                                <IconButton
                                  aria-label={showDdnsSecret ? 'Hide token' : 'Show token'}
                                  onClick={() => setShowDdnsSecret((v) => !v)}
                                  edge="end"
                                  size="small"
                                >
                                  {showDdnsSecret ? <VisibilityOffOutlinedIcon fontSize="small" /> : <VisibilityOutlinedIcon fontSize="small" />}
                                </IconButton>
                              </InputAdornment>
                            ),
                          },
                        }}
                      />
                    </Grid>
                    {ddnsProvider === 'custom' && (
                      <Grid size={{ xs: 12 }}>
                        <TextField
                          label="Custom DDNS Update URL"
                          size="small"
                          fullWidth
                          placeholder="https://example.com/nic/update?hostname=[DOMAIN]&myip=[IP]"
                          value={ddnsUpdateURL}
                          onChange={(e) => setDdnsUpdateURL(e.target.value)}
                        />
                      </Grid>
                    )}
                    <Grid size={{ xs: 12, sm: 6 }}>
                      <TextField
                        label="OpenWRT UCI Section Name"
                        size="small"
                        fullWidth
                        value={ddnsServiceName}
                        onChange={(e) => setDdnsServiceName(e.target.value)}
                      />
                    </Grid>
                  </Grid>
                </>
              )}
            </Stack>
          )}

          {/* STEP 2: TLS & LET'S ENCRYPT */}
          {step === 2 && (
            <Stack spacing={2}>
              <FormControl size="small" fullWidth>
                <InputLabel>TLS Certificate Method</InputLabel>
                <Select
                  label="TLS Certificate Method"
                  value={tlsMode}
                  onChange={(e) => setTlsMode(e.target.value as 'acme_dns' | 'custom_pem')}
                >
                  <MenuItem value="acme_dns">Let&apos;s Encrypt ACME DNS-01 (Automatic renewal, no port 80)</MenuItem>
                  <MenuItem value="custom_pem">Custom Certificate &amp; Private Key (PEM)</MenuItem>
                </Select>
              </FormControl>

              {tlsMode === 'acme_dns' ? (
                <>
                  <Grid container spacing={1.5}>
                    {ACME_PRESETS.map((p) => {
                      const selected = p.id === acmePreset;
                      return (
                        <Grid key={p.id} size={{ xs: 12, sm: 4 }}>
                          <Card
                            variant="outlined"
                            sx={{
                              height: '100%',
                              borderColor: selected ? 'primary.main' : 'divider',
                              borderWidth: selected ? 2 : 1,
                              bgcolor: selected ? 'action.selected' : 'background.paper',
                            }}
                          >
                            <CardActionArea onClick={() => setAcmePreset(p.id)} sx={{ height: '100%' }}>
                              <CardContent sx={{ py: 1.5 }}>
                                <Typography variant="subtitle2" fontWeight={600}>
                                  {p.title}
                                </Typography>
                                <Typography variant="caption" color="text.secondary">
                                  {p.subtitle}
                                </Typography>
                              </CardContent>
                            </CardActionArea>
                          </Card>
                        </Grid>
                      );
                    })}
                  </Grid>

                  <Alert severity="info">{acmePresetObj.hint}</Alert>

                  {acmePreset === 'custom' ? (
                    <>
                      <TextField
                        label="acme.sh DNS Provider Plugin"
                        size="small"
                        fullWidth
                        placeholder="dns_do, dns_linode, dns_hetzner"
                        value={customAcmePlugin}
                        onChange={(e) => setCustomAcmePlugin(e.target.value)}
                      />
                      <TextField
                        label={
                          currentConfig?.has_acme_dns_env
                            ? 'DNS API Credentials (saved — enter KEY=VALUE lines to replace)'
                            : 'DNS API Credentials (one KEY=VALUE per line)'
                        }
                        size="small"
                        fullWidth
                        multiline
                        minRows={3}
                        value={acmeRawEnv}
                        onChange={(e) => setAcmeRawEnv(e.target.value)}
                      />
                    </>
                  ) : (
                    <Stack spacing={1.5}>
                      {acmePresetObj.fields.map((f) => (
                        <TextField
                          key={f.key}
                          label={
                            currentConfig?.has_acme_dns_env
                              ? `${f.label} (saved — blank to keep)`
                              : f.label
                          }
                          type={f.secret && !showAcmeSecret ? 'password' : 'text'}
                          size="small"
                          fullWidth
                          placeholder={f.placeholder}
                          value={acmeFieldValues[f.key] ?? ''}
                          onChange={(e) =>
                            setAcmeFieldValues((prev) => ({ ...prev, [f.key]: e.target.value }))
                          }
                          slotProps={
                            f.secret
                              ? {
                                  input: {
                                    endAdornment: (
                                      <InputAdornment position="end">
                                        <IconButton
                                          aria-label={showAcmeSecret ? 'Hide secret' : 'Show secret'}
                                          onClick={() => setShowAcmeSecret((v) => !v)}
                                          edge="end"
                                          size="small"
                                        >
                                          {showAcmeSecret ? (
                                            <VisibilityOffOutlinedIcon fontSize="small" />
                                          ) : (
                                            <VisibilityOutlinedIcon fontSize="small" />
                                          )}
                                        </IconButton>
                                      </InputAdornment>
                                    ),
                                  },
                                }
                              : undefined
                          }
                        />
                      ))}
                    </Stack>
                  )}

                  <FormControlLabel
                    control={<Switch checked={acmeStaging} onChange={(e) => setAcmeStaging(e.target.checked)} />}
                    label="Use Let's Encrypt Staging CA (recommended for initial dry-run to avoid rate limits)"
                  />
                </>
              ) : (
                <>
                  <TextField
                    label={currentConfig?.has_custom_cert ? 'Fullchain Certificate PEM (saved — paste to replace)' : 'Fullchain Certificate PEM'}
                    size="small"
                    fullWidth
                    multiline
                    minRows={4}
                    value={customCert}
                    onChange={(e) => setCustomCert(e.target.value)}
                  />
                  <TextField
                    label={currentConfig?.has_custom_key ? 'Private Key PEM (saved — paste to replace)' : 'Private Key PEM'}
                    size="small"
                    fullWidth
                    multiline
                    minRows={4}
                    value={customKey}
                    onChange={(e) => setCustomKey(e.target.value)}
                  />
                </>
              )}
            </Stack>
          )}

          {/* STEP 3: PREVIEW & DEPLOY */}
          {step === 3 && (
            <Stack spacing={2}>
              {savingAndPreviewing ? (
                <Box sx={{ display: 'flex', justifyContent: 'center', py: 4 }}>
                  <CircularProgress />
                </Box>
              ) : (
                preview && (
                  <>
                    <Card variant="outlined" sx={{ bgcolor: 'action.hover' }}>
                      <CardContent sx={{ py: 1.5, '&:last-child': { pb: 1.5 } }}>
                        <Typography variant="subtitle2" gutterBottom>
                          Deployment Summary
                        </Typography>
                        <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
                          <Chip size="small" label={`Router: ${selectedNode?.display_name ?? nodeID}`} />
                          <Chip size="small" color="primary" label={`External URL: ${preview.external_url}`} />
                          <Chip size="small" label={`TLS: ${tlsMode === 'acme_dns' ? `Let's Encrypt (${acmePreset === 'custom' ? customAcmePlugin : acmePreset})` : 'Custom PEM'}`} />
                          <Chip size="small" label={`DDNS: ${ddnsEnabled ? ddnsProvider : 'Skipped'}`} />
                          <Chip size="small" color="success" label="LuCI (80/443) untouched" />
                        </Stack>
                      </CardContent>
                    </Card>

                    {preview.warnings?.map((w, i) => (
                      <Alert key={i} severity="warning">
                        {w}
                      </Alert>
                    ))}

                    <Box>
                      <Stack direction="row" justifyContent="space-between" alignItems="center">
                        <Typography variant="subtitle2">/etc/nginx/conf.d/wrtpulse.conf</Typography>
                        <Tooltip title={copied === 'nginx' ? 'Copied!' : 'Copy Nginx config'}>
                          <Button size="small" startIcon={<ContentCopyOutlinedIcon />} onClick={() => handleCopy(preview.nginx_config, 'nginx')}>
                            {copied === 'nginx' ? 'Copied' : 'Copy'}
                          </Button>
                        </Tooltip>
                      </Stack>
                      <Box component="pre" sx={{ m: 0, p: 1.5, bgcolor: 'action.hover', borderRadius: 2, fontSize: 12, overflowX: 'auto', maxHeight: 180 }}>
                        {preview.nginx_config}
                      </Box>
                    </Box>

                    <Divider />

                    <Box>
                      <Stack direction="row" justifyContent="space-between" alignItems="center">
                        <Typography variant="subtitle2">Full Install Script (for review or manual SSH fallback)</Typography>
                        <Tooltip title={copied === 'script' ? 'Copied!' : 'Copy install script'}>
                          <Button size="small" startIcon={<ContentCopyOutlinedIcon />} onClick={() => handleCopy(preview.install_script, 'script')}>
                            {copied === 'script' ? 'Copied' : 'Copy Script'}
                          </Button>
                        </Tooltip>
                      </Stack>
                      <Box component="pre" sx={{ m: 0, p: 1.5, bgcolor: 'action.hover', borderRadius: 2, fontSize: 12, overflowX: 'auto', maxHeight: 200 }}>
                        {preview.install_script}
                      </Box>
                    </Box>

                    <FormControlLabel
                      control={<Checkbox checked={confirmDeploy} onChange={(e) => setConfirmDeploy(e.target.checked)} disabled={deploying} />}
                      label={
                        <Typography variant="body2">
                          I confirm deploying this configuration via SSH to <strong>{selectedNode?.display_name ?? nodeID}</strong> (installs packages, opens WAN TCP port <strong>{externalPort}</strong>, and reloads Nginx &amp; Firewall; LuCI on 80/443 is untouched).
                        </Typography>
                      }
                    />

                    <DeployProgressPanel steps={deploySteps} failedStep={deployFailedStep} error={deployError} />
                  </>
                )
              )}
            </Stack>
          )}

          {/* STEP 4: VERIFY HTTPS */}
          {step === 4 && (
            <Stack spacing={2}>
              {deployedOK && (
                <Alert severity="success">
                  Reverse proxy deployed to <strong>{selectedNode?.display_name ?? nodeID}</strong>. Your gateway IP was automatically added to Trusted Proxies.
                </Alert>
              )}

              {deploySteps.length > 0 && <DeployProgressPanel steps={deploySteps} />}

              {deploySteps.length === 0 && deployOutput && (
                <Box component="pre" sx={{ m: 0, p: 1.5, bgcolor: 'action.hover', borderRadius: 2, fontSize: 12, overflowX: 'auto', maxHeight: 160 }}>
                  {deployOutput}
                </Box>
              )}

              <Stack direction="row" spacing={1.5} alignItems="center">
                <Button
                  variant="contained"
                  color="success"
                  startIcon={<VerifiedUserOutlinedIcon />}
                  onClick={handleVerify}
                  disabled={verifying}
                >
                  {verifying ? 'Verifying…' : 'Verify DNS, HTTPS & TLS Certificate'}
                </Button>
                <Typography variant="caption" color="text.secondary">
                  If Let&apos;s Encrypt DNS-01 is issuing for the first time, wait ~30–60s for DNS TXT propagation.
                </Typography>
              </Stack>

              {verifyRes && (
                <Card variant="outlined">
                  <CardContent>
                    <Typography variant="subtitle2" gutterBottom>
                      Verification Results — {verifyRes.external_url}
                    </Typography>
                    <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
                      <Chip
                        size="small"
                        color={verifyRes.dns_ok ? 'success' : 'error'}
                        label={verifyRes.dns_ok ? `DNS: ${verifyRes.dns_resolved_ips.join(', ')}` : 'DNS Failed'}
                      />
                      <Chip
                        size="small"
                        color={verifyRes.health_ok ? 'success' : 'error'}
                        label={verifyRes.health_ok ? 'HTTPS /api/v1/health OK' : `Health failed (${verifyRes.health_status_code || 'unreachable'})`}
                      />
                      {verifyRes.cert_expires_at && (
                        <Chip
                          size="small"
                          color={(verifyRes.cert_days_left ?? 0) > 14 ? 'success' : 'warning'}
                          label={`Cert: ${verifyRes.cert_subject || 'valid'} · ${verifyRes.cert_days_left}d left (${verifyRes.cert_issuer || ''})`}
                        />
                      )}
                    </Stack>
                    {verifyRes.error && (
                      <Alert severity="error" sx={{ mt: 1.5 }}>
                        {verifyRes.error}
                      </Alert>
                    )}
                  </CardContent>
                </Card>
              )}

              <Alert severity="info">
                If you use Google or GitHub OAuth externally, remember to add{' '}
                <code>https://{hostname.trim()}:{externalPort}/auth/callback/oidc</code> (or <code>/github</code>) to your OAuth provider&apos;s Authorized Redirect URIs.
              </Alert>
            </Stack>
          )}
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose} disabled={deploying}>
          Close
        </Button>
        {step > 0 && step < 4 && (
          <Button onClick={() => setStep((s) => s - 1)} disabled={deploying || savingAndPreviewing}>
            Back
          </Button>
        )}
        {step < 3 && (
          <Button
            variant="contained"
            onClick={handleNext}
            disabled={(step === 0 && !canNextStep0) || savingAndPreviewing}
          >
            {savingAndPreviewing ? 'Generating Preview…' : 'Next'}
          </Button>
        )}
        {step === 3 && (
          <>
            <Button variant="outlined" onClick={() => setStep(4)} disabled={deploying}>
              Skip Deploy (Manual)
            </Button>
            <Button
              variant="contained"
              color="secondary"
              startIcon={<RocketLaunchOutlinedIcon />}
              onClick={handleDeploy}
              disabled={!confirmDeploy || deploying || !preview}
            >
              {deploying ? 'Deploying…' : 'Confirm & Deploy'}
            </Button>
          </>
        )}
        {step === 4 && (
          <Button variant="contained" onClick={handleFinish}>
            Done
          </Button>
        )}
      </DialogActions>
    </Dialog>
  );
}
