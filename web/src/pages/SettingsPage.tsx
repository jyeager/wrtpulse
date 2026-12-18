import React, { useCallback, useEffect, useState } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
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
  FormControl,
  FormControlLabel,
  Grid2 as Grid,
  IconButton,
  InputAdornment,
  InputLabel,
  MenuItem,
  Select,
  Snackbar,
  Stack,
  Switch,
  Tab,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Tabs,
  TextField,
  Tooltip,
  Typography,
} from '@mui/material';
import ContentCopyOutlinedIcon from '@mui/icons-material/ContentCopyOutlined';
import DeleteOutlineIcon from '@mui/icons-material/DeleteOutline';
import SecurityOutlinedIcon from '@mui/icons-material/SecurityOutlined';
import PeopleOutlineIcon from '@mui/icons-material/PeopleOutline';
import HistoryOutlinedIcon from '@mui/icons-material/HistoryOutlined';
import PublicOutlinedIcon from '@mui/icons-material/PublicOutlined';
import CheckCircleOutlineIcon from '@mui/icons-material/CheckCircleOutline';
import WarningAmberOutlinedIcon from '@mui/icons-material/WarningAmberOutlined';
import RocketLaunchOutlinedIcon from '@mui/icons-material/RocketLaunchOutlined';
import CodeOutlinedIcon from '@mui/icons-material/CodeOutlined';
import VerifiedUserOutlinedIcon from '@mui/icons-material/VerifiedUserOutlined';
import FactCheckOutlinedIcon from '@mui/icons-material/FactCheckOutlined';
import LoginOutlinedIcon from '@mui/icons-material/LoginOutlined';
import VisibilityOutlinedIcon from '@mui/icons-material/VisibilityOutlined';
import VisibilityOffOutlinedIcon from '@mui/icons-material/VisibilityOffOutlined';
import AutoFixHighOutlinedIcon from '@mui/icons-material/AutoFixHighOutlined';
import DevicesOutlinedIcon from '@mui/icons-material/DevicesOutlined';
import SpeedOutlinedIcon from '@mui/icons-material/SpeedOutlined';
import ArticleOutlinedIcon from '@mui/icons-material/ArticleOutlined';
import BackupOutlinedIcon from '@mui/icons-material/BackupOutlined';
import CloudDownloadOutlinedIcon from '@mui/icons-material/CloudDownloadOutlined';
import UploadFileOutlinedIcon from '@mui/icons-material/UploadFileOutlined';

import { AuthProviderWizard } from '../components/AuthProviderWizard';
import { DeployProgressPanel } from '../components/DeployProgressPanel';
import { ReverseProxyWizard } from '../components/ReverseProxyWizard';

import {
  api,
  ApiError,
  AuthAllowlistEntry,
  AuthAuditEntry,
  AuthSessionItem,
  AuthSettings,
  DeviceSettings,
  GeoIPStatus,
  MetricsSettings,
  OpenWRTNode,
  OUIStatus,
  ReverseProxyConfig,
  ReverseProxyDeployStep,
  ReverseProxyPreflight,
  ReverseProxyPreview,
  ReverseProxyVerify,
} from '../api/client';
import { useAuth } from '../context/AuthContext';
import { SyslogSettingsTab } from '../components/SyslogSettingsTab';
import { EncryptionKeyCard } from '../components/EncryptionKeyCard';
import { BackupRestoreTab } from '../components/BackupRestoreTab';

const DDNS_PROVIDERS = [
  { value: 'duckdns.org', label: 'DuckDNS (duckdns.org)' },
  { value: 'freedns.afraid.org', label: 'FreeDNS (freedns.afraid.org)' },
  { value: 'cloudflare.com-v4', label: 'Cloudflare (cloudflare.com-v4)' },
  { value: 'porkbun.com', label: 'Porkbun (porkbun.com)' },
  { value: 'route53-v1', label: 'AWS Route53 (route53-v1)' },
  { value: 'no-ip.com', label: 'No-IP (no-ip.com)' },
  { value: 'custom', label: 'Custom Update URL' },
];

