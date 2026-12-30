import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen } from '@testing-library/svelte';

vi.mock('#lib/utils/api.ts', async () => {
  const actual = await vi.importActual<typeof import('#lib/utils/api.ts')>('#lib/utils/api.ts');
  return { ...actual, getDeadLinks: vi.fn() };
});

import * as api from '#lib/utils/api.ts';
import DeadLinks from './DeadLinks.svelte';
import { config } from '#lib/stores/config.ts';
import type { Config } from '#lib/types/index.ts';

// The gate rule (store.decideCheck): Off in Settings › Global settings stops every tile; a dashboard, tab or folder
// is only a gate (Off stops the tiles in it, On watches nothing unless the tile is On).
const report = (checksEnabled: boolean, checkedTiles: number): api.DeadLinksReport => ({
  checksEnabled, thresholdHours: 168, historyStartedAt: '2026-09-01T00:00:00Z', checkedTiles, links: []
});

async function stateOf(container: HTMLElement, name: string): Promise<Element> {
  return vi.waitFor(() => {
    const el = container.querySelector(`[data-state="${name}"]`);
    if (!el) throw new Error(`no ${name} state`);
    return el;
  });
}

const squash = (s: string | null | undefined) => (s ?? '').replace(/\s+/g, ' ').trim();

describe('DeadLinks states', () => {
  beforeEach(() => vi.mocked(api.getDeadLinks).mockReset());

  it('global Off: says only how to turn them on, at the real setting and place', async () => {
    vi.mocked(api.getDeadLinks).mockResolvedValue(report(false, 0));
    const { container } = render(DeadLinks);
    const s = await stateOf(container, 'checks-off');
    expect(squash(s.textContent)).toBe(
      "Status checks are turned off, so HOPS isn't watching any tile for dead links. To turn them on, set " +
        'Check whether tiles are up to On in Settings › Global settings › Status checks.'
    );
    expect(s.querySelector('a')?.getAttribute('href')).toBe('/settings/global#status-checks');
    expect(container.querySelector('[data-state="history"]')).toBeNull();
  });

  it('global On, no tile checked: set Status check to On for a tile; an Off dashboard, tab or folder stops its tiles', async () => {
    vi.mocked(api.getDeadLinks).mockResolvedValue(report(true, 0));
    const { container } = render(DeadLinks);
    const s = await stateOf(container, 'none-checked');
    expect(squash(s.textContent)).toBe(
      "No tile has its status check on, so HOPS isn't watching any tile for dead links. To watch one, edit the " +
        'tile and set Status check to On; a dashboard, tab or folder set to Off stops the tiles in it. Check all ' +
        'links now tests every link tile once.'
    );
  });

  // R27: Blocked status checks lists these tiles, so "no tile has its status check on" would be untrue.
  it('global On, tiles set to On but all stopped above: says that, with the way to Blocked status checks', async () => {
    const tile = (id: string) => ({ kind: 'link', id, name: id, link: { url: 'http://x.example.lan', statusCheck: true }, placement: { x: 0, y: 0 } });
    const doc = (n: number) => ({
      format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC',
      dashboards: [{ id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 1, settings: { statusChecksEnabled: false },
        tabs: [{ id: 't', name: 'T', stopsStatusChecks: false, items: Array.from({ length: n }, (_, i) => tile(`a${i}`)) }] }]
    }) as unknown as Config;
    vi.mocked(api.getDeadLinks).mockResolvedValue(report(true, 0));
    config.set(doc(2));
    const { container } = render(DeadLinks);
    const s = await stateOf(container, 'none-checked');
    expect(squash(s.textContent)).toBe(
      "No tile is being checked, so HOPS isn't watching any tile for dead links. 2 tiles have their status check on, but their " +
        'dashboard, tab or folder is set to Off, which stops them. To see and change them, open Settings › Dashboards › ' +
        'Blocked status checks. Check all links now tests every link tile once.'
    );
    expect(s.querySelector('a')?.getAttribute('href')).toBe('/settings/dashboards/blocked-status-checks');
    config.set(doc(1));
    await vi.waitFor(() => expect(squash(s.textContent)).toContain('1 tile has its status check on, but its dashboard, tab or folder is set to Off, which stops it. To see and change it, open'));
    config.set(null);
  });

  it('the count of checked tiles has the one number style', async () => {
    vi.mocked(api.getDeadLinks).mockResolvedValue(report(true, 1200));
    const { container } = render(DeadLinks);
    expect(squash((await stateOf(container, 'none-dead')).textContent)).toMatch(/^No dead links among the 1,200 tiles with a status check on\./);
  });

  it('tiles checked, none dead: says so, with how far back the history goes', async () => {
    vi.mocked(api.getDeadLinks).mockResolvedValue(report(true, 2));
    const { container } = render(DeadLinks);
    await screen.findByText(/No dead links among the 2 tiles with a status check on/);
    expect(container.querySelector('[data-state="checks-off"]')).toBeNull();
    expect(container.querySelector('[data-state="history"]')).not.toBeNull();
  });
});

