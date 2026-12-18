import React from 'react';
import {
  Box,
  Chip,
  Grid2 as Grid,
  IconButton,
  Paper,
  Stack,
  ToggleButton,
  ToggleButtonGroup,
  Tooltip,
  Typography,
} from '@mui/material';
import DragIndicatorIcon from '@mui/icons-material/DragIndicator';
import ArrowUpwardIcon from '@mui/icons-material/ArrowUpward';
import ArrowDownwardIcon from '@mui/icons-material/ArrowDownward';
import CloseIcon from '@mui/icons-material/Close';

export type DashboardTileID =
  | 'inventory'
  | 'node_health'
  | 'wan_graphs'
  | 'vlan_traffic'
  | 'wifi_traffic'
  | 'top_inbound'
  | 'top_outbound'
  | 'wifi_airtime'
  | 'top_dns'
  | 'top_connections'
  | 'wan_speedtest'
  | 'watched_devices'
  | 'connection_map'
  | 'syslog_issues'
  | 'drift_changes';

export type TileSpan = 4 | 6 | 8 | 12;

export interface DashboardTileConfig {
  id: DashboardTileID;
  span: TileSpan;
  visible: boolean;
}

export const TILE_LABELS: Record<DashboardTileID, string> = {
  inventory: 'Inventory Summary',
  node_health: 'Node Health',
  wan_graphs: 'WAN Throughput & Latency',
  vlan_traffic: 'Traffic by VLAN',
  wifi_traffic: 'Traffic by Wi-Fi & Wired',
  top_inbound: 'Top Devices · Inbound',
  top_outbound: 'Top Devices · Outbound',
  wifi_airtime: 'Wi-Fi Airtime Utilization',
  top_dns: 'Top DNS Domains',
  top_connections: 'Top External Connections',
  wan_speedtest: 'WAN Speed Test',
  watched_devices: 'Watched Devices',
  connection_map: 'Live Connection Map',
  syslog_issues: 'Syslog Warnings & Errors',
  drift_changes: 'Environment Drift & Changes',
};

export const DEFAULT_DASHBOARD_LAYOUT: DashboardTileConfig[] = [
  { id: 'inventory', span: 12, visible: true },
  { id: 'node_health', span: 12, visible: true },
  { id: 'wan_graphs', span: 12, visible: true },
  { id: 'vlan_traffic', span: 6, visible: true },
  { id: 'wifi_traffic', span: 6, visible: true },
  { id: 'top_inbound', span: 6, visible: true },
  { id: 'top_outbound', span: 6, visible: true },
  { id: 'wifi_airtime', span: 6, visible: true },
  { id: 'top_dns', span: 6, visible: true },
  { id: 'top_connections', span: 6, visible: true },
  { id: 'wan_speedtest', span: 6, visible: true },
  { id: 'watched_devices', span: 6, visible: true },
  { id: 'connection_map', span: 12, visible: false },
  { id: 'syslog_issues', span: 12, visible: true },
  { id: 'drift_changes', span: 12, visible: true },
];

const LAYOUT_STORAGE_KEY = 'wrtpulse_overview_layout_v1';

export function loadDashboardLayout(): DashboardTileConfig[] {
  try {
    if (typeof window === 'undefined') return DEFAULT_DASHBOARD_LAYOUT;
    const raw = window.localStorage.getItem(LAYOUT_STORAGE_KEY);
    if (!raw) return DEFAULT_DASHBOARD_LAYOUT;
    const parsed = JSON.parse(raw) as DashboardTileConfig[];
    if (!Array.isArray(parsed) || parsed.length === 0) return DEFAULT_DASHBOARD_LAYOUT;
    const validIDs = new Set<DashboardTileID>(DEFAULT_DASHBOARD_LAYOUT.map((t) => t.id));
    const seen = new Set<DashboardTileID>();
    const out: DashboardTileConfig[] = [];
    for (const item of parsed) {
      if (!item || !validIDs.has(item.id) || seen.has(item.id)) continue;
      seen.add(item.id);
      const span: TileSpan = item.span === 4 || item.span === 6 || item.span === 8 || item.span === 12 ? item.span : 12;
      out.push({ id: item.id, span, visible: Boolean(item.visible) });
    }
    // Append any newly added default tiles that didn't exist when the user saved their layout.
    for (const def of DEFAULT_DASHBOARD_LAYOUT) {
      if (!seen.has(def.id)) {
        out.push({ ...def });
      }
    }
    return out;
  } catch {
    return DEFAULT_DASHBOARD_LAYOUT;
  }
}

export function saveDashboardLayout(layout: DashboardTileConfig[]): void {
  try {
    if (typeof window !== 'undefined') {
      window.localStorage.setItem(LAYOUT_STORAGE_KEY, JSON.stringify(layout));
    }
  } catch {
    // ignore storage quota errors
  }
}

