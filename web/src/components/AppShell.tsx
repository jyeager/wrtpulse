import React, { useEffect, useState } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import {
  AppBar,
  Badge,
  BottomNavigation,
  BottomNavigationAction,
  Box,
  Chip,
  Divider,
  Drawer,
  IconButton,
  List,
  ListItemButton,
  ListItemIcon,
  ListItemText,
  Paper,
  Toolbar,
  Tooltip,
  Typography,
  useMediaQuery,
  useTheme,
} from '@mui/material';
import MenuIcon from '@mui/icons-material/Menu';
import DashboardOutlinedIcon from '@mui/icons-material/DashboardOutlined';
import RouterOutlinedIcon from '@mui/icons-material/RouterOutlined';
import LanOutlinedIcon from '@mui/icons-material/LanOutlined';
import DevicesOutlinedIcon from '@mui/icons-material/DevicesOutlined';
import HubOutlinedIcon from '@mui/icons-material/HubOutlined';
import WifiOutlinedIcon from '@mui/icons-material/WifiOutlined';
import DnsOutlinedIcon from '@mui/icons-material/DnsOutlined';
import ArticleOutlinedIcon from '@mui/icons-material/ArticleOutlined';
import NotificationsOutlinedIcon from '@mui/icons-material/NotificationsOutlined';
import SettingsOutlinedIcon from '@mui/icons-material/SettingsOutlined';
import PublicOutlinedIcon from '@mui/icons-material/PublicOutlined';
import QueryStatsOutlinedIcon from '@mui/icons-material/QueryStatsOutlined';
import DarkModeOutlinedIcon from '@mui/icons-material/DarkModeOutlined';
import LightModeOutlinedIcon from '@mui/icons-material/LightModeOutlined';
import SettingsBrightnessOutlinedIcon from '@mui/icons-material/SettingsBrightnessOutlined';
import LockOutlinedIcon from '@mui/icons-material/LockOutlined';
import ShieldOutlinedIcon from '@mui/icons-material/ShieldOutlined';
import PersonOutlineIcon from '@mui/icons-material/PersonOutline';
import LoginOutlinedIcon from '@mui/icons-material/LoginOutlined';
import LogoutOutlinedIcon from '@mui/icons-material/LogoutOutlined';
import FullscreenOutlinedIcon from '@mui/icons-material/FullscreenOutlined';
import FullscreenExitOutlinedIcon from '@mui/icons-material/FullscreenExitOutlined';
import ChevronLeftIcon from '@mui/icons-material/ChevronLeft';
import ChevronRightIcon from '@mui/icons-material/ChevronRight';
import TravelExploreOutlinedIcon from '@mui/icons-material/TravelExploreOutlined';
import SpeedOutlinedIcon from '@mui/icons-material/SpeedOutlined';
import SwapHorizOutlinedIcon from '@mui/icons-material/SwapHorizOutlined';

import { api } from '../api/client';
import { useAuth } from '../context/AuthContext';
import { useThemeMode } from '../theme/theme';
import { BrandLogo } from './BrandLogo';

const DRAWER_WIDTH = 248;
const DRAWER_COLLAPSED_WIDTH = 72;
const SIDEBAR_STORAGE_KEY = 'wrtpulse_sidebar_collapsed';

interface NavItem {
  label: string;
  path: string;
  icon: React.ReactNode;
  primaryMobile?: boolean;
  internalOnly?: boolean;
}

const NAV_ITEMS: NavItem[] = [
  { label: 'Overview', path: '/', icon: <DashboardOutlinedIcon />, primaryMobile: true },
  { label: 'Nodes', path: '/nodes', icon: <RouterOutlinedIcon />, primaryMobile: true },
  { label: 'Topology', path: '/topology', icon: <HubOutlinedIcon />, primaryMobile: true },
  { label: 'Devices', path: '/devices', icon: <DevicesOutlinedIcon /> },
  { label: 'Connections', path: '/connections', icon: <PublicOutlinedIcon /> },
  { label: 'Traffic', path: '/traffic', icon: <QueryStatsOutlinedIcon /> },
  { label: 'Speed Test', path: '/speedtest', icon: <SpeedOutlinedIcon /> },
  { label: 'VLANs', path: '/vlans', icon: <LanOutlinedIcon /> },
  { label: 'DHCP', path: '/dhcp', icon: <DnsOutlinedIcon /> },
  { label: 'DNS', path: '/dns', icon: <TravelExploreOutlinedIcon /> },
  { label: 'Wi-Fi', path: '/wireless', icon: <WifiOutlinedIcon /> },
  { label: 'Logs', path: '/logs', icon: <ArticleOutlinedIcon />, primaryMobile: true },
  { label: 'Nginx', path: '/nginx', icon: <SwapHorizOutlinedIcon />, internalOnly: true },
  { label: 'Alerts', path: '/alerts', icon: <NotificationsOutlinedIcon /> },
  { label: 'Settings', path: '/settings', icon: <SettingsOutlinedIcon /> },
];