describe('DeadLinks rows (Task 54: THE report row)', () => {
  beforeEach(() => vi.mocked(api.getDeadLinks).mockReset());

  it("each row shows the tile's own picture from the dashboards, its name and the one path line", async () => {
    config.set({
      format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC',
      dashboards: [{ id: 'd', name: 'Home', path: '/home', position: 0, revision: 1, adminOnly: false, display: { animatedFolderBackgrounds: true, animations: 'on', stickyBars: true }, backgrounds: [], icons: [{ ref: 'yours:pic', address: '/pictures/pic.png' }], tabs: [{ id: 't', name: 'Main', stopsStatusChecks: false, items: [
        { kind: 'link', id: 'pic', name: 'Pic', placement: { x: 0, y: 0 }, link: { url: 'https://pic.example.lan/', statusCheck: false }, icon: 'yours:pic' },
        { kind: 'link', id: 'bare', name: 'Bare', placement: { x: 4, y: 0 }, link: { url: 'https://bare.example.lan/', statusCheck: false } }
      ] }] }]
    } as unknown as Config);
    const link = (id: string, name: string): api.DeadLink => ({
      id, name, url: `https://${id}.example.lan/`, dashboardId: 'd', dashboardPath: '/home', dashboardName: 'Home',
      tabId: 't', folderIds: [], path: ['Home', 'Main'], failingSince: '2026-11-01T00:00:00Z', lastChecked: '2026-11-01T00:00:00Z', lastError: ''
    });
    vi.mocked(api.getDeadLinks).mockResolvedValue({ ...report(true, 2), links: [link('pic', 'Pic'), link('bare', 'Bare')] });
    try {
      const { container } = render(DeadLinks);
      const row = await vi.waitFor(() => {
        const el = container.querySelector('[data-dead-link="pic"]');
        if (!el) throw new Error('no row');
        return el;
      });
      expect(row.querySelector('.row-pic img')?.getAttribute('src')).toBe('/pictures/pic.png');
      expect(row.querySelector('.row-name')?.textContent).toBe('Pic');
      expect(row.querySelector('.path')?.textContent).toBe('Home › Main');
      // No picture of its own: the tile glyph, never an empty image.
      expect(container.querySelector('[data-dead-link="bare"] .row-pic img')).toBeNull();
    } finally {
      config.set(null);
    }
  });
});

describe('Task 162 L8: a failing start HOPS could not read', () => {
  it('the row stays, and says the start is unknown, never "an unknown time"', async () => {
    vi.mocked(api.getDeadLinks).mockResolvedValue({
      ...report(true, 1),
      links: [{
        id: 'odd', name: 'Odd', url: 'https://odd.example.lan/', dashboardId: 'd', dashboardPath: '/home', dashboardName: 'Home',
        tabId: 't', folderIds: [], path: ['Home', 'Main'], failingSince: '', lastChecked: '2026-11-01T00:00:00Z', lastError: ''
      }]
    });
    const { container } = render(DeadLinks);
    const row = await vi.waitFor(() => {
      const el = container.querySelector('[data-dead-link="odd"]');
      if (!el) throw new Error('no row');
      return el;
    });
    expect(row.querySelector('.since')?.textContent).toBe("Failing since: unknown (HOPS couldn't read when it started failing)");
  });
});
