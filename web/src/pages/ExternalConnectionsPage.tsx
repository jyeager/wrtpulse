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
  DialogActions,
  DialogContent,
  DialogTitle,
  Divider,
  FormControlLabel,
  IconButton,
  Paper,
  Stack,
  Switch,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  TextField,
  ToggleButton,
  ToggleButtonGroup,
  Tooltip,
  Typography,
  useTheme,
} from '@mui/material';
import PublicOutlinedIcon from '@mui/icons-material/PublicOutlined';
import CloudDownloadOutlinedIcon from '@mui/icons-material/CloudDownloadOutlined';
import UploadFileOutlinedIcon from '@mui/icons-material/UploadFileOutlined';
import PauseOutlinedIcon from '@mui/icons-material/PauseOutlined';
import PlayArrowOutlinedIcon from '@mui/icons-material/PlayArrowOutlined';
import ZoomInIcon from '@mui/icons-material/ZoomIn';
import ZoomOutIcon from '@mui/icons-material/ZoomOut';
import CenterFocusStrongIcon from '@mui/icons-material/CenterFocusStrong';
import CloseIcon from '@mui/icons-material/Close';
import OpenInFullIcon from '@mui/icons-material/OpenInFull';
import CloseFullscreenIcon from '@mui/icons-material/CloseFullscreen';
import AutoAwesomeOutlinedIcon from '@mui/icons-material/AutoAwesomeOutlined';

import { api, ApiError, ExternalConnection, ExternalConnectionsSnapshot } from '../api/client';
import { useAuth } from '../context/AuthContext';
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

