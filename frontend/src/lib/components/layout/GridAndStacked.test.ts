import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { render, screen } from '@testing-library/svelte';
import { tick } from 'svelte';
import { get } from 'svelte/store';
import TabCanvas from './TabCanvas.svelte';
import { config } from '$lib/stores/config';
import { folderViewFor, resetFolderViewsForTests, setFolderView } from '$lib/stores/folderView';
import { openInPlace, openInPlaceFor, resetOpenInPlaceForTests } from '$lib/stores/openInPlace';
import { toast } from '$lib/stores/toast';
import { flowFolder } from '$lib/layout/inPlace';
import { NESTED_CHROME_CELLS } from '$lib/layout/geometry';
import type { TreeDashboard, TreeTab } from '$lib/types/layout';

let width = 1920;
const instances: FakeRO[] = [];
class FakeRO {
  cb: ResizeObserverCallback;
  els: Element[] = [];
  constructor(cb: ResizeObserverCallback) { this.cb = cb; instances.push(this); }
  observe(el: Element) {
    this.els.push(el);
    this.fire(el);
  }
  fire(el: Element) {
    this.cb([{ target: el, contentRect: { width } } as unknown as ResizeObserverEntry], this as unknown as ResizeObserver);
  }
  unobserve() {}
  disconnect() {}
}
async function resizeTo(w: number) {
  width = w;
  for (const ro of instances) for (const el of ro.els) if (el.classList.contains('tab-canvas')) ro.fire(el);
  await tick();
  await tick();
}

function tile(id: string, name: string, p: any): any {
  return { kind: 'link', id, name, link: { url: 'http://x.test', statusCheck: false }, icon: 'mdi:home', size: 'medium', placement: p };
}
/** A folder's child (no placement). */
function kid(id: string, name: string): any {
  return { kind: 'link', id, name, link: { url: 'http://x.test', statusCheck: false }, icon: 'mdi:home', size: 'medium' };
}
function folder(id: string, name: string, p: any, children: any[], extra: any = {}): any {
  return {
    kind: 'folder', id, name, size: 'medium',
    ...(p ? { placement: p } : {}), ...extra, folder: { open: true, contentSize: 'medium', items: children, showTitle: true, stopsStatusChecks: false, ...extra.folder }
  };
}
/** Every tab is a 24-column grid. `legacy` adds the retired free-layout keys, which are ignored. */
function mk(children: any[], legacy = false) {
  const tab: TreeTab = { id: 't1', name: 'Main', ...(legacy ? { layout: 'free', designWidth: 1280 } : {}), items: children } as any;
  const dash: TreeDashboard = { id: 'd1', name: 'Home', path: '/home', position: 0, revision: 1, adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [], tabs: [tab] };
  return { dash, tab };
}
const order = (c: HTMLElement) => [...c.querySelectorAll('[data-node-id]')].map((e) => e.getAttribute('data-node-id'));

beforeEach(() => {
  width = 1920;
  instances.length = 0;
  localStorage.clear();
  resetFolderViewsForTests();
  resetOpenInPlaceForTests();
  vi.stubGlobal('ResizeObserver', FakeRO);
});
afterEach(() => { vi.unstubAllGlobals(); vi.restoreAllMocks(); });

describe('free layout is gone', () => {
  it('a tab still carrying the retired free-layout keys renders as the 24-column grid', async () => {
    width = 1200;
    const { dash, tab } = mk([tile('a', 'Alpha', { x: 2, y: 1, w: 2, h: 2 })], true);
    const { container } = render(TabCanvas, { dashboard: dash, tab });
    await tick();
    expect(container.querySelector('.container-free')).toBeNull();
    const el = container.querySelector('[data-node-id="a"]') as HTMLElement;
    expect(el.getAttribute('style')).toContain('grid-column: 3 / span 4'); // a Medium tile's square: its Size, not a stored width
  });

  it('still shows a placeholder for an unrenderable child', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    const bad: any = { kind: 'link', id: 'bad-grid', name: 'x' };
    const { dash, tab } = mk([bad]);
    render(TabCanvas, { dashboard: dash, tab });
    await tick();
    expect(screen.getByText('"x" can\'t be shown')).toBeInTheDocument();
  });
});

