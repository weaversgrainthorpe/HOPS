import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { render, screen } from '@testing-library/svelte';
import { tick } from 'svelte';
import TabCanvas from './TabCanvas.svelte';
import { layoutStale } from '$lib/stores/config';
import { editMode } from '$lib/stores/editMode';
import type { LayoutDashboard, LayoutTab } from '$lib/types/layout';
import { get } from 'svelte/store';
import { toast } from '$lib/stores/toast';
import { VIEW_DIFFERS_NOTE, resetFolderViewsForTests, setFolderView } from '$lib/stores/folderView';

let width = 1440;
class FakeRO {
  cb: ResizeObserverCallback;
  constructor(cb: ResizeObserverCallback) { this.cb = cb; }
  observe(el: Element) {
    this.cb([{ target: el, contentRect: { width } } as unknown as ResizeObserverEntry], this as unknown as ResizeObserver);
  }
  unobserve() {}
  disconnect() {}
}

function tile(id: string, name: string, x: number, y: number, w = 1, h = 1): any {
  return { kind: 'tile', id, name, url: 'http://x.test', icon: '', openMode: 'newtab', size: 'medium', order: 0, placement: { x, y, w, h } };
}
/** A folder's child (no placement). */
function kid(id: string, name: string, extra: any = {}): any {
  return { kind: 'tile', id, name, url: 'http://x.test', icon: '', openMode: 'newtab', size: 'medium', order: 0, ...extra };
}
function folder(id: string, name: string, x: number, y: number, w: number, h: number, children: any[], extra: any = {}): any {
  return {
    kind: 'folder', id, name, display: 'expanded', size: 'medium', contentSize: 'medium',
    placement: { x, y, w, h }, content: { children }, ...extra
  };
}
/** A sub-folder (no placement). */
function sub(id: string, name: string, children: any[]): any {
  return { kind: 'folder', id, name, display: 'expanded', size: 'medium', contentSize: 'medium', content: { children } };
}
/**
 * The fixtures' tab placements are written in 3.1's 24-column cells; mk doubles them in place onto the
 * 48-column grid, as 3.2 converts every 3.1 layout (so each case also checks a converted layout).
 */
function mk(children: any[]): { dash: LayoutDashboard; tab: LayoutTab } {
  for (const c of children) {
    const pl = c?.placement;
    if (pl && typeof pl === 'object' && !pl.__doubled) {
      for (const k of ['x', 'y', 'w', 'h']) if (typeof pl[k] === 'number') pl[k] *= 2;
      Object.defineProperty(pl, '__doubled', { value: true, enumerable: false });
    }
  }
  const tab: LayoutTab = { id: 't1', name: 'Main', root: { columns: 48, children } };
  const dash: LayoutDashboard = { id: 'd1', name: 'Home', path: '/home', revision: 1, tabs: [tab] };
  return { dash, tab };
}

beforeEach(() => {
  width = 1440;
  vi.stubGlobal('ResizeObserver', FakeRO);
});
afterEach(() => { vi.unstubAllGlobals(); vi.restoreAllMocks(); });

