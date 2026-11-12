import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, waitFor } from '@testing-library/svelte';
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
