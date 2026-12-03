import { render, screen, waitFor } from '@testing-library/react';
import { vi } from 'vitest';
import { App } from '../App';

describe('wrtpulse App shell', () => {
  beforeEach(() => {
    vi.stubGlobal(
      'fetch',
      vi.fn((input: string | URL | Request) => {
        const url = typeof input === 'string' ? input : input instanceof URL ? input.toString() : input.url;
        if (url.includes('/api/v1/auth/me')) {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                zone: 'internal',
                authenticated: false,
                role: 'anonymous',
                can_edit: true,
                read_only: false,
                auth_configured: false,
                bootstrap_mode: true,
              }),
              { status: 200, headers: { 'Content-Type': 'application/json' } },
            ),
          );
        }
        if (url.includes('/api/v1/changes')) {
          return Promise.resolve(
            new Response(JSON.stringify({ changes: [] }), {
              status: 200,
              headers: { 'Content-Type': 'application/json' },
            }),
          );
        }
        return Promise.resolve(
          new Response(
            JSON.stringify({
              loaded_at: '2026-12-01T00:00:00Z',
              nodes: [],
              vlans: [],
              dhcp_servers: [],
              dhcp_pools: [],
              wireless_radios: [],
              wireless_vifs: [],
              topology_devices: [],
              topology_links: [],
            }),
            { status: 200, headers: { 'Content-Type': 'application/json' } },
          ),
        );
      }),
    );
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('renders Material Design 3 shell and empty environment overview', async () => {
    render(<App />);
    await waitFor(() => {
      expect(screen.getByText('Environment Overview')).toBeInTheDocument();
    });
    expect(screen.getByLabelText('Toggle color theme')).toBeInTheDocument();
    expect(screen.getByText('Local Setup')).toBeInTheDocument();
  });
});
