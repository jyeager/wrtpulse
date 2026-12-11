import { useId } from 'react';
import { Box, Stack, Typography, useTheme } from '@mui/material';

export interface BrandLogoProps {
  variant?: 'color' | 'mono';
  mode?: 'light' | 'dark';
  size?: number;
  showWordmark?: boolean;
}

export function BrandLogo({
  variant = 'color',
  mode,
  size = 32,
  showWordmark = true,
}: BrandLogoProps) {
  const theme = useTheme();
  const uid = useId().replace(/:/g, '');
  const resolvedMode = mode ?? theme.palette.mode;
  const isDark = resolvedMode === 'dark';

  const bgGradId = `wrtpulse-bg-${uid}`;
  const pulseGradId = `wrtpulse-pulse-${uid}`;
  const monoInk = isDark ? '#f8fafc' : '#0f172a';

  return (
    <Stack direction="row" spacing={1.25} alignItems="center" sx={{ userSelect: 'none' }}>
      <Box
        component="svg"
        viewBox="0 0 64 64"
        width={size}
        height={size}
        fill="none"
        aria-label="wrtpulse logo"
        sx={{ display: 'block', flexShrink: 0 }}
      >
        {variant === 'color' ? (
          <>
            <defs>
              {isDark ? (
                <>
                  <linearGradient id={bgGradId} x1="4" y1="4" x2="60" y2="60" gradientUnits="userSpaceOnUse">
                    <stop offset="0%" stopColor="#0f172a" />
                    <stop offset="100%" stopColor="#1e293b" />
                  </linearGradient>
                  <linearGradient id={pulseGradId} x1="10" y1="36" x2="54" y2="36" gradientUnits="userSpaceOnUse">
                    <stop offset="0%" stopColor="#38bdf8" />
                    <stop offset="50%" stopColor="#34d399" />
                    <stop offset="100%" stopColor="#60a5fa" />
                  </linearGradient>
                </>
              ) : (
                <>
                  <linearGradient id={bgGradId} x1="6" y1="4" x2="58" y2="60" gradientUnits="userSpaceOnUse">
                    <stop offset="0%" stopColor="#1d4ed8" />
                    <stop offset="55%" stopColor="#0284c7" />
                    <stop offset="100%" stopColor="#0d9488" />
                  </linearGradient>
                  <linearGradient id={pulseGradId} x1="10" y1="36" x2="54" y2="36" gradientUnits="userSpaceOnUse">
                    <stop offset="0%" stopColor="#ffffff" stopOpacity="0.9" />
                    <stop offset="50%" stopColor="#a7f3d0" />
                    <stop offset="100%" stopColor="#ffffff" />
                  </linearGradient>
                </>
              )}
            </defs>
            <rect
              x="2"
              y="2"
              width="60"
              height="60"
              rx="16"
              fill={`url(#${bgGradId})`}
              stroke={isDark ? '#334155' : 'none'}
              strokeWidth={isDark ? 2 : 0}
            />
            <path
              d="M18 23.5C25.7 16.2 38.3 16.2 46 23.5"
              stroke={isDark ? '#38bdf8' : '#ffffff'}
              strokeOpacity="0.45"
              strokeWidth="3"
              strokeLinecap="round"
            />
            <path
              d="M23.5 28.5C28.2 24 35.8 24 40.5 28.5"
              stroke={isDark ? '#38bdf8' : '#ffffff'}
              strokeOpacity={isDark ? '0.8' : '0.72'}
              strokeWidth="3"
              strokeLinecap="round"
            />
            <path
              d="M10 39H20.5L25.5 28L31.5 47.5L37.5 32.5L41.5 39H54"
              stroke={`url(#${pulseGradId})`}
              strokeWidth="3.6"
              strokeLinecap="round"
              strokeLinejoin="round"
            />
            <circle cx="25.5" cy="28" r="2.6" fill={isDark ? '#38bdf8' : '#ffffff'} />
            <circle cx="31.5" cy="47.5" r="2.6" fill={isDark ? '#34d399' : '#6ee7b7'} />
            <circle cx="54" cy="39" r="2.4" fill={isDark ? '#93c5fd' : '#ffffff'} />
          </>
        ) : (
          <>
            <rect x="3" y="3" width="58" height="58" rx="15" stroke={monoInk} strokeWidth="3" />
            <path d="M18 23.5C25.7 16.2 38.3 16.2 46 23.5" stroke={monoInk} strokeOpacity="0.55" strokeWidth="3" strokeLinecap="round" />
            <path d="M23.5 28.5C28.2 24 35.8 24 40.5 28.5" stroke={monoInk} strokeOpacity="0.8" strokeWidth="3" strokeLinecap="round" />
            <path d="M10 39H20.5L25.5 28L31.5 47.5L37.5 32.5L41.5 39H54" stroke={monoInk} strokeWidth="3.6" strokeLinecap="round" strokeLinejoin="round" />
            <circle cx="25.5" cy="28" r="2.6" fill={monoInk} />
            <circle cx="31.5" cy="47.5" r="2.6" fill={monoInk} />
            <circle cx="54" cy="39" r="2.4" fill={monoInk} />
          </>
        )}
      </Box>

      {showWordmark && (
        <Typography
          variant="h6"
          noWrap
          sx={{
            fontWeight: 800,
            letterSpacing: '-0.03em',
            lineHeight: 1,
            color: variant === 'mono' ? monoInk : 'text.primary',
          }}
        >
          wrt
          <Box
            component="span"
            sx={{
              fontWeight: variant === 'mono' ? 600 : 800,
              color: variant === 'mono' ? monoInk : isDark ? '#38bdf8' : '#0284c7',
            }}
          >
            pulse
          </Box>
        </Typography>
      )}
    </Stack>
  );
}
