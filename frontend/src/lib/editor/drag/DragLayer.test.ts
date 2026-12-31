import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { render } from '@testing-library/svelte';
import { tick } from 'svelte';
import { get } from 'svelte/store';

vi.mock('#lib/utils/api.ts', async () => ({
  ...(await vi.importActual<object>('#lib/utils/api.ts')),
  saveDashboard: vi.fn(),
  getConfig: vi.fn(async () => { throw new Error('offline in tests'); })
}));

import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { THEME_PRESET_IDS, TEXT_PRIMARY, contrastRatio, mixColours, themeTokens } from '#lib/stores/theme.ts';
import { containerMetrics } from '#lib/layout/geometry.ts';
import { toggleNode } from '#lib/stores/nodeSelection.ts';
import { setLayout, resetEditor, startSession } from '#lib/components/editor/editorTestKit.ts';
import DragLayer from './DragLayer.svelte';
import { drag, dragSource, resetDragForTests, setDragEnv } from './dragController';

// The ghost of a group drag: two still layers behind it and a count (Task 6, moment 4).
const GRID = containerMetrics(48, 1200);
let frames: FrameRequestCallback[] = [];
const flush = () => {
  const f = frames;
  frames = [];
  f.forEach((cb) => cb(0));
};
const pe = (type: string, x: number, y: number, extra: PointerEventInit = {}) =>
  new PointerEvent(type, {
    clientX: x, clientY: y, bubbles: true, cancelable: true, pointerType: 'mouse', button: 0, pointerId: 1, isPrimary: true,
    ...extra
  });
let destroy: (() => void)[] = [];

/** Drag `id` (6 px past the threshold, then to 350, 50) with `extra` held. */
async function dragFrom(id: string, extra: PointerEventInit = {}) {
  const el = document.createElement('div');
  el.setAttribute('data-node-id', id);
  document.body.appendChild(el);
  const a = dragSource(el, { id, enabled: true, onMenu: vi.fn() });
  destroy.push(() => a.destroy?.());
  el.dispatchEvent(pe('pointerdown', 50, 50, extra));
  document.body.dispatchEvent(pe('pointermove', 56, 50, extra));
  document.body.dispatchEvent(pe('pointermove', 350, 50, extra));
  flush();
  await tick();
}

beforeEach(() => {
  resetEditor();
  resetDragForTests();
  setLayout();
  startSession();
  frames = [];
  setDragEnv({
    hitTest: (x, y) => ({ container: { ref: { tabId: 't1' }, metrics: GRID, layout: 'grid', left: 0, top: 0 }, dx: x, dy: y }),
    raf: (cb) => { frames.push(cb); return frames.length; },
    cancelRaf: () => { frames = []; },
    measure: () => ({ left: 0, top: 0, width: 100, height: 100 }),
    viewport: () => ({ width: 2000, height: 2000 }),
    scrollBy: () => {}
  });
});

afterEach(() => {
  document.body.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
  destroy.forEach((d) => d());
  destroy = [];
  resetDragForTests();
  setDragEnv(null);
  document.body.innerHTML = '';
});

