import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import { tick } from 'svelte';
import { writable } from 'svelte/store';

// An SSH script tile: a click runs it (through runSshScript, keyed <dashboardId>/<tileId>), it has no
// address problem to show, and while it runs it shows a spinning marker and says so to screen readers.
const r = vi.hoisted(() => ({
  run: vi.fn(async (_info: unknown) => {}),
  register: vi.fn(),
  reattach: vi.fn(async () => {}),
  runs: null as unknown as ReturnType<typeof writable<Record<string, unknown>>>,
  problem: null as unknown as ReturnType<typeof writable<{ message: string } | null>>
}));
vi.mock('$lib/helper/runs', async () => {
  const actual = await vi.importActual<typeof import('$lib/helper/runs')>('$lib/helper/runs');
  const { writable: w } = await import('svelte/store');
  r.runs = w({});
  r.problem = w(null);
  return {
    ...actual,
    runSshScript: (entry: import('$lib/types').Entry, dashboardId: string) => r.run(actual.tileInfo(entry, dashboardId)),
    scriptRuns: () => ({ runs: r.runs, reattachProblem: r.problem, register: r.register, reattach: r.reattach })
  };
});

import Entry from './Entry.svelte';
import type { Entry as EntryType } from '$lib/types';

const tile: EntryType = {
  id: 't1', type: 'sshScript', name: 'Restart Plex', action: 'restart-plex', url: '', icon: '', openMode: 'newtab', size: 'medium', order: 0
};

beforeEach(() => {
  r.run.mockClear();
  r.register.mockClear();
  r.reattach.mockClear();
  r.runs.set({});
  r.problem.set(null);
});

describe('Entry: SSH script tile', () => {
  it('a click runs it, keyed by dashboard and tile; no address problem is shown', async () => {
    const { container } = render(Entry, { entry: tile, dashboardId: 'd1' });
    await tick();
    expect(container.querySelector('.url-broken')).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: 'Run Restart Plex' }));
    expect(r.run).toHaveBeenCalledWith(expect.objectContaining({ key: 'd1/t1', action: 'restart-plex' }));
  });

  it('tells the page its name and asks, once per page, what is still running', async () => {
    render(Entry, { entry: tile, dashboardId: 'd1' });
    await tick();
    expect(r.register).toHaveBeenCalledWith(expect.objectContaining({ key: 'd1/t1', name: 'Restart Plex' }));
    expect(r.reattach).toHaveBeenCalled();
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
    r.problem.set({ message: "HOPS can't find the HOPS helper on this computer." });
    await tick();
    const badge = container.querySelector('[data-testid="script-check-failed"]');
    expect(badge?.getAttribute('title')).toContain("HOPS couldn't check whether this script is still running.");
    expect(screen.getByRole('button', { name: "Run Restart Plex (HOPS couldn't check whether it is still running)" })).toBeTruthy();
    r.runs.set({ 'd1/t1': { phase: 'running' } });
    await tick();
    expect(container.querySelector('[data-testid="script-check-failed"]')).toBeNull();
  });

  it('in the editor a click never runs it', async () => {
    render(Entry, { entry: tile, dashboardId: 'd1', editorSelected: false });
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: 'Restart Plex' }));
    expect(r.run).not.toHaveBeenCalled();
    expect(r.reattach).not.toHaveBeenCalled();
  });
});
