import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { READ_FORMAT } from '#lib/generated/wire.ts';
import { get } from 'svelte/store';
import type { Config } from '#lib/types/index.ts';
import type { TreeDashboard } from '#lib/types/layout.ts';

// AU7: a setting changed in another tab (Date and time style, say) shows in this one when it comes
// back, without a reload: once per real return (visible again, or focused after being away a few
// seconds; never focus moving into an iframe tile), at most once per 30 s, never on a timer; a failed
// re-read keeps the old values and says so once, with a lasting line until a read succeeds.

vi.mock('#lib/utils/api.ts', async () => {
  const actual = await vi.importActual<typeof import('#lib/utils/api.ts')>('#lib/utils/api.ts');
  return {
    ConflictError: actual.ConflictError,
    EditLeaseError: actual.EditLeaseError,
    MigrationFailedError: actual.MigrationFailedError,
    getConfig: vi.fn(),
    getConfigFor: vi.fn()
  };
});

import * as api from '#lib/utils/api.ts';
import { config, loadConfig, refreshServerNotices, migrationFailure, migrationFailureKind, noticesStale, settingsStale, settingsReturn, signedOutButtonsHidden, configLoading, refreshSettingsOnReturn, RETURN_AWAY_MS, RETURN_GAP_MS } from './config';
import { isOffline } from './network';
import { noteKept } from '#lib/utils/swCache.ts';
import { dateStyle } from '#lib/utils/dateTime.ts';
import { toast } from './toast';

function dash(id: string, extra: Partial<TreeDashboard> = {}): TreeDashboard {
  return { adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [], id, name: id, path: `/${id}`, position: 0, revision: 1, tabs: [], ...extra };
}
const doc = (over: Partial<Config> = {}): Config => ({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash('a')], ...over });

/** A tab: its document (visibilityState) and window (focus, blur). */
let clock = 1_000_000;
const now = () => clock;
const later = (ms: number) => (clock += ms);

function fakeTab() {
  const d = new EventTarget() as EventTarget & { visibilityState: DocumentVisibilityState; activeElement: Element | null };
  d.visibilityState = 'visible';
  d.activeElement = null;
  const w = new EventTarget();
  return {
    doc: d as unknown as Document,
    win: w as unknown as Window,
    install: () => (stop = refreshSettingsOnReturn(w as unknown as Window, d as unknown as Document, now)),
    focusFrame: () => (d.activeElement = document.createElement('iframe')),
    focusPage: () => (d.activeElement = null),
    hide() {
      later(RETURN_GAP_MS + 1);
      d.visibilityState = 'hidden';
      d.dispatchEvent(new Event('visibilitychange'));
      w.dispatchEvent(new Event('blur'));
    },
    show() {
      d.visibilityState = 'visible';
      d.dispatchEvent(new Event('visibilitychange'));
      w.dispatchEvent(new Event('focus'));
    },
    blur: () => w.dispatchEvent(new Event('blur')),
    focus: () => w.dispatchEvent(new Event('focus'))
  };
}

const settle = () => new Promise((r) => setTimeout(r, 0));
let stop: () => void = () => {};

beforeEach(() => {
  vi.clearAllMocks();
  vi.restoreAllMocks();
  noticesStale.set(null);
  settingsStale.set(null);
  isOffline.set(false);
  configLoading.set(false);
  config.set(doc({ dateStyle: 'named' }));
});
afterEach(() => stop());

