import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import { tick } from 'svelte';
import { writable } from 'svelte/store';

// A remote script tile: a click runs it (through runSshScript, keyed <dashboardId>/<tileId>), it has no
// address problem to show, and while it runs it shows a spinning marker and says so to screen readers.
const r = vi.hoisted(() => ({
  run: vi.fn(async (_info: unknown) => {}),
  register: vi.fn(),
  unwatch: vi.fn(),
  watchDashboard: vi.fn((_d: string) => () => {}),
  runs: null as unknown as ReturnType<typeof writable<Record<string, unknown>>>,
  problem: null as unknown as ReturnType<typeof writable<{ message: string } | null>>
}));
vi.mock('#lib/helper/runs.ts', async () => {
  const actual = await vi.importActual<typeof import('#lib/helper/runs.ts')>('#lib/helper/runs.ts');
  const { writable: w } = await import('svelte/store');
  r.runs = w({});
  r.problem = w(null);
  return {
    ...actual,
    runSshScript: (entry: import('#lib/types/index.ts').TileItem, dashboardId: string) => r.run(actual.tileInfo(entry, dashboardId)),
    scriptRuns: () => ({ runs: r.runs, reattachProblem: r.problem, register: r.register, watchDashboard: r.watchDashboard })
  };
});

// The tile's computer dot: the page's dots, with a store the tests set.
const dots = vi.hoisted(() => ({
  store: null as unknown as ReturnType<typeof writable<Record<string, unknown>>>,
  watch: vi.fn((_d: string) => () => {})
}));
vi.mock('#lib/helper/computerDots.ts', async () => {
  const actual = await vi.importActual<typeof import('#lib/helper/computerDots.ts')>('#lib/helper/computerDots.ts');
  const { writable: w } = await import('svelte/store');
  dots.store = w({});
  return { ...actual, computerDots: () => ({ dots: dots.store, watch: dots.watch, refreshAll: async () => {} }) };
});

import Entry from './Entry.svelte';
import DotHarness from './ScriptComputerDotTestHarness.svelte';
import { isAuthenticated } from '#lib/stores/auth.ts';
import { backendStatus } from '#lib/stores/backendStatus.ts';
import * as api from '#lib/utils/api.ts';
import { rememberComputerNames } from '#lib/helper/runs.ts';
import { config } from '#lib/stores/config.ts';
import { setAnimationEnv, resetDropAnimationForTests, type AnimationsMode } from '#lib/editor/drag/dropAnimation.ts';
import { SCRIPT_DONE_MS, SCRIPT_SHAKE_MS } from '#lib/editor/drag/flourishes.ts';
import type { Config } from '#lib/types/index.ts';
import type { TileItem as EntryType } from '#lib/types/index.ts';

const tile: EntryType = {
  id: 't1', kind: 'script', name: 'Restart Plex', script: { computer: 'h1', action: 'restart-plex', signedInOnly: false, showOutput: true, whenClicked: 'run' }, icon: '', size: 'medium'
};

beforeEach(() => {
  r.run.mockClear();
  r.register.mockClear();
  r.unwatch.mockClear();
  r.watchDashboard.mockReset();
  r.watchDashboard.mockImplementation(() => r.unwatch);
  r.runs.set({});
  r.problem.set(null);
  dots.store.set({});
  dots.watch.mockReset();
  dots.watch.mockImplementation(() => () => {});
  isAuthenticated.set(false);
});