export function SettingsPage() {
  const { auth, refreshAuth } = useAuth();
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  const [tab, setTab] = useState(() => {
    const t = searchParams.get('tab');
    if (t === 'devices') return 4;
    if (t === 'metrics') return 5;
    if (t === 'syslog') return 6;
    if (t === 'backup') return 7;
    const n = t ? Number.parseInt(t, 10) : NaN;
    return Number.isFinite(n) && n >= 0 && n <= 7 ? n : 0;
  });
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [toast, setToast] = useState<string | null>(null);

  // Auth Settings state
  const [authSettings, setAuthSettings] = useState<AuthSettings | null>(null);
  const [oidcRedirectURI, setOidcRedirectURI] = useState('');
  const [githubRedirectURI, setGithubRedirectURI] = useState('');
  const [trustedProxiesText, setTrustedProxiesText] = useState('');
  const [internalCIDRsText, setInternalCIDRsText] = useState('');
  const [externalURL, setExternalURL] = useState('');
  const [sessionIdleDays, setSessionIdleDays] = useState(7);
  const [sessionMaxDays, setSessionMaxDays] = useState(30);
  const [oidcEnabled, setOidcEnabled] = useState(false);
  const [oidcIssuerURL, setOidcIssuerURL] = useState('');
  const [oidcClientID, setOidcClientID] = useState('');
  const [oidcClientSecret, setOidcClientSecret] = useState('');
  const [oidcScopes, setOidcScopes] = useState('openid email profile');
  const [oidcGroupsClaim, setOidcGroupsClaim] = useState('groups');
  const [githubEnabled, setGithubEnabled] = useState(false);
  const [githubClientID, setGithubClientID] = useState('');
  const [githubClientSecret, setGithubClientSecret] = useState('');
  const [breakglassEnabled, setBreakglassEnabled] = useState(false);
  const [breakglassUsername, setBreakglassUsername] = useState('admin');
  const [breakglassPassword, setBreakglassPassword] = useState('');
  const [breakglassPasswordConfirm, setBreakglassPasswordConfirm] = useState('');
  const [showBreakglassPassword, setShowBreakglassPassword] = useState(false);
  const [wizardOpen, setWizardOpen] = useState(false);
  const [rpWizardOpen, setRpWizardOpen] = useState(false);
  const [savingAuth, setSavingAuth] = useState(false);

  // Allowlist state
  const [allowlist, setAllowlist] = useState<AuthAllowlistEntry[]>([]);
  const [newProvider, setNewProvider] = useState<'any' | 'oidc' | 'github'>('any');
  const [newMatchType, setNewMatchType] = useState<'email' | 'username' | 'subject' | 'group'>('email');
  const [newMatchValue, setNewMatchValue] = useState('');
  const [newRole, setNewRole] = useState<'viewer' | 'admin'>('viewer');
  const [newNotes, setNewNotes] = useState('');

  // Sessions & Audit state
  const [sessions, setSessions] = useState<AuthSessionItem[]>([]);
  const [auditEvents, setAuditEvents] = useState<AuthAuditEntry[]>([]);

  // Reverse Proxy & DDNS state
  const [nodes, setNodes] = useState<OpenWRTNode[]>([]);
  const [rpConfig, setRpConfig] = useState<ReverseProxyConfig | null>(null);
  const [rpNodeID, setRpNodeID] = useState('');
  const [rpHostname, setRpHostname] = useState('');
  const [rpPort, setRpPort] = useState(8443);
  const [rpUpstream, setRpUpstream] = useState('');
  const [rpTLSMode, setRpTLSMode] = useState<'acme_dns' | 'custom_pem'>('acme_dns');
  const [rpACMEStaging, setRpACMEStaging] = useState(false);
  const [rpACMEDNSProvider, setRpACMEDNSProvider] = useState('dns_cf');
  const [rpACMEDNSEnv, setRpACMEDNSEnv] = useState('');
  const [rpCustomCert, setRpCustomCert] = useState('');
  const [rpCustomKey, setRpCustomKey] = useState('');
  const [rpDDNSEnabled, setRpDDNSEnabled] = useState(false);
  const [rpDDNSProvider, setRpDDNSProvider] = useState('duckdns.org');
  const [rpDDNSServiceName, setRpDDNSServiceName] = useState('wrtpulse_ddns');
  const [rpDDNSUsername, setRpDDNSUsername] = useState('');
  const [rpDDNSPassword, setRpDDNSPassword] = useState('');
  const [rpDDNSUpdateURL, setRpDDNSUpdateURL] = useState('');
  const [savingRP, setSavingRP] = useState(false);

  const [preflight, setPreflight] = useState<ReverseProxyPreflight | null>(null);
  const [runningPreflight, setRunningPreflight] = useState(false);
  const [preview, setPreview] = useState<ReverseProxyPreview | null>(null);
  const [previewOpen, setPreviewOpen] = useState(false);
  const [deployOpen, setDeployOpen] = useState(false);
  const [deploying, setDeploying] = useState(false);
  const [deploySteps, setDeploySteps] = useState<ReverseProxyDeployStep[]>([]);
  const [deployFailedStep, setDeployFailedStep] = useState<string | null>(null);
  const [deployError, setDeployError] = useState<string | null>(null);
  const [deployOutput, setDeployOutput] = useState<string | null>(null);
  const [removeOpen, setRemoveOpen] = useState(false);
  const [removeDDNS, setRemoveDDNS] = useState(false);
  const [removing, setRemoving] = useState(false);
  const [verifyRes, setVerifyRes] = useState<ReverseProxyVerify | null>(null);
  const [verifying, setVerifying] = useState(false);

  // Devices & Offline MAC OUI state (PRD 0002)
  const DEFAULT_WATCH_KEYWORDS = [
    'nas', 'synology', 'unraid', 'proxmox', 'truenas', 'pihole', 'pi-hole', 'adguard',
    'homeassistant', 'home-assistant', 'hass', 'nvr', 'ups', 'plex', 'jellyfin',
    'server', 'raspberry', 'rpi', 'hub', 'bridge', 'switch', 'wrtpulse', 'docker',
    'k8s', 'camera', 'cam', 'ring', 'nest', 'hue', 'lutron', 'ecobee', 'printer',
    'simplisafe',
  ];
  const [devSettings, setDevSettings] = useState<DeviceSettings>({
    sync_interval_sec: 300,
    archive_after_days: 30,
    archive_randomized_days: 7,
    traffic_poll_sec: 2,
    auto_update_oui: false,
    oui_update_days: 30,
    watch_keywords: DEFAULT_WATCH_KEYWORDS,
  });
  const [newWatchKeyword, setNewWatchKeyword] = useState('');
  const [savingDevSettings, setSavingDevSettings] = useState(false);
  const [ouiStatus, setOuiStatus] = useState<OUIStatus | null>(null);
  const [updatingOUI, setUpdatingOUI] = useState(false);

  // Metrics & Offline GeoIP state (PRD 0003)
  const [metricsCfg, setMetricsCfg] = useState<MetricsSettings>({
    poll_interval_sec: 10,
    latency_targets: [
      { target: '1.1.1.1', label: 'Cloudflare DNS', enabled: true },
      { target: '8.8.8.8', label: 'Google DNS', enabled: true },
    ],
    external_fade_sec: 120,
    home_lat: 0,
    home_lon: 0,
    home_label: '',
    auto_update_geoip: false,
    geoip_update_days: 30,
  });
  const [newTargetHost, setNewTargetHost] = useState('');
  const [newTargetLabel, setNewTargetLabel] = useState('');
  const [savingMetrics, setSavingMetrics] = useState(false);
  const [geoStatus, setGeoStatus] = useState<GeoIPStatus | null>(null);
  const [updatingGeo, setUpdatingGeo] = useState(false);

  const hydrateAuthForm = (resp: { settings: AuthSettings; oidc_redirect_uri: string; github_redirect_uri: string }) => {
    const s = resp.settings;
    setAuthSettings(s);
    setOidcRedirectURI(resp.oidc_redirect_uri);
    setGithubRedirectURI(resp.github_redirect_uri);
    setTrustedProxiesText((s.trusted_proxies ?? []).join(', '));
    setInternalCIDRsText((s.internal_cidrs ?? []).join(', '));
    setExternalURL(s.external_url ?? '');
    setSessionIdleDays(Math.max(1, Math.round((s.session_idle_sec || 604800) / 86400)));
    setSessionMaxDays(Math.max(1, Math.round((s.session_max_sec || 2592000) / 86400)));
    setOidcEnabled(s.oidc_enabled);
    setOidcIssuerURL(s.oidc_issuer_url ?? '');
    setOidcClientID(s.oidc_client_id ?? '');
    setOidcClientSecret('');
    setOidcScopes(s.oidc_scopes || 'openid email profile');
    setOidcGroupsClaim(s.oidc_groups_claim || 'groups');
    setGithubEnabled(s.github_enabled);
    setGithubClientID(s.github_client_id ?? '');
    setGithubClientSecret('');
    setBreakglassEnabled(s.breakglass_enabled);
    setBreakglassUsername(s.breakglass_username || 'admin');
    setBreakglassPassword('');
    setBreakglassPasswordConfirm('');
  };

  const hydrateRPForm = (cfg: ReverseProxyConfig) => {
    setRpConfig(cfg);
    setRpNodeID(cfg.node_id || '');
    setRpHostname(cfg.dns_hostname || '');
    setRpPort(cfg.external_port || 8443);
    setRpUpstream(cfg.upstream_url || `http://${window.location.hostname}:${window.location.port || '8080'}`);
    setRpTLSMode(cfg.tls_mode || 'acme_dns');
    setRpACMEStaging(cfg.acme_staging);
    setRpACMEDNSProvider(cfg.acme_dns_provider || 'dns_cf');
    setRpACMEDNSEnv('');
    setRpCustomCert('');
    setRpCustomKey('');
    setRpDDNSEnabled(cfg.ddns_enabled);
    setRpDDNSProvider(cfg.ddns_provider || 'duckdns.org');
    setRpDDNSServiceName(cfg.ddns_service_name || 'wrtpulse_ddns');
  };

  const loadAll = useCallback(async () => {
    if (!auth?.can_edit) {
      setLoading(false);
      return;
    }
    setLoading(true);
    setError(null);
    try {
      const [authResp, allowResp, sessResp, auditResp, rpResp, nodesResp, devCfgResp, ouiResp, metCfgResp, geoResp] = await Promise.all([
        api.getAuthSettings(),
        api.listAllowlist(),
        api.listSessions(),
        api.listAuthAudit(100),
        api.getReverseProxyConfig(),
        api.listNodes(),
        api.getDeviceSettings(),
        api.getOUIStatus(),
        api.getMetricsSettings(),
        api.getGeoIPStatus(),
      ]);
      hydrateAuthForm(authResp);
      setAllowlist(allowResp);
      setSessions(sessResp);
      setAuditEvents(auditResp);
      hydrateRPForm(rpResp);
      setNodes(nodesResp.nodes);
      setDevSettings(devCfgResp);
      setOuiStatus(ouiResp);
      setMetricsCfg(metCfgResp);
      setGeoStatus(geoResp);
      if (!rpResp.node_id && nodesResp.nodes.length > 0) {
        const gw = nodesResp.nodes.find((n) => (n.role_override || n.facts?.inferred_role) === 'gateway') ?? nodesResp.nodes[0];
        setRpNodeID(gw.id);
      }
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to load settings');
    } finally {
      setLoading(false);
    }
  }, [auth?.can_edit]);

  useEffect(() => {
    void loadAll();
  }, [loadAll]);

  const copyText = async (text: string, label: string) => {
    try {
      await navigator.clipboard.writeText(text);
      setToast(`${label} copied to clipboard`);
    } catch {
      setToast('Copy failed — select and copy manually');
    }
  };

  const breakglassPasswordTooShort = breakglassPassword.length > 0 && breakglassPassword.length < 10;
  const breakglassPasswordMismatch =
    (breakglassPassword.length > 0 || breakglassPasswordConfirm.length > 0) &&
    breakglassPassword !== breakglassPasswordConfirm;

  const handleSaveAuth = async () => {
    if (breakglassPasswordTooShort) {
      setError('Break-glass admin password must be at least 10 characters.');
      return;
    }
    if (breakglassPasswordMismatch) {
      setError('Break-glass admin password and confirmation do not match.');
      return;
    }
    setSavingAuth(true);
    setError(null);
    try {
      const resp = await api.updateAuthSettings({
        trusted_proxies: trustedProxiesText.split(',').map((s) => s.trim()).filter(Boolean),
        internal_cidrs: internalCIDRsText.split(',').map((s) => s.trim()).filter(Boolean),
        external_url: externalURL.trim(),
        session_idle_sec: Math.max(3600, sessionIdleDays * 86400),
        session_max_sec: Math.max(86400, sessionMaxDays * 86400),
        oidc_enabled: oidcEnabled,
        oidc_issuer_url: oidcIssuerURL.trim(),
        oidc_client_id: oidcClientID.trim(),
        ...(oidcClientSecret ? { oidc_client_secret: oidcClientSecret } : {}),
        oidc_scopes: oidcScopes.trim(),
        oidc_groups_claim: oidcGroupsClaim.trim(),
        github_enabled: githubEnabled,
        github_client_id: githubClientID.trim(),
        ...(githubClientSecret ? { github_client_secret: githubClientSecret } : {}),
        breakglass_enabled: breakglassEnabled,
        breakglass_username: breakglassUsername.trim(),
        ...(breakglassPassword ? { breakglass_password: breakglassPassword } : {}),
      });
      hydrateAuthForm(resp);
      await refreshAuth();
      setToast('Authentication settings saved');
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to save authentication settings');
    } finally {
      setSavingAuth(false);
    }
  };

  const handleAddAllowlist = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newMatchValue.trim()) return;
    setError(null);
    try {
      const created = await api.createAllowlistEntry({
        provider: newProvider,
        match_type: newMatchType,
        match_value: newMatchValue.trim(),
        role: newRole,
        notes: newNotes.trim(),
      });
      setAllowlist((prev) => [...prev, created]);
      setNewMatchValue('');
      setNewNotes('');
      setNewRole('viewer');
      await refreshAuth();
      setToast('Allowlist entry added');
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to add allowlist entry');
    }
  };

  const handleToggleAllowlistRole = async (entry: AuthAllowlistEntry) => {
    const nextRole = entry.role === 'admin' ? 'viewer' : 'admin';
    try {
      const updated = await api.updateAllowlistEntry(entry.id, nextRole, entry.notes ?? '');
      setAllowlist((prev) => prev.map((e) => (e.id === entry.id ? updated : e)));
      await refreshAuth();
      setToast(`Updated ${entry.match_value} to ${nextRole}`);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to update role');
    }
  };

  const handleDeleteAllowlist = async (id: string) => {
    try {
      await api.deleteAllowlistEntry(id);
      setAllowlist((prev) => prev.filter((e) => e.id !== id));
      await refreshAuth();
      setToast('Allowlist entry removed');
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to delete allowlist entry');
    }
  };

  const handleRevokeSession = async (id: string) => {
    try {
      await api.revokeSession(id);
      setSessions((prev) => prev.filter((s) => s.id !== id));
      setToast('Session revoked');
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to revoke session');
    }
  };

  const handleRevokeAllSessions = async () => {
    try {
      const res = await api.revokeAllSessions();
      setSessions([]);
      await refreshAuth();
      setToast(`Signed out ${res.revoked} active session(s)`);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to sign out sessions');
    }
  };

  const portBlocked = rpPort === 80 || rpPort === 443 || rpPort < 1024 || rpPort > 65535;

  const handleSaveRP = async () => {
    if (portBlocked) {
      setError('Ports 80 and 443 are reserved for internal LuCI (uhttpd). Choose a port between 1024 and 65535.');
      return;
    }
    setSavingRP(true);
    setError(null);
    try {
      const ddnsPayload =
        rpDDNSUsername || rpDDNSPassword || rpDDNSUpdateURL
          ? JSON.stringify({
              username: rpDDNSUsername.trim(),
              password: rpDDNSPassword.trim(),
              domain: rpHostname.trim(),
              lookup_host: rpHostname.trim(),
              update_url: rpDDNSUpdateURL.trim(),
            })
          : undefined;
      const saved = await api.updateReverseProxyConfig({
        node_id: rpNodeID,
        dns_hostname: rpHostname.trim(),
        external_port: rpPort,
        upstream_url: rpUpstream.trim(),
        tls_mode: rpTLSMode,
        acme_staging: rpACMEStaging,
        acme_dns_provider: rpACMEDNSProvider.trim(),
        ...(rpACMEDNSEnv.trim() ? { acme_dns_env: rpACMEDNSEnv.trim() } : {}),
        ...(rpCustomCert.trim() ? { custom_cert_pem: rpCustomCert.trim() } : {}),
        ...(rpCustomKey.trim() ? { custom_key_pem: rpCustomKey.trim() } : {}),
        ddns_enabled: rpDDNSEnabled,
        ddns_provider: rpDDNSProvider,
        ddns_service_name: rpDDNSServiceName.trim() || 'wrtpulse_ddns',
        ...(ddnsPayload ? { ddns_config: ddnsPayload } : {}),
      });
      hydrateRPForm(saved);
      setToast('Reverse proxy configuration saved');
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to save reverse proxy configuration');
    } finally {
      setSavingRP(false);
    }
  };

  const handlePreflight = async () => {
    setRunningPreflight(true);
    setError(null);
    try {
      const res = await api.preflightReverseProxy(rpNodeID, rpPort);
      setPreflight(res);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Pre-flight check failed');
    } finally {
      setRunningPreflight(false);
    }
  };

  const handlePreview = async () => {
    setError(null);
    try {
      const b = await api.previewReverseProxy();
      setPreview(b);
      setPreviewOpen(true);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Preview failed — save valid settings first');
    }
  };

  const handleDeploy = async () => {
    setDeploying(true);
    setError(null);
    setDeploySteps([]);
    setDeployFailedStep(null);
    setDeployError(null);
    try {
      const { result, config } = await api.deployReverseProxyStream(true, (ev) => {
        setDeploySteps((prev) => {
          const idx = prev.findIndex((s) => s.step_id === ev.step_id);
          if (idx === -1) return [...prev, ev];
          const next = [...prev];
          next[idx] = ev;
          return next;
        });
      });
      setDeploySteps(result.steps);
      setDeployOutput(result.output || null);
      if (config) setRpConfig(config);
      if (result.status === 'deployed') {
        setToast('Reverse proxy deployed to OpenWRT router');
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

  const handleRemove = async () => {
    setRemoving(true);
    setError(null);
    try {
      const res = await api.removeReverseProxy(true, removeDDNS);
      setDeployOutput(res.output || 'Removed successfully.');
      setRpConfig(res.config);
      setRemoveOpen(false);
      setToast('Reverse proxy removed from OpenWRT router');
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Removal failed');
      setRemoveOpen(false);
    } finally {
      setRemoving(false);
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

  const handleSaveDevSettings = async () => {
    setSavingDevSettings(true);
    setError(null);
    try {
      const saved = await api.updateDeviceSettings(devSettings);
      setDevSettings(saved);
      setToast('Device sync & archive settings saved');
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to save device settings');
    } finally {
      setSavingDevSettings(false);
    }
  };

  const handleDownloadOUI = async () => {
    setUpdatingOUI(true);
    setError(null);
    try {
      const res = await api.downloadOUI();
      setOuiStatus(res.status);
      setToast(`Downloaded ${res.status.entry_count.toLocaleString()} OUI entries (backfilled ${res.backfilled_devices} interface(s))`);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to download OUI database');
    } finally {
      setUpdatingOUI(false);
    }
  };

  const handleUploadOUI = async (file: File) => {
    setUpdatingOUI(true);
    setError(null);
    try {
      const res = await api.uploadOUI(file);
      setOuiStatus(res.status);
      setToast(`Uploaded ${res.status.entry_count.toLocaleString()} OUI entries (backfilled ${res.backfilled_devices} interface(s))`);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to upload OUI database');
    } finally {
      setUpdatingOUI(false);
    }
  };

  const handleSaveMetricsCfg = async () => {
    setSavingMetrics(true);
    setError(null);
    try {
      const saved = await api.updateMetricsSettings(metricsCfg);
      setMetricsCfg(saved);
      setToast('Metrics & WAN latency settings saved');
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to save metrics settings');
    } finally {
      setSavingMetrics(false);
    }
  };

  const handleDownloadGeoIP = async () => {
    setUpdatingGeo(true);
    setError(null);
    try {
      const st = await api.downloadFreeGeoIP();
      setGeoStatus(st);
      setToast('Downloaded & hot-reloaded offline DB-IP Lite GeoIP database');
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to download GeoIP database');
    } finally {
      setUpdatingGeo(false);
    }
  };

  const handleUploadGeoIP = async (file: File) => {
    setUpdatingGeo(true);
    setError(null);
    try {
      const st = await api.uploadGeoIP(file);
      setGeoStatus(st);
      setToast('Uploaded & hot-reloaded offline .mmdb GeoIP database');
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to upload .mmdb file');
    } finally {
      setUpdatingGeo(false);
    }
  };

  if (!auth?.can_edit) {
    return (
      <Card sx={{ maxWidth: 640, mx: 'auto', mt: 2 }}>
        <CardContent>
          <Stack spacing={2}>
            <Typography variant="h6">Administrator Sign-In Required</Typography>
            <Typography variant="body2" color="text.secondary">
              You are viewing wrtpulse in Read-Only mode. Sign in as an Administrator to configure OAuth/OIDC, manage the external allowlist, revoke sessions, or deploy the OpenWRT reverse proxy.
            </Typography>
            <Box>
              <Button variant="contained" startIcon={<LoginOutlinedIcon />} onClick={() => navigate('/login?next=%2Fsettings')}>
                Sign in as Admin
              </Button>
            </Box>
          </Stack>
        </CardContent>
      </Card>
    );
  }

  return (
    <Stack spacing={2.5}>
      <Box>
        <Typography variant="h5" fontWeight={700}>
          Settings, Auth & External Access
        </Typography>
        <Typography variant="body2" color="text.secondary">
          Configure OIDC / GitHub OAuth, internal-only break-glass admin, fail-closed allowlists, active sessions, and OpenWRT Nginx + Let&apos;s Encrypt + DDNS.
        </Typography>
      </Box>

      {error && (
        <Alert severity="error" onClose={() => setError(null)}>
          {error}
        </Alert>
      )}

      {auth.bootstrap_mode && (
        <Alert severity="info">
          <strong>Local Setup Mode:</strong> Authentication is not yet configured. Enable OIDC/GitHub OAuth (with an <code>admin</code> allowlist rule) or Internal-Only Break-Glass Admin below to activate protected mode.
        </Alert>
      )}

      <Box sx={{ borderBottom: 1, borderColor: 'divider' }}>
        <Tabs value={tab} onChange={(_, v: number) => setTab(v)} variant="scrollable" scrollButtons="auto">
          <Tab icon={<SecurityOutlinedIcon />} iconPosition="start" label="Auth & Providers" />
          <Tab icon={<PeopleOutlineIcon />} iconPosition="start" label={`Allowlist (${allowlist.length})`} />
          <Tab icon={<HistoryOutlinedIcon />} iconPosition="start" label={`Sessions & Audit (${sessions.length})`} />
          <Tab icon={<PublicOutlinedIcon />} iconPosition="start" label="OpenWRT Reverse Proxy & DDNS" />
          <Tab icon={<DevicesOutlinedIcon />} iconPosition="start" label="Devices & MAC OUI" />
          <Tab icon={<SpeedOutlinedIcon />} iconPosition="start" label="Metrics & GeoIP" />
          <Tab icon={<ArticleOutlinedIcon />} iconPosition="start" label="Syslog & Retention" />
          <Tab icon={<BackupOutlinedIcon />} iconPosition="start" label="Backup & Restore" />
        </Tabs>
      </Box>

      {loading ? (
        <Box sx={{ display: 'flex', justifyContent: 'center', py: 6 }}>
          <CircularProgress />
        </Box>
      ) : (
        <>
          {/* TAB 0: AUTH & PROVIDERS */}
          {tab === 0 && (
            <Stack spacing={2.5}>
              <Card variant="outlined" sx={{ bgcolor: 'action.hover' }}>
                <CardContent sx={{ py: 1.75, '&:last-child': { pb: 1.75 } }}>
                  <Stack
                    direction={{ xs: 'column', sm: 'row' }}
                    alignItems={{ xs: 'flex-start', sm: 'center' }}
                    justifyContent="space-between"
                    spacing={1.5}
                  >
                    <Box>
                      <Typography variant="subtitle1" fontWeight={600}>
                        Quick Provider Setup Wizard
                      </Typography>
                      <Typography variant="body2" color="text.secondary">
                        Guided step-by-step setup for Google, GitHub, Microsoft Entra ID, or self-hosted OIDC (Authentik / Authelia / Pocket ID), including auto-adding your admin account to the allowlist.
                      </Typography>
                    </Box>
                    <Button
                      variant="contained"
                      startIcon={<AutoFixHighOutlinedIcon />}
                      onClick={() => setWizardOpen(true)}
                      sx={{ whiteSpace: 'nowrap' }}
                    >
                      Launch Setup Wizard
                    </Button>
                  </Stack>
                </CardContent>
              </Card>

              <Grid container spacing={2.5}>
                {/* OIDC Card */}
                <Grid size={{ xs: 12, lg: 6 }}>
                  <Card variant="outlined" sx={{ height: '100%' }}>
                    <CardContent>
                      <Stack spacing={2}>
                        <Stack direction="row" alignItems="center" justifyContent="space-between">
                          <Typography variant="h6">OIDC Provider</Typography>
                          <FormControlLabel
                            control={<Switch checked={oidcEnabled} onChange={(e) => setOidcEnabled(e.target.checked)} />}
                            label={oidcEnabled ? 'Enabled' : 'Disabled'}
                          />
                        </Stack>
                        <Typography variant="caption" color="text.secondary">
                          Works with Authentik, Authelia, Pocket ID, Google, Keycloak, Tailscale, or any standard OpenID Connect provider (Authorization Code + PKCE S256).
                        </Typography>
                        <TextField
                          label="Issuer URL"
                          size="small"
                          fullWidth
                          placeholder="https://auth.example.com/application/o/wrtpulse/"
                          value={oidcIssuerURL}
                          onChange={(e) => setOidcIssuerURL(e.target.value)}
                        />
                        <TextField
                          label="Client ID"
                          size="small"
                          fullWidth
                          value={oidcClientID}
                          onChange={(e) => setOidcClientID(e.target.value)}
                        />
                        <TextField
                          label={authSettings?.oidc_has_secret ? 'Client Secret (saved — enter new value to replace)' : 'Client Secret (optional for public PKCE)'}
                          type="password"
                          size="small"
                          fullWidth
                          value={oidcClientSecret}
                          onChange={(e) => setOidcClientSecret(e.target.value)}
                        />
                        <Grid container spacing={1.5}>
                          <Grid size={{ xs: 12, sm: 7 }}>
                            <TextField
                              label="Scopes"
                              size="small"
                              fullWidth
                              value={oidcScopes}
                              onChange={(e) => setOidcScopes(e.target.value)}
                            />
                          </Grid>
                          <Grid size={{ xs: 12, sm: 5 }}>
                            <TextField
                              label="Groups Claim"
                              size="small"
                              fullWidth
                              value={oidcGroupsClaim}
                              onChange={(e) => setOidcGroupsClaim(e.target.value)}
                            />
                          </Grid>
                        </Grid>
                        <Box sx={{ bgcolor: 'action.hover', p: 1.25, borderRadius: 2, display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 1 }}>
                          <Box sx={{ overflow: 'hidden' }}>
                            <Typography variant="caption" color="text.secondary" display="block">
                              OIDC Redirect URI
                            </Typography>
                            <Typography variant="body2" fontFamily="monospace" noWrap>
                              {oidcRedirectURI}
                            </Typography>
                          </Box>
                          <Tooltip title="Copy Redirect URI">
                            <IconButton size="small" onClick={() => copyText(oidcRedirectURI, 'OIDC Redirect URI')}>
                              <ContentCopyOutlinedIcon fontSize="small" />
                            </IconButton>
                          </Tooltip>
                        </Box>
                      </Stack>
                    </CardContent>
                  </Card>
                </Grid>

                {/* GitHub OAuth Card */}
                <Grid size={{ xs: 12, lg: 6 }}>
                  <Card variant="outlined" sx={{ height: '100%' }}>
                    <CardContent>
                      <Stack spacing={2}>
                        <Stack direction="row" alignItems="center" justifyContent="space-between">
                          <Typography variant="h6">GitHub OAuth</Typography>
                          <FormControlLabel
                            control={<Switch checked={githubEnabled} onChange={(e) => setGithubEnabled(e.target.checked)} />}
                            label={githubEnabled ? 'Enabled' : 'Disabled'}
                          />
                        </Stack>
                        <Typography variant="caption" color="text.secondary">
                          Create a GitHub OAuth App in GitHub Settings → Developer settings → OAuth Apps and paste the Client ID and Client Secret below.
                        </Typography>
                        <TextField
                          label="GitHub Client ID"
                          size="small"
                          fullWidth
                          value={githubClientID}
                          onChange={(e) => setGithubClientID(e.target.value)}
                        />
                        <TextField
                          label={authSettings?.github_has_secret ? 'GitHub Client Secret (saved — enter new value to replace)' : 'GitHub Client Secret'}
                          type="password"
                          size="small"
                          fullWidth
                          value={githubClientSecret}
                          onChange={(e) => setGithubClientSecret(e.target.value)}
                        />
                        <Box sx={{ bgcolor: 'action.hover', p: 1.25, borderRadius: 2, display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 1 }}>
                          <Box sx={{ overflow: 'hidden' }}>
                            <Typography variant="caption" color="text.secondary" display="block">
                              GitHub Callback URL
                            </Typography>
                            <Typography variant="body2" fontFamily="monospace" noWrap>
                              {githubRedirectURI}
                            </Typography>
                          </Box>
                          <Tooltip title="Copy Callback URL">
                            <IconButton size="small" onClick={() => copyText(githubRedirectURI, 'GitHub Callback URL')}>
                              <ContentCopyOutlinedIcon fontSize="small" />
                            </IconButton>
                          </Tooltip>
                        </Box>
                      </Stack>
                    </CardContent>
                  </Card>
                </Grid>

                {/* Break-Glass Local Admin Card */}
                <Grid size={{ xs: 12, lg: 6 }}>
                  <Card variant="outlined" sx={{ height: '100%' }}>
                    <CardContent>
                      <Stack spacing={2}>
                        <Stack direction="row" alignItems="center" justifyContent="space-between">
                          <Typography variant="h6">Internal-Only Break-Glass Admin</Typography>
                          <FormControlLabel
                            control={<Switch checked={breakglassEnabled} onChange={(e) => setBreakglassEnabled(e.target.checked)} />}
                            label={breakglassEnabled ? 'Enabled' : 'Disabled'}
                          />
                        </Stack>
                        <Alert severity="info" sx={{ py: 0.5 }}>
                          Password is hashed with Argon2id. External requests to break-glass login are strictly rejected with <strong>HTTP 403 Forbidden</strong>.
                        </Alert>
                        <TextField
                          label="Local Admin Username"
                          size="small"
                          fullWidth
                          value={breakglassUsername}
                          onChange={(e) => setBreakglassUsername(e.target.value)}
                        />
                        <TextField
                          label={
                            authSettings?.breakglass_has_password
                              ? 'New Password (leave blank to keep existing)'
                              : 'Admin Password (min 10 characters)'
                          }
                          type={showBreakglassPassword ? 'text' : 'password'}
                          size="small"
                          fullWidth
                          error={breakglassPasswordTooShort}
                          helperText={breakglassPasswordTooShort ? 'Must be at least 10 characters.' : undefined}
                          value={breakglassPassword}
                          onChange={(e) => setBreakglassPassword(e.target.value)}
                          slotProps={{
                            input: {
                              endAdornment: (
                                <InputAdornment position="end">
                                  <IconButton
                                    aria-label={showBreakglassPassword ? 'Hide password' : 'Show password'}
                                    onClick={() => setShowBreakglassPassword((v) => !v)}
                                    edge="end"
                                    size="small"
                                  >
                                    {showBreakglassPassword ? <VisibilityOffOutlinedIcon fontSize="small" /> : <VisibilityOutlinedIcon fontSize="small" />}
                                  </IconButton>
                                </InputAdornment>
                              ),
                            },
                          }}
                        />
                        <TextField
                          label="Confirm Password"
                          type={showBreakglassPassword ? 'text' : 'password'}
                          size="small"
                          fullWidth
                          error={breakglassPasswordMismatch}
                          helperText={breakglassPasswordMismatch ? 'Passwords must match.' : undefined}
                          value={breakglassPasswordConfirm}
                          onChange={(e) => setBreakglassPasswordConfirm(e.target.value)}
                          slotProps={{
                            input: {
                              endAdornment: (
                                <InputAdornment position="end">
                                  <IconButton
                                    aria-label={showBreakglassPassword ? 'Hide password' : 'Show password'}
                                    onClick={() => setShowBreakglassPassword((v) => !v)}
                                    edge="end"
                                    size="small"
                                  >
                                    {showBreakglassPassword ? <VisibilityOffOutlinedIcon fontSize="small" /> : <VisibilityOutlinedIcon fontSize="small" />}
                                  </IconButton>
                                </InputAdornment>
                              ),
                            },
                          }}
                        />
                      </Stack>
                    </CardContent>
                  </Card>
                </Grid>

                {/* Zones, Trusted Proxies & Sessions Card */}
                <Grid size={{ xs: 12, lg: 6 }}>
                  <Card variant="outlined" sx={{ height: '100%' }}>
                    <CardContent>
                      <Stack spacing={2}>
                        <Typography variant="h6">Network Zones, Proxies & Sessions</Typography>
                        <TextField
                          label="External HTTPS URL"
                          size="small"
                          fullWidth
                          placeholder="https://pulse.example.com:8443"
                          helperText="Used to build OAuth callback URLs when accessing externally."
                          value={externalURL}
                          onChange={(e) => setExternalURL(e.target.value)}
                        />
                        <TextField
                          label="Trusted Reverse Proxy IPs / CIDRs"
                          size="small"
                          fullWidth
                          placeholder="192.168.1.1, 10.0.0.1"
                          helperText="Only X-Forwarded-For headers from these IPs are trusted (prevents IP spoofing)."
                          value={trustedProxiesText}
                          onChange={(e) => setTrustedProxiesText(e.target.value)}
                        />
                        <TextField
                          label="Additional Internal CIDRs"
                          size="small"
                          fullWidth
                          placeholder="192.168.10.0/24, 10.10.0.0/16"
                          helperText="Combined with discovered VLANs marked Trusted Internal."
                          value={internalCIDRsText}
                          onChange={(e) => setInternalCIDRsText(e.target.value)}
                        />
                        <Grid container spacing={1.5}>
                          <Grid size={{ xs: 6 }}>
                            <TextField
                              label="Session Idle TTL (days)"
                              type="number"
                              size="small"
                              fullWidth
                              value={sessionIdleDays}
                              onChange={(e) => setSessionIdleDays(Number(e.target.value))}
                            />
                          </Grid>
                          <Grid size={{ xs: 6 }}>
                            <TextField
                              label="Session Max TTL (days)"
                              type="number"
                              size="small"
                              fullWidth
                              value={sessionMaxDays}
                              onChange={(e) => setSessionMaxDays(Number(e.target.value))}
                            />
                          </Grid>
                        </Grid>
                      </Stack>
                    </CardContent>
                  </Card>
                </Grid>
              </Grid>

              <Box sx={{ display: 'flex', justifyContent: 'flex-end' }}>
                <Button
                  variant="contained"
                  size="large"
                  onClick={handleSaveAuth}
                  disabled={savingAuth || breakglassPasswordTooShort || breakglassPasswordMismatch}
                >
                  {savingAuth ? 'Saving…' : 'Save Auth Settings'}
                </Button>
              </Box>

              <EncryptionKeyCard onToast={setToast} />
            </Stack>
          )}

          {/* TAB 1: ALLOWLIST & ROLES */}
          {tab === 1 && (
            <Stack spacing={2.5}>
              <Alert severity="info">
                External access is <strong>fail-closed</strong>: only accounts matching a rule below may sign in. New entries default to <strong>Viewer</strong> (least privilege); promote trusted owners to <strong>Admin</strong> to allow edits.
              </Alert>

              <Card variant="outlined">
                <CardContent>
                  <Box component="form" onSubmit={handleAddAllowlist}>
                    <Grid container spacing={1.5} alignItems="center">
                      <Grid size={{ xs: 12, sm: 2 }}>
                        <FormControl size="small" fullWidth>
                          <InputLabel>Provider</InputLabel>
                          <Select
                            label="Provider"
                            value={newProvider}
                            onChange={(e) => setNewProvider(e.target.value as 'any' | 'oidc' | 'github')}
                          >
                            <MenuItem value="any">Any</MenuItem>
                            <MenuItem value="oidc">OIDC</MenuItem>
                            <MenuItem value="github">GitHub</MenuItem>
                          </Select>
                        </FormControl>
                      </Grid>
                      <Grid size={{ xs: 12, sm: 2 }}>
                        <FormControl size="small" fullWidth>
                          <InputLabel>Match</InputLabel>
                          <Select
                            label="Match"
                            value={newMatchType}
                            onChange={(e) =>
                              setNewMatchType(e.target.value as 'email' | 'username' | 'subject' | 'group')
                            }
                          >
                            <MenuItem value="email">Email</MenuItem>
                            <MenuItem value="username">Username</MenuItem>
                            <MenuItem value="subject">Subject ID</MenuItem>
                            <MenuItem value="group">OIDC Group</MenuItem>
                          </Select>
                        </FormControl>
                      </Grid>
                      <Grid size={{ xs: 12, sm: 3 }}>
                        <TextField
                          label="Value"
                          size="small"
                          fullWidth
                          required
                          placeholder={newMatchType === 'email' ? 'owner@example.com' : 'username or group'}
                          value={newMatchValue}
                          onChange={(e) => setNewMatchValue(e.target.value)}
                        />
                      </Grid>
                      <Grid size={{ xs: 6, sm: 2 }}>
                        <FormControl size="small" fullWidth>
                          <InputLabel>Role</InputLabel>
                          <Select
                            label="Role"
                            value={newRole}
                            onChange={(e) => setNewRole(e.target.value as 'viewer' | 'admin')}
                          >
                            <MenuItem value="viewer">Viewer</MenuItem>
                            <MenuItem value="admin">Admin</MenuItem>
                          </Select>
                        </FormControl>
                      </Grid>
                      <Grid size={{ xs: 6, sm: 3 }}>
                        <Button type="submit" variant="contained" fullWidth>
                          Add to Allowlist
                        </Button>
                      </Grid>
                    </Grid>
                  </Box>
                </CardContent>
              </Card>

              <Card variant="outlined">
                <TableContainer>
                  <Table size="small">
                    <TableHead>
                      <TableRow>
                        <TableCell>Provider</TableCell>
                        <TableCell>Match Type</TableCell>
                        <TableCell>Identity / Group</TableCell>
                        <TableCell>Role</TableCell>
                        <TableCell align="right">Actions</TableCell>
                      </TableRow>
                    </TableHead>
                    <TableBody>
                      {allowlist.length === 0 ? (
                        <TableRow>
                          <TableCell colSpan={5} align="center" sx={{ py: 3, color: 'text.secondary' }}>
                            No allowlist entries yet. External OAuth sign-ins will be denied until you add an account.
                          </TableCell>
                        </TableRow>
                      ) : (
                        allowlist.map((entry) => (
                          <TableRow key={entry.id}>
                            <TableCell>{entry.provider.toUpperCase()}</TableCell>
                            <TableCell>{entry.match_type}</TableCell>
                            <TableCell sx={{ fontFamily: 'monospace' }}>{entry.match_value}</TableCell>
                            <TableCell>
                              <Chip
                                size="small"
                                label={entry.role}
                                color={entry.role === 'admin' ? 'primary' : 'default'}
                                onClick={() => handleToggleAllowlistRole(entry)}
                              />
                            </TableCell>
                            <TableCell align="right">
                              <Button size="small" onClick={() => handleToggleAllowlistRole(entry)}>
                                {entry.role === 'admin' ? 'Demote' : 'Promote to Admin'}
                              </Button>
                              <IconButton size="small" color="error" onClick={() => handleDeleteAllowlist(entry.id)}>
                                <DeleteOutlineIcon fontSize="small" />
                              </IconButton>
                            </TableCell>
                          </TableRow>
                        ))
                      )}
                    </TableBody>
                  </Table>
                </TableContainer>
              </Card>
            </Stack>
          )}

          {/* TAB 2: SESSIONS & AUDIT LOG */}
          {tab === 2 && (
            <Stack spacing={2.5}>
              <Card variant="outlined">
                <CardContent>
                  <Stack direction="row" alignItems="center" justifyContent="space-between" sx={{ mb: 1.5 }}>
                    <Typography variant="h6">Active Sessions</Typography>
                    <Button
                      variant="outlined"
                      color="error"
                      size="small"
                      disabled={sessions.length === 0}
                      onClick={handleRevokeAllSessions}
                    >
                      Sign Out All Sessions
                    </Button>
                  </Stack>
                  <TableContainer>
                    <Table size="small">
                      <TableHead>
                        <TableRow>
                          <TableCell>User</TableCell>
                          <TableCell>Provider</TableCell>
                          <TableCell>Role</TableCell>
                          <TableCell>IP</TableCell>
                          <TableCell>Last Seen</TableCell>
                          <TableCell align="right">Revoke</TableCell>
                        </TableRow>
                      </TableHead>
                      <TableBody>
                        {sessions.length === 0 ? (
                          <TableRow>
                            <TableCell colSpan={6} align="center" sx={{ py: 2, color: 'text.secondary' }}>
                              No active authenticated sessions.
                            </TableCell>
                          </TableRow>
                        ) : (
                          sessions.map((s) => (
                            <TableRow key={s.id}>
                              <TableCell>
                                {s.user_name || s.user_email}
                                {s.current && <Chip size="small" label="Current" color="success" sx={{ ml: 1 }} />}
                              </TableCell>
                              <TableCell>{s.provider}</TableCell>
                              <TableCell>{s.role}</TableCell>
                              <TableCell sx={{ fontFamily: 'monospace' }}>{s.created_ip || '—'}</TableCell>
                              <TableCell>{new Date(s.last_seen_at).toLocaleString()}</TableCell>
                              <TableCell align="right">
                                <IconButton size="small" color="error" onClick={() => handleRevokeSession(s.id)}>
                                  <DeleteOutlineIcon fontSize="small" />
                                </IconButton>
                              </TableCell>
                            </TableRow>
                          ))
                        )}
                      </TableBody>
                    </Table>
                  </TableContainer>
                </CardContent>
              </Card>

              <Card variant="outlined">
                <CardContent>
                  <Typography variant="h6" sx={{ mb: 1.5 }}>
                    Authentication & Reverse Proxy Audit Log
                  </Typography>
                  <TableContainer sx={{ maxHeight: 380 }}>
                    <Table size="small" stickyHeader>
                      <TableHead>
                        <TableRow>
                          <TableCell>Time</TableCell>
                          <TableCell>Event</TableCell>
                          <TableCell>Zone</TableCell>
                          <TableCell>Client IP</TableCell>
                          <TableCell>Actor</TableCell>
                          <TableCell>Details</TableCell>
                        </TableRow>
                      </TableHead>
                      <TableBody>
                        {auditEvents.length === 0 ? (
                          <TableRow>
                            <TableCell colSpan={6} align="center" sx={{ py: 2, color: 'text.secondary' }}>
                              No audit events recorded yet.
                            </TableCell>
                          </TableRow>
                        ) : (
                          auditEvents.map((ev) => (
                            <TableRow key={ev.id}>
                              <TableCell sx={{ whiteSpace: 'nowrap' }}>{new Date(ev.ts).toLocaleString()}</TableCell>
                              <TableCell sx={{ fontFamily: 'monospace', fontSize: 12 }}>{ev.event_type}</TableCell>
                              <TableCell>{ev.zone || '—'}</TableCell>
                              <TableCell sx={{ fontFamily: 'monospace' }}>{ev.client_ip || '—'}</TableCell>
                              <TableCell>{ev.actor || '—'}</TableCell>
                              <TableCell>{ev.details || '—'}</TableCell>
                            </TableRow>
                          ))
                        )}
                      </TableBody>
                    </Table>
                  </TableContainer>
                </CardContent>
              </Card>
            </Stack>
          )}

          {/* TAB 3: OPENWRT REVERSE PROXY & DDNS */}
          {tab === 3 && (
            <Stack spacing={2.5}>
              <Card variant="outlined" sx={{ bgcolor: 'action.hover' }}>
                <CardContent sx={{ py: 1.75, '&:last-child': { pb: 1.75 } }}>
                  <Stack
                    direction={{ xs: 'column', sm: 'row' }}
                    alignItems={{ xs: 'flex-start', sm: 'center' }}
                    justifyContent="space-between"
                    spacing={1.5}
                  >
                    <Box>
                      <Typography variant="subtitle1" fontWeight={600}>
                        Reverse Proxy, Let&apos;s Encrypt &amp; DDNS Setup Wizard
                      </Typography>
                      <Typography variant="body2" color="text.secondary">
                        Step-by-step setup for your OpenWRT WAN gateway: pre-flight check, optional DDNS (DuckDNS, Cloudflare, FreeDNS, Porkbun), Let&apos;s Encrypt ACME DNS-01, Nginx preview, SSH deploy, and HTTPS verification.
                      </Typography>
                    </Box>
                    <Button
                      variant="contained"
                      startIcon={<AutoFixHighOutlinedIcon />}
                      onClick={() => setRpWizardOpen(true)}
                      sx={{ whiteSpace: 'nowrap' }}
                    >
                      Launch Setup Wizard
                    </Button>
                  </Stack>
                </CardContent>
              </Card>

              <Alert severity="info">
                <strong>LuCI Safety Guardrail:</strong> wrtpulse deploys a dedicated <code>nginx-ssl</code> virtual host on a non-standard port (default <code>8443</code>) and opens only that single WAN port. Ports <code>80</code> and <code>443</code> are hard-blocked so OpenWRT LuCI (<code>uhttpd</code>) remains strictly internal-only and untouched.
              </Alert>

              {rpConfig && (
                <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
                  <Chip
                    size="small"
                    label={`Status: ${rpConfig.deploy_status}`}
                    color={rpConfig.deploy_status === 'deployed' ? 'success' : rpConfig.deploy_status === 'error' ? 'error' : 'default'}
                  />
                  {rpConfig.tls_cert_expires_at && (
                    <Chip
                      size="small"
                      icon={<VerifiedUserOutlinedIcon />}
                      label={`TLS Cert expires ${new Date(rpConfig.tls_cert_expires_at).toLocaleDateString()}`}
                      color="primary"
                      variant="outlined"
                    />
                  )}
                  {rpConfig.last_deployed_at && (
                    <Chip size="small" label={`Deployed ${new Date(rpConfig.last_deployed_at).toLocaleString()}`} variant="outlined" />
                  )}
                </Stack>
              )}

              <Grid container spacing={2.5}>
                <Grid size={{ xs: 12, lg: 6 }}>
                  <Card variant="outlined" sx={{ height: '100%' }}>
                    <CardContent>
                      <Stack spacing={2}>
                        <Typography variant="h6">Gateway & Endpoint</Typography>
                        <FormControl size="small" fullWidth>
                          <InputLabel>Primary WAN OpenWRT Gateway (SSH)</InputLabel>
                          <Select
                            label="Primary WAN OpenWRT Gateway (SSH)"
                            value={rpNodeID}
                            onChange={(e) => setRpNodeID(e.target.value)}
                          >
                            {nodes.map((n) => (
                              <MenuItem key={n.id} value={n.id} disabled={n.transport !== 'ssh'}>
                                {n.display_name} ({n.host}) {n.transport !== 'ssh' ? '— requires SSH' : ''}
                              </MenuItem>
                            ))}
                          </Select>
                        </FormControl>
                        <TextField
                          label="Public DNS Hostname (FQDN)"
                          size="small"
                          fullWidth
                          placeholder="pulse.example.com"
                          value={rpHostname}
                          onChange={(e) => setRpHostname(e.target.value)}
                        />
                        <TextField
                          label="External HTTPS Port (1024–65535; 80 & 443 blocked)"
                          type="number"
                          size="small"
                          fullWidth
                          error={portBlocked}
                          helperText={
                            portBlocked
                              ? 'Ports 80 and 443 are blocked to keep LuCI (uhttpd) internal-only. Use e.g. 8443.'
                              : 'Only this single TCP port will be opened on the WAN firewall.'
                          }
                          value={rpPort}
                          onChange={(e) => setRpPort(Number(e.target.value))}
                        />
                        <TextField
                          label="Upstream wrtpulse LAN URL"
                          size="small"
                          fullWidth
                          placeholder="http://192.168.1.50:8080"
                          helperText="LAN address where this wrtpulse container is reachable from the gateway router."
                          value={rpUpstream}
                          onChange={(e) => setRpUpstream(e.target.value)}
                        />
                      </Stack>
                    </CardContent>
                  </Card>
                </Grid>

                <Grid size={{ xs: 12, lg: 6 }}>
                  <Card variant="outlined" sx={{ height: '100%' }}>
                    <CardContent>
                      <Stack spacing={2}>
                        <Typography variant="h6">TLS Certificate</Typography>
                        <FormControl size="small" fullWidth>
                          <InputLabel>TLS Mode</InputLabel>
                          <Select
                            label="TLS Mode"
                            value={rpTLSMode}
                            onChange={(e) => setRpTLSMode(e.target.value as 'acme_dns' | 'custom_pem')}
                          >
                            <MenuItem value="acme_dns">Let&apos;s Encrypt ACME DNS-01 (Recommended — no port 80)</MenuItem>
                            <MenuItem value="custom_pem">Custom Certificate & Key (PEM)</MenuItem>
                          </Select>
                        </FormControl>

                        {rpTLSMode === 'acme_dns' ? (
                          <>
                            <TextField
                              label="acme.sh DNS Provider Plugin"
                              size="small"
                              fullWidth
                              placeholder="dns_cf, dns_duckdns, dns_porkbun, dns_aws"
                              value={rpACMEDNSProvider}
                              onChange={(e) => setRpACMEDNSProvider(e.target.value)}
                            />
                            <TextField
                              label={
                                rpConfig?.has_acme_dns_env
                                  ? 'DNS API Credentials (saved — enter KEY=VALUE lines to replace)'
                                  : 'DNS API Credentials (one KEY=VALUE per line)'
                              }
                              size="small"
                              fullWidth
                              multiline
                              minRows={3}
                              placeholder={'CF_Token=your_api_token\nCF_Account_ID=your_account_id'}
                              value={rpACMEDNSEnv}
                              onChange={(e) => setRpACMEDNSEnv(e.target.value)}
                            />
                            <FormControlLabel
                              control={<Switch checked={rpACMEStaging} onChange={(e) => setRpACMEStaging(e.target.checked)} />}
                              label="Use Let's Encrypt Staging CA (recommended for first test)"
                            />
                          </>
                        ) : (
                          <>
                            <TextField
                              label={rpConfig?.has_custom_cert ? 'Fullchain Certificate PEM (saved — paste to replace)' : 'Fullchain Certificate PEM'}
                              size="small"
                              fullWidth
                              multiline
                              minRows={3}
                              value={rpCustomCert}
                              onChange={(e) => setRpCustomCert(e.target.value)}
                            />
                            <TextField
                              label={rpConfig?.has_custom_key ? 'Private Key PEM (saved — paste to replace)' : 'Private Key PEM'}
                              size="small"
                              fullWidth
                              multiline
                              minRows={3}
                              value={rpCustomKey}
                              onChange={(e) => setRpCustomKey(e.target.value)}
                            />
                          </>
                        )}
                      </Stack>
                    </CardContent>
                  </Card>
                </Grid>

                {/* Optional DDNS Card */}
                <Grid size={{ xs: 12 }}>
                  <Card variant="outlined">
                    <CardContent>
                      <Stack spacing={2}>
                        <Stack direction="row" alignItems="center" justifyContent="space-between">
                          <Typography variant="h6">Optional OpenWRT Dynamic DNS (ddns-scripts)</Typography>
                          <FormControlLabel
                            control={<Switch checked={rpDDNSEnabled} onChange={(e) => setRpDDNSEnabled(e.target.checked)} />}
                            label={rpDDNSEnabled ? 'Enabled' : 'Disabled'}
                          />
                        </Stack>
                        {rpDDNSEnabled && (
                          <Grid container spacing={1.5}>
                            <Grid size={{ xs: 12, sm: 4 }}>
                              <FormControl size="small" fullWidth>
                                <InputLabel>DDNS Provider</InputLabel>
                                <Select
                                  label="DDNS Provider"
                                  value={rpDDNSProvider}
                                  onChange={(e) => setRpDDNSProvider(e.target.value)}
                                >
                                  {DDNS_PROVIDERS.map((p) => (
                                    <MenuItem key={p.value} value={p.value}>
                                      {p.label}
                                    </MenuItem>
                                  ))}
                                </Select>
                              </FormControl>
                            </Grid>
                            <Grid size={{ xs: 12, sm: 4 }}>
                              <TextField
                                label="UCI Service Name"
                                size="small"
                                fullWidth
                                value={rpDDNSServiceName}
                                onChange={(e) => setRpDDNSServiceName(e.target.value)}
                              />
                            </Grid>
                            <Grid size={{ xs: 12, sm: 4 }}>
                              <TextField
                                label="Username / Zone"
                                size="small"
                                fullWidth
                                value={rpDDNSUsername}
                                onChange={(e) => setRpDDNSUsername(e.target.value)}
                              />
                            </Grid>
                            <Grid size={{ xs: 12, sm: 6 }}>
                              <TextField
                                label={rpConfig?.has_ddns_config ? 'API Token / Password (saved — enter to replace)' : 'API Token / Password'}
                                type="password"
                                size="small"
                                fullWidth
                                value={rpDDNSPassword}
                                onChange={(e) => setRpDDNSPassword(e.target.value)}
                              />
                            </Grid>
                            {rpDDNSProvider === 'custom' && (
                              <Grid size={{ xs: 12, sm: 6 }}>
                                <TextField
                                  label="Custom Update URL"
                                  size="small"
                                  fullWidth
                                  placeholder="https://example.com/nic/update?hostname=[DOMAIN]&myip=[IP]"
                                  value={rpDDNSUpdateURL}
                                  onChange={(e) => setRpDDNSUpdateURL(e.target.value)}
                                />
                              </Grid>
                            )}
                          </Grid>
                        )}
                      </Stack>
                    </CardContent>
                  </Card>
                </Grid>
              </Grid>

              {/* Action Bar */}
              <Stack direction="row" spacing={1.5} flexWrap="wrap" useFlexGap>
                <Button variant="contained" onClick={handleSaveRP} disabled={savingRP || portBlocked}>
                  {savingRP ? 'Saving…' : 'Save Configuration'}
                </Button>
                <Button
                  variant="outlined"
                  startIcon={<FactCheckOutlinedIcon />}
                  onClick={handlePreflight}
                  disabled={runningPreflight || !rpNodeID || portBlocked}
                >
                  {runningPreflight ? 'Checking…' : '1. Pre-Flight Check'}
                </Button>
                <Button variant="outlined" startIcon={<CodeOutlinedIcon />} onClick={handlePreview}>
                  2. Preview & Manual Export
                </Button>
                <Button
                  variant="contained"
                  color="secondary"
                  startIcon={<RocketLaunchOutlinedIcon />}
                  onClick={() => setDeployOpen(true)}
                  disabled={!rpNodeID || !rpHostname || portBlocked}
                >
                  3. Deploy to Router
                </Button>
                <Button
                  variant="outlined"
                  color="success"
                  startIcon={<VerifiedUserOutlinedIcon />}
                  onClick={handleVerify}
                  disabled={verifying || !rpHostname || portBlocked}
                >
                  {verifying ? 'Verifying…' : '4. Verify HTTPS & Cert'}
                </Button>
                <Button
                  variant="outlined"
                  color="error"
                  onClick={() => setRemoveOpen(true)}
                  disabled={!rpNodeID}
                >
                  Remove Proxy
                </Button>
              </Stack>

              {/* Pre-Flight Output */}
              {preflight && (
                <Card variant="outlined">
                  <CardContent>
                    <Typography variant="subtitle1" fontWeight={600} sx={{ mb: 1 }}>
                      Pre-Flight Check — {preflight.node_name} ({preflight.node_host})
                    </Typography>
                    <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap sx={{ mb: 1 }}>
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
                      <Chip
                        size="small"
                        color={preflight.ddns_installed ? 'success' : 'default'}
                        label={
                          preflight.existing_ddns_services.length > 0
                            ? `DDNS: ${preflight.existing_ddns_services.join(', ')}`
                            : preflight.ddns_installed
                              ? 'ddns-scripts installed'
                              : 'ddns-scripts not installed'
                        }
                      />
                      {preflight.uhttpd_listening && (
                        <Chip size="small" color="info" label="LuCI (uhttpd) detected on 80/443 — will remain untouched" />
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

              {/* Verify Output */}
              {verifyRes && (
                <Card variant="outlined">
                  <CardContent>
                    <Typography variant="subtitle1" fontWeight={600} sx={{ mb: 1 }}>
                      Verification — {verifyRes.external_url}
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

              {/* Deploy/Remove Output */}
              {deploySteps.length > 0 && (
                <DeployProgressPanel steps={deploySteps} failedStep={deployFailedStep} error={deployError} />
              )}
              {deploySteps.length === 0 && deployOutput && (
                <Card variant="outlined">
                  <CardContent>
                    <Typography variant="subtitle2" gutterBottom>
                      Last Router Command Output
                    </Typography>
                    <Box
                      component="pre"
                      sx={{
                        m: 0,
                        p: 1.5,
                        bgcolor: 'action.hover',
                        borderRadius: 2,
                        fontSize: 12,
                        overflowX: 'auto',
                        maxHeight: 240,
                      }}
                    >
                      {deployOutput}
                    </Box>
                  </CardContent>
                </Card>
              )}
            </Stack>
          )}

          {/* TAB 4: DEVICES & OFFLINE MAC OUI */}
          {tab === 4 && (
            <Stack spacing={2.5}>
              <Grid container spacing={2.5}>
                <Grid size={{ xs: 12, lg: 6 }}>
                  <Card variant="outlined" sx={{ height: '100%' }}>
                    <CardContent>
                      <Stack spacing={2}>
                        <Typography variant="h6">Device Sync &amp; Archiving</Typography>
                        <TextField
                          label="Background Reconciliation Interval (seconds)"
                          type="number"
                          size="small"
                          fullWidth
                          helperText="Default 300s (5 minutes). Keeps OpenWRT router overhead minimal."
                          value={devSettings.sync_interval_sec}
                          onChange={(e) => setDevSettings({ ...devSettings, sync_interval_sec: Number(e.target.value) })}
                        />
                        <TextField
                          label="Auto-Archive Offline Devices After (days)"
                          type="number"
                          size="small"
                          fullWidth
                          helperText="Offline devices older than this move automatically to Archived (hidden by default)."
                          value={devSettings.archive_after_days}
                          onChange={(e) => setDevSettings({ ...devSettings, archive_after_days: Number(e.target.value) })}
                        />
                        <TextField
                          label="Auto-Archive Randomized-MAC Devices After (days)"
                          type="number"
                          size="small"
                          fullWidth
                          helperText="Shorter threshold for transient phones/guests using randomized MACs (default 7 days)."
                          value={devSettings.archive_randomized_days}
                          onChange={(e) => setDevSettings({ ...devSettings, archive_randomized_days: Number(e.target.value) })}
                        />
                        <TextField
                          label="Selected-Device Live Traffic Poll Interval (seconds)"
                          type="number"
                          size="small"
                          fullWidth
                          helperText="Only runs while a device's detail drawer is open (1–10s, default 2s)."
                          value={devSettings.traffic_poll_sec}
                          onChange={(e) => setDevSettings({ ...devSettings, traffic_poll_sec: Number(e.target.value) })}
                        />
                        <Divider />
                        <Box>
                          <Stack direction="row" justifyContent="space-between" alignItems="center" sx={{ mb: 0.75 }}>
                            <Typography variant="subtitle2" fontWeight={700}>
                              Watched Device Suggestion Keywords
                            </Typography>
                            <Button
                              size="small"
                              onClick={() =>
                                setDevSettings({
                                  ...devSettings,
                                  watch_keywords: [...DEFAULT_WATCH_KEYWORDS],
                                })
                              }
                            >
                              Reset Defaults
                            </Button>
                          </Stack>
                          <Typography variant="caption" color="text.secondary" display="block" sx={{ mb: 1 }}>
                            Matched against device name, custom name, hostname, notes, and MAC manufacturer (OUI) to suggest critical devices to watch.
                          </Typography>
                          <Stack direction="row" spacing={1} sx={{ mb: 1.25 }}>
                            <TextField
                              size="small"
                              fullWidth
                              placeholder="Add keyword or vendor (e.g. simplisafe, ubiquiti, qnap)"
                              value={newWatchKeyword}
                              onChange={(e) => setNewWatchKeyword(e.target.value)}
                              onKeyDown={(e) => {
                                if (e.key === 'Enter') {
                                  e.preventDefault();
                                  const parts = newWatchKeyword
                                    .split(',')
                                    .map((s) => s.trim().toLowerCase())
                                    .filter(Boolean);
                                  if (parts.length > 0) {
                                    const cur = devSettings.watch_keywords ?? [];
                                    const next = Array.from(new Set([...cur, ...parts]));
                                    setDevSettings({ ...devSettings, watch_keywords: next });
                                    setNewWatchKeyword('');
                                  }
                                }
                              }}
                            />
                            <Button
                              variant="outlined"
                              onClick={() => {
                                const parts = newWatchKeyword
                                  .split(',')
                                  .map((s) => s.trim().toLowerCase())
                                  .filter(Boolean);
                                if (parts.length > 0) {
                                  const cur = devSettings.watch_keywords ?? [];
                                  const next = Array.from(new Set([...cur, ...parts]));
                                  setDevSettings({ ...devSettings, watch_keywords: next });
                                  setNewWatchKeyword('');
                                }
                              }}
                            >
                              Add
                            </Button>
                          </Stack>
                          <Stack direction="row" spacing={0.75} flexWrap="wrap" useFlexGap>
                            {(devSettings.watch_keywords ?? DEFAULT_WATCH_KEYWORDS).map((kw) => (
                              <Chip
                                key={kw}
                                size="small"
                                variant="outlined"
                                label={kw}
                                onDelete={() =>
                                  setDevSettings({
                                    ...devSettings,
                                    watch_keywords: (devSettings.watch_keywords ?? DEFAULT_WATCH_KEYWORDS).filter(
                                      (k) => k !== kw,
                                    ),
                                  })
                                }
                              />
                            ))}
                          </Stack>
                        </Box>
                        <Box sx={{ display: 'flex', justifyContent: 'flex-end' }}>
                          <Button variant="contained" onClick={handleSaveDevSettings} disabled={savingDevSettings}>
                            {savingDevSettings ? 'Saving…' : 'Save Device Settings'}
                          </Button>
                        </Box>
                      </Stack>
                    </CardContent>
                  </Card>
                </Grid>

                <Grid size={{ xs: 12, lg: 6 }}>
                  <Card variant="outlined" sx={{ height: '100%' }}>
                    <CardContent>
                      <Stack spacing={2}>
                        <Typography variant="h6">Offline MAC Manufacturer (OUI) Database</Typography>
                        <Alert severity="info">
                          All MAC vendor lookups run strictly <strong>offline</strong> (24/28/36-bit MA-L / MA-M / MA-S prefix matching) — no MAC addresses are ever sent to third-party APIs.
                        </Alert>
                        {ouiStatus && (
                          <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
                            <Chip
                              size="small"
                              color={ouiStatus.source === 'custom' ? 'success' : 'default'}
                              label={`Source: ${ouiStatus.source === 'custom' ? 'Custom (/data/oui)' : 'Bundled Baseline'}`}
                            />
                            <Chip size="small" variant="outlined" label={`${ouiStatus.entry_count.toLocaleString()} vendor blocks`} />
                            <Chip size="small" variant="outlined" label={`Updated ${new Date(ouiStatus.updated_at).toLocaleDateString()}`} />
                          </Stack>
                        )}
                        <Stack direction="row" spacing={1.5} flexWrap="wrap" useFlexGap>
                          <Button
                            variant="contained"
                            startIcon={<CloudDownloadOutlinedIcon />}
                            onClick={handleDownloadOUI}
                            disabled={updatingOUI}
                          >
                            {updatingOUI ? 'Updating…' : 'Download Latest Wireshark manuf DB'}
                          </Button>
                          <Button
                            variant="outlined"
                            component="label"
                            startIcon={<UploadFileOutlinedIcon />}
                            disabled={updatingOUI}
                          >
                            Upload IEEE CSV / manuf File
                            <input
                              type="file"
                              hidden
                              onChange={(e) => {
                                const f = e.target.files?.[0];
                                if (f) void handleUploadOUI(f);
                                e.target.value = '';
                              }}
                            />
                          </Button>
                        </Stack>
                        <Typography variant="caption" color="text.secondary">
                          Updating hot-reloads the in-memory lookup table immediately without restarting wrtpulse and automatically backfills previously unknown vendors.
                        </Typography>
                        <Divider />
                        <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1.5} alignItems={{ xs: 'flex-start', sm: 'center' }} justifyContent="space-between">
                          <FormControlLabel
                            control={
                              <Switch
                                checked={Boolean(devSettings.auto_update_oui)}
                                onChange={async (_, checked) => {
                                  const next = { ...devSettings, auto_update_oui: checked, oui_update_days: devSettings.oui_update_days || 30 };
                                  setDevSettings(next);
                                  try {
                                    const saved = await api.updateDeviceSettings(next);
                                    setDevSettings(saved);
                                    setToast(checked ? 'Enabled automatic MAC OUI database updates' : 'Disabled automatic MAC OUI database updates');
                                  } catch (err) {
                                    setError(err instanceof ApiError ? err.message : 'Failed to update OUI auto-update setting');
                                  }
                                }}
                              />
                            }
                            label="Auto-update MAC OUI DB"
                          />
                          {devSettings.auto_update_oui && (
                            <FormControl size="small" sx={{ minWidth: 160 }}>
                              <InputLabel>Refresh Every</InputLabel>
                              <Select
                                label="Refresh Every"
                                value={devSettings.oui_update_days || 30}
                                onChange={async (e) => {
                                  const next = { ...devSettings, oui_update_days: Number(e.target.value) };
                                  setDevSettings(next);
                                  try {
                                    const saved = await api.updateDeviceSettings(next);
                                    setDevSettings(saved);
                                    setToast(`MAC OUI auto-update interval set to every ${saved.oui_update_days} days`);
                                  } catch (err) {
                                    setError(err instanceof ApiError ? err.message : 'Failed to update OUI interval');
                                  }
                                }}
                              >
                                <MenuItem value={7}>Weekly (7 days)</MenuItem>
                                <MenuItem value={14}>Every 14 days</MenuItem>
                                <MenuItem value={30}>Monthly (30 days)</MenuItem>
                              </Select>
                            </FormControl>
                          )}
                        </Stack>
                      </Stack>
                    </CardContent>
                  </Card>
                </Grid>
              </Grid>
            </Stack>
          )}

          {/* TAB 5: METRICS & OFFLINE GEOIP */}
          {tab === 5 && (
            <Stack spacing={2.5}>
              <Grid container spacing={2.5}>
                <Grid size={{ xs: 12, lg: 6 }}>
                  <Card variant="outlined" sx={{ height: '100%' }}>
                    <CardContent>
                      <Stack spacing={2}>
                        <Typography variant="h6">Metrics Polling, Latency Targets &amp; Map Origin</Typography>
                        <Grid container spacing={1.5}>
                          <Grid size={{ xs: 6 }}>
                            <TextField
                              label="Background Poll Interval (sec)"
                              type="number"
                              size="small"
                              fullWidth
                              helperText="Default 10s (5–300s)"
                              value={metricsCfg.poll_interval_sec}
                              onChange={(e) => setMetricsCfg({ ...metricsCfg, poll_interval_sec: Number(e.target.value) })}
                            />
                          </Grid>
                          <Grid size={{ xs: 6 }}>
                            <TextField
                              label="External Fade Window (sec)"
                              type="number"
                              size="small"
                              fullWidth
                              helperText="Default 120s (30–600s)"
                              value={metricsCfg.external_fade_sec}
                              onChange={(e) => setMetricsCfg({ ...metricsCfg, external_fade_sec: Number(e.target.value) })}
                            />
                          </Grid>
                        </Grid>

                        <Divider />
                        <Typography variant="subtitle2">WAN Latency Probe Targets</Typography>
                        <Stack spacing={1}>
                          {metricsCfg.latency_targets.map((t, idx) => (
                            <Stack key={`${t.target}-${idx}`} direction="row" spacing={1} alignItems="center">
                              <Switch
                                size="small"
                                checked={t.enabled}
                                onChange={(e) => {
                                  const next = [...metricsCfg.latency_targets];
                                  next[idx] = { ...t, enabled: e.target.checked };
                                  setMetricsCfg({ ...metricsCfg, latency_targets: next });
                                }}
                              />
                              <Typography variant="body2" fontFamily="monospace" sx={{ minWidth: 96 }}>
                                {t.target}
                              </Typography>
                              <Typography variant="body2" color="text.secondary" sx={{ flexGrow: 1 }}>
                                {t.label}
                              </Typography>
                              <IconButton
                                size="small"
                                color="error"
                                onClick={() =>
                                  setMetricsCfg({
                                    ...metricsCfg,
                                    latency_targets: metricsCfg.latency_targets.filter((_, i) => i !== idx),
                                  })
                                }
                              >
                                <DeleteOutlineIcon fontSize="small" />
                              </IconButton>
                            </Stack>
                          ))}
                          <Stack direction="row" spacing={1}>
                            <TextField
                              size="small"
                              label="Target IP / Host"
                              placeholder="9.9.9.9"
                              value={newTargetHost}
                              onChange={(e) => setNewTargetHost(e.target.value)}
                            />
                            <TextField
                              size="small"
                              label="Label"
                              placeholder="Quad9 DNS"
                              value={newTargetLabel}
                              onChange={(e) => setNewTargetLabel(e.target.value)}
                            />
                            <Button
                              size="small"
                              variant="outlined"
                              onClick={() => {
                                if (!newTargetHost.trim()) return;
                                setMetricsCfg({
                                  ...metricsCfg,
                                  latency_targets: [
                                    ...metricsCfg.latency_targets,
                                    { target: newTargetHost.trim(), label: newTargetLabel.trim() || newTargetHost.trim(), enabled: true },
                                  ],
                                });
                                setNewTargetHost('');
                                setNewTargetLabel('');
                              }}
                            >
                              Add
                            </Button>
                          </Stack>
                        </Stack>

                        <Divider />
                        <Typography variant="subtitle2">Optional Home Map Origin (Never Auto-Transmitted)</Typography>
                        <Grid container spacing={1.5}>
                          <Grid size={{ xs: 4 }}>
                            <TextField
                              label="Latitude"
                              type="number"
                              size="small"
                              fullWidth
                              value={metricsCfg.home_lat}
                              onChange={(e) => setMetricsCfg({ ...metricsCfg, home_lat: Number(e.target.value) })}
                            />
                          </Grid>
                          <Grid size={{ xs: 4 }}>
                            <TextField
                              label="Longitude"
                              type="number"
                              size="small"
                              fullWidth
                              value={metricsCfg.home_lon}
                              onChange={(e) => setMetricsCfg({ ...metricsCfg, home_lon: Number(e.target.value) })}
                            />
                          </Grid>
                          <Grid size={{ xs: 4 }}>
                            <TextField
                              label="City Label"
                              size="small"
                              fullWidth
                              value={metricsCfg.home_label ?? ''}
                              onChange={(e) => setMetricsCfg({ ...metricsCfg, home_label: e.target.value })}
                            />
                          </Grid>
                        </Grid>

                        <Box sx={{ display: 'flex', justifyContent: 'flex-end' }}>
                          <Button variant="contained" onClick={handleSaveMetricsCfg} disabled={savingMetrics}>
                            {savingMetrics ? 'Saving…' : 'Save Metrics Settings'}
                          </Button>
                        </Box>
                      </Stack>
                    </CardContent>
                  </Card>
                </Grid>

                <Grid size={{ xs: 12, lg: 6 }}>
                  <Card variant="outlined" sx={{ height: '100%' }}>
                    <CardContent>
                      <Stack spacing={2}>
                        <Typography variant="h6">Offline GeoIP (.mmdb) Database</Typography>
                        <Alert severity="info">
                          All GeoIP &amp; ASN lookups run strictly <strong>offline</strong> against local <code>.mmdb</code> files in <code>/data/geoip/</code> (compatible with DB-IP Lite and MaxMind GeoLite2).
                        </Alert>
                        {geoStatus && (
                          <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
                            <Chip
                              size="small"
                              color={geoStatus.city_loaded ? 'success' : 'warning'}
                              label={geoStatus.city_loaded ? `City DB: ${geoStatus.city_type}` : 'City .mmdb not installed'}
                            />
                            <Chip
                              size="small"
                              color={geoStatus.asn_loaded ? 'success' : 'default'}
                              variant="outlined"
                              label={geoStatus.asn_loaded ? `ASN DB: ${geoStatus.asn_type}` : 'ASN .mmdb optional'}
                            />
                          </Stack>
                        )}
                        <Stack direction="row" spacing={1.5} flexWrap="wrap" useFlexGap>
                          <Button
                            variant="contained"
                            startIcon={<CloudDownloadOutlinedIcon />}
                            onClick={handleDownloadGeoIP}
                            disabled={updatingGeo}
                          >
                            {updatingGeo ? 'Downloading…' : 'Download Free DB-IP Lite (.mmdb)'}
                          </Button>
                          <Button
                            variant="outlined"
                            component="label"
                            startIcon={<UploadFileOutlinedIcon />}
                            disabled={updatingGeo}
                          >
                            Upload .mmdb / .mmdb.gz
                            <input
                              type="file"
                              hidden
                              accept=".mmdb,.gz"
                              onChange={(e) => {
                                const f = e.target.files?.[0];
                                if (f) void handleUploadGeoIP(f);
                                e.target.value = '';
                              }}
                            />
                          </Button>
                        </Stack>
                        <Typography variant="caption" color="text.secondary">
                          Hot-reloads immediately into memory without restarting wrtpulse. Retention tiers are automatic: raw 30s (24h) → 5m rollups (7d) → 1h rollups (30d).
                        </Typography>
                        <Divider />
                        <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1.5} alignItems={{ xs: 'flex-start', sm: 'center' }} justifyContent="space-between">
                          <FormControlLabel
                            control={
                              <Switch
                                checked={Boolean(metricsCfg.auto_update_geoip)}
                                onChange={async (_, checked) => {
                                  const next = { ...metricsCfg, auto_update_geoip: checked, geoip_update_days: metricsCfg.geoip_update_days || 30 };
                                  setMetricsCfg(next);
                                  try {
                                    const saved = await api.updateMetricsSettings(next);
                                    setMetricsCfg(saved);
                                    setToast(checked ? 'Enabled automatic GeoIP & ASN database updates' : 'Disabled automatic GeoIP & ASN database updates');
                                  } catch (err) {
                                    setError(err instanceof ApiError ? err.message : 'Failed to update GeoIP auto-update setting');
                                  }
                                }}
                              />
                            }
                            label="Auto-update GeoIP & ASN DB"
                          />
                          {metricsCfg.auto_update_geoip && (
                            <FormControl size="small" sx={{ minWidth: 160 }}>
                              <InputLabel>Refresh Every</InputLabel>
                              <Select
                                label="Refresh Every"
                                value={metricsCfg.geoip_update_days || 30}
                                onChange={async (e) => {
                                  const next = { ...metricsCfg, geoip_update_days: Number(e.target.value) };
                                  setMetricsCfg(next);
                                  try {
                                    const saved = await api.updateMetricsSettings(next);
                                    setMetricsCfg(saved);
                                    setToast(`GeoIP auto-update interval set to every ${saved.geoip_update_days} days`);
                                  } catch (err) {
                                    setError(err instanceof ApiError ? err.message : 'Failed to update GeoIP interval');
                                  }
                                }}
                              >
                                <MenuItem value={7}>Weekly (7 days)</MenuItem>
                                <MenuItem value={14}>Every 14 days</MenuItem>
                                <MenuItem value={30}>Monthly (30 days)</MenuItem>
                              </Select>
                            </FormControl>
                          )}
                        </Stack>
                      </Stack>
                    </CardContent>
                  </Card>
                </Grid>
              </Grid>
            </Stack>
          )}
          {tab === 6 && <SyslogSettingsTab />}
          {tab === 7 && (
            <BackupRestoreTab
              onToast={setToast}
              onRestored={async () => {
                await loadAll();
                await refreshAuth();
              }}
            />
          )}
        </>
      )}

      {/* Preview & Manual Export Dialog */}
      <Dialog open={previewOpen} onClose={() => setPreviewOpen(false)} maxWidth="md" fullWidth>
        <DialogTitle>Reverse Proxy Config Preview & Manual Export</DialogTitle>
        <DialogContent dividers>
          {preview && (
            <Stack spacing={2}>
              {preview.warnings?.map((w, i) => (
                <Alert key={i} severity="warning">
                  {w}
                </Alert>
              ))}
              <Box>
                <Stack direction="row" justifyContent="space-between" alignItems="center">
                  <Typography variant="subtitle2">/etc/nginx/conf.d/wrtpulse.conf</Typography>
                  <Button size="small" startIcon={<ContentCopyOutlinedIcon />} onClick={() => copyText(preview.nginx_config, 'Nginx config')}>
                    Copy
                  </Button>
                </Stack>
                <Box component="pre" sx={{ p: 1.5, bgcolor: 'action.hover', borderRadius: 2, fontSize: 12, overflowX: 'auto' }}>
                  {preview.nginx_config}
                </Box>
              </Box>
              <Divider />
              <Box>
                <Stack direction="row" justifyContent="space-between" alignItems="center">
                  <Typography variant="subtitle2">Full Install Script (POSIX sh)</Typography>
                  <Button size="small" startIcon={<ContentCopyOutlinedIcon />} onClick={() => copyText(preview.install_script, 'Install script')}>
                    Copy Script
                  </Button>
                </Stack>
                <Box component="pre" sx={{ p: 1.5, bgcolor: 'action.hover', borderRadius: 2, fontSize: 12, overflowX: 'auto', maxHeight: 260 }}>
                  {preview.install_script}
                </Box>
              </Box>
              <Divider />
              <Box>
                <Stack direction="row" justifyContent="space-between" alignItems="center">
                  <Typography variant="subtitle2">Rollback / Uninstall Script</Typography>
                  <Button size="small" startIcon={<ContentCopyOutlinedIcon />} onClick={() => copyText(preview.uninstall_script, 'Uninstall script')}>
                    Copy
                  </Button>
                </Stack>
                <Box component="pre" sx={{ p: 1.5, bgcolor: 'action.hover', borderRadius: 2, fontSize: 12, overflowX: 'auto' }}>
                  {preview.uninstall_script}
                </Box>
              </Box>
            </Stack>
          )}
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setPreviewOpen(false)}>Close</Button>
        </DialogActions>
      </Dialog>

      {/* Explicit Confirm Deploy Dialog */}
      <Dialog open={deployOpen} onClose={() => !deploying && setDeployOpen(false)} maxWidth="md" fullWidth>
        <DialogTitle>Confirm OpenWRT Reverse Proxy Deployment</DialogTitle>
        <DialogContent>
          <Stack spacing={1.5} sx={{ mt: 0.5 }}>
            <Alert severity="warning">
              This will connect via SSH to your selected OpenWRT gateway router, install required packages (<code>nginx-ssl</code>{rpTLSMode === 'acme_dns' ? ', acme, acme-acmesh-dnsapi' : ''}{rpDDNSEnabled ? ', ddns-scripts' : ''}), write <code>/etc/nginx/conf.d/wrtpulse.conf</code>, open WAN TCP port <strong>{rpPort}</strong>, and reload Nginx and Firewall.
            </Alert>
            <Typography variant="body2">
              OpenWRT LuCI (<code>uhttpd</code> on ports 80/443) will <strong>not</strong> be modified. The gateway&apos;s LAN IP will also be added to wrtpulse&apos;s Trusted Proxies automatically.
            </Typography>
            <DeployProgressPanel steps={deploySteps} failedStep={deployFailedStep} error={deployError} />
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setDeployOpen(false)} disabled={deploying}>
            {deploySteps.length > 0 ? 'Close' : 'Cancel'}
          </Button>
          <Button variant="contained" color="secondary" onClick={handleDeploy} disabled={deploying}>
            {deploying ? 'Deploying…' : 'Confirm & Deploy'}
          </Button>
        </DialogActions>
      </Dialog>

      {/* Explicit Confirm Remove Dialog */}
      <Dialog open={removeOpen} onClose={() => !removing && setRemoveOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>Remove OpenWRT Reverse Proxy</DialogTitle>
        <DialogContent>
          <Stack spacing={1.5} sx={{ mt: 0.5 }}>
            <Typography variant="body2">
              This will remove <code>/etc/nginx/conf.d/wrtpulse.conf</code>, delete WAN firewall rule <code>wrtpulse_proxy_wan</code>, remove UCI <code>acme.wrtpulse</code>, and reload Firewall and Nginx.
            </Typography>
            <FormControlLabel
              control={<Checkbox checked={removeDDNS} onChange={(e) => setRemoveDDNS(e.target.checked)} />}
              label={`Also remove DDNS UCI section (${rpDDNSServiceName || 'wrtpulse_ddns'})`}
            />
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setRemoveOpen(false)} disabled={removing}>
            Cancel
          </Button>
          <Button variant="contained" color="error" onClick={handleRemove} disabled={removing}>
            {removing ? 'Removing…' : 'Confirm & Remove'}
          </Button>
        </DialogActions>
      </Dialog>

      {authSettings && (
        <AuthProviderWizard
          open={wizardOpen}
          onClose={() => setWizardOpen(false)}
          currentSettings={authSettings}
          oidcRedirectURI={oidcRedirectURI}
          githubRedirectURI={githubRedirectURI}
          onComplete={async (msg) => {
            await loadAll();
            await refreshAuth();
            setToast(msg);
          }}
        />
      )}

      <ReverseProxyWizard
        open={rpWizardOpen}
        onClose={() => setRpWizardOpen(false)}
        nodes={nodes}
        currentConfig={rpConfig}
        onComplete={async (msg) => {
          await loadAll();
          await refreshAuth();
          setToast(msg);
        }}
      />

      <Snackbar open={!!toast} autoHideDuration={3500} onClose={() => setToast(null)} message={toast} />
    </Stack>
  );
}