describe('settings changed in another tab', () => {
  it('coming back re-reads them once (visibilitychange and focus together) and updates the stores', async () => {
    const tab = fakeTab();
    tab.install();
    const bumps = get(settingsReturn);
    expect(get(dateStyle)).toBe('named');
    vi.mocked(api.getConfig).mockResolvedValue(doc({ dateStyle: 'iso', signedOutButtons: false }));
    tab.hide();
    expect(api.getConfig).not.toHaveBeenCalled();
    tab.show(); // both events fire on the way back: one read
    await settle();
    expect(api.getConfig).toHaveBeenCalledTimes(1);
    expect(get(settingsReturn)).toBe(bumps + 1);
    expect(get(dateStyle)).toBe('iso');
    expect(get(config)?.signedOutButtons).toBe(false);
    // Focus again without having left: nothing (never a timer, never a repeat).
    tab.focus();
    await settle();
    expect(api.getConfig).toHaveBeenCalledTimes(1);
    // Another real return, after the gap: another read.
    tab.hide();
    tab.show();
    await settle();
    expect(api.getConfig).toHaveBeenCalledTimes(2);
  });

  it('a window focus counts only after being away a few seconds, and at most once per 30 s', async () => {
    vi.mocked(api.getConfig).mockResolvedValue(doc({ dateStyle: 'iso' }));
    const tab = fakeTab();
    tab.install();
    // The address bar or devtools for a moment: not a return.
    tab.blur();
    later(RETURN_AWAY_MS - 1);
    tab.focus();
    await settle();
    expect(api.getConfig).not.toHaveBeenCalled();
    // Another window for a while: a return.
    tab.blur();
    later(RETURN_AWAY_MS + 1);
    tab.focus();
    await settle();
    expect(api.getConfig).toHaveBeenCalledTimes(1);
    // Away again, but within 30 s of that read: no second read.
    tab.blur();
    later(RETURN_AWAY_MS + 1);
    tab.focus();
    await settle();
    expect(api.getConfig).toHaveBeenCalledTimes(1);
    later(RETURN_GAP_MS);
    tab.blur();
    later(RETURN_AWAY_MS + 1);
    tab.focus();
    await settle();
    expect(api.getConfig).toHaveBeenCalledTimes(2);
  });

  it('focus moving into an iframe tile and back is never a return', async () => {
    vi.mocked(api.getConfig).mockResolvedValue(doc());
    const tab = fakeTab();
    tab.install();
    later(RETURN_GAP_MS + 1);
    tab.focusFrame();
    tab.blur();
    later(60_000);
    tab.focusPage();
    tab.focus();
    await settle();
    // Also when the iframe takes focus just after the window's blur.
    tab.blur();
    tab.focusFrame();
    await settle();
    later(60_000);
    tab.focusPage();
    tab.focus();
    await settle();
    expect(api.getConfig).not.toHaveBeenCalled();
  });

  it('a failed re-read keeps the old values, says so once, and keeps a lasting line until a read succeeds', async () => {
    const err = vi.spyOn(toast, 'error');
    config.set(doc({ dateStyle: 'named', signedOutButtons: false }));
    const tab = fakeTab();
    tab.install();
    vi.mocked(api.getConfig).mockRejectedValue(new Error('HOPS is not answering'));
    tab.hide();
    tab.show();
    await settle();
    expect(get(dateStyle)).toBe('named');
    expect(get(config)?.dateStyle).toBe('named');
    expect(err).toHaveBeenCalledTimes(1);
    expect(err).toHaveBeenCalledWith(expect.stringMatching(/couldn't refresh the settings on this page: HOPS is not answering/i));
    expect(get(settingsStale)).toMatch(/HOPS is not answering/);
    // The hidden signed-out buttons stay hidden: the server's last word stands (C4).
    expect(get(noticesStale)).toBeNull();
    expect(get(signedOutButtonsHidden)).toBe(true);
    // Failing again: no second toast; the lasting line stays.
    tab.hide();
    tab.show();
    await settle();
    expect(api.getConfig).toHaveBeenCalledTimes(2);
    expect(err).toHaveBeenCalledTimes(1);
    expect(get(settingsStale)).toMatch(/HOPS is not answering/);
    // A read that works clears it.
    vi.mocked(api.getConfig).mockResolvedValue(doc({ dateStyle: 'us', signedOutButtons: false }));
    tab.hide();
    tab.show();
    await settle();
    expect(get(settingsStale)).toBeNull();
    expect(get(dateStyle)).toBe('us');
  });

  it('a visitor is told the same, without the reason (R2, who is told why)', async () => {
    const err = vi.spyOn(toast, 'error');
    config.set(doc({ dateStyle: 'named', signedOutView: true }));
    const tab = fakeTab();
    tab.install();
    vi.mocked(api.getConfig).mockRejectedValue(new Error('HOPS is not answering'));
    vi.mocked(api.getConfigFor).mockRejectedValue(new Error('HOPS is not answering'));
    tab.hide();
    tab.show();
    await settle();
    expect(err).toHaveBeenCalledExactlyOnceWith("Couldn't refresh the settings on this page. They may be out of date; reload the page to update them.");
  });

  it('a return read answered only by the kept (cached) copy is a failed read: nothing taken, said once (N2)', async () => {
    const err = vi.spyOn(toast, 'error');
    const tab = fakeTab();
    tab.install();
    vi.mocked(api.getConfig).mockImplementation(async () => noteKept(doc({ dateStyle: 'iso', signedOutButtons: false })));
    tab.hide();
    tab.show();
    await settle();
    expect(get(dateStyle)).toBe('named');
    expect(get(config)?.signedOutButtons).toBe(true); // as held: nothing taken from the kept copy
    expect(get(settingsStale)).toMatch(/did not answer/);
    expect(err).toHaveBeenCalledTimes(1);
    tab.hide();
    tab.show();
    await settle();
    expect(err).toHaveBeenCalledTimes(1);
    expect(get(settingsStale)).not.toBeNull();
  });

  it('a whole config load that is fresh clears the lasting line; a kept one does not (N1)', async () => {
    settingsStale.set('earlier failure');
    vi.mocked(api.getConfig).mockImplementation(async () => noteKept(doc()));
    await loadConfig();
    expect(get(settingsStale)).toBe('earlier failure');
    vi.mocked(api.getConfig).mockResolvedValue(doc());
    await loadConfig();
    expect(get(settingsStale)).toBeNull();
  });

  it('no toast while the outage notice already says HOPS can’t be reached; the lasting line is still set', async () => {
    const err = vi.spyOn(toast, 'error');
    isOffline.set(true);
    const tab = fakeTab();
    tab.install();
    vi.mocked(api.getConfig).mockRejectedValue(new Error('offline'));
    tab.hide();
    tab.show();
    await settle();
    expect(err).not.toHaveBeenCalled();
    expect(get(settingsStale)).toMatch(/offline/);
  });

  it('a successful re-read shows nothing extra', async () => {
    const err = vi.spyOn(toast, 'error');
    const tab = fakeTab();
    tab.install();
    vi.mocked(api.getConfig).mockResolvedValue(doc({ dateStyle: 'us' }));
    tab.hide();
    tab.show();
    await settle();
    expect(get(dateStyle)).toBe('us');
    expect(err).not.toHaveBeenCalled();
    expect(get(noticesStale)).toBeNull();
  });

  it('a viewer page holding only an index reads the light index again, keeping held dashboards’ display', async () => {
    const shown = { animatedFolderBackgrounds: true, animations: 'on', stickyBars: true };
    config.set(doc({ dateStyle: 'named', dashboards: [dash('a', { display: shown } as Partial<TreeDashboard>), { id: 'b', name: 'b', path: '/b', partial: true } as unknown as TreeDashboard] }));
    vi.mocked(api.getConfigFor).mockResolvedValue({
      config: doc({ dateStyle: 'numeric', dashboards: [dash('a', { display: { ...shown, stickyBars: false } } as Partial<TreeDashboard>), { id: 'b', name: 'b', path: '/b', partial: true } as unknown as TreeDashboard] }),
      configRevision: 'r'
    } as never);
    const tab = fakeTab();
    tab.install();
    tab.hide();
    tab.show();
    await settle();
    expect(api.getConfig).not.toHaveBeenCalled();
    expect(api.getConfigFor).toHaveBeenCalledTimes(1);
    expect(get(dateStyle)).toBe('numeric');
    expect((get(config)?.dashboards[0] as { display?: { stickyBars: boolean } }).display?.stickyBars).toBe(false);
  });

  it('nothing held yet: no read (the first load brings them)', async () => {
    config.set(null);
    const tab = fakeTab();
    tab.install();
    tab.hide();
    tab.show();
    await settle();
    expect(api.getConfig).not.toHaveBeenCalled();
  });
});

// Task 93 (fix round 1): a viewer's page that is already open drops a dashboard HOPS no longer sends it
// (deleted, or now Admin only) on the next re-read: it reads the dashboards again, so the switcher loses it
// and the page on it says there's no dashboard at this address.
describe('a dashboard that has gone, on a viewer page', () => {
  it('a return re-read without a held dashboard reads the dashboards again; the store no longer holds it', async () => {
    const tab = fakeTab();
    tab.install();
    config.set(doc({ signedOutView: true, dashboards: [dash('a'), dash('lab')] }));
    const fresh = doc({ signedOutView: true, dashboards: [dash('a')] });
    vi.mocked(api.getConfig).mockResolvedValue(fresh);
    tab.hide();
    tab.show();
    await vi.waitFor(() => expect(get(config)!.dashboards.map((d) => d.id)).toEqual(['a']));
    expect(api.getConfig).toHaveBeenCalledTimes(2); // the re-read, then the load
  });

  it('the same dashboards: only the settings are merged (no second read)', async () => {
    const tab = fakeTab();
    tab.install();
    config.set(doc({ signedOutView: true, dashboards: [dash('a'), dash('b')] }));
    vi.mocked(api.getConfig).mockResolvedValue(doc({ signedOutView: true, dashboards: [dash('a'), dash('b')], dateStyle: 'iso' }));
    tab.hide();
    tab.show();
    await settle();
    await settle();
    expect(api.getConfig).toHaveBeenCalledTimes(1);
    expect(get(config)!.dashboards.map((d) => d.id)).toEqual(['a', 'b']);
  });

  it('a kept (offline) copy never removes anything', async () => {
    const tab = fakeTab();
    tab.install();
    config.set(doc({ signedOutView: true, dashboards: [dash('a'), dash('lab')] }));
    vi.mocked(api.getConfig).mockResolvedValue(noteKept(doc({ signedOutView: true, dashboards: [dash('a')] })));
    vi.spyOn(toast, 'error').mockImplementation(() => 0 as never);
    tab.hide();
    tab.show();
    await settle();
    await settle();
    expect(api.getConfig).toHaveBeenCalledTimes(1);
    expect(get(config)!.dashboards.map((d) => d.id)).toEqual(['a', 'lab']);
  });

  // Review R26-2 (R29 4/7): while an upgrade has failed the page itself says what failed; a refresh that the failed state
  // makes impossible toasts nothing ("reload" can't help), and the failed state is what the page shows.
  it('a refresh refused because the upgrade has failed toasts nothing; the failed page says it', async () => {
    const err = vi.spyOn(toast, 'error');
    vi.mocked(api.getConfig).mockRejectedValue(new api.MigrationFailedError('upgrade', 'HOPS couldn\'t read your saved dashboards.'));
    await refreshServerNotices();
    const tab = fakeTab();
    tab.install();
    tab.hide();
    tab.show();
    await settle();
    expect(api.getConfig).toHaveBeenCalledTimes(2);
    expect(err).not.toHaveBeenCalled();
    expect(get(migrationFailureKind)).toBe('upgrade');
    expect(get(migrationFailure)).not.toBeNull();
    migrationFailure.set(null);
    migrationFailureKind.set('');
  });
});
