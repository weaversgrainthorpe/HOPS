import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { get } from 'svelte/store';
import type { Config } from '$lib/types';
import type { LayoutDashboard } from '$lib/types/layout';

// AU7: a setting changed in another tab (Date and time style, say) shows in this one when it comes
// back, without a reload: once per return (visible again or focused), never on a timer; a failed
// re-read keeps the old values and says so.

vi.mock('$lib/utils/api', async () => {
  const actual = await vi.importActual<typeof import('$lib/utils/api')>('$lib/utils/api');
  return {
    ConflictError: actual.ConflictError,
    EditLeaseError: actual.EditLeaseError,
    MigrationFailedError: actual.MigrationFailedError,
    getConfig: vi.fn(),
    getConfigFor: vi.fn()
  };
});

import * as api from '$lib/utils/api';
import { config, noticesStale, refreshSettingsOnReturn } from './config';
import { dateStyle } from '$lib/utils/dateTime';
import { toast } from './toast';

function dash(id: string, extra: Partial<LayoutDashboard> = {}): LayoutDashboard {
  return { id, name: id, path: `/${id}`, revision: 1, tabs: [], ...extra };
}
const doc = (over: Partial<Config> = {}): Config => ({ schemaVersion: 3, layoutVersion: 3, dashboards: [dash('a')], ...over });

/** A tab: its document (visibilityState) and window (focus, blur). */
function fakeTab() {
  const d = new EventTarget() as EventTarget & { visibilityState: DocumentVisibilityState };
  d.visibilityState = 'visible';
  const w = new EventTarget();
  return {
    doc: d as unknown as Document,
    win: w as unknown as Window,
    hide() {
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
  config.set(doc({ dateStyle: 'named' }));
});
afterEach(() => stop());

describe('settings changed in another tab', () => {
  it('coming back re-reads them once (visibilitychange and focus together) and updates the stores', async () => {
    const tab = fakeTab();
    stop = refreshSettingsOnReturn(tab.win, tab.doc);
    expect(get(dateStyle)).toBe('named');
    vi.mocked(api.getConfig).mockResolvedValue(doc({ dateStyle: 'iso', signedOutButtons: false }));
    tab.hide();
    expect(api.getConfig).not.toHaveBeenCalled();
    tab.show(); // both events fire on the way back: one read
    await settle();
    expect(api.getConfig).toHaveBeenCalledTimes(1);
    expect(get(dateStyle)).toBe('iso');
    expect(get(config)?.signedOutButtons).toBe(false);
    // Focus again without having left: nothing (never a timer, never a repeat).
    tab.focus();
    await settle();
    expect(api.getConfig).toHaveBeenCalledTimes(1);
    // Another return: another read.
    tab.blur();
    tab.focus();
    await settle();
    expect(api.getConfig).toHaveBeenCalledTimes(2);
  });

  it('a failed re-read keeps the old values and says so', async () => {
    const err = vi.spyOn(toast, 'error');
    const tab = fakeTab();
    stop = refreshSettingsOnReturn(tab.win, tab.doc);
    vi.mocked(api.getConfig).mockRejectedValue(new Error('HOPS is not answering'));
    tab.hide();
    tab.show();
    await settle();
    expect(get(dateStyle)).toBe('named');
    expect(get(config)?.dateStyle).toBe('named');
    expect(err).toHaveBeenCalledWith(expect.stringMatching(/couldn't refresh the notices and dashboard display settings: HOPS is not answering/i));
    expect(get(noticesStale)).toMatch(/HOPS is not answering/);
  });

  it('a successful re-read shows nothing extra', async () => {
    const err = vi.spyOn(toast, 'error');
    const tab = fakeTab();
    stop = refreshSettingsOnReturn(tab.win, tab.doc);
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
    config.set(doc({ dateStyle: 'named', dashboards: [dash('a', { display: shown } as Partial<LayoutDashboard>), { id: 'b', name: 'b', path: '/b', partial: true } as unknown as LayoutDashboard] }));
    vi.mocked(api.getConfigFor).mockResolvedValue({
      config: doc({ dateStyle: 'numeric', dashboards: [dash('a', { display: { ...shown, stickyBars: false } } as Partial<LayoutDashboard>), { id: 'b', name: 'b', path: '/b', partial: true } as unknown as LayoutDashboard] }),
      configRevision: 'r'
    } as never);
    const tab = fakeTab();
    stop = refreshSettingsOnReturn(tab.win, tab.doc);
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
    stop = refreshSettingsOnReturn(tab.win, tab.doc);
    tab.hide();
    tab.show();
    await settle();
    expect(api.getConfig).not.toHaveBeenCalled();
  });
});
