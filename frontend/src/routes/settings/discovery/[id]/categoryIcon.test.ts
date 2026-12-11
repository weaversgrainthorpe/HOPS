import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen } from '@testing-library/svelte';
import { writable } from 'svelte/store';

// Task 87 fix round 1 (M4): an added (promoted) row shows its category's icon beside the name, and a
// category with no icon shows just the name: no Icon drawn for an empty icon. Iconify draws nothing in
// jsdom, so a stub shows every Icon drawn.
vi.mock('@iconify/svelte', async () => ({ default: (await import('../../../../test/mocks/IconStub.svelte')).default }));
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
vi.mock('$app/state', () => ({ page: { params: { id: 's1' }, url: new URL('http://localhost/settings/discovery/s1') } }));
vi.mock('$lib/stores/auth', () => ({
  isAuthenticated: writable(true),
  waitForAuthChecked: vi.fn(async () => {}),
}));
vi.mock('$lib/stores/confirmModal', () => ({ confirm: vi.fn(async () => true) }));
vi.mock('$lib/utils/api', async () => ({
  ...(await vi.importActual<object>('$lib/utils/api')),
  getDiscoveryCategories: vi.fn(),
  getScan: vi.fn(),
  getScanDiff: vi.fn(),
  updateScanResult: vi.fn(),
  promoteScan: vi.fn(),
  lookupAddress: vi.fn(),
}));

import * as api from '$lib/utils/api';
import { categoryList } from '../../../../test/discoveryCategoryFixture';
import Page from './+page.svelte';

const m = api as unknown as Record<string, ReturnType<typeof vi.fn>>;

const row = (id: string, category: string) => ({
  id, scanId: 's1', host: '10.0.0.5', port: 80, detectorId: 'x', confidence: 'high', category,
  suggestedName: `svc-${id}`, suggestedUrl: 'http://10.0.0.5:80/', curateState: 'promoted', createdAt: '2026-11-12T10:00:00Z',
});

beforeEach(() => {
  Object.values(m).forEach((f) => f.mockReset?.());
  m.getScanDiff.mockResolvedValue({ baselineId: '', new: [], changed: [], gone: [] });
  m.getDiscoveryCategories.mockResolvedValue(categoryList([
    { ref: 'bare', name: 'Bare', icon: { ref: '' } },
    { ref: 'lab', name: 'Lab', icon: { ref: 'mdi:flask' } }
  ]));
  m.getScan.mockResolvedValue({
    scan: { id: 's1', createdAt: '2026-11-12T10:00:00Z', cidr: '10.0.0.0/24', intensity: 'normal', state: 'complete', progressTotal: 1, progressDone: 1 },
    results: [row('r1', 'bare'), row('r2', 'lab')],
    recentHosts: [], phase: '', warnings: [],
  });
});

describe('an added row’s category (Task 87)', () => {
  it('a category with no icon shows just its name; one with an icon draws it', async () => {
    const { container } = render(Page);
    const bare = await screen.findByText((_, el) => !!el?.classList.contains('cat-static') && el.textContent?.trim() === 'Bare');
    expect(bare.querySelector('[data-icon-stub]')).toBeNull();
    expect(bare.querySelector('img')).toBeNull();
    const lab = [...container.querySelectorAll('.cat-static')].find((e) => e.textContent?.trim() === 'Lab') as HTMLElement;
    expect(lab.querySelector('[data-icon-stub]')?.getAttribute('data-icon-stub')).toBe('mdi:flask');
  });
});
