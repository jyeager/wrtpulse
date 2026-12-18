import { BrowserRouter, Navigate, Route, Routes } from 'react-router-dom';

import { AppShell } from './components/AppShell';
import { AuthProvider } from './context/AuthContext';
import { AlertsPage } from './pages/AlertsPage';
import { DevicesPage } from './pages/DevicesPage';
import { DHCPPage } from './pages/DHCPPage';
import { DNSPage } from './pages/DNSPage';
import { ExternalConnectionsPage } from './pages/ExternalConnectionsPage';
import { LoginPage } from './pages/LoginPage';
import { LogsPage } from './pages/LogsPage';
import { NginxPage } from './pages/NginxPage';
import { NodesPage } from './pages/NodesPage';
import { OverviewPage } from './pages/OverviewPage';
import { SettingsPage } from './pages/SettingsPage';
import { SpeedTestPage } from './pages/SpeedTestPage';
import { TopologyPage } from './pages/TopologyPage';
import { TrafficAnalysisPage } from './pages/TrafficAnalysisPage';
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
              <Route path="/dns" element={<DNSPage />} />
              <Route path="/wireless" element={<WirelessPage />} />
              <Route path="/topology" element={<TopologyPage />} />
              <Route path="/devices" element={<DevicesPage />} />
              <Route path="/connections" element={<ExternalConnectionsPage />} />
              <Route path="/traffic" element={<TrafficAnalysisPage />} />
              <Route path="/speedtest" element={<SpeedTestPage />} />
              <Route path="/logs" element={<LogsPage />} />
              <Route path="/nginx" element={<NginxPage />} />
              <Route path="/alerts" element={<AlertsPage />} />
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
