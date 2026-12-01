import React, { useState } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import {
  AppBar,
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
import DarkModeOutlinedIcon from '@mui/icons-material/DarkModeOutlined';
import LightModeOutlinedIcon from '@mui/icons-material/LightModeOutlined';
import SettingsBrightnessOutlinedIcon from '@mui/icons-material/SettingsBrightnessOutlined';
import LockOutlinedIcon from '@mui/icons-material/LockOutlined';
import ShieldOutlinedIcon from '@mui/icons-material/ShieldOutlined';

import { useAuth } from '../context/AuthContext';
import { useThemeMode } from '../theme/theme';

const DRAWER_WIDTH = 248;

interface NavItem {
  label: string;
  path: string;
  icon: React.ReactNode;
  primaryMobile?: boolean;
}

const NAV_ITEMS: NavItem[] = [
  { label: 'Overview', path: '/', icon: <DashboardOutlinedIcon />, primaryMobile: true },
  { label: 'Nodes', path: '/nodes', icon: <RouterOutlinedIcon />, primaryMobile: true },
  { label: 'Topology', path: '/topology', icon: <HubOutlinedIcon />, primaryMobile: true },
  { label: 'Devices', path: '/devices', icon: <DevicesOutlinedIcon /> },
  { label: 'VLANs', path: '/vlans', icon: <LanOutlinedIcon /> },
  { label: 'DHCP', path: '/dhcp', icon: <DnsOutlinedIcon /> },
  { label: 'Wi-Fi', path: '/wireless', icon: <WifiOutlinedIcon /> },
  { label: 'Logs', path: '/logs', icon: <ArticleOutlinedIcon />, primaryMobile: true },
  { label: 'Alerts', path: '/alerts', icon: <NotificationsOutlinedIcon /> },
  { label: 'Settings', path: '/settings', icon: <SettingsOutlinedIcon /> },
];

export function AppShell({ children }: { children: React.ReactNode }) {
  const theme = useTheme();
  const isDesktop = useMediaQuery(theme.breakpoints.up('lg'));
  const isMobile = useMediaQuery(theme.breakpoints.down('sm'));
  const [drawerOpen, setDrawerOpen] = useState(false);

  const location = useLocation();
  const navigate = useNavigate();
  const { auth, kioskMode } = useAuth();
  const { mode, cycleMode } = useThemeMode();

  const handleNav = (path: string) => {
    navigate(path);
    setDrawerOpen(false);
  };

  if (kioskMode) {
    return (
      <Box sx={{ minHeight: '100vh', bgcolor: 'background.default', p: { xs: 2, sm: 3 } }}>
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

  const zoneChip = (() => {
    if (!auth) return null;
    if (auth.bootstrap_mode) {
      return (
        <Chip
          size="small"
          icon={<ShieldOutlinedIcon />}
          label="Local Setup"
          color="primary"
          variant="outlined"
        />
      );
    }
    if (auth.read_only) {
      return (
        <Chip
          size="small"
          icon={<LockOutlinedIcon />}
          label="Read-Only"
          color="default"
          variant="outlined"
        />
      );
    }
    return (
      <Chip
        size="small"
        icon={<ShieldOutlinedIcon />}
        label={auth.role === 'admin' ? 'Admin' : 'Viewer'}
        color="success"
        variant="outlined"
      />
    );
  })();

  const drawerContent = (
    <Box sx={{ display: 'flex', flexDirection: 'column', height: '100%' }}>
      <Toolbar sx={{ px: 2.5 }}>
        <RouterOutlinedIcon color="primary" sx={{ mr: 1.5 }} />
        <Typography variant="h6" noWrap>
          wrtpulse
        </Typography>
      </Toolbar>
      <Divider />
      <List sx={{ px: 1.5, py: 1.5, flexGrow: 1 }}>
        {NAV_ITEMS.map((item) => {
          const active = location.pathname === item.path;
          return (
            <ListItemButton
              key={item.path}
              selected={active}
              onClick={() => handleNav(item.path)}
              sx={{
                borderRadius: 999,
                mb: 0.5,
                minHeight: 44,
              }}
            >
              <ListItemIcon sx={{ minWidth: 40, color: active ? 'primary.main' : 'text.secondary' }}>
                {item.icon}
              </ListItemIcon>
              <ListItemText
                primary={item.label}
                primaryTypographyProps={{ fontWeight: active ? 600 : 400, fontSize: 14 }}
              />
            </ListItemButton>
          );
        })}
      </List>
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
          width: isDesktop ? `calc(100% - ${DRAWER_WIDTH}px)` : '100%',
          ml: isDesktop ? `${DRAWER_WIDTH}px` : 0,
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
          <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
            {zoneChip}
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
            width: DRAWER_WIDTH,
            flexShrink: 0,
            '& .MuiDrawer-paper': {
              width: DRAWER_WIDTH,
              boxSizing: 'border-box',
              borderRight: 1,
              borderColor: 'divider',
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
          width: isDesktop ? `calc(100% - ${DRAWER_WIDTH}px)` : '100%',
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
