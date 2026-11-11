import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';

vi.mock('$lib/utils/api', async () => {
  const actual = await vi.importActual<typeof import('$lib/utils/api')>('$lib/utils/api');
  return {
    ...actual,
    startLinkCheck: vi.fn(),
    getLinkCheck: vi.fn(),
    cancelLinkCheck: vi.fn(),
    saveDashboardV3: vi.fn()
  };
});

import * as api from '$lib/utils/api';
import { config } from '$lib/stores/config';
import type { Config } from '$lib/types';
import CheckAllLinks from './CheckAllLinks.svelte';

const none = { sshScripts: 0, notes: 0, noAddress: 0, notWeb: 0, blocked: 0 };
const failure = (id: string, watched = false, stoppedBy?: api.LinkCheckFailure['stoppedBy']): api.LinkCheckFailure => ({
  id, name: `Tile ${id}`, url: `http://${id}.example.lan`, dashboardId: 'd', dashboardPath: '/home', dashboardName: 'Home',
  tabId: 't', folderIds: [], path: ['Home', 'Main'], reason: 'connection refused', ssh: false, watched, stoppedBy
});
const check = (over: Partial<api.LinkCheck>): api.LinkCheck => ({
  id: 's1', state: 'done', total: 3, checked: 3, sshTotal: 0, answered: 1, failed: [], notChecked: { ...none, notes: 2 },
  startedAt: '2026-11-11T00:00:00Z', ...over
});

const layout = () => ({
  schemaVersion: 3,
  dashboards: [{ id: 'd', name: 'Home', path: '/home', revision: 1, tabs: [{ id: 't', name: 'Main', root: { columns: 48, children: [
    { kind: 'tile', id: 'a', name: 'Tile a', url: 'http://a.example.lan' },
    { kind: 'tile', id: 'b', name: 'Tile b', url: 'http://b.example.lan' }
  ] } }] }]
});

beforeEach(() => {
  vi.mocked(api.startLinkCheck).mockReset();
  vi.mocked(api.getLinkCheck).mockReset();
  vi.mocked(api.cancelLinkCheck).mockReset();
  vi.mocked(api.saveDashboardV3).mockReset();
  config.set(layout() as unknown as Config);
});

