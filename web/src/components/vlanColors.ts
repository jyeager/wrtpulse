export const VLAN_PALETTE_LIGHT = [
  '#1A73E8', // Blue
  '#0D9488', // Teal
  '#E65100', // Deep Orange
  '#7C3AED', // Violet
  '#DB2777', // Pink
  '#15803D', // Green
  '#0284C7', // Sky
  '#B45309', // Amber
  '#DC2626', // Red
  '#4F46E5', // Indigo
  '#65A30D', // Lime
  '#9333EA', // Purple
];

export const VLAN_PALETTE_DARK = [
  '#60A5FA', // Light Blue
  '#2DD4BF', // Teal
  '#FB923C', // Orange
  '#A78BFA', // Violet
  '#F472B6', // Pink
  '#4ADE80', // Green
  '#38BDF8', // Sky
  '#FBBF24', // Amber
  '#F87171', // Red
  '#818CF8', // Indigo
  '#A3E635', // Lime
  '#C084FC', // Purple
];

export function buildVLANColorMap(sortedVLANIDs: number[], mode: 'light' | 'dark'): Map<number, string> {
  const palette = mode === 'dark' ? VLAN_PALETTE_DARK : VLAN_PALETTE_LIGHT;
  const map = new Map<number, string>();
  sortedVLANIDs.forEach((vid, idx) => {
    map.set(vid, palette[idx % palette.length]);
  });
  return map;
}

export function vlanColor(vlanID: number, mode: 'light' | 'dark' = 'light'): string {
  const palette = mode === 'dark' ? VLAN_PALETTE_DARK : VLAN_PALETTE_LIGHT;
  return palette[Math.abs(vlanID) % palette.length];
}

export const WIFI_PALETTE_LIGHT = [
  '#C026D3', // Fuchsia
  '#059669', // Emerald
  '#D97706', // Amber
  '#0891B2', // Cyan
  '#E11D48', // Rose
  '#4338CA', // Indigo
  '#65A30D', // Lime
  '#7C3AED', // Violet
  '#EA580C', // Orange
  '#0284C7', // Sky
];

export const WIFI_PALETTE_DARK = [
  '#E879F9', // Fuchsia
  '#34D399', // Emerald
  '#FBBF24', // Amber
  '#22D3EE', // Cyan
  '#FB7185', // Rose
  '#818CF8', // Indigo
  '#A3E635', // Lime
  '#C084FC', // Violet
  '#FB923C', // Orange
  '#38BDF8', // Sky
];

export const WIFI_SYMBOL_PATH =
  'M1 9l2 2c4.97-4.97 13.03-4.97 18 0l2-2C16.93 2.93 7.08 2.93 1 9zm8 8l3 3 3-3c-1.65-1.66-4.34-1.66-6 0zm-4-4l2 2c2.76-2.76 7.24-2.76 10 0l2-2C15.14 9.14 8.87 9.14 5 13z';

export function buildWiFiColorMap(sortedSSIDs: string[], mode: 'light' | 'dark'): Map<string, string> {
  const palette = mode === 'dark' ? WIFI_PALETTE_DARK : WIFI_PALETTE_LIGHT;
  const map = new Map<string, string>();
  sortedSSIDs.forEach((ssid, idx) => {
    map.set(ssid, palette[idx % palette.length]);
  });
  return map;
}
