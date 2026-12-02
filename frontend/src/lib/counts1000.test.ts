import { describe, it, expect, vi } from 'vitest';
import { READ_FORMAT } from '$lib/generated/wire';

// Review round 3 of Task 179: counts over 999 in these messages are in the one number style (formatCount,
// rulebook 55), never "1500" beside "1,500".
vi.mock('$lib/stores/confirmModal', async (orig) => ({ ...(await orig<object>()), confirm: vi.fn(async () => false) }));
import { confirm } from '$lib/stores/confirmModal';
import { config } from '$lib/stores/config';
import { LAYOUT_VERSION } from '$lib/layout/geometry';
import { deleteReportTiles, type ReportTile } from '$lib/editor/reportActions';
import { deleteDashboardsLabel, describeDashboardsDelete } from '$lib/settings/deleteDashboards';
import { summaryLine } from '$lib/pictures/removedPictures';
import type { Config } from '$lib/types';

describe('counts over 999', () => {
  it('Settings › Dashboards: the delete question, its "and N more", its button and the hidden note', () => {
    const ticked = Array.from({ length: 1500 }, (_, i) => ({ id: `d${i}`, name: `D${i}` }));
    const r = describeDashboardsDelete(ticked, { hidden: 1200 });
    expect(r.title).toBe('Delete these 1,500 dashboards?');
    expect(r.message).toContain('and 1,495 more.');
    expect(r.message).toContain('Including 1,200 not shown by your search.');
    expect(r.confirmText).toBe('Delete 1,500 dashboards');
    expect(deleteDashboardsLabel(1500)).toBe('Delete 1,500 dashboards');
  });

  it('the Removed pictures list: "Removed 1,500 pictures", "Copied 1,200 pictures"', () => {
    const rec = { id: 1, at: '2026-11-27T10:00:00Z', event: 'upgrade' as const, copiedIcons: 1200, copiedBackgrounds: 0, removed: 1500, rows: [] };
    expect(summaryLine(rec)).toContain('Copied 1,200 pictures');
    expect(summaryLine(rec)).toContain('Removed 1,500 pictures.');
  });

  it('Dead links and Check all links: the delete question, its "and N more", its button and the hidden note', async () => {
    const n = 1500;
    const tiles = Array.from({ length: n }, (_, i) => ({ kind: 'link', id: `x${i}`, name: `X${i}`, link: { url: 'http://x.test', statusCheck: false }, size: 'small', placement: { x: (i % 24) * 2, y: Math.floor(i / 24) * 2 } }));
    config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ id: 'd', name: 'Home', path: '/home', position: 0, adminOnly: false, revision: 1, tabs: [{ id: 't', name: 'Main', stopsStatusChecks: false, items: tiles }] }] } as unknown as Config);
    const targets: ReportTile[] = tiles.map((t) => ({ id: t.id, name: t.name, dashboardId: 'd', dashboardPath: '/home', dashboardName: 'Home', tabId: 't', folderIds: [] }));
    const out = await deleteReportTiles(targets, { hidden: 1200 });
    expect(out).toMatchObject({ ok: false, cancelled: true });
    const ask = vi.mocked(confirm).mock.calls[0][0];
    expect(ask.title).toBe('Delete these 1,500 tiles?');
    expect(ask.list?.at(-1)).toBe('and 1,495 more');
    expect(ask.notes).toContain('Including 1,200 not shown by your filters.');
    expect(ask.confirmText).toBe('Delete 1,500 tiles');
    // None of them where the list says any more.
    config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ id: 'd', name: 'Home', path: '/home', position: 0, adminOnly: false, revision: 1, tabs: [{ id: 't', name: 'Main', stopsStatusChecks: false, items: [] }] }] } as unknown as Config);
    const gone = await deleteReportTiles(targets.slice(0, 1200));
    expect(gone.message).toMatch(/^Nothing was deleted: none of these 1,200 tiles is where the list says any more/);
    config.set(null);
  });
});
