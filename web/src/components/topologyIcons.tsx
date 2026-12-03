export interface TopologyIconDef {
  id: string;
  label: string;
  /** Standard 24x24 Material-style SVG path(s) rendered inside both the topology SVG canvas and UI pickers. */
  paths: string[];
}

export const TOPOLOGY_ICONS: TopologyIconDef[] = [
  {
    id: 'router',
    label: 'Router / Gateway',
    paths: [
      'M20.2 5.9l.8-.8C19.6 3.7 17.8 3 16 3s-3.6.7-5 2.1l.8.8C13 4.8 14.5 4.2 16 4.2s3 .6 4.2 1.7zm-.9.8c-.9-.9-2.1-1.4-3.3-1.4s-2.4.5-3.3 1.4l.8.8c.7-.7 1.6-1 2.5-1s1.8.3 2.5 1l.8-.8zM19 13h-2V9h-2v4H5c-1.1 0-2 .9-2 2v4c0 1.1.9 2 2 2h14c1.1 0 2-.9 2-2v-4c0-1.1-.9-2-2-2zM8 18H6v-2h2v2zm3.5 0h-2v-2h2v2zm3.5 0h-2v-2h2v2z',
    ],
  },
  {
    id: 'wifi_ap',
    label: 'Wi-Fi Access Point',
    paths: [
      'M1 9l2 2c4.97-4.97 13.03-4.97 18 0l2-2C16.93 2.93 7.08 2.93 1 9zm8 8l3 3 3-3c-1.65-1.66-4.34-1.66-6 0zm-4-4l2 2c2.76-2.76 7.24-2.76 10 0l2-2C15.14 9.14 8.87 9.14 5 13z',
    ],
  },
  {
    id: 'mesh',
    label: 'Mesh Node',
    paths: [
      'M17 16l-4-4V8.82C14.16 8.4 15 7.3 15 6c0-1.66-1.34-3-3-3S9 4.34 9 6c0 1.3.84 2.4 2 2.82V12l-4 4H3v5h5v-3.05l4-4.2 4 4.2V21h5v-5h-4z',
    ],
  },
  {
    id: 'switch',
    label: 'Network Switch',
    paths: [
      'M4 7c-1.1 0-2 .9-2 2v6c0 1.1.9 2 2 2h16c1.1 0 2-.9 2-2V9c0-1.1-.9-2-2-2H4zm2 7v-4h2v4H6zm3.5 0v-4h2v4h-2zm3.5 0v-4h2v4h-2zm3.5 0v-4h2v4h-2z',
    ],
  },
  {
    id: 'moca',
    label: 'MoCA / Coax Adapter',
    paths: [
      'M20 5h-3V3h-2v2H9V3H7v2H4c-1.1 0-2 .9-2 2v10c0 1.1.9 2 2 2h16c1.1 0 2-.9 2-2V7c0-1.1-.9-2-2-2zm0 12H4V7h16v10z',
      'M7 12c0-1.66 1.34-3 3-3s3 1.34 3 3-1.34 3-3 3-3-1.34-3-3zm1.5 0a1.5 1.5 0 1 0 3 0 1.5 1.5 0 0 0-3 0zM15 10.5h3v3h-3z',
    ],
  },
  {
    id: 'modem',
    label: 'Modem / Fiber ONT',
    paths: [
      'M19.35 10.04A7.49 7.49 0 0 0 12 4C9.11 4 6.6 5.64 5.35 8.04A5.994 5.994 0 0 0 0 14c0 3.31 2.69 6 6 6h13c2.76 0 5-2.24 5-5 0-2.64-2.05-4.78-4.65-4.96z',
    ],
  },
  {
    id: 'powerline',
    label: 'Powerline Adapter',
    paths: ['M7 2v11h3v9l7-12h-4l4-8z'],
  },
  {
    id: 'media_converter',
    label: 'Fiber / Media Converter',
    paths: [
      'M6.99 11L3 15l3.99 4v-3H14v-2H6.99v-3zM21 9l-3.99-4v3H10v2h7.01v3L21 9z',
    ],
  },
  {
    id: 'server',
    label: 'Server / Host',
    paths: [
      'M2 4c0-1.1.9-2 2-2h16c1.1 0 2 .9 2 2v4c0 1.1-.9 2-2 2H4c-1.1 0-2-.9-2-2V4zm4 3h2V5H6v2zm-4 5c0-1.1.9-2 2-2h16c1.1 0 2 .9 2 2v4c0 1.1-.9 2-2 2H4c-1.1 0-2-.9-2-2v-4zm4 3h2v-2H6v2zm-4 5c0-1.1.9-2 2-2h16c1.1 0 2 .9 2 2v1H2v-1z',
    ],
  },
  {
    id: 'nas',
    label: 'NAS / Storage',
    paths: [
      'M4 3h16c1.1 0 2 .9 2 2v14c0 1.1-.9 2-2 2H4c-1.1 0-2-.9-2-2V5c0-1.1.9-2 2-2zm2 4v10h4V7H6zm6 0v10h6V7h-6zm1.5 2h3v2h-3V9zm0 4h3v2h-3v-2z',
    ],
  },
  {
    id: 'desktop',
    label: 'Desktop / Workstation',
    paths: [
      'M21 2H3c-1.1 0-2 .9-2 2v12c0 1.1.9 2 2 2h7l-2 3v1h8v-1l-2-3h7c1.1 0 2-.9 2-2V4c0-1.1-.9-2-2-2zm0 12H3V4h18v10z',
    ],
  },
  {
    id: 'tv',
    label: 'TV / Media Box',
    paths: [
      'M21 3H3c-1.1 0-2 .9-2 2v12c0 1.1.9 2 2 2h5v2h8v-2h5c1.1 0 1.99-.9 1.99-2L23 5c0-1.1-.9-2-2-2zm0 14H3V5h18v12z',
    ],
  },
  {
    id: 'printer',
    label: 'Printer / Peripheral',
    paths: [
      'M19 8H5c-1.66 0-3 1.34-3 3v6h4v4h12v-4h4v-6c0-1.66-1.34-3-3-3zm-3 11H8v-5h8v5zm3-7c-.55 0-1-.45-1-1s.45-1 1-1 1 .45 1 1-.45 1-1 1zm-1-9H6v4h12V3z',
    ],
  },
  {
    id: 'camera',
    label: 'PoE Camera',
    paths: [
      'M17 10.5V7c0-.55-.45-1-1-1H4c-.55 0-1 .45-1 1v10c0 .55.45 1 1 1h12c.55 0 1-.45 1-1v-3.5l4 4v-11l-4 4z',
    ],
  },
  {
    id: 'iot',
    label: 'Smart Home / IoT Hub',
    paths: [
      'M12 3L4 9v12h16V9l-8-6zm0 13c-1.66 0-3-1.34-3-3s1.34-3 3-3 3 1.34 3 3-1.34 3-3 3z',
    ],
  },
  {
    id: 'generic',
    label: 'Generic Network Device',
    paths: [
      'M12 2C6.48 2 2 6.48 2 12s4.48 10 10 10 10-4.48 10-10S17.52 2 12 2zm0 14c-2.21 0-4-1.79-4-4s1.79-4 4-4 4 1.79 4 4-1.79 4-4 4z',
    ],
  },
];

