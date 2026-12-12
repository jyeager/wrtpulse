import { useEffect, useMemo, useRef, useState } from 'react';
import { Box, Paper, Stack, Typography, useTheme } from '@mui/material';

export interface TimeSeriesLine {
  key: string;
  label: string;
  color: string;
  values: number[];
}

export interface TimeSeriesChartProps {
  timestamps: string[];
  series: TimeSeriesLine[];
  height?: number;
  minMaxY?: number;
  fixedMaxY?: number;
  formatY: (value: number) => string;
  formatTooltipValue?: (value: number, seriesKey: string) => string;
  range?: string;
  emptyMessage?: string;
  /** Optional explicit X-axis time domain in epoch ms (used to sync multiple charts). */
  domainStartMs?: number;
  domainEndMs?: number;
  /** Optional externally synchronized hover timestamp in epoch ms. */
  hoverTimeMs?: number | null;
  onHoverTimeChange?: (ms: number | null) => void;
  /** Optional click-and-drag brush zoom callback. */
  onBrushZoom?: (startMs: number, endMs: number) => void;
  /** Minimum allowed brush zoom span in ms (defaults to 30s). */
  minBrushSpanMs?: number;
}

function formatAxisTime(ms: number, spanMs: number): string {
  const d = new Date(ms);
  if (Number.isNaN(d.getTime())) return '';
  if (spanMs > 36 * 3600 * 1000) {
    return d.toLocaleDateString(undefined, { month: 'short', day: 'numeric' });
  }
  if (spanMs <= 20 * 60 * 1000) {
    return d.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit', second: '2-digit' });
  }
  return d.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' });
}

function formatTooltipTime(ms: number): string {
  const d = new Date(ms);
  if (Number.isNaN(d.getTime())) return '';
  return d.toLocaleString(undefined, {
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  });
}