describe('TabCanvas', () => {
  it('renders the migrated v2_basic dashboard as folders and tiles at 1440px', async () => {
    const { dash, tab } = mk([
      folder('g1', 'Full', 0, 0, 24, 8, [kid('e1', 'Alpha'), kid('e2', 'Bravo'), kid('e3', 'Charlie')]),
      folder('g2', 'Half1', 0, 8, 12, 6, [kid('e4', 'Delta')])
    ]);
    const { container } = render(TabCanvas, { dashboard: dash, tab });
    await tick();
    for (const n of ['Full', 'Alpha', 'Bravo', 'Charlie', 'Half1', 'Delta']) {
      expect(screen.getByText(n)).toBeInTheDocument();
    }
    const region = container.querySelector('[data-node-id="g1"]') as HTMLElement;
    expect(region.getAttribute('style')).toContain('grid-column: 1 / span 48');
  });

  it('places a root tile at its cell', async () => {
    const { dash, tab } = mk([tile('e1', 'Solo', 4, 2, 2, 2)]);
    const { container } = render(TabCanvas, { dashboard: dash, tab });
    await tick();
    const el = container.querySelector('[data-node-id="e1"]') as HTMLElement;
    expect(el.getAttribute('style')).toContain('grid-column: 9 / span 4');
    expect(el.getAttribute('style')).toContain('grid-row: 5 / span 4');
  });

  it('a sub-folder shows in its parent as its minimised tile, whatever its saved display', async () => {
    const { dash, tab } = mk([
      folder('f1', 'Level1', 0, 0, 24, 16, [
        sub('f2', 'Level2', [sub('f3', 'Level3', [kid('deep', 'DeepTile')])])
      ])
    ]);
    const { container } = render(TabCanvas, { dashboard: dash, tab });
    await tick();
    expect(screen.getByText('Level1')).toBeInTheDocument();
    expect(screen.getByText('Level2')).toBeInTheDocument();
    expect(container.querySelector('[data-node-id="f2"]')!.classList.contains('collapsed')).toBe(true);
    expect(screen.queryByText('DeepTile')).toBeNull();
  });

  it('renders a placeholder for a node without placement', async () => {
    const err = vi.spyOn(console, 'error').mockImplementation(() => {});
    const bad: any = { kind: 'tile', id: 'bad-1', name: 'Broken', url: '', icon: '', openMode: 'newtab', size: 'medium', order: 0 };
    const { dash, tab } = mk([bad, tile('ok', 'Fine', 0, 0)]);
    render(TabCanvas, { dashboard: dash, tab });
    await tick();
    expect(screen.getByText('"Broken" can\'t be shown')).toBeInTheDocument();
    expect(screen.queryByText(/bad-1/)).toBeNull();
    expect(screen.getByText('Fine')).toBeInTheDocument();
    expect(err).toHaveBeenCalled();
  });

  it('renders a placeholder for an unrenderable child nested inside a folder', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    const bad: any = { kind: 'widget', id: 'nested-bad', name: 'x' };
    const { dash, tab } = mk([folder('f1', 'F', 0, 0, 6, 3, [bad])]);
    render(TabCanvas, { dashboard: dash, tab });
    await tick();
    // Named by its name, never its id (Task 30: no raw ids in visible text).
    expect(screen.getByText('"x" can\'t be shown')).toBeInTheDocument();
    expect(screen.queryByText(/nested-bad/)).toBeNull();
  });

  it('a placeholder with no name says "This tile or folder" and how to fix it', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    const bad: any = { kind: 'widget', id: 'id-9f3c' };
    const { dash, tab } = mk([folder('f1', 'F', 0, 0, 6, 3, [bad])]);
    const { container } = render(TabCanvas, { dashboard: dash, tab });
    await tick();
    const ph = container.querySelector('.node-placeholder') as HTMLElement;
    expect(ph.textContent).toContain("This tile or folder can't be shown");
    expect(ph.textContent).toContain('Settings (the gear) › Backups');
    expect(ph.textContent).not.toContain('id-9f3c');
  });

  it('a placeholder keeps its node position when it has one, else stacks after positioned items (grid)', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    const posBad: any = { kind: 'tile', id: 'pos-bad', name: 'x', placement: { x: 4, y: 2, w: 'wide', h: 1 } };
    const noPos: any = { kind: 'tile', id: 'no-pos', name: 'y' };
    const noPos2: any = { kind: 'widget', id: 'no-pos2' };
    const { dash, tab } = mk([noPos, tile('a', 'A', 0, 0), posBad, tile('b', 'B', 1, 3), noPos2]);
    const { container } = render(TabCanvas, { dashboard: dash, tab });
    await tick();
    const pos = container.querySelector('.node-placeholder[data-node-id="pos-bad"]') as HTMLElement;
    expect(pos.getAttribute('style')).toContain('grid-column: 9 / span 1'); // its bad width draws one cell
    expect(pos.getAttribute('style')).toContain('grid-row: 5 / span 2');
    // Unpositioned placeholders stack, in array order, after every positioned item.
    const grid = container.querySelector('.container-grid') as HTMLElement;
    const stack = container.querySelector('.placeholder-stack') as HTMLElement;
    expect(stack).not.toBeNull();
    expect(grid.contains(stack)).toBe(false);
    expect(grid.compareDocumentPosition(stack) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect([...stack.querySelectorAll('.node-placeholder')].map((e) => e.getAttribute('data-node-id'))).toEqual(['no-pos', 'no-pos2']);
    expect(grid.querySelector('[data-node-id="no-pos"]')).toBeNull();
  });

  it('a positioned placeholder keeps its stored place in view and edit mode alike (no render growth, Task 38)', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    width = 960; // a 20 px cell: 3.1 drew this folder two rows taller here; it is drawn as stored now
    const posBad: any = { kind: 'widget', id: 'pos-bad', placement: { x: 0, y: 4, w: 2, h: 2 } };
    const kids = Array.from({ length: 12 }, (_, i) => kid(`k${i}`, `K${i}`));
    const { dash, tab } = mk([folder('f', 'F', 0, 0, 24, 4, kids), posBad]);
    for (const editing of [false, true]) {
      const shown = render(TabCanvas, { dashboard: dash, tab, editing });
      await tick();
      expect(shown.container.querySelector('[data-node-id="f"]')!.getAttribute('style')).toContain('grid-row: 1 / span 8');
      expect(shown.container.querySelector('.node-placeholder')!.getAttribute('style')).toContain('grid-row: 9 / span 4');
      shown.unmount();
    }
  });

  it('clamps an out-of-range placement instead of dropping it', async () => {
    const { dash, tab } = mk([tile('e1', 'Edge', 80, 0, 18)]);
    const { container } = render(TabCanvas, { dashboard: dash, tab });
    await tick();
    expect(screen.getByText('Edge')).toBeInTheDocument();
    const el = container.querySelector('[data-node-id="e1"]') as HTMLElement;
    expect(el.getAttribute('style')).toContain('grid-column: 48 / span 1');
  });

  it("a folder's contents flow in order at its contents size, in the tab's cell, one page at a time", async () => {
    const kids = Array.from({ length: 9 }, (_, i) => kid('k' + i, 'K' + i));
    const { dash, tab } = mk([folder('f1', 'Short', 0, 0, 12, 4, kids)]);
    const { container } = render(TabCanvas, { dashboard: dash, tab });
    await tick();
    const flow = container.querySelector('.container-flow') as HTMLElement;
    // (24 x 30 - 18) px wide / 120 px Medium items = 5 per row; each item is 4 x 30 px square.
    expect(flow.getAttribute('style')).toContain('grid-template-columns: repeat(5, 120px)');
    expect(flow.getAttribute('style')).toContain('grid-auto-rows: 120px');
    // 8 x 30 - 40 - 18 = 182 px high: one row a page (the page bar fits under it). Only that page is drawn.
    expect([...flow.querySelectorAll(':scope > [data-node-id]')].map((e) => e.getAttribute('data-node-id')))
      .toEqual(kids.slice(0, 5).map((k) => k.id));
    expect(screen.queryByText('K5')).toBeNull();
    expect(container.querySelector('[data-page-bar="next"]')).not.toBeNull();
  });

  it('a tile inside a folder is drawn at the contents size; its own size is kept', async () => {
    const { dash, tab } = mk([
      tile('top', 'Top', 0, 0, 4, 4),
      folder('f1', 'F', 0, 4, 12, 6, [kid('big', 'Big', { size: 'large' })], { contentSize: 'small' })
    ]);
    (tab.root.children[0] as any).size = 'large';
    const { container } = render(TabCanvas, { dashboard: dash, tab });
    await tick();
    expect(container.querySelector('[data-node-id="top"] button.entry')!.classList.contains('large')).toBe(true);
    const inFolder = container.querySelector('[data-node-id="big"] button.entry')!;
    expect(inFolder.classList.contains('small')).toBe(true);
    expect(inFolder.classList.contains('large')).toBe(false);
    expect((tab.root.children[1] as any).content.children[0].size).toBe('large');
  });

  it('a Medium item in a folder is the same size as a Medium tile on the tab (consistent sizes)', async () => {
    const { dash, tab } = mk([tile('top', 'Top', 0, 0, 2, 2), folder('f1', 'F', 0, 2, 24, 8, [kid('in', 'In')])]);
    const { container } = render(TabCanvas, { dashboard: dash, tab });
    await tick();
    const grid = container.querySelector('.container-grid') as HTMLElement;
    const row = Number(/grid-auto-rows:\s*([\d.]+)px/.exec(grid.getAttribute('style') ?? '')![1]);
    const flow = container.querySelector('.container-flow') as HTMLElement;
    const item = Number(/grid-auto-rows:\s*([\d.]+)px/.exec(flow.getAttribute('style') ?? '')![1]);
    expect(item).toBeCloseTo(4 * row, 1); // a Medium is 4 cells; both are rounded
  });

  it('tiles are view-only even when edit mode is on', async () => {
    editMode.set(true);
    const { dash, tab } = mk([tile('e1', 'Solo', 0, 0)]);
    const { container } = render(TabCanvas, { dashboard: dash, tab });
    await tick();
    expect(container.querySelector('.edit-mode')).toBeNull();
    editMode.set(false);
  });

  it('shows a refreshing state instead of the old tree while the layout is stale', async () => {
    const { dash, tab } = mk([tile('e1', 'Solo', 0, 0)]);
    layoutStale.set(true);
    render(TabCanvas, { dashboard: dash, tab });
    await tick();
    expect(screen.getByRole('status')).toHaveTextContent('Refreshing layout');
    expect(screen.queryByText('Solo')).toBeNull();
    layoutStale.set(false);
    await tick();
    expect(screen.getByText('Solo')).toBeInTheDocument();
  });
});

