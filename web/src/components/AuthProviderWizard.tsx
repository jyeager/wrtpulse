import { useState } from 'react';
import {
  Alert,
  Box,
  Button,
  Card,
  CardActionArea,
  CardContent,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  Grid2 as Grid,
  IconButton,
  InputAdornment,
  Stack,
  Step,
  StepLabel,
  Stepper,
  TextField,
  Tooltip,
  Typography,
} from '@mui/material';
import ContentCopyOutlinedIcon from '@mui/icons-material/ContentCopyOutlined';
import VisibilityOutlinedIcon from '@mui/icons-material/VisibilityOutlined';
import VisibilityOffOutlinedIcon from '@mui/icons-material/VisibilityOffOutlined';
import AutoFixHighOutlinedIcon from '@mui/icons-material/AutoFixHighOutlined';
import CheckCircleOutlineIcon from '@mui/icons-material/CheckCircleOutline';

import { api, ApiError, AuthSettings } from '../api/client';

type PresetID = 'google' | 'github' | 'selfhosted_oidc' | 'microsoft';

interface PresetInfo {
  id: PresetID;
  title: string;
  subtitle: string;
  protocol: 'oidc' | 'github';
  defaultIssuer: string;
  defaultScopes: string;
  defaultGroupsClaim: string;
  consoleSteps: string[];
  adminMatchType: 'email' | 'username';
  adminPlaceholder: string;
}

const PRESETS: PresetInfo[] = [
  {
    id: 'google',
    title: 'Google',
    subtitle: 'Sign in with your Google account via OpenID Connect',
    protocol: 'oidc',
    defaultIssuer: 'https://accounts.google.com',
    defaultScopes: 'openid email profile',
    defaultGroupsClaim: 'groups',
    consoleSteps: [
      'Open Google Cloud Console → APIs & Services → Credentials.',
      'Click Create Credentials → OAuth client ID and select "Web application".',
      'Under "Authorized redirect URIs", paste the Redirect URI shown below.',
      'Click Create, then copy the Client ID and Client Secret into Step 2.',
    ],
    adminMatchType: 'email',
    adminPlaceholder: 'you@gmail.com',
  },
  {
    id: 'github',
    title: 'GitHub',
    subtitle: 'Sign in with your GitHub account via OAuth App',
    protocol: 'github',
    defaultIssuer: '',
    defaultScopes: '',
    defaultGroupsClaim: '',
    consoleSteps: [
      'Open GitHub → Settings → Developer settings → OAuth Apps → New OAuth App.',
      'Set Homepage URL to your wrtpulse URL (shown below).',
      'Set Authorization callback URL to the Callback URL shown below.',
      'Register the app, generate a new Client Secret, and paste both into Step 2.',
    ],
    adminMatchType: 'username',
    adminPlaceholder: 'your-github-username',
  },
  {
    id: 'selfhosted_oidc',
    title: 'Authentik / Authelia / Pocket ID',
    subtitle: 'Self-hosted OpenID Connect provider with PKCE & optional groups',
    protocol: 'oidc',
    defaultIssuer: '',
    defaultScopes: 'openid email profile groups',
    defaultGroupsClaim: 'groups',
    consoleSteps: [
      'Create a new OAuth2 / OIDC Application or Client in your identity provider.',
      'Set the Redirect URI to the value shown below (enable Authorization Code + PKCE S256).',
      'Copy the Issuer URL (the base URL before /.well-known/openid-configuration), Client ID, and Client Secret.',
    ],
    adminMatchType: 'email',
    adminPlaceholder: 'admin@example.com',
  },
  {
    id: 'microsoft',
    title: 'Microsoft Entra ID',
    subtitle: 'Personal or organizational Microsoft account via OIDC v2.0',
    protocol: 'oidc',
    defaultIssuer: 'https://login.microsoftonline.com/common/v2.0',
    defaultScopes: 'openid email profile',
    defaultGroupsClaim: 'groups',
    consoleSteps: [
      'Open Microsoft Entra admin center → App registrations → New registration.',
      'Add a Web Redirect URI using the value shown below.',
      'Go to Certificates & secrets → New client secret to create a secret.',
      'Copy Application (client) ID, Client Secret, and replace "common" with your Tenant ID if single-tenant.',
    ],
    adminMatchType: 'email',
    adminPlaceholder: 'you@outlook.com',
  },
];

