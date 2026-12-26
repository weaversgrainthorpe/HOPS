import { describe, it, expect, beforeEach, vi } from 'vitest';
import { render, waitFor } from '@testing-library/svelte';

// Entry imports the SSH script runs, which read the sign-in state (auth.ts registers its session handler with api.ts).
vi.mock('$lib/utils/api', () => {
  const getStatus = vi.fn();
  // The batch read answers with what the single read's mock gives, so these tests drive both.
  const getStatuses = vi.fn(async (ids: string[]) => Object.fromEntries(await Promise.all(ids.map(async (id) => [id, await getStatus(id)]))));
  return { getStatus, getStatuses, STATUS_BATCH_MAX: 200, setSessionExpiredHandler: vi.fn() };
});
vi.mock('$lib/utils/errors', async (importOriginal) => ({ ...(await importOriginal<object>()), logError: vi.fn() }));

import { getStatus } from '$lib/utils/api';
import Entry from './Entry.svelte';
import { config } from '$lib/stores/config';
import type { TileItem as EntryType } from '$lib/types';
import { get } from 'svelte/store';
import { tick } from 'svelte';
import { statusStore, type StatusInfo } from '$lib/stores/status';
import { FOLDER_VIEW_CONTEXT } from '$lib/stores/folderView';
import { isAuthenticated } from '$lib/stores/auth';
import { setAnimationEnv } from '$lib/editor/drag/dropAnimation';

// Only a tile that is On (or holds an invalid value) asks for its status; a 'disabled' answer
// says whether the tile is Off or which Disabled gate stops it.

const base: EntryType = {
  id: 'e1', kind: 'link', name: 'Plex', link: { url: 'http://x.test', statusCheck: false }, icon: '', size: 'medium'
};
const withCheck = (on: boolean): EntryType => ({ ...base, link: { url: 'http://x.test', statusCheck: on } });

beforeEach(() => {
  vi.mocked(getStatus).mockReset();
  config.set({
    format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC',
    dashboards: [{ adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
      id: 'd1', name: 'Home', path: '/h', position: 0, revision: 1,
      tabs: [{ id: 't1', name: 'Main', stopsStatusChecks: false, items: [
        { kind: 'folder', id: 'f1', name: 'Media', folder: { open: true, items: [], showTitle: true, stopsStatusChecks: false }, placement: { x: 0, y: 0, w: 2, h: 2 } }
      ] }]
    }]
  });
});

const badge = (c: HTMLElement) => c.querySelector('.status-badge [role="img"]') as HTMLElement | null;