// Edit mode on or off mounts a new canvas: it draws its items at once, at the last drawn width, so
// the page never shrinks under the scroll for a moment (the view jumped to the top: Task 29).
describe('TabCanvas: a new canvas starts at the last drawn width', () => {
  class SilentRO {
    observe() {}
    unobserve() {}
    disconnect() {}
  }

  it('waits to be measured when nothing was drawn before', () => {
    vi.stubGlobal('ResizeObserver', SilentRO);
    const { dash, tab } = mk([tile('a', 'Alpha', 0, 0)]);
    const { container } = render(TabCanvas, { dashboard: dash, tab });
    expect(container.querySelector('[data-node-id="a"]')).toBeNull();
  });

  it('a second canvas draws its items before its own measure', () => {
    const { dash, tab } = mk([tile('a', 'Alpha', 0, 0)]);
    const first = render(TabCanvas, { dashboard: dash, tab });
    expect(first.container.querySelector('[data-node-id="a"]')).not.toBeNull();
    first.unmount();
    vi.stubGlobal('ResizeObserver', SilentRO); // the new canvas has no answer yet
    const { container } = render(TabCanvas, { dashboard: dash, tab, editing: true });
    expect(container.querySelector('[data-node-id="a"]')).not.toBeNull();
  });

  it('after a window resize it waits to be measured again (an old width never draws the tab)', () => {
    const { dash, tab } = mk([tile('a', 'Alpha', 0, 0)]);
    const first = render(TabCanvas, { dashboard: dash, tab });
    first.unmount();
    const was = window.innerWidth;
    try {
      Object.defineProperty(window, 'innerWidth', { configurable: true, value: was + 200 });
      vi.stubGlobal('ResizeObserver', SilentRO);
      const { container } = render(TabCanvas, { dashboard: dash, tab });
      expect(container.querySelector('[data-node-id="a"]')).toBeNull();
    } finally {
      Object.defineProperty(window, 'innerWidth', { configurable: true, value: was });
    }
  });
});

