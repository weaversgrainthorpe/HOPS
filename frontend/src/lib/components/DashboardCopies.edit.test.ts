import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { render, cleanup, waitFor, screen } from '@testing-library/svelte';
import { tick } from 'svelte';
import { get } from 'svelte/store';

vi.mock('$app/stores', async () => {
  const { writable } = await import('svelte/store');
  const page = writable({ url: new URL('http://localhost/'), params: {}, route: { id: '/' }, status: 200, error: null, data: {}, form: undefined });
  return { page, navigating: writable(null), updated: writable(false) };
});

import Dashboard from './Dashboard.svelte';
import { config } from '$lib/stores/config';
import { editMode } from '$lib/stores/editMode';
import { isAuthenticated } from '$lib/stores/auth';
import { revealRequest } from '$lib/stores/reveal';
import { resetFolderViewsForTests } from '$lib/stores/folderView';
import { resetOpenInPlaceForTests } from '$lib/stores/openInPlace';
import { toast } from '$lib/stores/toast';
import { begin, resetEditSessionForTests, session } from '$lib/stores/editSession';
import { addNode, blankFolder, blankTile, duplicate, moveOrCopyTo } from '$lib/editor/editorActions';
import { copySelection, pasteInto } from '$lib/stores/nodeClipboard';
import { copyPlace, newItemWords } from '$lib/editor/showCopies';
import { addHandedTile } from '$lib/utils/editPresence';
import { duplicateTabs } from '$lib/editor/tabActions';
import type { TreeDashboard } from '$lib/types/layout';

// Task 31: after Duplicate or Paste, the new copy is shown: focused, marked briefly; a copy in a
// closed folder marks that folder; one on another tab gets a message with Show.

class FakeRO {
  cb: ResizeObserverCallback;
  constructor(cb: ResizeObserverCallback) { this.cb = cb; }
  observe(el: Element) {
    this.cb([{ target: el, contentRect: { width: 1440 } } as unknown as ResizeObserverEntry], this as unknown as ResizeObserver);
  }
  unobserve() {}
  disconnect() {}
}

const entry = (id: string, name: string) => ({ id, name, link: { url: 'http://x.invalid', openMode: 'newtab' as const, statusCheck: false }, icon: '', size: 'medium' as const });
const tile = (id: string, name: string, x = 0, y = 0): any => ({ kind: 'link', ...entry(id, name), placement: { x, y } });
const folder = (id: string, name: string, children: any[], open = true): any => ({
  kind: 'folder', id, name, folder: { open, contentSize: 'medium', items: children.map(({ placement: _p, ...c }) => c), showTitle: true, stopsStatusChecks: false }, size: 'medium', placement: { x: 0, y: 4, w: 16, h: 12 }
});

const d1: TreeDashboard = { adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
  id: 'd1', name: 'Home', path: '/home', position: 0, revision: 1,
  tabs: [
    { id: 't1', name: 'Main', stopsStatusChecks: false, items: [tile('m1', 'MainTile'), folder('box', 'Box', [tile('in1', 'Inside')], false)] },
    { id: 't2', name: 'Grid', stopsStatusChecks: false, items: [tile('s1', 'SecondTile')] }
  ]
};

const draft = () => get(session)!.draft;
const cell = (c: HTMLElement, id: string) => c.querySelector(`.tab-canvas [data-node-id="${id}"]`) as HTMLElement | null;
const newIn = (before: Set<string>) => {
  const out: string[] = [];
  const walk = (ns: any[]) => ns.forEach((n) => { if (!before.has(n.id)) out.push(n.id); if (n.kind === 'folder') walk(n.folder.items); });
  draft().tabs.forEach((t) => walk(t.items));
  return out;
};
const idsNow = () => new Set(newIn(new Set()));