// Jonathan, 2026-11-11: a remote script tile shows whether its computer is connected before anyone clicks,
// in the link tiles' status dot; never to a signed-out viewer of a signed-in-only tile.
describe('Entry: remote script tile computer dot', () => {
  const dotOf = (c: HTMLElement) => c.querySelector('[data-testid="script-dot"]') as HTMLElement | null;
  const imgOf = (c: HTMLElement) => c.querySelector('[data-testid="script-dot"] [role="img"]') as HTMLElement;

  it('green when connected, red when offline, red when not set up here; grey before the answer; the page watches the dashboard', async () => {
    const { container, unmount } = render(Entry, { entry: tile, dashboardId: 'd1' });
    await tick();
    expect(dots.watch).toHaveBeenCalledWith('d1');
    expect(dotOf(container)?.dataset.look).toBe('checking');
    expect(container.querySelector('.status-badge')).toBe(dotOf(container)); // the status dot's place and look
    dots.store.set({ d1: { tiles: { t1: { state: 'online', computer: 'h1', computerName: 'pgdev' } } } });
    await tick();
    expect(dotOf(container)?.dataset.look).toBe('online');
    expect(imgOf(container).getAttribute('title')).toBe("\"pgdev\" is connected.");
    dots.store.set({ d1: { tiles: { t1: { state: 'offline', computer: 'h1', computerName: 'pgdev' } } } });
    await tick();
    expect(dotOf(container)?.dataset.look).toBe('offline');
    expect(imgOf(container).getAttribute('title')).toBe("\"pgdev\" is offline: this tile can't run until it connects.");
    dots.store.set({ d1: { tiles: { t1: { state: 'unknown', computer: 'h1' } } } });
    await tick();
    expect(dotOf(container)?.dataset.look).toBe('offline');
    // Not signed in here: who to tell, never a set-up they can't do (Task 6.1, R5-8).
    expect(imgOf(container).getAttribute('title')).toBe("This tile can't run: the computer it runs on isn't set up for it now. Tell whoever runs this HOPS.");
    unmount();
  });

  it('a failed ask is grey and says so, never green', async () => {
    const { container } = render(Entry, { entry: tile, dashboardId: 'd1' });
    dots.store.set({ d1: { error: "HOPS couldn't be reached." } });
    await tick();
    expect(dotOf(container)?.dataset.look).toBe('unsure');
    expect(imgOf(container).getAttribute('title')).toContain("HOPS couldn't say whether this tile's computer is connected");
  });

  it('a signed-in-only tile: no dot at all while signed out, the dot once signed in', async () => {
    const gated = { ...tile, script: { ...tile.script!, signedInOnly: true } };
    dots.store.set({ d1: { tiles: { t1: { state: 'online', computer: 'h1', computerName: 'pgdev' } } } });
    const { container } = render(Entry, { entry: gated, dashboardId: 'd1' });
    await tick();
    expect(dotOf(container)).toBeNull();
    expect(container.innerHTML).not.toContain('pgdev');
    isAuthenticated.set(true);
    await tick();
    expect(dotOf(container)?.dataset.look).toBe('online');
    isAuthenticated.set(false);
    await tick();
    expect(dotOf(container)).toBeNull();
  });

  it('in the editor too, as a link tile\'s dot is; never a status check dot (even with a stray status check setting)', async () => {
    dots.store.set({ d1: { tiles: { t1: { state: 'offline', computer: 'h1', computerName: 'pgdev' } } } });
    const { container } = render(Entry, { entry: { ...tile, link: { url: 'http://x.test', statusCheck: true } } as EntryType, dashboardId: 'd1', editorSelected: false });
    await tick();
    expect(container.querySelectorAll('.status-badge')).toHaveLength(1);
    expect(dotOf(container)?.dataset.look).toBe('offline');
    expect(imgOf(container).getAttribute('title')).toBe("\"pgdev\" is offline: this tile can't run until it connects.");
    const view = render(Entry, { entry: { ...tile, link: { url: 'http://x.test', statusCheck: true } } as EntryType, dashboardId: 'd1' });
    await tick();
    expect(view.container.querySelectorAll('.status-badge')).toHaveLength(1);
    expect(dotOf(view.container)).not.toBeNull();
  });

  it('in the editor, another computer chosen and not saved yet: grey "Save the dashboard…", never the saved green or its name', async () => {
    rememberComputerNames([{ id: 'h2', name: 'nas' }]);
    dots.store.set({ d1: { tiles: { t1: { state: 'online', computer: 'h1', computerName: 'pgdev' } } } });
    const { container } = render(Entry, { entry: { ...tile, script: { ...tile.script!, computer: 'h2' } }, dashboardId: 'd1', editorSelected: false });
    await tick();
    expect(dotOf(container)?.dataset.look).toBe('unsure');
    expect(imgOf(container).getAttribute('title')).toBe("Save the dashboard to see whether \"nas\" is connected.");
    expect(container.innerHTML).not.toContain('pgdev');
  });

  it('in the editor the Save text names the computer as soon as the page learns its name (R2-N1)', async () => {
    dots.store.set({ d1: { tiles: { t1: { state: 'online', computer: 'h1', computerName: 'pgdev' } } } });
    const { container } = render(Entry, { entry: { ...tile, script: { ...tile.script!, computer: 'h7' } }, dashboardId: 'd1', editorSelected: false });
    await tick();
    expect(imgOf(container).getAttribute('title')).toBe("Save the dashboard to see whether \"h7\" is connected.");
    rememberComputerNames([{ id: 'h7', name: 'garage-pi' }]); // the tile dialog's computer list
    await tick();
    expect(imgOf(container).getAttribute('title')).toBe("Save the dashboard to see whether \"garage-pi\" is connected.");
  });

  it('in the editor, a new tile not saved yet: grey "Save the dashboard…", not "Reload the page"', async () => {
    rememberComputerNames([{ id: 'h2', name: 'nas' }]);
    dots.store.set({ d1: { tiles: {} } });
    const { container } = render(Entry, { entry: { ...tile, id: 'fresh', script: { ...tile.script!, computer: 'h2' } }, dashboardId: 'd1', editorSelected: false });
    await tick();
    expect(dotOf(container)?.dataset.look).toBe('unsure');
    expect(imgOf(container).getAttribute('title')).toBe("Save the dashboard to see whether \"nas\" is connected.");
  });

  it('a signed-in-only tile edited (a new tile object each time) keeps one watch', async () => {
    isAuthenticated.set(true);
    const gated = { ...tile, script: { ...tile.script!, signedInOnly: true } };
    const t = writable<EntryType>(gated);
    render(DotHarness, { tile: t });
    await tick();
    t.set({ ...gated, name: 'Restart Plex now' });
    await tick();
    t.set({ ...gated, name: 'Restart Plex later' });
    await tick();
    expect(dots.watch).toHaveBeenCalledTimes(1);
  });

  it('the page watches the dashboard while the tile is shown: a new dashboard swaps the watch; gone, it is given back', async () => {
    const releases = new Map<string, ReturnType<typeof vi.fn>>();
    dots.watch.mockImplementation((d: string) => {
      const rel = vi.fn();
      releases.set(d, rel);
      return rel;
    });
    const { rerender, unmount } = render(Entry, { entry: tile, dashboardId: 'd1' });
    await tick();
    expect(dots.watch).toHaveBeenCalledWith('d1');
    await rerender({ entry: tile, dashboardId: 'd2' });
    await tick();
    expect(releases.get('d1')).toHaveBeenCalledTimes(1);
    expect(dots.watch).toHaveBeenLastCalledWith('d2');
    unmount();
    expect(releases.get('d2')).toHaveBeenCalledTimes(1);
  });

  it('a signed-in-only tile while signed out doesn\'t even ask; signed in, it does', async () => {
    render(Entry, { entry: { ...tile, script: { ...tile.script!, signedInOnly: true } }, dashboardId: 'd1' });
    await tick();
    expect(dots.watch).not.toHaveBeenCalled();
    isAuthenticated.set(true);
    await tick();
    expect(dots.watch).toHaveBeenCalledWith('d1');
  });

  it('HOPS unreachable: the grey cloud, never the last green', async () => {
    dots.store.set({ d1: { tiles: { t1: { state: 'online', computer: 'h1', computerName: 'pgdev' } } } });
    const { container } = render(Entry, { entry: tile, dashboardId: 'd1' });
    const probe = vi.spyOn(api, 'getBackendVersion').mockRejectedValue(new TypeError('Failed to fetch'));
    await backendStatus.check();
    await tick();
    try {
      expect(dotOf(container)?.dataset.look).toBe('unsure');
      expect(imgOf(container).getAttribute('aria-label')).toBe("Not known: the HOPS server can't be reached");
      expect(imgOf(container).classList.contains('online')).toBe(false);
    } finally {
      probe.mockRestore();
      backendStatus.reset();
    }
  });
});