// Owner ruling 2026-11-19: edit mode keeps showing the saved layout (how folders start for everyone). When
// entering it changes a folder this viewer opened or minimised in view mode, an information note says so,
// once per edit session; never when nothing on the tab differs.
describe('entering edit mode with folders this viewer opened or minimised', () => {
  const notes = () => get(toast).filter((t) => t.message === VIEW_DIFFERS_NOTE);
  beforeEach(() => {
    resetFolderViewsForTests();
    toast.clear();
    // Edit mode ending starts a new edit session (an earlier test may have drawn an editing canvas).
    editMode.set(true);
    editMode.set(false);
  });
  afterEach(() => {
    editMode.set(false);
    resetFolderViewsForTests();
    toast.clear();
  });
  const twoFolders = () => mk([
    folder('fo', 'Open', 0, 0, 12, 6, [kid('a', 'Alpha')]),
    folder('fm', 'Mini', 12, 0, 12, 6, [kid('b', 'Bravo')], { display: 'collapsed' })
  ]);

  it('a saved-minimised folder opened in view mode: the note shows once, as information', async () => {
    const { dash, tab } = twoFolders();
    setFolderView('d1', 'fm', 'expanded');
    editMode.set(true);
    const first = render(TabCanvas, { dashboard: dash, tab, editing: true });
    await tick();
    expect(notes()).toHaveLength(1);
    expect(notes()[0].type).toBe('info');
    // The same edit session (another canvas, as a tab switch mounts): not said again.
    first.unmount();
    render(TabCanvas, { dashboard: dash, tab, editing: true });
    await tick();
    expect(notes()).toHaveLength(1);
    // A new edit session says it again.
    editMode.set(false);
    editMode.set(true);
    render(TabCanvas, { dashboard: dash, tab, editing: true });
    await tick();
    expect(notes()).toHaveLength(2);
  });

  it('a saved-open folder minimised in view mode: the note shows', async () => {
    const { dash, tab } = twoFolders();
    setFolderView('d1', 'fo', 'collapsed');
    editMode.set(true);
    render(TabCanvas, { dashboard: dash, tab, editing: true });
    await tick();
    expect(notes()).toHaveLength(1);
  });

  it('nothing differs (no remembered views, or views equal to the saved start): no note; view mode never says it', async () => {
    const { dash, tab } = twoFolders();
    setFolderView('d1', 'fo', 'expanded');
    setFolderView('d1', 'fm', 'collapsed');
    render(TabCanvas, { dashboard: dash, tab });
    await tick();
    editMode.set(true);
    render(TabCanvas, { dashboard: dash, tab, editing: true });
    await tick();
    expect(notes()).toHaveLength(0);
  });
});