describe('nested folders', () => {
  it('constructs exactly one ResizeObserver for nested folders', async () => {
    const { dash, tab } = mk([
      folder('g', 'G', { x: 0, y: 0, w: 8, h: 6 }, [kid('a', 'A')]),
      folder('f', 'F', { x: 8, y: 0, w: 8, h: 6 }, [kid('b', 'B'), folder('s', 'S', undefined, [kid('c', 'C')])])
    ]);
    width = 1200;
    render(TabCanvas, { dashboard: dash, tab });
    await tick();
    expect(instances.length).toBe(1);
  });

  // A folder open in place is drawn by the box's page grid at its engine slot, with exactly the chrome
  // the engine assumes (NESTED_CHROME_CELLS: one cell each way, scaling with the cells — ruling E; no tab: Ruling D), and its
  // own items on its block's cells, each `frac` of a parent cell.
  it('a folder open in place: its block at its slot, its items on tracks of the parent cell (tiles keep their size)', async () => {
    const inner = folder('s', 'S', undefined, Array.from({ length: 5 }, (_, i) => kid(`x${i}`, `X${i}`)), { folder: { itemSizing: 'own' } });
    const box = folder('f', 'F', { x: 0, y: 0, w: 12, h: 6 }, [kid('a', 'A'), inner, kid('b', 'B')], { folder: { itemSizing: 'own' } });
    const { dash, tab } = mk([box]);
    box.placement = { x: 0, y: 0, w: 24, h: 12 };
    config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash] } as any);
    width = 1440; // 30 px cells
    openInPlace('d1', 'f', 's');
    const { container } = render(TabCanvas, { dashboard: dash, tab });
    await tick();
    const lay = flowFolder(box, 23, (f) => (f.id === 'f' ? 's' : null), 30);
    const slot = lay.slots[1];
    expect(slot.open).toBeTruthy();
    const block = container.querySelector('[data-open-in-place="s"]') as HTMLElement;
    // Placed on the box's page: its slot in the page's track units (gcd of every slot).
    const gcd = (a: number, b: number): number => (b === 0 ? a : gcd(b, a % b));
    const unitOf = (slots: typeof lay.slots) => slots.reduce((g, s) => [s.x, s.y, s.w, s.h].reduce(gcd, g), 0) || 1;
    const unit = unitOf(lay.slots);
    expect(block.style.gridColumn).toBe(`${slot.x / unit + 1} / span ${slot.w / unit}`);
    expect(block.style.gridRow).toBe(`${slot.y / unit + 1} / span ${slot.h / unit}`);
    // Its items: on the block's inner columns at the parent's cell (R6), within the block less its chrome.
    const cell = 30;
    const flow = block.querySelector('.inplace-body [data-container-id="s"]') as HTMLElement;
    const iu = unitOf(slot.open!.inner.slots);
    expect(flow.style.gridTemplateColumns).toBe(`repeat(${Math.floor(slot.open!.innerCols / iu)}, ${Math.floor(iu * cell * 100) / 100}px)`);
    // Its chrome is one cell each way (ruling E).
    expect(slot.open!.innerCols + NESTED_CHROME_CELLS).toBe(slot.w);
    expect(slot.open!.inner.rows + NESTED_CHROME_CELLS).toBe(slot.h);
    expect(block.querySelector('[data-folder-tab]')).toBeNull();
  });
});

describe('z injection', () => {
  it('a malicious string z emits no injected CSS', async () => {
    const evil = '1;background:url(https://evil/x)';
    const { dash, tab } = mk([tile('a', 'A', { x: 0, y: 0, w: 5, h: 5, z: evil })]);
    const { container } = render(TabCanvas, { dashboard: dash, tab });
    await tick();
    const el = container.querySelector('[data-node-id="a"]') as HTMLElement;
    expect(el.getAttribute('style')).not.toContain('evil');
    expect(el.style.background).toBe('');
    expect(el.style.zIndex === '' || el.style.zIndex === '0').toBe(true);
  });
});

