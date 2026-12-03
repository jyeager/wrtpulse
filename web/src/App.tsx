import { BrowserRouter, Navigate, Route, Routes } from 'react-router-dom';

import { AppShell } from './components/AppShell';
import { AuthProvider } from './context/AuthContext';
import { DHCPPage } from './pages/DHCPPage';
import { NodesPage } from './pages/NodesPage';
import { OverviewPage } from './pages/OverviewPage';
import { PlaceholderPage } from './pages/PlaceholderPage';
import { TopologyPage } from './pages/TopologyPage';
import { VLANsPage } from './pages/VLANsPage';
import { WirelessPage } from './pages/WirelessPage';
import { AppThemeProvider } from './theme/theme';

export function AppRoutes() {
  return (
    <AppShell>
      <Routes>
        <Route path="/" element={<OverviewPage />} />
        <Route path="/nodes" element={<NodesPage />} />
        <Route path="/vlans" element={<VLANsPage />} />
        <Route path="/dhcp" element={<DHCPPage />} />
        <Route path="/wireless" element={<WirelessPage />} />
        <Route path="/topology" element={<TopologyPage />} />
        <Route
          path="/devices"
          element={
            <PlaceholderPage
              title="Connected Devices"
              phase="Phase 4 — PRD 0002"
              description="Multi-MAC/IP device inventory, offline MAC manufacturer DB, age-based archiving, live selected-device traffic graph, and on-demand WAN path overlay."
            />
          }
        />
        <Route
          path="/logs"
          element={
            <PlaceholderPage
              title="Syslog Explorer"
              phase="Phase 6 — PRD 0004"
              description="Dual-mode syslog ingestion (direct listener + external per-node SSH tail), FTS5 full-text search, Warnings & Errors surfacing, and query-to-rule creation."
            />
          }
        />
        <Route
          path="/alerts"
          element={
            <PlaceholderPage
              title="Alerts & Channels"
              phase="Phase 6 — PRD 0004"
              description="Unified alert rules and Discord, Pushover, ntfy, and Generic Webhook delivery history."
            />
          }
        />
        <Route
          path="/settings"
          element={
            <PlaceholderPage
              title="Settings, Auth & Reverse Proxy"
              phase="Phase 3 — PRD 0005"
              description="OIDC / GitHub OAuth allowlist, per-VLAN trust controls, break-glass local admin, and OpenWRT Nginx + Let's Encrypt + DDNS deployment."
            />
          }
        />
        <Route
          path="/login"
          element={
            <PlaceholderPage
              title="Sign In Required"
              phase="Phase 3 — PRD 0005"
              description="External access requires OAuth / OIDC authentication. Configure OIDC or GitHub OAuth from a trusted internal VLAN in Phase 3."
            />
          }
        />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
    </AppShell>
  );
}

export function App() {
  return (
    <AppThemeProvider>
      <AuthProvider>
        <BrowserRouter>
          <AppRoutes />
        </BrowserRouter>
      </AuthProvider>
    </AppThemeProvider>
  );
}

export default App;