describe('Check all links now', () => {
  it('shows progress, then the tiles that did not answer and what was not checked', async () => {
    vi.mocked(api.startLinkCheck).mockResolvedValue(check({ state: 'running', checked: 1, failed: [] }));
    vi.mocked(api.getLinkCheck).mockResolvedValue(check({ failed: [failure('a'), failure('b')] }));
    render(CheckAllLinks);
    await fireEvent.click(screen.getByRole('button', { name: 'Check all links now' }));
    expect(await screen.findByText('Checked 1 of 3 tiles…')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Cancel' })).toBeTruthy();
    expect(await screen.findByText("Checked 3 tiles: 2 didn't answer.", {}, { timeout: 3000 })).toBeTruthy();
    expect(screen.getByText('Not checked: 2 notes.')).toBeTruthy();
    expect(document.querySelectorAll('[data-check-failed]')).toHaveLength(2);
    expect(screen.getAllByRole('button', { name: 'Show it' })).toHaveLength(2);
  });

  it('zero link tiles is said plainly', async () => {
    vi.mocked(api.startLinkCheck).mockResolvedValue(check({ total: 0, checked: 0 }));
    render(CheckAllLinks);
    await fireEvent.click(screen.getByRole('button', { name: 'Check all links now' }));
    expect(await screen.findByText(/Nothing was checked: there are no link tiles/)).toBeTruthy();
  });

  it('a check that cannot start says so', async () => {
    vi.mocked(api.startLinkCheck).mockRejectedValue(new Error('Config unavailable, so no links were checked'));
    render(CheckAllLinks);
    await fireEvent.click(screen.getByRole('button', { name: 'Check all links now' }));
    expect((await screen.findByRole('alert')).textContent).toContain("Couldn't start the check: Config unavailable");
  });

  it('Watch these turns the ticked tiles On in one dashboard save', async () => {
    vi.mocked(api.startLinkCheck).mockResolvedValue(check({ failed: [failure('a'), failure('b'), failure('w', true)] }));
    vi.mocked(api.saveDashboardV3).mockImplementation(async (_id, dashboard) => ({
      revision: 2, layout: { dashboards: [{ ...dashboard, revision: 2 }] }
    }) as unknown as Awaited<ReturnType<typeof api.saveDashboardV3>>);
    const onwatched = vi.fn();
    render(CheckAllLinks, { props: { onwatched } });
    await fireEvent.click(screen.getByRole('button', { name: 'Check all links now' }));
    await screen.findByText(/didn't answer/);
    // An already watched tile has no tickbox.
    expect(screen.queryByRole('checkbox', { name: 'Watch Tile w' })).toBeNull();
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Watch Tile b' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Watch these (1)' }));
    await vi.waitFor(() => {
      const el = document.querySelector('[data-state="watched"]');
      if (!el) throw new Error('no watched message');
      expect(el.textContent).toBe('Status checks turned on for 1 tile. It now feeds the dead links history.');
    });
    expect(api.saveDashboardV3).toHaveBeenCalledTimes(1);
    const [id, saved, rev] = vi.mocked(api.saveDashboardV3).mock.calls[0];
    expect(id).toBe('d');
    expect(rev).toBe(1);
    const kids = saved.tabs[0].root.children as unknown as Array<{ id: string; statusCheck?: { enabled?: boolean } }>;
    expect(kids.find((k) => k.id === 'b')?.statusCheck?.enabled).toBe(true);
    expect(kids.find((k) => k.id === 'a')?.statusCheck).toBeUndefined();
    expect(onwatched).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole('checkbox', { name: 'Watch Tile b' })).toBeNull();
  });

  it('a tile stopped by a Disabled level has no tickbox and says why', async () => {
    vi.mocked(api.startLinkCheck).mockResolvedValue(check({ failed: [failure('a', false, 'folder'), failure('g', false, 'global')] }));
    render(CheckAllLinks);
    await fireEvent.click(screen.getByRole('button', { name: 'Check all links now' }));
    await screen.findByText(/didn't answer/);
    expect(screen.queryByRole('checkbox', { name: 'Watch Tile a' })).toBeNull();
    expect(document.querySelector('[data-stopped-by="folder"]')?.textContent).toContain('status checks are Disabled for its folder');
    expect(document.querySelector('[data-stopped-by="global"]')?.textContent).toContain('turned off in Global settings');
    expect(screen.queryByRole('button', { name: /Watch these/ })).toBeNull();
  });

  it('blocked addresses are named as a fixed safety rule', async () => {
    vi.mocked(api.startLinkCheck).mockResolvedValue(check({ notChecked: { ...none, blocked: 1 } }));
    render(CheckAllLinks);
    await fireEvent.click(screen.getByRole('button', { name: 'Check all links now' }));
    expect(await screen.findByText('Not checked: 1 blocked.')).toBeTruthy();
    expect(document.querySelector('[data-blocked-note]')?.textContent).toMatch(/Blocked, not checked: its address is one HOPS never\s+contacts/);
  });

  it('a failed save says so', async () => {
    vi.mocked(api.startLinkCheck).mockResolvedValue(check({ failed: [failure('a')] }));
    vi.mocked(api.saveDashboardV3).mockRejectedValue(new Error('disk full'));
    render(CheckAllLinks);
    await fireEvent.click(screen.getByRole('button', { name: 'Check all links now' }));
    await fireEvent.click(await screen.findByRole('checkbox', { name: 'Watch Tile a' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Watch these (1)' }));
    expect((await screen.findByRole('alert')).textContent).toContain('Not saved: disk full');
  });

  it('leaving the page cancels a running check', async () => {
    vi.mocked(api.startLinkCheck).mockResolvedValue(check({ state: 'running', checked: 0 }));
    vi.mocked(api.cancelLinkCheck).mockResolvedValue(check({ state: 'cancelled', checked: 0 }));
    const { unmount } = render(CheckAllLinks);
    await fireEvent.click(screen.getByRole('button', { name: 'Check all links now' }));
    await screen.findByRole('button', { name: 'Cancel' });
    unmount();
    await vi.waitFor(() => expect(api.cancelLinkCheck).toHaveBeenCalledWith('s1'));
  });

  it('Cancel stops it, and with nothing checked never says all answered', async () => {
    vi.mocked(api.startLinkCheck).mockResolvedValue(check({ state: 'running', checked: 0 }));
    vi.mocked(api.cancelLinkCheck).mockResolvedValue(check({ state: 'cancelled', checked: 0 }));
    render(CheckAllLinks);
    await fireEvent.click(screen.getByRole('button', { name: 'Check all links now' }));
    await fireEvent.click(await screen.findByRole('button', { name: 'Cancel' }));
    expect(await screen.findByText('Cancelled after checking 0 of 3 tiles: nothing was checked before it stopped.')).toBeTruthy();
    expect(api.cancelLinkCheck).toHaveBeenCalledWith('s1');
  });

  it('a progress answer still in flight when Cancel is pressed cannot bring back "running" (L3)', async () => {
    vi.mocked(api.startLinkCheck).mockResolvedValue(check({ state: 'running', checked: 0 }));
    let answer!: (v: api.LinkCheck) => void;
    vi.mocked(api.getLinkCheck).mockImplementation(() => new Promise((res) => (answer = res)));
    vi.mocked(api.cancelLinkCheck).mockResolvedValue(check({ state: 'cancelled', checked: 1 }));
    render(CheckAllLinks);
    await fireEvent.click(screen.getByRole('button', { name: 'Check all links now' }));
    await vi.waitFor(() => expect(api.getLinkCheck).toHaveBeenCalled(), { timeout: 3000 });
    await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    await screen.findByText(/^Cancelled after checking 1 of 3 tiles/);
    answer(check({ state: 'running', checked: 1 }));
    await new Promise((r) => setTimeout(r, 50));
    expect(screen.queryByRole('button', { name: 'Cancel' })).toBeNull();
    expect(screen.getByText(/^Cancelled after checking 1 of 3 tiles/)).toBeTruthy();
  });

  it('after 3 failed progress requests it says contact was lost, never a stale result', async () => {
    vi.mocked(api.startLinkCheck).mockResolvedValue(check({ state: 'running', checked: 1 }));
    vi.mocked(api.getLinkCheck).mockRejectedValue(new Error('network down'));
    vi.mocked(api.cancelLinkCheck).mockResolvedValue(check({ state: 'cancelled', checked: 1 }));
    render(CheckAllLinks);
    await fireEvent.click(screen.getByRole('button', { name: 'Check all links now' }));
    const lost = await vi.waitFor(() => {
      const el = document.querySelector('[data-state="check-lost"]');
      if (!el) throw new Error('not lost yet');
      return el;
    }, { timeout: 6000 });
    expect(lost.textContent).toContain('Lost contact with the check (network down)');
    expect(api.getLinkCheck).toHaveBeenCalledTimes(3);
  }, 10000);

  it('a save failing part-way across dashboards names the ones already saved', async () => {
    const lab = { id: 'd2', name: 'Lab', path: '/lab', revision: 7, tabs: [{ id: 't2', name: 'Main', root: { columns: 48, children: [
      { kind: 'tile', id: 'c', name: 'Tile c', url: 'http://c.example.lan' }
    ] } }] };
    config.set({ schemaVersion: 3, dashboards: [...layout().dashboards, lab] } as unknown as Config);
    const c = { ...failure('c'), dashboardId: 'd2', dashboardName: 'Lab', dashboardPath: '/lab', tabId: 't2' };
    vi.mocked(api.startLinkCheck).mockResolvedValue(check({ failed: [failure('a'), c] }));
    vi.mocked(api.saveDashboardV3).mockImplementation(async (id, dashboard) => {
      if (id === 'd2') throw new Error('disk full');
      return { revision: 2, layout: { dashboards: [{ ...dashboard, revision: 2 }, lab] } } as unknown as Awaited<ReturnType<typeof api.saveDashboardV3>>;
    });
    render(CheckAllLinks);
    await fireEvent.click(screen.getByRole('button', { name: 'Check all links now' }));
    await fireEvent.click(await screen.findByRole('checkbox', { name: 'Tick all' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Watch these (2)' }));
    const alert = await vi.waitFor(() => {
      const el = document.querySelector('[data-state="watch-failed"]');
      if (!el) throw new Error('no failure');
      return el;
    });
    expect(alert.textContent).toBe('Not saved: disk full. Already saved before this failed: Home.');
    // The tile that was saved is shown as watched; the other keeps its tickbox.
    expect(screen.queryByRole('checkbox', { name: 'Watch Tile a' })).toBeNull();
    expect(screen.getByRole('checkbox', { name: 'Watch Tile c' })).toBeTruthy();
  });
});
