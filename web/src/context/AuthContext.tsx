import React, { createContext, useContext, useEffect, useMemo, useState } from 'react';
import { api, AuthMe } from '../api/client';

interface AuthContextValue {
  auth: AuthMe | null;
  loading: boolean;
  kioskMode: boolean;
  refreshAuth: () => Promise<void>;
}

const AuthContext = createContext<AuthContextValue | null>(null);

export function useAuth(): AuthContextValue {
  const ctx = useContext(AuthContext);
  if (!ctx) {
    throw new Error('useAuth must be used within AuthProvider');
  }
  return ctx;
}

export function AuthProvider({ children }: { children: React.ReactNode }) {
  const [auth, setAuth] = useState<AuthMe | null>(null);
  const [loading, setLoading] = useState(true);

  const kioskMode = useMemo(() => {
    const params = new URLSearchParams(window.location.search);
    return params.get('kiosk') === '1' || params.get('kiosk') === 'true';
  }, []);

  const refreshAuth = async () => {
    try {
      const me = await api.getAuthMe();
      setAuth(me);
    } catch {
      setAuth(null);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    void refreshAuth();
  }, []);

  const value = useMemo(
    () => ({ auth, loading, kioskMode, refreshAuth }),
    [auth, loading, kioskMode],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}
