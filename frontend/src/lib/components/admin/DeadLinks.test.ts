import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen } from '@testing-library/svelte';

vi.mock('$lib/utils/api', async () => {
  const actual = await vi.importActual<typeof import('$lib/utils/api')>('$lib/utils/api');
  return { ...actual, getDeadLinks: vi.fn() };
});

import * as api from '$lib/utils/api';
import DeadLinks from './DeadLinks.svelte';
import { config } from '$lib/stores/config';
import type { Config } from '$lib/types';

// Status checks are layered: with the global setting Off, a dashboard, tab, folder or tile
// set to On is still checked. "Turned off" may only be said when nothing is checked at all.
const report = (checksEnabled: boolean, checkedTiles: number): api.DeadLinksReport => ({
  checksEnabled, thresholdHours: 168, historyStartedAt: '2026-09-01T00:00:00Z', checkedTiles, links: []
});

describe('DeadLinks states', () => {
  beforeEach(() => vi.mocked(api.getDeadLinks).mockReset());

  it('global Off and nothing checked: says checks are off, and how to turn them on', async () => {
    vi.mocked(api.getDeadLinks).mockResolvedValue(report(false, 0));
    const { container } = render(DeadLinks);
    const s = await vi.waitFor(() => {
      const el = container.querySelector('[data-state="checks-off"]');
      if (!el) throw new Error('no checks-off state');
      return el;
    });
    expect(s.textContent).toContain('Status checks are turned off');
    expect(s.textContent).toMatch(/dashboard, tab, folder or tile/);
    expect(s.textContent).not.toContain('for all dashboards');
  });

  it('global Off but tiles checked lower down: lists them, never "turned off"', async () => {
    vi.mocked(api.getDeadLinks).mockResolvedValue(report(false, 2));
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
      dashboards: [{ id: 'd', name: 'Home', path: '/home', position: 0, revision: 1, adminOnly: false, display: { animatedFolderBackgrounds: true, animations: 'on', stickyBars: true }, backgrounds: [], icons: [{ ref: 'yours:pic', address: '/icons/pic.png' }], tabs: [{ id: 't', name: 'Main', stopsStatusChecks: false, items: [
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
      expect(row.querySelector('.row-pic img')?.getAttribute('src')).toBe('/icons/pic.png');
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
