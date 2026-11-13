import { describe, it, expect, beforeEach, vi } from 'vitest';
import { get } from 'svelte/store';
import type { Config } from '$lib/types';
import type { LayoutDashboard } from '$lib/types/layout';

vi.mock('$lib/utils/api', async () => {
  const actual = await vi.importActual<typeof import('$lib/utils/api')>('$lib/utils/api');
  return {
    ConflictError: actual.ConflictError,
    MigrationFailedError: actual.MigrationFailedError,
    getConfig: vi.fn(),
    saveDashboardV3: vi.fn(),
    saveDashboardSettings: vi.fn(),
    deleteDashboard: vi.fn(),
    createDashboard: vi.fn(),
    reorderDashboards: vi.fn(),
    dismissNotice: vi.fn(),
    updateSetting: vi.fn(),
    getDashboardSettings: vi.fn()
  };
});

import * as api from '$lib/utils/api';
import {
  config,
  dashboards,
  loadConfig,
  saveConflict,
  migrationFailure,
  showMigrationFailedPage,
  saveDashboardSettingsChanges,
  layoutDoc,
  layoutStale,
  configLoading,
  configError,
  resolveDashboardRoute,
  deleteDashboard,
  createDashboard,
  saveDashboardDetails,
  reorderDashboards,
  applySavedLayout,
  findLayoutDashboard,
  dashboardHref,
  noticesStale,
  dismissServerNotice,
  saveGlobalSetting,
  animatedFolderBackgroundsFor,
  movedDashboardHref
} from './config';
import { LAYOUT_VERSION } from '$lib/layout/geometry';
import * as statusCheckBase from './statusCheckBase';
import { toast } from './toast';

function dash(id: string, revision: number, extra: Partial<LayoutDashboard> = {}): LayoutDashboard {
  return { id, name: id, path: `/${id}`, revision, tabs: [], ...extra };
}

function makeConfig(...ds: LayoutDashboard[]): Config {
  return { schemaVersion: 3, layoutVersion: 3, dashboards: ds.length ? ds : [dash('a', 3), dash('b', 7)] };
}

const doc = (...ds: LayoutDashboard[]) => ({ schemaVersion: 3 as const, layoutVersion: 3, dashboards: ds });

beforeEach(() => {
  vi.clearAllMocks();
  vi.restoreAllMocks();
  noticesStale.set(null);
  config.set(makeConfig());
  saveConflict.set(null);
  migrationFailure.set(null);
  layoutStale.set(false);
});

describe('the store is the v3 document', () => {
  it('layoutDoc is the config itself; findLayoutDashboard looks in it', () => {
    expect(get(layoutDoc)).toEqual(makeConfig());
    expect(findLayoutDashboard('a', get(layoutDoc))?.revision).toBe(3);
    expect(findLayoutDashboard('nope', get(layoutDoc))).toBeUndefined();
    expect(findLayoutDashboard('a', null)).toBeUndefined();
    config.set(null);
    expect(get(layoutDoc)).toBeNull();
  });

  it('dashboards lists every dashboard in `order`, document order for ties and missing orders', () => {
    config.set(makeConfig(dash('x', 1, { order: 2 }), dash('y', 1), dash('z', 1, { order: 0 }), dash('w', 1, { order: 2 })));
    expect(get(dashboards).map((d) => d.id)).toEqual(['z', 'x', 'w', 'y']);
  });

  it('migration notices from GET are kept when a write response refreshes the document', () => {
    config.set({ ...makeConfig(), migrationNotices: ['renamed'] });
    applySavedLayout({ layout: doc(dash('a', 4)) });
    expect(get(config)).toEqual({ schemaVersion: 3, layoutVersion: 3, dashboards: [dash('a', 4)], migrationNotices: ['renamed'] });
  });
});