beforeEach(() => {
  resetEditSessionForTests();
  vi.stubGlobal('ResizeObserver', FakeRO);
  vi.stubGlobal('fetch', vi.fn(() => Promise.reject(new Error('no network in tests'))));
  localStorage.clear();
  resetFolderViewsForTests();
  resetOpenInPlaceForTests();
  isAuthenticated.set(true);
  config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [d1] });
  toast.clear();
  revealRequest.set(null);
  begin('d1');
  editMode.set(true);
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  editMode.set(false);
  isAuthenticated.set(false);
  config.set(null);
  revealRequest.set(null);
});

describe('copyPlace', () => {
  it('a copy inside a minimised folder is seen as that folder; one on the tab as itself', () => {
    expect(copyPlace(d1, 'in1')).toEqual({ tabId: 't1', folderIds: [], targetId: 'box', isCopy: false });
    expect(copyPlace(d1, 'm1')).toEqual({ tabId: 't1', folderIds: [], targetId: 'm1', isCopy: true });
    const open = { ...d1, tabs: [{ ...d1.tabs[0], items: [folder('box', 'Box', [tile('in1', 'Inside')])] }] };
    expect(copyPlace(open, 'in1')).toEqual({ tabId: 't1', folderIds: ['box'], targetId: 'in1', isCopy: true });
  });
});

describe('after Duplicate or Paste the new copy is shown', () => {
  it('Duplicate: the copy is focused (its tick box) and marked briefly, then the mark goes', async () => {
    const { container } = render(Dashboard, { dashboard: d1 });
    await waitFor(() => expect(cell(container, 'm1')).not.toBeNull());
    const copyId = duplicate('m1')!;
    expect(copyId).toBeTruthy();
    await waitFor(() => expect(cell(container, copyId)?.getAttribute('data-copy-hit')).toBeTruthy());
    expect(cell(container, copyId)!.contains(document.activeElement)).toBe(true);
    expect(document.activeElement?.hasAttribute('data-tick-box')).toBe(true);
    await waitFor(() => expect(cell(container, copyId)?.hasAttribute('data-copy-hit')).toBe(false), { timeout: 3000 });
    expect(get(toast).filter((t) => t.type === 'error')).toEqual([]);
  });

  it('re-review M-a: a second Duplicate while the first one is still being shown marks both copies', async () => {
    const { container } = render(Dashboard, { dashboard: d1 });
    await waitFor(() => expect(cell(container, 'm1')).not.toBeNull());
    const first = duplicate('m1')!;
    await tick(); // the first reveal has started and is waiting for its copy to settle
    const second = duplicate('m1')!;
    expect(second).not.toBe(first);
    await waitFor(() => {
      expect(cell(container, first)?.getAttribute('data-copy-hit')).toBeTruthy();
      expect(cell(container, second)?.getAttribute('data-copy-hit')).toBeTruthy();
    });
    // The newer copy is the one focused.
    expect(cell(container, second)!.contains(document.activeElement)).toBe(true);
  });

  it('Paste into a minimised folder marks the folder, and opens nothing', async () => {
    const { container } = render(Dashboard, { dashboard: d1 });
    await waitFor(() => expect(cell(container, 'box')).not.toBeNull());
    const before = idsNow();
    copySelection(['m1']);
    expect(await pasteInto({ tabId: 't1', folderId: 'box' })).toBe(true);
    expect(newIn(before)).toHaveLength(1);
    await waitFor(() => expect(cell(container, 'box')?.getAttribute('data-copy-hit')).toBeTruthy());
    expect((draft().tabs[0].items.find((n) => n.id === 'box') as any).folder.open).toBe(false);
  });

  it('Copy to another tab: the tab stays, and a message with Show switches to it and marks the copy', async () => {
    const { container } = render(Dashboard, { dashboard: d1 });
    await waitFor(() => expect(cell(container, 'm1')).not.toBeNull());
    const before = idsNow();
    expect(moveOrCopyTo(['m1'], { tabId: 't2' }, 'copy')).toBe(true);
    const [copyId] = newIn(before);
    const msg = await waitFor(() => {
      const t = get(toast).find((x) => x.action?.label === 'Show');
      expect(t).toBeTruthy();
      return t!;
    });
    expect(msg.message).toMatch(/on the tab "Grid"/);
    expect(screen.getByRole('tab', { name: 'Switch to Main tab' }).getAttribute('aria-selected')).toBe('true');
    msg.action!.onClick();
    await waitFor(() => expect(screen.getByRole('tab', { name: 'Switch to Grid tab' }).getAttribute('aria-selected')).toBe('true'));
    await waitFor(() => expect(cell(container, copyId)?.getAttribute('data-copy-hit')).toBeTruthy());
  });

  it('tab Duplicate: the copy is shown, its tab focused and marked', async () => {
    render(Dashboard, { dashboard: d1 });
    await tick();
    const [copy] = duplicateTabs(['t2']);
    const btn = () => document.querySelector(`[data-tab-button="${copy}"]`) as HTMLElement | null;
    await waitFor(() => expect(btn()?.getAttribute('aria-selected')).toBe('true'));
    await waitFor(() => expect(btn()?.getAttribute('data-copy-hit')).toBeTruthy());
    expect(document.activeElement).toBe(btn());
  });
});