export function ExternalConnectionsPage() {
  const theme = useTheme();
  const navigate = useNavigate();
  const { auth } = useAuth();
  const canEdit = auth?.can_edit ?? false;

  const [snapshot, setSnapshot] = useState<ExternalConnectionsSnapshot | null>(null);
  const [paused, setPaused] = useState(false);
  const [stateFilter, setStateFilter] = useState<'all' | 'active' | 'fading'>('all');
  const [search, setSearch] = useState('');
  const [selectedIP, setSelectedIP] = useState<string | null>(null);
  const [selectedClusterKey, setSelectedClusterKey] = useState<string | null>(null);
  const [mapExpanded, setMapExpanded] = useState(false);
  const [animateFlows, setAnimateFlows] = useState<boolean>(() => {
    try {
      const saved = window.localStorage.getItem('wrtpulse_map_animate_flows');
      return saved === null ? true : saved === '1';
    } catch {
      return true;
    }
  });
  const [zoom, setZoom] = useState(1);

  const toggleAnimateFlows = (next: boolean) => {
    setAnimateFlows(next);
    try {
      window.localStorage.setItem('wrtpulse_map_animate_flows', next ? '1' : '0');
    } catch {
      // ignore storage errors
    }
  };

  useEffect(() => {
    if (!mapExpanded) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setMapExpanded(false);
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [mapExpanded]);
  const [pan, setPan] = useState<{ x: number; y: number }>({ x: 0, y: 0 });
  const [isDragging, setIsDragging] = useState(false);
  const dragRef = useRef<{
    active: boolean;
    startClientX: number;
    startClientY: number;
    startPanX: number;
    startPanY: number;
    moved: boolean;
  }>({ active: false, startClientX: 0, startClientY: 0, startPanX: 0, startPanY: 0, moved: false });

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

  const [geoConfirmOpen, setGeoConfirmOpen] = useState(false);
  const [updatingGeo, setUpdatingGeo] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // Strictly on-demand SSE subscription: starts on page open, stops immediately on unmount/pause.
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

  const filtered = useMemo(() => {
    const list = snapshot?.connections ?? [];
    const q = search.trim().toLowerCase();
    return list.filter((c) => {
      if (stateFilter !== 'all' && c.state !== stateFilter) return false;
      if (!q) return true;
      return (
        c.remote_ip.toLowerCase().includes(q) ||
        (c.hostname ?? '').toLowerCase().includes(q) ||
        (c.country_name ?? '').toLowerCase().includes(q) ||
        (c.city ?? '').toLowerCase().includes(q) ||
        (c.as_org ?? '').toLowerCase().includes(q) ||
        c.source_devices.some((d) => d.display_name.toLowerCase().includes(q) || d.ip.includes(q))
      );
    });
  }, [snapshot, stateFilter, search]);

  const handleDownloadFreeGeoIP = async () => {
    setUpdatingGeo(true);
    setError(null);
    try {
      await api.downloadFreeGeoIP();
      setGeoConfirmOpen(false);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to download DB-IP Lite database');
    } finally {
      setUpdatingGeo(false);
    }
  };

  const handleUploadGeoIP = async (file: File) => {
    setUpdatingGeo(true);
    setError(null);
    try {
      await api.uploadGeoIP(file);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Failed to upload .mmdb file');
    } finally {
      setUpdatingGeo(false);
    }
  };

  const hasHome = Boolean(snapshot && (snapshot.home_lat || snapshot.home_lon));
  const homePt = hasHome ? projectLonLat(snapshot!.home_lon ?? 0, snapshot!.home_lat ?? 0) : null;
  const geoLoaded = snapshot?.geoip_status.city_loaded ?? false;

  const coordKey = (lat: number, lon: number) => `${lat.toFixed(2)},${lon.toFixed(2)}`;

  const mapClusters = useMemo(() => {
    interface MapCluster {
      key: string;
      lat: number;
      lon: number;
      x: number;
      y: number;
      label: string;
      connections: ExternalConnection[];
      activeCount: number;
      fadingCount: number;
      totalFlows: number;
      minFadeProgress: number;
    }
    const byKey = new Map<string, MapCluster>();
    for (const c of filtered) {
      if (!c.has_coords) continue;
      const lat = c.lat ?? 0;
      const lon = c.lon ?? 0;
      const key = coordKey(lat, lon);
      let cl = byKey.get(key);
      if (!cl) {
        const pt = projectLonLat(lon, lat);
        const loc = [c.city, c.country_name || c.country_code].filter(Boolean).join(', ') || `${lat.toFixed(2)}, ${lon.toFixed(2)}`;
        cl = {
          key,
          lat,
          lon,
          x: pt.x,
          y: pt.y,
          label: loc,
          connections: [],
          activeCount: 0,
          fadingCount: 0,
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
      } else {
        cl.fadingCount++;
        if (c.fade_progress < cl.minFadeProgress) {
          cl.minFadeProgress = c.fade_progress;
        }
      }
    }
    return Array.from(byKey.values());
  }, [filtered]);

  const selectedDetails = useMemo(() => {
    if (selectedClusterKey) {
      const cl = mapClusters.find((m) => m.key === selectedClusterKey);
      if (cl) {
        return { title: cl.label, connections: cl.connections };
      }
    }
    if (selectedIP) {
      const conn = (snapshot?.connections ?? []).find((c) => c.remote_ip === selectedIP);
      if (conn) {
        const loc = [conn.city, conn.country_name || conn.country_code].filter(Boolean).join(', ') || conn.remote_ip;
        return { title: loc, connections: [conn] };
      }
    }
    return null;
  }, [selectedClusterKey, selectedIP, mapClusters, snapshot]);

  const selectedIPSet = useMemo(() => {
    const s = new Set<string>();
    if (selectedDetails) {
      for (const c of selectedDetails.connections) s.add(c.remote_ip);
    }
    return s;
  }, [selectedDetails]);

  const markerStyle = (c: ExternalConnection) => {
    if (c.state === 'active') {
      return {
        fill: theme.palette.primary.main,
        stroke: theme.palette.background.paper,
        opacity: 0.92,
      };
    }
    // Smooth gray fade-out as fade_progress goes 0 -> 1.
    const op = Math.max(0.18, 0.72 * (1 - c.fade_progress * 0.75));
    return {
      fill: theme.palette.text.disabled,
      stroke: theme.palette.divider,
      opacity: op,
    };
  };

  const inboundColor = theme.palette.mode === 'dark' ? '#38bdf8' : '#0284c7';
  const outboundColor = theme.palette.mode === 'dark' ? '#34d399' : '#059669';

  const animatedFlows = useMemo(() => {
    if (!animateFlows || !homePt) return [];
    const activeWithCoords = filtered.filter((c) => c.state === 'active' && c.has_coords);
    // Prioritize highest-throughput / highest-volume flows so animations stay buttery smooth.
    const sorted = [...activeWithCoords].sort(
      (a, b) => (b.rx_bps + b.tx_bps) - (a.rx_bps + a.tx_bps) || (b.rx_bytes + b.tx_bytes) - (a.rx_bytes + a.tx_bytes),
    );
    return sorted.slice(0, 36).map((c, idx) => {
      const dst = projectLonLat(c.lon ?? 0, c.lat ?? 0);
      const mx = (homePt.x + dst.x) / 2;
      const dist = Math.hypot(dst.x - homePt.x, dst.y - homePt.y);
      const lift = Math.min(70, Math.max(24, dist * 0.18));
      const my = Math.min(homePt.y, dst.y) - lift;
      const isOutbound = c.tx_bps > c.rx_bps || (c.tx_bps === 0 && c.rx_bps === 0 && c.tx_bytes > c.rx_bytes);
      const totalBps = (c.rx_bps || 0) + (c.tx_bps || 0);
      // Faster animation for higher-throughput flows (1.3s to 3.4s).
      const speedFactor = Math.min(1, Math.log10(Math.max(1000, totalBps)) / 8);
      const dur = +(3.4 - speedFactor * 2.0).toFixed(2);
      const radius = Math.min(4.2, Math.max(2.2, 2.2 + speedFactor * 1.8));
      const d = isOutbound
        ? `M ${homePt.x} ${homePt.y} Q ${mx} ${my} ${dst.x} ${dst.y}`
        : `M ${dst.x} ${dst.y} Q ${mx} ${my} ${homePt.x} ${homePt.y}`;
      return {
        ip: c.remote_ip,
        d,
        isOutbound,
        color: isOutbound ? outboundColor : inboundColor,
        dur,
        begin: `${((idx * 0.19) % 2.4).toFixed(2)}s`,
        radius,
      };
    });
  }, [animateFlows, homePt, filtered, inboundColor, outboundColor]);

  const showLiveAnim = animateFlows && !paused;

  const renderMapCanvas = (expanded: boolean) => (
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
        '@keyframes wrtpulseDashFlow': {
          to: { strokeDashoffset: -24 },
        },
        '@keyframes wrtpulsePulseRing': {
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
          maxHeight: expanded ? '100%' : 440,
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
          if (Math.hypot(dxPx, dyPx) > 4) {
            dragRef.current.moved = true;
          }
          const ctm = e.currentTarget.getScreenCTM();
          if (!ctm || ctm.a === 0 || ctm.d === 0) return;
          const dxSvg = dxPx / ctm.a;
          const dySvg = dyPx / ctm.d;
          setPan(clampPan(dragRef.current.startPanX + dxSvg, dragRef.current.startPanY + dySvg, zoom));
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
          setSelectedIP(null);
        }}
      >
        <defs>
          <filter id={expanded ? 'flowGlowFull' : 'flowGlowInline'} x="-50%" y="-50%" width="200%" height="200%">
            <feGaussianBlur stdDeviation="2.2" result="blur" />
            <feMerge>
              <feMergeNode in="blur" />
              <feMergeNode in="SourceGraphic" />
            </feMerge>
          </filter>
        </defs>
        <g transform={`translate(${500 - 500 * zoom + pan.x}, ${224 - 224 * zoom + pan.y}) scale(${zoom})`}>
          {/* Subtle lat/lon graticule */}
          {[-60, -30, 0, 30, 60].map((lat) => {
            const y = ((90 - lat) / 180) * 500;
            return (
              <line
                key={`lat-${lat}`}
                x1={0}
                y1={y}
                x2={1000}
                y2={y}
                stroke={theme.palette.divider}
                strokeWidth={lat === 0 ? 0.8 / zoom : 0.4 / zoom}
                strokeDasharray={lat === 0 ? undefined : '3 4'}
                opacity={0.45}
              />
            );
          })}
          {[-120, -60, 0, 60, 120].map((lon) => {
            const x = ((lon + 180) / 360) * 1000;
            return (
              <line
                key={`lon-${lon}`}
                x1={x}
                y1={0}
                x2={x}
                y2={500}
                stroke={theme.palette.divider}
                strokeWidth={0.4 / zoom}
                strokeDasharray="3 4"
                opacity={0.35}
              />
            );
          })}

          {/* Natural Earth 110m countries (bundled offline) */}
          {(() => {
            const activeCountries = new Set(
              filtered
                .filter((c) => c.state === 'active' && c.country_code)
                .map((c) => c.country_code!.toUpperCase()),
            );
            const landFill = theme.palette.mode === 'dark' ? '#1e293b' : '#cbd5e1';
            const activeLandFill = theme.palette.mode === 'dark' ? '#1e3a5f' : '#bfdbfe';
            const borderStroke = theme.palette.mode === 'dark' ? '#334155' : '#94a3b8';
            return WORLD_COUNTRY_PATHS.map((country) => {
              const hasActive = activeCountries.has(country.id.toUpperCase());
              return (
                <path
                  key={`${country.id}-${country.name}`}
                  d={country.d}
                  fill={hasActive ? activeLandFill : landFill}
                  stroke={borderStroke}
                  strokeWidth={0.6 / zoom}
                  strokeLinejoin="round"
                >
                  <title>{country.name}</title>
                </path>
              );
            });
          })()}

          {/* Connection Arcs from optional Home Origin */}
          {homePt &&
            filtered
              .filter((c) => c.has_coords)
              .map((c) => {
                const dst = projectLonLat(c.lon ?? 0, c.lat ?? 0);
                const st = markerStyle(c);
                const mx = (homePt.x + dst.x) / 2;
                const dist = Math.hypot(dst.x - homePt.x, dst.y - homePt.y);
                const lift = Math.min(70, Math.max(24, dist * 0.18));
                const my = Math.min(homePt.y, dst.y) - lift;
                const isSel = selectedIPSet.has(c.remote_ip);
                const isOutbound = c.tx_bps > c.rx_bps || (c.tx_bps === 0 && c.rx_bps === 0 && c.tx_bytes > c.rx_bytes);
                const arcStroke = isSel
                  ? theme.palette.secondary.main
                  : c.state === 'active' && animateFlows
                    ? isOutbound
                      ? outboundColor
                      : inboundColor
                    : st.fill;
                const pathD = isOutbound
                  ? `M ${homePt.x} ${homePt.y} Q ${mx} ${my} ${dst.x} ${dst.y}`
                  : `M ${dst.x} ${dst.y} Q ${mx} ${my} ${homePt.x} ${homePt.y}`;
                return (
                  <g key={`arc-${c.remote_ip}`}>
                    {/* Solid base line from source to destination */}
                    <path
                      d={pathD}
                      fill="none"
                      stroke={arcStroke}
                      strokeWidth={(isSel ? 2.4 : c.state === 'active' ? 1.35 : 0.9) / Math.sqrt(zoom)}
                      strokeDasharray={c.state === 'fading' ? '4 4' : undefined}
                      opacity={isSel ? 0.95 : st.opacity * (showLiveAnim && c.state === 'active' ? 0.35 : 0.65)}
                    />
                    {/* Animated directional flow overlay */}
                    {showLiveAnim && c.state === 'active' && (
                      <path
                        d={pathD}
                        fill="none"
                        stroke={arcStroke}
                        strokeWidth={(isSel ? 2.6 : 1.7) / Math.sqrt(zoom)}
                        strokeDasharray="7 9"
                        strokeLinecap="round"
                        opacity={isSel ? 1 : 0.85}
                        style={{ animation: 'wrtpulseDashFlow 1.2s linear infinite' }}
                      />
                    )}
                  </g>
                );
              })}

          {/* Live Animated Flow Orbs traveling along active arcs */}
          {showLiveAnim &&
            homePt &&
            animatedFlows.map((fl) => (
              <circle
                key={`orb-${fl.ip}`}
                r={fl.radius / Math.sqrt(zoom)}
                fill={fl.color}
                filter={`url(#${expanded ? 'flowGlowFull' : 'flowGlowInline'})`}
                opacity={0.95}
                style={{ pointerEvents: 'none' }}
              >
                <animateMotion
                  dur={`${fl.dur}s`}
                  begin={fl.begin}
                  repeatCount="indefinite"
                  path={fl.d}
                />
              </circle>
            ))}

          {/* Home Origin Marker */}
          {homePt && (
            <g transform={`translate(${homePt.x}, ${homePt.y})`}>
              {showLiveAnim && (snapshot?.active_count ?? 0) > 0 && (
                <circle
                  r={7 / Math.sqrt(zoom)}
                  fill="none"
                  stroke={theme.palette.success.main}
                  strokeWidth={1.6 / Math.sqrt(zoom)}
                  style={{
                    transformOrigin: '0px 0px',
                    animation: 'wrtpulsePulseRing 2.2s ease-out infinite',
                  }}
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

          {/* Remote Destination Markers (clustered by location so co-located IPs are all accessible) */}
          {mapClusters.map((cl, clIdx) => {
            const isActive = cl.activeCount > 0;
            const isSel =
              selectedClusterKey === cl.key ||
              cl.connections.some((c) => selectedIP === c.remote_ip);
            const fill = isActive ? theme.palette.primary.main : theme.palette.text.disabled;
            const stroke = isActive ? theme.palette.background.paper : theme.palette.divider;
            const opacity = isActive ? 0.92 : Math.max(0.22, 0.72 * (1 - cl.minFadeProgress * 0.75));
            const radius = Math.min(11, Math.max(4.8, 4.2 + Math.sqrt(cl.totalFlows) * 1.2)) / Math.sqrt(zoom);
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
                  if (selectedClusterKey === cl.key) {
                    setSelectedClusterKey(null);
                    setSelectedIP(null);
                  } else {
                    setSelectedClusterKey(cl.key);
                    setSelectedIP(cl.connections.length === 1 ? cl.connections[0].remote_ip : null);
                  }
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
                      animation: `wrtpulsePulseRing 2.6s ease-out ${((clIdx * 0.27) % 2.2).toFixed(2)}s infinite`,
                    }}
                  />
                )}
                {isActive && (
                  <circle
                    r={radius + 4 / Math.sqrt(zoom)}
                    fill={isSel ? theme.palette.secondary.main : fill}
                    opacity={isSel ? 0.42 : 0.22}
                  />
                )}
                <circle
                  r={isSel ? radius + 1.8 / Math.sqrt(zoom) : radius}
                  fill={isSel ? theme.palette.secondary.main : fill}
                  stroke={stroke}
                  strokeWidth={1.3 / Math.sqrt(zoom)}
                  opacity={isSel ? 1 : opacity}
                />
                {cl.connections.length > 1 && (
                  <text
                    textAnchor="middle"
                    dominantBaseline="central"
                    fontSize={7.5 / Math.sqrt(zoom)}
                    fontWeight={700}
                    fill="#fff"
                    style={{ pointerEvents: 'none', userSelect: 'none' }}
                  >
                    {cl.connections.length}
                  </text>
                )}
                <title>
                  {`${cl.label} (${cl.connections.length} ${cl.connections.length === 1 ? 'host' : 'hosts'} — click to inspect)`}
                </title>
              </g>
            );
          })}
        </g>
      </svg>

      {/* Bottom-left live flow legend */}
      {animateFlows && (
        <Paper
          elevation={2}
          sx={{
            position: 'absolute',
            bottom: 10,
            left: 10,
            px: 1.25,
            py: 0.5,
            borderRadius: 999,
            display: 'flex',
            alignItems: 'center',
            gap: 1.25,
            flexWrap: 'wrap',
            bgcolor: theme.palette.mode === 'dark' ? 'rgba(15, 23, 42, 0.85)' : 'rgba(255, 255, 255, 0.88)',
            backdropFilter: 'blur(6px)',
            border: 1,
            borderColor: 'divider',
            pointerEvents: 'none',
          }}
        >
          {homePt ? (
            <>
              <Stack direction="row" spacing={0.5} alignItems="center">
                <Box sx={{ width: 8, height: 8, borderRadius: '50%', bgcolor: inboundColor }} />
                <Typography variant="caption" fontSize={11}>
                  Inbound (Dest → Home)
                </Typography>
              </Stack>
              <Stack direction="row" spacing={0.5} alignItems="center">
                <Box sx={{ width: 8, height: 8, borderRadius: '50%', bgcolor: outboundColor }} />
                <Typography variant="caption" fontSize={11}>
                  Outbound (Home → Dest)
                </Typography>
              </Stack>
            </>
          ) : (
            <Typography variant="caption" fontSize={11} color="text.secondary">
              Set Home Location in Settings → Metrics &amp; GeoIP to animate origin-to-destination arcs
            </Typography>
          )}
        </Paper>
      )}
    </Box>
  );

  const renderMapControls = (expanded: boolean) => (
    <Stack direction="row" spacing={0.75} alignItems="center" flexWrap="wrap" useFlexGap>
      <FormControlLabel
        sx={{ mr: 0.5, ml: 0 }}
        control={
          <Switch
            size="small"
            checked={animateFlows}
            onChange={(_, checked) => toggleAnimateFlows(checked)}
          />
        }
        label={
          <Stack direction="row" spacing={0.4} alignItems="center">
            <AutoAwesomeOutlinedIcon sx={{ fontSize: 15, color: animateFlows ? 'primary.main' : 'text.secondary' }} />
            <Typography variant="caption" fontWeight={600}>
              Animate Flows
            </Typography>
          </Stack>
        }
      />
      {zoom > 1 && (
        <Typography variant="caption" color="text.secondary" sx={{ mr: 0.25 }}>
          {zoom.toFixed(1)}x · drag to pan
        </Typography>
      )}
      <Tooltip title="Zoom in">
        <IconButton size="small" onClick={() => applyZoom(zoom + 0.5)} aria-label="Zoom in">
          <ZoomInIcon fontSize="small" />
        </IconButton>
      </Tooltip>
      <Tooltip title="Zoom out">
        <IconButton size="small" onClick={() => applyZoom(zoom - 0.5)} aria-label="Zoom out">
          <ZoomOutIcon fontSize="small" />
        </IconButton>
      </Tooltip>
      <Tooltip title="Reset zoom and pan">
        <IconButton
          size="small"
          aria-label="Reset zoom and pan"
          onClick={() => {
            setZoom(1);
            setPan({ x: 0, y: 0 });
          }}
        >
          <CenterFocusStrongIcon fontSize="small" />
        </IconButton>
      </Tooltip>
      <Tooltip title={expanded ? 'Exit expanded map (Esc)' : 'Expand map to full screen'}>
        <IconButton
          size="small"
          color={expanded ? 'primary' : 'default'}
          onClick={() => setMapExpanded((v) => !v)}
          aria-label={expanded ? 'Exit expanded map' : 'Expand map'}
        >
          {expanded ? <CloseFullscreenIcon fontSize="small" /> : <OpenInFullIcon fontSize="small" />}
        </IconButton>
      </Tooltip>
    </Stack>
  );

  return (
    <Stack spacing={2.5}>
      <Stack
        direction={{ xs: 'column', sm: 'row' }}
        alignItems={{ xs: 'flex-start', sm: 'center' }}
        justifyContent="space-between"
        spacing={1.5}
      >
        <Box>
          <Typography variant="h5" fontWeight={700} sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
            <PublicOutlinedIcon color="primary" />
            Live External Connections
          </Typography>
          <Typography variant="body2" color="text.secondary">
            On-demand gateway conntrack view — polling runs only while this page is open. Closing connections fade smoothly to gray over {snapshot?.fade_ttl_sec ?? 120}s.
          </Typography>
        </Box>
        <Stack direction="row" spacing={1} alignItems="center">
          <Chip size="small" color="primary" label={`${snapshot?.active_count ?? 0} Active`} />
          <Chip size="small" variant="outlined" label={`${snapshot?.fading_count ?? 0} Fading`} />
          <Tooltip title={paused ? 'Resume live stream' : 'Pause live stream'}>
            <IconButton onClick={() => setPaused((p) => !p)} size="small">
              {paused ? <PlayArrowOutlinedIcon /> : <PauseOutlinedIcon />}
            </IconButton>
          </Tooltip>
        </Stack>
      </Stack>

      {error && (
        <Alert severity="error" onClose={() => setError(null)}>
          {error}
        </Alert>
      )}
      {snapshot?.notice && <Alert severity="warning">{snapshot.notice}</Alert>}

      {/* OFFLINE VECTOR WORLD MAP */}
      <Card variant="outlined">
        <CardContent>
          <Stack
            direction={{ xs: 'column', sm: 'row' }}
            alignItems={{ xs: 'flex-start', sm: 'center' }}
            justifyContent="space-between"
            spacing={1}
            sx={{ mb: 1.25 }}
          >
            <Stack direction="row" spacing={1} alignItems="center">
              <Typography variant="subtitle1" fontWeight={600}>
                Offline World Map
              </Typography>
              {geoLoaded ? (
                <Chip size="small" color="success" variant="outlined" label={snapshot?.geoip_status.city_type || 'Local .mmdb'} />
              ) : (
                <Chip size="small" color="warning" variant="outlined" label="GeoIP .mmdb not installed" />
              )}
            </Stack>
            {geoLoaded && renderMapControls(false)}
          </Stack>

          {!geoLoaded ? (
            <Alert
              severity="info"
              action={
                canEdit ? (
                  <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
                    <Button
                      size="small"
                      variant="contained"
                      startIcon={<CloudDownloadOutlinedIcon />}
                      onClick={() => setGeoConfirmOpen(true)}
                      disabled={updatingGeo}
                    >
                      Download Free DB-IP Lite
                    </Button>
                    <Button
                      size="small"
                      variant="outlined"
                      component="label"
                      startIcon={<UploadFileOutlinedIcon />}
                      disabled={updatingGeo}
                    >
                      Upload .mmdb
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
                ) : undefined
              }
            >
              No offline GeoIP <code>.mmdb</code> file is installed in <code>/data/geoip/</code> yet. The External Connections List below still works fully — download the free account-less DB-IP Lite database or upload your own MaxMind/DB-IP <code>.mmdb</code> to plot locations on the offline world map.
            </Alert>
          ) : mapExpanded ? (
            <Box sx={{ py: 5, textAlign: 'center', borderRadius: 2, border: 1, borderColor: 'divider', bgcolor: 'action.hover' }}>
              <Typography variant="body2" color="text.secondary">
                World map is expanded to full screen.
              </Typography>
            </Box>
          ) : (
            renderMapCanvas(false)
          )}

          {/* Selected Map Point Detail Panel */}
          {selectedDetails && (
            <Paper variant="outlined" sx={{ mt: 1.5, p: 1.5, borderColor: 'secondary.main' }}>
              <Stack direction="row" alignItems="center" justifyContent="space-between" sx={{ mb: 1 }}>
                <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap" useFlexGap>
                  <Typography variant="subtitle2" fontWeight={700}>
                    {selectedDetails.title}
                  </Typography>
                  <Chip
                    size="small"
                    color="secondary"
                    variant="outlined"
                    label={`${selectedDetails.connections.length} ${selectedDetails.connections.length === 1 ? 'connection' : 'connections'}`}
                  />
                </Stack>
                <IconButton
                  size="small"
                  aria-label="Close selected connection details"
                  onClick={() => {
                    setSelectedClusterKey(null);
                    setSelectedIP(null);
                  }}
                >
                  <CloseIcon fontSize="small" />
                </IconButton>
              </Stack>
              <Stack divider={<Divider flexItem />} spacing={1}>
                {selectedDetails.connections.map((c) => {
                  const isFading = c.state === 'fading';
                  return (
                    <Stack
                      key={c.remote_ip}
                      direction={{ xs: 'column', md: 'row' }}
                      spacing={1.25}
                      alignItems={{ xs: 'flex-start', md: 'center' }}
                      justifyContent="space-between"
                      sx={{
                        opacity: isFading ? 0.72 : 1,
                        filter: isFading ? 'grayscale(70%)' : 'none',
                      }}
                    >
                      <Box sx={{ minWidth: 0 }}>
                        <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap" useFlexGap>
                          <Chip
                            size="small"
                            label={isFading ? `closed ${c.closed_ago_sec ?? 0}s ago` : 'Active'}
                            color={isFading ? 'default' : 'success'}
                            variant={isFading ? 'outlined' : 'filled'}
                          />
                          <Typography variant="body2" fontWeight={600}>
                            {c.hostname || c.remote_ip}
                          </Typography>
                          {c.hostname && (
                            <Typography variant="caption" fontFamily="monospace" color="text.secondary">
                              ({c.remote_ip})
                            </Typography>
                          )}
                        </Stack>
                        <Typography variant="caption" color="text.secondary" display="block" sx={{ mt: 0.25 }}>
                          {c.as_org ? `${c.asn ? `AS${c.asn} · ` : ''}${c.as_org} · ` : ''}
                          {c.protocols.join('/')}
                          {c.ports.length > 0 ? ` :${c.ports.slice(0, 6).join(',')}` : ''}
                          {` · ${c.flow_count} ${c.flow_count === 1 ? 'flow' : 'flows'}`}
                          {c.rx_bytes + c.tx_bytes > 0
                            ? ` · ${formatBytes(c.rx_bytes + c.tx_bytes)}${c.rx_bps + c.tx_bps > 0 ? ` (${formatBps(c.rx_bps + c.tx_bps)})` : ''}`
                            : ''}
                        </Typography>
                      </Box>
                      <Stack direction="row" spacing={0.5} flexWrap="wrap" useFlexGap>
                        {c.source_devices.map((d) => (
                          <Chip
                            key={d.ip}
                            size="small"
                            label={`${d.display_name} (${d.ip})`}
                            variant="outlined"
                            onClick={() => navigate(`/devices?q=${encodeURIComponent(d.ip)}`)}
                          />
                        ))}
                      </Stack>
                    </Stack>
                  );
                })}
              </Stack>
            </Paper>
          )}
        </CardContent>
      </Card>

      {/* SYNCHRONIZED FILTERABLE LIST VIEW */}
      <Card variant="outlined">
        <CardContent>
          <Stack
            direction={{ xs: 'column', sm: 'row' }}
            spacing={1.5}
            alignItems={{ xs: 'stretch', sm: 'center' }}
            justifyContent="space-between"
            sx={{ mb: 1.5 }}
          >
            <TextField
              size="small"
              label="Filter by IP, hostname, country, ASN, or internal device"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              sx={{ minWidth: { sm: 340 } }}
            />
            <ToggleButtonGroup
              size="small"
              exclusive
              value={stateFilter}
              onChange={(_, v: 'all' | 'active' | 'fading' | null) => v && setStateFilter(v)}
            >
              <ToggleButton value="all">All ({snapshot?.connections.length ?? 0})</ToggleButton>
              <ToggleButton value="active">Active ({snapshot?.active_count ?? 0})</ToggleButton>
              <ToggleButton value="fading">Fading ({snapshot?.fading_count ?? 0})</ToggleButton>
            </ToggleButtonGroup>
          </Stack>

          <TableContainer>
            <Table size="small">
              <TableHead>
                <TableRow>
                  <TableCell>Status</TableCell>
                  <TableCell>External Host / IP</TableCell>
                  <TableCell>Location &amp; ASN</TableCell>
                  <TableCell>Proto / Ports</TableCell>
                  <TableCell>Internal Device(s)</TableCell>
                  <TableCell align="right">Flows</TableCell>
                  <TableCell align="right">Traffic</TableCell>
                </TableRow>
              </TableHead>
              <TableBody>
                {filtered.length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={7} align="center" sx={{ py: 3, color: 'text.secondary' }}>
                      {snapshot ? 'No external connections match the current filter.' : 'Connecting to live gateway conntrack stream…'}
                    </TableCell>
                  </TableRow>
                ) : (
                  filtered.map((c) => {
                    const isFading = c.state === 'fading';
                    const isSel = selectedIPSet.has(c.remote_ip);
                    const rowOpacity = isFading ? Math.max(0.32, 0.85 - c.fade_progress * 0.55) : 1;
                    return (
                      <TableRow
                        key={c.remote_ip}
                        hover
                        selected={isSel}
                        onClick={() => {
                          setSelectedClusterKey(null);
                          setSelectedIP((prev) => (prev === c.remote_ip ? null : c.remote_ip));
                        }}
                        sx={{
                          cursor: 'pointer',
                          opacity: rowOpacity,
                          filter: isFading ? `grayscale(${Math.min(100, Math.round(45 + c.fade_progress * 55))}%)` : 'none',
                          transition: 'opacity 0.6s ease, filter 0.6s ease',
                        }}
                      >
                        <TableCell>
                          <Chip
                            size="small"
                            label={isFading ? `closed ${c.closed_ago_sec ?? 0}s ago` : 'Active'}
                            color={isFading ? 'default' : 'success'}
                            variant={isFading ? 'outlined' : 'filled'}
                          />
                        </TableCell>
                        <TableCell>
                          <Typography variant="body2" fontWeight={600}>
                            {c.hostname || c.remote_ip}
                          </Typography>
                          {c.hostname && (
                            <Typography variant="caption" fontFamily="monospace" color="text.secondary" display="block">
                              {c.remote_ip}
                            </Typography>
                          )}
                        </TableCell>
                        <TableCell>
                          <Typography variant="body2">
                            {c.city ? `${c.city}, ` : ''}
                            {c.country_name || c.country_code || '—'}
                          </Typography>
                          {c.as_org && (
                            <Typography variant="caption" color="text.secondary" display="block">
                              {c.asn ? `AS${c.asn} · ` : ''}
                              {c.as_org}
                            </Typography>
                          )}
                        </TableCell>
                        <TableCell sx={{ fontFamily: 'monospace', fontSize: 12 }}>
                          {c.protocols.join('/')}
                          {c.ports.length > 0 ? ` :${c.ports.slice(0, 3).join(',')}${c.ports.length > 3 ? '…' : ''}` : ''}
                        </TableCell>
                        <TableCell onClick={(e) => e.stopPropagation()}>
                          <Stack direction="row" spacing={0.5} flexWrap="wrap" useFlexGap>
                            {c.source_devices.slice(0, 3).map((d) => (
                              <Chip
                                key={d.ip}
                                size="small"
                                label={d.display_name}
                                variant="outlined"
                                onClick={() => navigate(`/devices?q=${encodeURIComponent(d.ip)}`)}
                              />
                            ))}
                            {c.source_devices.length > 3 && (
                              <Chip size="small" label={`+${c.source_devices.length - 3}`} variant="outlined" />
                            )}
                          </Stack>
                        </TableCell>
                        <TableCell align="right">{c.flow_count}</TableCell>
                        <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>
                          {c.rx_bytes + c.tx_bytes > 0 ? (
                            <>
                              <Typography variant="body2">{formatBytes(c.rx_bytes + c.tx_bytes)}</Typography>
                              {c.rx_bps + c.tx_bps > 0 && (
                                <Typography variant="caption" color="text.secondary">
                                  {formatBps(c.rx_bps + c.tx_bps)}
                                </Typography>
                              )}
                            </>
                          ) : (
                            '—'
                          )}
                        </TableCell>
                      </TableRow>
                    );
                  })
                )}
              </TableBody>
            </Table>
          </TableContainer>
        </CardContent>
      </Card>

      {/* Full-Screen Expanded World Map Dialog */}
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
          sx={{
            px: 2,
            py: 1.25,
            borderBottom: 1,
            borderColor: 'divider',
            bgcolor: 'background.paper',
          }}
        >
          <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap" useFlexGap>
            <PublicOutlinedIcon color="primary" fontSize="small" />
            <Typography variant="subtitle1" fontWeight={700}>
              Live External Connections Map
            </Typography>
            <Chip size="small" color="primary" label={`${snapshot?.active_count ?? 0} Active`} />
            <Chip size="small" variant="outlined" label={`${snapshot?.fading_count ?? 0} Fading`} />
            <Tooltip title={paused ? 'Resume live stream' : 'Pause live stream'}>
              <IconButton onClick={() => setPaused((p) => !p)} size="small">
                {paused ? <PlayArrowOutlinedIcon fontSize="small" /> : <PauseOutlinedIcon fontSize="small" />}
              </IconButton>
            </Tooltip>
          </Stack>
          {renderMapControls(true)}
        </Stack>

        <Box sx={{ flex: 1, minHeight: 0, position: 'relative', display: 'flex', flexDirection: 'column' }}>
          {renderMapCanvas(true)}

          {selectedDetails && (
            <Paper
              elevation={6}
              sx={{
                position: 'absolute',
                bottom: 16,
                right: 16,
                width: { xs: 'calc(100% - 32px)', sm: 440 },
                maxHeight: '42vh',
                overflowY: 'auto',
                p: 1.5,
                border: 1,
                borderColor: 'secondary.main',
                zIndex: 4,
              }}
            >
              <Stack direction="row" alignItems="center" justifyContent="space-between" sx={{ mb: 1 }}>
                <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap" useFlexGap>
                  <Typography variant="subtitle2" fontWeight={700}>
                    {selectedDetails.title}
                  </Typography>
                  <Chip
                    size="small"
                    color="secondary"
                    variant="outlined"
                    label={`${selectedDetails.connections.length} ${selectedDetails.connections.length === 1 ? 'connection' : 'connections'}`}
                  />
                </Stack>
                <IconButton
                  size="small"
                  aria-label="Close selected connection details"
                  onClick={() => {
                    setSelectedClusterKey(null);
                    setSelectedIP(null);
                  }}
                >
                  <CloseIcon fontSize="small" />
                </IconButton>
              </Stack>
              <Stack divider={<Divider flexItem />} spacing={1}>
                {selectedDetails.connections.map((c) => (
                  <Stack key={c.remote_ip} spacing={0.5} sx={{ opacity: c.state === 'fading' ? 0.72 : 1 }}>
                    <Stack direction="row" alignItems="center" justifyContent="space-between" spacing={1}>
                      <Typography variant="body2" fontFamily="monospace" fontWeight={700} noWrap>
                        {c.hostname || c.remote_ip}
                      </Typography>
                      <Typography variant="caption" color="text.secondary" sx={{ whiteSpace: 'nowrap' }}>
                        {formatBytes(c.rx_bytes + c.tx_bytes)}
                        {c.rx_bps + c.tx_bps > 0 ? ` · ${formatBps(c.rx_bps + c.tx_bps)}` : ''}
                      </Typography>
                    </Stack>
                    {(c.hostname || c.as_org) && (
                      <Typography variant="caption" color="text.secondary" noWrap>
                        {[c.hostname ? c.remote_ip : '', c.as_org].filter(Boolean).join(' · ')}
                      </Typography>
                    )}
                    {c.source_devices.length > 0 && (
                      <Stack direction="row" spacing={0.5} flexWrap="wrap" useFlexGap>
                        {c.source_devices.slice(0, 4).map((d) => (
                          <Chip
                            key={d.ip}
                            size="small"
                            label={d.display_name}
                            variant="outlined"
                            sx={{ height: 20, fontSize: 11 }}
                            onClick={() => {
                              setMapExpanded(false);
                              navigate(`/devices?q=${encodeURIComponent(d.ip)}`);
                            }}
                          />
                        ))}
                      </Stack>
                    )}
                  </Stack>
                ))}
              </Stack>
            </Paper>
          )}
        </Box>
      </Dialog>

      {/* Explicit Opt-In Free DB-IP Lite Download Confirmation Dialog */}
      <Dialog open={geoConfirmOpen} onClose={() => !updatingGeo && setGeoConfirmOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>Download Free Offline GeoIP Database (DB-IP Lite)</DialogTitle>
        <DialogContent>
          <Typography variant="body2" sx={{ mt: 0.5 }}>
            This will download the free, account-less <strong>DB-IP City Lite</strong> (and ASN Lite) <code>.mmdb.gz</code> database into <code>/data/geoip/</code> and hot-reload it immediately. All IP lookups remain 100% offline afterward — no destination IPs are ever sent externally.
          </Typography>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setGeoConfirmOpen(false)} disabled={updatingGeo}>
            Cancel
          </Button>
          <Button variant="contained" onClick={handleDownloadFreeGeoIP} disabled={updatingGeo}>
            {updatingGeo ? 'Downloading…' : 'Confirm & Download'}
          </Button>
        </DialogActions>
      </Dialog>
    </Stack>
  );
}