describe('DragLayer: the group ghost', () => {
  it('shows stack and count 4 for four', async () => {
    for (const id of ['a', 'b', 'f1', 'c1']) toggleNode(id, true);
    render(DragLayer, { tabId: 't1' });
    await dragFrom('b');
    expect(get(drag)?.ids).toHaveLength(4);
    expect(document.querySelectorAll('.drag-layer [data-ghost-stack]')).toHaveLength(2);
    const count = document.querySelector('.drag-layer .ghost [data-ghost-count]');
    expect(count?.textContent).toBe('4');
    expect(count?.getAttribute('aria-hidden')).toBe('true');
    expect(document.querySelector('.drag-layer .ghost .badge')).toBeNull(); // no "+" without Ctrl
    // The layers sit exactly where the ghost is (their offset is CSS), behind it in the paint order.
    const ghost = document.querySelector('.drag-layer .ghost') as HTMLElement;
    const layers = Array.from(document.querySelectorAll<HTMLElement>('.drag-layer [data-ghost-stack]'));
    for (const l of layers) {
      expect(l.getAttribute('style')).toBe(ghost.getAttribute('style'));
      expect(l.compareDocumentPosition(ghost) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    }
  });

  it('a refused group drop shows the refusal on the whole stack', async () => {
    for (const id of ['a', 'b']) toggleNode(id, true);
    render(DragLayer, { tabId: 't1' });
    setDragEnv({
      hitTest: () => ({ container: null, dx: 0, dy: 0 }),
      raf: (cb) => { frames.push(cb); return frames.length; },
      cancelRaf: () => { frames = []; },
      measure: () => ({ left: 0, top: 0, width: 100, height: 100 }),
      viewport: () => ({ width: 2000, height: 2000 }),
      scrollBy: () => {}
    });
    await dragFrom('a');
    expect(get(drag)?.target?.kind).toBe('invalid');
    expect(document.querySelector('.drag-layer .ghost')?.classList.contains('invalid')).toBe(true);
    const layers = Array.from(document.querySelectorAll('.drag-layer [data-ghost-stack]'));
    expect(layers).toHaveLength(2);
    for (const l of layers) expect(l.classList.contains('invalid')).toBe(true);
  });

  it('no stack for one', async () => {
    render(DragLayer, { tabId: 't1' });
    await dragFrom('a');
    expect(get(drag)?.ids).toEqual(['a']);
    expect(document.querySelector('.drag-layer .ghost')).not.toBeNull();
    expect(document.querySelectorAll('.drag-layer [data-ghost-stack]')).toHaveLength(0);
    expect(document.querySelector('.drag-layer [data-ghost-count]')).toBeNull();
  });

  it('copy shows + and count', async () => {
    for (const id of ['a', 'b', 'f1']) toggleNode(id, true);
    render(DragLayer, { tabId: 't1' });
    await dragFrom('a', { ctrlKey: true });
    expect(get(drag)?.copy).toBe(true);
    expect(document.querySelector('.drag-layer .ghost .badge')?.textContent).toBe('+');
    expect(document.querySelector('.drag-layer .ghost [data-ghost-count]')?.textContent).toBe('3');
    expect(document.querySelectorAll('.drag-layer [data-ghost-stack]')).toHaveLength(2);
  });
});

// R25-5, R25-6: the marks that say where a drop lands, and how long to hold, are seen on every theme.
describe('DragLayer: its marks in every preset, light and dark', () => {
  const css = readFileSync(resolve(process.cwd(), 'src/lib/editor/drag/DragLayer.svelte'), 'utf8').split('<style>')[1].replace(/\/\*[\s\S]*?\*\//g, '');
  /** The token `property` of the rule `selector` is set to ('' when it isn't a plain token). */
  const token = (selector: string, property: string) => {
    const rule = css.split('}').map((r) => r.split('{')).find(([s]) => s.trim() === selector)?.[1] ?? '';
    return new RegExp(`(?:^|[;\\s])${property}:\\s*var\\((--[a-z-]+)\\);`).exec(rule)?.[1] ?? '';
  };
  /** Each preset and mode with its colours, --text-primary (set by the mode alone) included. */
  const themes = THEME_PRESET_IDS.flatMap((id) => (['light', 'dark'] as const).map((mode) => ({
    name: `${id} ${mode}`, t: { ...themeTokens(id, mode)!, '--text-primary': TEXT_PRIMARY[mode] } as Record<string, string>
  })));
  /** 0 for a colour that isn't one plain colour on this theme (a gradient). */
  const ratio = (a: string, b: string) => (/^#[0-9a-f]{6}$/i.test(a) ? contrastRatio(a, b) : 0);

  it('the drop marker is at least 3 to 1 on the page and on a panel', () => {
    const colour = token('.marker', 'background');
    for (const { name, t } of themes)
      for (const under of ['--bg-primary', '--bg-secondary']) expect(ratio(t[colour] ?? '', t[under]), `${name}, on ${under}`).toBeGreaterThanOrEqual(3);
  });

  it("the bar that fills while you hold is at least 3 to 1 on the tile's tint, as well as on the page and a panel", () => {
    const colour = token('.cue-progress', 'background');
    const tint = Number(/\.cue\.hold\s*\{[^}]*var\(--accent-solid\) (\d+)%/.exec(css)?.[1]) / 100;
    expect(tint).toBeGreaterThan(0);
    for (const { name, t } of themes)
      for (const under of ['--bg-primary', '--bg-secondary']) {
        expect(ratio(t[colour] ?? '', t[under]), `${name}, on ${under}`).toBeGreaterThanOrEqual(3);
        expect(ratio(t[colour] ?? '', mixColours(t[under], t['--accent-solid'], tint)), `${name}, on ${under} tinted`).toBeGreaterThanOrEqual(3);
      }
  });

  it("the read-out of a folder's size while it is resized is at least 4.5 to 1 on its own fill", () => {
    const colour = token('.reason.readout', 'color'), fill = token('.reason.readout', 'background');
    for (const { name, t } of themes) expect(ratio(t[colour] ?? '#ffffff', t[fill]), name).toBeGreaterThanOrEqual(4.5);
  });
});
