import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { get } from 'svelte/store';
import { render, screen, fireEvent, waitFor, cleanup } from '@testing-library/svelte';

// What a change made from a report says about getting it back: there is no Undo there, so it names the backup HOPS
// made just before it, by the time Settings › Backups lists it at; and it never names one that wasn't made.

vi.mock('#lib/utils/api.ts', async () => ({
  ...(await vi.importActual<object>('#lib/utils/api.ts')),
  saveDashboard: vi.fn()
}));
vi.mock('#lib/stores/confirmModal.ts', () => ({ confirm: vi.fn(async () => true) }));

import * as api from '#lib/utils/api.ts';
import { config } from '#lib/stores/config.ts';
import { toast } from '#lib/stores/toast.ts';
import { READ_FORMAT } from '#lib/generated/wire.ts';
import { forgetServerClock, noteServerClock } from '#lib/utils/dateTime.ts';
import {
  deleteReportTiles, saveReportBackgroundEdit, saveReportTileEdit, storedTile, NO_BACKUP_WORDS, type ReportTile
} from './reportActions';
import Duplicates from '#lib/components/admin/Duplicates.svelte';
import type { Config } from '#lib/types/index.ts';
import type { TreeDashboard } from '#lib/types/layout.ts';

const tile = (id: string, name: string, x: number) => ({
  kind: 'link', id, name, link: { url: 'http://plex.example.lan', statusCheck: false }, icon: '', size: 'medium', placement: { x, y: 0 }
});
const dash = (id: string, name: string, items: unknown[]) => ({
  id, name, path: `/${id}`, position: 0, adminOnly: false, revision: 1, tabs: [{ id: `t-${id}`, name: 'Main', stopsStatusChecks: false, items }]
});
const doc = (dashboards: unknown[]) =>
  ({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards }) as unknown as Config;
const ref = (id: string, name: string, d: string, dName: string): ReportTile =>
  ({ id, name, dashboardId: d, dashboardPath: `/${d}`, dashboardName: dName, tabId: `t-${d}`, folderIds: [] });
const plex = ref('plex', 'Plex', 'home', 'Home');
const nas = ref('nas', 'NAS', 'lab', 'Lab');

/** HOPS answers each save in turn with this warning ('' = none). */
function answers(...warnings: string[]) {
  let i = 0;
  vi.mocked(api.saveDashboard).mockImplementation(async (id, d, rev) => {
    const warning = warnings[i++] ?? '';
    const all = (get(config)!.dashboards as unknown as TreeDashboard[]).map((x) => (x.id === id ? { ...d, revision: rev + 1 } : x));
    return { revision: rev + 1, layout: doc(all) as never, ...(warning ? { warning } : {}) };
  });
}
const NO_BACKUP = "Your change was made, but HOPS couldn't make the backup it takes before each change. Free some disk space; the next change makes one.";
const BUSY = "Your change was made, but HOPS didn't make the backup it takes before each change: another backup is still being made. The next change makes one.";
const LEFT_OUT = 'Saved. HOPS left out settings that other choices hide, so they no longer apply: the pin of "Plex".';

const WAY_BACK = 'To get it back: Settings (the gear) › Backups, Restore the earliest backup from 18 Nov 2026, 14:05:40 or just after ' +
  '(it puts back every dashboard as it was then).';
const NONE = "HOPS couldn't make a backup just before this change, so there is none to get it back from. An older backup on " +
  'Settings (the gear) › Backups would also undo everything changed since it was made.';

beforeEach(() => {
  // This computer's clock is 3 minutes ahead of HOPS's.
  vi.useFakeTimers({ toFake: ['Date'], now: new Date('2026-11-18T14:08:40Z') });
  noteServerClock(Date.parse('2026-11-18T14:05:40Z'));
  vi.clearAllMocks();
  toast.clear();
  config.set(doc([dash('home', 'Home', [tile('plex', 'Plex', 0), tile('plex2', 'Plex 2', 4)]), dash('lab', 'Lab', [tile('nas', 'NAS', 0)])]));
});
afterEach(() => {
  cleanup();
  forgetServerClock();
  vi.useRealTimers();
  config.set(null);
});