describe('Entry: remote script tile', () => {
  it('a click runs it, keyed by dashboard and tile; no address problem is shown', async () => {
    const { container } = render(Entry, { entry: tile, dashboardId: 'd1' });
    await tick();
    expect(container.querySelector('.url-broken')).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: 'Run Restart Plex' }));
    expect(r.run).toHaveBeenCalledWith(expect.objectContaining({ key: 'd1/t1', action: 'restart-plex' }));
  });

  it('tells the page what it is, and has the page watch its dashboard while it is shown (and gives it back)', async () => {
    const { rerender, unmount } = render(Entry, { entry: tile, dashboardId: 'd1' });
    await tick();
    expect(r.register).toHaveBeenCalledWith(expect.objectContaining({ key: 'd1/t1', name: 'Restart Plex', signedInOnly: false }));
    expect(r.watchDashboard).toHaveBeenCalledWith('d1');
    await rerender({ entry: { ...tile, name: 'Restart Plex now' }, dashboardId: 'd1' });
    await tick();
    expect(r.register).toHaveBeenLastCalledWith(expect.objectContaining({ name: 'Restart Plex now' }));
    expect(r.watchDashboard).toHaveBeenLastCalledWith('d1');
    unmount();
    // Every watch is given back (the page's runs keep one look going per dashboard, however often a
    // tile re-subscribes).
    expect(r.unwatch).toHaveBeenCalledTimes(r.watchDashboard.mock.calls.length);
  });

  it('running: the spinning marker, and the label says it runs', async () => {
    const { container } = render(Entry, { entry: tile, dashboardId: 'd1' });
    r.runs.set({ 'd1/t1': { phase: 'running' } });
    await tick();
    expect(container.querySelector('[data-testid="script-running"]')).not.toBeNull();
    expect(screen.getByRole('button', { name: 'Restart Plex: running. Show its output' })).toBeTruthy();
    r.runs.set({ 'd1/t1': { phase: 'ended' } });
    await tick();
    expect(container.querySelector('[data-testid="script-running"]')).toBeNull();
  });

  it("couldn't check what is still running: a quiet marker and a label that says so; gone while it runs", async () => {
    const { container } = render(Entry, { entry: tile, dashboardId: 'd1' });
    r.problem.set({ message: "HOPS couldn't be reached. Check the connection to HOPS, then try again." });
    await tick();
    const badge = container.querySelector('[data-testid="script-check-failed"]');
    expect(badge?.getAttribute('title')).toContain("HOPS couldn't check whether this script is still running.");
    expect(screen.getByRole('button', { name: "Run Restart Plex (HOPS couldn't check whether it is still running)" })).toBeTruthy();
    r.runs.set({ 'd1/t1': { phase: 'running' } });
    await tick();
    expect(container.querySelector('[data-testid="script-check-failed"]')).toBeNull();
  });

  it('a run whose output HOPS refuses to this page: a quiet marker with the reason, and the label says so', async () => {
    const { container } = render(Entry, { entry: tile, dashboardId: 'd1' });
    r.runs.set({ 'd1/t1': { phase: 'lost', refused: true, error: { message: 'Too many run outputs are open from here at once. Close some and try again.' } } });
    await tick();
    const badge = container.querySelector('[data-testid="script-output-refused"]');
    expect(badge?.getAttribute('title')).toBe("Running, but its output can't be shown here now. Too many run outputs are open from here at once. Close some and try again.");
    expect(screen.getByRole('button', { name: /^Restart Plex: running, but its output can't be shown here now\./ })).toBeTruthy();
    r.runs.set({ 'd1/t1': { phase: 'lost', error: { message: 'x' } } });
    await tick();
    expect(container.querySelector('[data-testid="script-output-refused"]')).toBeNull();
  });

  it('in the editor a click never runs it', async () => {
    render(Entry, { entry: tile, dashboardId: 'd1', editorSelected: false });
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: 'Restart Plex' }));
    expect(r.run).not.toHaveBeenCalled();
    expect(r.watchDashboard).not.toHaveBeenCalled();
  });
});

