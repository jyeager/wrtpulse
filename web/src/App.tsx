import { BrowserRouter, Navigate, Route, Routes } from 'react-router-dom';

import { AppShell } from './components/AppShell';
import { AuthProvider } from './context/AuthContext';
import { DevicesPage } from './pages/DevicesPage';
import { DHCPPage } from './pages/DHCPPage';
import { ExternalConnectionsPage } from './pages/ExternalConnectionsPage';
import { LoginPage } from './pages/LoginPage';
import { NodesPage } from './pages/NodesPage';
import { OverviewPage } from './pages/OverviewPage';
import { PlaceholderPage } from './pages/PlaceholderPage';
import { SettingsPage } from './pages/SettingsPage';
import { TopologyPage } from './pages/TopologyPage';
import { VLANsPage } from './pages/VLANsPage';
import { WirelessPage } from './pages/WirelessPage';
import { AppThemeProvider } from './theme/theme';

export function AppRoutes() {
  return (
    <Routes>
      <Route path="/login" element={<LoginPage />} />
      <Route
        path="*"
        element={
          <AppShell>
            <Routes>
              <Route path="/" element={<OverviewPage />} />
              <Route path="/nodes" element={<NodesPage />} />
              <Route path="/vlans" element={<VLANsPage />} />
              <Route path="/dhcp" element={<DHCPPage />} />
              <Route path="/wireless" element={<WirelessPage />} />
              <Route path="/topology" element={<TopologyPage />} />
              <Route path="/devices" element={<DevicesPage />} />
              <Route path="/connections" element={<ExternalConnectionsPage />} />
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
              <Route path="/settings" element={<SettingsPage />} />
              <Route path="*" element={<Navigate to="/" replace />} />
            </Routes>
          </AppShell>
        }
      />
    </Routes>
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