describe('phone stacking', () => {
  it('a tab at 700px renders stacked in reading order', async () => {
    width = 700;
    const { dash, tab } = mk([
      tile('c', 'C', { x: 0, y: 20, w: 2, h: 2 }),
      tile('b', 'B', { x: 20, y: 0, w: 2, h: 2 }),
      tile('a', 'A', { x: 0, y: 0, w: 2, h: 2 })
    ]);
    const { container } = render(TabCanvas, { dashboard: dash, tab });
    await tick();
    expect(container.querySelector('.container-stacked')).not.toBeNull();
    expect(container.querySelector('.container-grid')).toBeNull();
    expect(order(container)).toEqual(['a', 'b', 'c']);
  });

  it('a tab at 767px stacks: open folder full width, its contents in their order; minimised tile-sized; y then x', async () => {
    width = 767;
    const { dash, tab } = mk([
      // Small tiles (a 2-cell span): a tile is placed by its corner, its Size its span (the wire form).
      { ...tile('t2', 'T2', { x: 6, y: 4 }), size: 'small' },
      folder('exp', 'Big', { x: 0, y: 2, w: 24, h: 8 }, [kid('in2', 'In2'), kid('in1', 'In1')]),
      folder('col', 'Small', { x: 10, y: 0, w: 4, h: 4 }, [kid('hid', 'Hid')], { folder: { open: false } }),
      { ...tile('t1', 'T1', { x: 0, y: 4 }), size: 'small' }
    ]);
    const { container } = render(TabCanvas, { dashboard: dash, tab });
    await tick();
    expect(container.querySelector('.container-grid')).toBeNull();
    expect(order(container)).toEqual(['col', 'exp', 'in2', 'in1', 't1', 't2']);
    const style = (id: string) => (container.querySelector(`[data-node-id="${id}"]`) as HTMLElement).getAttribute('style') ?? '';
    // 767 px: 23 phone cells (ruling 7). The open folder is the full width on its own row at its stored
    // height; the minimised one its square at its size; the tiles their spans.
    expect(style('exp')).toContain('grid-column: 1 / span 23; grid-row: 5 / span 8;');
    expect(style('col')).toContain('grid-column: 1 / span 4; grid-row: 1 / span 4;');
    expect(style('t1')).toContain('grid-column: 1 / span 2; grid-row: 13 / span 2;');
    expect(style('t2')).toContain('grid-column: 3 / span 2; grid-row: 13 / span 2;');
    // The open folder is the same component at full width: its page flows in order.
    expect(container.querySelector('[data-node-id="exp"] .container-flow')).not.toBeNull();
  });

  it('phone: Medium is a third of the width, Large two thirds (tiles keep their sizes)', async () => {
    width = 358;
    const { dash, tab } = mk([
      { ...tile('m', 'M', { x: 0, y: 0, w: 4, h: 4 }), size: 'medium' },
      { ...tile('l', 'L', { x: 4, y: 0, w: 8, h: 8 }), size: 'large' },
      { ...tile('s', 'S', { x: 20, y: 0, w: 2, h: 2 }), size: 'small' }
    ]);
    const { container } = render(TabCanvas, { dashboard: dash, tab });
    await tick();
    const grid = container.querySelector('.container-stacked') as HTMLElement;
    // 12 cells of 358 / 12 px (3.1's track pairs: an even count).
    expect(grid.style.gridTemplateColumns).toMatch(/^repeat\(6, /);
    const style = (id: string) => (container.querySelector(`[data-node-id="${id}"]`) as HTMLElement).getAttribute('style') ?? '';
    expect(style('m')).toContain('grid-column: 1 / span 4;');
    expect(style('l')).toContain('grid-column: 5 / span 8;');
    expect(style('s')).toContain('grid-column: 1 / span 2; grid-row: 5 / span 2;');
    // A wider phone (700 px: 21 cells of 33.3 px) keeps the same spans, more across.
    await resizeTo(700);
    expect(style('s')).toContain('grid-column: 13 / span 2; grid-row: 1 / span 2;');
  });

  it('crossing the breakpoint keeps a folder opened in place open (the same component on a phone)', async () => {
    const { dash, tab } = mk([
      folder('f', 'Box', { x: 0, y: 0, w: 4, h: 4 }, [kid('x', 'Inside')], { folder: { open: false } })
    ]);
    config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash] } as any);
    width = 1024;
    const { container } = render(TabCanvas, { dashboard: dash, tab });
    await tick();
    setFolderView('d1', 'f', true);
    await tick();
    const open = () => !container.querySelector('[data-node-id="f"]')!.classList.contains('collapsed');
    expect(open()).toBe(true);
    await resizeTo(600);
    expect(get(folderViewFor('d1'))).toEqual({ f: true });
    expect(open()).toBe(true);
    expect(container.querySelector('[data-node-id="f"]')!.getAttribute('style')).toContain('grid-column: 1 / span 18'); // 600 px: 18 phone cells
    await resizeTo(1024);
    expect(open()).toBe(true);
    expect(container.querySelector('[data-node-id="f"]')!.getAttribute('style')).toContain('grid-column: 1 / span 4');
    expect(document.querySelector('[role="dialog"]')).toBeNull();
  });
});

