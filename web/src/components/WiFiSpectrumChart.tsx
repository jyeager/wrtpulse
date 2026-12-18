import { useMemo, useState } from 'react';
import {
  Box,
  Button,
  Card,
  CardContent,
  Chip,
  CircularProgress,
  FormControl,
  InputLabel,
  MenuItem,
  Select,
  Stack,
  ToggleButton,
  ToggleButtonGroup,
  Typography,
  useTheme,
} from '@mui/material';
import RadarIcon from '@mui/icons-material/Radar';
import type { WiFiNeighborAP, WiFiRadioHealthSummary } from '../api/client';

interface WiFiSpectrumChartProps {
  radios: WiFiRadioHealthSummary[];
  neighbors: WiFiNeighborAP[];
  ownAPSignals: WiFiNeighborAP[];
  lastScanAt?: string;
  canEdit: boolean;
  scanning: boolean;
  onScanNeighbors: () => void;
}

interface SpectrumItem {
  id: string;
  label: string;
  sublabel: string;
  isOwn: boolean;
  band: '2.4' | '5';
  channel: number;
  widthMHz: number;
  signalDBm: number;
  bssid?: string;
  seenBy: string[];
  color: string;
}

const OWN_COLORS = ['#1976d2', '#2e7d32', '#7b1fa2', '#00838f', '#c62828', '#ef6c00'];
const NB_COLORS = ['#d84315', '#f9a825', '#00897b', '#5e35b1', '#ad1457', '#6d4c41', '#455a64', '#0277bd'];

const CHANNELS_24 = [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13];
const CHANNELS_5 = [36, 40, 44, 48, 52, 56, 60, 64, 100, 104, 108, 112, 116, 120, 124, 128, 132, 136, 140, 144, 149, 153, 157, 161, 165];

function parseWidthMHz(width?: string, band?: '2.4' | '5'): number {
  if (width) {
    const m = width.match(/(\d+)/);
    if (m) {
      const v = Number(m[1]);
      if (v === 20 || v === 40 || v === 80 || v === 160) return v;
    }
  }
  return band === '5' ? 80 : 20;
}

function get5GHzSpan(ch: number, widthMHz: number): [number, number] {
  if (widthMHz >= 80) {
    if (ch >= 36 && ch <= 48) return [36, 48];
    if (ch >= 52 && ch <= 64) return [52, 64];
    if (ch >= 100 && ch <= 112) return [100, 112];
    if (ch >= 116 && ch <= 128) return [116, 128];
    if (ch >= 132 && ch <= 144) return [132, 144];
    if (ch >= 149 && ch <= 161) return [149, 161];
  }
  if (widthMHz === 40) {
    const idx = CHANNELS_5.indexOf(ch);
    if (idx >= 0) {
      const base = idx % 2 === 0 ? idx : Math.max(0, idx - 1);
      return [CHANNELS_5[base], CHANNELS_5[Math.min(CHANNELS_5.length - 1, base + 1)]];
    }
  }
  return [ch, ch];
}