export function TimeSeriesChart({
  timestamps,
  series,
  height = 175,
  minMaxY = 1,
  fixedMaxY,
  formatY,
  formatTooltipValue,
  emptyMessage = 'Collecting live samples…',
  domainStartMs,
  domainEndMs,
  hoverTimeMs,
  onHoverTimeChange,
  onBrushZoom,
  minBrushSpanMs = 30_000,
}: TimeSeriesChartProps) {
  const theme = useTheme();
  const containerRef = useRef<HTMLDivElement | null>(null);
  const svgRef = useRef<SVGSVGElement | null>(null);
  const [measuredW, setMeasuredW] = useState(640);
  const [localHoverMs, setLocalHoverMs] = useState<number | null>(null);
  const [brush, setBrush] = useState<{ startX: number; curX: number } | null>(null);

  useEffect(() => {
    const el = containerRef.current;
    if (!el) return;
    const update = () => {
      const w = Math.floor(el.clientWidth - 16);
      if (w > 180) setMeasuredW(w);
    };
    update();
    if (typeof ResizeObserver === 'undefined') return;
    const ro = new ResizeObserver(update);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const svgW = Math.max(280, measuredW);
  const svgH = height;
  const padLeft = 64;
  const padRight = 14;
  const padTop = 12;
  const padBottom = 26;
  const plotW = svgW - padLeft - padRight;
  const plotH = svgH - padTop - padBottom;

  const parsedMs = useMemo(() => timestamps.map((ts) => Date.parse(ts)), [timestamps]);

  const [startMs, endMs] = useMemo(() => {
    if (domainStartMs !== undefined && domainEndMs !== undefined && domainEndMs > domainStartMs) {
      return [domainStartMs, domainEndMs];
    }
    let minT = Infinity;
    let maxT = -Infinity;
    for (const t of parsedMs) {
      if (Number.isFinite(t)) {
        if (t < minT) minT = t;
        if (t > maxT) maxT = t;
      }
    }
    if (!Number.isFinite(minT) || !Number.isFinite(maxT)) return [0, 1];
    if (maxT === minT) return [minT - 30_000, maxT + 30_000];
    return [minT, maxT];
  }, [parsedMs, domainStartMs, domainEndMs]);

  const spanMs = Math.max(1, endMs - startMs);

  // Indices of samples within the visible time domain.
  const visibleIndices = useMemo(() => {
    const out: number[] = [];
    for (let i = 0; i < parsedMs.length; i++) {
      const t = parsedMs[i];
      if (Number.isFinite(t) && t >= startMs && t <= endMs) {
        out.push(i);
      }
    }
    return out;
  }, [parsedMs, startMs, endMs]);

  const maxY = useMemo(() => {
    if (fixedMaxY !== undefined && fixedMaxY > 0) return fixedMaxY;
    let m = minMaxY;
    for (const s of series) {
      for (const idx of visibleIndices) {
        const v = s.values[idx];
        if (Number.isFinite(v) && v > m) m = v;
      }
    }
    return m * 1.1;
  }, [series, visibleIndices, minMaxY, fixedMaxY]);

  const xForMs = (ms: number) => padLeft + ((ms - startMs) / spanMs) * plotW;
  const yFor = (v: number) => padTop + plotH - Math.max(0, Math.min(1, v / maxY)) * plotH;

  const yTicks = [0, 1 / 3, 2 / 3, 1].map((f) => ({
    value: maxY * f,
    y: padTop + plotH * (1 - f),
  }));

  const hasExplicitDomain = domainStartMs !== undefined && domainEndMs !== undefined && domainEndMs > domainStartMs;

  const xTicks = useMemo(() => {
    if (visibleIndices.length === 0 && !hasExplicitDomain) return [] as { ms: number; x: number }[];
    const count = 5;
    const out: { ms: number; x: number }[] = [];
    for (let k = 0; k < count; k++) {
      const ms = startMs + (k / (count - 1)) * spanMs;
      out.push({ ms, x: xForMs(ms) });
    }
    return out;
  }, [visibleIndices.length, hasExplicitDomain, startMs, spanMs, plotW]);

  const clientToSvgX = (svg: SVGSVGElement, clientX: number, clientY: number): number | null => {
    const ctm = svg.getScreenCTM();
    if (!ctm) return null;
    const pt = svg.createSVGPoint();
    pt.x = clientX;
    pt.y = clientY;
    return pt.matrixTransform(ctm.inverse()).x;
  };

  const setHover = (ms: number | null) => {
    if (onHoverTimeChange) {
      onHoverTimeChange(ms);
    } else {
      setLocalHoverMs(ms);
    }
  };

  const effectiveHoverMs = hoverTimeMs !== undefined ? hoverTimeMs : localHoverMs;

  // Snap effectiveHoverMs to nearest visible sample index (only if within a reasonable proximity).
  const activeIdx = useMemo(() => {
    if (effectiveHoverMs === null || visibleIndices.length === 0) return null;
    let best = visibleIndices[0];
    let bestDiff = Math.abs(parsedMs[best] - effectiveHoverMs);
    for (let k = 1; k < visibleIndices.length; k++) {
      const idx = visibleIndices[k];
      const diff = Math.abs(parsedMs[idx] - effectiveHoverMs);
      if (diff < bestDiff) {
        bestDiff = diff;
        best = idx;
      }
    }
    const maxSnapMs = Math.max(spanMs * 0.1, 120_000);
    if (bestDiff > maxSnapMs) return null;
    return best;
  }, [effectiveHoverMs, visibleIndices, parsedMs, spanMs]);

  // Split visible sample indices into contiguous segments so offline gaps render cleanly without diagonal bridges.
  const segments = useMemo(() => {
    if (visibleIndices.length === 0) return [] as number[][];
    const gapThresholdMs =
      spanMs > 7 * 86_400_000 ? 6 * 3_600_000 : spanMs > 2 * 86_400_000 ? 45 * 60_000 : 10 * 60_000;
    const out: number[][] = [];
    let cur: number[] = [visibleIndices[0]];
    for (let k = 1; k < visibleIndices.length; k++) {
      const prevIdx = visibleIndices[k - 1];
      const idx = visibleIndices[k];
      if (parsedMs[idx] - parsedMs[prevIdx] > gapThresholdMs) {
        out.push(cur);
        cur = [idx];
      } else {
        cur.push(idx);
      }
    }
    out.push(cur);
    return out;
  }, [visibleIndices, parsedMs, spanMs]);

  const hoverX = activeIdx !== null ? xForMs(parsedMs[activeIdx]) : 0;
  const tooltipOnLeft = hoverX > padLeft + plotW * 0.58;

  const handlePointerDown = (e: React.PointerEvent<SVGSVGElement>) => {
    if (!onBrushZoom || (!hasExplicitDomain && visibleIndices.length < 2) || e.button !== 0) return;
    const x = clientToSvgX(e.currentTarget, e.clientX, e.clientY);
    if (x === null || x < padLeft || x > svgW - padRight) return;
    e.currentTarget.setPointerCapture(e.pointerId);
    setBrush({ startX: x, curX: x });
  };

  const handlePointerMove = (e: React.PointerEvent<SVGSVGElement>) => {
    if (visibleIndices.length === 0 && !hasExplicitDomain) return;
    const relX = clientToSvgX(e.currentTarget, e.clientX, e.clientY);
    if (relX === null) return;

    if (brush) {
      const clampedX = Math.max(padLeft, Math.min(svgW - padRight, relX));
      setBrush((prev) => (prev ? { ...prev, curX: clampedX } : null));
    }

    if (relX < padLeft - 8 || relX > svgW - padRight + 8) {
      setHover(null);
      return;
    }
    const frac = Math.max(0, Math.min(1, (relX - padLeft) / plotW));
    setHover(startMs + frac * spanMs);
  };

  const handlePointerUp = (e: React.PointerEvent<SVGSVGElement>) => {
    if (!brush) return;
    if (e.currentTarget.hasPointerCapture(e.pointerId)) {
      e.currentTarget.releasePointerCapture(e.pointerId);
    }
    const x1 = Math.min(brush.startX, brush.curX);
    const x2 = Math.max(brush.startX, brush.curX);
    setBrush(null);
    if (onBrushZoom && x2 - x1 >= 10) {
      const f1 = Math.max(0, Math.min(1, (x1 - padLeft) / plotW));
      const f2 = Math.max(0, Math.min(1, (x2 - padLeft) / plotW));
      const newStart = startMs + f1 * spanMs;
      const newEnd = startMs + f2 * spanMs;
      const minSpan = Math.max(10_000, minBrushSpanMs);
      if (newEnd - newStart >= minSpan) {
        onBrushZoom(newStart, newEnd);
      } else {
        const mid = (newStart + newEnd) / 2;
        const clampedStart = Math.max(startMs, Math.min(endMs - minSpan, mid - minSpan / 2));
        onBrushZoom(clampedStart, Math.min(endMs, clampedStart + minSpan));
      }
    }
  };

  return (
    <Box
      ref={containerRef}
      sx={{
        position: 'relative',
        width: '100%',
        bgcolor: 'action.hover',
        borderRadius: 2,
        p: 1,
        userSelect: 'none',
      }}
    >
      <svg
        ref={svgRef}
        viewBox={`0 0 ${svgW} ${svgH}`}
        width="100%"
        height={height}
        style={{ display: 'block', touchAction: 'pan-y', cursor: visibleIndices.length > 0 ? 'crosshair' : 'default' }}
        onPointerDown={handlePointerDown}
        onPointerMove={handlePointerMove}
        onPointerUp={handlePointerUp}
        onPointerCancel={() => setBrush(null)}
        onPointerLeave={() => {
          setHover(null);
          setBrush(null);
        }}
      >
        {/* Horizontal gridlines + Y-axis labels */}
        {yTicks.map((t, i) => (
          <g key={`y-${i}`}>
            <line
              x1={padLeft}
              y1={t.y}
              x2={svgW - padRight}
              y2={t.y}
              stroke={theme.palette.divider}
              strokeWidth={i === 0 ? 1 : 0.75}
              strokeDasharray={i === 0 ? undefined : '3 3'}
            />
            <text
              x={padLeft - 6}
              y={t.y + 3.5}
              textAnchor="end"
              fontSize="10"
              fill={theme.palette.text.secondary}
            >
              {formatY(t.value)}
            </text>
          </g>
        ))}

        {/* Vertical Y-axis spine */}
        <line
          x1={padLeft}
          y1={padTop}
          x2={padLeft}
          y2={padTop + plotH}
          stroke={theme.palette.divider}
          strokeWidth={1}
        />

        {/* X-axis time ticks */}
        {xTicks.map((t, idx) => (
          <g key={`x-${idx}`}>
            <line
              x1={t.x}
              y1={padTop + plotH}
              x2={t.x}
              y2={padTop + plotH + 4}
              stroke={theme.palette.divider}
              strokeWidth={1}
            />
            <text
              x={t.x}
              y={svgH - 6}
              textAnchor={idx === 0 ? 'start' : idx === xTicks.length - 1 ? 'end' : 'middle'}
              fontSize="10"
              fill={theme.palette.text.secondary}
            >
              {formatAxisTime(t.ms, spanMs)}
            </text>
          </g>
        ))}

        {/* Data lines */}
        {visibleIndices.length > 0 ? (
          series.map((s) => (
            <g key={s.key}>
              {segments.map((seg, segIdx) => {
                if (seg.length === 1) {
                  const idx = seg[0];
                  const v = s.values[idx];
                  return (
                    <circle
                      key={`${s.key}-pt-${segIdx}`}
                      cx={xForMs(parsedMs[idx])}
                      cy={yFor(Number.isFinite(v) ? v : 0)}
                      r={2.5}
                      fill={s.color}
                    />
                  );
                }
                const pts = seg
                  .map((idx) => {
                    const v = s.values[idx];
                    return `${xForMs(parsedMs[idx]).toFixed(1)},${yFor(Number.isFinite(v) ? v : 0).toFixed(1)}`;
                  })
                  .join(' ');
                return (
                  <polyline
                    key={`${s.key}-seg-${segIdx}`}
                    fill="none"
                    stroke={s.color}
                    strokeWidth="2.1"
                    strokeLinejoin="round"
                    strokeLinecap="round"
                    points={pts}
                  />
                );
              })}
            </g>
          ))
        ) : (
          <text
            x={padLeft + plotW / 2}
            y={padTop + plotH / 2 + 4}
            textAnchor="middle"
            fontSize="12"
            fill={theme.palette.text.secondary}
          >
            {emptyMessage}
          </text>
        )}

        {/* Drag-to-zoom selection highlight */}
        {brush && Math.abs(brush.curX - brush.startX) > 4 && (
          <rect
            x={Math.min(brush.startX, brush.curX)}
            y={padTop}
            width={Math.abs(brush.curX - brush.startX)}
            height={plotH}
            fill={theme.palette.primary.main}
            fillOpacity={0.18}
            stroke={theme.palette.primary.main}
            strokeWidth={1}
            strokeDasharray="3 2"
          />
        )}

        {/* Synchronized hover crosshair + highlight dots */}
        {activeIdx !== null && (
          <g style={{ pointerEvents: 'none' }}>
            <line
              x1={hoverX}
              y1={padTop}
              x2={hoverX}
              y2={padTop + plotH}
              stroke={theme.palette.text.secondary}
              strokeWidth={1}
              strokeDasharray="3 3"
              opacity={0.75}
            />
            {series.map((s) => {
              const v = s.values[activeIdx];
              if (v === undefined || !Number.isFinite(v)) return null;
              return (
                <circle
                  key={`dot-${s.key}`}
                  cx={hoverX}
                  cy={yFor(v)}
                  r={4}
                  fill={s.color}
                  stroke={theme.palette.background.paper}
                  strokeWidth={1.6}
                />
              );
            })}
          </g>
        )}
      </svg>

      {/* Floating point tooltip */}
      {activeIdx !== null && !brush && (
        <Paper
          elevation={4}
          sx={{
            position: 'absolute',
            top: 10,
            ...(tooltipOnLeft
              ? { right: Math.max(8, svgW - hoverX + 16) }
              : { left: Math.max(8, hoverX + 16) }),
            px: 1.25,
            py: 0.75,
            pointerEvents: 'none',
            zIndex: 2,
            minWidth: 155,
            border: 1,
            borderColor: 'divider',
            bgcolor: 'background.paper',
          }}
        >
          <Typography variant="caption" fontWeight={700} display="block" sx={{ mb: 0.25 }}>
            {formatTooltipTime(parsedMs[activeIdx])}
          </Typography>
          <Stack spacing={0.25}>
            {series.map((s) => {
              const v = s.values[activeIdx];
              if (v === undefined || !Number.isFinite(v)) return null;
              const formatted = formatTooltipValue ? formatTooltipValue(v, s.key) : formatY(v);
              return (
                <Stack key={s.key} direction="row" spacing={0.75} alignItems="center" justifyContent="space-between">
                  <Stack direction="row" spacing={0.6} alignItems="center">
                    <Box sx={{ width: 8, height: 8, borderRadius: '50%', bgcolor: s.color, flexShrink: 0 }} />
                    <Typography variant="caption" color="text.secondary">
                      {s.label}
                    </Typography>
                  </Stack>
                  <Typography variant="caption" fontWeight={700} fontFamily="monospace">
                    {formatted}
                  </Typography>
                </Stack>
              );
            })}
          </Stack>
        </Paper>
      )}
    </Box>
  );
}