interface DashboardTileShellProps {
  tile: DashboardTileConfig;
  editing: boolean;
  index: number;
  totalVisible: number;
  isDragOver: boolean;
  onDragStart: (id: DashboardTileID) => void;
  onDragOver: (e: React.DragEvent, id: DashboardTileID) => void;
  onDrop: (id: DashboardTileID) => void;
  onDragEnd: () => void;
  onMove: (id: DashboardTileID, delta: -1 | 1) => void;
  onResize: (id: DashboardTileID, span: TileSpan) => void;
  onHide: (id: DashboardTileID) => void;
  children: React.ReactNode;
}

export function DashboardTileShell({
  tile,
  editing,
  index,
  totalVisible,
  isDragOver,
  onDragStart,
  onDragOver,
  onDrop,
  onDragEnd,
  onMove,
  onResize,
  onHide,
  children,
}: DashboardTileShellProps) {
  const mdSpan = tile.span === 12 ? 12 : Math.min(12, tile.span >= 8 ? 12 : 6);

  return (
    <Grid
      size={{ xs: 12, md: mdSpan, lg: tile.span }}
      draggable={editing}
      onDragStart={() => editing && onDragStart(tile.id)}
      onDragOver={(e) => editing && onDragOver(e, tile.id)}
      onDrop={() => editing && onDrop(tile.id)}
      onDragEnd={onDragEnd}
      sx={{
        position: 'relative',
        transition: 'transform 140ms ease, outline-color 140ms ease',
        ...(editing
          ? {
              borderRadius: 2,
              outline: isDragOver ? '2px solid' : '1.5px dashed',
              outlineColor: isDragOver ? 'primary.main' : 'divider',
              p: 0.75,
              bgcolor: isDragOver ? 'action.selected' : 'transparent',
            }
          : {}),
      }}
    >
      {editing && (
        <Paper
          variant="outlined"
          sx={{
            mb: 0.75,
            px: 1,
            py: 0.4,
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            flexWrap: 'wrap',
            gap: 0.75,
            bgcolor: 'action.hover',
            cursor: 'grab',
          }}
        >
          <Stack direction="row" spacing={0.5} alignItems="center">
            <DragIndicatorIcon fontSize="small" color="action" />
            <Typography variant="caption" fontWeight={700}>
              {TILE_LABELS[tile.id]}
            </Typography>
            <Chip size="small" label={`${tile.span}/12`} sx={{ height: 18, fontSize: 10 }} />
          </Stack>
          <Stack direction="row" spacing={0.5} alignItems="center">
            <ToggleButtonGroup
              size="small"
              exclusive
              value={tile.span}
              onChange={(_, v: TileSpan | null) => {
                if (v) onResize(tile.id, v);
              }}
              aria-label={`Resize ${TILE_LABELS[tile.id]}`}
            >
              {([4, 6, 8, 12] as TileSpan[]).map((sz) => (
                <ToggleButton key={sz} value={sz} sx={{ px: 0.75, py: 0.1, fontSize: 11, lineHeight: 1.4 }}>
                  {sz === 4 ? '⅓' : sz === 6 ? '½' : sz === 8 ? '⅔' : 'Full'}
                </ToggleButton>
              ))}
            </ToggleButtonGroup>
            <Tooltip title="Move earlier">
              <span>
                <IconButton
                  size="small"
                  disabled={index === 0}
                  onClick={() => onMove(tile.id, -1)}
                  aria-label={`Move ${TILE_LABELS[tile.id]} earlier`}
                >
                  <ArrowUpwardIcon sx={{ fontSize: 16 }} />
                </IconButton>
              </span>
            </Tooltip>
            <Tooltip title="Move later">
              <span>
                <IconButton
                  size="small"
                  disabled={index >= totalVisible - 1}
                  onClick={() => onMove(tile.id, 1)}
                  aria-label={`Move ${TILE_LABELS[tile.id]} later`}
                >
                  <ArrowDownwardIcon sx={{ fontSize: 16 }} />
                </IconButton>
              </span>
            </Tooltip>
            <Tooltip title="Remove tile from dashboard">
              <IconButton
                size="small"
                color="error"
                onClick={() => onHide(tile.id)}
                aria-label={`Remove ${TILE_LABELS[tile.id]}`}
              >
                <CloseIcon sx={{ fontSize: 16 }} />
              </IconButton>
            </Tooltip>
          </Stack>
        </Paper>
      )}
      <Box sx={{ height: editing ? 'calc(100% - 40px)' : '100%' }}>{children}</Box>
    </Grid>
  );
}