export default function WiFiSpectrumChart({
  radios,
  neighbors,
  ownAPSignals,
  lastScanAt,
  canEdit,
  scanning,
  onScanNeighbors,
}: WiFiSpectrumChartProps) {
  const theme = useTheme();
  const [band, setBand] = useState<'2.4' | '5'>('2.4');
  const [observerFilter, setObserverFilter] = useState<string>('all');
  const [hoveredId, setHoveredId] = useState<string | null>(null);

  const observerNodes = useMemo(() => {
    const map = new Map<string, string>();
    for (const r of radios) {
      if (!r.disabled) map.set(r.node_id, r.node_name);
    }
    for (const nb of neighbors) {
      if (nb.node_id) map.set(nb.node_id, nb.node_name);
    }
    return Array.from(map.entries()).sort((a, b) => a[1].localeCompare(b[1]));
  }, [radios, neighbors]);

  const counts = useMemo(() => {
    const filtered = observerFilter === 'all' ? neighbors : neighbors.filter((n) => n.node_id === observerFilter);
    const b24 = new Set<string>();
    const b5 = new Set<string>();
    for (const nb of filtered) {
      const key = (nb.bssid || `${nb.ssid}-${nb.channel}`).toLowerCase();
      if (nb.channel >= 1 && nb.channel <= 14) b24.add(key);
      else if (nb.channel >= 36 && nb.channel <= 165) b5.add(key);
    }
    return { n24: b24.size, n5: b5.size };
  }, [neighbors, observerFilter]);

  const items = useMemo<SpectrumItem[]>(() => {
    const out: SpectrumItem[] = [];

    // 1. Your own OpenWRT radios on the selected band
    const peerPeakByNodeBand = new Map<string, number>();
    for (const p of ownAPSignals) {
      const key = `${p.peer_node_id || ''}|${p.band}`;
      const prev = peerPeakByNodeBand.get(key);
      if (prev === undefined || p.signal_dbm > prev) {
        peerPeakByNodeBand.set(key, p.signal_dbm);
      }
    }

    let ownIdx = 0;
    for (const r of radios) {
      if (r.disabled) continue;
      const is24 = r.band.startsWith('2.4');
      const is5 = r.band.startsWith('5');
      if ((band === '2.4' && !is24) || (band === '5' && !is5)) continue;
      const ch = Number.parseInt(r.channel.replace(/['"]/g, ''), 10);
      if (!Number.isFinite(ch) || ch <= 0) continue;

      // If filtering by observer AP, still show that observer AP plus any peer APs it heard
      const peakHeard = peerPeakByNodeBand.get(`${r.node_id}|${r.band}`);
      const displaySignal =
        observerFilter !== 'all' && r.node_id !== observerFilter
          ? ownAPSignals.find((p) => p.node_id === observerFilter && p.peer_node_id === r.node_id && p.band === r.band)?.signal_dbm ?? -42
          : peakHeard !== undefined && observerFilter === 'all'
            ? Math.max(-44, Math.min(-32, peakHeard + 16))
            : -36;

      out.push({
        id: `own-${r.node_id}-${r.radio_name}`,
        label: r.node_name,
        sublabel: `${r.radio_name}${r.is_mesh ? ` · Mesh ${r.mesh_id || ''}` : ''}`,
        isOwn: true,
        band,
        channel: ch,
        widthMHz: parseWidthMHz(r.channel_width, band),
        signalDBm: displaySignal,
        seenBy: [r.node_name],
        color: OWN_COLORS[ownIdx % OWN_COLORS.length],
      });
      ownIdx++;
    }

    // 2. External neighboring APs deduplicated by BSSID (strongest RSSI kept)
    const filteredNbs = observerFilter === 'all' ? neighbors : neighbors.filter((n) => n.node_id === observerFilter);
    const byBssid = new Map<string, { nb: WiFiNeighborAP; seenBy: Set<string> }>();
    for (const nb of filteredNbs) {
      if (band === '2.4' && (nb.channel < 1 || nb.channel > 14)) continue;
      if (band === '5' && (nb.channel < 36 || nb.channel > 165)) continue;
      const key = (nb.bssid || `${nb.ssid}-${nb.channel}`).toLowerCase();
      const existing = byBssid.get(key);
      if (!existing) {
        byBssid.set(key, { nb, seenBy: new Set([nb.node_name]) });
      } else {
        existing.seenBy.add(nb.node_name);
        if (nb.signal_dbm > existing.nb.signal_dbm) {
          existing.nb = nb;
        }
      }
    }

    const sortedNbs = Array.from(byBssid.values()).sort((a, b) => b.nb.signal_dbm - a.nb.signal_dbm);
    sortedNbs.forEach(({ nb, seenBy }, idx) => {
      out.push({
        id: `nb-${nb.bssid || idx}`,
        label: nb.ssid || '(Hidden)',
        sublabel: nb.bssid || 'External AP',
        isOwn: false,
        band,
        channel: nb.channel,
        widthMHz: 20,
        signalDBm: Math.max(-99, Math.min(-25, nb.signal_dbm)),
        bssid: nb.bssid,
        seenBy: Array.from(seenBy),
        color: NB_COLORS[idx % NB_COLORS.length],
      });
    });

    return out;
  }, [radios, neighbors, ownAPSignals, band, observerFilter]);

  const hovered = useMemo(() => items.find((i) => i.id === hoveredId) ?? null, [items, hoveredId]);

  // SVG geometry
  const width = 920;
  const height = 270;
  const padL = 50;
  const padR = 24;
  const padT = 26;
  const padB = 34;
  const plotW = width - padL - padR;
  const plotH = height - padT - padB;

  const minDBm = -100;
  const maxDBm = -25;
  const yForDBm = (dbm: number) => {
    const clamped = Math.max(minDBm, Math.min(maxDBm, dbm));
    const ratio = (clamped - minDBm) / (maxDBm - minDBm);
    return padT + plotH * (1 - ratio);
  };

  const xForChannel = (ch: number): number => {
    if (band === '2.4') {
      // Channels -1 .. 15 so channel 1 and 13 domes don't clip
      const minCh = -1;
      const maxCh = 15;
      return padL + ((ch - minCh) / (maxCh - minCh)) * plotW;
    }
    // 5 GHz: map discrete channel indices evenly across plot width
    const idx = CHANNELS_5.indexOf(ch);
    const pos = idx >= 0 ? idx : 0;
    return padL + ((pos + 0.75) / (CHANNELS_5.length + 0.5)) * plotW;
  };

  const buildDomePath = (item: SpectrumItem): { d: string; peakX: number; peakY: number } => {
    const baseY = padT + plotH;
    const peakY = yForDBm(item.signalDBm);

    let xLeft: number;
    let xRight: number;
    if (band === '2.4') {
      const halfSpan = item.widthMHz >= 40 ? 4.0 : 2.1;
      xLeft = xForChannel(item.channel - halfSpan);
      xRight = xForChannel(item.channel + halfSpan);
    } else {
      const [cStart, cEnd] = get5GHzSpan(item.channel, item.widthMHz);
      const step = plotW / (CHANNELS_5.length + 0.5);
      xLeft = xForChannel(cStart) - step * 0.45;
      xRight = xForChannel(cEnd) + step * 0.45;
    }
    const peakX = (xLeft + xRight) / 2;
    const shoulder = Math.min(18, (xRight - xLeft) * 0.18);

    // Smooth Wi-Fi analyzer trapezoid dome
    const d = [
      `M ${xLeft.toFixed(1)} ${baseY.toFixed(1)}`,
      `Q ${(xLeft + shoulder * 0.4).toFixed(1)} ${peakY.toFixed(1)} ${(xLeft + shoulder).toFixed(1)} ${peakY.toFixed(1)}`,
      `L ${(xRight - shoulder).toFixed(1)} ${peakY.toFixed(1)}`,
      `Q ${(xRight - shoulder * 0.4).toFixed(1)} ${peakY.toFixed(1)} ${xRight.toFixed(1)} ${baseY.toFixed(1)}`,
      'Z',
    ].join(' ');

    return { d, peakX, peakY };
  };

  const gridLevels = [-30, -45, -60, -75, -90, -100];
  const gridStroke = theme.palette.mode === 'dark' ? 'rgba(255,255,255,0.1)' : 'rgba(0,0,0,0.09)';
  const axisText = theme.palette.text.secondary;

  return (
    <Card variant="outlined">
      <CardContent>
        <Stack
          direction={{ xs: 'column', md: 'row' }}
          justifyContent="space-between"
          alignItems={{ xs: 'flex-start', md: 'center' }}
          spacing={1.5}
          sx={{ mb: 1.5 }}
        >
          <Box>
            <Typography variant="subtitle1" fontWeight={700}>
              RF Channel Spectrum &amp; Neighbor Overlap
            </Typography>
            <Typography variant="caption" color="text.secondary">
              Solid domes = your OpenWRT APs · Dashed domes = external neighboring APs
              {lastScanAt ? ` · Last scanned ${new Date(lastScanAt).toLocaleTimeString()}` : ' · Run a Neighbor Scan to overlay external APs'}
            </Typography>
          </Box>

          <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap" useFlexGap>
            <ToggleButtonGroup size="small" exclusive value={band} onChange={(_, v) => v && setBand(v)}>
              <ToggleButton value="2.4">
                2.4 GHz{counts.n24 > 0 ? ` (${counts.n24})` : ''}
              </ToggleButton>
              <ToggleButton value="5">
                5 GHz{counts.n5 > 0 ? ` (${counts.n5})` : ''}
              </ToggleButton>
            </ToggleButtonGroup>

            {observerNodes.length > 1 && (
              <FormControl size="small" sx={{ minWidth: 150 }}>
                <InputLabel id="spectrum-observer-label">Observer AP</InputLabel>
                <Select
                  labelId="spectrum-observer-label"
                  label="Observer AP"
                  value={observerFilter}
                  onChange={(e) => setObserverFilter(e.target.value)}
                >
                  <MenuItem value="all">All APs</MenuItem>
                  {observerNodes.map(([id, name]) => (
                    <MenuItem key={id} value={id}>
                      {name}
                    </MenuItem>
                  ))}
                </Select>
              </FormControl>
            )}

            {canEdit && neighbors.length === 0 && (
              <Button
                size="small"
                variant="outlined"
                startIcon={scanning ? <CircularProgress size={13} /> : <RadarIcon />}
                disabled={scanning}
                onClick={onScanNeighbors}
              >
                {scanning ? 'Scanning…' : 'Scan Neighbors'}
              </Button>
            )}
          </Stack>
        </Stack>

        <Box sx={{ width: '100%', overflowX: 'auto' }}>
          <svg
            viewBox={`0 0 ${width} ${height}`}
            style={{ width: '100%', minWidth: 640, height: 'auto', display: 'block' }}
            role="img"
            aria-label={`Wi-Fi ${band} GHz channel spectrum graph`}
          >
            {/* Horizontal dBm gridlines */}
            {gridLevels.map((dbm) => {
              const y = yForDBm(dbm);
              return (
                <g key={dbm}>
                  <line x1={padL} y1={y} x2={width - padR} y2={y} stroke={gridStroke} strokeWidth={1} />
                  <text x={padL - 8} y={y + 4} textAnchor="end" fontSize={10.5} fill={axisText} fontFamily="monospace">
                    {dbm}
                  </text>
                </g>
              );
            })}

            {/* Y-axis label */}
            <text
              x={13}
              y={padT + plotH / 2}
              textAnchor="middle"
              fontSize={10}
              fill={axisText}
              transform={`rotate(-90 13 ${padT + plotH / 2})`}
            >
              Signal (dBm)
            </text>

            {/* X-axis channel ticks */}
            {(band === '2.4' ? CHANNELS_24 : CHANNELS_5).map((ch) => {
              const x = xForChannel(ch);
              const highlight = band === '2.4' && (ch === 1 || ch === 6 || ch === 11);
              return (
                <g key={ch}>
                  <line
                    x1={x}
                    y1={padT}
                    x2={x}
                    y2={padT + plotH}
                    stroke={gridStroke}
                    strokeWidth={highlight ? 1.2 : 0.7}
                    strokeDasharray={highlight ? undefined : '2 3'}
                  />
                  <text
                    x={x}
                    y={padT + plotH + 16}
                    textAnchor="middle"
                    fontSize={band === '5' ? 9.5 : 10.5}
                    fontWeight={highlight ? 700 : 400}
                    fill={highlight ? theme.palette.text.primary : axisText}
                    fontFamily="monospace"
                  >
                    {ch}
                  </text>
                </g>
              );
            })}

            {/* External Neighbor Domes (drawn first so Own APs stay crisp on top) */}
            {items
              .filter((i) => !i.isOwn)
              .map((item) => {
                const { d, peakX, peakY } = buildDomePath(item);
                const isHover = hoveredId === item.id;
                const dimmed = hoveredId !== null && !isHover;
                return (
                  <g
                    key={item.id}
                    style={{ cursor: 'pointer', transition: 'opacity 120ms ease' }}
                    opacity={dimmed ? 0.22 : 1}
                    onMouseEnter={() => setHoveredId(item.id)}
                    onMouseLeave={() => setHoveredId(null)}
                  >
                    <path
                      d={d}
                      fill={item.color}
                      fillOpacity={isHover ? 0.34 : 0.14}
                      stroke={item.color}
                      strokeWidth={isHover ? 2.4 : 1.5}
                      strokeDasharray="5 3"
                    />
                    {(isHover || item.signalDBm >= -68) && (
                      <text
                        x={peakX}
                        y={Math.max(padT + 10, peakY - 5)}
                        textAnchor="middle"
                        fontSize={10}
                        fontWeight={isHover ? 700 : 500}
                        fill={item.color}
                      >
                        {item.label.slice(0, 18)}
                      </text>
                    )}
                  </g>
                );
              })}

            {/* Your Own OpenWRT AP Domes */}
            {items
              .filter((i) => i.isOwn)
              .map((item, idx) => {
                const { d, peakX, peakY } = buildDomePath(item);
                const isHover = hoveredId === item.id;
                const dimmed = hoveredId !== null && !isHover;
                // Slightly stagger labels when two of your APs share a channel
                const labelY = Math.max(padT - 6, peakY - 6 - (idx % 2) * 11);
                return (
                  <g
                    key={item.id}
                    style={{ cursor: 'pointer', transition: 'opacity 120ms ease' }}
                    opacity={dimmed ? 0.3 : 1}
                    onMouseEnter={() => setHoveredId(item.id)}
                    onMouseLeave={() => setHoveredId(null)}
                  >
                    <path
                      d={d}
                      fill={item.color}
                      fillOpacity={isHover ? 0.34 : 0.2}
                      stroke={item.color}
                      strokeWidth={isHover ? 3.2 : 2.4}
                    />
                    <text
                      x={peakX}
                      y={labelY}
                      textAnchor="middle"
                      fontSize={10.5}
                      fontWeight={700}
                      fill={item.color}
                    >
                      {item.label}
                    </text>
                  </g>
                );
              })}
          </svg>
        </Box>

        {/* Interactive Hover Inspector Bar */}
        <Box
          sx={{
            mt: 1,
            px: 1.5,
            py: 0.75,
            borderRadius: 1.5,
            bgcolor: theme.palette.mode === 'dark' ? 'rgba(255,255,255,0.04)' : 'rgba(0,0,0,0.03)',
            minHeight: 34,
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            flexWrap: 'wrap',
            gap: 1,
          }}
        >
          {hovered ? (
            <>
              <Stack direction="row" spacing={1} alignItems="center" flexWrap="wrap" useFlexGap>
                <Chip
                  size="small"
                  label={hovered.isOwn ? 'Your AP' : 'Neighbor AP'}
                  sx={{
                    height: 20,
                    fontSize: 10.5,
                    fontWeight: 700,
                    bgcolor: hovered.color,
                    color: '#fff',
                  }}
                />
                <Typography variant="body2" fontWeight={700}>
                  {hovered.label}
                </Typography>
                <Typography variant="caption" color="text.secondary" fontFamily="monospace">
                  {hovered.sublabel}
                </Typography>
              </Stack>
              <Stack direction="row" spacing={1.5} alignItems="center" flexWrap="wrap" useFlexGap>
                <Typography variant="caption" fontFamily="monospace">
                  Ch {hovered.channel} ({hovered.widthMHz} MHz)
                </Typography>
                {!hovered.isOwn && (
                  <Typography variant="caption" fontFamily="monospace" fontWeight={700}>
                    {hovered.signalDBm} dBm
                  </Typography>
                )}
                {!hovered.isOwn && hovered.seenBy.length > 0 && (
                  <Typography variant="caption" color="text.secondary">
                    Seen by: {hovered.seenBy.join(', ')}
                  </Typography>
                )}
              </Stack>
            </>
          ) : (
            <Typography variant="caption" color="text.secondary">
              Hover any channel curve above to inspect SSID, BSSID, channel width, and measured signal strength.
            </Typography>
          )}
        </Box>
      </CardContent>
    </Card>
  );
}