/** Each change a report makes, and what it says once it is made. */
const changes: { name: string; make: () => Promise<string> }[] = [
  { name: 'Delete', make: async () => (await deleteReportTiles([plex])).message },
  {
    name: 'Edit…',
    make: async () => (await saveReportTileEdit(plex, storedTile(plex)!.tile, 1, { name: 'Plex server' }, {})).message
  },
  {
    name: "a place's background",
    make: async () => (await saveReportBackgroundEdit(
      { kind: 'dashboard', id: 'home', name: 'Home', dashboardId: 'home', dashboardName: 'Home' }, 1, undefined)).message
  },
  {
    name: 'a merge (Duplicates)',
    make: async () => {
      config.set(doc([dash('home', 'Home', [tile('plex', 'Plex', 0), tile('plex2', 'Plex 2', 4)])]));
      render(Duplicates);
      await fireEvent.click(await screen.findByRole('button', { name: /^Merge, keeping the selected tile/ }));
      await fireEvent.click(screen.getByRole('button', { name: /^Delete 1 tile/ }));
      return waitFor(() => {
        const t = get(toast).find((x) => x.message.startsWith('Merged:'));
        if (!t) throw new Error('not merged yet');
        return t.message;
      });
    }
  }
];

describe.each(changes)('$name', ({ make }) => {
  it("names the earliest backup from the moment it was made, on HOPS's clock, to the second", async () => {
    answers('');
    expect(await make()).toContain(WAY_BACK);
  });

  it.each([["couldn't make it", NO_BACKUP], ['another was being made', BUSY]])('no backup (%s): says there is none, and names none', async (_why, warning) => {
    answers(warning);
    const said = await make();
    expect(said).toContain(NONE);
    expect(said).not.toContain('To get it back');
  });

  it('another warning from the save (settings left out) says nothing about the backup, so it is named', async () => {
    answers(LEFT_OUT);
    expect(await make()).toContain(WAY_BACK);
  });
});

describe('tiles deleted from 2 dashboards: a save, and a backup, for each', () => {
  it('no backup before the first: a later one would not put everything back, so none is named', async () => {
    answers(NO_BACKUP, '');
    expect((await deleteReportTiles([plex, nas])).message).toContain(NONE);
  });
  it('no backup before the second: the first holds both dashboards as they were', async () => {
    answers('', NO_BACKUP);
    expect((await deleteReportTiles([plex, nas])).message).toContain(WAY_BACK);
  });
  it('stopped after the first: what was deleted can still be put back', async () => {
    answers('');
    const saveFirst = vi.mocked(api.saveDashboard).getMockImplementation()!;
    vi.mocked(api.saveDashboard).mockImplementationOnce(saveFirst).mockRejectedValueOnce(new Error('disk full'));
    const r = await deleteReportTiles([plex, nas]);
    expect(r.ok).toBe(false);
    expect(r.message).toContain('Already saved before this failed: "Home".');
    expect(r.message).toContain(WAY_BACK);
  });
});

describe('a merge in Duplicates that stops partway', () => {
  /** Merges, keeping the first of 3 tiles: a save on Home, then one on Lab. */
  async function mergeOver2() {
    config.set(doc([dash('home', 'Home', [tile('plex', 'Plex', 0), tile('plex2', 'Plex 2', 2)]), dash('lab', 'Lab', [tile('nas', 'NAS', 0)])]));
    render(Duplicates);
    await fireEvent.click(await screen.findByRole('button', { name: /^Merge, keeping the selected tile/ }));
    await fireEvent.click(screen.getByRole('button', { name: /^Delete 2 tiles/ }));
    return (await screen.findByRole('alert')).textContent;
  }
  it('after the first save: what failed, what was saved, and how to get it back (R27-2)', async () => {
    answers('');
    const saveFirst = vi.mocked(api.saveDashboard).getMockImplementation()!;
    vi.mocked(api.saveDashboard).mockImplementationOnce(saveFirst).mockRejectedValueOnce(new Error('disk full'));
    expect(await mergeOver2()).toBe(`Couldn't merge: disk full. Already saved before this failed: "Home". ${WAY_BACK}`);
  });
  it('before anything was saved: only what failed', async () => {
    vi.mocked(api.saveDashboard).mockRejectedValueOnce(new Error('disk full'));
    expect(await mergeOver2()).toBe("Couldn't merge: disk full.");
  });
});

it("the words a report knows a missing backup by are in both of HOPS's own sentences for it", () => {
  const go = readFileSync(resolve(process.cwd(), '../backend/internal/api/backups_tables.go'), 'utf8');
  const sentences = [...go.matchAll(/"(Your change was made, but HOPS [^"]*)"/g)].map((m) => m[1]);
  expect(sentences).toHaveLength(2); // couldn't make it (each reason follows this one lead), and another was being made
  for (const s of sentences) expect(s).toContain(NO_BACKUP_WORDS);
});
