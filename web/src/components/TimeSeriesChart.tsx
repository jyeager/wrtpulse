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
}

function formatAxisTime(iso: string, range?: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  if (range === '7d' || range === '30d') {
    return d.toLocaleDateString(undefined, { month: 'short', day: 'numeric' });
  }
  return d.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' });
}

function formatTooltipTime(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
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
  range,
  emptyMessage = 'Collecting live samples…',
}: TimeSeriesChartProps) {
  const theme = useTheme();
  const containerRef = useRef<HTMLDivElement | null>(null);
  const [measuredW, setMeasuredW] = useState(640);
  const [hoverState, setHoverState] = useState<{ idx: number; boxX: number; boxW: number } | null>(null);

  useEffect(() => {
    const el = containerRef.current;
    if (!el) return;
    const update = () => {
      const w = Math.floor(el.clientWidth - 16); // subtract p: 1 (8px * 2)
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

  const n = timestamps.length;

  const maxY = useMemo(() => {
    if (fixedMaxY !== undefined && fixedMaxY > 0) return fixedMaxY;
    let m = minMaxY;
    for (const s of series) {
      for (const v of s.values) {
        if (Number.isFinite(v) && v > m) m = v;
      }
    }
    return m * 1.1; // 10% headroom
  }, [series, minMaxY, fixedMaxY]);

  const xFor = (i: number) => (n > 1 ? padLeft + (i / (n - 1)) * plotW : padLeft + plotW / 2);
  const yFor = (v: number) => padTop + plotH - Math.max(0, Math.min(1, v / maxY)) * plotH;

  const yTicks = [0, 1 / 3, 2 / 3, 1].map((f) => ({
    value: maxY * f,
    y: padTop + plotH * (1 - f),
  }));

  const xTickIndices = useMemo(() => {
    if (n === 0) return [] as number[];
    if (n === 1) return [0];
    const count = Math.min(5, n);
    const out: number[] = [];
    for (let k = 0; k < count; k++) {
      const idx = Math.round((k / (count - 1)) * (n - 1));
      if (out.length === 0 || out[out.length - 1] !== idx) {
        out.push(idx);
      }
    }
    return out;
  }, [n]);

  const handlePointerMove = (e: React.PointerEvent<SVGSVGElement>) => {
    if (n === 0) return;
    const svg = e.currentTarget;
    const ctm = svg.getScreenCTM();
    if (!ctm) return;
    const pt = svg.createSVGPoint();
    pt.x = e.clientX;
    pt.y = e.clientY;
    const svgPt = pt.matrixTransform(ctm.inverse());
    const relX = svgPt.x;
    if (relX < padLeft - 8 || relX > svgW - padRight + 8) {
      setHoverState(null);
      return;
    }
    const clamped = Math.max(0, Math.min(plotW, relX - padLeft));
    const idx = n > 1 ? Math.round((clamped / plotW) * (n - 1)) : 0;

    // Map snapped data point X back to exact CSS pixels inside the wrapper box for tooltip placement.
    const snapped = svg.createSVGPoint();
    snapped.x = xFor(idx);
    snapped.y = padTop;
    const screenPt = snapped.matrixTransform(ctm);
    const rect = svg.getBoundingClientRect();
    setHoverState({
      idx,
      boxX: screenPt.x - rect.left,
      boxW: rect.width,
    });
  };

  const activeIdx = hoverState !== null && hoverState.idx < n ? hoverState.idx : null;
  const hoverX = activeIdx !== null ? xFor(activeIdx) : 0;
  const tooltipOnLeft = hoverState !== null && hoverState.boxX > hoverState.boxW * 0.58;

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
        viewBox={`0 0 ${svgW} ${svgH}`}
        width="100%"
        height={height}
        style={{ display: 'block', touchAction: 'pan-y', cursor: n > 0 ? 'crosshair' : 'default' }}
        onPointerMove={handlePointerMove}
        onPointerLeave={() => setHoverState(null)}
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
        {xTickIndices.map((idx) => {
          const x = xFor(idx);
          return (
            <g key={`x-${idx}`}>
              <line
                x1={x}
                y1={padTop + plotH}
                x2={x}
                y2={padTop + plotH + 4}
                stroke={theme.palette.divider}
                strokeWidth={1}
              />
              <text
                x={x}
                y={svgH - 6}
                textAnchor={idx === 0 ? 'start' : idx === n - 1 ? 'end' : 'middle'}
                fontSize="10"
                fill={theme.palette.text.secondary}
              >
                {formatAxisTime(timestamps[idx], range)}
              </text>
            </g>
          );
        })}

        {/* Data lines */}
        {n > 1 ? (
          series.map((s) => {
            const pts = s.values
              .slice(0, n)
              .map((v, i) => `${xFor(i).toFixed(1)},${yFor(Number.isFinite(v) ? v : 0).toFixed(1)}`)
              .join(' ');
            return (
              <polyline
                key={s.key}
                fill="none"
                stroke={s.color}
                strokeWidth="2.1"
                strokeLinejoin="round"
                strokeLinecap="round"
                points={pts}
              />
            );
          })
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

        {/* Interactive hover crosshair + highlight dots */}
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
      {activeIdx !== null && hoverState !== null && (
        <Paper
          elevation={4}
          sx={{
            position: 'absolute',
            top: 10,
            ...(tooltipOnLeft
              ? { right: Math.max(8, hoverState.boxW - hoverState.boxX + 16) }
              : { left: Math.max(8, hoverState.boxX + 16) }),
            px: 1.25,
            py: 0.75,
            pointerEvents: 'none',
            zIndex: 2,
            minWidth: 150,
            border: 1,
            borderColor: 'divider',
            bgcolor: 'background.paper',
          }}
        >
          <Typography variant="caption" fontWeight={700} display="block" sx={{ mb: 0.25 }}>
            {formatTooltipTime(timestamps[activeIdx])}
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
