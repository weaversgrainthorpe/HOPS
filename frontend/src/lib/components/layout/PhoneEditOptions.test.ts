// Task 91: editing on a phone (the stacked canvas), each tile and folder shows one ⋯ ("Options for <name>")
// in place of its tick box and pencil; ⋯ opens the item's own menu (NodeContextMenu) at the button; its
// Tick item ticks it, and while anything is ticked the tick boxes come back. Phones only (480 px and narrower):
// a stacked canvas on a wider screen (481–767 px) keeps its tick boxes and pencils, as does a grid canvas.
import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { render, screen, fireEvent, cleanup } from '@testing-library/svelte';
import { tick } from 'svelte';
import { get } from 'svelte/store';

vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn() }));

import TabCanvas from './TabCanvas.svelte';
import EditorDialogs from '../editor/EditorDialogs.svelte';
import { editMode } from '$lib/stores/editMode';
import { session } from '$lib/stores/editSession';
import { selectedNodes, ticking } from '$lib/stores/nodeSelection';
import { canvasStacked, editorMenu } from '$lib/editor/editorUi';
import { setLayout, resetEditor, startSession, tile, folder, cells } from '../editor/editorTestKit';
import type { LayoutDashboard } from '$lib/types/layout';

let width = 375;
const realMatchMedia = window.matchMedia;
/** The screen is a phone (480 px and narrower) or not: what the (max-width: 480px) query answers. */
function screenIsPhone(phone: boolean) {
  window.matchMedia = ((query: string) => ({
    ...realMatchMedia(query),
    matches: query === '(max-width: 480px)' ? phone : false
  })) as typeof window.matchMedia;
}
class FakeRO {
  cb: ResizeObserverCallback;
  constructor(cb: ResizeObserverCallback) { this.cb = cb; }
  observe(el: Element) {
    this.cb([{ target: el, contentRect: { width } } as unknown as ResizeObserverEntry], this as unknown as ResizeObserver);
  }
  unobserve() {}
  disconnect() {}
}

function dash(): LayoutDashboard {
  return {
    id: 'd1', name: 'Home', path: '/home', revision: 1,
    tabs: [{ id: 't1', name: 'Main', root: { columns: 48, children: [
      tile('a', cells(0, 0, 4, 4), { name: 'Router' }),
      folder('f1', cells(4, 0, 16, 12), [tile('x', undefined, { name: 'Inside' })], { name: 'Media' }),
      folder('c1', cells(20, 0, 4, 4), [tile('y')], { name: 'Shut', display: 'collapsed' })
    ] } }]
  };
}

async function renderEditing(w: number) {
  width = w;
  screenIsPhone(w <= 480);
  setLayout([dash()]);
  startSession('d1');
  editMode.set(true);
  const d = get(session)!.draft;
  const r = render(TabCanvas, { dashboard: d, tab: d.tabs[0], editing: true });
  render(EditorDialogs, { tabId: 't1' });
  await tick();
  await tick();
  return r;
}
const ticks = () => document.querySelectorAll('.tab-canvas [data-tick-box]');
const pencils = () => [...document.querySelectorAll('.tab-canvas [data-edit-handle]')].filter((b) => b.getAttribute('aria-label')?.startsWith('Edit '));
const options = () => [...document.querySelectorAll('.tab-canvas [data-options-handle]')].map((b) => b.getAttribute('aria-label'));

beforeEach(() => {
  localStorage.clear();
  resetEditor();
  vi.stubGlobal('ResizeObserver', FakeRO);
});
afterEach(() => {
  cleanup();
  window.matchMedia = realMatchMedia;
  vi.unstubAllGlobals();
  resetEditor();
  editMode.set(false);
});

