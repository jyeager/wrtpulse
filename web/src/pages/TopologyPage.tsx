import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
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
  IconButton,
  InputLabel,
  MenuItem,
  Paper,
  Select,
  Snackbar,
  Stack,
  Switch,
  TextField,
  Tooltip,
  Typography,
  useTheme,
} from '@mui/material';
import AddIcon from '@mui/icons-material/Add';
import ZoomInIcon from '@mui/icons-material/ZoomIn';
import ZoomOutIcon from '@mui/icons-material/ZoomOut';
import CenterFocusStrongIcon from '@mui/icons-material/CenterFocusStrong';
import DeleteOutlineIcon from '@mui/icons-material/DeleteOutline';
import DeviceHubIcon from '@mui/icons-material/DeviceHub';
import CableIcon from '@mui/icons-material/Cable';
import CheckCircleOutlineIcon from '@mui/icons-material/CheckCircleOutline';
import HideSourceIcon from '@mui/icons-material/HideSource';
import EditOutlinedIcon from '@mui/icons-material/EditOutlined';
import CloseIcon from '@mui/icons-material/Close';
import OpenWithIcon from '@mui/icons-material/OpenWith';
import DoneIcon from '@mui/icons-material/Done';
import RestartAltIcon from '@mui/icons-material/RestartAlt';
import WifiOutlinedIcon from '@mui/icons-material/WifiOutlined';
import SettingsEthernetOutlinedIcon from '@mui/icons-material/SettingsEthernetOutlined';
import LoginOutlinedIcon from '@mui/icons-material/LoginOutlined';

import {
  api,
  DeviceWANPathResult,
  EnvironmentSnapshot,
  OpenWRTNode,
  TopologyDevice,
  TopologyDeviceInput,
  TopologyLink,
  TopologyLinkInput,
  TopologyPosition,
} from '../api/client';
import { useAuth } from '../context/AuthContext';
import {
  TOPOLOGY_ICONS,
  TopologyIconPreview,
  defaultIconIdFor,
  resolveTopologyIcon,
} from '../components/topologyIcons';
import { buildVLANColorMap, buildWiFiColorMap, WIFI_SYMBOL_PATH } from '../components/vlanColors';

interface GraphVertex {
  key: string;
  kind: 'node' | 'topology_device';
  id: string;
  label: string;
  subtitle: string;
  category: 'openwrt' | 'infrastructure' | 'wired_endpoint';
  role?: string;
  iconId: string;
  x: number;
  y: number;
}

interface RenderEdge {
  key: string;
  sourceKey: string;
  targetKey: string;
  medium: string;
  vlanIDs: number[];
  pathRole: string;
  confidence: string;
  sourcePort?: string;
  targetPort?: string;
  hiddenHops: number;
  rawLink?: TopologyLink;
}

const INFRA_DEVICE_TYPES = [
  { value: 'moca_adapter', label: 'MoCA Adapter' },
  { value: 'unmanaged_switch', label: 'Unmanaged Switch' },
  { value: 'poe_switch', label: 'PoE Switch' },
  { value: 'modem_ont', label: 'ISP Modem / Fiber ONT' },
  { value: 'powerline_adapter', label: 'Powerline Adapter' },
  { value: 'media_converter', label: 'Media Converter' },
  { value: 'dhcp_dns_server', label: 'External DHCP / DNS Server' },
  { value: 'non_openwrt_ap', label: 'Non-OpenWRT AP' },
  { value: 'server_host', label: 'Server / NAS Host' },
  { value: 'other', label: 'Other Infrastructure' },
];

const WIRED_ENDPOINT_TYPES = [
  { value: 'desktop', label: 'Desktop / Workstation' },
  { value: 'server_host', label: 'Server / Homelab Host' },
  { value: 'nas', label: 'NAS / Storage' },
  { value: 'tv_media', label: 'TV / Media Box' },
  { value: 'printer', label: 'Printer / IoT Hub' },
  { value: 'other', label: 'Other Wired Device' },
];

const LINK_MEDIUMS = [
  { value: 'wired', label: 'Wired Ethernet' },
  { value: 'moca', label: 'MoCA (Coax)' },
  { value: 'powerline', label: 'Powerline' },
  { value: 'fiber', label: 'Fiber' },
  { value: 'wireless_mesh', label: 'Wireless Mesh (Gateway Path)' },
  { value: 'wireless_backhaul', label: 'Wireless Backhaul' },
];

const NODE_HALF_W = 96;
const NODE_HALF_H = 35;
const MIN_NODE_SEP_X = 232; // card width (192) + side port badges (24) + margin
const MIN_NODE_SEP_Y = 122; // card height (70) + top/bottom port badges (24) + margin

/** Iteratively pushes overlapping auto-layout vertices apart so no two device cards collide. */
function deoverlapVertices(verts: GraphVertex[]): void {
  if (verts.length < 2) return;
  for (let iter = 0; iter < 50; iter++) {
    let moved = false;
    for (let i = 0; i < verts.length; i++) {
      for (let j = i + 1; j < verts.length; j++) {
        const a = verts[i];
        const b = verts[j];
        const dx = b.x - a.x;
        const dy = b.y - a.y;
        const absDx = Math.abs(dx);
        const absDy = Math.abs(dy);
        if (absDx < MIN_NODE_SEP_X && absDy < MIN_NODE_SEP_Y) {
          moved = true;
          const ox = MIN_NODE_SEP_X - absDx;
          const oy = MIN_NODE_SEP_Y - absDy;
          // Prefer horizontal separation when nodes are roughly on the same row or horizontal overlap is smaller
          if (absDy < 44 || ox <= oy) {
            const dir = dx === 0 ? (i % 2 === 0 ? 1 : -1) : Math.sign(dx);
            const shift = ox / 2 + 1;
            a.x -= dir * shift;
            b.x += dir * shift;
          } else {
            const dir = dy === 0 ? 1 : Math.sign(dy);
            const shift = oy / 2 + 1;
            a.y = Math.max(58, a.y - dir * shift);
            b.y = Math.max(58, b.y + dir * shift);
          }
        }
      }
    }
    if (!moved) break;
  }
}

type AnchorSide = 'top' | 'bottom' | 'left' | 'right';

interface EdgeEndGeometry {
  bx: number; // point on device border
  by: number;
  px: number; // center of port number badge (just outside device border)
  py: number;
  lx: number; // where the connection line starts/ends
  ly: number;
  portLabel: string;
  rawPort: string;
}

interface EdgeGeometry {
  src: EdgeEndGeometry;
  dst: EdgeEndGeometry;
}

function formatPortBadge(portName?: string, medium?: string): string {
  if (!portName) return '';
  const trimmed = portName.trim();
  if (!trimmed) return '';
  if (medium === 'wireless_mesh' || medium === 'wireless_backhaul') {
    return '';
  }
  if (/^coax$/i.test(trimmed)) return 'Coax';
  const numOnly = trimmed.match(/^(\d+)$/);
  if (numOnly) return numOnly[1];
  const prefixed = trimmed.match(/^(?:port|lan|eth|sfp|swp|p)[\s_-]*(\d+)$/i);
  if (prefixed) return prefixed[1];
  if (/^wan$/i.test(trimmed)) return 'W';
  const wanNum = trimmed.match(/^wan[\s_-]*(\d+)$/i);
  if (wanNum) return `W${wanNum[1]}`;
  return trimmed.length <= 4 ? trimmed : trimmed.slice(0, 4);
}

function parsePortSortNum(portLabel: string): number {
  const m = portLabel.match(/(\d+)/);
  return m ? Number.parseInt(m[1], 10) : 9999;
}

function chooseSide(from: GraphVertex, to: GraphVertex): AnchorSide {
  const dx = to.x - from.x;
  const dy = to.y - from.y;
  if (Math.abs(dy) / NODE_HALF_H >= Math.abs(dx) / NODE_HALF_W) {
    return dy >= 0 ? 'bottom' : 'top';
  }
  return dx >= 0 ? 'right' : 'left';
}

function parseVLANList(raw: string): number[] {
  const unique = new Set<number>();
  for (const part of raw.split(',')) {
    const n = Number.parseInt(part.trim(), 10);
    if (!Number.isNaN(n) && n >= 1 && n <= 4094) {
      unique.add(n);
    }
  }
  return [...unique].sort((a, b) => a - b);
}