interface AuthProviderWizardProps {
  open: boolean;
  onClose: () => void;
  currentSettings: AuthSettings;
  oidcRedirectURI: string;
  githubRedirectURI: string;
  onComplete: (message: string) => Promise<void>;
}

const STEPS = ['Choose Provider', 'Configure App & Credentials', 'Add Your Admin Account'];

export function AuthProviderWizard({
  open,
  onClose,
  currentSettings,
  oidcRedirectURI,
  githubRedirectURI,
  onComplete,
}: AuthProviderWizardProps) {
  const [step, setStep] = useState(0);
  const [presetID, setPresetID] = useState<PresetID>('google');
  const [issuerURL, setIssuerURL] = useState('https://accounts.google.com');
  const [clientID, setClientID] = useState('');
  const [clientSecret, setClientSecret] = useState('');
  const [showSecret, setShowSecret] = useState(false);
  const [adminIdentity, setAdminIdentity] = useState('');
  const [copiedLabel, setCopiedLabel] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const preset = PRESETS.find((p) => p.id === presetID) ?? PRESETS[0];
  const redirectURI = preset.protocol === 'github' ? githubRedirectURI : oidcRedirectURI;
  const homepageURL = redirectURI.replace(/\/auth\/callback\/.*$/, '') || window.location.origin;

  const handleSelectPreset = (p: PresetInfo) => {
    setPresetID(p.id);
    setIssuerURL(p.defaultIssuer);
    setClientID(p.protocol === 'github' ? currentSettings.github_client_id ?? '' : currentSettings.oidc_client_id ?? '');
    setClientSecret('');
    setError(null);
  };

  const handleCopy = async (text: string, label: string) => {
    try {
      await navigator.clipboard.writeText(text);
      setCopiedLabel(label);
      setTimeout(() => setCopiedLabel(null), 2000);
    } catch {
      setError('Copy failed — please select and copy the URL manually.');
    }
  };

  const canAdvanceStep1 = () => {
    if (!clientID.trim()) return false;
    if (preset.protocol === 'oidc' && !issuerURL.trim()) return false;
    if (preset.protocol === 'github' && !clientSecret.trim() && !currentSettings.github_has_secret) return false;
    return true;
  };

  const handleFinish = async () => {
    setSubmitting(true);
    setError(null);
    try {
      const baseUpdate = {
        trusted_proxies: currentSettings.trusted_proxies ?? [],
        internal_cidrs: currentSettings.internal_cidrs ?? [],
        untrusted_vlan_ids: currentSettings.untrusted_vlan_ids ?? [],
        external_url: currentSettings.external_url ?? '',
        session_idle_sec: currentSettings.session_idle_sec || 604800,
        session_max_sec: currentSettings.session_max_sec || 2592000,
        oidc_enabled: currentSettings.oidc_enabled,
        oidc_issuer_url: currentSettings.oidc_issuer_url ?? '',
        oidc_client_id: currentSettings.oidc_client_id ?? '',
        oidc_scopes: currentSettings.oidc_scopes || 'openid email profile',
        oidc_groups_claim: currentSettings.oidc_groups_claim || 'groups',
        github_enabled: currentSettings.github_enabled,
        github_client_id: currentSettings.github_client_id ?? '',
        breakglass_enabled: currentSettings.breakglass_enabled,
        breakglass_username: currentSettings.breakglass_username || 'admin',
      };

      if (preset.protocol === 'github') {
        await api.updateAuthSettings({
          ...baseUpdate,
          github_enabled: true,
          github_client_id: clientID.trim(),
          ...(clientSecret.trim() ? { github_client_secret: clientSecret.trim() } : {}),
        });
      } else {
        await api.updateAuthSettings({
          ...baseUpdate,
          oidc_enabled: true,
          oidc_issuer_url: issuerURL.trim(),
          oidc_client_id: clientID.trim(),
          ...(clientSecret.trim() ? { oidc_client_secret: clientSecret.trim() } : {}),
          oidc_scopes: preset.defaultScopes,
          oidc_groups_claim: preset.defaultGroupsClaim,
        });
      }

      if (adminIdentity.trim()) {
        try {
          const val = adminIdentity.trim();
          const matchType = preset.protocol === 'github' && !val.includes('@') ? 'username' : 'email';
          await api.createAllowlistEntry({
            provider: preset.protocol,
            match_type: matchType,
            match_value: val,
            role: 'admin',
            notes: `Added via ${preset.title} setup wizard`,
          });
        } catch (allowErr) {
          // Ignore duplicate allowlist entry errors if the user already added themselves.
          if (!(allowErr instanceof ApiError) || !allowErr.message.toLowerCase().includes('unique')) {
            throw allowErr;
          }
        }
      }

      await onComplete(`${preset.title} sign-in enabled and ready to use`);
      setStep(0);
      setClientSecret('');
      setAdminIdentity('');
      onClose();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to save provider configuration');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Dialog open={open} onClose={() => !submitting && onClose()} maxWidth="md" fullWidth>
      <DialogTitle sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
        <AutoFixHighOutlinedIcon color="primary" />
        Auth Provider Setup Wizard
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

          {/* STEP 0: CHOOSE PROVIDER */}
          {step === 0 && (
            <Grid container spacing={2}>
              {PRESETS.map((p) => {
                const selected = p.id === presetID;
                return (
                  <Grid key={p.id} size={{ xs: 12, sm: 6 }}>
                    <Card
                      variant="outlined"
                      sx={{
                        height: '100%',
                        borderColor: selected ? 'primary.main' : 'divider',
                        borderWidth: selected ? 2 : 1,
                        bgcolor: selected ? 'action.selected' : 'background.paper',
                      }}
                    >
                      <CardActionArea onClick={() => handleSelectPreset(p)} sx={{ height: '100%' }}>
                        <CardContent>
                          <Stack direction="row" justifyContent="space-between" alignItems="center" sx={{ mb: 0.5 }}>
                            <Typography variant="subtitle1" fontWeight={600}>
                              {p.title}
                            </Typography>
                            {selected && <CheckCircleOutlineIcon color="primary" fontSize="small" />}
                          </Stack>
                          <Typography variant="body2" color="text.secondary">
                            {p.subtitle}
                          </Typography>
                        </CardContent>
                      </CardActionArea>
                    </Card>
                  </Grid>
                );
              })}
            </Grid>
          )}

          {/* STEP 1: PROVIDER INSTRUCTIONS + CREDENTIALS */}
          {step === 1 && (
            <Stack spacing={2}>
              <Alert severity="info">
                <Typography variant="subtitle2" gutterBottom>
                  How to create your {preset.title} app:
                </Typography>
                <Box component="ol" sx={{ m: 0, pl: 2.25 }}>
                  {preset.consoleSteps.map((s, idx) => (
                    <li key={idx}>
                      <Typography variant="body2">{s}</Typography>
                    </li>
                  ))}
                </Box>
              </Alert>

              {preset.protocol === 'github' && (
                <Box sx={{ bgcolor: 'action.hover', p: 1.25, borderRadius: 2, display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 1 }}>
                  <Box sx={{ overflow: 'hidden' }}>
                    <Typography variant="caption" color="text.secondary" display="block">
                      Homepage URL
                    </Typography>
                    <Typography variant="body2" fontFamily="monospace" noWrap>
                      {homepageURL}
                    </Typography>
                  </Box>
                  <Tooltip title={copiedLabel === 'homepage' ? 'Copied!' : 'Copy Homepage URL'}>
                    <IconButton size="small" onClick={() => handleCopy(homepageURL, 'homepage')}>
                      <ContentCopyOutlinedIcon fontSize="small" />
                    </IconButton>
                  </Tooltip>
                </Box>
              )}

              <Box sx={{ bgcolor: 'action.hover', p: 1.25, borderRadius: 2, display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 1 }}>
                <Box sx={{ overflow: 'hidden' }}>
                  <Typography variant="caption" color="text.secondary" display="block">
                    {preset.protocol === 'github' ? 'Authorization Callback URL' : 'Authorized Redirect URI'}
                  </Typography>
                  <Typography variant="body2" fontFamily="monospace" noWrap>
                    {redirectURI}
                  </Typography>
                </Box>
                <Tooltip title={copiedLabel === 'redirect' ? 'Copied!' : 'Copy Redirect URI'}>
                  <IconButton size="small" onClick={() => handleCopy(redirectURI, 'redirect')}>
                    <ContentCopyOutlinedIcon fontSize="small" />
                  </IconButton>
                </Tooltip>
              </Box>

              {preset.protocol === 'oidc' && (
                <TextField
                  label="Issuer URL"
                  size="small"
                  fullWidth
                  required
                  placeholder="https://accounts.google.com"
                  value={issuerURL}
                  onChange={(e) => setIssuerURL(e.target.value)}
                />
              )}

              <TextField
                label={`${preset.title} Client ID`}
                size="small"
                fullWidth
                required
                value={clientID}
                onChange={(e) => setClientID(e.target.value)}
              />

              <TextField
                label={
                  (preset.protocol === 'github' && currentSettings.github_has_secret) ||
                  (preset.protocol === 'oidc' && currentSettings.oidc_has_secret)
                    ? `${preset.title} Client Secret (saved — leave blank to keep existing)`
                    : `${preset.title} Client Secret`
                }
                type={showSecret ? 'text' : 'password'}
                size="small"
                fullWidth
                required={preset.protocol === 'github' && !currentSettings.github_has_secret}
                value={clientSecret}
                onChange={(e) => setClientSecret(e.target.value)}
                slotProps={{
                  input: {
                    endAdornment: (
                      <InputAdornment position="end">
                        <IconButton
                          aria-label={showSecret ? 'Hide secret' : 'Show secret'}
                          onClick={() => setShowSecret((v) => !v)}
                          edge="end"
                          size="small"
                        >
                          {showSecret ? <VisibilityOffOutlinedIcon fontSize="small" /> : <VisibilityOutlinedIcon fontSize="small" />}
                        </IconButton>
                      </InputAdornment>
                    ),
                  },
                }}
              />
            </Stack>
          )}

          {/* STEP 2: FIRST ADMIN ALLOWLIST ENTRY */}
          {step === 2 && (
            <Stack spacing={2}>
              <Alert severity="info">
                wrtpulse is <strong>fail-closed</strong>: only accounts on the allowlist can sign in. Enter your own {preset.title}{' '}
                {preset.protocol === 'github' ? 'username or verified email' : 'email address'} below to grant yourself <strong>Admin</strong> access automatically.
              </Alert>
              <TextField
                label={preset.protocol === 'github' ? 'Your GitHub Username or Email' : `Your ${preset.title} Email Address`}
                size="small"
                fullWidth
                placeholder={preset.adminPlaceholder}
                helperText="Leave blank if you already added yourself in the Allowlist tab."
                value={adminIdentity}
                onChange={(e) => setAdminIdentity(e.target.value)}
              />
              <Typography variant="caption" color="text.secondary">
                Tip: If you plan to access wrtpulse remotely over HTTPS, also set your External HTTPS URL under Settings → Network Zones so the OAuth callback URL matches your public domain.
              </Typography>
            </Stack>
          )}
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose} disabled={submitting}>
          Cancel
        </Button>
        {step > 0 && (
          <Button onClick={() => setStep((s) => s - 1)} disabled={submitting}>
            Back
          </Button>
        )}
        {step < STEPS.length - 1 ? (
          <Button
            variant="contained"
            onClick={() => setStep((s) => s + 1)}
            disabled={step === 1 && !canAdvanceStep1()}
          >
            Next
          </Button>
        ) : (
          <Button variant="contained" onClick={handleFinish} disabled={submitting}>
            {submitting ? 'Saving…' : `Finish & Enable ${preset.title}`}
          </Button>
        )}
      </DialogActions>
    </Dialog>
  );
}
