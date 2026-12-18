import { useCallback, useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import {
  Box,
  Button,
  Card,
  CardContent,
  Chip,
  CircularProgress,
  Divider,
  IconButton,
  Stack,
  Tooltip,
  Typography,
} from '@mui/material';
import VisibilityOutlinedIcon from '@mui/icons-material/VisibilityOutlined';
import ArrowForwardIcon from '@mui/icons-material/ArrowForward';
import CloseIcon from '@mui/icons-material/Close';

import { api, ConnectedDevice, WatchedDeviceSuggestion } from '../api/client';
import { useAuth } from '../context/AuthContext';

function formatAgo(iso?: string): string {
  if (!iso) return 'unknown';
  const diffSec = Math.max(0, Math.floor((Date.now() - new Date(iso).getTime()) / 1000));
  if (diffSec < 60) return `${diffSec}s`;
  const min = Math.floor(diffSec / 60);
  if (min < 60) return `${min}m`;
  const hr = Math.floor(min / 60);
  if (hr < 24) return `${hr}h ${min % 60}m`;
  const days = Math.floor(hr / 24);
  return `${days}d ${hr % 24}h`;
}

export function WatchedDevicesTile() {
  const navigate = useNavigate();
  const { auth } = useAuth();
  const canEdit = auth?.can_edit ?? false;

  const [watched, setWatched] = useState<ConnectedDevice[]>([]);
  const [suggestions, setSuggestions] = useState<WatchedDeviceSuggestion[]>([]);
  const [loading, setLoading] = useState(true);
  const [busyId, setBusyId] = useState<string | null>(null);

  const load = useCallback(async (silent = false) => {
    if (!silent) setLoading(true);
    try {
      const p = new URLSearchParams();
      p.set('watched', '1');
      const [devRes, sugRes] = await Promise.all([
        api.listDevices(p),
        api.getWatchSuggestions(5).catch(() => ({ suggestions: [] })),
      ]);
      const sorted = [...(devRes.devices ?? [])].sort((a, b) => {
        // Pin offline watched devices to the very top so issues stand out immediately.
        if (a.status !== b.status) return a.status === 'offline' ? -1 : 1;
        return a.display_name.localeCompare(b.display_name);
      });
      setWatched(sorted);
      setSuggestions(sugRes.suggestions ?? []);
    } catch {
      // Keep previous state on transient poll error
    } finally {
      if (!silent) setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load(false);
    const t = window.setInterval(() => void load(true), 30_000);
    return () => window.clearInterval(t);
  }, [load]);

  const handleDeclineSuggestion = async (devId: string) => {
    setBusyId(devId);
    try {
      await api.patchDevice(devId, { watch_suggestion_dismissed: true });
      setSuggestions((prev) => prev.filter((s) => s.device.id !== devId));
    } finally {
      setBusyId(null);
    }
  };

  const onlineCount = watched.filter((d) => d.status === 'online').length;
  const offlineCount = watched.length - onlineCount;

  return (
    <Card variant="outlined" sx={{ height: '100%' }}>
      <CardContent>
        <Stack direction="row" justifyContent="space-between" alignItems="center" flexWrap="wrap" gap={1} sx={{ mb: 1.5 }}>
          <Stack direction="row" spacing={1} alignItems="center">
            <VisibilityOutlinedIcon fontSize="small" color="primary" />
            <Typography variant="h6" fontWeight={700}>
              Watched Devices
            </Typography>
            {watched.length > 0 && (
              <Chip
                size="small"
                color={offlineCount > 0 ? 'error' : 'success'}
                variant={offlineCount > 0 ? 'filled' : 'outlined'}
                label={offlineCount > 0 ? `${offlineCount} offline · ${onlineCount}/${watched.length}` : `${onlineCount}/${watched.length} online`}
                sx={{ height: 20, fontSize: 10.5 }}
              />
            )}
          </Stack>
          <Button size="small" endIcon={<ArrowForwardIcon />} onClick={() => navigate('/devices?watched=1')}>
            Devices
          </Button>
        </Stack>

        {loading && watched.length === 0 && suggestions.length === 0 ? (
          <Box sx={{ display: 'flex', justifyContent: 'center', py: 3 }}>
            <CircularProgress size={22} />
          </Box>
        ) : (
          <Stack spacing={1.5}>
            {watched.length === 0 ? (
              <Typography variant="body2" color="text.secondary">
                No devices are marked as Watched yet. Mark critical servers, cameras, or hubs below (or on the Devices page) to monitor uptime and receive offline alerts.
              </Typography>
            ) : (
              <Stack divider={<Divider flexItem />} spacing={0.75}>
                {watched.slice(0, 10).map((d) => {
                  const isOnline = d.status === 'online';
                  const primaryIface = d.interfaces?.find((i) => i.status === 'online') ?? d.interfaces?.[0];
                  const ip = primaryIface?.addresses?.[0]?.ip_address ?? '';
                  const connLabel = primaryIface
                    ? primaryIface.connection_type === 'wireless'
                      ? `${primaryIface.node_name || 'Wi-Fi'}${primaryIface.ssid ? ` · ${primaryIface.ssid}` : ''}`
                      : `${primaryIface.node_name || 'Wired'}`
                    : '';
                  return (
                    <Stack
                      key={d.id}
                      direction="row"
                      alignItems="center"
                      justifyContent="space-between"
                      spacing={1}
                      onClick={() => navigate(`/devices?q=${encodeURIComponent(ip || d.display_name)}`)}
                      sx={{
                        py: 0.4,
                        px: 0.75,
                        borderRadius: 1.5,
                        cursor: 'pointer',
                        bgcolor: isOnline ? 'transparent' : 'rgba(211, 47, 47, 0.06)',
                        '&:hover': { bgcolor: 'action.hover' },
                      }}
                    >
                      <Stack direction="row" spacing={1} alignItems="center" sx={{ minWidth: 0 }}>
                        <Box
                          sx={{
                            width: 8,
                            height: 8,
                            borderRadius: '50%',
                            bgcolor: isOnline ? 'success.main' : 'error.main',
                            flexShrink: 0,
                          }}
                        />
                        <Box sx={{ minWidth: 0 }}>
                          <Typography variant="body2" fontWeight={600} noWrap>
                            {d.display_name}
                          </Typography>
                          <Typography variant="caption" color="text.secondary" noWrap display="block">
                            {[ip, connLabel].filter(Boolean).join(' · ') || d.category}
                          </Typography>
                        </Box>
                      </Stack>
                      <Chip
                        size="small"
                        color={isOnline ? 'success' : 'error'}
                        variant={isOnline ? 'outlined' : 'filled'}
                        label={isOnline ? 'Online' : `Offline ${formatAgo(d.last_seen_at)}`}
                        sx={{ height: 20, fontSize: 10.5, flexShrink: 0 }}
                      />
                    </Stack>
                  );
                })}
              </Stack>
            )}

            {suggestions.length > 0 && (
              <Box sx={{ pt: watched.length > 0 ? 0.5 : 0 }}>
                {watched.length > 0 && <Divider sx={{ mb: 1.25 }} />}
                <Stack direction="row" justifyContent="space-between" alignItems="center" sx={{ mb: 0.75 }}>
                  <Typography variant="caption" color="text.secondary" fontWeight={700}>
                    Suggested to Watch ({suggestions.length})
                  </Typography>
                  <Typography variant="caption" color="text.disabled">
                    Click to view details
                  </Typography>
                </Stack>
                <Stack spacing={0.75}>
                  {suggestions.slice(0, 4).map((s) => (
                    <Box
                      key={s.device.id}
                      onClick={() => navigate(`/devices?device=${encodeURIComponent(s.device.id)}`)}
                      sx={{
                        px: 1,
                        py: 0.75,
                        borderRadius: 1.5,
                        border: 1,
                        borderColor: 'divider',
                        cursor: 'pointer',
                        display: 'flex',
                        alignItems: 'flex-start',
                        justifyContent: 'space-between',
                        gap: 1,
                        '&:hover': {
                          borderColor: 'primary.main',
                          bgcolor: 'action.hover',
                        },
                      }}
                    >
                      <Box sx={{ minWidth: 0 }}>
                        <Typography variant="body2" fontWeight={600} noWrap>
                          {s.device.display_name}
                        </Typography>
                        <Typography variant="caption" color="text.secondary" display="block" sx={{ lineHeight: 1.35 }}>
                          {s.reasons.join(' · ')}
                        </Typography>
                      </Box>
                      {canEdit && (
                        <Tooltip title="Dismiss suggestion">
                          <IconButton
                            size="small"
                            disabled={busyId === s.device.id}
                            onClick={(e) => {
                              e.stopPropagation();
                              void handleDeclineSuggestion(s.device.id);
                            }}
                            aria-label={`Dismiss suggestion for ${s.device.display_name}`}
                            sx={{ mt: -0.25, mr: -0.25, flexShrink: 0 }}
                          >
                            {busyId === s.device.id ? <CircularProgress size={14} /> : <CloseIcon fontSize="small" />}
                          </IconButton>
                        </Tooltip>
                      )}
                    </Box>
                  ))}
                </Stack>
              </Box>
            )}
          </Stack>
        )}
      </CardContent>
    </Card>
  );
}
