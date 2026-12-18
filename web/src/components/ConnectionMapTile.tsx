import { useEffect, useMemo, useRef, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import {
  Alert,
  Box,
  Button,
  Card,
  CardContent,
  Chip,
  Dialog,
  Divider,
  FormControlLabel,
  IconButton,
  Paper,
  Stack,
  Switch,
  Tooltip,
  Typography,
  useTheme,
} from '@mui/material';
import PublicOutlinedIcon from '@mui/icons-material/PublicOutlined';
import PauseOutlinedIcon from '@mui/icons-material/PauseOutlined';
import PlayArrowOutlinedIcon from '@mui/icons-material/PlayArrowOutlined';
import ZoomInIcon from '@mui/icons-material/ZoomIn';
import ZoomOutIcon from '@mui/icons-material/ZoomOut';
import CenterFocusStrongIcon from '@mui/icons-material/CenterFocusStrong';
import CloseIcon from '@mui/icons-material/Close';
import OpenInFullIcon from '@mui/icons-material/OpenInFull';
import CloseFullscreenIcon from '@mui/icons-material/CloseFullscreen';
import OpenInNewIcon from '@mui/icons-material/OpenInNew';
import AutoAwesomeOutlinedIcon from '@mui/icons-material/AutoAwesomeOutlined';

import { ExternalConnection, ExternalConnectionsSnapshot } from '../api/client';
import { WORLD_COUNTRY_PATHS } from '../data/worldMapPaths';

function projectLonLat(lon: number, lat: number): { x: number; y: number } {
  const x = ((lon + 180) / 360) * 1000;
  const y = ((90 - lat) / 180) * 500;
  return { x, y };
}

function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 B';
  if (bytes >= 1_073_741_824) return `${(bytes / 1_073_741_824).toFixed(2)} GB`;
  if (bytes >= 1_048_576) return `${(bytes / 1_048_576).toFixed(1)} MB`;
  if (bytes >= 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${bytes} B`;
}

function formatBps(bps: number): string {
  if (!Number.isFinite(bps) || bps <= 0) return '0 bps';
  if (bps >= 1_000_000) return `${(bps / 1_000_000).toFixed(2)} Mbps`;
  if (bps >= 1_000) return `${(bps / 1_000).toFixed(1)} Kbps`;
  return `${Math.round(bps)} bps`;
}

export function ConnectionMapTile() {
  const theme = useTheme();
  const navigate = useNavigate();

  const [snapshot, setSnapshot] = useState<ExternalConnectionsSnapshot | null>(null);
  const [paused, setPaused] = useState(false);
  const [mapExpanded, setMapExpanded] = useState(false);
  const [selectedClusterKey, setSelectedClusterKey] = useState<string | null>(null);
  const [animateFlows, setAnimateFlows] = useState<boolean>(() => {
    try {
      const saved = window.localStorage.getItem('wrtpulse_map_animate_flows');
      return saved === null ? true : saved === '1';
    } catch {
      return true;
    }
  });
  const [zoom, setZoom] = useState(1);
  const [pan, setPan] = useState<{ x: number; y: number }>({ x: 0, y: 0 });
  const [isDragging, setIsDragging] = useState(false);
  const dragRef = useRef({
    active: false,
    startClientX: 0,
    startClientY: 0,
    startPanX: 0,
    startPanY: 0,
    moved: false,
  });

  const toggleAnimateFlows = (next: boolean) => {
    setAnimateFlows(next);
    try {
      window.localStorage.setItem('wrtpulse_map_animate_flows', next ? '1' : '0');
    } catch {
      // ignore storage errors
    }
  };

  useEffect(() => {
    if (paused) return;
    const es = new EventSource('/api/v1/connections/external/stream', { withCredentials: true });
    es.onmessage = (ev) => {
      try {
        setSnapshot(JSON.parse(ev.data as string) as ExternalConnectionsSnapshot);
      } catch {
        // ignore malformed frame
      }
    };
    return () => es.close();
  }, [paused]);

  useEffect(() => {
    if (!mapExpanded) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setMapExpanded(false);
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [mapExpanded]);

  const clampPan = (px: number, py: number, z: number) => {
    const maxX = 500 * Math.max(0, z - 1);
    const maxY = 206 * Math.max(0, z - 1);
    return {
      x: Math.max(-maxX, Math.min(maxX, px)),
      y: Math.max(-maxY, Math.min(maxY, py)),
    };
  };

  const applyZoom = (nextZoom: number) => {
    const z = Math.max(1, Math.min(5, +nextZoom.toFixed(1)));
    setZoom(z);
    setPan((prev) => clampPan(prev.x, prev.y, z));
  };

  const connections = useMemo(() => snapshot?.connections ?? [], [snapshot]);
  const hasHome = Boolean(snapshot && (snapshot.home_lat || snapshot.home_lon));
  const homePt = hasHome ? projectLonLat(snapshot!.home_lon ?? 0, snapshot!.home_lat ?? 0) : null;
  const geoLoaded = snapshot?.geoip_status.city_loaded ?? false;

  const coordKey = (lat: number, lon: number) => `${lat.toFixed(2)},${lon.toFixed(2)}`;

  const mapClusters = useMemo(() => {
    interface MapCluster {
      key: string;
      x: number;
      y: number;
      label: string;
      connections: ExternalConnection[];
      activeCount: number;
      totalFlows: number;
      minFadeProgress: number;
    }
    const byKey = new Map<string, MapCluster>();
    for (const c of connections) {
      if (!c.has_coords) continue;
      const lat = c.lat ?? 0;
      const lon = c.lon ?? 0;
      const key = coordKey(lat, lon);
      let cl = byKey.get(key);
      if (!cl) {
        const pt = projectLonLat(lon, lat);
        const loc =
          [c.city, c.country_name || c.country_code].filter(Boolean).join(', ') ||
          `${lat.toFixed(2)}, ${lon.toFixed(2)}`;
        cl = {
          key,
          x: pt.x,
          y: pt.y,
          label: loc,
          connections: [],
          activeCount: 0,
          totalFlows: 0,
          minFadeProgress: 1,
        };
        byKey.set(key, cl);
      }
      cl.connections.push(c);
      cl.totalFlows += c.flow_count || 1;
      if (c.state === 'active') {
        cl.activeCount++;
        cl.minFadeProgress = 0;
      } else if (c.fade_progress < cl.minFadeProgress) {
        cl.minFadeProgress = c.fade_progress;
      }
    }
    return Array.from(byKey.values());
  }, [connections]);

  const selectedCluster = useMemo(
    () => (selectedClusterKey ? mapClusters.find((m) => m.key === selectedClusterKey) ?? null : null),
    [selectedClusterKey, mapClusters],
  );

  const selectedIPSet = useMemo(() => {
    const s = new Set<string>();
    if (selectedCluster) {
      for (const c of selectedCluster.connections) s.add(c.remote_ip);
    }
    return s;
  }, [selectedCluster]);

  const inboundColor = theme.palette.mode === 'dark' ? '#38bdf8' : '#0284c7';
  const outboundColor = theme.palette.mode === 'dark' ? '#34d399' : '#059669';
  const showLiveAnim = animateFlows && !paused;

  const animatedFlows = useMemo(() => {
    if (!animateFlows || !homePt) return [];
    const activeWithCoords = connections.filter((c) => c.state === 'active' && c.has_coords);
    const sorted = [...activeWithCoords].sort(
      (a, b) => b.rx_bps + b.tx_bps - (a.rx_bps + a.tx_bps) || b.rx_bytes + b.tx_bytes - (a.rx_bytes + a.tx_bytes),
    );
    return sorted.slice(0, 30).map((c, idx) => {
      const dst = projectLonLat(c.lon ?? 0, c.lat ?? 0);
      const mx = (homePt.x + dst.x) / 2;
      const dist = Math.hypot(dst.x - homePt.x, dst.y - homePt.y);
      const lift = Math.min(70, Math.max(24, dist * 0.18));
      const my = Math.min(homePt.y, dst.y) - lift;
      const isOutbound = c.tx_bps > c.rx_bps || (c.tx_bps === 0 && c.rx_bps === 0 && c.tx_bytes > c.rx_bytes);
      const totalBps = (c.rx_bps || 0) + (c.tx_bps || 0);
      const speedFactor = Math.min(1, Math.log10(Math.max(1000, totalBps)) / 8);
      const dur = +(3.4 - speedFactor * 2.0).toFixed(2);
      const radius = Math.min(4.2, Math.max(2.2, 2.2 + speedFactor * 1.8));
      const d = isOutbound
        ? `M ${homePt.x} ${homePt.y} Q ${mx} ${my} ${dst.x} ${dst.y}`
        : `M ${dst.x} ${dst.y} Q ${mx} ${my} ${homePt.x} ${homePt.y}`;
      return {
        ip: c.remote_ip,
        d,
        color: isOutbound ? outboundColor : inboundColor,
        dur,
        begin: `${((idx * 0.19) % 2.4).toFixed(2)}s`,
        radius,
      };
    });
  }, [animateFlows, homePt, connections, inboundColor, outboundColor]);

  const renderControls = (expanded: boolean) => (
    <Stack direction="row" spacing={0.5} alignItems="center" flexWrap="wrap" useFlexGap>
      <FormControlLabel
        sx={{ mr: 0.25, ml: 0 }}
        control={<Switch size="small" checked={animateFlows} onChange={(_, v) => toggleAnimateFlows(v)} />}
        label={
          <Stack direction="row" spacing={0.4} alignItems="center">
            <AutoAwesomeOutlinedIcon sx={{ fontSize: 14, color: animateFlows ? 'primary.main' : 'text.secondary' }} />
            <Typography variant="caption" fontWeight={600}>
              Animate
            </Typography>
          </Stack>
        }
      />
      <Tooltip title={paused ? 'Resume live stream' : 'Pause live stream'}>
        <IconButton size="small" onClick={() => setPaused((p) => !p)}>
          {paused ? <PlayArrowOutlinedIcon fontSize="small" /> : <PauseOutlinedIcon fontSize="small" />}
        </IconButton>
      </Tooltip>
      <Tooltip title="Zoom in">
        <IconButton size="small" onClick={() => applyZoom(zoom + 0.5)}>
          <ZoomInIcon fontSize="small" />
        </IconButton>
      </Tooltip>
      <Tooltip title="Zoom out">
        <IconButton size="small" onClick={() => applyZoom(zoom - 0.5)}>
          <ZoomOutIcon fontSize="small" />
        </IconButton>
      </Tooltip>
      <Tooltip title="Reset view">
        <IconButton
          size="small"
          onClick={() => {
            setZoom(1);
            setPan({ x: 0, y: 0 });
          }}
        >
          <CenterFocusStrongIcon fontSize="small" />
        </IconButton>
      </Tooltip>
      <Tooltip title={expanded ? 'Exit full screen (Esc)' : 'Expand map'}>
        <IconButton size="small" color={expanded ? 'primary' : 'default'} onClick={() => setMapExpanded((v) => !v)}>
          {expanded ? <CloseFullscreenIcon fontSize="small" /> : <OpenInFullIcon fontSize="small" />}
        </IconButton>
      </Tooltip>
      {!expanded && (
        <Button
          size="small"
          endIcon={<OpenInNewIcon sx={{ fontSize: 14 }} />}
          onClick={() => navigate('/connections')}
          sx={{ ml: 0.5 }}
        >
          Details
        </Button>
      )}
    </Stack>
  );

  const renderCanvas = (expanded: boolean) => (
    <Box
      sx={{
        position: 'relative',
        width: '100%',
        height: expanded ? '100%' : 'auto',
        flex: expanded ? 1 : undefined,
        minHeight: expanded ? 0 : undefined,
        overflow: 'hidden',
        borderRadius: expanded ? 0 : 2,
        bgcolor: theme.palette.mode === 'dark' ? '#0f172a' : '#eef4fb',
        border: expanded ? 0 : 1,
        borderColor: 'divider',
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'center',
        '@keyframes tileDashFlow': {
          to: { strokeDashoffset: -24 },
        },
        '@keyframes tilePulseRing': {
          '0%': { transform: 'scale(1)', opacity: 0.65 },
          '100%': { transform: 'scale(2.5)', opacity: 0 },
        },
      }}
    >
      <svg
        viewBox="0 18 1000 412"
        width="100%"
        height={expanded ? '100%' : undefined}
        preserveAspectRatio="xMidYMid meet"
        style={{
          display: 'block',
          maxHeight: expanded ? '100%' : 360,
          touchAction: zoom > 1 ? 'none' : 'auto',
          cursor: zoom > 1 ? (isDragging ? 'grabbing' : 'grab') : 'default',
          userSelect: 'none',
        }}
        onPointerDown={(e) => {
          if (zoom <= 1 || e.button !== 0) return;
          e.currentTarget.setPointerCapture(e.pointerId);
          dragRef.current = {
            active: true,
            startClientX: e.clientX,
            startClientY: e.clientY,
            startPanX: pan.x,
            startPanY: pan.y,
            moved: false,
          };
          setIsDragging(true);
        }}
        onPointerMove={(e) => {
          if (!dragRef.current.active) return;
          const dxPx = e.clientX - dragRef.current.startClientX;
          const dyPx = e.clientY - dragRef.current.startClientY;
          if (Math.hypot(dxPx, dyPx) > 4) dragRef.current.moved = true;
          const ctm = e.currentTarget.getScreenCTM();
          if (!ctm || ctm.a === 0 || ctm.d === 0) return;
          setPan(clampPan(dragRef.current.startPanX + dxPx / ctm.a, dragRef.current.startPanY + dyPx / ctm.d, zoom));
        }}
        onPointerUp={(e) => {
          if (!dragRef.current.active) return;
          dragRef.current.active = false;
          setIsDragging(false);
          if (e.currentTarget.hasPointerCapture(e.pointerId)) {
            e.currentTarget.releasePointerCapture(e.pointerId);
          }
        }}
        onPointerCancel={() => {
          dragRef.current.active = false;
          setIsDragging(false);
        }}
        onClick={() => {
          if (dragRef.current.moved) {
            dragRef.current.moved = false;
            return;
          }
          setSelectedClusterKey(null);
        }}
      >
        <defs>
          <filter id={expanded ? 'tileGlowFull' : 'tileGlowCard'} x="-50%" y="-50%" width="200%" height="200%">
            <feGaussianBlur stdDeviation="2.2" result="blur" />
            <feMerge>
              <feMergeNode in="blur" />
              <feMergeNode in="SourceGraphic" />
            </feMerge>
          </filter>
        </defs>
        <g transform={`translate(${500 - 500 * zoom + pan.x}, ${224 - 224 * zoom + pan.y}) scale(${zoom})`}>
          {/* Countries */}
          {(() => {
            const activeCountries = new Set(
              connections
                .filter((c) => c.state === 'active' && c.country_code)
                .map((c) => c.country_code!.toUpperCase()),
            );
            const landFill = theme.palette.mode === 'dark' ? '#1e293b' : '#cbd5e1';
            const activeLandFill = theme.palette.mode === 'dark' ? '#1e3a5f' : '#bfdbfe';
            const borderStroke = theme.palette.mode === 'dark' ? '#334155' : '#94a3b8';
            return WORLD_COUNTRY_PATHS.map((country) => (
              <path
                key={`${country.id}-${country.name}`}
                d={country.d}
                fill={activeCountries.has(country.id.toUpperCase()) ? activeLandFill : landFill}
                stroke={borderStroke}
                strokeWidth={0.6 / zoom}
                strokeLinejoin="round"
              />
            ));
          })()}

          {/* Flow lines from origin to destination */}
          {homePt &&
            connections
              .filter((c) => c.has_coords)
              .map((c) => {
                const dst = projectLonLat(c.lon ?? 0, c.lat ?? 0);
                const mx = (homePt.x + dst.x) / 2;
                const dist = Math.hypot(dst.x - homePt.x, dst.y - homePt.y);
                const lift = Math.min(70, Math.max(24, dist * 0.18));
                const my = Math.min(homePt.y, dst.y) - lift;
                const isSel = selectedIPSet.has(c.remote_ip);
                const isOutbound = c.tx_bps > c.rx_bps || (c.tx_bps === 0 && c.rx_bps === 0 && c.tx_bytes > c.rx_bytes);
                const strokeColor = isSel
                  ? theme.palette.secondary.main
                  : c.state === 'active'
                    ? isOutbound
                      ? outboundColor
                      : inboundColor
                    : theme.palette.text.disabled;
                const pathD = isOutbound
                  ? `M ${homePt.x} ${homePt.y} Q ${mx} ${my} ${dst.x} ${dst.y}`
                  : `M ${dst.x} ${dst.y} Q ${mx} ${my} ${homePt.x} ${homePt.y}`;
                const baseOpacity = c.state === 'active' ? (showLiveAnim ? 0.35 : 0.65) : 0.28;
                return (
                  <g key={`arc-${c.remote_ip}`}>
                    <path
                      d={pathD}
                      fill="none"
                      stroke={strokeColor}
                      strokeWidth={(isSel ? 2.4 : c.state === 'active' ? 1.35 : 0.9) / Math.sqrt(zoom)}
                      strokeDasharray={c.state === 'fading' ? '4 4' : undefined}
                      opacity={isSel ? 0.95 : baseOpacity}
                    />
                    {showLiveAnim && c.state === 'active' && (
                      <path
                        d={pathD}
                        fill="none"
                        stroke={strokeColor}
                        strokeWidth={(isSel ? 2.6 : 1.7) / Math.sqrt(zoom)}
                        strokeDasharray="7 9"
                        strokeLinecap="round"
                        opacity={isSel ? 1 : 0.85}
                        style={{ animation: 'tileDashFlow 1.2s linear infinite' }}
                      />
                    )}
                  </g>
                );
              })}

          {/* Animated flow orbs */}
          {showLiveAnim &&
            homePt &&
            animatedFlows.map((fl) => (
              <circle
                key={`orb-${fl.ip}`}
                r={fl.radius / Math.sqrt(zoom)}
                fill={fl.color}
                filter={`url(#${expanded ? 'tileGlowFull' : 'tileGlowCard'})`}
                opacity={0.95}
                style={{ pointerEvents: 'none' }}
              >
                <animateMotion dur={`${fl.dur}s`} begin={fl.begin} repeatCount="indefinite" path={fl.d} />
              </circle>
            ))}

          {/* Home Origin */}
          {homePt && (
            <g transform={`translate(${homePt.x}, ${homePt.y})`}>
              {showLiveAnim && (snapshot?.active_count ?? 0) > 0 && (
                <circle
                  r={7 / Math.sqrt(zoom)}
                  fill="none"
                  stroke={theme.palette.success.main}
                  strokeWidth={1.6 / Math.sqrt(zoom)}
                  style={{ transformOrigin: '0px 0px', animation: 'tilePulseRing 2.2s ease-out infinite' }}
                />
              )}
              <circle
                r={6 / Math.sqrt(zoom)}
                fill={theme.palette.success.main}
                stroke="#fff"
                strokeWidth={1.8 / Math.sqrt(zoom)}
              >
                <title>{snapshot?.home_label ? `Home: ${snapshot.home_label}` : 'Home Origin'}</title>
              </circle>
            </g>
          )}

          {/* Destination clusters */}
          {mapClusters.map((cl, idx) => {
            const isActive = cl.activeCount > 0;
            const isSel = selectedClusterKey === cl.key;
            const fill = isActive ? theme.palette.primary.main : theme.palette.text.disabled;
            const radius = Math.min(10, Math.max(4.6, 4 + Math.sqrt(cl.totalFlows) * 1.1)) / Math.sqrt(zoom);
            return (
              <g
                key={`cl-${cl.key}`}
                transform={`translate(${cl.x}, ${cl.y})`}
                style={{ cursor: 'pointer' }}
                onClick={(e) => {
                  e.stopPropagation();
                  if (dragRef.current.moved) {
                    dragRef.current.moved = false;
                    return;
                  }
                  setSelectedClusterKey((prev) => (prev === cl.key ? null : cl.key));
                }}
              >
                {isActive && showLiveAnim && (
                  <circle
                    r={radius + 2 / Math.sqrt(zoom)}
                    fill="none"
                    stroke={isSel ? theme.palette.secondary.main : inboundColor}
                    strokeWidth={1.2 / Math.sqrt(zoom)}
                    style={{
                      transformOrigin: '0px 0px',
                      animation: `tilePulseRing 2.6s ease-out ${((idx * 0.27) % 2.2).toFixed(2)}s infinite`,
                    }}
                  />
                )}
                <circle
                  r={isSel ? radius + 1.6 / Math.sqrt(zoom) : radius}
                  fill={isSel ? theme.palette.secondary.main : fill}
                  stroke={theme.palette.background.paper}
                  strokeWidth={1.2 / Math.sqrt(zoom)}
                  opacity={isSel ? 1 : isActive ? 0.92 : 0.45}
                />
                {cl.connections.length > 1 && (
                  <text
                    textAnchor="middle"
                    dominantBaseline="central"
                    fontSize={7.2 / Math.sqrt(zoom)}
                    fontWeight={700}
                    fill="#fff"
                    style={{ pointerEvents: 'none', userSelect: 'none' }}
                  >
                    {cl.connections.length}
                  </text>
                )}
                <title>{`${cl.label} (${cl.connections.length} host${cl.connections.length === 1 ? '' : 's'})`}</title>
              </g>
            );
          })}
        </g>
      </svg>

      {animateFlows && homePt && (
        <Paper
          elevation={2}
          sx={{
            position: 'absolute',
            bottom: 8,
            left: 8,
            px: 1,
            py: 0.35,
            borderRadius: 999,
            display: 'flex',
            alignItems: 'center',
            gap: 1,
            bgcolor: theme.palette.mode === 'dark' ? 'rgba(15, 23, 42, 0.85)' : 'rgba(255, 255, 255, 0.88)',
            border: 1,
            borderColor: 'divider',
            pointerEvents: 'none',
          }}
        >
          <Stack direction="row" spacing={0.4} alignItems="center">
            <Box sx={{ width: 7, height: 7, borderRadius: '50%', bgcolor: inboundColor }} />
            <Typography variant="caption" fontSize={10.5}>
              Inbound
            </Typography>
          </Stack>
          <Stack direction="row" spacing={0.4} alignItems="center">
            <Box sx={{ width: 7, height: 7, borderRadius: '50%', bgcolor: outboundColor }} />
            <Typography variant="caption" fontSize={10.5}>
              Outbound
            </Typography>
          </Stack>
        </Paper>
      )}
    </Box>
  );

  return (
    <>
      <Card variant="outlined" sx={{ height: '100%' }}>
        <CardContent>
          <Stack
            direction={{ xs: 'column', sm: 'row' }}
            alignItems={{ xs: 'flex-start', sm: 'center' }}
            justifyContent="space-between"
            spacing={1}
            sx={{ mb: 1.25 }}
          >
            <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap" useFlexGap>
              <PublicOutlinedIcon color="primary" fontSize="small" />
              <Typography variant="h6">Live Connection Map</Typography>
              <Chip size="small" color="primary" label={`${snapshot?.active_count ?? 0} Active`} />
              <Chip size="small" variant="outlined" label={`${snapshot?.fading_count ?? 0} Fading`} />
            </Stack>
            {geoLoaded && renderControls(false)}
          </Stack>

          {!snapshot ? (
            <Typography variant="body2" color="text.secondary" sx={{ py: 4, textAlign: 'center' }}>
              Connecting to live external flow stream…
            </Typography>
          ) : !geoLoaded ? (
            <Alert
              severity="info"
              action={
                <Button size="small" onClick={() => navigate('/connections')}>
                  Configure GeoIP
                </Button>
              }
            >
              Offline GeoIP <code>.mmdb</code> is not installed yet — install DB-IP Lite on the External Connections page to plot live flows.
            </Alert>
          ) : mapExpanded ? (
            <Box sx={{ py: 5, textAlign: 'center', borderRadius: 2, border: 1, borderColor: 'divider', bgcolor: 'action.hover' }}>
              <Typography variant="body2" color="text.secondary">
                World map is expanded to full screen.
              </Typography>
            </Box>
          ) : (
            renderCanvas(false)
          )}

          {selectedCluster && !mapExpanded && (
            <Paper variant="outlined" sx={{ mt: 1.25, p: 1.25, borderColor: 'secondary.main' }}>
              <Stack direction="row" alignItems="center" justifyContent="space-between" sx={{ mb: 0.75 }}>
                <Typography variant="subtitle2" fontWeight={700}>
                  {selectedCluster.label} ({selectedCluster.connections.length})
                </Typography>
                <IconButton size="small" onClick={() => setSelectedClusterKey(null)}>
                  <CloseIcon fontSize="small" />
                </IconButton>
              </Stack>
              <Stack divider={<Divider flexItem />} spacing={0.75}>
                {selectedCluster.connections.slice(0, 5).map((c) => (
                  <Stack key={c.remote_ip} direction="row" alignItems="center" justifyContent="space-between" spacing={1}>
                    <Box sx={{ minWidth: 0 }}>
                      <Typography variant="caption" fontFamily="monospace" fontWeight={700} noWrap display="block">
                        {c.hostname || c.remote_ip}
                      </Typography>
                      {(c.hostname || c.as_org) && (
                        <Typography variant="caption" color="text.secondary" noWrap display="block">
                          {[c.hostname ? c.remote_ip : '', c.as_org].filter(Boolean).join(' · ')}
                        </Typography>
                      )}
                    </Box>
                    <Typography variant="caption" color="text.secondary" sx={{ whiteSpace: 'nowrap' }}>
                      {formatBytes(c.rx_bytes + c.tx_bytes)}
                      {c.rx_bps + c.tx_bps > 0 ? ` · ${formatBps(c.rx_bps + c.tx_bps)}` : ''}
                    </Typography>
                  </Stack>
                ))}
              </Stack>
            </Paper>
          )}
        </CardContent>
      </Card>

      <Dialog
        fullScreen
        open={mapExpanded && geoLoaded}
        onClose={() => setMapExpanded(false)}
        PaperProps={{
          sx: {
            display: 'flex',
            flexDirection: 'column',
            bgcolor: theme.palette.mode === 'dark' ? '#0b1120' : '#f8fafc',
          },
        }}
      >
        <Stack
          direction={{ xs: 'column', sm: 'row' }}
          alignItems={{ xs: 'flex-start', sm: 'center' }}
          justifyContent="space-between"
          spacing={1}
          sx={{ px: 2, py: 1.25, borderBottom: 1, borderColor: 'divider', bgcolor: 'background.paper' }}
        >
          <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap" useFlexGap>
            <PublicOutlinedIcon color="primary" fontSize="small" />
            <Typography variant="subtitle1" fontWeight={700}>
              Live Connection Map
            </Typography>
            <Chip size="small" color="primary" label={`${snapshot?.active_count ?? 0} Active`} />
            <Chip size="small" variant="outlined" label={`${snapshot?.fading_count ?? 0} Fading`} />
          </Stack>
          {renderControls(true)}
        </Stack>
        <Box sx={{ flex: 1, minHeight: 0, position: 'relative', display: 'flex', flexDirection: 'column' }}>
          {renderCanvas(true)}
        </Box>
      </Dialog>
    </>
  );
}