// Batch I (Task 8 concern 1): on the narrowest phone a folder open 8 or more levels deep has no room for
// its ‹ › arrows. Its bar shows the more-pages note in their place (never nothing), and a tap on the note
// shows the next page (after the last, the first), so every page stays reachable.
describe('phone: the more-pages note where the arrows can not be drawn', () => {
  it('320 px, 8 levels deep: the deepest bar has the note (no arrows), a tap pages it, round to the first', async () => {
    width = 320;
    // A box on the tab, then L1..L8 open inside it, each the only item of its parent; L8 holds 30 tiles.
    const many = Array.from({ length: 30 }, (_, i) => kid(`x${i}`, `X${i}`));
    // Each with an icon on a backing and a name (the bar's parts, as the layout test counts them).
    const look = { folder: { open: false }, icon: 'mdi:folder', iconBgColor: '#334455' };
    let chain: any = folder('L8', 'Level 8', null, many, look);
    for (let d = 7; d >= 1; d--) chain = folder(`L${d}`, `Level ${d}`, null, [chain], look);
    const box = folder('L0', 'Box', { x: 0, y: 0, w: 24, h: 40 }, [chain]);
    const { dash, tab } = mk([box]);
    config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash] } as any);
    for (let d = 0; d < 8; d++) openInPlace('d1', `L${d}`, `L${d + 1}`);
    const { container } = render(TabCanvas, { dashboard: dash, tab });
    await tick();
    await tick();

    const bar = (id: string) => container.querySelector(`[data-node-id="${id}"] [data-folder-bar="${id}"]`) as HTMLElement;
    expect(bar('L8'), 'L8 is open in place').not.toBeNull();
    const note = bar('L8').querySelector('[data-more-pages="L8"]') as HTMLButtonElement;
    expect(note, 'the note is drawn').not.toBeNull();
    expect(note.textContent).toContain('More tiles: minimise a folder above to page this one');
    expect(note.getAttribute('aria-label')).toMatch(/^Level 8: more tiles, page 1 of \d+\. Minimise a folder above to page this one with its arrows, or tap here for page 2\.$/);
    expect(bar('L8').querySelector('nav')).toBeNull();
    const pages = Number(/of (\d+)/.exec(note.getAttribute('aria-label')!)![1]);
    expect(pages).toBeGreaterThan(1);

    // A tap shows the next page; after the last, the first.
    for (let i = 1; i <= pages; i++) {
      note.click();
      await tick();
      const now = bar('L8').querySelector('[data-more-pages="L8"]') as HTMLElement;
      expect(now.getAttribute('data-folder-page')).toBe(String(i % pages));
    }

    // One level up (7 deep) does not page, so it has no note (that 7 levels deep fit their arrows: inPlace.test).
    expect(bar('L7').querySelector('[data-more-pages]')).toBeNull();
    // View mode: no tick box (edit mode only).
    expect(bar('L8').querySelector('[data-tick-box]')).toBeNull();
  });
});