describe('status badge and tooltip', () => {
  it('a tile that is Off (no setting, or enabled null / false) never asks the server and shows no badge', async () => {
    for (const e of [base, { ...base, link: undefined }, withCheck(false)]) {
      const { container, unmount } = render(Entry, { entry: e, editorSelected: false });
      await new Promise((r) => setTimeout(r, 0));
      expect(badge(container)).toBeNull();
      unmount();
    }
    expect(getStatus).not.toHaveBeenCalled();
  });

  it('a tile that is On shows its badge', async () => {
    vi.mocked(getStatus).mockResolvedValue({ status: 'up', source: 'tile', sourceId: 'e1' });
    const { container } = render(Entry, { entry: withCheck(true) });
    await waitFor(() => expect(badge(container)?.getAttribute('title')).toBe('Online'));
  });

  it('a blocked tile shows no badge in view mode', async () => {
    vi.mocked(getStatus).mockResolvedValue({ status: 'disabled', source: 'dashboard', sourceId: 'd1' });
    const { container } = render(Entry, { entry: withCheck(true) });
    await waitFor(() => expect(getStatus).toHaveBeenCalled());
    await new Promise((r) => setTimeout(r, 0));
    expect(badge(container)).toBeNull();
  });

  it('in the editor a blocked tile shows it, naming the Disabled gate', async () => {
    vi.mocked(getStatus).mockResolvedValue({ status: 'disabled', source: 'folder', sourceId: 'f1' });
    const { container } = render(Entry, { entry: withCheck(true), editorSelected: false });
    await waitFor(() =>
      expect(badge(container)?.getAttribute('title')).toBe('Not checked: status checks are Off for folder Media')
    );
  });

  it('the global gate says "in Settings"', async () => {
    vi.mocked(getStatus).mockResolvedValue({ status: 'disabled', source: 'global', sourceId: '' });
    const { container } = render(Entry, { entry: withCheck(true), editorSelected: false });
    await waitFor(() =>
      expect(badge(container)?.getAttribute('title')).toBe('Not checked: status checks are Off in Settings › Global settings')
    );
  });

  it('the dashboard and tab gates name the dashboard and the tab', async () => {
    vi.mocked(getStatus).mockResolvedValue({ status: 'disabled', source: 'dashboard', sourceId: 'd1' });
    const { container, unmount } = render(Entry, { entry: withCheck(true), editorSelected: false });
    await waitFor(() =>
      expect(badge(container)?.getAttribute('title')).toBe('Not checked: status checks are Off for dashboard Home')
    );
    unmount();
    vi.mocked(getStatus).mockResolvedValue({ status: 'disabled', source: 'tab', sourceId: 't1' });
    const tab = render(Entry, { entry: withCheck(true), editorSelected: false });
    await waitFor(() =>
      expect(badge(tab.container)?.getAttribute('title')).toBe('Not checked: status checks are Off for tab Main')
    );
  });
});

describe('status change pulse', () => {
  const pulses: Element[] = [];
  const ctx = () => new Map<string, unknown>([[FOLDER_VIEW_CONTEXT, { dashboardId: 'd1', remembered: () => undefined, saved: () => undefined }]]);
  beforeEach(() => {
    pulses.length = 0;
    setAnimationEnv({
      reducedMotion: () => false,
      animate: (el) => {
        pulses.push(el);
        return { onfinish: null, oncancel: null, cancel() {} } as unknown as Animation;
      }
    });
    const c = get(config)!;
    config.set({ ...c, dashboards: c.dashboards.map((d) => ({ ...d, display: { animatedFolderBackgrounds: false, animations: 'on', stickyBars: false } })) });
  });

  const setStatus = (s: StatusInfo['status']) =>
    statusStore.update((m) => new Map(m).set('e1', { status: s }));

  it('no pulse on first load; two changes (offline, then back) pulse the dot each time; the same status again does not', async () => {
    vi.mocked(getStatus).mockResolvedValue({ status: 'up' });
    const { container } = render(Entry, { props: { entry: withCheck(true) }, context: ctx() });
    await waitFor(() => expect(badge(container)?.getAttribute('title')).toBe('Online'));
    await tick();
    expect(pulses).toHaveLength(0);
    setStatus('down');
    await tick();
    expect(pulses).toHaveLength(1);
    expect(pulses[0]).toBe(container.querySelector('.status-badge'));
    setStatus('down');
    await tick();
    expect(pulses).toHaveLength(1);
    setStatus('up');
    await tick();
    expect(pulses).toHaveLength(2);
  });

  it('animations Off: no pulse; drawn outside a dashboard canvas (no context): no pulse', async () => {
    const c = get(config)!;
    config.set({ ...c, dashboards: c.dashboards.map((d) => ({ ...d, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false } })) });
    vi.mocked(getStatus).mockResolvedValue({ status: 'up' });
    const { container } = render(Entry, { props: { entry: withCheck(true) }, context: ctx() });
    await waitFor(() => expect(badge(container)?.getAttribute('title')).toBe('Online'));
    setStatus('down');
    await tick();
    expect(pulses).toHaveLength(0);
  });
});