// The run on the tile itself (flourish 12): a ring while it runs; at its end a closing ring and a tick
// (finished), or a shake and a red edge (failed); stopped by you just ends. Never on first load, never
// under reduced motion, and the label gains the state either way.
describe('Entry: remote script tile shows its run', () => {
  type Call = { el: Element; frames: Keyframe[]; opts: KeyframeAnimationOptions; anim: { onfinish: (() => void) | null; oncancel: (() => void) | null; cancel(): void } };
  let calls: Call[] = [];
  let reduced = false;

  function setup(mode: AnimationsMode = 'on') {
    config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ id: 'd1', name: 'Home', path: '/home', position: 0, revision: 1, adminOnly: false, tabs: [], display: { animatedFolderBackgrounds: false, animations: mode } }] } as unknown as Config);
    setAnimationEnv({
      reducedMotion: () => reduced,
      raf: (cb) => { cb(0); return 0; },
      animate: (el, frames, opts) => {
        const anim = { onfinish: null as (() => void) | null, oncancel: null as (() => void) | null, cancel() { this.oncancel?.(); } };
        calls.push({ el, frames, opts, anim });
        return anim as unknown as Animation;
      }
    });
  }
  beforeEach(() => {
    resetDropAnimationForTests();
    calls = [];
    reduced = false;
  });

  const ring = (c: Element) => c.querySelector('[data-testid="script-ring"]');
  const finishAll = () => calls.forEach((c) => c.anim.onfinish?.());

  // The computer dot pulses as a link tile's status dot does: never on first load, on each change of
  // connected / not, only when the Animations setting allows motion.
  it.each([
    ['on', false, 2],
    ['on', true, 0],
    ['off', false, 0]
  ] as const)('computer dot, Animations %s, reduced motion %s: %i pulses', async (mode, reducedMotion, want) => {
    setup(mode);
    reduced = reducedMotion;
    const { container } = render(Entry, { entry: tile, dashboardId: 'd1' });
    await tick();
    const set = (state: string) => dots.store.set({ d1: { tiles: { t1: { state, computer: 'h1', computerName: 'pgdev' } } } });
    set('online');
    await tick();
    set('online');
    await tick();
    set('offline');
    await tick();
    set('online');
    await tick();
    const pulses = calls.filter((c) => c.el === container.querySelector('[data-testid="script-dot"]'));
    expect(pulses).toHaveLength(want);
  });

  // "Checking" turns only while motion is allowed.
  it.each([
    ['on', false, true],
    ['on', true, false],
    ['off', false, false]
  ] as const)('computer dot checking, Animations %s, reduced motion %s: spins %s', async (mode, reducedMotion, spins) => {
    setup(mode);
    reduced = reducedMotion;
    const { container } = render(Entry, { entry: tile, dashboardId: 'd1' });
    await tick();
    const ind = container.querySelector('[data-testid="script-dot"] [role="img"]');
    expect(ind?.classList.contains('spin')).toBe(spins);
  });

  it('computer dot: connected, then "couldn\'t say", then offline still pulses (a grey dot is no result)', async () => {
    setup('on');
    const { container } = render(Entry, { entry: tile, dashboardId: 'd1' });
    await tick();
    dots.store.set({ d1: { tiles: { t1: { state: 'online', computer: 'h1', computerName: 'pgdev' } } } });
    await tick();
    dots.store.set({ d1: { error: 'timed out' } });
    await tick();
    dots.store.set({ d1: { tiles: { t1: { state: 'offline', computer: 'h1', computerName: 'pgdev' } } } });
    await tick();
    const pulses = calls.filter((c) => c.el === container.querySelector('[data-testid="script-dot"]'));
    expect(pulses).toHaveLength(1);
  });

  it('running: a spinning ring over the icon; finished: the ring closes and a tick shows, then both go; the label says finished', async () => {
    setup();
    const { container } = render(Entry, { entry: tile, dashboardId: 'd1' });
    r.runs.set({ 'd1/t1': { phase: 'running' } });
    await tick();
    expect(ring(container)?.getAttribute('data-look')).toBe('running');
    // Over the tile's icon, spinning; it is the running marker (the corner badge is for no motion).
    expect(ring(container)?.parentElement?.classList.contains('icon')).toBe(true);
    expect(ring(container)?.querySelector('svg')?.classList.contains('running')).toBe(true);
    expect(container.querySelector('[data-testid="script-running"]')?.tagName.toLowerCase()).toBe('svg');
    expect(container.querySelector('.run-badge')).toBeNull();
    r.runs.set({ 'd1/t1': { phase: 'ended', end: { status: 'finished', durationMs: 5 } } });
    await tick();
    await tick();
    expect(ring(container)?.getAttribute('data-look')).toBe('finished');
    expect(ring(container)?.querySelector('svg')?.classList.contains('running')).toBe(false); // the spin stops the moment the run ends
    const tickEl = container.querySelector('[data-testid="script-tick"]');
    expect(tickEl).not.toBeNull();
    expect(calls.map((c) => c.el)).toEqual([container.querySelector('[data-testid="script-ring"] circle'), tickEl]);
    expect(calls.every((c) => c.opts.duration === SCRIPT_DONE_MS)).toBe(true);
    expect(screen.getByRole('button', { name: 'Run Restart Plex. Last run finished' })).toBeTruthy();
    finishAll();
    await tick();
    expect(ring(container)).toBeNull();
    expect(container.querySelector('[data-testid="script-tick"]')).toBeNull();
  });

  for (const end of [{ phase: 'ended', end: { status: 'failed', exitCode: 3, durationMs: 5 } }, { phase: 'ended', end: { status: 'timed-out', durationMs: 5 } }, { phase: 'ended', end: { status: 'lost', durationMs: 5 } }, { phase: 'lost', error: { message: 'x' } }]) {
    it(`failed (${end.end?.status ?? end.phase}): a short shake and a red edge flash; no tick; the label says failed`, async () => {
      setup();
      const { container } = render(Entry, { entry: tile, dashboardId: 'd1' });
      r.runs.set({ 'd1/t1': { phase: 'running' } });
      await tick();
      r.runs.set({ 'd1/t1': end });
      await tick();
      await tick();
      expect(ring(container)?.getAttribute('data-look')).toBe('failed');
      expect(container.querySelector('[data-testid="script-tick"]')).toBeNull();
      const shake = calls.find((c) => c.el === container.querySelector('button.entry'));
      expect(shake?.opts.duration).toBe(SCRIPT_SHAKE_MS);
      expect(shake?.frames.some((f) => String(f.transform).startsWith('translateX(-'))).toBe(true);
      expect(calls.some((c) => c.el === container.querySelector('[data-testid="script-ring"] circle'))).toBe(true);
      if (end.phase === 'ended') expect(screen.getByRole('button', { name: 'Run Restart Plex. Last run failed' })).toBeTruthy();
      finishAll();
      await tick();
      expect(ring(container)).toBeNull();
    });
  }

  it('a remote script tile with No icon: the ring sits in the middle of the tile', async () => {
    setup();
    const { container } = render(Entry, { entry: { ...tile, icon: 'none' }, dashboardId: 'd1' });
    r.runs.set({ 'd1/t1': { phase: 'running' } });
    await tick();
    expect(ring(container)?.parentElement?.classList.contains('run-centre')).toBe(true);
  });

  it('stopped by you: the ring just goes, nothing plays', async () => {
    setup();
    const { container } = render(Entry, { entry: tile, dashboardId: 'd1' });
    r.runs.set({ 'd1/t1': { phase: 'running' } });
    await tick();
    r.runs.set({ 'd1/t1': { phase: 'ended', end: { status: 'stopped', durationMs: 5 } } });
    await tick();
    await tick();
    expect(ring(container)).toBeNull();
    expect(calls).toEqual([]);
    expect(screen.getByRole('button', { name: 'Run Restart Plex' })).toBeTruthy();
  });

  it('not on first load: a run already ended when the tile is drawn shows no flourish (the label still says it)', async () => {
    setup();
    r.runs.set({ 'd1/t1': { phase: 'ended', end: { status: 'failed', durationMs: 5 } } });
    const { container } = render(Entry, { entry: tile, dashboardId: 'd1' });
    await tick();
    await tick();
    expect(ring(container)).toBeNull();
    expect(calls).toEqual([]);
    expect(screen.getByRole('button', { name: 'Run Restart Plex. Last run failed' })).toBeTruthy();
  });

  for (const [why, go] of [['reduced motion', () => { reduced = true; setup('on'); }], ['Animations Off', () => setup('off')]] as const) {
    it(`${why}: no ring and no flourish; the label and the running marker still say it`, async () => {
      go();
      const { container } = render(Entry, { entry: tile, dashboardId: 'd1' });
      r.runs.set({ 'd1/t1': { phase: 'running' } });
      await tick();
      expect(ring(container)).toBeNull();
      expect(container.querySelector('[data-testid="script-running"]')).not.toBeNull();
      r.runs.set({ 'd1/t1': { phase: 'ended', end: { status: 'finished', durationMs: 5 } } });
      await tick();
      await tick();
      expect(ring(container)).toBeNull();
      expect(calls).toEqual([]);
      expect(screen.getByRole('button', { name: 'Run Restart Plex. Last run finished' })).toBeTruthy();
    });
  }

  // Never silent: a failed run shows on the tile itself as a still red edge, with or without motion,
  // until the next run starts. Stopped by you and finished show none.
  const edge = (c: Element) => c.querySelector('[data-testid="script-failed"]');
  for (const [why, go] of [['animations on', () => setup('on')], ['reduced motion', () => { reduced = true; setup('on'); }], ['Animations Off', () => setup('off')]] as const) {
    it(`${why}: a failed run leaves a still red edge until the next run starts`, async () => {
      go();
      const { container } = render(Entry, { entry: tile, dashboardId: 'd1' });
      r.runs.set({ 'd1/t1': { phase: 'running' } });
      await tick();
      expect(edge(container)).toBeNull();
      r.runs.set({ 'd1/t1': { phase: 'ended', end: { status: 'timed-out', durationMs: 5 } } });
      await tick();
      await tick();
      expect(edge(container)).not.toBeNull();
      finishAll(); // the shake and flash (when they play) end; the edge stays
      await tick();
      expect(edge(container)).not.toBeNull();
      r.runs.set({ 'd1/t1': { phase: 'starting' } });
      await tick();
      expect(edge(container)).toBeNull();
    });
  }

  it('finished, stopped by you, or no run: no red edge; a failed run found on load shows it; never in the editor', async () => {
    setup('off');
    const { container, rerender } = render(Entry, { entry: tile, dashboardId: 'd1' });
    for (const end of [undefined, { phase: 'ended', end: { status: 'finished', durationMs: 5 } }, { phase: 'ended', end: { status: 'stopped', durationMs: 5 } }]) {
      r.runs.set(end ? { 'd1/t1': end } : {});
      await tick();
      expect(edge(container)).toBeNull();
    }
    r.runs.set({ 'd1/t1': { phase: 'ended', end: { status: 'lost', durationMs: 5 } } });
    await tick();
    expect(edge(container)).not.toBeNull();
    await rerender({ entry: tile, dashboardId: 'd1', editorSelected: false });
    await tick();
    expect(edge(container)).toBeNull();
  });

  it('no element.animate in this browser: nothing breaks and the ring goes', async () => {
    setup();
    setAnimationEnv({ animate: () => null });
    const { container } = render(Entry, { entry: tile, dashboardId: 'd1' });
    r.runs.set({ 'd1/t1': { phase: 'running' } });
    await tick();
    r.runs.set({ 'd1/t1': { phase: 'ended', end: { status: 'finished', durationMs: 5 } } });
    await tick();
    await tick();
    expect(ring(container)).toBeNull();
  });
});