describe('editing on a phone (stacked canvas): one ⋯ per tile and folder', () => {
  it('every tile and folder shows ⋯ "Options for <name>", and no tick box or pencil', async () => {
    const { container } = await renderEditing(375);
    expect(get(canvasStacked)).toBe(true);
    expect(container.querySelector('.container-stacked')).not.toBeNull();
    expect(options().sort()).toEqual(['Options for Inside', 'Options for Media', 'Options for Router', 'Options for Shut'].sort());
    expect(ticks().length).toBe(0);
    expect(pencils().length).toBe(0);
    for (const b of document.querySelectorAll('.tab-canvas [data-options-handle]')) {
      expect(b.getAttribute('title')).toBe(b.getAttribute('aria-label'));
      expect(b.getAttribute('aria-haspopup')).toBe('menu');
    }
  });

  it("⋯ opens that tile's menu at the button; a tap does not select or open the edit dialog", async () => {
    await renderEditing(375);
    await fireEvent.click(screen.getByRole('button', { name: 'Options for Router' }));
    await tick();
    const m = get(editorMenu);
    expect(m?.target).toEqual({ kind: 'node', id: 'a' });
    expect(screen.getByRole('menu', { name: 'Tile actions: Router' })).toBeTruthy();
    expect(screen.getByRole('menuitem', { name: 'Edit…' })).toBeTruthy();
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it("⋯ on an open folder's bar and on a minimised folder opens that folder's menu", async () => {
    await renderEditing(375);
    await fireEvent.click(screen.getByRole('button', { name: 'Options for Media' }));
    await tick();
    expect(get(editorMenu)?.target).toEqual({ kind: 'node', id: 'f1' });
    expect(screen.getByRole('menu', { name: 'Folder actions: Media' })).toBeTruthy();
    editorMenu.set(null);
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: 'Options for Shut' }));
    await tick();
    expect(get(editorMenu)?.target).toEqual({ kind: 'node', id: 'c1' });
  });

  it('the menu\'s Tick ticks the tile, and while anything is ticked the tick boxes come back (and go again)', async () => {
    await renderEditing(375);
    await fireEvent.click(screen.getByRole('button', { name: 'Options for Router' }));
    await tick();
    await fireEvent.click(screen.getByRole('menuitem', { name: 'Tick' }));
    await tick();
    expect([...get(selectedNodes)]).toEqual(['a']);
    expect(get(ticking)).toBe(true);
    // Every tile and folder has its tick box again; ⋯ stays (no pencil).
    expect(ticks().length).toBe(4);
    expect(screen.getByRole('checkbox', { name: 'Select Router' }).getAttribute('aria-checked')).toBe('true');
    expect(options().length).toBe(4);
    expect(pencils().length).toBe(0);
    // Ticking another keeps the first.
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Select Media' }));
    await tick();
    expect([...get(selectedNodes)].sort()).toEqual(['a', 'f1']);
    // Unticking both: only the ⋯ buttons again.
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Select Router' }));
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Select Media' }));
    await tick();
    expect(get(ticking)).toBe(false);
    expect(ticks().length).toBe(0);
  });
});

describe('editing wider than a phone (not stacked): unchanged', () => {
  it('tick boxes and pencils, no ⋯', async () => {
    const { container } = await renderEditing(1440);
    expect(get(canvasStacked)).toBe(false);
    expect(container.querySelector('.container-grid')).not.toBeNull();
    expect(options()).toEqual([]);
    expect(ticks().length).toBe(4);
    expect(pencils().length).toBe(4);
    await fireEvent.click(screen.getByRole('button', { name: 'Edit Router' }));
    await tick();
    expect(get(editorMenu)).toBeNull();
  });
});

describe('the line is the phone width (480 px)', () => {
  it('480 px (stacked, a phone): ⋯, no tick box or pencil', async () => {
    await renderEditing(480);
    expect(get(canvasStacked)).toBe(true);
    expect(options().length).toBe(4);
    expect(ticks().length).toBe(0);
    expect(pencils().length).toBe(0);
  });

  it('481 px (stacked, not a phone): tick boxes and pencils as before, no ⋯', async () => {
    await renderEditing(481);
    expect(get(canvasStacked)).toBe(true);
    expect(document.querySelector('.tab-canvas .container-stacked')).not.toBeNull();
    expect(options()).toEqual([]);
    expect(ticks().length).toBe(4);
    expect(pencils().length).toBe(4);
  });

  it('700 px (stacked, a small tablet): tick boxes and pencils as before, no ⋯', async () => {
    await renderEditing(700);
    expect(get(canvasStacked)).toBe(true);
    expect(options()).toEqual([]);
    expect(ticks().length).toBe(4);
    expect(pencils().length).toBe(4);
  });
});