export function AppShell({ children }: { children: React.ReactNode }) {
  const theme = useTheme();
  const isDesktop = useMediaQuery(theme.breakpoints.up('lg'));
  const isMobile = useMediaQuery(theme.breakpoints.down('sm'));
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [collapsed, setCollapsed] = useState<boolean>(() => {
    try {
      return typeof window !== 'undefined' && window.localStorage.getItem(SIDEBAR_STORAGE_KEY) === '1';
    } catch {
      return false;
    }
  });
  const [firingAlerts, setFiringAlerts] = useState(0);

  const toggleCollapsed = () => {
    setCollapsed((prev) => {
      const next = !prev;
      try {
        window.localStorage.setItem(SIDEBAR_STORAGE_KEY, next ? '1' : '0');
      } catch {
        // ignore storage errors
      }
      return next;
    });
  };

  const effectiveCollapsed = isDesktop && collapsed;
  const activeDrawerWidth = effectiveCollapsed ? DRAWER_COLLAPSED_WIDTH : DRAWER_WIDTH;
  const location = useLocation();
  const navigate = useNavigate();

  useEffect(() => {
    let active = true;
    const pollAlerts = () => {
      void api
        .listAlertEvents(new URLSearchParams({ status: 'firing', limit: '50' }))
        .then((res) => {
          if (active && Array.isArray(res?.events)) {
            setFiringAlerts(res.events.length);
          }
        })
        .catch(() => {});
    };
    pollAlerts();
    const timer = window.setInterval(pollAlerts, 30_000);
    return () => {
      active = false;
      window.clearInterval(timer);
    };
  }, [location.pathname]);

  const { auth, kioskMode, refreshAuth } = useAuth();
  const { mode, cycleMode } = useThemeMode();

  const handleNav = (path: string) => {
    navigate(path);
    setDrawerOpen(false);
  };

  const toggleKiosk = () => {
    const params = new URLSearchParams(window.location.search);
    if (kioskMode) {
      params.delete('kiosk');
    } else {
      params.set('kiosk', '1');
    }
    const qs = params.toString();
    window.location.href = `${window.location.pathname}${qs ? `?${qs}` : ''}`;
  };

  const handleLogout = async () => {
    try {
      await api.logout();
    } finally {
      await refreshAuth();
      if (auth?.zone === 'external') {
        navigate('/login', { replace: true });
      }
    }
  };

  if (kioskMode) {
    return (
      <Box sx={{ minHeight: '100vh', bgcolor: 'background.default', p: { xs: 2, sm: 3 }, position: 'relative' }}>
        <Tooltip title="Exit Kiosk Mode">
          <IconButton
            aria-label="Exit kiosk mode"
            onClick={toggleKiosk}
            size="small"
            sx={{ position: 'fixed', top: 10, right: 10, zIndex: 1200, opacity: 0.5, '&:hover': { opacity: 1 } }}
          >
            <FullscreenExitOutlinedIcon fontSize="small" />
          </IconButton>
        </Tooltip>
        {children}
      </Box>
    );
  }

  const themeIcon =
    mode === 'dark' ? (
      <DarkModeOutlinedIcon />
    ) : mode === 'light' ? (
      <LightModeOutlinedIcon />
    ) : (
      <SettingsBrightnessOutlinedIcon />
    );

  const displayIdentity = auth?.authenticated
    ? auth.user_name || auth.user_email || 'Signed In'
    : null;

  const zoneChip = (() => {
    if (!auth) return null;
    if (auth.authenticated) {
      const roleLabel = auth.role === 'admin' ? 'Admin' : 'Viewer';
      const detail = [
        auth.user_name,
        auth.user_email,
        auth.provider ? `via ${auth.provider}` : null,
        `Role: ${roleLabel}`,
        `Zone: ${auth.zone}`,
      ]
        .filter(Boolean)
        .join(' · ');
      return (
        <Tooltip title={detail}>
          <Chip
            size="small"
            icon={<PersonOutlineIcon />}
            label={`${displayIdentity} (${roleLabel})`}
            color={auth.role === 'admin' ? 'success' : 'primary'}
            variant="outlined"
            sx={{ maxWidth: { xs: 170, sm: 280 } }}
          />
        </Tooltip>
      );
    }
    if (auth.bootstrap_mode) {
      return (
        <Tooltip title="Not signed in — Local Setup mode on trusted internal LAN (full edit access until auth is configured)">
          <Chip
            size="small"
            icon={<ShieldOutlinedIcon />}
            label="Local Setup"
            color="primary"
            variant="outlined"
          />
        </Tooltip>
      );
    }
    if (auth.read_only) {
      return (
        <Tooltip title="Not signed in — Read-Only internal LAN view. Click to sign in as Admin.">
          <Chip
            size="small"
            icon={<LockOutlinedIcon />}
            label="Read-Only · Sign In"
            color="default"
            variant="outlined"
            onClick={() => navigate(`/login?next=${encodeURIComponent(location.pathname + location.search)}`)}
          />
        </Tooltip>
      );
    }
    return null;
  })();

  const drawerContent = (
    <Box sx={{ display: 'flex', flexDirection: 'column', height: '100%', overflowX: 'hidden' }}>
      <Toolbar
        sx={{
          px: effectiveCollapsed ? 1 : 2,
          justifyContent: effectiveCollapsed ? 'center' : 'space-between',
          gap: 0.5,
        }}
      >
        <BrandLogo size={30} showWordmark={!effectiveCollapsed} />
        {isDesktop && !effectiveCollapsed && (
          <Tooltip title="Collapse sidebar to icons">
            <IconButton size="small" onClick={toggleCollapsed} aria-label="Collapse sidebar">
              <ChevronLeftIcon fontSize="small" />
            </IconButton>
          </Tooltip>
        )}
      </Toolbar>
      <Divider />
      <List sx={{ px: effectiveCollapsed ? 1 : 1.5, py: 1.5, flexGrow: 1 }}>
        {NAV_ITEMS.filter((item) => !item.internalOnly || auth?.zone === 'internal').map((item) => {
          const active = location.pathname === item.path;
          const btn = (
            <ListItemButton
              key={item.path}
              selected={active}
              onClick={() => handleNav(item.path)}
              sx={{
                borderRadius: 999,
                mb: 0.5,
                minHeight: 44,
                justifyContent: effectiveCollapsed ? 'center' : 'flex-start',
                px: effectiveCollapsed ? 1 : 2,
              }}
            >
              <ListItemIcon
                sx={{
                  minWidth: effectiveCollapsed ? 0 : 40,
                  justifyContent: 'center',
                  color: active ? 'primary.main' : 'text.secondary',
                }}
              >
                {item.path === '/alerts' && firingAlerts > 0 ? (
                  <Badge badgeContent={firingAlerts} color="error" max={99}>
                    {item.icon}
                  </Badge>
                ) : (
                  item.icon
                )}
              </ListItemIcon>
              {!effectiveCollapsed && (
                <ListItemText
                  primary={item.label}
                  primaryTypographyProps={{ fontWeight: active ? 600 : 400, fontSize: 14 }}
                />
              )}
            </ListItemButton>
          );
          return effectiveCollapsed ? (
            <Tooltip key={item.path} title={item.label} placement="right">
              {btn}
            </Tooltip>
          ) : (
            btn
          );
        })}
      </List>
      {isDesktop && effectiveCollapsed && (
        <>
          <Divider />
          <Box sx={{ display: 'flex', justifyContent: 'center', py: 1 }}>
            <Tooltip title="Expand sidebar" placement="right">
              <IconButton size="small" onClick={toggleCollapsed} aria-label="Expand sidebar">
                <ChevronRightIcon fontSize="small" />
              </IconButton>
            </Tooltip>
          </Box>
        </>
      )}
      {auth && !effectiveCollapsed && (
        <>
          <Divider />
          <Box sx={{ px: 2, py: 1.5 }}>
            <Typography variant="caption" color="text.secondary" display="block">
              {auth.authenticated ? 'Signed in as' : 'Session'}
            </Typography>
            <Typography variant="body2" fontWeight={600} noWrap>
              {auth.authenticated
                ? displayIdentity
                : auth.bootstrap_mode
                  ? 'Local Setup (Unauthenticated)'
                  : 'Guest (Read-Only)'}
            </Typography>
            <Typography variant="caption" color="text.secondary" noWrap display="block">
              {auth.authenticated
                ? `${auth.role === 'admin' ? 'Admin' : 'Viewer'} · ${auth.provider || 'session'} · ${auth.zone}`
                : `${auth.zone === 'internal' ? 'Internal LAN' : 'External'}`}
            </Typography>
          </Box>
        </>
      )}
    </Box>
  );

  const mobileItems = NAV_ITEMS.filter((i) => i.primaryMobile);
  const mobileActiveIndex = mobileItems.findIndex((i) => i.path === location.pathname);

  return (
    <Box sx={{ display: 'flex', minHeight: '100vh', bgcolor: 'background.default' }}>
      <AppBar
        position="fixed"
        color="default"
        elevation={0}
        sx={{
          bgcolor: 'background.paper',
          borderBottom: 1,
          borderColor: 'divider',
          width: isDesktop ? `calc(100% - ${activeDrawerWidth}px)` : '100%',
          ml: isDesktop ? `${activeDrawerWidth}px` : 0,
          transition: 'width 180ms ease, margin-left 180ms ease',
        }}
      >
        <Toolbar>
          {!isDesktop && (
            <IconButton
              edge="start"
              aria-label="Open navigation menu"
              onClick={() => setDrawerOpen(true)}
              sx={{ mr: 1 }}
            >
              <MenuIcon />
            </IconButton>
          )}
          <Typography variant="h6" sx={{ flexGrow: 1 }} noWrap>
            {NAV_ITEMS.find((i) => i.path === location.pathname)?.label ?? 'wrtpulse'}
          </Typography>
          <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.75 }}>
            {zoneChip}
            {auth?.authenticated ? (
              <Tooltip title={`Sign out (${auth.user_name || auth.user_email})`}>
                <IconButton aria-label="Sign out" onClick={handleLogout}>
                  <LogoutOutlinedIcon />
                </IconButton>
              </Tooltip>
            ) : (
              auth?.auth_configured && (
                <Tooltip title="Sign in">
                  <IconButton aria-label="Sign in" onClick={() => navigate(`/login?next=${encodeURIComponent(location.pathname + location.search)}`)}>
                    <LoginOutlinedIcon />
                  </IconButton>
                </Tooltip>
              )
            )}
            {firingAlerts > 0 && (
              <Tooltip title={`${firingAlerts} active firing alert${firingAlerts === 1 ? '' : 's'} — click to view`}>
                <IconButton aria-label="Active firing alerts" color="error" onClick={() => navigate('/alerts')}>
                  <Badge badgeContent={firingAlerts} color="error" max={99}>
                    <NotificationsOutlinedIcon />
                  </Badge>
                </IconButton>
              </Tooltip>
            )}
            <Tooltip title="Kiosk Mode (hide navigation)">
              <IconButton aria-label="Enter kiosk mode" onClick={toggleKiosk}>
                <FullscreenOutlinedIcon />
              </IconButton>
            </Tooltip>
            <Tooltip title={`Theme: ${mode} (click to switch)`}>
              <IconButton aria-label="Toggle color theme" onClick={cycleMode}>
                {themeIcon}
              </IconButton>
            </Tooltip>
          </Box>
        </Toolbar>
      </AppBar>

      {isDesktop ? (
        <Drawer
          variant="permanent"
          sx={{
            width: activeDrawerWidth,
            flexShrink: 0,
            transition: 'width 180ms ease',
            '& .MuiDrawer-paper': {
              width: activeDrawerWidth,
              boxSizing: 'border-box',
              borderRight: 1,
              borderColor: 'divider',
              transition: 'width 180ms ease',
              overflowX: 'hidden',
            },
          }}
        >
          {drawerContent}
        </Drawer>
      ) : (
        <Drawer
          variant="temporary"
          open={drawerOpen}
          onClose={() => setDrawerOpen(false)}
          ModalProps={{ keepMounted: true }}
          sx={{
            '& .MuiDrawer-paper': { width: DRAWER_WIDTH },
          }}
        >
          {drawerContent}
        </Drawer>
      )}

      <Box
        component="main"
        sx={{
          flexGrow: 1,
          minWidth: 0,
          maxWidth: '100%',
          width: isDesktop ? `calc(100% - ${activeDrawerWidth}px)` : '100%',
          p: { xs: 2, sm: 3 },
          pb: isMobile ? 10 : 4,
        }}
      >
        <Toolbar />
        {children}
      </Box>

      {isMobile && (
        <Paper
          elevation={3}
          sx={{
            position: 'fixed',
            bottom: 0,
            left: 0,
            right: 0,
            zIndex: (t) => t.zIndex.appBar,
            borderTop: 1,
            borderColor: 'divider',
          }}
        >
          <BottomNavigation
            showLabels
            value={mobileActiveIndex >= 0 ? mobileActiveIndex : false}
            onChange={(_, idx: number) => {
              const target = mobileItems[idx];
              if (target) handleNav(target.path);
            }}
          >
            {mobileItems.map((item) => (
              <BottomNavigationAction key={item.path} label={item.label} icon={item.icon} />
            ))}
          </BottomNavigation>
        </Paper>
      )}
    </Box>
  );
}
