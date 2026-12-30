import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen } from '@testing-library/svelte';
import { writable } from 'svelte/store';

// Task 87 fix round 1 (M4): an added (promoted) row shows its category's icon beside the name, and a
// category with no icon shows just the name: no Icon drawn for an empty icon. Iconify draws nothing in
// jsdom, so a stub shows every Icon drawn.
vi.mock('@iconify/svelte', async () => ({ default: (await import('../../../test/mocks/IconStub.svelte')).default }));
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
vi.mock('#lib/stores/auth.ts', () => ({
  isAuthenticated: writable(true),
  waitForAuthChecked: vi.fn(async () => {}),
}));
vi.mock('#lib/stores/confirmModal.ts', () => ({ confirm: vi.fn(async () => true) }));
vi.mock('#lib/utils/api.ts', async () => ({
  ...(await vi.importActual<object>('#lib/utils/api.ts')),
  getDiscoveryCategories: vi.fn(),
  getLatestScan: vi.fn(),
  setResult: vi.fn(),
  addResults: vi.fn(),
}));

import * as api from '#lib/utils/api.ts';
import { categoryList } from '../../../test/discoveryCategoryFixture';
import Page from './+page.svelte';
import { latestScan, scanAnswer, shownResult } from '../../../test/latestScanFixture';

const m = api as unknown as Record<string, ReturnType<typeof vi.fn>>;

// Rows that are Added: a tile on a dashboard already has their address (the server's mark).
const row = (id: number, category: string) => shownResult(id, { category, added: true });

beforeEach(() => {
  Object.values(m).forEach((f) => f.mockReset?.());
  m.getDiscoveryCategories.mockResolvedValue(categoryList([
    { ref: 'bare', name: 'Bare', icon: { ref: '' } },
    { ref: 'lab', name: 'Lab', icon: { ref: 'mdi:flask' } }
  ]));
  m.getLatestScan.mockResolvedValue(scanAnswer(latestScan({ results: [row(1, 'bare'), row(2, 'lab')] })));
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
