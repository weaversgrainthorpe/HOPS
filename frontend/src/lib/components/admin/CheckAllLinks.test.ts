import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';

vi.mock('#lib/utils/api.ts', async () => {
  const actual = await vi.importActual<typeof import('#lib/utils/api.ts')>('#lib/utils/api.ts');
  return {
    ...actual,
    startLinkCheck: vi.fn(),
    getLinkCheck: vi.fn(),
    getLastLinkCheck: vi.fn(),
    cancelLinkCheck: vi.fn(),
    saveDashboard: vi.fn()
  };
});

import * as api from '#lib/utils/api.ts';
import { config } from '#lib/stores/config.ts';
import type { Config } from '#lib/types/index.ts';
import { toast } from '#lib/stores/toast.ts';
import { ANSWER_UNREADABLE, HopsUnreachableError } from '#lib/utils/errors.ts';
import CheckAllLinks from './CheckAllLinks.svelte';

const none = { sshScripts: 0, notes: 0, noAddress: 0, notWeb: 0, blocked: 0 };
const failure = (id: string, watched = false, stoppedBy?: api.LinkCheckFailure['stoppedBy']): api.LinkCheckFailure => ({
  id, name: `Tile ${id}`, url: `http://${id}.example.lan`, dashboardId: 'd', dashboardPath: '/home', dashboardName: 'Home',
  tabId: 't', folderIds: [], path: ['Home', 'Main'], reason: 'connection refused', kind: 'connect' as const, ssh: false, watched, stoppedBy
});
const check = (over: Partial<api.LinkCheck>): api.LinkCheck => ({
  id: 's1', state: 'done', total: 3, checked: 3, sshTotal: 0, answered: 1, failed: [], notChecked: { ...none, notes: 2 },
  startedAt: '2026-11-11T00:00:00Z', insideHops: { checked: 0, refused: [], unknown: [], unanswered: 0 }, ...over
});

const layout = () => ({
  format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC',
  dashboards: [{ id: 'd', name: 'Home', path: '/home', position: 0, adminOnly: false, revision: 1, tabs: [{ id: 't', name: 'Main', stopsStatusChecks: false, items: [
    { kind: 'link', id: 'a', name: 'Tile a', placement: { x: 0, y: 0 }, link: { url: 'http://a.example.lan', statusCheck: false } },
    { kind: 'link', id: 'b', name: 'Tile b', placement: { x: 4, y: 0 }, link: { url: 'http://b.example.lan', statusCheck: false } }
  ] }] }]
});

