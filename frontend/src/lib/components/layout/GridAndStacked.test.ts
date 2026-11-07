import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { render, screen } from '@testing-library/svelte';
import { tick } from 'svelte';
import { get } from 'svelte/store';
import TabCanvas from './TabCanvas.svelte';
import { config } from '$lib/stores/config';
import { folderViewFor, resetFolderViewsForTests, setFolderView } from '$lib/stores/folderView';
import { openInPlace, resetOpenInPlaceForTests } from '$lib/stores/openInPlace';
import { flowFolder } from '$lib/layout/inPlace';
import { NESTED_CHROME } from '$lib/layout/geometry';
import type { LayoutDashboard, LayoutTab } from '$lib/types/layout';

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
  return { kind: 'tile', id, name, url: 'http://x.test', icon: 'mdi:home', openMode: 'newtab', size: 'medium', order: 0, placement: p };
}
/** A folder's child (no placement). */
function kid(id: string, name: string): any {
  return { kind: 'tile', id, name, url: 'http://x.test', icon: 'mdi:home', openMode: 'newtab', size: 'medium', order: 0 };
}
function folder(id: string, name: string, p: any, children: any[], extra: any = {}): any {
  return {
    kind: 'folder', id, name, display: 'expanded', size: 'medium', contentSize: 'medium',
    ...(p ? { placement: p } : {}), content: { children }, ...extra
  };
}
/** Every tab is a 24-column grid. `legacy` adds the retired free-layout keys, which are ignored. */
function mk(children: any[], legacy = false) {
  const tab: LayoutTab = { id: 't1', name: 'Main', ...(legacy ? { layout: 'free', designWidth: 1280 } : {}), root: { columns: 24, children } } as any;
  const dash: LayoutDashboard = { id: 'd1', name: 'Home', path: '/home', revision: 1, tabs: [tab] };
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
    expect(el.getAttribute('style')).toContain('grid-column: 3 / span 2');
  });

  it('still shows a placeholder for an unrenderable child', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    const bad: any = { kind: 'tile', id: 'bad-grid', name: 'x' };
    const { dash, tab } = mk([bad]);
    render(TabCanvas, { dashboard: dash, tab });
    await tick();
    expect(screen.getByText(/bad-grid/)).toBeInTheDocument();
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
  // the engine assumes (NESTED_CHROME: 28 px bar, 1 px border, 8 px padding, no tab: Ruling D), and its
  // own items on its block's cells, each `frac` of a parent cell.
  it('a folder open in place: its block at its slot, its items on tracks of the parent cell (tiles keep their size)', async () => {
    const inner = folder('s', 'S', undefined, Array.from({ length: 5 }, (_, i) => kid(`x${i}`, `X${i}`)), { itemSizing: 'own' });
    const box = folder('f', 'F', { x: 0, y: 0, w: 12, h: 6 }, [kid('a', 'A'), inner, kid('b', 'B')], { itemSizing: 'own' });
    const { dash, tab } = mk([box]);
    (tab.root as any).columns = 48;
    box.placement = { x: 0, y: 0, w: 24, h: 12 };
    config.set({ schemaVersion: 3, dashboards: [dash] } as any);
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
    expect(slot.open!.innerCols * cell).toBeLessThanOrEqual(slot.w * 30 - NESTED_CHROME.padXPx + 1e-6);
    expect(slot.open!.inner.rows * cell).toBeLessThanOrEqual(slot.h * 30 - NESTED_CHROME.titlePx - NESTED_CHROME.padYPx + 1e-6);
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
      tile('t2', 'T2', { x: 6, y: 4, w: 2, h: 2 }),
      folder('exp', 'Big', { x: 0, y: 2, w: 24, h: 8 }, [kid('in2', 'In2'), kid('in1', 'In1')]),
      folder('col', 'Small', { x: 10, y: 0, w: 4, h: 4 }, [kid('hid', 'Hid')], { display: 'collapsed' }),
      tile('t1', 'T1', { x: 0, y: 4, w: 2, h: 2 })
    ]);
    const { container } = render(TabCanvas, { dashboard: dash, tab });
    await tick();
    expect(container.querySelector('.container-grid')).toBeNull();
    expect(order(container)).toEqual(['col', 'exp', 'in2', 'in1', 't1', 't2']);
    const style = (id: string) => (container.querySelector(`[data-node-id="${id}"]`) as HTMLElement).getAttribute('style') ?? '';
    expect(style('exp')).toContain('grid-column: 1 / -1');
    expect(style('col')).not.toContain('grid-column');
    // The open folder is the same component at full width: its page flows in order.
    expect(container.querySelector('[data-node-id="exp"] .container-flow')).not.toBeNull();
  });

  it('crossing the breakpoint keeps a folder opened in place open (the same component on a phone)', async () => {
    const { dash, tab } = mk([
      folder('f', 'Box', { x: 0, y: 0, w: 4, h: 4 }, [kid('x', 'Inside')], { display: 'collapsed' })
    ]);
    config.set({ schemaVersion: 3, dashboards: [dash] } as any);
    width = 1024;
    const { container } = render(TabCanvas, { dashboard: dash, tab });
    await tick();
    setFolderView('d1', 'f', 'expanded');
    await tick();
    const open = () => !container.querySelector('[data-node-id="f"]')!.classList.contains('collapsed');
    expect(open()).toBe(true);
    await resizeTo(600);
    expect(get(folderViewFor('d1'))).toEqual({ f: 'expanded' });
    expect(open()).toBe(true);
    expect(container.querySelector('[data-node-id="f"]')!.getAttribute('style')).toContain('grid-column: 1 / -1');
    await resizeTo(1024);
    expect(open()).toBe(true);
    expect(container.querySelector('[data-node-id="f"]')!.getAttribute('style')).toContain('grid-column: 1 / span 4');
    expect(document.querySelector('[role="dialog"]')).toBeNull();
  });
});