describe('a new tile or folder is shown where it lands, as a copy is (owner, 2026-12-03)', () => {
  /** Every reveal asked for from now on (the Dashboard takes each one at once). */
  function revealsAsked() {
    const asked: string[] = [];
    const stop = revealRequest.subscribe((r) => { if (r) asked.push(r.tileId); });
    return { asked, stop };
  }

  it('Add tile: the new tile is focused (its tick box) and marked briefly', async () => {
    const { container } = render(Dashboard, { dashboard: d1 });
    await waitFor(() => expect(cell(container, 'm1')).not.toBeNull());
    const r = revealsAsked();
    const id = addNode({ ...blankTile(), name: 'Fresh', link: { url: 'https://fresh.example.lan', statusCheck: false } }, { tabId: 't1' })!;
    r.stop();
    expect(id).toBeTruthy();
    expect(r.asked).toEqual([id]);
    await waitFor(() => expect(cell(container, id)?.getAttribute('data-copy-hit')).toBeTruthy());
    expect(cell(container, id)!.contains(document.activeElement)).toBe(true);
    expect(document.activeElement?.hasAttribute('data-tick-box')).toBe(true);
    expect(get(toast).filter((t) => t.type === 'error')).toEqual([]);
  });

  it('Add folder: the new folder is shown the same way', async () => {
    const { container } = render(Dashboard, { dashboard: d1 });
    await waitFor(() => expect(cell(container, 'm1')).not.toBeNull());
    const r = revealsAsked();
    const id = addNode({ ...blankFolder(), name: 'Shelf' }, { tabId: 't1' })!;
    r.stop();
    expect(r.asked).toEqual([id]);
    await waitFor(() => expect(cell(container, id)?.getAttribute('data-copy-hit')).toBeTruthy());
    expect(cell(container, id)!.contains(document.activeElement)).toBe(true);
  });

  it('the messages name what was added: a tile, a note or a folder, never "copy"', () => {
    expect(newItemWords('link')).toEqual({ what: 'The new tile', called: 'the new tile', made: 'The tile was added' });
    expect(newItemWords('script')).toEqual({ what: 'The new tile', called: 'the new tile', made: 'The tile was added' });
    expect(newItemWords('note')).toEqual({ what: 'The new note', called: 'the new note', made: 'The note was added' });
    expect(newItemWords('folder')).toEqual({ what: 'The new folder', called: 'the new folder', made: 'The folder was added' });
  });

  it('a refused Add shows nothing: no reveal is asked for, and the refusal says why', async () => {
    const { container } = render(Dashboard, { dashboard: d1 });
    await waitFor(() => expect(cell(container, 'm1')).not.toBeNull());
    const r = revealsAsked();
    expect(addNode({ ...blankTile(), name: 'No address', link: { url: 'not an address', statusCheck: false } }, { tabId: 't1' })).toBeNull();
    r.stop();
    expect(r.asked).toEqual([]);
    expect(get(toast).some((t) => t.type === 'error' && /URL can't be used/.test(t.message))).toBe(true);
    expect(container.querySelector('[data-copy-hit]')).toBeNull();
  });

  it('a new tile added to another tab: the tab stays, and a message names the new tile, with Show', async () => {
    const { container } = render(Dashboard, { dashboard: d1 });
    await waitFor(() => expect(cell(container, 'm1')).not.toBeNull());
    const id = addNode({ ...blankTile(), name: 'Away', link: { url: 'https://away.example.lan', statusCheck: false } }, { tabId: 't2' })!;
    const msg = await waitFor(() => {
      const t = get(toast).find((x) => x.action?.label === 'Show');
      expect(t).toBeTruthy();
      return t!;
    });
    expect(msg.message).toBe('The new tile is on the tab "Grid". Choose Show to go there.');
    msg.action!.onClick();
    await waitFor(() => expect(cell(container, id)?.getAttribute('data-copy-hit')).toBeTruthy());
  });
});

// Tenet 12: a tile handed over by Add to HOPS in another browser tab is shown the same way as one added here.
describe('a tile added from Add to HOPS in another browser tab is shown the same way', () => {
  const handed = (name: string) => ({ kind: 'link' as const, id: '', name, icon: '', size: 'medium' as const, link: { url: `https://${name.toLowerCase()}.example.lan`, statusCheck: false } });

  it('on the tab in view: focused (its tick box) and marked; its own message says it came from Add to HOPS', async () => {
    const { container } = render(Dashboard, { dashboard: d1 });
    await waitFor(() => expect(cell(container, 'm1')).not.toBeNull());
    const before = idsNow();
    expect(addHandedTile('d1', handed('Handed') as never, { tabId: 't1' })).toBe(true);
    const [id] = newIn(before);
    await waitFor(() => expect(cell(container, id)?.getAttribute('data-copy-hit')).toBeTruthy());
    expect(cell(container, id)!.contains(document.activeElement)).toBe(true);
    expect(document.activeElement?.hasAttribute('data-tick-box')).toBe(true);
    expect(get(toast).map((t) => t.message)).toEqual(['Added "Handed" from Add to HOPS — save to keep it.']);
  });

  it("its icon entry (one of yours, saved by Add to HOPS) is added to the draft's icons as sent", async () => {
    render(Dashboard, { dashboard: d1 });
    await waitFor(() => expect(get(session)).toBeTruthy());
    const entry = { ref: 'yours:7', name: 'Plain box', address: '/pictures/7.png' };
    expect(addHandedTile('d1', { ...handed('Boxed'), icon: 'yours:7' } as never, { tabId: 't1' }, [entry] as never)).toBe(true);
    expect(get(session)!.draft.icons).toContainEqual(entry);
  });

  it('on another tab: the tab stays, and a message names the new tile, with Show', async () => {
    const { container } = render(Dashboard, { dashboard: d1 });
    await waitFor(() => expect(cell(container, 'm1')).not.toBeNull());
    const before = idsNow();
    expect(addHandedTile('d1', handed('Away') as never, { tabId: 't2' })).toBe(true);
    const [id] = newIn(before);
    const msg = await waitFor(() => {
      const t = get(toast).find((x) => x.action?.label === 'Show');
      expect(t).toBeTruthy();
      return t!;
    });
    expect(msg.message).toBe('The new tile is on the tab "Grid". Choose Show to go there.');
    msg.action!.onClick();
    await waitFor(() => expect(cell(container, id)?.getAttribute('data-copy-hit')).toBeTruthy());
  });
});

