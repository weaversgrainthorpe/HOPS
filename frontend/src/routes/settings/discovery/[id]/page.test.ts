import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, waitFor, fireEvent } from '@testing-library/svelte';
import { writable } from 'svelte/store';

vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
vi.mock('$app/state', () => ({ page: { params: { id: 's1' }, url: new URL('http://localhost/settings/discovery/s1') } }));
vi.mock('$lib/stores/auth', () => ({
  isAuthenticated: writable(true),
  waitForAuthChecked: vi.fn(async () => {}),
}));
vi.mock('$lib/stores/confirmModal', () => ({ confirm: vi.fn(async () => true) }));
vi.mock('$lib/utils/api', async () => ({
  ...(await vi.importActual<object>('$lib/utils/api')),
  getScan: vi.fn(),
  getScanDiff: vi.fn(),
  updateScanResult: vi.fn(),
}));

import * as api from '$lib/utils/api';
import Page from './+page.svelte';

const m = api as unknown as Record<string, ReturnType<typeof vi.fn>>;

function result(id: string, suggestedUrl: string) {
  return {
    id, scanId: 's1', host: '10.0.0.5', port: 80, detectorId: 'x', confidence: 'high', category: 'other',
    suggestedName: `svc-${id}`, suggestedUrl, curateState: 'pending', createdAt: '2026-11-12T10:00:00Z',
  };
}

beforeEach(() => {
  Object.values(m).forEach((f) => f.mockReset?.());
  m.getScanDiff.mockResolvedValue({ baselineId: '', new: [], changed: [], gone: [] });
  m.getScan.mockResolvedValue({
    scan: { id: 's1', createdAt: '2026-11-12T10:00:00Z', cidr: '10.0.0.0/24', intensity: 'normal', state: 'complete', progressTotal: 1, progressDone: 1 },
    results: [result('r1', 'javascript:alert(1)'), result('r2', 'http://10.0.0.5:80/'), result('r3', 'http://')],
    recentHosts: [], phase: '', warnings: [],
  });
});

describe('discovery results', () => {
  it('discovery open link is not rendered for an unsafe draft url', async () => {
    const { container } = render(Page);
    await waitFor(() => expect(container.querySelectorAll('tr').length).toBeGreaterThan(3));
    const links = Array.from(container.querySelectorAll('a.open-link'));
    expect(links.some((a) => (a.getAttribute('href') ?? '').toLowerCase().startsWith('javascript:'))).toBe(false);
    expect(links.map((a) => a.getAttribute('href'))).toEqual(['http://10.0.0.5:80/']);
  });
});

// Task 24 (#8): the icon a row shows is the icon its tile gets, and is sent with it.
describe('discovery row icons', () => {
  const scan = { id: 's1', createdAt: '2026-11-12T10:00:00Z', cidr: '10.0.0.0/24', intensity: 'normal', state: 'complete', progressTotal: 1, progressDone: 1 };
  const favicon = 'data:image/png;base64,iVBORw0KGgo=';
  beforeEach(() => {
    m.updateScanResult.mockResolvedValue({ success: true });
    m.getScan.mockResolvedValue({
      scan,
      results: [
        { ...result('r1', 'https://10.0.0.5:8006/'), confidence: 'low', suggestedIcon: 'proxmox', tileIconUrl: '/api/icons/dashboard/proxmox.svg', rawFingerprint: { favicon_data_url: favicon } },
        { ...result('r2', 'http://10.0.0.6/'), confidence: 'low', suggestedIcon: 'mdi:printer', tileIcon: 'mdi:printer' },
      ],
      recentHosts: [], phase: '', warnings: [],
    });
  });

  it("shows the server's settled icon (never the favicon), and sends exactly it", async () => {
    const { container } = render(Page);
    await waitFor(() => expect(container.querySelectorAll('[data-testid="row-icon"]').length).toBe(2));
    const cells = Array.from(container.querySelectorAll<HTMLElement>('[data-testid="row-icon"]'));
    expect(cells[0].querySelector('img')?.getAttribute('src')).toContain('/api/icons/dashboard/proxmox.svg');
    expect(container.innerHTML).not.toContain(favicon);
    for (const [i, cell] of cells.entries()) {
      const box = container.querySelectorAll<HTMLInputElement>('tbody input[type="checkbox"]')[i];
      await fireEvent.click(box);
      await waitFor(() => expect(m.updateScanResult).toHaveBeenCalledTimes(i + 1));
      const sent = m.updateScanResult.mock.calls[i][2].overrides;
      expect({ icon: sent.icon, iconUrl: sent.iconUrl }).toEqual({ icon: cell.dataset.icon, iconUrl: cell.dataset.iconUrl });
    }
    expect(m.updateScanResult.mock.calls[0][2].overrides).toMatchObject({ icon: '', iconUrl: '/api/icons/dashboard/proxmox.svg' });
    expect(m.updateScanResult.mock.calls[1][2].overrides).toMatchObject({ icon: 'mdi:printer', iconUrl: '' });
  });
});