describe('status badge reason (detail)', () => {
  it('a down tile names why, in the title and the aria-label', async () => {
    vi.mocked(getStatus).mockResolvedValue({ status: 'down', detail: "the page doesn't contain the text this tile looks for (edit the tile › Status check › Page must contain)" });
    const { container } = render(Entry, { entry: withCheck(true) });
    await waitFor(() =>
      expect(badge(container)?.getAttribute('title')).toBe("Offline: the page doesn't contain the text this tile looks for (edit the tile › Status check › Page must contain)")
    );
    expect(badge(container)?.getAttribute('aria-label')).toBe("Offline: the page doesn't contain the text this tile looks for (edit the tile › Status check › Page must contain)");
  });

  it('an up tile that counts an odd answer as up says so', async () => {
    vi.mocked(getStatus).mockResolvedValue({ status: 'up', detail: 'asks for a sign-in (401)' });
    const { container } = render(Entry, { entry: withCheck(true) });
    await waitFor(() => expect(badge(container)?.getAttribute('title')).toBe('Online: asks for a sign-in (401)'));
  });

  it('no detail leaves the title unchanged', async () => {
    vi.mocked(getStatus).mockResolvedValue({ status: 'down' });
    const { container } = render(Entry, { entry: withCheck(true) });
    await waitFor(() => expect(badge(container)?.getAttribute('title')).toBe('Offline'));
  });

  it('a stale badge still shows the stale reason first', async () => {
    isAuthenticated.set(true); // the admin, who is told why (a visitor: visitorToldNoReason.test.ts)
    vi.mocked(getStatus).mockResolvedValue({ status: 'down', detail: 'the service hit a problem (500)' });
    const { container } = render(Entry, { entry: withCheck(true) });
    await waitFor(() => expect(badge(container)?.getAttribute('title')).toBe('Offline: the service hit a problem (500)'));
    statusStore.update((m) => {
      const n = new Map(m);
      n.set('e1', { ...(m.get('e1') as StatusInfo), fetchError: 'network down' });
      return n;
    });
    await tick();
    expect(badge(container)?.getAttribute('aria-label')).toMatch(/^Status unavailable \(network down\)/);
    expect(badge(container)?.getAttribute('title')).toContain('Last known: Offline: the service hit a problem (500)');
    // A visitor's page holds the signed-out view (with the admin's, signing out would read it from HOPS, which this api mock can't).
    config.update((c) => c && { ...c, signedOutView: true });
    isAuthenticated.set(false);
    await tick();
    expect(badge(container)?.getAttribute('title')).toBe('Status unavailable — showing the last known value. Last known: Offline: the service hit a problem (500)');
  });
});

// Task 30: the tooltip shows the server's plain cause; a whole sentence stands alone, and the
// error state reads "Answering with an error", never a bare "Error".
describe('status badge plain cause', () => {
  it('a refused connection reads as plain words, not a Go error', async () => {
    vi.mocked(getStatus).mockResolvedValue({ status: 'down', detail: 'nothing answered at this address (connection refused)' });
    const { container } = render(Entry, { entry: withCheck(true) });
    await waitFor(() =>
      expect(badge(container)?.getAttribute('title')).toBe('Offline: nothing answered at this address (connection refused)')
    );
    expect(badge(container)?.getAttribute('title')).not.toMatch(/dial tcp|Head "/);
  });

  it('a 404 says "Answering with an error"', async () => {
    vi.mocked(getStatus).mockResolvedValue({ status: 'error', detail: 'page not found (404)' });
    const { container } = render(Entry, { entry: withCheck(true) });
    await waitFor(() => expect(badge(container)?.getAttribute('title')).toBe('Answering with an error: page not found (404)'));
  });

  it('a whole-sentence reason stands alone', async () => {
    const d = "Not checked: this tile's address isn't valid. Edit the tile and check its address.";
    vi.mocked(getStatus).mockResolvedValue({ status: 'error', detail: d });
    const { container } = render(Entry, { entry: withCheck(true) });
    await waitFor(() => expect(badge(container)?.getAttribute('title')).toBe(d));
  });
});