beforeEach(() => {
  vi.mocked(api.startLinkCheck).mockReset();
  vi.mocked(api.getLinkCheck).mockReset();
  vi.mocked(api.getLastLinkCheck).mockReset();
  vi.mocked(api.getLastLinkCheck).mockResolvedValue(null);
  try {
    localStorage.clear();
  } catch {
    // no storage in this environment: nothing to clear
  }
  vi.mocked(api.cancelLinkCheck).mockReset();
  vi.mocked(api.saveDashboard).mockReset();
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
    expect(screen.getAllByRole('button', { name: 'Locate' })).toHaveLength(2);
  });

  it('while HOPS starts the check, the button looks busy, not only off', async () => {
    vi.mocked(api.startLinkCheck).mockReturnValue(new Promise(() => {}));
    render(CheckAllLinks);
    const start = screen.getByRole('button', { name: 'Check all links now' });
    await fireEvent.click(start);
    expect(start.getAttribute('aria-busy')).toBe('true');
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

  it('a check that cannot start, with no words from HOPS, has one full stop (Task 72 fix round 1, I-2)', async () => {
    vi.mocked(api.startLinkCheck).mockRejectedValue(new Error(''));
    render(CheckAllLinks);
    await fireEvent.click(screen.getByRole('button', { name: 'Check all links now' }));
    expect((await screen.findByRole('alert')).textContent).toBe("Couldn't start the check: HOPS didn't say why. Try again; if it keeps happening, please report it in About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue, with what Settings › Logs shows (until HOPS next restarts).");
  });

  it('a cancel that fails with no words from HOPS has one full stop (Task 72 fix round 1, I-2)', async () => {
    vi.mocked(api.startLinkCheck).mockResolvedValue(check({ state: 'running', checked: 0 }));
    vi.mocked(api.cancelLinkCheck).mockRejectedValue(new Error(''));
    const seen: string[] = [];
    const unsub = toast.subscribe((l) => l.forEach((t) => seen.push(t.message)));
    render(CheckAllLinks);
    await fireEvent.click(screen.getByRole('button', { name: 'Check all links now' }));
    await fireEvent.click(await screen.findByRole('button', { name: 'Cancel' }));
    await vi.waitFor(() => expect(seen).toContain("Couldn't cancel the check: HOPS didn't say why. Try again; if it keeps happening, please report it in About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue, with what Settings › Logs shows (until HOPS next restarts)."));
    unsub();
  });

  it('Watch these turns the ticked tiles On in one dashboard save', async () => {
    vi.mocked(api.startLinkCheck).mockResolvedValue(check({ failed: [failure('a'), failure('b'), failure('w', true)] }));
    vi.mocked(api.saveDashboard).mockImplementation(async (_id, dashboard) => ({
      revision: 2, layout: { dashboards: [{ ...dashboard, revision: 2 }] }
    }) as unknown as Awaited<ReturnType<typeof api.saveDashboard>>);
    const onwatched = vi.fn();
    render(CheckAllLinks, { props: { onwatched } });
    await fireEvent.click(screen.getByRole('button', { name: 'Check all links now' }));
    await screen.findByText(/didn't answer/);
    // An already watched tile has no tickbox.
    expect(screen.queryByRole('checkbox', { name: 'Tick Tile w' })).toBeNull();
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Tick Tile b' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Turn on status checks (1)' }));
    await vi.waitFor(() => {
      const el = document.querySelector('[data-state="watched"]');
      if (!el) throw new Error('no watched message');
      expect(el.textContent).toBe("Status checks turned on for 1 tile. If it stays down, it'll be listed in the Dead links list below.");
    });
    expect(api.saveDashboard).toHaveBeenCalledTimes(1);
    const [id, saved, rev] = vi.mocked(api.saveDashboard).mock.calls[0];
    expect(id).toBe('d');
    expect(rev).toBe(1);
    const kids = saved.tabs[0].items as unknown as Array<{ id: string; link?: { statusCheck?: boolean } }>;
    expect(kids.find((k) => k.id === 'b')?.link?.statusCheck).toBe(true);
    expect(kids.find((k) => k.id === 'a')?.link?.statusCheck).toBe(false);
    expect(onwatched).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole('checkbox', { name: 'Tick Tile b' })).toBeNull();
  });

  it('a tile stopped by a Disabled level has no tickbox and says why', async () => {
    vi.mocked(api.startLinkCheck).mockResolvedValue(check({ failed: [failure('a', false, 'folder'), failure('g', false, 'global')] }));
    render(CheckAllLinks);
    await fireEvent.click(screen.getByRole('button', { name: 'Check all links now' }));
    await screen.findByText(/didn't answer/);
    expect(screen.queryByRole('checkbox', { name: 'Tick Tile a' })).toBeNull();
    expect(document.querySelector('[data-stopped-by="folder"]')?.textContent).toContain('status checks are Off for its folder');
    expect(document.querySelector('[data-stopped-by="global"]')?.textContent).toContain('turned off in Settings › Global settings › Status checks');
    expect(screen.queryByRole('button', { name: /Turn on status checks/ })).toBeNull();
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
    vi.mocked(api.saveDashboard).mockRejectedValue(new Error('disk full'));
    render(CheckAllLinks);
    await fireEvent.click(screen.getByRole('button', { name: 'Check all links now' }));
    await fireEvent.click(await screen.findByRole('checkbox', { name: 'Tick Tile a' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Turn on status checks (1)' }));
    expect((await screen.findByRole('alert')).textContent).toContain('Not saved: disk full');
  });

  it('a save HOPS may have made is never called not saved', async () => {
    vi.mocked(api.startLinkCheck).mockResolvedValue(check({ failed: [failure('a')] }));
    vi.mocked(api.saveDashboard).mockRejectedValue(new Error("HOPS may have saved your changes, but this page couldn't read its answer, so it can't tell. Reload the page to check."));
    render(CheckAllLinks);
    await fireEvent.click(screen.getByRole('button', { name: 'Check all links now' }));
    await fireEvent.click(await screen.findByRole('checkbox', { name: 'Tick Tile a' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Turn on status checks (1)' }));
    expect((await screen.findByRole('alert')).textContent).toBe("HOPS may have saved your changes, but this page couldn't read its answer, so it can't tell. Reload the page to check.");
  });

  it('a reason that already says "Not saved:" is not prefixed twice, nor its full stop doubled', async () => {
    vi.mocked(api.startLinkCheck).mockResolvedValue(check({ failed: [failure('a')] }));
    vi.mocked(api.saveDashboard).mockRejectedValue(new Error('Not saved: this page holds the signed-out view. Reload the page.'));
    render(CheckAllLinks);
    await fireEvent.click(screen.getByRole('button', { name: 'Check all links now' }));
    await fireEvent.click(await screen.findByRole('checkbox', { name: 'Tick Tile a' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Turn on status checks (1)' }));
    expect((await screen.findByRole('alert')).textContent).toBe('Not saved: this page holds the signed-out view. Reload the page.');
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

  it('an answer the page cannot read is said in brackets as the clause alone, while it tries again itself', async () => {
    vi.mocked(api.startLinkCheck).mockResolvedValue(check({ state: 'running', checked: 1 }));
    vi.mocked(api.getLinkCheck).mockRejectedValue(new Error(ANSWER_UNREADABLE));
    vi.mocked(api.cancelLinkCheck).mockResolvedValue(check({ state: 'cancelled', checked: 1 }));
    render(CheckAllLinks);
    await fireEvent.click(screen.getByRole('button', { name: 'Check all links now' }));
    await vi.waitFor(() => expect(screen.getByText("Couldn't get the progress (HOPS sent an answer this page can't read); trying again…")).toBeTruthy(), { timeout: 3000 });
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
    const lab = { id: 'd2', name: 'Lab', path: '/lab', position: 0, adminOnly: false, revision: 7, tabs: [{ id: 't2', name: 'Main', stopsStatusChecks: false, items: [
      { kind: 'link', id: 'c', name: 'Tile c', placement: { x: 0, y: 0 }, link: { url: 'http://c.example.lan', statusCheck: false } }
    ] }] };
    config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [...layout().dashboards, lab] } as unknown as Config);
    const c = { ...failure('c'), dashboardId: 'd2', dashboardName: 'Lab', dashboardPath: '/lab', tabId: 't2' };
    vi.mocked(api.startLinkCheck).mockResolvedValue(check({ failed: [failure('a'), c] }));
    vi.mocked(api.saveDashboard).mockImplementation(async (id, dashboard) => {
      if (id === 'd2') throw new Error('disk full');
      return { revision: 2, layout: { dashboards: [{ ...dashboard, revision: 2 }, lab] } } as unknown as Awaited<ReturnType<typeof api.saveDashboard>>;
    });
    render(CheckAllLinks);
    await fireEvent.click(screen.getByRole('button', { name: 'Check all links now' }));
    await fireEvent.click(await screen.findByRole('checkbox', { name: 'Tick all' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Turn on status checks (2)' }));
    const alert = await vi.waitFor(() => {
      const el = document.querySelector('[data-state="watch-failed"]');
      if (!el) throw new Error('no failure');
      return el;
    });
    expect(alert.textContent).toBe('Not saved: disk full. Already saved before this failed: "Home".');
    // The tile that was saved is shown as watched; the other keeps its tickbox.
    expect(screen.queryByRole('checkbox', { name: 'Tick Tile a' })).toBeNull();
    expect(screen.getByRole('checkbox', { name: 'Tick Tile c' })).toBeTruthy();
  });

  it('with no check since HOPS started it says so', async () => {
    render(CheckAllLinks);
    expect((await screen.findByText('No check since HOPS started.')).textContent).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Check all links now' })).toBeTruthy();
  });

  // A check that couldn't start changed nothing: the last results stay, with when they are from, and so do the ticks.
  it('Check again that cannot start keeps the results and the ticks, and never says "No check since HOPS started."', async () => {
    vi.mocked(api.startLinkCheck).mockResolvedValueOnce(check({ failed: [failure('a'), failure('b')], finishedAt: new Date().toISOString() }));
    vi.mocked(api.startLinkCheck).mockRejectedValueOnce(new HopsUnreachableError());
    render(CheckAllLinks);
    await screen.findByText('No check since HOPS started.');
    await fireEvent.click(screen.getByRole('button', { name: 'Check all links now' }));
    await fireEvent.click(await screen.findByRole('checkbox', { name: 'Tick Tile b' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Check again' }));
    expect((await screen.findByRole('alert')).textContent).toMatch(/^Couldn't start the check: HOPS couldn't be reached\./);
    expect(screen.queryByText('No check since HOPS started.')).toBeNull();
    expect(document.querySelectorAll('[data-check-failed]')).toHaveLength(2);
    expect(document.querySelector('[data-provenance]')?.textContent).toMatch(/^Results of the check at /);
    expect((screen.getByRole('checkbox', { name: 'Tick Tile b' }) as HTMLInputElement).checked).toBe(true);
  });

  it('HOPS out of reach while a check runs: a short reason in the brackets, then lost; Run it again that cannot start still says lost, never "running"', async () => {
    vi.mocked(api.startLinkCheck).mockResolvedValueOnce(check({ state: 'running', checked: 1 }));
    vi.mocked(api.startLinkCheck).mockRejectedValueOnce(new HopsUnreachableError());
    vi.mocked(api.getLinkCheck).mockRejectedValue(new HopsUnreachableError());
    vi.mocked(api.cancelLinkCheck).mockResolvedValue(check({ state: 'cancelled', checked: 1 }));
    render(CheckAllLinks);
    await fireEvent.click(screen.getByRole('button', { name: 'Check all links now' }));
    expect(await screen.findByText("Couldn't get the progress (HOPS couldn't be reached); trying again…", {}, { timeout: 3000 })).toBeTruthy();
    const again = await screen.findByRole('button', { name: 'Run it again' }, { timeout: 5000 });
    const lost = () => document.querySelector('[data-state="check-lost"]')?.textContent;
    expect(lost()).toContain("Lost contact with the check (HOPS couldn't be reached), so these results are incomplete.");
    await fireEvent.click(again);
    await vi.waitFor(() => expect(document.querySelector('[data-state="check-start-failed"]')).toBeTruthy());
    expect(lost()).toContain("Lost contact with the check (HOPS couldn't be reached)");
    expect(screen.queryByRole('button', { name: 'Cancel' })).toBeNull();
  }, 10000);

  it('every count in the lists has the one number style, the Reason list too', async () => {
    // The remembered search shows none of the 1,200 rows, so only the lists are drawn.
    localStorage.setItem('hops.checkAllLinks.view', JSON.stringify({ text: 'nothing like it' }));
    vi.mocked(api.getLastLinkCheck).mockResolvedValue(check({ total: 1200, checked: 1200, failed: Array.from({ length: 1200 }, (_, i) => failure(`n${i}`)) }));
    render(CheckAllLinks);
    const reason = (await screen.findByRole('combobox', { name: 'Reason' })) as HTMLSelectElement;
    expect([...reason.options].map((o) => o.textContent).filter((t) => /1,?200/.test(t ?? ''))).toEqual([expect.stringMatching(/ \(1,200\)$/)]);
  });

  it('the last results come back with when they are from, and the button reads Check again', async () => {
    const at = new Date(Date.now() - 12 * 60000).toISOString();
    vi.mocked(api.getLastLinkCheck).mockResolvedValue(check({ failed: [failure('a')], finishedAt: at }));
    render(CheckAllLinks);
    const p = await vi.waitFor(() => {
      const el = document.querySelector('[data-provenance]');
      if (!el) throw new Error('no provenance');
      return el;
    });
    expect(p.textContent).toMatch(/^Results of the check at \d\d:\d\d (today|yesterday) \(12 minutes ago\)\.$/);
    expect(screen.getByRole('button', { name: 'Check again' })).toBeTruthy();
    expect(document.querySelectorAll('[data-check-failed]')).toHaveLength(1);
  });

  it('a stopped check kept from before says its results are partial', async () => {
    vi.mocked(api.getLastLinkCheck).mockResolvedValue(check({ state: 'cancelled', checked: 1, failed: [failure('a')], finishedAt: new Date().toISOString() }));
    render(CheckAllLinks);
    await vi.waitFor(() => {
      const el = document.querySelector('[data-provenance]');
      if (!el) throw new Error('no provenance');
      expect(el.textContent).toContain('It was cancelled before it finished, so these results are partial.');
    });
  });

  it('failing to load the last results says so, with Retry, never "no check"', async () => {
    vi.mocked(api.getLastLinkCheck).mockRejectedValueOnce(new Error('network down'));
    render(CheckAllLinks);
    expect((await screen.findByRole('alert')).textContent).toContain("Couldn't load the last check's results: network down.");
    expect(screen.queryByText('No check since HOPS started.')).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
    expect(await screen.findByText('No check since HOPS started.')).toBeTruthy();
  });

  it('a tile deleted since the check: no tickbox, and Locate says it is gone', async () => {
    vi.mocked(api.getLastLinkCheck).mockResolvedValue(check({ failed: [{ ...failure('a'), gone: true }, { ...failure('b'), moved: true, path: ['Home', 'Other'] }] }));
    render(CheckAllLinks);
    await screen.findByText(/didn't answer/);
    expect(screen.queryByRole('checkbox', { name: 'Tick Tile a' })).toBeNull();
    expect(document.querySelector('[data-gone]')?.textContent).toContain('Deleted after this check ran');
    expect(document.querySelector('[data-moved]')?.textContent).toContain('Moved since the check: it is now in "Home › Other"');
    await fireEvent.click(screen.getAllByRole('button', { name: 'Locate' })[0]);
    expect(document.querySelector('[data-row-note]')?.textContent).toBe('"Tile a" was deleted after this check ran, so there is nothing to locate, edit or delete.');
  });

  it('a kept check that could not be compared with the dashboards now says so', async () => {
    vi.mocked(api.getLastLinkCheck).mockResolvedValue(check({ failed: [failure('a')], compareError: "couldn't read the dashboards" }));
    render(CheckAllLinks);
    expect((await screen.findByRole('alert')).textContent).toContain("couldn't be compared with the dashboards now");
  });

  it('filters: reason and search narrow the list, Tick all ticks only the rows shown, hidden ticked rows are said', async () => {
    const rows = [
      { ...failure('a'), reason: 'timed out after 10 s', kind: 'timeout' as const },
      { ...failure('b'), reason: 'HTTP 503', kind: 'http5' as const },
      { ...failure('c'), reason: 'HTTP 404', kind: 'http4' as const, name: 'Printer' }
    ];
    vi.mocked(api.getLastLinkCheck).mockResolvedValue(check({ failed: rows }));
    render(CheckAllLinks);
    await screen.findByText(/didn't answer/);
    // Nothing narrows the list yet: no number found (rulebook 47).
    expect(document.querySelector('[data-found]')?.textContent).toBe('');
    const reason = screen.getByRole('combobox', { name: 'Reason' }) as HTMLSelectElement;
    await fireEvent.change(reason, { target: { value: 'http5' } });
    expect(document.querySelectorAll('[data-check-failed]')).toHaveLength(1);
    expect(document.querySelector('[data-found]')?.textContent).toBe('Found 1 of 3');
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Tick all shown' }));
    expect(screen.getByRole('button', { name: 'Turn on status checks (1)' })).toBeTruthy();
    await fireEvent.click(screen.getByRole('button', { name: 'Clear filters' }));
    expect(document.querySelectorAll('[data-check-failed]')).toHaveLength(3);
    // Search by name: the ticked row is hidden and said so.
    await fireEvent.input(screen.getByRole('searchbox', { name: 'Search' }), { target: { value: 'printer' } });
    expect(document.querySelectorAll('[data-check-failed]')).toHaveLength(1);
    expect(document.querySelector('[data-hidden-ticked]')?.textContent).toBe('1 ticked row is hidden by the filters; Turn on status checks and Delete include it.');
    // Remembered in this browser.
    expect(JSON.parse(localStorage.getItem('hops.checkAllLinks.view') ?? '{}').text).toBe('printer');
  });

  it('sort by name orders the rows; the default is where they are', async () => {
    const rows = [
      { ...failure('a'), name: 'Zeta', order: 0 },
      { ...failure('b'), name: 'alpha', order: 1 }
    ];
    vi.mocked(api.getLastLinkCheck).mockResolvedValue(check({ failed: rows }));
    render(CheckAllLinks);
    await screen.findByText(/didn't answer/);
    const ids = () => Array.from(document.querySelectorAll('[data-check-failed]')).map((e) => e.getAttribute('data-check-failed'));
    expect(ids()).toEqual(['a', 'b']);
    await fireEvent.change(screen.getByRole('combobox', { name: 'Sort by' }), { target: { value: 'name' } });
    expect(ids()).toEqual(['b', 'a']);
  });

  it('leaving the page does not cancel a running check it only found (started elsewhere)', async () => {
    vi.mocked(api.getLastLinkCheck).mockResolvedValue(check({ state: 'running', checked: 1 }));
    vi.mocked(api.getLinkCheck).mockResolvedValue(check({ state: 'running', checked: 1 }));
    const { unmount } = render(CheckAllLinks);
    await screen.findByRole('button', { name: 'Cancel' });
    unmount();
    await new Promise((r) => setTimeout(r, 50));
    expect(api.cancelLinkCheck).not.toHaveBeenCalled();
  });

  it('changing the dashboard resets the tab and folder; changing the tab resets the folder', async () => {
    const rows = [
      { ...failure('a'), folderIds: ['f1'], path: ['Home', 'Main', 'Servers'] },
      { ...failure('b'), dashboardId: 'd2', dashboardName: 'Lab', tabId: 't2', path: ['Lab', 'Bench'] },
      { ...failure('c'), tabId: 't3', path: ['Home', 'Media'] }
    ];
    vi.mocked(api.getLastLinkCheck).mockResolvedValue(check({ failed: rows }));
    render(CheckAllLinks);
    await screen.findByText(/didn't answer/);
    const sel = (name: string) => screen.getByRole('combobox', { name }) as HTMLSelectElement;
    await fireEvent.change(sel('Dashboard'), { target: { value: 'd' } });
    await fireEvent.change(sel('Tab'), { target: { value: 't' } });
    await fireEvent.change(sel('Folder'), { target: { value: 'f1' } });
    expect(document.querySelectorAll('[data-check-failed]')).toHaveLength(1);
    await fireEvent.change(sel('Tab'), { target: { value: 't3' } });
    expect(JSON.parse(localStorage.getItem('hops.checkAllLinks.view') ?? '{}')).toMatchObject({ dashboard: 'd', tab: 't3', folder: '' });
    expect(document.querySelectorAll('[data-check-failed]')).toHaveLength(1);
    await fireEvent.change(sel('Dashboard'), { target: { value: 'd2' } });
    expect(JSON.parse(localStorage.getItem('hops.checkAllLinks.view') ?? '{}')).toMatchObject({ dashboard: 'd2', tab: '', folder: '' });
    expect(Array.from(document.querySelectorAll('[data-check-failed]')).map((e) => e.getAttribute('data-check-failed'))).toEqual(['b']);
  });

  it('Delete for the ticked tiles: the ticked row\'s words, and its question says how many the filters hide', async () => {
    const { confirmModalState, closeConfirmModal } = await import('#lib/stores/confirmModal.ts');
    const { get } = await import('svelte/store');
    vi.mocked(api.getLastLinkCheck).mockResolvedValue(check({ failed: [failure('a'), { ...failure('b'), reason: 'HTTP 503', kind: 'http5' as const }] }));
    render(CheckAllLinks);
    await screen.findByText(/didn't answer/);
    // Nothing ticked: off. The rows have their own Delete, so this one's name says it is for the ticked ones.
    expect(screen.getByRole('button', { name: 'Delete the ticked tiles' })).toBeDisabled();
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Tick Tile a' }));
    expect(screen.getByRole('button', { name: 'Delete the ticked tile' }).textContent?.trim()).toBe('Delete');
    await fireEvent.change(screen.getByRole('combobox', { name: 'Reason' }), { target: { value: 'http5' } });
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Tick Tile b' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Delete 2 tiles' }));
    await vi.waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
    expect(get(confirmModalState).options!.notes?.[0]).toBe('Including 1 not shown by your filters.');
    // Deleting… only once the question is answered (it is still open here).
    expect(screen.getByRole('button', { name: 'Delete 2 tiles' }).textContent?.trim()).toBe('Delete 2 tiles');
    closeConfirmModal(false);
    await vi.waitFor(() => expect(get(confirmModalState).isOpen).toBe(false));
    expect(api.saveDashboard).not.toHaveBeenCalled();
  });

  it('every ticked tile hidden by the filters: the question says "Neither is shown" (worded as Settings › Dashboards)', async () => {
    const { confirmModalState, closeConfirmModal } = await import('#lib/stores/confirmModal.ts');
    const { get } = await import('svelte/store');
    vi.mocked(api.getLastLinkCheck).mockResolvedValue(check({ failed: [failure('a'), failure('b')] }));
    render(CheckAllLinks);
    await screen.findAllByText(/didn't answer/);
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Tick Tile a' }));
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Tick Tile b' }));
    await fireEvent.input(screen.getByPlaceholderText('Name or address…'), { target: { value: 'nothing matches this' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Delete 2 tiles' }));
    await vi.waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
    expect(get(confirmModalState).options!.notes?.[0]).toBe('Neither is shown by your filters.');
    closeConfirmModal(false);
  });

  it('unticking "Tick all shown" keeps hidden ticks, and Watch these saves them too', async () => {
    vi.mocked(api.getLastLinkCheck).mockResolvedValue(check({ failed: [failure('a'), { ...failure('b'), reason: 'HTTP 503', kind: 'http5' as const }] }));
    vi.mocked(api.saveDashboard).mockImplementation(async (_id, dashboard) => ({
      revision: 2, layout: { dashboards: [{ ...dashboard, revision: 2 }] }
    }) as unknown as Awaited<ReturnType<typeof api.saveDashboard>>);
    render(CheckAllLinks);
    await screen.findByText(/didn't answer/);
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Tick Tile a' }));
    await fireEvent.change(screen.getByRole('combobox', { name: 'Reason' }), { target: { value: 'http5' } });
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Tick all shown' }));
    expect(screen.getByRole('button', { name: 'Turn on status checks (2, 1 hidden)' })).toBeTruthy();
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Tick all shown' }));
    // b unticked; a, hidden, stays ticked.
    expect(screen.getByRole('button', { name: 'Turn on status checks (1, 1 hidden)' })).toBeTruthy();
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Tick Tile b' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Turn on status checks (2, 1 hidden)' }));
    await vi.waitFor(() => expect(api.saveDashboard).toHaveBeenCalledTimes(1));
    const kids = vi.mocked(api.saveDashboard).mock.calls[0][1].tabs[0].items as unknown as Array<{ id: string; link?: { statusCheck?: boolean } }>;
    expect(kids.find((k) => k.id === 'a')?.link?.statusCheck).toBe(true);
    expect(kids.find((k) => k.id === 'b')?.link?.statusCheck).toBe(true);
  });
});

// R3.6-IH: the same check reads whether tiles set to Inside HOPS can open there.
describe('Check all links now: tiles set to open Inside HOPS', () => {
  const inside = (over: Partial<api.LinkCheckInside>): api.LinkCheckInside => ({ checked: 0, refused: [], unknown: [], unanswered: 0, ...over });

  it('lists the tiles whose site refuses, with Locate, and those HOPS couldn\'t check, with why', async () => {
    vi.mocked(api.getLastLinkCheck).mockResolvedValue(check({
      failed: [failure('b')],
      insideHops: inside({ checked: 2, refused: [{ ...failure('a'), reason: '', kind: undefined }], unknown: [{ ...failure('c'), reason: "the site's answer couldn't be read", kind: undefined }], unanswered: 1 })
    }));
    render(CheckAllLinks);
    const refused = await screen.findByText("Won't open inside HOPS");
    const group = refused.closest('[data-inside-group]') as HTMLElement;
    expect(group.dataset.insideGroup).toBe('refused');
    expect(group.textContent).toContain('This tile is set to open Inside HOPS, but its site doesn\'t let other pages show it');
    expect(group.querySelectorAll('[data-inside-row]')).toHaveLength(1);
    expect([...group.querySelectorAll('button')].some((b) => /Locate/.test(b.textContent ?? '') || b.getAttribute('aria-label') === 'Locate')).toBe(true);
    const unknown = document.querySelector('[data-inside-group="unknown"]') as HTMLElement;
    expect(unknown.textContent).toContain("Couldn't check, because the site's answer couldn't be read.");
    expect(document.querySelector('[data-inside-summary]')?.textContent).toBe(
      "1 tile set to open Inside HOPS didn't answer (listed above), so HOPS couldn't check whether it opens there."
    );
  });

  it("a site only some browsers show (HOPS over https, the site over http) is never listed as one that won't open", async () => {
    const reason = "you opened HOPS with https:// and the site uses http://, and some browsers show a blank window unless the site uses https:// too";
    vi.mocked(api.getLastLinkCheck).mockResolvedValue(check({ insideHops: inside({ checked: 1, unknown: [{ ...failure('a'), reason }] }) }));
    render(CheckAllLinks);
    const group = (await screen.findByText("Couldn't check whether these open inside HOPS")).closest('[data-inside-group]') as HTMLElement;
    expect(group.querySelector('[data-reason]')?.textContent).toBe(`Couldn't check, because ${reason}.`);
    expect(document.body.textContent).not.toMatch(/won't open/i);
    expect(document.body.textContent).not.toContain('opens there');
  });

  it('no Inside HOPS tiles: no group and no line', async () => {
    vi.mocked(api.getLastLinkCheck).mockResolvedValue(check({ insideHops: inside({}) }));
    render(CheckAllLinks);
    await screen.findByText(/answered/);
    expect(document.querySelector('[data-inside-group]')).toBeNull();
    expect(document.querySelector('[data-inside-summary]')).toBeNull();
  });

  it('a check that stopped early is never an all-clear (review IH-6)', async () => {
    vi.mocked(api.getLastLinkCheck).mockResolvedValue(check({ state: 'stopped', checked: 2, total: 5, insideHops: inside({ checked: 2 }) }));
    render(CheckAllLinks);
    await screen.findByText(/Stopped after checking/);
    expect(document.body.textContent).not.toContain('open there');
  });

  it('a tile set to open another way since the check says so', async () => {
    vi.mocked(api.getLastLinkCheck).mockResolvedValue(check({ insideHops: inside({ checked: 1, refused: [{ ...failure('a'), notInside: true }] }) }));
    render(CheckAllLinks);
    expect((await screen.findByText(/It no longer opens Inside HOPS/)).textContent).toContain('nothing to do');
  });
});
