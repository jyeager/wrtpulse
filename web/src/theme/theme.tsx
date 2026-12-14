import React, { createContext, useContext, useEffect, useMemo, useState } from 'react';
import { createTheme, CssBaseline, ThemeProvider, useMediaQuery } from '@mui/material';

export type ThemeMode = 'system' | 'light' | 'dark';

interface ThemeModeContextValue {
  mode: ThemeMode;
  resolvedMode: 'light' | 'dark';
  setMode: (mode: ThemeMode) => void;
  cycleMode: () => void;
}

const STORAGE_KEY = 'wrtpulse-theme-mode';

const ThemeModeContext = createContext<ThemeModeContextValue | null>(null);

export function useThemeMode(): ThemeModeContextValue {
  const ctx = useContext(ThemeModeContext);
  if (!ctx) {
    throw new Error('useThemeMode must be used within AppThemeProvider');
  }
  return ctx;
}

export function AppThemeProvider({ children }: { children: React.ReactNode }) {
  const prefersDark = useMediaQuery('(prefers-color-scheme: dark)');
  const [mode, setModeState] = useState<ThemeMode>(() => {
    try {
      const saved = localStorage.getItem(STORAGE_KEY);
      if (saved === 'light' || saved === 'dark' || saved === 'system') {
        return saved;
      }
    } catch {
      // Ignore storage access failures in private browsing.
    }
    return 'system';
  });

  const resolvedMode: 'light' | 'dark' = mode === 'system' ? (prefersDark ? 'dark' : 'light') : mode;

  const setMode = (next: ThemeMode) => {
    setModeState(next);
    try {
      localStorage.setItem(STORAGE_KEY, next);
    } catch {
      // Ignore storage errors.
    }
  };

  const cycleMode = () => {
    const order: ThemeMode[] = ['system', 'dark', 'light'];
    const next = order[(order.indexOf(mode) + 1) % order.length];
    setMode(next);
  };

  useEffect(() => {
    document.documentElement.style.colorScheme = resolvedMode;
    document.documentElement.style.backgroundColor = resolvedMode === 'dark' ? '#0f1419' : '#f8f9fc';
  }, [resolvedMode]);

  // Material Design 3 inspired tonal palette for light and dark dashboards.
  const theme = useMemo(
    () =>
      createTheme({
        palette: {
          mode: resolvedMode,
          ...(resolvedMode === 'dark'
            ? {
                primary: { main: '#8ab4f8', light: '#aecbfa', dark: '#669df6' },
                secondary: { main: '#81c995' },
                background: { default: '#0f1419', paper: '#181f27' },
                error: { main: '#f28b82' },
                warning: { main: '#fdd663' },
                success: { main: '#81c995' },
                info: { main: '#8ab4f8' },
              }
            : {
                primary: { main: '#1a73e8', light: '#4285f4', dark: '#1557b0' },
                secondary: { main: '#1e8e3e' },
                background: { default: '#f8f9fc', paper: '#ffffff' },
                error: { main: '#d93025' },
                warning: { main: '#e37400' },
                success: { main: '#188038' },
                info: { main: '#1967d2' },
              }),
        },
        shape: {
          borderRadius: 14,
        },
        typography: {
          fontFamily: '"Roboto", "Inter", system-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif',
          h5: { fontWeight: 600 },
          h6: { fontWeight: 600 },
        },
        components: {
          MuiButton: {
            styleOverrides: {
              root: {
                textTransform: 'none',
                borderRadius: 999,
                minHeight: 40,
                fontWeight: 500,
              },
            },
          },
          MuiIconButton: {
            styleOverrides: {
              root: {
                minWidth: 44,
                minHeight: 44,
              },
            },
          },
          MuiCard: {
            defaultProps: {
              variant: 'outlined',
            },
            styleOverrides: {
              root: {
                borderRadius: 16,
                minWidth: 0,
              },
            },
          },
          MuiTableContainer: {
            styleOverrides: {
              root: {
                width: '100%',
                maxWidth: '100%',
                overflowX: 'auto',
                WebkitOverflowScrolling: 'touch',
                scrollbarWidth: 'thin',
                scrollbarColor:
                  resolvedMode === 'dark'
                    ? 'rgba(255, 255, 255, 0.28) rgba(255, 255, 255, 0.06)'
                    : 'rgba(0, 0, 0, 0.28) rgba(0, 0, 0, 0.06)',
                '&::-webkit-scrollbar': {
                  height: 8,
                  width: 8,
                },
                '&::-webkit-scrollbar-track': {
                  backgroundColor:
                    resolvedMode === 'dark' ? 'rgba(255, 255, 255, 0.06)' : 'rgba(0, 0, 0, 0.06)',
                  borderRadius: 4,
                },
                '&::-webkit-scrollbar-thumb': {
                  backgroundColor:
                    resolvedMode === 'dark' ? 'rgba(255, 255, 255, 0.28)' : 'rgba(0, 0, 0, 0.28)',
                  borderRadius: 4,
                },
                '&::-webkit-scrollbar-thumb:hover': {
                  backgroundColor:
                    resolvedMode === 'dark' ? 'rgba(255, 255, 255, 0.45)' : 'rgba(0, 0, 0, 0.45)',
                },
              },
            },
          },
          MuiTableCell: {
            styleOverrides: {
              head: {
                whiteSpace: 'nowrap',
              },
            },
          },
        },
      }),
    [resolvedMode],
  );

  const value = useMemo(
    () => ({ mode, resolvedMode, setMode, cycleMode }),
    [mode, resolvedMode],
  );

  return (
    <ThemeModeContext.Provider value={value}>
      <ThemeProvider theme={theme}>
        <CssBaseline />
        {children}
      </ThemeProvider>
    </ThemeModeContext.Provider>
  );
}
