import React, { useState } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import {
  Alert,
  Box,
  Button,
  Card,
  CardContent,
  Chip,
  Divider,
  IconButton,
  InputAdornment,
  Stack,
  TextField,
  Typography,
} from '@mui/material';
import LockOutlinedIcon from '@mui/icons-material/LockOutlined';
import RouterOutlinedIcon from '@mui/icons-material/RouterOutlined';
import LoginOutlinedIcon from '@mui/icons-material/LoginOutlined';
import KeyOutlinedIcon from '@mui/icons-material/KeyOutlined';
import ArrowBackOutlinedIcon from '@mui/icons-material/ArrowBackOutlined';
import VisibilityOutlinedIcon from '@mui/icons-material/VisibilityOutlined';
import VisibilityOffOutlinedIcon from '@mui/icons-material/VisibilityOffOutlined';

import { api, ApiError } from '../api/client';
import { useAuth } from '../context/AuthContext';

export function LoginPage() {
  const { auth, refreshAuth } = useAuth();
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  const urlError = searchParams.get('error');
  const rawNext = searchParams.get('next') || '';
  const nextPath =
    rawNext.startsWith('/') && !rawNext.startsWith('//') && rawNext !== '/login'
      ? rawNext
      : '/';

  const [username, setUsername] = useState('admin');
  const [password, setPassword] = useState('');
  const [showPassword, setShowPassword] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [formError, setFormError] = useState<string | null>(null);

  const oidcEnabled = auth?.providers?.oidc_enabled ?? false;
  const githubEnabled = auth?.providers?.github_enabled ?? false;
  const breakglassEnabled = auth?.zone === 'internal' && (auth?.providers?.breakglass_enabled ?? false);

  const errorBanner = (() => {
    if (formError) return formError;
    if (!urlError) return null;
    if (urlError === 'access_denied') {
      return 'Access Denied — your account is not on the wrtpulse allowlist. Ask an administrator to add your email or username in Settings → Allowlist.';
    }
    return urlError;
  })();

  const handleBreakGlass = async (e: React.FormEvent) => {
    e.preventDefault();
    setFormError(null);
    setSubmitting(true);
    try {
      await api.breakGlassLogin(username, password);
      await refreshAuth();
      navigate(nextPath, { replace: true });
    } catch (err) {
      setFormError(err instanceof ApiError ? err.message : 'Sign-in failed');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Box
      sx={{
        minHeight: '100vh',
        bgcolor: 'background.default',
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'center',
        p: 2,
      }}
    >
      <Card sx={{ width: '100%', maxWidth: 440, borderRadius: 4 }} elevation={2}>
        <CardContent sx={{ p: { xs: 3, sm: 4 } }}>
          <Stack spacing={2.5}>
            <Stack direction="row" alignItems="center" justifyContent="space-between">
              <Stack direction="row" alignItems="center" spacing={1.25}>
                <RouterOutlinedIcon color="primary" sx={{ fontSize: 30 }} />
                <Typography variant="h5" fontWeight={700}>
                  wrtpulse
                </Typography>
              </Stack>
              {auth && (
                <Chip
                  size="small"
                  icon={<LockOutlinedIcon />}
                  label={auth.zone === 'internal' ? 'Internal LAN' : 'External'}
                  color={auth.zone === 'internal' ? 'primary' : 'default'}
                  variant="outlined"
                />
              )}
            </Stack>

            <Typography variant="body2" color="text.secondary">
              {auth?.zone === 'external'
                ? 'Sign in with an allowlisted OAuth / OIDC account to access your OpenWRT network dashboard.'
                : 'Sign in as an Administrator to modify nodes, topology, or security settings.'}
            </Typography>

            {errorBanner && <Alert severity="error">{errorBanner}</Alert>}

            {auth?.authenticated && (
              <Alert
                severity="success"
                action={
                  <Button size="small" color="inherit" onClick={() => navigate(nextPath)}>
                    Open App
                  </Button>
                }
              >
                Signed in as <strong>{auth.user_name || auth.user_email}</strong> ({auth.role}).
              </Alert>
            )}

            {(oidcEnabled || githubEnabled) && (
              <Stack spacing={1.5}>
                {oidcEnabled && (
                  <Button
                    variant="contained"
                    size="large"
                    fullWidth
                    startIcon={<LoginOutlinedIcon />}
                    onClick={() => {
                      window.location.href = `/auth/login/oidc?next=${encodeURIComponent(nextPath)}`;
                    }}
                  >
                    Sign in with OIDC
                  </Button>
                )}
                {githubEnabled && (
                  <Button
                    variant={oidcEnabled ? 'outlined' : 'contained'}
                    size="large"
                    fullWidth
                    startIcon={<LoginOutlinedIcon />}
                    onClick={() => {
                      window.location.href = `/auth/login/github?next=${encodeURIComponent(nextPath)}`;
                    }}
                  >
                    Sign in with GitHub
                  </Button>
                )}
              </Stack>
            )}

            {breakglassEnabled && (
              <>
                {(oidcEnabled || githubEnabled) && <Divider>or local break-glass admin</Divider>}
                <Box component="form" onSubmit={handleBreakGlass}>
                  <Stack spacing={2}>
                    <Typography variant="subtitle2" color="text.secondary" sx={{ display: 'flex', alignItems: 'center', gap: 0.75 }}>
                      <KeyOutlinedIcon fontSize="small" />
                      Internal-Only Break-Glass Admin
                    </Typography>
                    <TextField
                      label="Username"
                      size="small"
                      fullWidth
                      autoComplete="username"
                      value={username}
                      onChange={(e) => setUsername(e.target.value)}
                      required
                    />
                    <TextField
                      label="Password"
                      type={showPassword ? 'text' : 'password'}
                      size="small"
                      fullWidth
                      autoComplete="current-password"
                      value={password}
                      onChange={(e) => setPassword(e.target.value)}
                      required
                      slotProps={{
                        input: {
                          endAdornment: (
                            <InputAdornment position="end">
                              <IconButton
                                aria-label={showPassword ? 'Hide password' : 'Show password'}
                                onClick={() => setShowPassword((v) => !v)}
                                edge="end"
                                size="small"
                              >
                                {showPassword ? <VisibilityOffOutlinedIcon fontSize="small" /> : <VisibilityOutlinedIcon fontSize="small" />}
                              </IconButton>
                            </InputAdornment>
                          ),
                        },
                      }}
                    />
                    <Button
                      type="submit"
                      variant={oidcEnabled || githubEnabled ? 'outlined' : 'contained'}
                      size="large"
                      fullWidth
                      disabled={submitting || !password}
                    >
                      {submitting ? 'Signing in…' : 'Sign in (Local Admin)'}
                    </Button>
                  </Stack>
                </Box>
              </>
            )}

            {!oidcEnabled && !githubEnabled && !breakglassEnabled && (
              <Alert severity="info">
                {auth?.zone === 'external'
                  ? 'No external sign-in provider is configured yet. Connect from a trusted internal VLAN and configure OIDC or GitHub OAuth under Settings.'
                  : 'No login provider is configured yet — you are currently in Local Setup mode and can configure authentication under Settings.'}
              </Alert>
            )}

            {auth?.zone === 'internal' && (
              <Button
                variant="text"
                size="small"
                startIcon={<ArrowBackOutlinedIcon />}
                onClick={() => navigate('/')}
                sx={{ alignSelf: 'flex-start' }}
              >
                Return to Dashboard
              </Button>
            )}
          </Stack>
        </CardContent>
      </Card>
    </Box>
  );
}
