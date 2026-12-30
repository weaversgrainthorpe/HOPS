// An answer not in this build's wire form (its `format` is not READ_FORMAT) is in another form (or was served by
// another backend). This build writes the current form, so it must REFUSE to save into it — visibly — rather than
// mix forms. Never silent: a toast says why and what to do.
import { describe, it, expect, beforeEach, vi } from 'vitest';
import { READ_FORMAT } from '#lib/generated/wire.ts';
import { get } from 'svelte/store';

vi.mock('#lib/utils/api.ts', async () => ({
  ...(await vi.importActual<object>('#lib/utils/api.ts')),
  saveDashboard: vi.fn(),
  transferNodes: vi.fn(),
  getConfig: vi.fn()
}));

import * as api from '#lib/utils/api.ts';
import { PAGE_OUT_OF_DATE } from '#lib/utils/api.ts';
import { config, layoutFormProblem, applySavedLayout, saveDashboardDetails } from './config';
import { apply, begin, save, resetEditSessionForTests, session, dirty } from './editSession';
import { toast } from './toast';
import { updateNode } from '#lib/editor/treeOps.ts';
import { transferAndRebase } from '#lib/editor/editorActions.ts';
import type { Config } from '#lib/types/index.ts';
import type { TreeDashboard } from '#lib/types/layout.ts';

function dash(): TreeDashboard {
  return { adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
    id: 'd', name: 'D', path: '/d', position: 0, revision: 7,
    tabs: [{ id: 't', name: 'T', stopsStatusChecks: false, items: [
      { kind: 'link', id: 'a', name: 'A', link: { url: 'http://a.test', statusCheck: false }, placement: { x: 0, y: 0 } } as never
    ] }]
  };
}
/** A held answer marked with `format` (none: 0, an answer in no form this build reads). */
function load(format = 0): void {
  config.set({ format, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash()] } as Config);
}
function edit(): void {
  begin('d');
  apply('Rename', (d) => updateNode(d, 'a', { name: 'Renamed' } as never));
}

beforeEach(() => {
  resetEditSessionForTests();
  vi.mocked(api.saveDashboard).mockReset();
  vi.mocked(api.transferNodes).mockReset();
  toast.clear();
});

describe('layoutFormProblem', () => {
  it('is null only for an answer in the format this build reads', () => {
    expect(layoutFormProblem({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [] })).toBeNull();
    expect(layoutFormProblem({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [] })).toBe(PAGE_OUT_OF_DATE);
    // An older format (0), a newer one (a server updated after this page loaded) and none at all are another form.
    expect(layoutFormProblem({ format: READ_FORMAT + 1, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [] })).toBe(PAGE_OUT_OF_DATE);
    expect(layoutFormProblem({ configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [] } as never)).toBe(PAGE_OUT_OF_DATE);
    expect(layoutFormProblem(null)).toBe(PAGE_OUT_OF_DATE);
  });
  it('tells the user what happened and what to do', () => {
    expect(PAGE_OUT_OF_DATE).toMatch(/HOPS was upgraded since this page was loaded/);
    expect(PAGE_OUT_OF_DATE).toMatch(/reload/i);
  });
});

describe('the editor refuses to save into a document at another layout version', () => {
  it('save(): refused with a visible error; nothing is sent; the draft is kept', async () => {
    load();
    edit();
    const err = vi.spyOn(toast, 'error');
    expect(await save()).toBe('error');
    expect(api.saveDashboard).not.toHaveBeenCalled();
    expect(err).toHaveBeenCalledWith(PAGE_OUT_OF_DATE);
  });
  it('save(): a marked document saves', async () => {
    load(READ_FORMAT);
    edit();
    vi.mocked(api.saveDashboard).mockResolvedValue({ revision: 8, layout: { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...dash(), revision: 8 }] } } as never);
    expect(await save()).toBe('saved');
    expect(api.saveDashboard).toHaveBeenCalledTimes(1);
  });
  it('the marker is taken from each write response: a response without it blocks the next save', async () => {
    load(READ_FORMAT);
    applySavedLayout({ layout: { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash()] } } as never);
    expect(get(config)?.format).toBe(READ_FORMAT);
    applySavedLayout({ layout: { format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash()] } } as never);
    expect(get(config)?.format).toBe(0);
    edit();
    expect(await save()).toBe('error');
    expect(api.saveDashboard).not.toHaveBeenCalled();
  });
  it('rename: refused with a visible error; nothing is sent', async () => {
    load();
    const err = vi.spyOn(toast, 'error');
    await expect(saveDashboardDetails('d', { name: 'New', path: '/new' })).rejects.toThrow(PAGE_OUT_OF_DATE);
    expect(api.saveDashboard).not.toHaveBeenCalled();
    expect(err).toHaveBeenCalledWith(PAGE_OUT_OF_DATE);
  });
  it('a move/copy to another dashboard: refused with a visible error; nothing is sent', async () => {
    load();
    const err = vi.spyOn(toast, 'error');
    expect(await transferAndRebase({} as never, 'Moved', 'Not moved')).toBe(false);
    expect(api.transferNodes).not.toHaveBeenCalled();
    expect(err).toHaveBeenCalledWith(PAGE_OUT_OF_DATE);
  });
});

// The server refuses a write in another form than it reads, or none (a page loaded before the update).
// The user sees the reason, and nothing is lost: the draft stays exactly as it was, still dirty.
describe('the server refuses a write (409 page_out_of_date)', () => {
  const REFUSED = 'HOPS was upgraded since this page was loaded, so this change was not saved; reload the page, then make the change again.';
  it('save(): the reload message is shown and the draft is kept', async () => {
    load(READ_FORMAT);
    edit();
    const draft = get(session)?.draft;
    vi.mocked(api.saveDashboard).mockRejectedValue(new Error(REFUSED));
    const err = vi.spyOn(toast, 'error');
    expect(await save()).toBe('error');
    expect(err).toHaveBeenCalledWith(expect.stringContaining(REFUSED));
    expect(get(session)?.draft).toBe(draft);
    expect(get(dirty)).toBe(true);
  });
  it('rename: the reload message is shown and the held document is unchanged', async () => {
    load(READ_FORMAT);
    const before = structuredClone(get(config));
    vi.mocked(api.saveDashboard).mockRejectedValue(new Error(REFUSED));
    const err = vi.spyOn(toast, 'error');
    await expect(saveDashboardDetails('d', { name: 'New', path: '/new' })).rejects.toThrow(REFUSED);
    expect(err).toHaveBeenCalledWith(expect.stringContaining(REFUSED));
    expect(get(config)).toEqual(before);
  });
  it('a move/copy to another dashboard: the reload message is shown', async () => {
    load(READ_FORMAT);
    vi.mocked(api.transferNodes).mockRejectedValue(new Error(REFUSED));
    const err = vi.spyOn(toast, 'error');
    expect(await transferAndRebase({ mode: 'move' } as never, 'Moved', 'Not moved')).toBe(false);
    expect(err).toHaveBeenCalledWith(expect.stringContaining(REFUSED));
  });
});
