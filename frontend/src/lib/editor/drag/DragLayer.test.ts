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
import { colorPalette } from '#lib/constants/colors.ts';
import { containerMetrics } from '#lib/layout/geometry.ts';
import { DASHBOARD_LAYER_LIGHT, dashboardGround, deriveFolderColours, outlineLook } from '#lib/layout/folderColours.ts';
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

// F2, F3: the focus ring round a tile, a closed folder and a tab, and the outlines that show where a dragged tile lands
// and what it pushes, stand out 3 to 1 (R10) from what is behind them in all 16 presets. They lie on the dashboard's
// own layer, which is dark in light themes too, on a folder, or on the tab bar (the page's colour once it sticks).
const read = (path: string) => readFileSync(resolve(process.cwd(), 'src', path), 'utf8');
const css = (path: string) => read(path).replace(/^[\s\S]*<style>/, '').replace(/\/\*[\s\S]*?\*\//g, '');
/** The last block of the rule whose selector list has `selector`. */
function block(path: string, selector: string): string {
  const rules = css(path).split('}').map((r) => r.split('{'));
  const own = rules.filter(([s]) => s.split(',').some((x) => x.trim() === selector));
  expect(own.length, `${selector} in ${path}`).toBeGreaterThan(0);
  return own.at(-1)![1];
}
const root = Object.fromEntries([...read('app.css').matchAll(/^\s*(--ring-[a-z]+):\s*(#[0-9a-f]{6});/gm)].map((m) => [m[1], m[2]]));
/** The colours a rule draws with: its fill, borders, outlines and shadows. */
const tones = (rule: string, t: Record<string, string>) =>
  [...rule.matchAll(/(?:^|[\s;])(?:background|border(?:-color)?|outline|box-shadow):[^;]*/g)]
    .flatMap(([d]) => [...d.matchAll(/var\((--[a-z-]+)\)/g)].map((m) => t[m[1]]))
    .filter((c) => /^#[0-9a-f]{6}$/i.test(c ?? ''));

/** How strongly the rule draws (its opacity; 1 when it sets none). */
const strength = (path: string, selector: string) => Number(/(?:^|[;\s])opacity: ([\d.]+)/.exec(block(path, selector))?.[1] ?? 1);

const LAYER = '#0f172a'; // Dashboard .canvas-panel and .dashboard-header: rgba(15, 23, 42, …)
const themes = THEME_PRESET_IDS.flatMap((id) => (['light', 'dark'] as const).map((mode) => {
  const t = { ...root, ...themeTokens(id, mode)!, '--text-primary': TEXT_PRIMARY[mode] } as Record<string, string>;
  return { name: `${id} ${mode}`, t, canvas: mixColours(t['--bg-primary'], LAYER, 0.7), bar: mixColours(t['--bg-primary'], LAYER, 0.8) };
}));

/** Keyboard rings that were in the accent alone (Task 9.55 review, b). */
const FOLDER = 'lib/components/layout/Folder.svelte';
const RINGS: [string, string, string][] = [
  ["the focus ring of the red mark in a folder's bar", FOLDER, '.bar-mark:focus-visible'],
  ['the focus ring of "make this folder big enough" in the bar', FOLDER, '.bar-box-notes button:focus-visible'],
  ["the focus ring of the note that a folder's colour can't be read", FOLDER, '.folder-header > .look-note:focus-visible'],
  ["the focus ring of the note that a folder's background couldn't be loaded", FOLDER, '.folder-header > :global(.bg-failed-badge:focus-visible)'],
  ['the focus ring of a mark in the bar of a folder open in a folder', FOLDER, '.note-icon:focus-visible'],
  ["the focus ring of a folder's notes", FOLDER, '.box-notes:focus-visible'],
  ['the focus ring of the button in a note', FOLDER, '.box-note button:focus-visible'],
  ['the focus ring of "more pages"', FOLDER, '.more-pages:focus-visible'],
  ["the focus ring of Recently used's tiles", 'lib/components/Entry.svelte', '.recent-chip:focus-visible'],
  ["the focus ring of Recently used's options button", 'lib/components/RecentRow.svelte', '.recent-menu-btn:focus-visible']
];

describe('marks on a dashboard, in all 16 presets', () => {
  it.each(RINGS)('%s is at least 3 to 1 on a note, on a folder in any colour and on any picture', (_what, path, selector) => {
    const rule = block(path, selector);
    const fill = (name: string) => new RegExp(`--${name}-solid: (#[0-9a-f]{6});`).exec(read('app.css'))![1]; // the same in every preset
    const unders = [fill('danger'), fill('warning'), '#000000', '#767676', '#ffffff', ...colorPalette.map((c) => c.value)];
    for (const { name, t } of themes)
      for (const under of unders) expect(Math.max(0, ...tones(rule, t).map((c) => contrastRatio(c, under))), `${name}, on ${under}`).toBeGreaterThanOrEqual(3);
  });

  it("the Recently used strip, which scrolls, leaves a chip's ring its 4px and takes them back from its own place", () => {
    const strip = block('lib/components/RecentRow.svelte', '.recent-tiles');
    expect(block('lib/components/Entry.svelte', '.recent-chip:focus-visible')).toContain('0 0 0 4px');
    for (const d of ['margin: -4px;', ' padding: 4px;', 'scroll-padding: 4px;']) expect(strip).toContain(d);
  });

  it('covers 16, and the layer is the one the dashboard draws', () => {
    expect(themes).toHaveLength(16);
    expect(block('lib/components/Dashboard.svelte', '.canvas-panel')).toContain('rgba(15, 23, 42, var(--overlay-opacity, 0.7))');
    expect(block('lib/components/Dashboard.svelte', '.dashboard-header')).toContain('rgba(15, 23, 42, 0.8)');
  });

  it.each([
    ["a tile's focus ring", 'lib/components/Entry.svelte', '.entry:focus-visible'],
    ["a closed folder's focus ring", 'lib/components/layout/Folder.svelte', '.folder.tile-face:not(.tabbed):focus-visible'],
    ["a tab's focus ring", 'lib/components/Dashboard.svelte', '.tab:focus-visible'],
    ['where a dragged tile lands', 'lib/editor/drag/DragLayer.svelte', '.target'],
    ['what it pushes', 'lib/editor/drag/DragLayer.svelte', '.push'],
    ['the drop marker', 'lib/editor/drag/DragLayer.svelte', '.marker'],
    ["a search's found item", 'lib/components/Dashboard.svelte', ':global([data-search-hit])'],
    ['a new copy', 'app.css', '[data-copy-hit]'],
    ["the canvas's own focus ring", 'lib/components/Dashboard.svelte', '.canvas-panel.editing:focus-visible'],
    ["the focus ring of the tab bar's arrows", 'lib/components/tabbar/TabRail.svelte', '.rail-arrow:focus-visible::after'],
    ['a cut item', 'app.css', '[data-cut]'],
    ["a tick box's focus ring", 'lib/components/editor/TickBox.svelte', '.tick-box:focus-visible'],
    ["an edit handle's focus ring", 'lib/components/editor/EditHandle.svelte', '.edit-handle:focus-visible'],
    ["the focus ring of an open folder's name", 'lib/components/layout/Folder.svelte', '.title-close:focus-visible'],
    ["the focus ring of an open folder's buttons", 'lib/components/layout/Folder.svelte', '.folder-controls button:focus-visible'],
    ["the focus ring of a folder's page buttons", 'lib/components/layout/PageNav.svelte', '.page-nav button:focus-visible'],
    ["a folder's page shown", 'lib/components/layout/PageNav.svelte', '.page-nav button.current'],
    ["a folder's page shown, in its name bar", 'lib/components/layout/PageNav.svelte', '.inplace-pages button.current'],
    ["a folder's page a drag holds", 'lib/components/layout/PageNav.svelte', '.page-bar button.holding'],
    ["a folder's page a drag holds, in its name bar", 'lib/components/layout/PageNav.svelte', '.inplace-pages button.holding'],
    ['the folder or tile a drag is over', 'lib/editor/drag/DragLayer.svelte', '.cue'],
    ["the edge of a folder open in a folder, in edit mode", 'lib/components/layout/Folder.svelte', '.max-outline'],
    ["the same folder's maximum, ticked", 'lib/components/layout/Folder.svelte', '.max-shown'],
    ...RINGS
  ])('%s is at least 3 to 1 on the canvas, a folder and the tab bar', (_what, path, selector) => {
    const rule = block(path, selector);
    for (const { name, t, canvas, bar } of themes)
      for (const [where, under] of [['the canvas', canvas], ['a folder', t['--bg-secondary']], ['the tab bar', bar], ['the tab bar once it sticks', t['--bg-primary']]]) {
        const best = Math.max(0, ...tones(rule, t).map((c) => contrastRatio(c, under)));
        expect(best, `${name}, on ${where}`).toBeGreaterThanOrEqual(3);
      }
  });

  // Words straight on the layer or on a background picture: on the panel look, whose text colours are right on it.
  it.each([
    ['"No tiles yet" on an empty tab', 'lib/components/layout/TabCanvas.svelte', '.tab-canvas > :global(.empty-state)'],
    ['"No tabs yet" on an empty dashboard', 'lib/components/Dashboard.svelte', '.empty-dashboard'],
    ['"Refreshing layout…" on a tab', 'lib/components/layout/TabCanvas.svelte', '.refreshing'],
    ['"Refreshing layout…" and "Starting the edit session…"', 'lib/components/Dashboard.svelte', '.layout-refreshing']
  ])('%s: its words are at least 4.5 to 1 on a panel of their own', (_what, path, selector) => {
    expect(block(path, selector)).toMatch(/background: var\(--bg-secondary\)/);
    for (const { name, t } of themes) expect(contrastRatio(t['--text-secondary'], t['--bg-secondary']), name).toBeGreaterThanOrEqual(4.5);
  });

  it("what lies on a folder's own picture is at least 4.5 to 1 on a panel of its own, resting and hovered, and nothing on it takes room", () => {
    for (const [path, selector] of [[FOLDER, '.on-picture'], [FOLDER, '.folder-controls button.on-picture'], ['lib/components/layout/PageNav.svelte', '.page-nav.on-picture button'],
      ['lib/components/layout/PageNav.svelte', '.page-nav.on-picture .nav-gap'], ['lib/components/layout/TileContent.svelte', '.on-picture'],
      ['lib/components/layout/PreviewMini.svelte', '.on-picture'], [FOLDER, '.shape-tab :global(.tab-icon.on-picture)']]) {
      const rule = block(path, selector);
      expect(rule, selector).toMatch(/background: var\(--bg-secondary\);\s*color: var\(--text-primary\);/);
      expect(rule, selector).not.toMatch(/padding|margin|border:|width|height|font/);
      expect(strength(path, selector), selector).toBe(1);
    }
    expect(block(FOLDER, '.folder-controls button.on-picture:hover')).toContain('background: var(--bg-tertiary)');
    expect(block('lib/components/layout/PageNav.svelte', '.page-nav.on-picture button:hover')).toContain('background: var(--bg-tertiary)');
    for (const { name, t } of themes)
      for (const panel of ['--bg-secondary', '--bg-tertiary']) expect(contrastRatio(t['--text-primary'], t[panel]), `${name} ${panel}`).toBeGreaterThanOrEqual(4.5);
  });

  // Cut by the name's own box, the "…" of a two-line name is drawn beside the panel, lost on a bright picture.
  it('a long name on a picture is cut inside its panel, in one line or two, so its "…" is on the panel', () => {
    const tile = 'lib/components/layout/TileContent.svelte';
    for (const d of ['overflow: hidden', 'text-overflow: ellipsis']) expect(block(tile, '.tc-name > .on-picture')).toContain(`${d};`);
    // Wherever a name has two lines its panel has the same two: the same rules, and the same one-line exception.
    const css = read(tile).replace(/\/\*[\s\S]*?\*\//g, '');
    for (const where of ['.small .tc-name', ':global(.tab-canvas[data-stacked]) .tc-name']) {
      const shows = (sel: string) => [...css.matchAll(/([^{}]+)\{([^{}]*)\}/g)].filter((m) => m[1].split(',').some((x) => x.trim() === sel))
        .flatMap((m) => m[2].match(/(?:display|-webkit-line-clamp): [^;]+/g) ?? []);
      expect(shows(where), where).toEqual(['display: -webkit-box', '-webkit-line-clamp: 2', 'display: block']);
      expect(shows(`${where} > .on-picture`), where).toEqual(shows(where));
    }
  });

  it("an uncoloured outline on a picture has two tones, one of them at least 3 to 1 on any picture", () => {
    const shape = 'lib/components/layout/FolderShape.svelte';
    const under = /stroke: var\((--[a-z-]+)\)/.exec(block(shape, '.line-under'))![1];
    const line = /twoTone \? 'var\((--[a-z-]+)\)'/.exec(read(shape))![1];
    for (const { name, t } of themes)
      for (let g = 0; g < 256; g++) {
        const on = '#' + g.toString(16).padStart(2, '0').repeat(3);
        expect(Math.max(contrastRatio(t[line], on), contrastRatio(t[under], on)), `${name}, on ${on}`).toBeGreaterThanOrEqual(3);
      }
  });

  it('an outlined folder\'s text and uncoloured line on the dashboard are at least 4.5 to 1, its fainter page numbers, "…" and "−" too', () => {
    const faint = ['.page-bar button', '.nav-gap'].map((sel) => strength('lib/components/layout/PageNav.svelte', sel));
    const minus = strength('lib/components/layout/Folder.svelte', '.folder-controls button');
    for (const { name, canvas } of themes) {
      const mode = name.endsWith('light') ? 'light' : 'dark';
      const { text } = outlineLook('auto', dashboardGround(mode));
      for (const o of [1, ...faint, minus]) expect(contrastRatio(mixColours(canvas, text, o), canvas), `${name}, at ${o}`).toBeGreaterThanOrEqual(4.5);
      // An icon that stands out on the lightest layer does on each.
      if (mode === 'light') expect(contrastRatio('#ffffff', DASHBOARD_LAYER_LIGHT), name).toBeLessThanOrEqual(contrastRatio('#ffffff', canvas) + 0.01);
    }
  });

  it('page numbers and "…" on a filled folder in each colour of the colour picker are at least 4.5 to 1', () => {
    for (const sel of ['.page-bar button', '.nav-gap']) {
      const o = strength('lib/components/layout/PageNav.svelte', sel);
      for (const { value } of colorPalette) {
        const { text, front, base } = deriveFolderColours(value, 'auto');
        for (const { name, canvas } of themes)
          for (const panel of [front, base]) {
            const under = mixColours(canvas, panel, 0.95); // a folder's opacity unless chosen
            expect(contrastRatio(mixColours(under, text, o), under), `${sel} on ${value}, ${name}`).toBeGreaterThanOrEqual(4.5);
          }
      }
    }
  });

  it("an open outlined folder's warning marks are white on a fill of their own on the dashboard", () => {
    const red = '.bar-on-dashboard > .folder-header .bar-mark';
    const amber = '.bar-on-dashboard > .inplace-header > .note-icon:not(.danger) :global(svg)';
    expect(block('lib/components/layout/Folder.svelte', red)).toMatch(/color: #fff;\s*background: var\(--danger-solid\)/);
    expect(block('lib/components/layout/Folder.svelte', amber)).toContain('background: var(--warning-solid)');
    for (const name of ['danger', 'warning']) {
      const fill = new RegExp(`--${name}-solid: (#[0-9a-f]{6});`).exec(read('app.css'))![1]; // the same in every preset
      expect(contrastRatio('#ffffff', fill), name).toBeGreaterThanOrEqual(4.5);
    }
  });

  it("a tab's \"colour can't be read\" note is a banner, its words at least 4.5 to 1", () => {
    expect(read('lib/components/Dashboard.svelte')).toContain('<p class="status-banner boxed tone-error tab-colour-note"');
    expect(block('app.css', '.status-banner')).toContain('color-mix(in srgb, var(--banner-tone) 15%, var(--bg-secondary))');
    const red = /--color-error: (#[0-9a-f]{6});/.exec(read('app.css'))![1]; // the same in every preset
    for (const { name, t } of themes)
      expect(contrastRatio(t['--text-primary'], mixColours(t['--bg-secondary'], red, 0.15)), name).toBeGreaterThanOrEqual(4.5);
  });

  it("a new copy that is the open tab has the mark's second tone in place of its glow", () => {
    expect(block('app.css', '[data-copy-hit]')).toContain('box-shadow: 0 0 0 3px var(--on-accent)');
    expect(block('lib/components/Dashboard.svelte', '.tab.active:global([data-copy-hit])')).toContain('box-shadow: 0 0 0 3px var(--on-accent)');
  });

  it("a shaped folder's own ring is in the same two colours", () => {
    expect(block('lib/components/layout/FolderShape.svelte', '.ring-outer')).toContain('var(--ring-under)');
    expect(block('lib/components/layout/FolderShape.svelte', '.ring-inner')).toContain('var(--ring-over)');
  });
});