const ICON_BY_ID = new Map(TOPOLOGY_ICONS.map((item) => [item.id, item]));

export function defaultIconIdFor(
  category: 'openwrt' | 'infrastructure' | 'wired_endpoint',
  roleOrType?: string,
): string {
  const key = (roleOrType ?? '').toLowerCase();
  if (category === 'openwrt') {
    if (key === 'ap') return 'wifi_ap';
    if (key === 'mesh') return 'mesh';
    if (key === 'switch') return 'switch';
    return 'router';
  }
  switch (key) {
    case 'moca_adapter':
      return 'moca';
    case 'unmanaged_switch':
    case 'poe_switch':
      return 'switch';
    case 'modem_ont':
      return 'modem';
    case 'powerline_adapter':
      return 'powerline';
    case 'media_converter':
      return 'media_converter';
    case 'dhcp_dns_server':
    case 'server_host':
      return 'server';
    case 'non_openwrt_ap':
      return 'wifi_ap';
    case 'nas':
      return 'nas';
    case 'desktop':
      return 'desktop';
    case 'tv_media':
      return 'tv';
    case 'printer':
      return 'printer';
    default:
      return category === 'wired_endpoint' ? 'desktop' : 'generic';
  }
}

export function resolveTopologyIcon(
  customIcon: string | undefined,
  category: 'openwrt' | 'infrastructure' | 'wired_endpoint',
  roleOrType?: string,
): TopologyIconDef {
  const chosenId = customIcon && ICON_BY_ID.has(customIcon)
    ? customIcon
    : defaultIconIdFor(category, roleOrType);
  return ICON_BY_ID.get(chosenId) ?? TOPOLOGY_ICONS[TOPOLOGY_ICONS.length - 1];
}

/** Inline SVG icon component for MUI Select menus & headers. */
export function TopologyIconPreview({
  iconId,
  size = 18,
  color = 'currentColor',
}: {
  iconId: string;
  size?: number;
  color?: string;
}) {
  const def = ICON_BY_ID.get(iconId) ?? TOPOLOGY_ICONS[TOPOLOGY_ICONS.length - 1];
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" style={{ display: 'block', flexShrink: 0 }}>
      {def.paths.map((d, i) => (
        <path key={i} d={d} fill={color} />
      ))}
    </svg>
  );
}