describe('server notices across writes', () => {
  it('a write keeps the notices and re-reads them, since a write can change what they list', async () => {
    config.set({ ...makeConfig(), notices: [{ id: 'n', text: 'old' }] });
    vi.mocked(api.getConfig).mockResolvedValue({ ...makeConfig(dash('a', 4)), notices: [{ id: 'n', text: 'new' }] });
    applySavedLayout({ layout: doc(dash('a', 4)) });
    expect(get(config)?.notices).toEqual([{ id: 'n', text: 'old' }]);
    await new Promise((r) => setTimeout(r, 0));
    expect(get(config)?.notices).toEqual([{ id: 'n', text: 'new' }]);
    expect(get(config)?.dashboards).toEqual([dash('a', 4)]);
  });

  it('notices that went away are removed', async () => {
    config.set({ ...makeConfig(), notices: [{ id: 'n', text: 'old' }] });
    vi.mocked(api.getConfig).mockResolvedValue(makeConfig(dash('a', 4)));
    applySavedLayout({ layout: doc(dash('a', 4)) });
    await new Promise((r) => setTimeout(r, 0));
    expect(get(config)).not.toHaveProperty('notices');
  });

  it('no notices held: a write still re-reads them, so a notice the write created appears', async () => {
    vi.mocked(api.getConfig).mockResolvedValue({ ...makeConfig(dash('a', 4)), notices: [{ id: 'n', text: 'new' }] });
    applySavedLayout({ layout: doc(dash('a', 4)) });
    await new Promise((r) => setTimeout(r, 0));
    expect(api.getConfig).toHaveBeenCalledTimes(1);
    expect(get(config)?.notices).toEqual([{ id: 'n', text: 'new' }]);
  });

  it('a failed re-read is visible: a toast, and the held notices are marked out of date', async () => {
    const err = vi.spyOn(toast, 'error');
    config.set({ ...makeConfig(), notices: [{ id: 'n', text: 'old' }] });
    vi.mocked(api.getConfig).mockRejectedValue(new Error('HOPS hit an error'));
    applySavedLayout({ layout: doc(dash('a', 4)) });
    await new Promise((r) => setTimeout(r, 0));
    expect(err).toHaveBeenCalledWith(expect.stringMatching(/couldn't refresh the notices/i));
    expect(get(noticesStale)).toMatch(/HOPS hit an error/);
    expect(get(config)?.notices).toEqual([{ id: 'n', text: 'old' }]);
    // A later successful read clears the mark.
    vi.mocked(api.getConfig).mockResolvedValue(makeConfig(dash('a', 4)));
    applySavedLayout({ layout: doc(dash('a', 4)) });
    await new Promise((r) => setTimeout(r, 0));
    expect(get(noticesStale)).toBeNull();
  });

  it('a re-read begun before a Dismiss does not bring the dismissed notice back', async () => {
    config.set({ ...makeConfig(), notices: [{ id: 'n', text: 'old' }] });
    let answer!: (c: Config) => void;
    vi.mocked(api.getConfig).mockReturnValue(new Promise<Config>((r) => (answer = r)));
    vi.mocked(api.dismissNotice).mockResolvedValue(undefined);
    applySavedLayout({ layout: doc(dash('a', 4)) });
    await dismissServerNotice('n');
    expect(get(config)?.notices ?? []).toEqual([]);
    answer({ ...makeConfig(dash('a', 4)), notices: [{ id: 'n', text: 'old' }] });
    await new Promise((r) => setTimeout(r, 0));
    expect(get(config)?.notices ?? []).toEqual([]);
  });

  it('overlapping re-reads: an older response resolving last never overwrites the newer one', async () => {
    config.set({ ...makeConfig(), notices: [{ id: 'n0', text: 'held' }] });
    const answers: ((c: Config) => void)[] = [];
    vi.mocked(api.getConfig).mockImplementation(() => new Promise<Config>((r) => answers.push(r)));
    applySavedLayout({ layout: doc(dash('a', 4)) });
    applySavedLayout({ layout: doc(dash('a', 5)) });
    expect(answers.length).toBe(2);
    answers[1]({ ...makeConfig(dash('a', 5)), notices: [{ id: 'new', text: 'newer' }] });
    await new Promise((r) => setTimeout(r, 0));
    expect(get(config)?.notices).toEqual([{ id: 'new', text: 'newer' }]);
    answers[0]({ ...makeConfig(dash('a', 4)), notices: [{ id: 'old', text: 'older' }] });
    await new Promise((r) => setTimeout(r, 0));
    expect(get(config)?.notices).toEqual([{ id: 'new', text: 'newer' }]);
  });

  it('overlapping re-reads: an older failure after a newer success does not mark the notices stale', async () => {
    config.set({ ...makeConfig(), notices: [{ id: 'n0', text: 'held' }] });
    const settle: { ok: (c: Config) => void; fail: (e: Error) => void }[] = [];
    vi.mocked(api.getConfig).mockImplementation(() => new Promise<Config>((ok, fail) => settle.push({ ok, fail })));
    applySavedLayout({ layout: doc(dash('a', 4)) });
    applySavedLayout({ layout: doc(dash('a', 5)) });
    settle[1].ok({ ...makeConfig(dash('a', 5)), notices: [{ id: 'new', text: 'newer' }] });
    await new Promise((r) => setTimeout(r, 0));
    settle[0].fail(new Error('late failure'));
    await new Promise((r) => setTimeout(r, 0));
    expect(get(noticesStale)).toBeNull();
    expect(get(config)?.notices).toEqual([{ id: 'new', text: 'newer' }]);
  });

  it('a failed Dismiss keeps the notice and rethrows (the banner toasts)', async () => {
    config.set({ ...makeConfig(), notices: [{ id: 'n', text: 'old' }] });
    vi.mocked(api.dismissNotice).mockRejectedValue(new Error('nope'));
    await expect(dismissServerNotice('n')).rejects.toThrow('nope');
    expect(get(config)?.notices).toEqual([{ id: 'n', text: 'old' }]);
  });
});

describe('global Settings save', () => {
  it('saves, then re-reads every cached dashboard status-check base and the notices', async () => {
    vi.mocked(api.updateSetting).mockResolvedValue(undefined);
    vi.mocked(api.getConfig).mockResolvedValue({ ...makeConfig(), notices: [{ id: 'g', text: 'fresh' }] });
    const refresh = vi.spyOn(statusCheckBase, 'refreshAllStatusBases');
    await saveGlobalSetting('status_checks.enabled', 'true');
    expect(api.updateSetting).toHaveBeenCalledWith('status_checks.enabled', 'true');
    expect(refresh).toHaveBeenCalled();
    expect(get(config)?.notices).toEqual([{ id: 'g', text: 'fresh' }]);
  });

  it('re-reads each dashboard\'s computed display block, so animated folder backgrounds follow the new global value', async () => {
    config.set(makeConfig(dash('a', 3, { display: { animatedFolderBackgrounds: true } }), dash('b', 7)));
    const a = animatedFolderBackgroundsFor('a');
    const b = animatedFolderBackgroundsFor('b');
    expect(get(a)).toBe(true);
    expect(get(b)).toBe(false);
    vi.mocked(api.updateSetting).mockResolvedValue(undefined);
    // The GET's document is otherwise different (a newer name): only `display` is taken from it.
    vi.mocked(api.getConfig).mockResolvedValue(makeConfig(
      dash('a', 3, { name: 'from GET', display: { animatedFolderBackgrounds: false } }),
      dash('b', 7, { display: { animatedFolderBackgrounds: true } })
    ));
    await saveGlobalSetting('folders.animated_backgrounds', 'false');
    expect(get(a)).toBe(false);
    expect(get(b)).toBe(true);
    expect(findLayoutDashboard('a', get(layoutDoc))?.name).toBe('a');
  });

  it('a failed save rethrows and refreshes nothing', async () => {
    vi.mocked(api.updateSetting).mockRejectedValue(new Error('bad value'));
    const refresh = vi.spyOn(statusCheckBase, 'refreshAllStatusBases');
    await expect(saveGlobalSetting('k', 'v')).rejects.toThrow('bad value');
    expect(refresh).not.toHaveBeenCalled();
  });
});

describe('loadConfig', () => {
  it('sets migrationFailure on MigrationFailedError', async () => {
    vi.mocked(api.getConfig).mockRejectedValue(new api.MigrationFailedError('boom'));
    await loadConfig();
    expect(get(migrationFailure)).toBe('boom');
    expect(get(config)).toBeNull();
  });

  it('clears migrationFailure on a later successful load', async () => {
    migrationFailure.set('boom');
    vi.mocked(api.getConfig).mockResolvedValue(makeConfig());
    await loadConfig();
    expect(get(migrationFailure)).toBeNull();
  });
});

describe('loadConfig while the layout is stale', () => {
  it('reloads in the background: never shows the global loading screen', async () => {
    configLoading.set(false);
    layoutStale.set(true);
    const seen: boolean[] = [];
    const unsub = configLoading.subscribe((v) => seen.push(v));
    vi.mocked(api.getConfig).mockResolvedValue(makeConfig(dash('a', 9)));
    await loadConfig();
    unsub();
    expect(seen.every((v) => v === false)).toBe(true);
    expect(get(layoutStale)).toBe(false);
    expect(findLayoutDashboard('a', get(layoutDoc))?.revision).toBe(9);
  });

  it('a first (non-stale) load still shows the loading screen', async () => {
    config.set(null);
    const seen: boolean[] = [];
    const unsub = configLoading.subscribe((v) => seen.push(v));
    vi.mocked(api.getConfig).mockResolvedValue(makeConfig());
    await loadConfig();
    unsub();
    expect(seen).toContain(true);
  });

  it('a failed stale reload is still surfaced', async () => {
    layoutStale.set(true);
    vi.mocked(api.getConfig).mockRejectedValue(new Error('offline'));
    await loadConfig();
    expect(get(configError)).toBe('offline');
    expect(get(layoutStale)).toBe(true);
  });
});

describe('showMigrationFailedPage', () => {
  it('is true on a dashboard route when migration failed', () => {
    expect(showMigrationFailedPage('/home', 'bad')).toBe(true);
  });
  it('is false on / (the home page shows its own notice)', () => {
    expect(showMigrationFailedPage('/', 'bad')).toBe(false);
  });
  it('is false on /settings (the admin home: sign-in and Backups, the remedy)', () => {
    expect(showMigrationFailedPage('/settings', 'bad')).toBe(false);
  });
  it('is false on every settings page: each shows the notice on top, with Backups reachable', () => {
    for (const p of ['/settings/dashboards', '/settings/global', '/settings/backups', '/settings/password', '/settings/reset']) {
      expect(showMigrationFailedPage(p, 'bad')).toBe(false);
    }
    expect(showMigrationFailedPage('/settingsx', 'bad')).toBe(true);
  });
  it('is true on the other admin pages', () => {
    expect(showMigrationFailedPage('/admin/discovery', 'bad')).toBe(true);
  });
  it('is false when there is no failure', () => {
    expect(showMigrationFailedPage('/home', null)).toBe(false);
  });
});

describe('write responses refresh the document', () => {
  it('a session save (applySavedLayout) takes the response document and does NOT reload the whole config', async () => {
    // The follow-up GET only refreshes the notices; its document is never taken.
    vi.mocked(api.getConfig).mockResolvedValue(makeConfig(dash('a', 9, { name: 'from GET' })));
    applySavedLayout({ layout: doc(dash('a', 4, { name: 'fresh' })) });
    expect(findLayoutDashboard('a', get(layoutDoc))?.name).toBe('fresh');
    expect(get(layoutStale)).toBe(false);
    await new Promise((r) => setTimeout(r, 0));
    expect(get(layoutDoc)?.dashboards).toEqual([dash('a', 4, { name: 'fresh' })]);
  });

  it('a response without a document marks it stale and reloads', async () => {
    let release!: () => void;
    vi.mocked(api.getConfig).mockImplementation(
      () => new Promise((res) => { release = () => res(makeConfig(dash('a', 5, { name: 'reloaded' }))); })
    );
    vi.mocked(api.deleteDashboard).mockResolvedValue({});
    await deleteDashboard('b');
    expect(get(layoutStale)).toBe(true);
    expect(api.getConfig).toHaveBeenCalled();
    release();
    await vi.waitFor(() => expect(get(layoutStale)).toBe(false));
    expect(findLayoutDashboard('a', get(layoutDoc))?.name).toBe('reloaded');
  });

  it('stays stale (visibly) when the reload fails', async () => {
    vi.mocked(api.getConfig).mockRejectedValue(new Error('down'));
    vi.mocked(api.reorderDashboards).mockResolvedValue({});
    await reorderDashboards(['b', 'a']);
    await vi.waitFor(() => expect(api.getConfig).toHaveBeenCalled());
    await new Promise((r) => setTimeout(r, 10));
    expect(get(layoutStale)).toBe(true);
  });
});

describe('createDashboard (POST /api/dashboards)', () => {
  it('sends name and path and takes the fresh document', async () => {
    vi.mocked(api.createDashboard).mockResolvedValue({ id: 'new1', revision: 1, layout: doc(dash('a', 3), dash('new1', 1)) });
    const id = await createDashboard('Media', '/media');
    expect(api.createDashboard).toHaveBeenCalledWith('Media', '/media');
    expect(id).toBe('new1');
    expect(get(config)!.dashboards.map((d) => d.id)).toEqual(['a', 'new1']);
  });

  it('a 409 path_taken is shown and the store is untouched', async () => {
    const err = vi.spyOn(toast, 'error');
    vi.mocked(api.createDashboard).mockRejectedValue(new Error('Path /a is already used by the dashboard a'));
    const before = get(config);
    await expect(createDashboard('A', '/a')).rejects.toThrow();
    expect(err).toHaveBeenCalledWith('Not created: Path /a is already used by the dashboard a');
    expect(get(config)).toBe(before);
    err.mockRestore();
  });
});

describe('saveDashboardDetails (PUT schema 3 at the stored revision, no session)', () => {
  it('sends the stored dashboard with the new name/path at the revision the store holds', async () => {
    const full = dash('a', 3, { tabs: [{ id: 't', name: 'T', root: { columns: 24, children: [] } }], header: { leftText: 'x' } });
    config.set(makeConfig(full, dash('b', 7)));
    vi.mocked(api.saveDashboardV3).mockResolvedValue({ revision: 4, layout: doc({ ...full, name: 'Renamed', path: '/r', revision: 4 }, dash('b', 7)) });
    await saveDashboardDetails('a', { name: 'Renamed', path: '/r' });
    expect(api.saveDashboardV3).toHaveBeenCalledWith('a', { ...full, name: 'Renamed', path: '/r' }, 3);
    expect(findLayoutDashboard('a', get(layoutDoc))?.revision).toBe(4);
    expect(findLayoutDashboard('a', get(layoutDoc))?.name).toBe('Renamed');
  });

  it('a 409 raises the conflict banner, toasts, leaves the store untouched and rethrows', async () => {
    const err = vi.spyOn(toast, 'error');
    vi.mocked(api.saveDashboardV3).mockRejectedValue(new api.ConflictError('a', 5));
    const before = get(config);
    await expect(saveDashboardDetails('a', { name: 'X', path: '/a' })).rejects.toBeInstanceOf(api.ConflictError);
    expect(get(saveConflict)).toEqual({ dashboardId: 'a' });
    expect(err).toHaveBeenCalledWith('Not saved — changed somewhere else');
    expect(get(config)).toBe(before);
    err.mockRestore();
  });

  it('successive writes chain revisions (the queue reads the store after each result)', async () => {
    vi.mocked(api.saveDashboardV3)
      .mockResolvedValueOnce({ revision: 4, layout: doc(dash('a', 4, { name: 'one' }), dash('b', 7)) })
      .mockResolvedValueOnce({ revision: 5, layout: doc(dash('a', 5, { name: 'two' }), dash('b', 7)) });
    await Promise.all([saveDashboardDetails('a', { name: 'one', path: '/a' }), saveDashboardDetails('a', { name: 'two', path: '/a' })]);
    expect(vi.mocked(api.saveDashboardV3).mock.calls.map((c) => c[2])).toEqual([3, 4]);
  });
});

describe('reorderDashboards (PUT /api/dashboards/order)', () => {
  it('sends every id in the new order and takes the fresh document', async () => {
    vi.mocked(api.reorderDashboards).mockResolvedValue({ layout: doc(dash('a', 3, { order: 1 }), dash('b', 7, { order: 0 })) });
    await reorderDashboards(['b', 'a']);
    expect(api.reorderDashboards).toHaveBeenCalledWith(['b', 'a']);
    expect(get(dashboards).map((d) => d.id)).toEqual(['b', 'a']);
  });

  it('a failure is shown and rethrown', async () => {
    const err = vi.spyOn(toast, 'error');
    vi.mocked(api.reorderDashboards).mockRejectedValue(new Error('Unknown dashboard in order: z'));
    await expect(reorderDashboards(['z'])).rejects.toThrow();
    expect(err).toHaveBeenCalledWith('Order not saved: Unknown dashboard in order: z');
    err.mockRestore();
  });
});

describe('deleteDashboard', () => {
  it('deletes with the held revision and applies the response document', async () => {
    vi.mocked(api.deleteDashboard).mockResolvedValue({ layout: doc(dash('b', 7)) });
    await deleteDashboard('a');
    expect(api.deleteDashboard).toHaveBeenCalledWith('a', 3);
    expect(get(config)!.dashboards.map((d) => d.id)).toEqual(['b']);
  });

  it('a 409 raises the conflict banner, leaves the store untouched and rethrows', async () => {
    const before = get(config);
    vi.mocked(api.deleteDashboard).mockRejectedValue(new api.ConflictError('a', 6));
    await expect(deleteDashboard('a')).rejects.toBeInstanceOf(api.ConflictError);
    expect(get(saveConflict)).toEqual({ dashboardId: 'a' });
    expect(get(config)).toBe(before);
  });

  it('refuses (visibly) when the dashboard is unknown', async () => {
    const err = vi.spyOn(toast, 'error');
    await expect(deleteDashboard('ghost')).rejects.toThrow(/not found/i);
    expect(api.deleteDashboard).not.toHaveBeenCalled();
    expect(err).toHaveBeenCalled();
    err.mockRestore();
  });

  it('surfaces the server warning when the pre-update backup failed, until closed', async () => {
    const warn = vi.spyOn(toast, 'warning');
    vi.mocked(api.deleteDashboard).mockResolvedValue({ warning: 'Pre-update backup failed: disk full. Config saved anyway.', layout: doc(dash('b', 7)) });
    await deleteDashboard('a');
    // Duration 0: the toast stays until the user closes it (never a 4-second flash).
    expect(warn).toHaveBeenCalledWith('Pre-update backup failed: disk full. Config saved anyway.', 0);
    warn.mockRestore();
  });
});

// A tiny in-memory server holding one revision per dashboard, enforcing the
// same optimistic-concurrency rule as the backend (409 unless the sent
// revision equals the stored one).
function fakeServer(revisions: Record<string, number>) {
  const check = (id: string, rev: number) => {
    if (rev !== revisions[id]) throw new api.ConflictError(id, revisions[id]);
    revisions[id] += 1;
    const cur = get(config)!;
    return {
      revision: revisions[id],
      layout: doc(...cur.dashboards.map((d) => (d.id === id ? { ...d, revision: revisions[id] } : d)))
    };
  };
  vi.mocked(api.saveDashboardV3).mockImplementation(async (id, _d, rev) => check(id, rev));
  vi.mocked(api.saveDashboardSettings).mockImplementation(async (id, _o, rev) => check(id, rev));
  return revisions;
}

describe('saveDashboardSettingsChanges', () => {
  it('sends the store revision and applies the result on success', async () => {
    fakeServer({ a: 3, b: 7 });
    await saveDashboardSettingsChanges('a', { editIdleTimeoutMinutes: 30 });
    expect(vi.mocked(api.saveDashboardSettings).mock.calls[0]).toEqual(['a', { editIdleTimeoutMinutes: 30 }, 3]);
    expect(findLayoutDashboard('a', get(layoutDoc))?.revision).toBe(4);
  });

  it('a stale store cannot be fast-forwarded: settings save and the next rename both conflict', async () => {
    // Store holds a at 3; another browser already saved a (server at 4).
    fakeServer({ a: 4, b: 7 });
    const before = JSON.stringify(get(config));
    await expect(saveDashboardSettingsChanges('a', { editIdleTimeoutMinutes: 30 })).rejects.toBeInstanceOf(api.ConflictError);
    expect(vi.mocked(api.saveDashboardSettings).mock.calls[0][2]).toBe(3);
    expect(get(saveConflict)).toEqual({ dashboardId: 'a' });
    expect(JSON.stringify(get(config))).toBe(before);
    await expect(saveDashboardDetails('a', { name: 'stale', path: '/a' })).rejects.toBeInstanceOf(api.ConflictError);
    expect(vi.mocked(api.saveDashboardV3).mock.calls[0][2]).toBe(3);
    expect(JSON.stringify(get(config))).toBe(before);
  });

  it('routes a migration failure to migrationFailure and leaves the store alone', async () => {
    vi.mocked(api.saveDashboardSettings).mockRejectedValue(new api.MigrationFailedError('boom'));
    const before = JSON.stringify(get(config));
    await expect(saveDashboardSettingsChanges('a', { statusChecksEnabled: false })).rejects.toThrow('boom');
    expect(get(migrationFailure)).toBe('boom');
    expect(JSON.stringify(get(config))).toBe(before);
  });

  it('works on a free-layout (Showcase) dashboard like any other', async () => {
    const show = dash('s', 8, { tabs: [{ id: 'ft', name: 'Free', root: { columns: 24, children: [] } }] });
    config.set(makeConfig(show));
    const fresh = doc({ ...show, revision: 9 });
    vi.mocked(api.saveDashboardSettings).mockResolvedValue({ revision: 9, layout: fresh });
    await saveDashboardSettingsChanges('s', { statusChecksEnabled: false });
    expect(vi.mocked(api.saveDashboardSettings).mock.calls[0][2]).toBe(8);
    expect(get(layoutDoc)).toEqual(fresh);
  });
});

describe('resolveDashboardRoute (path first, then id)', () => {
  const cfgWith = (): Config =>
    makeConfig(dash('a', 3, { path: '/alpha' }), dash('zed', 1, { path: '/a' }), dash('home', 2, { path: '/other' }));

  it('a path match beats an id match', () => {
    expect(resolveDashboardRoute('a', cfgWith())?.id).toBe('zed');
  });

  it('falls back to id when no path matches; accepts a leading slash', () => {
    expect(resolveDashboardRoute('home', cfgWith())?.id).toBe('home');
    expect(resolveDashboardRoute('/a', makeConfig(dash('a', 3, { path: '/alpha' })))?.id).toBe('a');
  });

  it('resolves every dashboard (a free-layout Showcase included) to its v3 dashboard', () => {
    const show = dash('s', 4, { path: '/showcase', tabs: [{ id: 'ft', name: 'Free', root: { columns: 24, children: [] } }] });
    expect(resolveDashboardRoute('showcase', makeConfig(show))).toBe(show);
  });

  it('returns undefined when nothing matches', () => {
    expect(resolveDashboardRoute('nope', cfgWith())).toBeUndefined();
  });
});

describe('dashboardHref', () => {
  const tricky = [
    '\\evil.test', '/a\\b', '\t/evil.test', '\n//evil.test', '//x', '/a%2Fb', '/café', '/my dash',
    'javascript:alert(1)', 'home', '/home'
  ];
  for (const p of tricky) {
    it(`keeps ${JSON.stringify(p)} same-origin and resolving to its dashboard`, () => {
      const h = dashboardHref(p);
      const u = new URL(h, 'https://hops.local/a/b');
      expect(u.origin).toBe('https://hops.local');
      expect(h.startsWith('/')).toBe(true);
      expect(h.startsWith('//')).toBe(false);
      expect(/[\s\\]/.test(h)).toBe(false);
      // The route sees the decoded segment; it must find the same dashboard.
      const cfg = makeConfig(dash('target', 1, { path: p }));
      expect(resolveDashboardRoute(decodeURIComponent(u.pathname.slice(1)), cfg)?.id).toBe('target');
    });
  }

  it('front and back normPath agree: every leading slash is stripped', () => {
    expect(resolveDashboardRoute('x', makeConfig(dash('x', 1, { path: '//x' })))?.id).toBe('x');
    expect(dashboardHref('///x')).toBe('/x');
  });
});

describe('movedDashboardHref (a dashboard whose address changed while open)', () => {
  const one = (path: string) => ({ schemaVersion: 3, layoutVersion: 3, dashboards: [{ id: 'm1', name: 'M', path, revision: 1, tabs: [] }] }) as unknown as Config;
  it('the old address still reaches the dashboard and says where it went; its own address and id say nothing', () => {
    config.set(null);
    config.set(one('/old'));
    config.set(one('/new place'));
    const now = get(config)!;
    const d = resolveDashboardRoute('old', now)!;
    expect(d.id).toBe('m1');
    expect(movedDashboardHref('old', d)).toBe('/new%20place');
    expect(movedDashboardHref('new place', d)).toBeNull();
    expect(movedDashboardHref('m1', d)).toBeNull();
    expect(resolveDashboardRoute('never', now)).toBeUndefined();
    config.set(null); // forgotten with the store
    config.set(one('/new place'));
    expect(resolveDashboardRoute('old', get(config)!)).toBeUndefined();
  });
});

describe('saveDashboardDetails applies the dialog as the draft does (withLook)', () => {
  it('nothing changed: nothing is sent; header and background replace the stored ones', async () => {
    const d = { id: 'w', name: 'W', path: '/w', revision: 3, header: { centerTitle: 'A' }, background: { type: 'color', value: '#111111' }, tabs: [] };
    config.set({ schemaVersion: 3, layoutVersion: LAYOUT_VERSION, dashboards: [d] } as unknown as Config);
    vi.mocked(api.saveDashboardV3).mockClear();
    expect(await saveDashboardDetails('w', { name: 'W', path: '/w', header: { centerTitle: 'A' }, background: { value: '#111111', type: 'color' } })).toBe(false);
    expect(api.saveDashboardV3).not.toHaveBeenCalled();
    vi.mocked(api.saveDashboardV3).mockResolvedValue({ revision: 4 } as never);
    expect(await saveDashboardDetails('w', { name: 'W', path: '/w', header: undefined, background: { type: 'color', value: '#222222' }, newItemSize: 'large' })).toBe(true);
    expect(api.saveDashboardV3).toHaveBeenCalledWith(
      'w', { ...d, header: undefined, background: { type: 'color', value: '#222222' }, newItemSize: 'large' }, 3
    );
  });
});