// Fix round 1, I1 (Jonathan, 2026-11-09: "say so on tap"): where a folder opened in place would be too
// narrow to draw even its note (320 px: 10 levels deep), a tap does not open it and says why; one found
// open there (a view kept from a wider screen, a search reveal) is closed again with the same message.
describe('phone: a folder too deep to draw is not opened, and says so', () => {
  const TOO_DEEP = 'Too many folders open to show this one here. Minimise one above it.';
  const look = { folder: { open: false }, icon: 'mdi:folder', iconBgColor: '#334455' };
  /** Box L0 > L1 > … > L9 (L9: the folder L10 first, then 30 tiles) > L10 (2 tiles). */
  function deepChain() {
    const l10 = folder('L10', 'Level 10', null, [kid('y0', 'Y0'), kid('y1', 'Y1')], look);
    let chain: any = folder('L9', 'Level 9', null, [l10, ...Array.from({ length: 30 }, (_, i) => kid(`x${i}`, `X${i}`))], look);
    for (let d = 8; d >= 1; d--) chain = folder(`L${d}`, `Level ${d}`, null, [chain], look);
    return mk([folder('L0', 'Box', { x: 0, y: 0, w: 24, h: 40 }, [chain])]);
  }
  beforeEach(() => toast.clear());

  it('320 px: 9 deep is drawn with its note; a tap on the folder 10 deep does not open it and says why', async () => {
    width = 320;
    const { dash, tab } = deepChain();
    config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash] } as any);
    for (let d = 0; d < 9; d++) openInPlace('d1', `L${d}`, `L${d + 1}`);
    const { container } = render(TabCanvas, { dashboard: dash, tab });
    await tick();
    await tick();
    expect(container.querySelector('[data-more-pages="L9"]'), 'level 9: the note').not.toBeNull();
    const tileL10 = container.querySelector('[data-node-id="L10"]') as HTMLElement;
    expect(tileL10).not.toBeNull();
    (tileL10.querySelector('button, [role="button"]') as HTMLElement ?? tileL10).click();
    await tick();
    await tick();
    expect(get(openInPlaceFor('d1')).L9 ?? null).toBeNull();
    expect(container.querySelector('[data-folder-bar="L10"]')).toBeNull();
    expect(get(toast).map((t) => t.message)).toContain(TOO_DEEP);
  });

  it('320 px: a folder found open 10 deep is closed again with the same message (never drawn with nothing)', async () => {
    width = 320;
    const { dash, tab } = deepChain();
    config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash] } as any);
    for (let d = 0; d < 10; d++) openInPlace('d1', `L${d}`, `L${d + 1}`);
    const { container } = render(TabCanvas, { dashboard: dash, tab });
    await tick();
    await tick();
    await tick();
    expect(get(openInPlaceFor('d1')).L9 ?? null).toBeNull();
    expect(get(openInPlaceFor('d1')).L8).toBe('L9');
    expect(container.querySelector('[data-folder-bar="L10"]')).toBeNull();
    expect(container.querySelector('[data-more-pages="L9"]')).not.toBeNull();
    expect(get(toast).map((t) => t.message)).toContain(TOO_DEEP);
  });

  it('a wider phone (540 px) opens the same folder 10 deep', async () => {
    width = 540;
    const { dash, tab } = deepChain();
    config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash] } as any);
    for (let d = 0; d < 10; d++) openInPlace('d1', `L${d}`, `L${d + 1}`);
    const { container } = render(TabCanvas, { dashboard: dash, tab });
    await tick();
    await tick();
    expect(container.querySelector('[data-folder-bar="L10"]')).not.toBeNull();
    expect(get(toast).map((t) => t.message)).not.toContain(TOO_DEEP);
  });
});