export function TopologyPage() {
  const theme = useTheme();
  const { auth } = useAuth();
  const canEdit = auth?.can_edit ?? false;
  const [searchParams, setSearchParams] = useSearchParams();
  const highlightDeviceID = searchParams.get('highlightDevice');
  const [wanPathResult, setWanPathResult] = useState<DeviceWANPathResult | null>(null);
  const [wanPathIdx, setWanPathIdx] = useState(0);

  useEffect(() => {
    if (!highlightDeviceID) {
      setWanPathResult(null);
      setWanPathIdx(0);
      return;
    }
    let cancelled = false;
    void api
      .getDevicePath(highlightDeviceID)
      .then((res) => {
        if (!cancelled) {
          setWanPathResult(res);
          setWanPathIdx(0);
          // Automatically expand intermediate dumb devices (MoCA/switches) so wired hops are never hidden.
          if (res.paths.some((p) => p.highlight_device_ids.length > 0)) {
            setShowUnmanaged(true);
          }
        }
      })
      .catch(() => {
        if (!cancelled) setWanPathResult(null);
      });
    return () => {
      cancelled = true;
    };
  }, [highlightDeviceID]);

  const activeWANPath = wanPathResult?.paths[wanPathIdx] ?? null;
  const wanPathVertexKeys = useMemo(() => {
    if (!activeWANPath) return null;
    const set = new Set<string>();
    for (const nid of activeWANPath.highlight_node_ids) set.add(`node:${nid}`);
    for (const did of activeWANPath.highlight_device_ids) set.add(`topology_device:${did}`);
    return set;
  }, [activeWANPath]);
  const wanPathLinkIDs = useMemo(() => {
    return new Set<string>(activeWANPath?.highlight_link_ids ?? []);
  }, [activeWANPath]);
  const wanPathAltLinkIDs = useMemo(() => {
    return new Set<string>(activeWANPath?.alternate_link_ids ?? []);
  }, [activeWANPath]);

  const clearWANPath = () => {
    const next = new URLSearchParams(searchParams);
    next.delete('highlightDevice');
    setSearchParams(next, { replace: true });
    setWanPathResult(null);
  };

  const [env, setEnv] = useState<EnvironmentSnapshot | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [snack, setSnack] = useState<string | null>(null);

  // Progressive 3-level detail toggles (default: Level 1 Simplified View)
  const [expandedView, setExpandedView] = useState(false);
  const [showUnmanaged, setShowUnmanaged] = useState(false);
  const [showVLANLabels, setShowVLANLabels] = useState(false);
  const [showMeshPaths, setShowMeshPaths] = useState(false);
  const [showWiredDevices, setShowWiredDevices] = useState(false);
  const [highlightVLAN, setHighlightVLAN] = useState<string>('all');
  const [highlightSSID, setHighlightSSID] = useState<string | null>(null);

  // Pan, zoom, and Edit Layout drag state
  const svgRef = useRef<SVGSVGElement | null>(null);
  const viewportGroupRef = useRef<SVGGElement | null>(null);
  const [zoom, setZoom] = useState(1);
  const [pan, setPan] = useState({ x: 0, y: 0 });
  const [dragging, setDragging] = useState<{ startX: number; startY: number; origX: number; origY: number } | null>(null);
  const [editLayoutMode, setEditLayoutMode] = useState(false);
  const [localLayout, setLocalLayout] = useState<{
    roster_signature: string;
    positions: Record<string, TopologyPosition>;
  } | null>(null);
  const [draggingVertex, setDraggingVertex] = useState<{
    key: string;
    startSvgX: number;
    startSvgY: number;
    origX: number;
    origY: number;
    moved: boolean;
  } | null>(null);
  const latestPositionsRef = useRef<Record<string, TopologyPosition> | null>(null);

  // Selected element on the map for integrated contextual actions
  const [selectedVertexKey, setSelectedVertexKey] = useState<string | null>(null);
  const [selectedLink, setSelectedLink] = useState<TopologyLink | null>(null);

  // Add / Edit Dumb Device or Wired Device dialog (context-aware from clicked map node!)
  const [addDeviceOpen, setAddDeviceOpen] = useState(false);
  const [editingDevice, setEditingDevice] = useState<TopologyDevice | null>(null);
  const [deviceCategory, setDeviceCategory] = useState<'infrastructure' | 'wired_endpoint'>('infrastructure');
  const [devName, setDevName] = useState('');
  const [devType, setDevType] = useState('moca_adapter');
  const [devIcon, setDevIcon] = useState('');
  const [devLocation, setDevLocation] = useState('');
  const [devManufacturer, setDevManufacturer] = useState('');
  const [devModel, setDevModel] = useState('');
  const [devPortCount, setDevPortCount] = useState('');
  const [devIP, setDevIP] = useState('');
  const [devMAC, setDevMAC] = useState('');
  const [devNotes, setDevNotes] = useState('');
  const [devMgmtURL, setDevMgmtURL] = useState('');
  const [devVLANs, setDevVLANs] = useState('');
  const [devAttachTo, setDevAttachTo] = useState('');
  const [devAttachPort, setDevAttachPort] = useState('');
  const [devTargetPort, setDevTargetPort] = useState('');
  const [devLinkMedium, setDevLinkMedium] = useState('wired');
  const [devMoCAPeers, setDevMoCAPeers] = useState<string[]>([]);

  // Connect MoCA Adapters via Coax Cable dialog (one-to-many MoCA peers + shared VLANs)
  const [mocaCoaxSource, setMocaCoaxSource] = useState<TopologyDevice | null>(null);
  const [mocaSelectedPeerIDs, setMocaSelectedPeerIDs] = useState<string[]>([]);
  const [mocaCoaxVLANs, setMocaCoaxVLANs] = useState('');
  const [mocaQuickName, setMocaQuickName] = useState('');
  const [mocaQuickLocation, setMocaQuickLocation] = useState('');
  const [savingMoCACoax, setSavingMoCACoax] = useState(false);

  // Unified inline physical port count & icon editors for OpenWRT nodes and unmanaged/dumb devices
  const [portCountDraft, setPortCountDraft] = useState('');
  const [savingPorts, setSavingPorts] = useState(false);
  const [savingIcon, setSavingIcon] = useState(false);

  // Add / Edit Link dialog
  const [linkDialogOpen, setLinkDialogOpen] = useState(false);
  const [editingLink, setEditingLink] = useState<TopologyLink | null>(null);
  const [linkSource, setLinkSource] = useState('');
  const [linkTarget, setLinkTarget] = useState('');
  const [linkMedium, setLinkMedium] = useState('wired');
  const [linkVLANs, setLinkVLANs] = useState('');
  const [linkSourcePort, setLinkSourcePort] = useState('');
  const [linkTargetPort, setLinkTargetPort] = useState('');

  // Insert Intermediate Device dialog (supports picking existing OR creating new inline!)
  const [insertDialogLink, setInsertDialogLink] = useState<TopologyLink | null>(null);
  const [insertMode, setInsertMode] = useState<'new' | 'existing'>('new');
  const [insertDeviceId, setInsertDeviceId] = useState('');
  const [insertNewName, setInsertNewName] = useState('');
  const [insertNewType, setInsertNewType] = useState('moca_adapter');
  const [insertNewLocation, setInsertNewLocation] = useState('');
  const [insertMedium, setInsertMedium] = useState('moca');

  // Connect Physical Port dialog (supports picking an existing device + port OR creating a new device!)
  const [attachPortCtx, setAttachPortCtx] = useState<{ endpointKey: string; label: string; portName: string } | null>(null);
  const [attachMode, setAttachMode] = useState<'existing' | 'new'>('existing');
  const [attachTargetKey, setAttachTargetKey] = useState('');
  const [attachTargetPort, setAttachTargetPort] = useState('');
  const [attachMedium, setAttachMedium] = useState('wired');
  const [attachVLANs, setAttachVLANs] = useState('');
  const [attachNewCategory, setAttachNewCategory] = useState<'infrastructure' | 'wired_endpoint'>('infrastructure');
  const [attachNewName, setAttachNewName] = useState('');
  const [attachNewType, setAttachNewType] = useState('unmanaged_switch');
  const [attachNewLocation, setAttachNewLocation] = useState('');
  const [attachNewPortCount, setAttachNewPortCount] = useState('4');
  const [attachNewDevicePort, setAttachNewDevicePort] = useState('port1');

  // Confirmation dialog when attempting to connect a physical port that is already occupied
  const [portConflictPrompt, setPortConflictPrompt] = useState<{
    conflicts: { endpointLabel: string; portName: string; peerLabel: string; peerPort: string }[];
    targetSummary: string;
    onConfirm: () => Promise<void>;
  } | null>(null);
  const [resolvingConflict, setResolvingConflict] = useState(false);

  const load = useCallback(async () => {
    try {
      setError(null);
      setEnv(await api.getEnvironment());
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load topology');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const handleToggleExpanded = (next: boolean) => {
    setExpandedView(next);
    setShowUnmanaged(next);
    setShowVLANLabels(next);
    setShowMeshPaths(next);
  };

  const allNodes = env?.nodes ?? [];
  const allTopoDevices = env?.topology_devices ?? [];
  const infraDevices = allTopoDevices.filter((d) => d.category === 'infrastructure');
  const wiredEndpoints = allTopoDevices.filter((d) => d.category === 'wired_endpoint');
  const activeLinks = (env?.topology_links ?? []).filter((l) => !l.suppressed);

  const availableVLANs = useMemo(() => {
    const set = new Set<number>();
    for (const v of env?.vlans ?? []) set.add(v.vlan_id);
    for (const l of activeLinks) for (const vid of l.vlan_ids) set.add(vid);
    for (const d of allTopoDevices) for (const vid of d.vlan_ids) set.add(vid);
    return [...set].sort((a, b) => a - b);
  }, [env?.vlans, activeLinks, allTopoDevices]);

  const vlanColorMap = useMemo(
    () => buildVLANColorMap(availableVLANs, theme.palette.mode),
    [availableVLANs, theme.palette.mode],
  );

  const vlanNameMap = useMemo(() => {
    const map = new Map<number, string>();
    for (const v of env?.vlans ?? []) {
      const name = v.name?.trim();
      if (name && !map.has(v.vlan_id)) {
        map.set(v.vlan_id, name);
      }
    }
    return map;
  }, [env?.vlans]);

  // Discover actively broadcast Wi-Fi SSIDs per OpenWRT node for colored Wi-Fi symbols & legend.
  const { broadcastByNodeKey, availableSSIDs, ssidColorMap, ssidNodeCountMap } = useMemo(() => {
    const radioBandByKey = new Map<string, string>();
    for (const r of env?.wireless_radios ?? []) {
      if (r.band) radioBandByKey.set(`${r.node_id}|${r.name}`, r.band);
    }

    const perNode = new Map<string, Map<string, { ssid: string; radios: string[]; vlanId?: number }>>();
    const allSet = new Set<string>();
    const nodeCounts = new Map<string, Set<string>>();

    for (const vif of env?.wireless_vifs ?? []) {
      if (vif.disabled) continue;
      const mode = (vif.mode ?? '').toLowerCase();
      if (mode !== 'ap' && mode !== '') continue;
      const ssid = vif.ssid?.trim();
      if (!ssid) continue;

      const nodeKey = `node:${vif.node_id}`;
      allSet.add(ssid);
      if (!nodeCounts.has(ssid)) nodeCounts.set(ssid, new Set());
      nodeCounts.get(ssid)!.add(nodeKey);

      if (!perNode.has(nodeKey)) perNode.set(nodeKey, new Map());
      const bySSID = perNode.get(nodeKey)!;
      const radioLabel = radioBandByKey.get(`${vif.node_id}|${vif.radio_name}`) || vif.radio_name;
      const prev = bySSID.get(ssid);
      if (prev) {
        if (radioLabel && !prev.radios.includes(radioLabel)) prev.radios.push(radioLabel);
        if (!prev.vlanId && vif.vlan_id) prev.vlanId = vif.vlan_id;
      } else {
        bySSID.set(ssid, {
          ssid,
          radios: radioLabel ? [radioLabel] : [],
          vlanId: vif.vlan_id || undefined,
        });
      }
    }

    const sortedSSIDs = [...allSet].sort((a, b) => a.localeCompare(b));
    const colorMap = buildWiFiColorMap(sortedSSIDs, theme.palette.mode);

    const listByNode = new Map<string, { ssid: string; radios: string[]; vlanId?: number }[]>();
    for (const [nKey, bySSID] of perNode.entries()) {
      listByNode.set(
        nKey,
        [...bySSID.values()].sort((a, b) => a.ssid.localeCompare(b.ssid)),
      );
    }
    const countsMap = new Map<string, number>();
    for (const [ssid, set] of nodeCounts.entries()) {
      countsMap.set(ssid, set.size);
    }

    return {
      broadcastByNodeKey: listByNode,
      availableSSIDs: sortedSSIDs,
      ssidColorMap: colorMap,
      ssidNodeCountMap: countsMap,
    };
  }, [env?.wireless_vifs, env?.wireless_radios, theme.palette.mode]);

  const hlVLANNum = highlightVLAN === 'all' ? null : Number.parseInt(highlightVLAN, 10);

  // Roster signature changes whenever ANY OpenWRT node or topology device is added or removed.
  const rosterSignature = useMemo(() => {
    const keys: string[] = [];
    for (const n of allNodes) keys.push(`node:${n.id}`);
    for (const d of allTopoDevices) keys.push(`topology_device:${d.id}`);
    return keys.sort().join(',');
  }, [allNodes, allTopoDevices]);

  // Sync persisted layout from backend; automatically invalidated if rosterSignature differs!
  useEffect(() => {
    const saved = env?.topology_layout;
    if (saved && saved.roster_signature === rosterSignature && Object.keys(saved.positions).length > 0) {
      setLocalLayout({ roster_signature: saved.roster_signature, positions: saved.positions });
    } else {
      setLocalLayout(null);
    }
  }, [env?.topology_layout, rosterSignature]);

  const activeCustomPositions = useMemo(() => {
    if (localLayout && localLayout.roster_signature === rosterSignature) {
      return localLayout.positions;
    }
    return null;
  }, [localLayout, rosterSignature]);

  const clientToSvgCoords = useCallback((clientX: number, clientY: number): { x: number; y: number } => {
    const svg = svgRef.current;
    const grp = viewportGroupRef.current;
    if (!svg || !grp) return { x: clientX, y: clientY };
    const pt = svg.createSVGPoint();
    pt.x = clientX;
    pt.y = clientY;
    const ctm = grp.getScreenCTM();
    if (!ctm) return { x: clientX, y: clientY };
    const transformed = pt.matrixTransform(ctm.inverse());
    return { x: transformed.x, y: transformed.y };
  }, []);

  // Build visible vertices & edges with collision-free auto-layout (overridden by saved custom
  // dragged positions as long as no device has been added or removed).
  const { vertices, edges, svgViewBox } = useMemo(() => {
    const verts: GraphVertex[] = [];
    const posByKey = new Map<string, { x: number; y: number }>();
    const roleOf = (n: OpenWRTNode) => n.role_override || n.facts?.inferred_role || 'node';

    const gateways = allNodes.filter((n) => roleOf(n) === 'gateway');
    const others = allNodes.filter((n) => roleOf(n) !== 'gateway');

    const upstreamInfra = showUnmanaged ? infraDevices.filter((d) => d.device_type === 'modem_ont') : [];
    const midInfra = showUnmanaged ? infraDevices.filter((d) => d.device_type !== 'modem_ont') : [];

    const placeRow = (count: number, y: number, idx: number, centerX = 480, spacing = 240) => {
      const startX = centerX - ((count - 1) * spacing) / 2;
      return { x: startX + idx * spacing, y };
    };

    upstreamInfra.forEach((d, idx) => {
      const pos = placeRow(upstreamInfra.length, 64, idx);
      const key = `topology_device:${d.id}`;
      posByKey.set(key, pos);
      verts.push({
        key,
        kind: 'topology_device',
        id: d.id,
        label: d.name,
        subtitle: d.device_type.replace(/_/g, ' '),
        category: 'infrastructure',
        iconId: resolveTopologyIcon(d.icon, 'infrastructure', d.device_type).id,
        x: pos.x,
        y: pos.y,
      });
    });

    gateways.forEach((n, idx) => {
      const pos = placeRow(gateways.length, 170, idx);
      const key = `node:${n.id}`;
      posByKey.set(key, pos);
      verts.push({
        key,
        kind: 'node',
        id: n.id,
        label: n.display_name,
        subtitle: `Gateway · ${n.host}`,
        category: 'openwrt',
        role: 'gateway',
        iconId: resolveTopologyIcon(n.icon, 'openwrt', 'gateway').id,
        x: pos.x,
        y: pos.y,
      });
    });

    const apRowY = midInfra.length > 0 ? 460 : 360;
    others.forEach((n, idx) => {
      const pos = placeRow(others.length, apRowY, idx);
      const key = `node:${n.id}`;
      posByKey.set(key, pos);
      const r = roleOf(n);
      verts.push({
        key,
        kind: 'node',
        id: n.id,
        label: n.display_name,
        subtitle: `${r.toUpperCase()} · ${n.host}`,
        category: 'openwrt',
        role: r,
        iconId: resolveTopologyIcon(n.icon, 'openwrt', r).id,
        x: pos.x,
        y: pos.y,
      });
    });

    // Position intermediate dumb devices near the midpoint of their connected neighbors when possible.
    const unanchoredMid: TopologyDevice[] = [];
    midInfra.forEach((d) => {
      const key = `topology_device:${d.id}`;
      const neighborPositions: { x: number; y: number }[] = [];
      for (const l of activeLinks) {
        const sk = `${l.source_kind}:${l.source_id}`;
        const tk = `${l.target_kind}:${l.target_id}`;
        if (sk === key && posByKey.has(tk)) neighborPositions.push(posByKey.get(tk)!);
        if (tk === key && posByKey.has(sk)) neighborPositions.push(posByKey.get(sk)!);
      }
      if (neighborPositions.length >= 2) {
        const avgX = neighborPositions.reduce((s, p) => s + p.x, 0) / neighborPositions.length;
        const avgY = neighborPositions.reduce((s, p) => s + p.y, 0) / neighborPositions.length;
        posByKey.set(key, { x: avgX, y: avgY });
        verts.push({
          key,
          kind: 'topology_device',
          id: d.id,
          label: d.name,
          subtitle: `${d.device_type.replace(/_/g, ' ')}${d.location ? ` · ${d.location}` : ''}`,
          category: 'infrastructure',
          iconId: resolveTopologyIcon(d.icon, 'infrastructure', d.device_type).id,
          x: avgX,
          y: avgY,
        });
      } else {
        unanchoredMid.push(d);
      }
    });

    unanchoredMid.forEach((d, idx) => {
      const key = `topology_device:${d.id}`;
      let parentPos: { x: number; y: number } | null = null;
      for (const l of activeLinks) {
        const sk = `${l.source_kind}:${l.source_id}`;
        const tk = `${l.target_kind}:${l.target_id}`;
        if (sk === key && posByKey.has(tk)) parentPos = posByKey.get(tk)!;
        if (tk === key && posByKey.has(sk)) parentPos = posByKey.get(sk)!;
      }
      const pos = parentPos
        ? { x: parentPos.x + (idx % 2 === 0 ? -130 : 130), y: parentPos.y + 135 }
        : placeRow(unanchoredMid.length, 315, idx);
      posByKey.set(key, pos);
      verts.push({
        key,
        kind: 'topology_device',
        id: d.id,
        label: d.name,
        subtitle: `${d.device_type.replace(/_/g, ' ')}${d.location ? ` · ${d.location}` : ''}`,
        category: 'infrastructure',
        iconId: resolveTopologyIcon(d.icon, 'infrastructure', d.device_type).id,
        x: pos.x,
        y: pos.y,
      });
    });

    // Level 3: Cluster placed wired devices directly underneath the node/switch/MoCA they are wired to!
    if (showWiredDevices) {
      const byParent = new Map<string, TopologyDevice[]>();
      const unattached: TopologyDevice[] = [];
      for (const d of wiredEndpoints) {
        const key = `topology_device:${d.id}`;
        let parentKey = '';
        for (const l of activeLinks) {
          const sk = `${l.source_kind}:${l.source_id}`;
          const tk = `${l.target_kind}:${l.target_id}`;
          if (sk === key && posByKey.has(tk)) {
            parentKey = tk;
            break;
          }
          if (tk === key && posByKey.has(sk)) {
            parentKey = sk;
            break;
          }
        }
        if (parentKey) {
          byParent.set(parentKey, [...(byParent.get(parentKey) ?? []), d]);
        } else {
          unattached.push(d);
        }
      }

      for (const [parentKey, children] of byParent.entries()) {
        const pPos = posByKey.get(parentKey)!;
        children.forEach((d, idx) => {
          const pos = placeRow(children.length, pPos.y + 128, idx, pPos.x, 232);
          const key = `topology_device:${d.id}`;
          posByKey.set(key, pos);
          verts.push({
            key,
            kind: 'topology_device',
            id: d.id,
            label: d.name,
            subtitle: `Wired${d.location ? ` · ${d.location}` : ''}`,
            category: 'wired_endpoint',
            iconId: resolveTopologyIcon(d.icon, 'wired_endpoint', d.device_type).id,
            x: pos.x,
            y: pos.y,
          });
        });
      }

      unattached.forEach((d, idx) => {
        const pos = placeRow(unattached.length, apRowY + 140, idx);
        const key = `topology_device:${d.id}`;
        posByKey.set(key, pos);
        verts.push({
          key,
          kind: 'topology_device',
          id: d.id,
          label: d.name,
          subtitle: `Wired${d.location ? ` · ${d.location}` : ''}`,
          category: 'wired_endpoint',
          iconId: resolveTopologyIcon(d.icon, 'wired_endpoint', d.device_type).id,
          x: pos.x,
          y: pos.y,
        });
      });
    }

    // Always resolve any auto-layout collisions so connected devices NEVER overlap!
    deoverlapVertices(verts);

    // If user saved a custom layout for this exact device roster, apply those dragged positions.
    if (activeCustomPositions) {
      for (const v of verts) {
        const saved = activeCustomPositions[v.key];
        if (saved && Number.isFinite(saved.x) && Number.isFinite(saved.y)) {
          v.x = saved.x;
          v.y = saved.y;
        }
      }
    }

    // Compute a comfortable SVG viewBox (at least 960x640, expanding cleanly if devices spread wider/taller).
    let minX = 0;
    let maxX = 960;
    let minY = 0;
    let maxY = 640;
    if (verts.length > 0) {
      for (const v of verts) {
        minX = Math.min(minX, v.x - NODE_HALF_W - 44);
        maxX = Math.max(maxX, v.x + NODE_HALF_W + 44);
        minY = Math.min(minY, v.y - NODE_HALF_H - 44);
        maxY = Math.max(maxY, v.y + NODE_HALF_H + 44);
      }
    }
    const viewBoxStr = `${Math.floor(minX)} ${Math.floor(minY)} ${Math.ceil(maxX - minX)} ${Math.ceil(maxY - minY)}`;

    const visibleKeys = new Set(verts.map((v) => v.key));
    const renderEdges: RenderEdge[] = [];

    // Direct visible links — when filtering by a specific VLAN, ALSO include wireless mesh links
    // carrying that VLAN even if the user hasn't manually toggled Mesh Paths on!
    for (const l of activeLinks) {
      const carriesFilteredVLAN = hlVLANNum !== null && l.vlan_ids.includes(hlVLANNum);
      const isAlternateMesh = l.medium === 'wireless_mesh' && !showMeshPaths && !carriesFilteredVLAN;
      if (isAlternateMesh) continue;

      const sk = `${l.source_kind}:${l.source_id}`;
      const tk = `${l.target_kind}:${l.target_id}`;
      if (visibleKeys.has(sk) && visibleKeys.has(tk)) {
        renderEdges.push({
          key: l.id,
          sourceKey: sk,
          targetKey: tk,
          medium: l.medium,
          vlanIDs: l.vlan_ids,
          pathRole: l.path_role,
          confidence: l.confidence,
          sourcePort: l.source_port,
          targetPort: l.target_port,
          hiddenHops: 0,
          rawLink: l,
        });
      }
    }

    // In Simplified View (when unmanaged infra devices are hidden), collapse chains of
    // hidden infrastructure devices between two visible OpenWRT nodes while preserving all VLANs
    // carried by the chain (intersection when both segments declare VLANs, union if one is untagged).
    if (!showUnmanaged && infraDevices.length > 0) {
      const hiddenInfraKeys = new Set(infraDevices.map((d) => `topology_device:${d.id}`));
      const adj = new Map<string, { to: string; vlans: number[]; medium: string }[]>();
      for (const l of activeLinks) {
        const sk = `${l.source_kind}:${l.source_id}`;
        const tk = `${l.target_kind}:${l.target_id}`;
        adj.set(sk, [...(adj.get(sk) ?? []), { to: tk, vlans: l.vlan_ids, medium: l.medium }]);
        adj.set(tk, [...(adj.get(tk) ?? []), { to: sk, vlans: l.vlan_ids, medium: l.medium }]);
      }

      const seenCollapsed = new Set<string>();
      for (const node of allNodes) {
        const startKey = `node:${node.id}`;
        const queue: { cur: string; hops: number; vlans: Set<number> }[] = [
          { cur: startKey, hops: 0, vlans: new Set<number>() },
        ];
        const visited = new Set<string>([startKey]);
        while (queue.length > 0) {
          const item = queue.shift()!;
          for (const next of adj.get(item.cur) ?? []) {
            if (visited.has(next.to)) continue;
            const merged = new Set(item.vlans);
            next.vlans.forEach((v) => merged.add(v));
            if (hiddenInfraKeys.has(next.to)) {
              visited.add(next.to);
              queue.push({ cur: next.to, hops: item.hops + 1, vlans: merged });
            } else if (next.to.startsWith('node:') && item.hops > 0 && visibleKeys.has(next.to)) {
              const pair = [startKey, next.to].sort().join('|');
              if (!seenCollapsed.has(pair)) {
                seenCollapsed.add(pair);
                renderEdges.push({
                  key: `collapsed:${pair}`,
                  sourceKey: startKey,
                  targetKey: next.to,
                  medium: 'indirect',
                  vlanIDs: [...merged].sort((a, b) => a - b),
                  pathRole: 'primary',
                  confidence: 'manual',
                  hiddenHops: item.hops,
                });
              }
            }
          }
        }
      }
    }

    return { vertices: verts, edges: renderEdges, svgViewBox: viewBoxStr };
  }, [allNodes, infraDevices, wiredEndpoints, activeLinks, showUnmanaged, showMeshPaths, showWiredDevices, hlVLANNum, activeCustomPositions]);

  const vertexMap = useMemo(() => new Map(vertices.map((v) => [v.key, v])), [vertices]);

  // Compute exact border anchor points & external port-number badge positions so lines
  // emerge directly out of each device's port number without overlapping.
  const edgeGeometryMap = useMemo(() => {
    const result = new Map<string, EdgeGeometry>();
    type SlotEntry = {
      edgeKey: string;
      end: 'src' | 'dst';
      vertex: GraphVertex;
      peer: GraphVertex;
      side: AnchorSide;
      rawPort: string;
      portLabel: string;
    };

    // Detect if two different raw port names on the same vertex collapse to the same short number
    const labelRawPortsByVertex = new Map<string, Map<string, Set<string>>>();
    const recordLabel = (vKey: string, rawPort: string, shortLabel: string) => {
      if (!shortLabel) return;
      if (!labelRawPortsByVertex.has(vKey)) labelRawPortsByVertex.set(vKey, new Map());
      const byLabel = labelRawPortsByVertex.get(vKey)!;
      if (!byLabel.has(shortLabel)) byLabel.set(shortLabel, new Set());
      byLabel.get(shortLabel)!.add(rawPort.toLowerCase());
    };

    for (const e of edges) {
      if (e.sourcePort) recordLabel(e.sourceKey, e.sourcePort, formatPortBadge(e.sourcePort, e.medium));
      if (e.targetPort) recordLabel(e.targetKey, e.targetPort, formatPortBadge(e.targetPort, e.medium));
    }

    const resolvePortLabel = (vKey: string, rawPort: string | undefined, medium: string): string => {
      const short = formatPortBadge(rawPort, medium);
      if (!short || !rawPort) return '';
      const rawSet = labelRawPortsByVertex.get(vKey)?.get(short);
      if (rawSet && rawSet.size > 1) {
        return rawPort.trim().slice(0, 5);
      }
      return short;
    };

    const grouped = new Map<string, SlotEntry[]>();
    const addEntry = (entry: SlotEntry) => {
      const gKey = `${entry.vertex.key}|${entry.side}`;
      grouped.set(gKey, [...(grouped.get(gKey) ?? []), entry]);
    };

    for (const e of edges) {
      const src = vertexMap.get(e.sourceKey);
      const dst = vertexMap.get(e.targetKey);
      if (!src || !dst) continue;
      addEntry({
        edgeKey: e.key,
        end: 'src',
        vertex: src,
        peer: dst,
        side: chooseSide(src, dst),
        rawPort: e.sourcePort?.trim() ?? '',
        portLabel: resolvePortLabel(e.sourceKey, e.sourcePort, e.medium),
      });
      addEntry({
        edgeKey: e.key,
        end: 'dst',
        vertex: dst,
        peer: src,
        side: chooseSide(dst, src),
        rawPort: e.targetPort?.trim() ?? '',
        portLabel: resolvePortLabel(e.targetKey, e.targetPort, e.medium),
      });
    }

    const computedEnds = new Map<string, EdgeEndGeometry>();
    for (const entries of grouped.values()) {
      const side = entries[0].side;
      const horizontal = side === 'top' || side === 'bottom';
      entries.sort((a, b) => {
        const primary = horizontal ? a.peer.x - b.peer.x : a.peer.y - b.peer.y;
        if (primary !== 0) return primary;
        const pDiff = parsePortSortNum(a.portLabel) - parsePortSortNum(b.portLabel);
        if (pDiff !== 0) return pDiff;
        return a.edgeKey.localeCompare(b.edgeKey);
      });

      const count = entries.length;
      const maxSpan = horizontal ? 136 : 44;
      const idealStep = horizontal ? 34 : 24;
      const span = count > 1 ? Math.min(maxSpan, (count - 1) * idealStep) : 0;

      entries.forEach((entry, idx) => {
        const offset = count === 1 ? 0 : -span / 2 + (idx / (count - 1)) * span;
        let bx = entry.vertex.x;
        let by = entry.vertex.y;
        let px = bx;
        let py = by;

        if (side === 'bottom') {
          bx = entry.vertex.x + offset;
          by = entry.vertex.y + NODE_HALF_H;
          px = bx;
          py = by + 11;
        } else if (side === 'top') {
          bx = entry.vertex.x + offset;
          by = entry.vertex.y - NODE_HALF_H;
          px = bx;
          py = by - 11;
        } else if (side === 'right') {
          bx = entry.vertex.x + NODE_HALF_W;
          by = entry.vertex.y + offset;
          px = bx + 12;
          py = by;
        } else {
          bx = entry.vertex.x - NODE_HALF_W;
          by = entry.vertex.y + offset;
          px = bx - 12;
          py = by;
        }

        const hasPort = entry.portLabel.length > 0;
        computedEnds.set(`${entry.edgeKey}|${entry.end}`, {
          bx,
          by,
          px,
          py,
          lx: hasPort ? px : bx,
          ly: hasPort ? py : by,
          portLabel: entry.portLabel,
          rawPort: entry.rawPort,
        });
      });
    }

    for (const e of edges) {
      const srcEnd = computedEnds.get(`${e.key}|src`);
      const dstEnd = computedEnds.get(`${e.key}|dst`);
      if (srcEnd && dstEnd) {
        result.set(e.key, { src: srcEnd, dst: dstEnd });
      }
    }
    return result;
  }, [edges, vertexMap]);
  const selectedVertex = selectedVertexKey ? vertexMap.get(selectedVertexKey) ?? null : null;
  const selectedOpenWRTNode =
    selectedVertex?.kind === 'node' ? allNodes.find((n) => n.id === selectedVertex.id) ?? null : null;
  const selectedTopoDevice =
    selectedVertex?.kind === 'topology_device' ? allTopoDevices.find((d) => d.id === selectedVertex.id) ?? null : null;

  const matchingVertexKeys = useMemo(() => {
    if (hlVLANNum === null) return null;
    const set = new Set<string>();
    for (const e of edges) {
      if (e.vlanIDs.includes(hlVLANNum)) {
        set.add(e.sourceKey);
        set.add(e.targetKey);
      }
    }
    return set;
  }, [edges, hlVLANNum]);

  const allEndpoints = useMemo(() => {
    const list: { key: string; label: string }[] = [];
    for (const n of allNodes) list.push({ key: `node:${n.id}`, label: `${n.display_name} (OpenWRT)` });
    for (const d of allTopoDevices) list.push({ key: `topology_device:${d.id}`, label: `${d.name} (${d.device_type})` });
    return list;
  }, [allNodes, allTopoDevices]);

  const endpointLabelByKey = useMemo(
    () => new Map(allEndpoints.map((e) => [e.key, e.label])),
    [allEndpoints],
  );

  // Build physical port inventory (name + connected peer if occupied) per OpenWRT node / dumb device.
  const portsByEndpoint = useMemo(() => {
    const map = new Map<string, { name: string; occupiedBy?: string }[]>();

    const occupiedMap = new Map<string, Map<string, string>>(); // endpointKey -> (portName -> peerLabel)
    const markOccupied = (epKey: string, port: string | undefined, peerKey: string) => {
      if (!port) return;
      const p = port.trim();
      if (!p) return;
      if (!occupiedMap.has(epKey)) occupiedMap.set(epKey, new Map());
      occupiedMap.get(epKey)!.set(p, endpointLabelByKey.get(peerKey) ?? peerKey);
    };
    for (const l of activeLinks) {
      if (l.medium === 'moca' || l.medium === 'wireless_mesh' || l.medium === 'wireless_backhaul') {
        continue;
      }
      const sk = `${l.source_kind}:${l.source_id}`;
      const tk = `${l.target_kind}:${l.target_id}`;
      if (l.source_port?.trim().toLowerCase() !== 'coax') markOccupied(sk, l.source_port, tk);
      if (l.target_port?.trim().toLowerCase() !== 'coax') markOccupied(tk, l.target_port, sk);
    }

    for (const n of allNodes) {
      const epKey = `node:${n.id}`;
      const occ = occupiedMap.get(epKey) ?? new Map<string, string>();
      const portOrder: string[] = [];
      const seen = new Set<string>();
      const push = (p: string) => {
        if (p && !seen.has(p)) {
          seen.add(p);
          portOrder.push(p);
        }
      };

      // Include discovered DSA/bridge VLAN port names first.
      for (const v of env?.vlans ?? []) {
        if (v.node_id !== n.id) continue;
        for (const vp of v.ports) push(vp.port_name);
      }
      // Include any ports already referenced on links.
      for (const p of occ.keys()) push(p);
      // Fill up to user-specified port_count with numbered ports (lan1..lanN or port 1..N).
      const targetCount = n.port_count || 0;
      for (let i = 1; portOrder.length < targetCount && i <= targetCount + 8; i++) {
        push(`port${i}`);
      }
      map.set(
        epKey,
        portOrder.map((name) => ({ name, occupiedBy: occ.get(name) })),
      );
    }

    for (const d of allTopoDevices) {
      const epKey = `topology_device:${d.id}`;
      const occ = occupiedMap.get(epKey) ?? new Map<string, string>();
      const portOrder: string[] = [];
      const seen = new Set<string>();
      const push = (p: string) => {
        if (p && !seen.has(p)) {
          seen.add(p);
          portOrder.push(p);
        }
      };
      for (let i = 1; i <= (d.port_count || 0); i++) push(`port${i}`);
      for (const p of occ.keys()) push(p);
      map.set(
        epKey,
        portOrder.map((name) => ({ name, occupiedBy: occ.get(name) })),
      );
    }
    return map;
  }, [allNodes, allTopoDevices, activeLinks, env?.vlans, endpointLabelByKey]);

  const canEditSelectedPorts = Boolean(
    selectedOpenWRTNode || (selectedTopoDevice && selectedTopoDevice.category === 'infrastructure'),
  );

  useEffect(() => {
    if (selectedOpenWRTNode) {
      setPortCountDraft(selectedOpenWRTNode.port_count ? String(selectedOpenWRTNode.port_count) : '');
    } else if (selectedTopoDevice && selectedTopoDevice.category === 'infrastructure') {
      setPortCountDraft(selectedTopoDevice.port_count ? String(selectedTopoDevice.port_count) : '');
    } else {
      setPortCountDraft('');
    }
  }, [selectedOpenWRTNode, selectedTopoDevice]);

  const handleSavePortCount = async () => {
    const parsed = Number.parseInt(portCountDraft, 10);
    const count = Number.isNaN(parsed) ? 0 : Math.max(0, Math.min(64, parsed));
    setSavingPorts(true);
    try {
      if (selectedOpenWRTNode) {
        await api.updateNodePorts(selectedOpenWRTNode.id, count);
        setSnack(`Set ${selectedOpenWRTNode.display_name} to ${count} physical port(s)`);
      } else if (selectedTopoDevice) {
        await api.updateTopologyDevice(selectedTopoDevice.id, {
          name: selectedTopoDevice.name,
          device_type: selectedTopoDevice.device_type,
          category: selectedTopoDevice.category,
          linked_device_id: selectedTopoDevice.linked_device_id,
          manufacturer: selectedTopoDevice.manufacturer,
          model: selectedTopoDevice.model,
          port_count: count,
          icon: selectedTopoDevice.icon,
          ip_address: selectedTopoDevice.ip_address,
          mac_address: selectedTopoDevice.mac_address,
          location: selectedTopoDevice.location,
          vlan_ids: selectedTopoDevice.vlan_ids,
          notes: selectedTopoDevice.notes,
          management_url: selectedTopoDevice.management_url,
        });
        setSnack(`Set ${selectedTopoDevice.name} to ${count} physical port(s)`);
      }
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to update port count');
    } finally {
      setSavingPorts(false);
    }
  };

  const handleChangeSelectedIcon = async (nextIcon: string) => {
    setSavingIcon(true);
    try {
      if (selectedOpenWRTNode) {
        await api.updateNodeIcon(selectedOpenWRTNode.id, nextIcon);
        setSnack(`Updated icon for ${selectedOpenWRTNode.display_name}`);
      } else if (selectedTopoDevice) {
        await api.updateTopologyDevice(selectedTopoDevice.id, {
          name: selectedTopoDevice.name,
          device_type: selectedTopoDevice.device_type,
          category: selectedTopoDevice.category,
          linked_device_id: selectedTopoDevice.linked_device_id,
          manufacturer: selectedTopoDevice.manufacturer,
          model: selectedTopoDevice.model,
          port_count: selectedTopoDevice.port_count,
          icon: nextIcon,
          ip_address: selectedTopoDevice.ip_address,
          mac_address: selectedTopoDevice.mac_address,
          location: selectedTopoDevice.location,
          vlan_ids: selectedTopoDevice.vlan_ids,
          notes: selectedTopoDevice.notes,
          management_url: selectedTopoDevice.management_url,
        });
        setSnack(`Updated icon for ${selectedTopoDevice.name}`);
      }
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to update icon');
    } finally {
      setSavingIcon(false);
    }
  };

  const handleResetLayout = async () => {
    try {
      setLocalLayout(null);
      latestPositionsRef.current = null;
      await api.clearTopologyLayout();
      setSnack('Reset map to automatic non-overlapping layout');
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to reset layout');
    }
  };

  const openAttachPortDialog = (endpointKey: string, label: string, portName: string) => {
    const others = allEndpoints.filter((ep) => ep.key !== endpointKey);
    const defaultTarget = others[0]?.key ?? '';
    const firstFreeTargetPort =
      defaultTarget
        ? (portsByEndpoint.get(defaultTarget) ?? []).find((s) => !s.occupiedBy)?.name ?? ''
        : '';

    // Auto-prefill VLANs from the clicked OpenWRT port or dumb device
    const prefillSet = new Set<number>();
    if (endpointKey.startsWith('node:')) {
      const nodeId = endpointKey.slice('node:'.length);
      for (const v of env?.vlans ?? []) {
        if (v.node_id === nodeId && v.ports.some((p) => p.port_name === portName)) {
          prefillSet.add(v.vlan_id);
        }
      }
    } else if (endpointKey.startsWith('topology_device:')) {
      const devId = endpointKey.slice('topology_device:'.length);
      const dev = allTopoDevices.find((d) => d.id === devId);
      for (const vid of dev?.vlan_ids ?? []) prefillSet.add(vid);
    }

    setAttachPortCtx({ endpointKey, label, portName });
    setAttachMode(others.length > 0 ? 'existing' : 'new');
    setAttachTargetKey(defaultTarget);
    setAttachTargetPort(firstFreeTargetPort);
    setAttachMedium('wired');
    setAttachVLANs([...prefillSet].sort((a, b) => a - b).join(', '));
    setAttachNewCategory('infrastructure');
    setAttachNewName('');
    setAttachNewType('unmanaged_switch');
    setAttachNewLocation('');
    setAttachNewPortCount('4');
    setAttachNewDevicePort('port1');
  };

  const checkPortConflicts = useCallback(
    (
      srcKey: string,
      srcPortRaw: string,
      dstKey: string,
      dstPortRaw: string,
      medium: string,
      excludeLinkId?: string,
    ): {
      sameLink: TopologyLink | null;
      conflicts: { endpointLabel: string; portName: string; peerLabel: string; peerPort: string }[];
    } => {
      const isSharedBus = (m: string, p: string) =>
        m === 'moca' ||
        m === 'powerline' ||
        m === 'wireless_mesh' ||
        m === 'wireless_backhaul' ||
        p.trim().toLowerCase() === 'coax';
      const isWireless = medium === 'wireless_mesh' || medium === 'wireless_backhaul';
      const srcPort = srcPortRaw.trim();
      const dstPort = dstPortRaw.trim();
      if (isWireless || (!srcPort && !dstPort && medium !== 'moca')) {
        return { sameLink: null, conflicts: [] };
      }

      const eq = (a: string, b: string) => a.trim().toLowerCase() === b.trim().toLowerCase();
      let sameLink: TopologyLink | null = null;

      if (!excludeLinkId && dstKey) {
        for (const l of activeLinks) {
          if (l.medium === 'wireless_mesh' || l.medium === 'wireless_backhaul') continue;
          const lSrc = `${l.source_kind}:${l.source_id}`;
          const lDst = `${l.target_kind}:${l.target_id}`;
          const sameDir = lSrc === srcKey && lDst === dstKey;
          const revDir = lSrc === dstKey && lDst === srcKey;
          if (!sameDir && !revDir) continue;
          if (medium === 'moca' && l.medium === 'moca') {
            sameLink = l;
            break;
          }

          const eOnSrc = (revDir ? l.target_port : l.source_port)?.trim() ?? '';
          const eOnDst = (revDir ? l.source_port : l.target_port)?.trim() ?? '';
          const srcMatch = Boolean(srcPort) && eq(eOnSrc, srcPort);
          const dstMatch = Boolean(dstPort) && eq(eOnDst, dstPort);
          const srcClash = Boolean(srcPort) && Boolean(eOnSrc) && !eq(eOnSrc, srcPort);
          const dstClash = Boolean(dstPort) && Boolean(eOnDst) && !eq(eOnDst, dstPort);
          if ((srcMatch || dstMatch) && !srcClash && !dstClash) {
            sameLink = l;
            break;
          }
        }
      }

      const srcShared = isSharedBus(medium, srcPort);
      const dstShared = isSharedBus(medium, dstPort);
      const conflicts: { endpointLabel: string; portName: string; peerLabel: string; peerPort: string }[] = [];
      for (const l of activeLinks) {
        if (l.id === excludeLinkId || l.id === sameLink?.id) continue;
        if (l.medium === 'wireless_mesh' || l.medium === 'wireless_backhaul') continue;
        const lSrc = `${l.source_kind}:${l.source_id}`;
        const lDst = `${l.target_kind}:${l.target_id}`;
        const lSrcPort = l.source_port?.trim() ?? '';
        const lDstPort = l.target_port?.trim() ?? '';

        const samePair = Boolean(dstKey) && ((lSrc === srcKey && lDst === dstKey) || (lSrc === dstKey && lDst === srcKey));
        if (samePair && !l.manual_override) continue;

        if (!srcShared && srcPort) {
          if (lSrc === srcKey && !isSharedBus(l.medium, lSrcPort) && eq(lSrcPort, srcPort)) {
            conflicts.push({
              endpointLabel: endpointLabelByKey.get(srcKey) ?? srcKey,
              portName: lSrcPort,
              peerLabel: endpointLabelByKey.get(lDst) ?? lDst,
              peerPort: lDstPort,
            });
          } else if (lDst === srcKey && !isSharedBus(l.medium, lDstPort) && eq(lDstPort, srcPort)) {
            conflicts.push({
              endpointLabel: endpointLabelByKey.get(srcKey) ?? srcKey,
              portName: lDstPort,
              peerLabel: endpointLabelByKey.get(lSrc) ?? lSrc,
              peerPort: lSrcPort,
            });
          }
        }
        if (!dstShared && dstKey && dstPort) {
          if (lSrc === dstKey && !isSharedBus(l.medium, lSrcPort) && eq(lSrcPort, dstPort)) {
            conflicts.push({
              endpointLabel: endpointLabelByKey.get(dstKey) ?? dstKey,
              portName: lSrcPort,
              peerLabel: endpointLabelByKey.get(lDst) ?? lDst,
              peerPort: lDstPort,
            });
          } else if (lDst === dstKey && !isSharedBus(l.medium, lDstPort) && eq(lDstPort, dstPort)) {
            conflicts.push({
              endpointLabel: endpointLabelByKey.get(dstKey) ?? dstKey,
              portName: lDstPort,
              peerLabel: endpointLabelByKey.get(lSrc) ?? lSrc,
              peerPort: lSrcPort,
            });
          }
        }
      }
      return { sameLink, conflicts };
    },
    [activeLinks, endpointLabelByKey],
  );

  const handleAttachPortSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!attachPortCtx) return;
    const ctx = attachPortCtx;
    const parsedVLANs = parseVLANList(attachVLANs);
    const [sk, sid] = ctx.endpointKey.split(':') as ['node' | 'topology_device', string];

    if (attachMode === 'existing') {
      if (!attachTargetKey) return;
      const [tk, tid] = attachTargetKey.split(':') as ['node' | 'topology_device', string];
      const targetPortTrim = attachTargetPort.trim();
      const targetLabel = endpointLabelByKey.get(attachTargetKey) ?? attachTargetKey;

      const executeExisting = async (replaceConflicting: boolean, mergedExisting: boolean) => {
        const payload: TopologyLinkInput = {
          source_kind: sk,
          source_id: sid,
          source_port: ctx.portName,
          target_kind: tk,
          target_id: tid,
          target_port: targetPortTrim,
          medium: attachMedium,
          vlan_ids: parsedVLANs,
          path_role: attachMedium === 'wireless_mesh' ? 'mesh_peer' : 'primary',
          confidence: 'manual',
          manual_override: true,
          suppressed: false,
          replace_conflicting: replaceConflicting,
        };
        await api.createTopologyLink(payload);
        if (tk === 'topology_device') {
          const targetDev = allTopoDevices.find((d) => d.id === tid);
          if (targetDev?.category === 'infrastructure') setShowUnmanaged(true);
          if (targetDev?.category === 'wired_endpoint') setShowWiredDevices(true);
        }
        if (attachMedium === 'wireless_mesh') setShowMeshPaths(true);
        setAttachPortCtx(null);
        setSnack(
          mergedExisting
            ? `Updated existing connection between ${ctx.label} (${ctx.portName}) and ${targetLabel}`
            : `Connected ${ctx.label} (${ctx.portName}) to ${targetLabel}`,
        );
        await load();
      };

      const { sameLink, conflicts } = checkPortConflicts(
        ctx.endpointKey,
        ctx.portName,
        attachTargetKey,
        targetPortTrim,
        attachMedium,
      );
      if (conflicts.length > 0) {
        setPortConflictPrompt({
          conflicts,
          targetSummary: `${ctx.label} (${ctx.portName}) ↔ ${targetLabel}${targetPortTrim ? ` (${targetPortTrim})` : ''}`,
          onConfirm: () => executeExisting(true, Boolean(sameLink)),
        });
        return;
      }
      try {
        await executeExisting(false, Boolean(sameLink));
      } catch (err) {
        setError(err instanceof Error ? err.message : 'Failed to connect port');
      }
      return;
    }

    const executeNew = async (replaceConflicting: boolean) => {
      const parsedPorts = Number.parseInt(attachNewPortCount, 10);
      const created = await api.createTopologyDevice({
        name: attachNewName.trim(),
        device_type: attachNewType,
        category: attachNewCategory,
        port_count: attachNewCategory === 'infrastructure' && !Number.isNaN(parsedPorts) ? Math.max(0, Math.min(64, parsedPorts)) : 0,
        location: attachNewLocation.trim(),
        vlan_ids: parsedVLANs,
      });
      await api.createTopologyLink({
        source_kind: sk,
        source_id: sid,
        source_port: ctx.portName,
        target_kind: 'topology_device',
        target_id: created.id,
        target_port: attachNewDevicePort.trim(),
        medium: attachMedium,
        vlan_ids: parsedVLANs,
        path_role: 'primary',
        confidence: 'manual',
        manual_override: true,
        suppressed: false,
        replace_conflicting: replaceConflicting,
      });
      if (attachNewCategory === 'infrastructure') setShowUnmanaged(true);
      if (attachNewCategory === 'wired_endpoint') setShowWiredDevices(true);
      setAttachPortCtx(null);
      setSelectedVertexKey(`topology_device:${created.id}`);
      setSnack(`Added ${created.name} on ${ctx.label} (${ctx.portName})`);
      await load();
    };

    const { conflicts } = checkPortConflicts(ctx.endpointKey, ctx.portName, '', '', attachMedium);
    if (conflicts.length > 0) {
      setPortConflictPrompt({
        conflicts,
        targetSummary: `${ctx.label} (${ctx.portName}) ↔ ${attachNewName.trim()}${attachNewDevicePort.trim() ? ` (${attachNewDevicePort.trim()})` : ''}`,
        onConfirm: () => executeNew(true),
      });
      return;
    }
    try {
      await executeNew(false);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to connect port');
    }
  };

  const mocaAdapters = useMemo(
    () => infraDevices.filter((d) => d.device_type === 'moca_adapter'),
    [infraDevices],
  );

  const openMoCACoaxDialog = (source: TopologyDevice) => {
    const existingPeers = new Set<string>();
    const existingVLANs = new Set<number>(source.vlan_ids);
    for (const l of activeLinks) {
      if (l.medium !== 'moca') continue;
      const isSrc = l.source_kind === 'topology_device' && l.source_id === source.id;
      const isDst = l.target_kind === 'topology_device' && l.target_id === source.id;
      if (!isSrc && !isDst) continue;
      const peerKind = isSrc ? l.target_kind : l.source_kind;
      const peerId = isSrc ? l.target_id : l.source_id;
      if (peerKind === 'topology_device' && mocaAdapters.some((m) => m.id === peerId)) {
        existingPeers.add(peerId);
        for (const vid of l.vlan_ids) existingVLANs.add(vid);
      }
    }
    setMocaCoaxSource(source);
    setMocaSelectedPeerIDs([...existingPeers]);
    setMocaCoaxVLANs([...existingVLANs].sort((a, b) => a - b).join(', '));
    setMocaQuickName('');
    setMocaQuickLocation('');
  };

  const handleQuickAddMoCAPeer = async () => {
    const name = mocaQuickName.trim();
    if (!name) return;
    try {
      const parsedVLANs = parseVLANList(mocaCoaxVLANs);
      const created = await api.createTopologyDevice({
        name,
        device_type: 'moca_adapter',
        category: 'infrastructure',
        port_count: 1,
        location: mocaQuickLocation.trim(),
        vlan_ids: parsedVLANs,
      });
      setMocaSelectedPeerIDs((prev) => (prev.includes(created.id) ? prev : [...prev, created.id]));
      setMocaQuickName('');
      setMocaQuickLocation('');
      setSnack(`Created ${created.name} — ready to connect via Coax`);
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to create MoCA adapter');
    }
  };

  const handleSaveMoCACoax = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!mocaCoaxSource) return;
    setSavingMoCACoax(true);
    try {
      const parsedVLANs = parseVLANList(mocaCoaxVLANs);
      const selectedSet = new Set(mocaSelectedPeerIDs);

      // Map existing MoCA coax links between mocaCoaxSource and other MoCA adapters.
      const existingLinkByPeer = new Map<string, TopologyLink>();
      for (const l of activeLinks) {
        if (l.medium !== 'moca') continue;
        const isSrc = l.source_kind === 'topology_device' && l.source_id === mocaCoaxSource.id;
        const isDst = l.target_kind === 'topology_device' && l.target_id === mocaCoaxSource.id;
        if (!isSrc && !isDst) continue;
        const peerKind = isSrc ? l.target_kind : l.source_kind;
        const peerId = isSrc ? l.target_id : l.source_id;
        if (peerKind === 'topology_device' && mocaAdapters.some((m) => m.id === peerId)) {
          existingLinkByPeer.set(peerId, l);
        }
      }

      // Create or update coax link for every checked MoCA peer.
      for (const peerId of selectedSet) {
        const existing = existingLinkByPeer.get(peerId);
        const payload: TopologyLinkInput = {
          source_kind: 'topology_device',
          source_id: mocaCoaxSource.id,
          source_port: 'coax',
          target_kind: 'topology_device',
          target_id: peerId,
          target_port: 'coax',
          medium: 'moca',
          vlan_ids: parsedVLANs,
          path_role: 'primary',
          confidence: 'manual',
          manual_override: true,
          suppressed: false,
        };
        if (existing) {
          await api.updateTopologyLink(existing.id, payload);
        } else {
          await api.createTopologyLink(payload);
        }
      }

      // Disconnect any previously coax-linked MoCA peers that were unchecked.
      for (const [peerId, link] of existingLinkByPeer.entries()) {
        if (!selectedSet.has(peerId)) {
          await api.deleteTopologyLink(link.id);
        }
      }

      setShowUnmanaged(true);
      setMocaCoaxSource(null);
      setSnack(`Updated Coax connections for ${mocaCoaxSource.name} (${selectedSet.size} peer${selectedSet.size === 1 ? '' : 's'})`);
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to update MoCA Coax connections');
    } finally {
      setSavingMoCACoax(false);
    }
  };

  const renderVLANChipPicker = (value: string, onChange: (next: string) => void) => {
    if (availableVLANs.length === 0) return null;
    const selected = new Set(parseVLANList(value));
    const toggleVLAN = (vid: number) => {
      const next = new Set(selected);
      if (next.has(vid)) next.delete(vid);
      else next.add(vid);
      onChange([...next].sort((a, b) => a - b).join(', '));
    };
    return (
      <Box>
        <Typography variant="caption" color="text.secondary" display="block" mb={0.5}>
          Quick-select VLANs carried on this connection:
        </Typography>
        <Stack direction="row" spacing={0.75} flexWrap="wrap" useFlexGap>
          {availableVLANs.map((vid) => {
            const active = selected.has(vid);
            const color = vlanColorMap.get(vid) ?? theme.palette.primary.main;
            const name = vlanNameMap.get(vid);
            return (
              <Chip
                key={vid}
                size="small"
                clickable
                variant={active ? 'filled' : 'outlined'}
                label={name ? `VLAN ${vid} · ${name}` : `VLAN ${vid}`}
                onClick={() => toggleVLAN(vid)}
                sx={{
                  borderColor: color,
                  bgcolor: active ? color : 'transparent',
                  color: active ? '#ffffff' : 'text.primary',
                  fontWeight: active ? 700 : 500,
                  '&:hover': { bgcolor: active ? color : 'action.hover' },
                }}
              />
            );
          })}
        </Stack>
      </Box>
    );
  };

  const openAddDeviceDialog = (
    category: 'infrastructure' | 'wired_endpoint',
    attachToKey = '',
    prefillVLANs: number[] = [],
    attachPort = '',
  ) => {
    setEditingDevice(null);
    setDeviceCategory(category);
    setDevType(category === 'infrastructure' ? 'moca_adapter' : 'desktop');
    setDevLinkMedium(category === 'infrastructure' ? 'moca' : 'wired');
    setDevName('');
    setDevIcon('');
    setDevLocation('');
    setDevManufacturer('');
    setDevModel('');
    setDevPortCount(category === 'infrastructure' ? '1' : '');
    setDevIP('');
    setDevMAC('');
    setDevNotes('');
    setDevMgmtURL('');
    setDevVLANs(prefillVLANs.join(', '));
    setDevAttachTo(attachToKey);
    setDevAttachPort(attachPort);
    setDevTargetPort(category === 'infrastructure' ? 'port1' : '');
    setDevMoCAPeers([]);
    setAddDeviceOpen(true);
  };

  const openEditDeviceDialog = (dev: TopologyDevice) => {
    setEditingDevice(dev);
    setDeviceCategory(dev.category);
    setDevType(dev.device_type);
    setDevName(dev.name);
    setDevIcon(dev.icon ?? '');
    setDevLocation(dev.location ?? '');
    setDevManufacturer(dev.manufacturer ?? '');
    setDevModel(dev.model ?? '');
    setDevPortCount(dev.port_count ? String(dev.port_count) : '');
    setDevIP(dev.ip_address ?? '');
    setDevMAC(dev.mac_address ?? '');
    setDevNotes(dev.notes ?? '');
    setDevMgmtURL(dev.management_url ?? '');
    setDevVLANs(dev.vlan_ids.join(', '));
    setDevAttachTo('');
    setDevAttachPort('');
    setAddDeviceOpen(true);
  };

  const openAddLinkDialog = (defaultSourceKey = '') => {
    setEditingLink(null);
    setLinkSource(defaultSourceKey);
    setLinkTarget('');
    setLinkMedium('wired');
    setLinkVLANs('');
    setLinkSourcePort('');
    setLinkTargetPort('');
    setLinkDialogOpen(true);
  };

  const openEditLinkDialog = (link: TopologyLink) => {
    setEditingLink(link);
    setLinkSource(`${link.source_kind}:${link.source_id}`);
    setLinkTarget(`${link.target_kind}:${link.target_id}`);
    setLinkMedium(link.medium);
    setLinkVLANs(link.vlan_ids.join(', '));
    setLinkSourcePort(link.source_port ?? '');
    setLinkTargetPort(link.target_port ?? '');
    setLinkDialogOpen(true);
  };

  const handleAddDevice = async (e: React.FormEvent) => {
    e.preventDefault();
    const parsedVLANs = parseVLANList(devVLANs);
    const parsedPorts = Number.parseInt(devPortCount, 10);
    const input: TopologyDeviceInput = {
      name: devName.trim(),
      device_type: devType,
      category: deviceCategory,
      manufacturer: devManufacturer.trim(),
      model: devModel.trim(),
      port_count: Number.isNaN(parsedPorts) ? 0 : parsedPorts,
      icon: devIcon,
      ip_address: devIP.trim(),
      mac_address: devMAC.trim(),
      location: devLocation.trim(),
      vlan_ids: parsedVLANs,
      notes: devNotes.trim(),
      management_url: devMgmtURL.trim(),
    };

    if (editingDevice) {
      try {
        const updated = await api.updateTopologyDevice(editingDevice.id, input);
        setAddDeviceOpen(false);
        setEditingDevice(null);
        setSelectedVertexKey(`topology_device:${updated.id}`);
        setSnack(`Updated ${updated.name}`);
        await load();
      } catch (err) {
        setError(err instanceof Error ? err.message : 'Failed to save device');
      }
      return;
    }

    const executeCreate = async (replaceConflicting: boolean) => {
      const created = await api.createTopologyDevice(input);
      if (devAttachTo) {
        const [kind, id] = devAttachTo.split(':') as ['node' | 'topology_device', string];
        await api.createTopologyLink({
          source_kind: kind,
          source_id: id,
          source_port: devAttachPort.trim(),
          target_kind: 'topology_device',
          target_id: created.id,
          target_port: devTargetPort.trim(),
          medium: devLinkMedium,
          vlan_ids: parsedVLANs,
          path_role: 'primary',
          confidence: 'manual',
          manual_override: true,
          suppressed: false,
          replace_conflicting: replaceConflicting,
        });
      }
      if (devType === 'moca_adapter' && devMoCAPeers.length > 0) {
        for (const peerId of devMoCAPeers) {
          await api.createTopologyLink({
            source_kind: 'topology_device',
            source_id: created.id,
            source_port: 'coax',
            target_kind: 'topology_device',
            target_id: peerId,
            target_port: 'coax',
            medium: 'moca',
            vlan_ids: parsedVLANs,
            path_role: 'primary',
            confidence: 'manual',
            manual_override: true,
            suppressed: false,
          });
        }
      }
      if (deviceCategory === 'infrastructure') setShowUnmanaged(true);
      if (deviceCategory === 'wired_endpoint') setShowWiredDevices(true);
      setAddDeviceOpen(false);
      setSelectedVertexKey(`topology_device:${created.id}`);
      setSnack(`Added ${created.name} to topology`);
      await load();
    };

    if (devAttachTo && devAttachPort.trim()) {
      const { conflicts } = checkPortConflicts(devAttachTo, devAttachPort.trim(), '', '', devLinkMedium);
      if (conflicts.length > 0) {
        const parentLabel = endpointLabelByKey.get(devAttachTo) ?? devAttachTo;
        setPortConflictPrompt({
          conflicts,
          targetSummary: `${parentLabel} (${devAttachPort.trim()}) ↔ ${input.name}${devTargetPort.trim() ? ` (${devTargetPort.trim()})` : ''}`,
          onConfirm: () => executeCreate(true),
        });
        return;
      }
    }

    try {
      await executeCreate(false);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to save device');
    }
  };

  const handleSaveLink = async (e: React.FormEvent) => {
    e.preventDefault();
    const [sk, sid] = linkSource.split(':') as ['node' | 'topology_device', string];
    const [tk, tid] = linkTarget.split(':') as ['node' | 'topology_device', string];
    const srcPort = linkSourcePort.trim();
    const dstPort = linkTargetPort.trim();

    const executeSave = async (replaceConflicting: boolean, mergedExisting: boolean) => {
      const payload: TopologyLinkInput = {
        source_kind: sk,
        source_id: sid,
        source_port: srcPort,
        target_kind: tk,
        target_id: tid,
        target_port: dstPort,
        medium: linkMedium,
        vlan_ids: parseVLANList(linkVLANs),
        path_role: linkMedium === 'wireless_mesh' ? 'mesh_peer' : 'primary',
        confidence: 'manual',
        manual_override: true,
        suppressed: false,
        replace_conflicting: replaceConflicting,
      };
      if (editingLink) {
        const updated = await api.updateTopologyLink(editingLink.id, payload);
        setSelectedLink(updated);
        setSnack('Updated topology connection');
      } else {
        await api.createTopologyLink(payload);
        setSnack(mergedExisting ? 'Updated existing connection on that port' : 'Added topology connection');
      }
      if (linkMedium === 'wireless_mesh') setShowMeshPaths(true);
      setLinkDialogOpen(false);
      await load();
    };

    const { sameLink, conflicts } = checkPortConflicts(
      linkSource,
      srcPort,
      linkTarget,
      dstPort,
      linkMedium,
      editingLink?.id,
    );
    if (conflicts.length > 0) {
      const srcLabel = endpointLabelByKey.get(linkSource) ?? linkSource;
      const dstLabel = endpointLabelByKey.get(linkTarget) ?? linkTarget;
      setPortConflictPrompt({
        conflicts,
        targetSummary: `${srcLabel}${srcPort ? ` (${srcPort})` : ''} ↔ ${dstLabel}${dstPort ? ` (${dstPort})` : ''}`,
        onConfirm: () => executeSave(true, Boolean(sameLink)),
      });
      return;
    }

    try {
      await executeSave(false, Boolean(sameLink));
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to save link');
    }
  };

  const handleConfirmLink = async (link: TopologyLink) => {
    try {
      await api.updateTopologyLink(link.id, {
        ...link,
        confidence: 'manual',
        manual_override: true,
        suppressed: false,
      });
      setSelectedLink(null);
      setSnack('Confirmed topology link');
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to confirm link');
    }
  };

  const handleSuppressLink = async (link: TopologyLink) => {
    try {
      await api.updateTopologyLink(link.id, {
        ...link,
        manual_override: true,
        suppressed: true,
      });
      setSelectedLink(null);
      setSnack('Rejected/hidden link');
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to reject link');
    }
  };

  const handleInsertDevice = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!insertDialogLink) return;
    try {
      let targetDeviceId = insertDeviceId;
      if (insertMode === 'new') {
        const created = await api.createTopologyDevice({
          name: insertNewName.trim(),
          device_type: insertNewType,
          category: 'infrastructure',
          location: insertNewLocation.trim(),
          vlan_ids: insertDialogLink.vlan_ids,
        });
        targetDeviceId = created.id;
      }
      if (!targetDeviceId) return;
      await api.insertIntermediateDevice(insertDialogLink.id, targetDeviceId, insertMedium);
      setInsertDialogLink(null);
      setSelectedLink(null);
      setShowUnmanaged(true);
      setSnack('Inserted intermediate device into link');
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to insert device');
    }
  };

  const handleDeleteDevice = async (dev: TopologyDevice) => {
    if (!window.confirm(`Remove "${dev.name}" and its topology links?`)) return;
    try {
      await api.deleteTopologyDevice(dev.id);
      setSelectedVertexKey(null);
      setSnack(`Removed ${dev.name}`);
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to delete device');
    }
  };

  if (loading) {
    return (
      <Box sx={{ display: 'flex', justifyContent: 'center', py: 6 }}>
        <CircularProgress />
      </Box>
    );
  }

  return (
    <Stack spacing={2}>
      <Box>
        <Typography variant="h5">Network Topology</Typography>
        <Typography variant="body2" color="text.secondary">
          Click any node or device directly on the map to attach a dumb/MoCA device, place a wired device beneath it, or wire a new connection. Click any line to edit its VLANs or insert an intermediate device.
        </Typography>
      </Box>

      {error && <Alert severity="error">{error}</Alert>}

      {/* Progressive Detail Level & VLAN Filter Controls */}
      <Paper variant="outlined" sx={{ p: 1.5, borderRadius: 3 }}>
        <Stack
          direction={{ xs: 'column', lg: 'row' }}
          spacing={1.5}
          alignItems={{ xs: 'flex-start', lg: 'center' }}
          justifyContent="space-between"
        >
          <Stack direction="row" spacing={1.5} flexWrap="wrap" useFlexGap alignItems="center">
            <FormControlLabel
              control={<Switch checked={expandedView} onChange={(e) => handleToggleExpanded(e.target.checked)} />}
              label="Expanded View"
            />
            <Divider orientation="vertical" flexItem sx={{ display: { xs: 'none', sm: 'block' } }} />
            <FormControlLabel
              control={<Switch size="small" checked={showUnmanaged} onChange={(e) => setShowUnmanaged(e.target.checked)} />}
              label={`Unmanaged (${infraDevices.length})`}
            />
            <FormControlLabel
              control={<Switch size="small" checked={showVLANLabels} onChange={(e) => setShowVLANLabels(e.target.checked)} />}
              label="VLAN Labels"
            />
            <FormControlLabel
              control={<Switch size="small" checked={showMeshPaths} onChange={(e) => setShowMeshPaths(e.target.checked)} />}
              label="Mesh Paths"
            />
            <FormControlLabel
              control={<Switch size="small" checked={showWiredDevices} onChange={(e) => setShowWiredDevices(e.target.checked)} />}
              label={`Wired Devices (${wiredEndpoints.length})`}
            />
          </Stack>

          <FormControl size="small" sx={{ minWidth: 180 }}>
            <InputLabel id="vlan-hl-label">Filter / Highlight VLAN</InputLabel>
            <Select
              labelId="vlan-hl-label"
              label="Filter / Highlight VLAN"
              value={highlightVLAN}
              onChange={(e) => setHighlightVLAN(e.target.value)}
            >
              <MenuItem value="all">All VLANs</MenuItem>
              {availableVLANs.map((vid) => (
                <MenuItem key={vid} value={String(vid)}>
                  <Stack direction="row" spacing={1} alignItems="center">
                    <Box
                      sx={{
                        width: 10,
                        height: 10,
                        borderRadius: '50%',
                        bgcolor: vlanColorMap.get(vid),
                        flexShrink: 0,
                      }}
                    />
                    <span>
                      VLAN {vid}
                      {vlanNameMap.get(vid) ? ` (${vlanNameMap.get(vid)})` : ''}
                    </span>
                  </Stack>
                </MenuItem>
              ))}
            </Select>
          </FormControl>
        </Stack>
      </Paper>

      {/* Interactive Material Design 3 SVG Topology Canvas + Integrated VLAN Color Legend */}
      <Paper
        variant="outlined"
        sx={{
          borderRadius: 4,
          overflow: 'hidden',
          bgcolor: 'background.paper',
        }}
      >
        <Box
          sx={{
            position: 'relative',
            height: { xs: 440, md: 580 },
            cursor: draggingVertex ? 'grabbing' : dragging ? 'grabbing' : editLayoutMode ? 'default' : 'grab',
            userSelect: 'none',
            touchAction: editLayoutMode ? 'none' : 'auto',
          }}
          onPointerDown={(e) => {
            if (draggingVertex) return;
            setDragging({ startX: e.clientX, startY: e.clientY, origX: pan.x, origY: pan.y });
          }}
          onPointerMove={(e) => {
            if (draggingVertex) {
              const cur = clientToSvgCoords(e.clientX, e.clientY);
              const dx = cur.x - draggingVertex.startSvgX;
              const dy = cur.y - draggingVertex.startSvgY;
              const hasMoved = draggingVertex.moved || Math.hypot(dx, dy) > 3;
              if (!hasMoved) return;
              const nextX = Math.round(draggingVertex.origX + dx);
              const nextY = Math.round(draggingVertex.origY + dy);
              if (!draggingVertex.moved) {
                setDraggingVertex({ ...draggingVertex, moved: true });
              }
              setLocalLayout((prev) => {
                const base: Record<string, TopologyPosition> =
                  prev && prev.roster_signature === rosterSignature
                    ? { ...prev.positions }
                    : Object.fromEntries(vertices.map((vt) => [vt.key, { x: Math.round(vt.x), y: Math.round(vt.y) }]));
                base[draggingVertex.key] = { x: nextX, y: nextY };
                latestPositionsRef.current = base;
                return { roster_signature: rosterSignature, positions: base };
              });
              return;
            }
            if (!dragging) return;
            setPan({ x: dragging.origX + (e.clientX - dragging.startX), y: dragging.origY + (e.clientY - dragging.startY) });
          }}
          onPointerUp={() => {
            if (draggingVertex) {
              const wasMoved = draggingVertex.moved;
              const targetKey = draggingVertex.key;
              setDraggingVertex(null);
              if (wasMoved && latestPositionsRef.current && canEdit) {
                const toSave = latestPositionsRef.current;
                void api
                  .saveTopologyLayout(rosterSignature, toSave)
                  .then(() => setSnack('Saved custom map layout'))
                  .catch((err) => setError(err instanceof Error ? err.message : 'Failed to save layout'));
              } else if (!wasMoved) {
                setSelectedVertexKey(targetKey);
                setSelectedLink(null);
              }
            }
            setDragging(null);
          }}
          onPointerLeave={() => {
            if (draggingVertex && draggingVertex.moved && latestPositionsRef.current && canEdit) {
              const toSave = latestPositionsRef.current;
              void api.saveTopologyLayout(rosterSignature, toSave).catch(() => {});
            }
            setDraggingVertex(null);
            setDragging(null);
          }}
          onClick={() => {
            if (draggingVertex) return;
            setSelectedVertexKey(null);
            setSelectedLink(null);
          }}
        >
        {/* Integrated Floating Map Action Bar (top-left) */}
        {canEdit && (
          <Paper
            elevation={2}
            onClick={(e) => e.stopPropagation()}
            onPointerDown={(e) => e.stopPropagation()}
            sx={{
              position: 'absolute',
              top: 12,
              left: 12,
              zIndex: 2,
              p: 0.75,
              borderRadius: 999,
              display: 'flex',
              gap: 0.5,
              flexWrap: 'wrap',
              alignItems: 'center',
              bgcolor: 'background.paper',
              border: 1,
              borderColor: editLayoutMode ? 'primary.main' : 'divider',
            }}
          >
            <Tooltip title={editLayoutMode ? 'Finish arranging devices' : 'Drag devices around to arrange the map layout'}>
              <Button
                size="small"
                variant={editLayoutMode ? 'contained' : 'outlined'}
                color={editLayoutMode ? 'secondary' : 'primary'}
                startIcon={editLayoutMode ? <DoneIcon /> : <OpenWithIcon />}
                onClick={() => setEditLayoutMode((prev) => !prev)}
              >
                {editLayoutMode ? 'Done Layout' : 'Edit Layout'}
              </Button>
            </Tooltip>
            {(editLayoutMode || Boolean(activeCustomPositions)) && (
              <Tooltip title="Reset map back to automatic layout">
                <IconButton size="small" onClick={() => void handleResetLayout()}>
                  <RestartAltIcon fontSize="small" />
                </IconButton>
              </Tooltip>
            )}
            <Divider orientation="vertical" flexItem sx={{ mx: 0.25 }} />
            <Tooltip title="Add MoCA adapter, unmanaged switch, modem/ONT, etc. onto the map">
              <Button
                size="small"
                startIcon={<DeviceHubIcon />}
                onClick={() => openAddDeviceDialog('infrastructure', selectedVertexKey ?? '')}
              >
                + Dumb Device
              </Button>
            </Tooltip>
            <Tooltip title="Place a wired device at its location on the map">
              <Button
                size="small"
                startIcon={<CableIcon />}
                onClick={() => openAddDeviceDialog('wired_endpoint', selectedVertexKey ?? '')}
              >
                + Wired Device
              </Button>
            </Tooltip>
            <Tooltip title="Draw a connection carrying VLANs between two nodes/devices">
              <span>
                <Button
                  size="small"
                  variant="contained"
                  startIcon={<AddIcon />}
                  disabled={allEndpoints.length < 2}
                  onClick={() => openAddLinkDialog(selectedVertexKey ?? '')}
                >
                  Connect
                </Button>
              </span>
            </Tooltip>
          </Paper>
        )}

        {/* Integrated Floating Zoom Controls (top-right) */}
        <Paper
          elevation={2}
          onClick={(e) => e.stopPropagation()}
          onPointerDown={(e) => e.stopPropagation()}
          sx={{
            position: 'absolute',
            top: 12,
            right: 12,
            zIndex: 2,
            p: 0.5,
            borderRadius: 999,
            display: 'flex',
            alignItems: 'center',
            bgcolor: 'background.paper',
            border: 1,
            borderColor: 'divider',
          }}
        >
          <Tooltip title="Zoom in">
            <IconButton size="small" onClick={() => setZoom((z) => Math.min(2.2, +(z + 0.2).toFixed(2)))}>
              <ZoomInIcon fontSize="small" />
            </IconButton>
          </Tooltip>
          <Tooltip title="Zoom out">
            <IconButton size="small" onClick={() => setZoom((z) => Math.max(0.5, +(z - 0.2).toFixed(2)))}>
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
        </Paper>

        {/* Edit Layout Mode Banner (bottom-right of canvas) */}
        {editLayoutMode && (
          <Paper
            elevation={2}
            onClick={(e) => e.stopPropagation()}
            onPointerDown={(e) => e.stopPropagation()}
            sx={{
              position: 'absolute',
              bottom: 12,
              right: 12,
              zIndex: 2,
              px: 1.5,
              py: 0.75,
              borderRadius: 999,
              display: 'flex',
              alignItems: 'center',
              gap: 0.75,
              border: 1.5,
              borderColor: 'secondary.main',
            }}
          >
            <OpenWithIcon fontSize="small" color="secondary" />
            <Typography variant="caption" fontWeight={600}>
              Layout Edit Mode — drag devices to arrange (kept until a device is added or removed)
            </Typography>
          </Paper>
        )}

        {/* Active VLAN / Wi-Fi / Device WAN Path Indicator Badges (bottom-left of canvas) */}
        {(hlVLANNum !== null || highlightSSID !== null || Boolean(wanPathResult)) && (
          <Stack
            direction="row"
            spacing={1}
            flexWrap="wrap"
            useFlexGap
            onClick={(e) => e.stopPropagation()}
            onPointerDown={(e) => e.stopPropagation()}
            sx={{ position: 'absolute', bottom: 12, left: 12, zIndex: 2 }}
          >
            {wanPathResult && activeWANPath && (() => {
              const formatMedium = (m?: string): { label: string; isWifi: boolean } | null => {
                switch (m) {
                  case 'wireless':
                    return { label: 'Wi-Fi', isWifi: true };
                  case 'wireless_mesh':
                    return { label: 'Wi-Fi Mesh', isWifi: true };
                  case 'wireless_backhaul':
                    return { label: 'Wi-Fi Backhaul', isWifi: true };
                  case 'wired':
                    return { label: 'Wired', isWifi: false };
                  case 'moca':
                    return { label: 'MoCA (Wired)', isWifi: false };
                  case 'fiber':
                    return { label: 'Fiber (Wired)', isWifi: false };
                  case 'wan':
                    return { label: 'WAN', isWifi: false };
                  default:
                    return null;
                }
              };
              const devConn = formatMedium(activeWANPath.connection_type || activeWANPath.hops[0]?.medium);
              const devDetail = activeWANPath.hops[0]?.detail;
              return (
                <Paper
                  elevation={3}
                  sx={{
                    px: 1.5,
                    py: 0.75,
                    borderRadius: 3,
                    display: 'flex',
                    alignItems: 'center',
                    flexWrap: 'wrap',
                    gap: 0.75,
                    maxWidth: 'calc(100vw - 48px)',
                    border: 1.5,
                    borderColor: 'success.main',
                  }}
                >
                  <Typography variant="caption" fontWeight={700} color="success.main">
                    WAN Path: {wanPathResult.display_name}
                  </Typography>
                  {devConn && (
                    <Tooltip title={devDetail || devConn.label}>
                      <Chip
                        size="small"
                        icon={devConn.isWifi ? <WifiOutlinedIcon sx={{ fontSize: 13 }} /> : <SettingsEthernetOutlinedIcon sx={{ fontSize: 13 }} />}
                        label={devConn.label}
                        color={devConn.isWifi ? 'primary' : 'default'}
                        variant="outlined"
                        sx={{ height: 20, fontSize: 11, '& .MuiChip-label': { px: 0.75 } }}
                      />
                    </Tooltip>
                  )}
                  <Stack direction="row" alignItems="center" spacing={0.5} flexWrap="wrap" useFlexGap>
                    {activeWANPath.hops.map((h, idx) => {
                      const edgeMedium = idx === 1
                        ? formatMedium(activeWANPath.hops[0]?.medium || activeWANPath.connection_type)
                        : idx > 1
                          ? formatMedium(h.medium)
                          : null;
                      return (
                        <React.Fragment key={`${h.kind}-${h.id}-${idx}`}>
                          {idx > 0 && (
                            <Typography variant="caption" color="text.secondary" sx={{ display: 'inline-flex', alignItems: 'center', gap: 0.25 }}>
                              {edgeMedium ? `—${edgeMedium.label}→` : '→'}
                            </Typography>
                          )}
                          <Typography variant="caption" fontWeight={idx === 0 ? 600 : 500} color="text.primary">
                            {h.label}
                          </Typography>
                        </React.Fragment>
                      );
                    })}
                  </Stack>
                  {wanPathResult.paths.length > 1 && (
                    <Button
                      size="small"
                      variant="text"
                      sx={{ minWidth: 0, px: 0.75, py: 0, fontSize: 11 }}
                      onClick={() => setWanPathIdx((i) => (i + 1) % wanPathResult.paths.length)}
                    >
                      Switch Iface ({wanPathIdx + 1}/{wanPathResult.paths.length})
                    </Button>
                  )}
                  <IconButton size="small" sx={{ minWidth: 24, minHeight: 24, p: 0.25 }} onClick={clearWANPath}>
                    <CloseIcon fontSize="small" />
                  </IconButton>
                </Paper>
              );
            })()}
            {hlVLANNum !== null && (
              <Paper
                elevation={2}
                sx={{
                  px: 1.5,
                  py: 0.75,
                  borderRadius: 999,
                  display: 'flex',
                  alignItems: 'center',
                  gap: 1,
                  border: 1.5,
                  borderColor: vlanColorMap.get(hlVLANNum) ?? 'primary.main',
                }}
              >
                <Box
                  sx={{
                    width: 10,
                    height: 10,
                    borderRadius: '50%',
                    bgcolor: vlanColorMap.get(hlVLANNum) ?? 'primary.main',
                    flexShrink: 0,
                  }}
                />
                <Typography variant="caption" fontWeight={600}>
                  VLAN {hlVLANNum}
                  {vlanNameMap.get(hlVLANNum) ? ` (${vlanNameMap.get(hlVLANNum)})` : ''}
                </Typography>
                <IconButton size="small" sx={{ minWidth: 24, minHeight: 24, p: 0.25 }} onClick={() => setHighlightVLAN('all')}>
                  <CloseIcon fontSize="small" />
                </IconButton>
              </Paper>
            )}
            {highlightSSID !== null && (
              <Paper
                elevation={2}
                sx={{
                  px: 1.5,
                  py: 0.75,
                  borderRadius: 999,
                  display: 'flex',
                  alignItems: 'center',
                  gap: 1,
                  border: 1.5,
                  borderColor: ssidColorMap.get(highlightSSID) ?? 'secondary.main',
                }}
              >
                <svg width={14} height={14} viewBox="0 0 24 24" style={{ display: 'block', flexShrink: 0 }}>
                  <path d={WIFI_SYMBOL_PATH} fill={ssidColorMap.get(highlightSSID) ?? theme.palette.secondary.main} />
                </svg>
                <Typography variant="caption" fontWeight={600}>
                  Wi-Fi: {highlightSSID}
                </Typography>
                <IconButton size="small" sx={{ minWidth: 24, minHeight: 24, p: 0.25 }} onClick={() => setHighlightSSID(null)}>
                  <CloseIcon fontSize="small" />
                </IconButton>
              </Paper>
            )}
          </Stack>
        )}

        {vertices.length === 0 ? (
          <Box sx={{ display: 'flex', flexDirection: 'column', alignItems: 'center', justifyContent: 'center', height: '100%', p: 3, textAlign: 'center' }}>
            <Typography variant="h6" gutterBottom>
              No topology nodes yet
            </Typography>
            <Typography variant="body2" color="text.secondary">
              Add OpenWRT nodes on the Nodes page, or use <strong>+ Dumb Device</strong> right on this canvas to begin mapping.
            </Typography>
          </Box>
        ) : (
          <svg ref={svgRef} width="100%" height="100%" viewBox={svgViewBox}>
            <g ref={viewportGroupRef} transform={`translate(${pan.x}, ${pan.y}) scale(${zoom})`}>
              {/* Layer 1: Render Multicolor VLAN Connection Lines */}
              {edges.map((edge) => {
                const geom = edgeGeometryMap.get(edge.key);
                if (!geom) return null;
                const { src, dst } = geom;

                // Match ANY link that carries hlVLANNum, even if it also carries additional VLANs
                const carriesSelectedVLAN = hlVLANNum !== null && edge.vlanIDs.includes(hlVLANNum);
                const matchesHighlight = hlVLANNum === null || carriesSelectedVLAN;
                const isMesh = edge.medium === 'wireless_mesh' || edge.medium === 'wireless_backhaul';
                const isMoCA = edge.medium === 'moca';
                const isSelected = selectedLink?.id === edge.rawLink?.id && Boolean(selectedLink);
                const dashArray = isMesh || edge.hiddenHops > 0 ? '6 5' : undefined;

                const fallbackColor = isMoCA
                  ? theme.palette.warning.main
                  : isMesh
                    ? theme.palette.secondary.main
                    : theme.palette.text.secondary;

                const rawStrands: { vid: number | null; color: string }[] =
                  edge.vlanIDs.length > 0
                    ? edge.vlanIDs.map((vid) => ({
                        vid,
                        color: vlanColorMap.get(vid) ?? theme.palette.primary.main,
                      }))
                    : [{ vid: null, color: fallbackColor }];

                const accentColor =
                  carriesSelectedVLAN && hlVLANNum !== null
                    ? vlanColorMap.get(hlVLANNum) ?? theme.palette.primary.main
                    : rawStrands[0].color;

                // Perpendicular unit normal for parallel multicolor strands
                const dx = dst.lx - src.lx;
                const dy = dst.ly - src.ly;
                const len = Math.hypot(dx, dy) || 1;
                const nx = -dy / len;
                const ny = dx / len;

                const n = rawStrands.length;
                const step = n <= 3 ? 3.2 : n <= 5 ? 2.5 : 2.1;
                const baseStrandWidth = n === 1 ? 3 : n <= 3 ? 2.6 : n <= 5 ? 2.1 : 1.7;
                const totalBundleWidth = n === 1 ? baseStrandWidth : (n - 1) * step + baseStrandWidth;

                const indexedStrands = rawStrands.map((s, idx) => ({
                  ...s,
                  offset: n === 1 ? 0 : (idx - (n - 1) / 2) * step,
                  isFilteredMatch: hlVLANNum !== null && s.vid === hlVLANNum,
                }));
                // Draw filtered matching VLAN strand last so it stays crisply on top
                indexedStrands.sort((a, b) => Number(a.isFilteredMatch) - Number(b.isFilteredMatch));

                const midX = (src.lx + dst.lx) / 2;
                const midY = (src.ly + dst.ly) / 2;
                const edgeLabelParts: string[] = [];
                if (edge.hiddenHops > 0) edgeLabelParts.push(`+${edge.hiddenHops} hidden`);
                if (carriesSelectedVLAN) {
                  const othersCount = edge.vlanIDs.length - 1;
                  edgeLabelParts.push(
                    othersCount > 0 ? `VLAN ${hlVLANNum} (+${othersCount})` : `VLAN ${hlVLANNum}`,
                  );
                } else if (showVLANLabels && edge.vlanIDs.length > 0) {
                  edgeLabelParts.push(`VLAN ${edge.vlanIDs.join(',')}`);
                }
                if (isMesh) edgeLabelParts.push('Mesh');
                if (isMoCA) edgeLabelParts.push('MoCA');

                const labelText = edgeLabelParts.join(' · ');
                const pillWidth = Math.max(76, labelText.length * 6.5 + 18);

                return (
                  <g
                    key={edge.key}
                    style={{ cursor: edge.rawLink ? 'pointer' : 'default' }}
                    onClick={(e) => {
                      e.stopPropagation();
                      if (edge.rawLink) {
                        setSelectedLink(edge.rawLink);
                        setSelectedVertexKey(null);
                      }
                    }}
                  >
                    {/* Wide transparent hit area so lines & multicolor trunks are easy to click */}
                    <line
                      x1={src.lx}
                      y1={src.ly}
                      x2={dst.lx}
                      y2={dst.ly}
                      stroke="transparent"
                      strokeWidth={Math.max(18, totalBundleWidth + 10)}
                    />
                    {/* On-demand Device WAN Path primary / alternate mesh highlight halo */}
                    {((edge.rawLink && wanPathLinkIDs.has(edge.rawLink.id)) ||
                      (!edge.rawLink &&
                        wanPathVertexKeys !== null &&
                        wanPathVertexKeys.has(edge.sourceKey) &&
                        wanPathVertexKeys.has(edge.targetKey))) && (
                      <line
                        x1={src.lx}
                        y1={src.ly}
                        x2={dst.lx}
                        y2={dst.ly}
                        stroke={theme.palette.success.main}
                        strokeWidth={totalBundleWidth + 11}
                        strokeLinecap="round"
                        opacity={0.42}
                      />
                    )}
                    {edge.rawLink && wanPathAltLinkIDs.has(edge.rawLink.id) && (
                      <line
                        x1={src.lx}
                        y1={src.ly}
                        x2={dst.lx}
                        y2={dst.ly}
                        stroke={theme.palette.secondary.main}
                        strokeWidth={totalBundleWidth + 7}
                        strokeDasharray="6 5"
                        strokeLinecap="round"
                        opacity={0.38}
                      />
                    )}
                    {/* Subtle selection halo behind line */}
                    {isSelected && (
                      <line
                        x1={src.lx}
                        y1={src.ly}
                        x2={dst.lx}
                        y2={dst.ly}
                        stroke={accentColor}
                        strokeWidth={totalBundleWidth + 7}
                        strokeLinecap="round"
                        opacity={0.22}
                      />
                    )}
                    {/* Short port connector stubs from device edge to external port number badge */}
                    {src.portLabel && (
                      <line
                        x1={src.bx}
                        y1={src.by}
                        x2={src.px}
                        y2={src.py}
                        stroke={matchesHighlight ? accentColor : theme.palette.divider}
                        strokeWidth={2.2}
                        opacity={matchesHighlight ? 0.9 : 0.25}
                      />
                    )}
                    {dst.portLabel && (
                      <line
                        x1={dst.bx}
                        y1={dst.by}
                        x2={dst.px}
                        y2={dst.py}
                        stroke={matchesHighlight ? accentColor : theme.palette.divider}
                        strokeWidth={2.2}
                        opacity={matchesHighlight ? 0.9 : 0.25}
                      />
                    )}
                    {/* Single or Multicolor parallel VLAN strands */}
                    {indexedStrands.map((strand, sIdx) => {
                      const strokeW =
                        hlVLANNum !== null
                          ? strand.isFilteredMatch
                            ? 4
                            : carriesSelectedVLAN
                              ? Math.max(1.4, baseStrandWidth * 0.72)
                              : Math.max(1.1, baseStrandWidth * 0.65)
                          : isSelected
                            ? baseStrandWidth + 0.8
                            : baseStrandWidth;
                      const strandOpacity =
                        hlVLANNum !== null
                          ? strand.isFilteredMatch
                            ? 1
                            : carriesSelectedVLAN
                              ? 0.45
                              : 0.16
                          : 0.95;

                      return (
                        <line
                          key={`${edge.key}-s-${strand.vid ?? sIdx}`}
                          x1={src.lx + nx * strand.offset}
                          y1={src.ly + ny * strand.offset}
                          x2={dst.lx + nx * strand.offset}
                          y2={dst.ly + ny * strand.offset}
                          stroke={strand.color}
                          strokeWidth={strokeW}
                          strokeDasharray={dashArray}
                          strokeLinecap="round"
                          opacity={strandOpacity}
                        />
                      );
                    })}
                    {/* Midpoint badge (VLAN text when VLAN Labels / Filter is active, or Mesh / MoCA / hidden hops) */}
                    {labelText && (
                      <g transform={`translate(${midX}, ${midY})`}>
                        <rect
                          x={-pillWidth / 2}
                          y={-11}
                          width={pillWidth}
                          height={22}
                          rx={11}
                          fill={carriesSelectedVLAN ? accentColor : theme.palette.background.paper}
                          stroke={matchesHighlight ? accentColor : theme.palette.divider}
                          strokeWidth={1.3}
                          opacity={matchesHighlight ? 1 : 0.35}
                        />
                        <text
                          textAnchor="middle"
                          dominantBaseline="central"
                          fontSize={10.5}
                          fontWeight={carriesSelectedVLAN ? 700 : 500}
                          fill={carriesSelectedVLAN ? '#ffffff' : theme.palette.text.primary}
                        >
                          {labelText}
                        </text>
                      </g>
                    )}
                  </g>
                );
              })}

              {/* Layer 2: Render Vertices (OpenWRT Nodes, Dumb Devices, Wired Devices) */}
              {vertices.map((v) => {
                const isOpenWRT = v.category === 'openwrt';
                const isWired = v.category === 'wired_endpoint';
                const isSelected = selectedVertexKey === v.key;
                const nodeSSIDs = broadcastByNodeKey.get(v.key) ?? [];
                const broadcastsFilteredSSID =
                  highlightSSID === null || nodeSSIDs.some((b) => b.ssid === highlightSSID);
                const onWANPath = wanPathVertexKeys !== null && wanPathVertexKeys.has(v.key);
                const dimmed =
                  (matchingVertexKeys !== null && !matchingVertexKeys.has(v.key)) ||
                  !broadcastsFilteredSSID ||
                  (wanPathVertexKeys !== null && !onWANPath);
                const fill = isOpenWRT
                  ? theme.palette.background.default
                  : theme.palette.background.paper;
                const stroke = onWANPath
                  ? theme.palette.success.main
                  : highlightSSID !== null && broadcastsFilteredSSID
                    ? ssidColorMap.get(highlightSSID) ?? theme.palette.secondary.main
                    : isSelected
                      ? theme.palette.primary.light
                      : isOpenWRT
                        ? theme.palette.primary.main
                        : isWired
                          ? theme.palette.secondary.main
                          : theme.palette.text.secondary;

                const slots = portsByEndpoint.get(v.key) ?? [];
                const usedCount = slots.filter((s) => Boolean(s.occupiedBy)).length;
                const portSummary = slots.length > 0 ? `${usedCount}/${slots.length}p` : '';
                const iconDef = resolveTopologyIcon(v.iconId, v.category, v.role);
                const iconColor = isOpenWRT
                  ? theme.palette.primary.main
                  : isWired
                    ? theme.palette.secondary.main
                    : theme.palette.info.main;
                const isBeingDragged = draggingVertex?.key === v.key;
                const hasWifiBadges = nodeSSIDs.length > 0;
                const visibleSSIDs = nodeSSIDs.slice(0, 6);
                const extraSSIDCount = Math.max(0, nodeSSIDs.length - visibleSSIDs.length);

                return (
                  <g
                    key={v.key}
                    transform={`translate(${v.x}, ${v.y})`}
                    opacity={dimmed ? 0.32 : 1}
                    style={{ cursor: editLayoutMode ? (isBeingDragged ? 'grabbing' : 'grab') : 'pointer' }}
                    onPointerDown={(e) => {
                      if (!editLayoutMode) return;
                      e.stopPropagation();
                      const pt = clientToSvgCoords(e.clientX, e.clientY);
                      setDraggingVertex({
                        key: v.key,
                        startSvgX: pt.x,
                        startSvgY: pt.y,
                        origX: v.x,
                        origY: v.y,
                        moved: false,
                      });
                    }}
                    onClick={(e) => {
                      e.stopPropagation();
                      if (editLayoutMode) return;
                      setSelectedVertexKey(v.key);
                      setSelectedLink(null);
                    }}
                  >
                    {onWANPath && (
                      <rect
                        x={-NODE_HALF_W - 4}
                        y={-NODE_HALF_H - 4}
                        width={NODE_HALF_W * 2 + 8}
                        height={NODE_HALF_H * 2 + 8}
                        rx={17}
                        fill="none"
                        stroke={theme.palette.success.main}
                        strokeWidth={5}
                        opacity={0.32}
                      />
                    )}
                    <rect
                      x={-NODE_HALF_W}
                      y={-NODE_HALF_H}
                      width={NODE_HALF_W * 2}
                      height={NODE_HALF_H * 2}
                      rx={14}
                      fill={fill}
                      stroke={isBeingDragged ? theme.palette.secondary.main : stroke}
                      strokeWidth={isBeingDragged || isSelected || onWANPath || (highlightSSID !== null && broadcastsFilteredSSID) ? 3.2 : isOpenWRT ? 2 : 1.5}
                      strokeDasharray={isOpenWRT || onWANPath ? undefined : '4 3'}
                    />
                    {/* Device Icon Badge (left side of card) */}
                    <circle
                      cx={-NODE_HALF_W + 27}
                      cy={0}
                      r={17}
                      fill={iconColor}
                      opacity={theme.palette.mode === 'dark' ? 0.2 : 0.12}
                    />
                    <g transform={`translate(${-NODE_HALF_W + 17}, -10) scale(0.8333)`}>
                      {iconDef.paths.map((d, pIdx) => (
                        <path key={pIdx} d={d} fill={iconColor} />
                      ))}
                    </g>
                    <text
                      x={-NODE_HALF_W + 52}
                      y={hasWifiBadges ? -12 : -5}
                      textAnchor="start"
                      fontSize={12.5}
                      fontWeight={600}
                      fill={theme.palette.text.primary}
                    >
                      {v.label.length > 17 ? v.label.slice(0, 16) + '…' : v.label}
                    </text>
                    <text
                      x={-NODE_HALF_W + 52}
                      y={hasWifiBadges ? 4 : 14}
                      textAnchor="start"
                      fontSize={10.5}
                      fill={theme.palette.text.secondary}
                    >
                      {v.subtitle.length > 21 ? v.subtitle.slice(0, 20) + '…' : v.subtitle}
                    </text>
                    {/* Colored Wi-Fi Network Symbols for each broadcast SSID on this node */}
                    {hasWifiBadges && (
                      <g transform={`translate(${-NODE_HALF_W + 60}, 21)`}>
                        {visibleSSIDs.map((item, wIdx) => {
                          const wColor = ssidColorMap.get(item.ssid) ?? theme.palette.secondary.main;
                          const isHighlighted = highlightSSID === item.ssid;
                          return (
                            <g
                              key={item.ssid}
                              transform={`translate(${wIdx * 20}, 0)`}
                              style={{ cursor: 'pointer' }}
                              onClick={(e) => {
                                e.stopPropagation();
                                setHighlightSSID((prev) => (prev === item.ssid ? null : item.ssid));
                              }}
                            >
                              <circle
                                cx={0}
                                cy={0}
                                r={8}
                                fill={wColor}
                                opacity={isHighlighted ? 0.34 : theme.palette.mode === 'dark' ? 0.22 : 0.14}
                              />
                              {isHighlighted && (
                                <circle cx={0} cy={0} r={8.5} fill="none" stroke={wColor} strokeWidth={1.6} />
                              )}
                              <g transform="translate(-6, -6) scale(0.5)">
                                <path d={WIFI_SYMBOL_PATH} fill={wColor} />
                              </g>
                              <title>
                                Wi-Fi: {item.ssid}
                                {item.radios.length > 0 ? ` (${item.radios.join(', ')})` : ''}
                                {item.vlanId ? ` · VLAN ${item.vlanId}` : ''}
                              </title>
                            </g>
                          );
                        })}
                        {extraSSIDCount > 0 && (
                          <text
                            x={visibleSSIDs.length * 20 - 4}
                            y={0}
                            dominantBaseline="central"
                            fontSize={9}
                            fontWeight={700}
                            fill={theme.palette.text.secondary}
                          >
                            +{extraSSIDCount}
                          </text>
                        )}
                      </g>
                    )}
                    {/* Compact top-right port usage indicator (never collides with outgoing port badges) */}
                    {portSummary && (
                      <g transform={`translate(${NODE_HALF_W - 22}, ${-NODE_HALF_H + 10})`}>
                        <rect
                          x={-16}
                          y={-8}
                          width={32}
                          height={15}
                          rx={7.5}
                          fill={theme.palette.background.paper}
                          stroke={theme.palette.divider}
                          strokeWidth={1}
                        />
                        <text
                          textAnchor="middle"
                          dominantBaseline="central"
                          fontSize={8.5}
                          fontWeight={600}
                          fill={theme.palette.text.secondary}
                        >
                          {portSummary}
                        </text>
                        <title>
                          {usedCount} of {slots.length} physical ports used
                        </title>
                      </g>
                    )}
                  </g>
                );
              })}

              {/* Layer 3: Render Port Number Badges Directly Next to Each Device */}
              {edges.map((edge) => {
                const geom = edgeGeometryMap.get(edge.key);
                if (!geom) return null;
                const carriesSelectedVLAN = hlVLANNum !== null && edge.vlanIDs.includes(hlVLANNum);
                const matchesHighlight = hlVLANNum === null || carriesSelectedVLAN;
                const isSelected = selectedLink?.id === edge.rawLink?.id && Boolean(selectedLink);
                const badgeColor =
                  carriesSelectedVLAN && hlVLANNum !== null
                    ? vlanColorMap.get(hlVLANNum) ?? theme.palette.primary.main
                    : edge.vlanIDs.length > 0
                      ? vlanColorMap.get(edge.vlanIDs[0]) ?? theme.palette.primary.main
                      : theme.palette.text.secondary;

                const renderPortBadge = (end: EdgeEndGeometry, keySuffix: string) => {
                  if (!end.portLabel) return null;
                  const isWide = end.portLabel.length > 2;
                  const pillW = isWide ? Math.max(24, end.portLabel.length * 6.5 + 8) : 20;
                  return (
                    <g
                      key={`${edge.key}-${keySuffix}`}
                      transform={`translate(${end.px}, ${end.py})`}
                      opacity={matchesHighlight ? 1 : 0.25}
                      style={{ cursor: edge.rawLink ? 'pointer' : 'default' }}
                      onClick={(e) => {
                        e.stopPropagation();
                        if (edge.rawLink) {
                          setSelectedLink(edge.rawLink);
                          setSelectedVertexKey(null);
                        }
                      }}
                    >
                      {isWide ? (
                        <rect
                          x={-pillW / 2}
                          y={-9.5}
                          width={pillW}
                          height={19}
                          rx={9.5}
                          fill={theme.palette.background.paper}
                          stroke={badgeColor}
                          strokeWidth={isSelected || carriesSelectedVLAN ? 2.2 : 1.6}
                        />
                      ) : (
                        <circle
                          cx={0}
                          cy={0}
                          r={9.5}
                          fill={theme.palette.background.paper}
                          stroke={badgeColor}
                          strokeWidth={isSelected || carriesSelectedVLAN ? 2.2 : 1.6}
                        />
                      )}
                      <text
                        textAnchor="middle"
                        dominantBaseline="central"
                        fontSize={10}
                        fontWeight={700}
                        fill={theme.palette.text.primary}
                      >
                        {end.portLabel}
                      </text>
                      <title>Port {end.rawPort || end.portLabel}</title>
                    </g>
                  );
                };

                return (
                  <React.Fragment key={`${edge.key}-ports`}>
                    {renderPortBadge(geom.src, 'src-port')}
                    {renderPortBadge(geom.dst, 'dst-port')}
                  </React.Fragment>
                );
              })}
            </g>
          </svg>
        )}
        </Box>

        {/* Integrated Interactive VLAN Color Legend */}
        <Divider />
        <Box
          sx={{
            px: 2,
            py: 1.25,
            bgcolor: 'background.default',
            display: 'flex',
            flexWrap: 'wrap',
            alignItems: 'center',
            gap: 1.25,
          }}
        >
          <Typography variant="caption" fontWeight={700} color="text.secondary" sx={{ mr: 0.5 }}>
            VLAN Legend:
          </Typography>
          {availableVLANs.length === 0 ? (
            <Typography variant="caption" color="text.secondary">
              No VLANs tagged yet
            </Typography>
          ) : (
            availableVLANs.map((vid) => {
              const color = vlanColorMap.get(vid) ?? theme.palette.primary.main;
              const name = vlanNameMap.get(vid);
              const isActive = hlVLANNum === vid;
              return (
                <Chip
                  key={vid}
                  size="small"
                  clickable
                  variant={isActive ? 'filled' : 'outlined'}
                  onClick={() => setHighlightVLAN(isActive ? 'all' : String(vid))}
                  icon={
                    <Box
                      sx={{
                        width: 14,
                        height: 4,
                        borderRadius: 2,
                        bgcolor: isActive ? '#ffffff' : color,
                        ml: 0.75,
                      }}
                    />
                  }
                  label={name ? `VLAN ${vid} · ${name}` : `VLAN ${vid}`}
                  sx={{
                    borderColor: color,
                    bgcolor: isActive ? color : 'transparent',
                    color: isActive ? '#ffffff' : 'text.primary',
                    fontWeight: isActive ? 700 : 500,
                    '&:hover': {
                      bgcolor: isActive ? color : 'action.hover',
                    },
                  }}
                />
              );
            })
          )}

          {/* Multi-VLAN Trunk Legend Indicator */}
          {availableVLANs.length >= 2 && (
            <Stack direction="row" spacing={0.75} alignItems="center" sx={{ ml: 0.5 }}>
              <Stack spacing="2px" sx={{ width: 18 }}>
                {availableVLANs.slice(0, 3).map((vid) => (
                  <Box
                    key={`multi-${vid}`}
                    sx={{
                      height: 2.5,
                      borderRadius: 1,
                      bgcolor: vlanColorMap.get(vid),
                    }}
                  />
                ))}
              </Stack>
              <Typography variant="caption" color="text.secondary">
                Multi-VLAN trunk
              </Typography>
            </Stack>
          )}

          {/* Untagged & Dashed Path Legend Indicators */}
          <Stack direction="row" spacing={0.75} alignItems="center" sx={{ ml: 0.5 }}>
            <Box sx={{ width: 16, height: 2.5, borderRadius: 1, bgcolor: 'text.secondary' }} />
            <Typography variant="caption" color="text.secondary">
              Untagged / L3
            </Typography>
          </Stack>
          <Stack direction="row" spacing={0.75} alignItems="center">
            <Box
              sx={{
                width: 18,
                borderTop: '2.5px dashed',
                borderColor: 'secondary.main',
              }}
            />
            <Typography variant="caption" color="text.secondary">
              Mesh / Indirect
            </Typography>
          </Stack>
          <Stack direction="row" spacing={0.75} alignItems="center">
            <Box
              sx={{
                width: 16,
                height: 16,
                borderRadius: '50%',
                border: '1.5px solid',
                borderColor: 'text.secondary',
                display: 'inline-flex',
                alignItems: 'center',
                justifyContent: 'center',
                fontSize: 9,
                fontWeight: 700,
              }}
            >
              1
            </Box>
            <Typography variant="caption" color="text.secondary">
              Port #
            </Typography>
          </Stack>
        </Box>

        {/* Integrated Interactive Wi-Fi Networks Color Legend */}
        {availableSSIDs.length > 0 && (
          <>
            <Divider />
            <Box
              sx={{
                px: 2,
                py: 1.25,
                bgcolor: 'background.default',
                display: 'flex',
                flexWrap: 'wrap',
                alignItems: 'center',
                gap: 1.25,
              }}
            >
              <Typography variant="caption" fontWeight={700} color="text.secondary" sx={{ mr: 0.5 }}>
                Wi-Fi Legend:
              </Typography>
              {availableSSIDs.map((ssid) => {
                const color = ssidColorMap.get(ssid) ?? theme.palette.secondary.main;
                const isActive = highlightSSID === ssid;
                const nodeCount = ssidNodeCountMap.get(ssid) ?? 0;
                return (
                  <Tooltip
                    key={ssid}
                    title={`Broadcast on ${nodeCount} node${nodeCount === 1 ? '' : 's'} — click to highlight`}
                  >
                    <Chip
                      size="small"
                      clickable
                      variant={isActive ? 'filled' : 'outlined'}
                      onClick={() => setHighlightSSID(isActive ? null : ssid)}
                      icon={
                        <Box component="span" sx={{ display: 'inline-flex', alignItems: 'center', ml: 0.75 }}>
                          <svg width={14} height={14} viewBox="0 0 24 24" style={{ display: 'block' }}>
                            <path d={WIFI_SYMBOL_PATH} fill={isActive ? '#ffffff' : color} />
                          </svg>
                        </Box>
                      }
                      label={ssid}
                      sx={{
                        borderColor: color,
                        bgcolor: isActive ? color : 'transparent',
                        color: isActive ? '#ffffff' : 'text.primary',
                        fontWeight: isActive ? 700 : 500,
                        '&:hover': {
                          bgcolor: isActive ? color : 'action.hover',
                        },
                      }}
                    />
                  </Tooltip>
                );
              })}
            </Box>
          </>
        )}
      </Paper>

      {/* Integrated Selected Node / Device Contextual Action Bar + Physical Port Slots */}
      {selectedVertex && (
        <Card>
          <CardContent>
            <Stack spacing={2}>
              <Stack direction={{ xs: 'column', md: 'row' }} justifyContent="space-between" alignItems={{ xs: 'flex-start', md: 'center' }} spacing={2}>
                <Box>
                  <Stack direction="row" spacing={1} alignItems="center" mb={0.5}>
                    <Typography variant="subtitle1" fontWeight={600}>
                      {selectedVertex.label}
                    </Typography>
                    <Chip
                      size="small"
                      variant="outlined"
                      color={selectedVertex.category === 'openwrt' ? 'primary' : selectedVertex.category === 'wired_endpoint' ? 'secondary' : 'default'}
                      label={
                        selectedVertex.category === 'openwrt'
                          ? 'OpenWRT Node'
                          : selectedVertex.category === 'wired_endpoint'
                            ? 'Wired Device'
                            : 'Unmanaged / Dumb Device'
                      }
                    />
                    {(() => {
                      const loginURL = selectedTopoDevice?.management_url
                        ? selectedTopoDevice.management_url
                        : selectedOpenWRTNode?.host
                          ? `${selectedOpenWRTNode.use_tls ? 'https' : 'http'}://${selectedOpenWRTNode.host}`
                          : '';
                      if (!loginURL) return null;
                      return (
                        <Tooltip title={`Open login (${loginURL})`}>
                          <IconButton
                            size="small"
                            color="primary"
                            component="a"
                            href={loginURL}
                            target="_blank"
                            rel="noopener noreferrer"
                            aria-label="Open device login"
                          >
                            <LoginOutlinedIcon fontSize="small" />
                          </IconButton>
                        </Tooltip>
                      );
                    })()}
                  </Stack>
                  <Typography variant="body2" color="text.secondary">
                    {selectedOpenWRTNode
                      ? `${selectedOpenWRTNode.host} · ${selectedOpenWRTNode.facts?.model || selectedOpenWRTNode.transport.toUpperCase()}${selectedOpenWRTNode.port_count ? ` · ${selectedOpenWRTNode.port_count} ports` : ''}`
                      : selectedTopoDevice
                        ? `${selectedTopoDevice.device_type.replace(/_/g, ' ')}${selectedTopoDevice.port_count ? ` · ${selectedTopoDevice.port_count} ports` : ''}${selectedTopoDevice.location ? ` · ${selectedTopoDevice.location}` : ''}${selectedTopoDevice.vlan_ids.length > 0 ? ` · VLANs: ${selectedTopoDevice.vlan_ids.join(', ')}` : ''}`
                        : selectedVertex.subtitle}
                  </Typography>
                  {(broadcastByNodeKey.get(selectedVertex.key)?.length ?? 0) > 0 && (
                    <Stack direction="row" spacing={0.75} flexWrap="wrap" useFlexGap alignItems="center" mt={0.75}>
                      <Typography variant="caption" color="text.secondary">
                        Broadcasting Wi-Fi:
                      </Typography>
                      {broadcastByNodeKey.get(selectedVertex.key)!.map((item) => {
                        const color = ssidColorMap.get(item.ssid) ?? theme.palette.secondary.main;
                        const isActive = highlightSSID === item.ssid;
                        return (
                          <Chip
                            key={item.ssid}
                            size="small"
                            clickable
                            variant={isActive ? 'filled' : 'outlined'}
                            onClick={() => setHighlightSSID(isActive ? null : item.ssid)}
                            icon={
                              <Box component="span" sx={{ display: 'inline-flex', alignItems: 'center', ml: 0.75 }}>
                                <svg width={13} height={13} viewBox="0 0 24 24" style={{ display: 'block' }}>
                                  <path d={WIFI_SYMBOL_PATH} fill={isActive ? '#ffffff' : color} />
                                </svg>
                              </Box>
                            }
                            label={`${item.ssid}${item.radios.length > 0 ? ` (${item.radios.join('/')})` : ''}`}
                            sx={{
                              borderColor: color,
                              bgcolor: isActive ? color : 'transparent',
                              color: isActive ? '#ffffff' : 'text.primary',
                            }}
                          />
                        );
                      })}
                    </Stack>
                  )}
                </Box>
                {canEdit && (
                  <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap alignItems="center">
                    {/* Unified inline Icon picker for OpenWRT nodes, dumb devices, and wired devices */}
                    {(() => {
                      const defaultId = defaultIconIdFor(
                        selectedVertex.category,
                        selectedOpenWRTNode
                          ? selectedOpenWRTNode.role_override || selectedOpenWRTNode.facts?.inferred_role
                          : selectedTopoDevice?.device_type,
                      );
                      const defaultDef = resolveTopologyIcon(defaultId, selectedVertex.category);
                      const currentVal = selectedOpenWRTNode
                        ? selectedOpenWRTNode.icon ?? ''
                        : selectedTopoDevice
                          ? selectedTopoDevice.icon ?? ''
                          : '';
                      return (
                        <FormControl size="small" sx={{ minWidth: 195 }}>
                          <InputLabel id="selected-icon-label" shrink>
                            Icon
                          </InputLabel>
                          <Select
                            labelId="selected-icon-label"
                            label="Icon"
                            displayEmpty
                            notched
                            disabled={savingIcon}
                            value={currentVal}
                            onChange={(e) => void handleChangeSelectedIcon(e.target.value)}
                            renderValue={(val) => {
                              if (!val) {
                                return (
                                  <Stack direction="row" spacing={1} alignItems="center">
                                    <TopologyIconPreview iconId={defaultDef.id} />
                                    <span>Default ({defaultDef.label})</span>
                                  </Stack>
                                );
                              }
                              const chosen = resolveTopologyIcon(val, selectedVertex.category);
                              return (
                                <Stack direction="row" spacing={1} alignItems="center">
                                  <TopologyIconPreview iconId={chosen.id} />
                                  <span>{chosen.label}</span>
                                </Stack>
                              );
                            }}
                          >
                            <MenuItem value="">
                              <Stack direction="row" spacing={1} alignItems="center">
                                <TopologyIconPreview iconId={defaultDef.id} />
                                <span>Default ({defaultDef.label})</span>
                              </Stack>
                            </MenuItem>
                            {TOPOLOGY_ICONS.map((ic) => (
                              <MenuItem key={ic.id} value={ic.id}>
                                <Stack direction="row" spacing={1} alignItems="center">
                                  <TopologyIconPreview iconId={ic.id} />
                                  <span>{ic.label}</span>
                                </Stack>
                              </MenuItem>
                            ))}
                          </Select>
                        </FormControl>
                      );
                    })()}
                    {canEditSelectedPorts && (
                      <Stack direction="row" spacing={0.75} alignItems="center">
                        <TextField
                          size="small"
                          type="number"
                          label="Ports"
                          value={portCountDraft}
                          onChange={(e) => setPortCountDraft(e.target.value)}
                          onKeyDown={(e) => {
                            if (e.key === 'Enter') {
                              e.preventDefault();
                              void handleSavePortCount();
                            }
                          }}
                          inputProps={{ min: 0, max: 64 }}
                          sx={{ width: 92 }}
                        />
                        <Button
                          size="small"
                          variant="outlined"
                          disabled={savingPorts}
                          onClick={() => void handleSavePortCount()}
                        >
                          Save
                        </Button>
                      </Stack>
                    )}
                    {selectedTopoDevice?.device_type === 'moca_adapter' && (
                      <Button
                        size="small"
                        variant="outlined"
                        color="warning"
                        startIcon={<CableIcon />}
                        onClick={() => openMoCACoaxDialog(selectedTopoDevice)}
                      >
                        Connect MoCA Peers (Coax)
                      </Button>
                    )}
                    <Button
                      size="small"
                      variant="outlined"
                      startIcon={<DeviceHubIcon />}
                      onClick={() => openAddDeviceDialog('infrastructure', selectedVertex.key)}
                    >
                      Attach Dumb Device Here
                    </Button>
                    <Button
                      size="small"
                      variant="outlined"
                      startIcon={<CableIcon />}
                      onClick={() => openAddDeviceDialog('wired_endpoint', selectedVertex.key)}
                    >
                      Place Wired Device Here
                    </Button>
                    <Button
                      size="small"
                      variant="contained"
                      startIcon={<AddIcon />}
                      onClick={() => openAddLinkDialog(selectedVertex.key)}
                    >
                      Connect From Here
                    </Button>
                    {selectedTopoDevice && (
                      <>
                        <Button
                          size="small"
                          variant="outlined"
                          startIcon={<EditOutlinedIcon />}
                          onClick={() => openEditDeviceDialog(selectedTopoDevice)}
                        >
                          Edit Device
                        </Button>
                        <Button
                          size="small"
                          color="error"
                          startIcon={<DeleteOutlineIcon />}
                          onClick={() => void handleDeleteDevice(selectedTopoDevice)}
                        >
                          Remove
                        </Button>
                      </>
                    )}
                  </Stack>
                )}
              </Stack>

              {/* Clickable Physical Ports Strip + MoCA Coax Bus Chip */}
              {((portsByEndpoint.get(selectedVertex.key)?.length ?? 0) > 0 ||
                selectedTopoDevice?.device_type === 'moca_adapter') && (
                <Box>
                  <Typography variant="caption" color="text.secondary" display="block" mb={0.75}>
                    Physical Ports {canEdit ? '(click a free port to connect an existing or new device; click an active port to inspect its link)' : ''}:
                  </Typography>
                  <Stack direction="row" spacing={0.75} flexWrap="wrap" useFlexGap>
                    {(portsByEndpoint.get(selectedVertex.key) ?? []).map((slot) => {
                      const matchingLink = slot.occupiedBy
                        ? activeLinks.find((l) => {
                            const sk = `${l.source_kind}:${l.source_id}`;
                            const tk = `${l.target_kind}:${l.target_id}`;
                            return (
                              (sk === selectedVertex.key && l.source_port?.trim() === slot.name) ||
                              (tk === selectedVertex.key && l.target_port?.trim() === slot.name)
                            );
                          })
                        : undefined;
                      return (
                        <Tooltip
                          key={slot.name}
                          title={
                            slot.occupiedBy
                              ? `Connected to ${slot.occupiedBy} (click to inspect link)`
                              : canEdit
                                ? `Click to connect an existing or new device to ${slot.name}`
                                : 'Free port'
                          }
                        >
                          <Chip
                            size="small"
                            color={slot.occupiedBy ? 'success' : 'default'}
                            variant={slot.occupiedBy ? 'filled' : 'outlined'}
                            label={slot.occupiedBy ? `${slot.name} → ${slot.occupiedBy.split(' (')[0]}` : `${slot.name} (free)`}
                            onClick={
                              slot.occupiedBy && matchingLink
                                ? () => {
                                    setSelectedLink(matchingLink);
                                    setSelectedVertexKey(null);
                                  }
                                : canEdit && !slot.occupiedBy
                                  ? () => openAttachPortDialog(selectedVertex.key, selectedVertex.label, slot.name)
                                  : undefined
                            }
                          />
                        </Tooltip>
                      );
                    })}
                    {selectedTopoDevice?.device_type === 'moca_adapter' && (() => {
                      const coaxPeers = activeLinks
                        .filter(
                          (l) =>
                            l.medium === 'moca' &&
                            ((l.source_kind === 'topology_device' && l.source_id === selectedTopoDevice.id) ||
                              (l.target_kind === 'topology_device' && l.target_id === selectedTopoDevice.id)),
                        )
                        .map((l) => {
                          const peerKey =
                            l.source_id === selectedTopoDevice.id
                              ? `${l.target_kind}:${l.target_id}`
                              : `${l.source_kind}:${l.source_id}`;
                          return (endpointLabelByKey.get(peerKey) ?? peerKey).split(' (')[0];
                        });
                      return (
                        <Tooltip
                          title={
                            coaxPeers.length > 0
                              ? `Coax connected to: ${coaxPeers.join(', ')}${canEdit ? ' (click to edit MoCA peers & VLANs)' : ''}`
                              : canEdit
                                ? 'Click to connect one or more MoCA adapters over coax cable'
                                : 'Coax port (unconnected)'
                          }
                        >
                          <Chip
                            size="small"
                            color="warning"
                            variant={coaxPeers.length > 0 ? 'filled' : 'outlined'}
                            label={
                              coaxPeers.length > 0
                                ? `Coax → ${coaxPeers.length} MoCA peer${coaxPeers.length === 1 ? '' : 's'}`
                                : 'Coax (connect MoCA peers)'
                            }
                            onClick={canEdit ? () => openMoCACoaxDialog(selectedTopoDevice) : undefined}
                          />
                        </Tooltip>
                      );
                    })()}
                  </Stack>
                </Box>
              )}
            </Stack>
          </CardContent>
        </Card>
      )}

      {/* Selected Link Inspector Card */}
      {selectedLink && (
        <Card>
          <CardContent>
            <Stack direction={{ xs: 'column', md: 'row' }} justifyContent="space-between" alignItems={{ xs: 'flex-start', md: 'center' }} spacing={2}>
              <Box>
                <Typography variant="subtitle1" fontWeight={600}>
                  Connection ({selectedLink.medium.replace(/_/g, ' ')})
                </Typography>
                <Typography variant="body2" color="text.secondary">
                  Supported VLANs: {selectedLink.vlan_ids.length > 0 ? selectedLink.vlan_ids.map((v) => `VLAN ${v}`).join(', ') : 'None tagged yet'} · Confidence: {selectedLink.confidence}
                  {selectedLink.source_port || selectedLink.target_port
                    ? ` · Ports: ${selectedLink.source_port || '?'} ↔ ${selectedLink.target_port || '?'}`
                    : ''}
                  {selectedLink.evidence ? ` · ${selectedLink.evidence}` : ''}
                </Typography>
              </Box>
              {canEdit && (
                <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
                  {!selectedLink.manual_override && (
                    <Button size="small" startIcon={<CheckCircleOutlineIcon />} onClick={() => void handleConfirmLink(selectedLink)}>
                      Confirm
                    </Button>
                  )}
                  <Button size="small" variant="outlined" startIcon={<EditOutlinedIcon />} onClick={() => openEditLinkDialog(selectedLink)}>
                    Edit VLANs / Link
                  </Button>
                  <Button
                    size="small"
                    variant="outlined"
                    startIcon={<DeviceHubIcon />}
                    onClick={() => {
                      setInsertDialogLink(selectedLink);
                      setInsertMode(infraDevices.length > 0 ? 'existing' : 'new');
                      setInsertDeviceId(infraDevices[0]?.id ?? '');
                      setInsertNewName('');
                      setInsertNewType('moca_adapter');
                      setInsertNewLocation('');
                      setInsertMedium('moca');
                    }}
                  >
                    Insert Device Into Line
                  </Button>
                  <Button size="small" color="error" startIcon={<HideSourceIcon />} onClick={() => void handleSuppressLink(selectedLink)}>
                    Reject / Hide
                  </Button>
                </Stack>
              )}
            </Stack>
          </CardContent>
        </Card>
      )}

      {/* Add / Edit Unmanaged Dumb Infrastructure or Wired Endpoint Dialog */}
      <Dialog open={addDeviceOpen} onClose={() => setAddDeviceOpen(false)} fullWidth maxWidth="sm">
        <form onSubmit={handleAddDevice}>
          <DialogTitle>
            {editingDevice
              ? `Edit ${editingDevice.name}`
              : deviceCategory === 'infrastructure'
                ? 'Add Unmanaged / Dumb Device to Map'
                : 'Place Wired Device on Map'}
          </DialogTitle>
          <DialogContent dividers>
            <Stack spacing={2} sx={{ pt: 0.5 }}>
              <TextField
                label="Device Name"
                placeholder={deviceCategory === 'infrastructure' ? 'Office MoCA 2.5 Adapter' : 'Office Workstation'}
                value={devName}
                onChange={(e) => setDevName(e.target.value)}
                required
                fullWidth
              />
              <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
                <FormControl fullWidth>
                  <InputLabel id="topo-dev-type">Device Type</InputLabel>
                  <Select
                    labelId="topo-dev-type"
                    label="Device Type"
                    value={devType}
                    onChange={(e) => {
                      setDevType(e.target.value);
                      if (e.target.value === 'moca_adapter') setDevLinkMedium('moca');
                      else if (e.target.value === 'powerline_adapter') setDevLinkMedium('powerline');
                      else setDevLinkMedium('wired');
                    }}
                  >
                    {(deviceCategory === 'infrastructure' ? INFRA_DEVICE_TYPES : WIRED_ENDPOINT_TYPES).map((t) => (
                      <MenuItem key={t.value} value={t.value}>
                        {t.label}
                      </MenuItem>
                    ))}
                  </Select>
                </FormControl>
                {(() => {
                  const defaultDef = resolveTopologyIcon(undefined, deviceCategory, devType);
                  return (
                    <FormControl fullWidth>
                      <InputLabel id="topo-dev-icon" shrink>
                        Icon
                      </InputLabel>
                      <Select
                        labelId="topo-dev-icon"
                        label="Icon"
                        displayEmpty
                        notched
                        value={devIcon}
                        onChange={(e) => setDevIcon(e.target.value)}
                        renderValue={(val) => {
                          if (!val) {
                            return (
                              <Stack direction="row" spacing={1} alignItems="center">
                                <TopologyIconPreview iconId={defaultDef.id} />
                                <span>Default ({defaultDef.label})</span>
                              </Stack>
                            );
                          }
                          const chosen = resolveTopologyIcon(val, deviceCategory, devType);
                          return (
                            <Stack direction="row" spacing={1} alignItems="center">
                              <TopologyIconPreview iconId={chosen.id} />
                              <span>{chosen.label}</span>
                            </Stack>
                          );
                        }}
                      >
                        <MenuItem value="">
                          <Stack direction="row" spacing={1} alignItems="center">
                            <TopologyIconPreview iconId={defaultDef.id} />
                            <span>Default ({defaultDef.label})</span>
                          </Stack>
                        </MenuItem>
                        {TOPOLOGY_ICONS.map((ic) => (
                          <MenuItem key={ic.id} value={ic.id}>
                            <Stack direction="row" spacing={1} alignItems="center">
                              <TopologyIconPreview iconId={ic.id} />
                              <span>{ic.label}</span>
                            </Stack>
                          </MenuItem>
                        ))}
                      </Select>
                    </FormControl>
                  );
                })()}
              </Stack>
              <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
                <TextField label="Location / Room" placeholder="Office Closet" value={devLocation} onChange={(e) => setDevLocation(e.target.value)} fullWidth />
                <TextField label="Supported VLAN IDs" placeholder="10, 20, 30" value={devVLANs} onChange={(e) => setDevVLANs(e.target.value)} fullWidth />
              </Stack>
              <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
                <TextField label="Manufacturer" value={devManufacturer} onChange={(e) => setDevManufacturer(e.target.value)} fullWidth />
                <TextField label="Model" value={devModel} onChange={(e) => setDevModel(e.target.value)} fullWidth />
                {deviceCategory === 'infrastructure' && (
                  <TextField label="Ports" type="number" value={devPortCount} onChange={(e) => setDevPortCount(e.target.value)} sx={{ minWidth: 96 }} />
                )}
              </Stack>
              <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
                <TextField label="IP Address (optional)" placeholder="192.168.1.50" value={devIP} onChange={(e) => setDevIP(e.target.value)} fullWidth />
                <TextField label="MAC Address (optional)" placeholder="aa:bb:cc:dd:ee:ff" value={devMAC} onChange={(e) => setDevMAC(e.target.value)} fullWidth />
              </Stack>
              <TextField
                label="Login / Management URL (optional)"
                placeholder="https://192.168.1.50 or http://switch.local"
                value={devMgmtURL}
                onChange={(e) => setDevMgmtURL(e.target.value)}
                fullWidth
              />
              <TextField label="Notes" multiline minRows={2} value={devNotes} onChange={(e) => setDevNotes(e.target.value)} fullWidth />
              {!editingDevice && allEndpoints.length > 0 && (
                <>
                  <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
                    <FormControl fullWidth>
                      <InputLabel id="attach-to-label">Connected To (Location on Map)</InputLabel>
                      <Select
                        labelId="attach-to-label"
                        label="Connected To (Location on Map)"
                        value={devAttachTo}
                        onChange={(e) => {
                          setDevAttachTo(e.target.value);
                          setDevAttachPort('');
                        }}
                      >
                        <MenuItem value="">Unattached (connect later)</MenuItem>
                        {allEndpoints.map((ep) => (
                          <MenuItem key={ep.key} value={ep.key}>
                            {ep.label}
                          </MenuItem>
                        ))}
                      </Select>
                    </FormControl>
                    {devAttachTo && (portsByEndpoint.get(devAttachTo)?.length ?? 0) > 0 ? (
                      <FormControl sx={{ minWidth: 165 }}>
                        <InputLabel id="attach-port-select">Parent Port</InputLabel>
                        <Select
                          labelId="attach-port-select"
                          label="Parent Port"
                          value={devAttachPort}
                          onChange={(e) => setDevAttachPort(e.target.value)}
                        >
                          <MenuItem value="">Unspecified</MenuItem>
                          {portsByEndpoint.get(devAttachTo)!.map((slot) => (
                            <MenuItem key={slot.name} value={slot.name}>
                              {slot.name}
                              {slot.occupiedBy ? ` (in use → ${slot.occupiedBy.split(' (')[0]})` : ' (free)'}
                            </MenuItem>
                          ))}
                        </Select>
                      </FormControl>
                    ) : (
                      <TextField
                        label="Parent Port"
                        placeholder="lan2"
                        value={devAttachPort}
                        onChange={(e) => setDevAttachPort(e.target.value)}
                        sx={{ minWidth: 135 }}
                      />
                    )}
                  </Stack>
                  {devAttachTo && (
                    <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
                      <FormControl fullWidth>
                        <InputLabel id="attach-med-label">Connection Medium</InputLabel>
                        <Select
                          labelId="attach-med-label"
                          label="Connection Medium"
                          value={devLinkMedium}
                          onChange={(e) => setDevLinkMedium(e.target.value)}
                        >
                          {LINK_MEDIUMS.map((m) => (
                            <MenuItem key={m.value} value={m.value}>
                              {m.label}
                            </MenuItem>
                          ))}
                        </Select>
                      </FormControl>
                      {(() => {
                        const parsedNewPorts = Number.parseInt(devPortCount, 10);
                        const portOptions =
                          !Number.isNaN(parsedNewPorts) && parsedNewPorts > 0
                            ? Array.from({ length: Math.min(64, parsedNewPorts) }, (_, i) => `port${i + 1}`)
                            : [];
                        if (portOptions.length > 0) {
                          const safeValue = portOptions.includes(devTargetPort) ? devTargetPort : '';
                          return (
                            <FormControl sx={{ minWidth: 165 }}>
                              <InputLabel id="new-dev-port-select">Device Port</InputLabel>
                              <Select
                                labelId="new-dev-port-select"
                                label="Device Port"
                                value={safeValue}
                                onChange={(e) => setDevTargetPort(e.target.value)}
                              >
                                <MenuItem value="">Unspecified</MenuItem>
                                {portOptions.map((p) => (
                                  <MenuItem key={p} value={p}>
                                    {p}
                                  </MenuItem>
                                ))}
                              </Select>
                            </FormControl>
                          );
                        }
                        return (
                          <TextField
                            label="Device Port"
                            placeholder="port1"
                            value={devTargetPort}
                            onChange={(e) => setDevTargetPort(e.target.value)}
                            sx={{ minWidth: 135 }}
                          />
                        );
                      })()}
                    </Stack>
                  )}
                  {deviceCategory === 'infrastructure' && devType === 'moca_adapter' && mocaAdapters.length > 0 && (
                    <Box sx={{ border: 1, borderColor: 'divider', borderRadius: 2, p: 1.5 }}>
                      <Typography variant="caption" fontWeight={700} color="text.secondary" display="block" mb={0.5}>
                        Connect to MoCA Adapter(s) via Coax Cable (uses Supported VLAN IDs above):
                      </Typography>
                      <Stack spacing={0.25}>
                        {mocaAdapters.map((peer) => {
                          const checked = devMoCAPeers.includes(peer.id);
                          return (
                            <FormControlLabel
                              key={peer.id}
                              control={
                                <Checkbox
                                  size="small"
                                  checked={checked}
                                  onChange={(e) =>
                                    setDevMoCAPeers((prev) =>
                                      e.target.checked
                                        ? [...prev, peer.id]
                                        : prev.filter((id) => id !== peer.id),
                                    )
                                  }
                                />
                              }
                              label={`${peer.name}${peer.location ? ` (${peer.location})` : ''}`}
                            />
                          );
                        })}
                      </Stack>
                    </Box>
                  )}
                </>
              )}
            </Stack>
          </DialogContent>
          <DialogActions sx={{ px: 3, py: 2 }}>
            <Button onClick={() => setAddDeviceOpen(false)}>Cancel</Button>
            <Button type="submit" variant="contained">
              {editingDevice ? 'Save Changes' : 'Add to Map'}
            </Button>
          </DialogActions>
        </form>
      </Dialog>

      {/* Add / Edit Link Dialog */}
      <Dialog open={linkDialogOpen} onClose={() => setLinkDialogOpen(false)} fullWidth maxWidth="sm">
        <form onSubmit={handleSaveLink}>
          <DialogTitle>{editingLink ? 'Edit Topology Connection' : 'Add Topology Connection'}</DialogTitle>
          <DialogContent dividers>
            <Stack spacing={2} sx={{ pt: 0.5 }}>
              <FormControl fullWidth required>
                <InputLabel id="src-ep">Source Endpoint</InputLabel>
                <Select labelId="src-ep" label="Source Endpoint" value={linkSource} onChange={(e) => setLinkSource(e.target.value)}>
                  {allEndpoints.map((ep) => (
                    <MenuItem key={ep.key} value={ep.key}>
                      {ep.label}
                    </MenuItem>
                  ))}
                </Select>
              </FormControl>
              <FormControl fullWidth required>
                <InputLabel id="dst-ep">Target Endpoint</InputLabel>
                <Select labelId="dst-ep" label="Target Endpoint" value={linkTarget} onChange={(e) => setLinkTarget(e.target.value)}>
                  {allEndpoints.map((ep) => (
                    <MenuItem key={ep.key} value={ep.key}>
                      {ep.label}
                    </MenuItem>
                  ))}
                </Select>
              </FormControl>
              <FormControl fullWidth>
                <InputLabel id="link-med">Connection Medium</InputLabel>
                <Select labelId="link-med" label="Connection Medium" value={linkMedium} onChange={(e) => setLinkMedium(e.target.value)}>
                  {LINK_MEDIUMS.map((m) => (
                    <MenuItem key={m.value} value={m.value}>
                      {m.label}
                    </MenuItem>
                  ))}
                </Select>
              </FormControl>
              <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
                {linkSource && (portsByEndpoint.get(linkSource)?.length ?? 0) > 0 ? (
                  <FormControl fullWidth>
                    <InputLabel id="link-src-port">Source Port</InputLabel>
                    <Select
                      labelId="link-src-port"
                      label="Source Port"
                      value={linkSourcePort}
                      onChange={(e) => setLinkSourcePort(e.target.value)}
                    >
                      <MenuItem value="">Unspecified</MenuItem>
                      {portsByEndpoint.get(linkSource)!.map((slot) => (
                        <MenuItem key={slot.name} value={slot.name}>
                          {slot.name}
                          {slot.occupiedBy ? ` (in use → ${slot.occupiedBy.split(' (')[0]})` : ' (free)'}
                        </MenuItem>
                      ))}
                    </Select>
                  </FormControl>
                ) : (
                  <TextField label="Source Port" placeholder="lan2" value={linkSourcePort} onChange={(e) => setLinkSourcePort(e.target.value)} fullWidth />
                )}
                {linkTarget && (portsByEndpoint.get(linkTarget)?.length ?? 0) > 0 ? (
                  <FormControl fullWidth>
                    <InputLabel id="link-dst-port">Target Port</InputLabel>
                    <Select
                      labelId="link-dst-port"
                      label="Target Port"
                      value={linkTargetPort}
                      onChange={(e) => setLinkTargetPort(e.target.value)}
                    >
                      <MenuItem value="">Unspecified</MenuItem>
                      {portsByEndpoint.get(linkTarget)!.map((slot) => (
                        <MenuItem key={slot.name} value={slot.name}>
                          {slot.name}
                          {slot.occupiedBy ? ` (in use → ${slot.occupiedBy.split(' (')[0]})` : ' (free)'}
                        </MenuItem>
                      ))}
                    </Select>
                  </FormControl>
                ) : (
                  <TextField label="Target Port" placeholder="lan1" value={linkTargetPort} onChange={(e) => setLinkTargetPort(e.target.value)} fullWidth />
                )}
              </Stack>
              <TextField
                label="Supported VLAN IDs (comma-separated)"
                placeholder="10, 20, 30"
                helperText={
                  linkMedium === 'wireless_mesh' || linkMedium === 'wireless_backhaul'
                    ? 'Mesh networks can carry multiple VLANs — select all VLANs carried across this mesh path.'
                    : 'Links carrying multiple VLANs render as multicolor lines and highlight when filtering for any of those VLANs.'
                }
                value={linkVLANs}
                onChange={(e) => setLinkVLANs(e.target.value)}
                fullWidth
              />
              {renderVLANChipPicker(linkVLANs, setLinkVLANs)}
            </Stack>
          </DialogContent>
          <DialogActions sx={{ px: 3, py: 2 }}>
            <Button onClick={() => setLinkDialogOpen(false)}>Cancel</Button>
            <Button type="submit" variant="contained">
              {editingLink ? 'Save Changes' : 'Add Connection'}
            </Button>
          </DialogActions>
        </form>
      </Dialog>

      {/* Insert Intermediate Device Dialog (inline create OR pick existing!) */}
      <Dialog open={Boolean(insertDialogLink)} onClose={() => setInsertDialogLink(null)} fullWidth maxWidth="xs">
        <form onSubmit={handleInsertDevice}>
          <DialogTitle>Insert Device Into Connection</DialogTitle>
          <DialogContent dividers>
            <Stack spacing={2} sx={{ pt: 0.5 }}>
              <Typography variant="body2" color="text.secondary">
                Splits this connection cleanly through a MoCA adapter, switch, or other intermediate device while preserving its supported VLANs.
              </Typography>
              {infraDevices.length > 0 && (
                <FormControl fullWidth size="small">
                  <InputLabel id="ins-mode">Device Source</InputLabel>
                  <Select
                    labelId="ins-mode"
                    label="Device Source"
                    value={insertMode}
                    onChange={(e) => setInsertMode(e.target.value as 'new' | 'existing')}
                  >
                    <MenuItem value="new">Create new dumb device inline</MenuItem>
                    <MenuItem value="existing">Use existing dumb device</MenuItem>
                  </Select>
                </FormControl>
              )}
              {insertMode === 'existing' && infraDevices.length > 0 ? (
                <FormControl fullWidth required>
                  <InputLabel id="ins-dev">Intermediate Device</InputLabel>
                  <Select labelId="ins-dev" label="Intermediate Device" value={insertDeviceId} onChange={(e) => setInsertDeviceId(e.target.value)}>
                    {infraDevices.map((d) => (
                      <MenuItem key={d.id} value={d.id}>
                        {d.name} ({d.device_type})
                      </MenuItem>
                    ))}
                  </Select>
                </FormControl>
              ) : (
                <>
                  <TextField
                    label="New Device Name"
                    placeholder="Basement MoCA 2.5"
                    value={insertNewName}
                    onChange={(e) => setInsertNewName(e.target.value)}
                    required
                    fullWidth
                  />
                  <FormControl fullWidth>
                    <InputLabel id="ins-new-type">Device Type</InputLabel>
                    <Select
                      labelId="ins-new-type"
                      label="Device Type"
                      value={insertNewType}
                      onChange={(e) => {
                        setInsertNewType(e.target.value);
                        if (e.target.value === 'moca_adapter') setInsertMedium('moca');
                        else if (e.target.value === 'powerline_adapter') setInsertMedium('powerline');
                        else setInsertMedium('wired');
                      }}
                    >
                      {INFRA_DEVICE_TYPES.map((t) => (
                        <MenuItem key={t.value} value={t.value}>
                          {t.label}
                        </MenuItem>
                      ))}
                    </Select>
                  </FormControl>
                  <TextField
                    label="Location / Room"
                    placeholder="Basement"
                    value={insertNewLocation}
                    onChange={(e) => setInsertNewLocation(e.target.value)}
                    fullWidth
                  />
                </>
              )}
              <FormControl fullWidth>
                <InputLabel id="ins-med">Connection Medium</InputLabel>
                <Select labelId="ins-med" label="Connection Medium" value={insertMedium} onChange={(e) => setInsertMedium(e.target.value)}>
                  {LINK_MEDIUMS.map((m) => (
                    <MenuItem key={m.value} value={m.value}>
                      {m.label}
                    </MenuItem>
                  ))}
                </Select>
              </FormControl>
            </Stack>
          </DialogContent>
          <DialogActions sx={{ px: 3, py: 2 }}>
            <Button onClick={() => setInsertDialogLink(null)}>Cancel</Button>
            <Button type="submit" variant="contained">
              Insert Into Line
            </Button>
          </DialogActions>
        </form>
      </Dialog>

      {/* Connect Physical Port Dialog (pick an existing device + port OR create & attach a new device) */}
      <Dialog open={Boolean(attachPortCtx)} onClose={() => setAttachPortCtx(null)} fullWidth maxWidth="sm">
        <form onSubmit={handleAttachPortSubmit}>
          <DialogTitle>
            Connect {attachPortCtx?.label} · Port {attachPortCtx?.portName}
          </DialogTitle>
          <DialogContent dividers>
            <Stack spacing={2} sx={{ pt: 0.5 }}>
              <Stack direction="row" spacing={1}>
                <Button
                  size="small"
                  variant={attachMode === 'existing' ? 'contained' : 'outlined'}
                  disabled={allEndpoints.filter((ep) => ep.key !== attachPortCtx?.endpointKey).length === 0}
                  onClick={() => setAttachMode('existing')}
                >
                  Existing Device
                </Button>
                <Button
                  size="small"
                  variant={attachMode === 'new' ? 'contained' : 'outlined'}
                  onClick={() => setAttachMode('new')}
                >
                  New Device
                </Button>
              </Stack>

              {attachMode === 'existing' ? (
                <>
                  <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
                    <FormControl fullWidth required>
                      <InputLabel id="attach-existing-target">Target Device</InputLabel>
                      <Select
                        labelId="attach-existing-target"
                        label="Target Device"
                        value={attachTargetKey}
                        onChange={(e) => {
                          const nextKey = e.target.value;
                          setAttachTargetKey(nextKey);
                          const nextFree = (portsByEndpoint.get(nextKey) ?? []).find((s) => !s.occupiedBy)?.name ?? '';
                          setAttachTargetPort(nextFree);
                        }}
                      >
                        {allEndpoints
                          .filter((ep) => ep.key !== attachPortCtx?.endpointKey)
                          .map((ep) => (
                            <MenuItem key={ep.key} value={ep.key}>
                              {ep.label}
                            </MenuItem>
                          ))}
                      </Select>
                    </FormControl>

                    {attachTargetKey && (portsByEndpoint.get(attachTargetKey)?.length ?? 0) > 0 ? (
                      <FormControl sx={{ minWidth: 165 }}>
                        <InputLabel id="attach-existing-port">Target Port</InputLabel>
                        <Select
                          labelId="attach-existing-port"
                          label="Target Port"
                          value={attachTargetPort}
                          onChange={(e) => setAttachTargetPort(e.target.value)}
                        >
                          <MenuItem value="">Unspecified</MenuItem>
                          {portsByEndpoint.get(attachTargetKey)!.map((slot) => (
                            <MenuItem key={slot.name} value={slot.name}>
                              {slot.name}
                              {slot.occupiedBy ? ` (in use → ${slot.occupiedBy.split(' (')[0]})` : ' (free)'}
                            </MenuItem>
                          ))}
                        </Select>
                      </FormControl>
                    ) : (
                      <TextField
                        label="Target Port"
                        placeholder="port1 / lan1"
                        value={attachTargetPort}
                        onChange={(e) => setAttachTargetPort(e.target.value)}
                        sx={{ minWidth: 150 }}
                      />
                    )}
                  </Stack>
                </>
              ) : (
                <>
                  <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
                    <FormControl fullWidth>
                      <InputLabel id="attach-new-cat">Device Category</InputLabel>
                      <Select
                        labelId="attach-new-cat"
                        label="Device Category"
                        value={attachNewCategory}
                        onChange={(e) => {
                          const cat = e.target.value as 'infrastructure' | 'wired_endpoint';
                          setAttachNewCategory(cat);
                          setAttachNewType(cat === 'infrastructure' ? 'unmanaged_switch' : 'desktop');
                          setAttachNewPortCount(cat === 'infrastructure' ? '4' : '');
                          setAttachNewDevicePort(cat === 'infrastructure' ? 'port1' : '');
                        }}
                      >
                        <MenuItem value="infrastructure">Unmanaged / Dumb Device</MenuItem>
                        <MenuItem value="wired_endpoint">Wired Endpoint Device</MenuItem>
                      </Select>
                    </FormControl>
                    <FormControl fullWidth>
                      <InputLabel id="attach-new-type">Device Type</InputLabel>
                      <Select
                        labelId="attach-new-type"
                        label="Device Type"
                        value={attachNewType}
                        onChange={(e) => {
                          setAttachNewType(e.target.value);
                          if (e.target.value === 'moca_adapter') setAttachMedium('moca');
                          else if (e.target.value === 'powerline_adapter') setAttachMedium('powerline');
                          else setAttachMedium('wired');
                        }}
                      >
                        {(attachNewCategory === 'infrastructure' ? INFRA_DEVICE_TYPES : WIRED_ENDPOINT_TYPES).map((t) => (
                          <MenuItem key={t.value} value={t.value}>
                            {t.label}
                          </MenuItem>
                        ))}
                      </Select>
                    </FormControl>
                  </Stack>
                  <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
                    <TextField
                      label="New Device Name"
                      placeholder={attachNewCategory === 'infrastructure' ? 'Office 8-Port Switch' : 'Office Workstation'}
                      value={attachNewName}
                      onChange={(e) => setAttachNewName(e.target.value)}
                      required
                      fullWidth
                    />
                    <TextField
                      label="Location / Room"
                      placeholder="Office"
                      value={attachNewLocation}
                      onChange={(e) => setAttachNewLocation(e.target.value)}
                      fullWidth
                    />
                  </Stack>
                  <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
                    {attachNewCategory === 'infrastructure' && (
                      <TextField
                        label="Total Ports"
                        type="number"
                        value={attachNewPortCount}
                        onChange={(e) => setAttachNewPortCount(e.target.value)}
                        inputProps={{ min: 0, max: 64 }}
                        sx={{ minWidth: 120 }}
                      />
                    )}
                    {(() => {
                      const parsedNewPorts = Number.parseInt(attachNewPortCount, 10);
                      const portOptions =
                        attachNewCategory === 'infrastructure' && !Number.isNaN(parsedNewPorts) && parsedNewPorts > 0
                          ? Array.from({ length: Math.min(64, parsedNewPorts) }, (_, i) => `port${i + 1}`)
                          : [];
                      if (portOptions.length > 0) {
                        const safeValue = portOptions.includes(attachNewDevicePort) ? attachNewDevicePort : '';
                        return (
                          <FormControl fullWidth>
                            <InputLabel id="attach-new-dev-port">New Device Port</InputLabel>
                            <Select
                              labelId="attach-new-dev-port"
                              label="New Device Port"
                              value={safeValue}
                              onChange={(e) => setAttachNewDevicePort(e.target.value)}
                            >
                              <MenuItem value="">Unspecified</MenuItem>
                              {portOptions.map((p) => (
                                <MenuItem key={p} value={p}>
                                  {p}
                                </MenuItem>
                              ))}
                            </Select>
                          </FormControl>
                        );
                      }
                      return (
                        <TextField
                          label="New Device Port"
                          placeholder="port1"
                          value={attachNewDevicePort}
                          onChange={(e) => setAttachNewDevicePort(e.target.value)}
                          fullWidth
                        />
                      );
                    })()}
                  </Stack>
                </>
              )}

              <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
                <FormControl fullWidth>
                  <InputLabel id="attach-port-med">Connection Medium</InputLabel>
                  <Select labelId="attach-port-med" label="Connection Medium" value={attachMedium} onChange={(e) => setAttachMedium(e.target.value)}>
                    {LINK_MEDIUMS.map((m) => (
                      <MenuItem key={m.value} value={m.value}>
                        {m.label}
                      </MenuItem>
                    ))}
                  </Select>
                </FormControl>
                <TextField
                  label="Supported VLAN IDs"
                  placeholder="10, 20, 30"
                  value={attachVLANs}
                  onChange={(e) => setAttachVLANs(e.target.value)}
                  fullWidth
                />
              </Stack>
              {renderVLANChipPicker(attachVLANs, setAttachVLANs)}
            </Stack>
          </DialogContent>
          <DialogActions sx={{ px: 3, py: 2 }}>
            <Button onClick={() => setAttachPortCtx(null)}>Cancel</Button>
            <Button type="submit" variant="contained">
              {attachMode === 'existing' ? 'Connect Ports' : 'Create & Connect'}
            </Button>
          </DialogActions>
        </form>
      </Dialog>

      {/* Connect MoCA Adapter to One or More Peer MoCA Adapters via Coax Cable */}
      <Dialog
        open={Boolean(mocaCoaxSource)}
        onClose={() => {
          if (!savingMoCACoax) setMocaCoaxSource(null);
        }}
        fullWidth
        maxWidth="sm"
      >
        <form onSubmit={handleSaveMoCACoax}>
          <DialogTitle>Connect {mocaCoaxSource?.name} via Coax Cable</DialogTitle>
          <DialogContent dividers>
            <Stack spacing={2} sx={{ pt: 0.5 }}>
              <Typography variant="body2" color="text.secondary">
                Select one or more MoCA adapters sharing the coax cable with <strong>{mocaCoaxSource?.name}</strong> and choose the VLANs carried across the coax network.
              </Typography>

              <Box sx={{ border: 1, borderColor: 'divider', borderRadius: 2, p: 1.5 }}>
                <Typography variant="caption" fontWeight={700} color="text.secondary" display="block" mb={0.5}>
                  Peer MoCA Adapters:
                </Typography>
                {mocaAdapters.filter((m) => m.id !== mocaCoaxSource?.id).length === 0 ? (
                  <Typography variant="body2" color="text.secondary" sx={{ py: 0.5 }}>
                    No other MoCA adapters exist yet. Add one below to connect via coax.
                  </Typography>
                ) : (
                  <Stack spacing={0.25}>
                    {mocaAdapters
                      .filter((m) => m.id !== mocaCoaxSource?.id)
                      .map((peer) => {
                        const checked = mocaSelectedPeerIDs.includes(peer.id);
                        return (
                          <FormControlLabel
                            key={peer.id}
                            control={
                              <Checkbox
                                size="small"
                                checked={checked}
                                onChange={(e) =>
                                  setMocaSelectedPeerIDs((prev) =>
                                    e.target.checked
                                      ? [...prev, peer.id]
                                      : prev.filter((id) => id !== peer.id),
                                  )
                                }
                              />
                            }
                            label={`${peer.name}${peer.location ? ` · ${peer.location}` : ''}`}
                          />
                        );
                      })}
                  </Stack>
                )}

                <Divider sx={{ my: 1.25 }} />
                <Typography variant="caption" color="text.secondary" display="block" mb={0.75}>
                  Need another MoCA adapter? Quick-add one here:
                </Typography>
                <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1} alignItems={{ xs: 'stretch', sm: 'center' }}>
                  <TextField
                    size="small"
                    label="New MoCA Name"
                    placeholder="Office MoCA 2.5"
                    value={mocaQuickName}
                    onChange={(e) => setMocaQuickName(e.target.value)}
                    fullWidth
                  />
                  <TextField
                    size="small"
                    label="Room / Location"
                    placeholder="Office"
                    value={mocaQuickLocation}
                    onChange={(e) => setMocaQuickLocation(e.target.value)}
                    fullWidth
                  />
                  <Button
                    size="small"
                    variant="outlined"
                    disabled={!mocaQuickName.trim()}
                    onClick={() => void handleQuickAddMoCAPeer()}
                    sx={{ whiteSpace: 'nowrap' }}
                  >
                    + Add Peer
                  </Button>
                </Stack>
              </Box>

              <TextField
                label="VLANs Carried on Coax Connection (comma-separated)"
                placeholder="10, 20, 30"
                helperText="All selected coax peer links will carry these VLANs and render as multicolor lines when multiple VLANs are selected."
                value={mocaCoaxVLANs}
                onChange={(e) => setMocaCoaxVLANs(e.target.value)}
                fullWidth
              />
              {renderVLANChipPicker(mocaCoaxVLANs, setMocaCoaxVLANs)}
            </Stack>
          </DialogContent>
          <DialogActions sx={{ px: 3, py: 2 }}>
            <Button disabled={savingMoCACoax} onClick={() => setMocaCoaxSource(null)}>
              Cancel
            </Button>
            <Button type="submit" variant="contained" disabled={savingMoCACoax}>
              {savingMoCACoax ? 'Saving…' : 'Save Coax Connections'}
            </Button>
          </DialogActions>
        </form>
      </Dialog>

      {/* Port Conflict Confirmation Dialog — asks before disconnecting an existing device on the same port */}
      <Dialog
        open={Boolean(portConflictPrompt)}
        onClose={() => {
          if (!resolvingConflict) setPortConflictPrompt(null);
        }}
        fullWidth
        maxWidth="xs"
      >
        <DialogTitle>Port Already Connected</DialogTitle>
        <DialogContent dividers>
          <Stack spacing={1.5}>
            <Typography variant="body2">
              A physical port can only connect to one device at a time. The following port(s) are currently in use:
            </Typography>
            <Stack spacing={0.75}>
              {portConflictPrompt?.conflicts.map((c, idx) => (
                <Alert key={idx} severity="warning" sx={{ py: 0.25 }}>
                  <strong>{c.endpointLabel.split(' (')[0]}</strong> port <strong>{c.portName}</strong> is connected to{' '}
                  <strong>{c.peerLabel.split(' (')[0]}</strong>
                  {c.peerPort ? ` (${c.peerPort})` : ''}.
                </Alert>
              ))}
            </Stack>
            <Typography variant="body2" color="text.secondary">
              Disconnect the existing connection(s) and connect <strong>{portConflictPrompt?.targetSummary}</strong> instead?
            </Typography>
          </Stack>
        </DialogContent>
        <DialogActions sx={{ px: 3, py: 2 }}>
          <Button disabled={resolvingConflict} onClick={() => setPortConflictPrompt(null)}>
            Cancel
          </Button>
          <Button
            variant="contained"
            color="warning"
            disabled={resolvingConflict}
            onClick={async () => {
              if (!portConflictPrompt) return;
              setResolvingConflict(true);
              try {
                await portConflictPrompt.onConfirm();
                setPortConflictPrompt(null);
              } catch (err) {
                setError(err instanceof Error ? err.message : 'Failed to replace connection');
              } finally {
                setResolvingConflict(false);
              }
            }}
          >
            {resolvingConflict ? 'Updating…' : 'Disconnect Existing & Connect'}
          </Button>
        </DialogActions>
      </Dialog>

      <Snackbar open={Boolean(snack)} autoHideDuration={3500} onClose={() => setSnack(null)} message={snack} />
    </Stack>
  );
}
