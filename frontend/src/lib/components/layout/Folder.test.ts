// ONE Folder component draws every folder, everywhere — minimised (a tile of its size with
// its name and up to four icons), open (a box with a title bar, one page of items at its contents
// size, and a page bar only when there is more than one page) and a folder inside a folder opened in
// place (its block among the box's items). No pop-over and no maximise.
import { describe, it, expect, beforeEach, afterEach, onTestFinished, vi } from 'vitest';
import { READ_FORMAT } from '#lib/generated/wire.ts';
import { readFileSync } from 'node:fs';
import { resetShownChainsForTests, shownChainKeysForTests } from './Folder.svelte';
import { render, screen, fireEvent, within } from '@testing-library/svelte';
import { tick } from 'svelte';
import { addIcon } from '@iconify/svelte';
import { brandColourOn } from '#lib/utils/iconColors.ts';
import { parseHex } from '#lib/utils/colorContrast.ts';
import { get } from 'svelte/store';
import TabCanvas from './TabCanvas.svelte';
import { config, layoutDoc } from '#lib/stores/config.ts';
import { isAuthenticated } from '#lib/stores/auth.ts';
import { editMode } from '#lib/stores/editMode.ts';
import {
  folderNavFor, folderViewFor, setFolderView, setFolderPage, resetFolderViewsForTests
} from '#lib/stores/folderView.ts';
import {
  clearDragOpens, closeInPlace, dragOpenLayer, inPlacePagesFor, openChildOf, openInPlace, openInPlaceFor, resetOpenInPlaceForTests, setDragOpens, setDragPage
} from '#lib/stores/openInPlace.ts';
import type { TreeDashboard, TreeTab } from '#lib/types/layout.ts';
import { abandon, apply, begin, end, park, session, resetEditSessionForTests } from '#lib/stores/editSession.ts';
import { closeConfirmModal } from '#lib/stores/confirmModal.ts';
import { selectedNodes, clearSelection, toggleNode } from '#lib/stores/nodeSelection.ts';
import { toast } from '#lib/stores/toast.ts';
import { editorDialog, editorMenu } from '#lib/editor/editorUi.ts';
import HoverCard from '../shared/HoverCard.svelte';
import { resetHoverCard, HOVER_DELAY_MS } from '#lib/utils/hoverCard.ts';
import { COLLAPSED_HINT } from '#lib/editor/resize.ts';
import { openFolderContentBox } from '#lib/layout/geometry.ts';
import { boxNotes, notesHeightPx } from '#lib/layout/folderNotes.ts';
import { NOTE_TEXT } from '#lib/layout/barNoteTexts.ts';
import { failedBackgroundPictures } from '#lib/stores/backgroundErrors.ts';
import { allowOddConfigThisTest } from '../../../test/configShapeCheck';

let width = 1440; // 30 px cells: a Medium item (4 cells) is 120 px
class FakeRO {
  cb: ResizeObserverCallback;
  constructor(cb: ResizeObserverCallback) { this.cb = cb; }
  observe(el: Element) {
    this.cb([{ target: el, contentRect: { width } } as unknown as ResizeObserverEntry], this as unknown as ResizeObserver);
  }
  unobserve() {}
  disconnect() {}
}
const tile = (id: string, x = 0, y = 0): any => ({ kind: 'link', id, name: id, link: { url: 'http://x.test', statusCheck: false }, icon: 'mdi:home', size: 'medium', placement: { x, y } });
const kid = (id: string, extra: any = {}): any => ({ kind: 'link', id, name: id, link: { url: 'http://x.test', statusCheck: false }, icon: 'mdi:home', size: 'medium', ...extra });
const kids = (n: number, prefix = 'k') => Array.from({ length: n }, (_, i) => kid(`${prefix}${i + 1}`));
const sub = (id: string, children: any[], extra: any = {}): any => ({
  kind: 'folder', id, name: id, size: 'medium', ...extra, folder: { open: true, contentSize: 'medium', items: children, showTitle: true, stopsStatusChecks: false, ...extra.folder }
});
/** A 12 x 6 open folder in 3.1 cells (24 x 12 here) at 30 px cells: content 702 x 302 px → 5 Medium items a row, 2 rows (10 a page). */
const folder = (id: string, children: any[], extra: any = {}): any => ({
  kind: 'folder', id, name: id, size: 'medium',
  placement: { x: 0, y: 0, w: 12, h: 6 }, ...extra, folder: { open: true, contentSize: 'medium', items: children, showTitle: true, stopsStatusChecks: false, ...extra.folder }
});
/**
 * The fixtures' tab placements are written in 3.1's 24-column cells; mk doubles them in place onto the
 * 48-column grid, as 3.2 converts every 3.1 layout (so each case also checks a converted layout).
 */
function mk(children: any[]): { dash: TreeDashboard; tab: TreeTab } {
  for (const c of children) {
    const pl = c?.placement;
    if (pl && typeof pl === 'object' && !pl.__doubled) {
      for (const k of ['x', 'y', 'w', 'h']) if (typeof pl[k] === 'number') pl[k] *= 2;
      Object.defineProperty(pl, '__doubled', { value: true, enumerable: false });
    }
  }
  const tab: TreeTab = { id: 't1', name: 'Main', stopsStatusChecks: false, items: children };
  // The pictures of yours the tests point at, as the server sends them with the dashboard (phase 3.2b step 12).
  return { dash: { id: 'd1', name: 'Home', path: '/home', position: 0, revision: 1, adminOnly: false, display: { animatedFolderBackgrounds: true, animations: 'on', stickyBars: true }, backgrounds: [], icons: [{ ref: 'yours:f', address: '/pictures/f.png' }, { ref: 'yours:gone', address: '/pictures/gone.png' }, { ref: 'yours:s', address: '/pictures/s.png' }], tabs: [tab] }, tab };
}
async function renderTab(children: any[]) {
  const { dash, tab } = mk(children);
  config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash] } as any);
  const r = render(TabCanvas, { dashboard: dash, tab });
  await tick();
  return { ...r, dash, tab };
}
async function renderEditing(children: any[]) {
  const { dash } = mk(children);
  config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash] } as any);
  begin('d1');
  editMode.set(true);
  const d = get(session)!.draft;
  const r = render(TabCanvas, { dashboard: d, tab: d.tabs[0], editing: true });
  await tick();
  return r;
}
const el = (c: ParentNode, id: string) => c.querySelector(`[data-node-id="${id}"]`) as HTMLElement;
const page = (c: ParentNode) => c.querySelector('[data-folder-page]') as HTMLElement;
const shownIds = (c: ParentNode) =>
  Array.from(page(c).querySelectorAll('[data-container-id] > [data-node-id]')).map((e) => e.getAttribute('data-node-id'));

beforeEach(() => {
  resetShownChainsForTests();
  width = 1440;
  localStorage.clear();
  resetFolderViewsForTests();
  resetOpenInPlaceForTests();
  editMode.set(false);
  resetEditSessionForTests();
  clearSelection();
  vi.stubGlobal('ResizeObserver', FakeRO);
});
afterEach(() => { vi.unstubAllGlobals(); config.set(null); editMode.set(false); isAuthenticated.set(false); });

describe('minimised: a tile of its size with its name and up to four icons', () => {
  const min = (children: any[], extra: any = {}) => folder('f', children, { ...extra, folder: { open: false, ...extra.folder } });
  it('shows the name and four icons for six children', async () => {
    const { container } = await renderTab([min(kids(6))]);
    const t = el(container, 'f').querySelector('.folder-collapsed-tile') as HTMLElement;
    expect(within(t).getByText('f')).toBeInTheDocument();
    expect(t.querySelectorAll('.preview-cell')).toHaveLength(4);
  });
  it('the name is above the icons (as on every tile)', async () => {
    const { container } = await renderTab([min(kids(2))]);
    const t = el(container, 'f').querySelector('.folder-collapsed-tile') as HTMLElement;
    const name = t.querySelector('.collapsed-name')!;
    const grid = t.querySelector('.preview-grid')!;
    expect(name.compareDocumentPosition(grid) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });
  it('"Empty folder" for no children; a folder whose children cannot be drawn says so instead', async () => {
    const { container, unmount } = await renderTab([min([])]);
    expect(within(el(container, 'f')).getByText('Empty folder')).toBeInTheDocument();
    unmount();
    allowOddConfigThisTest('a folder child the page cannot draw: the page says so instead of drawing nothing');
    const r = await renderTab([min([{ bad: true }])]);
    expect(within(el(r.container, 'f')).getByText(/Can't display this folder's contents/)).toBeInTheDocument();
  });
  it('a Small and a Small+ folder use the short notes (Small+ follows Small\'s text rules); Medium+ the long ones', async () => {
    for (const [size, note] of [['small', 'Empty'], ['smallplus', 'Empty'], ['mediumplus', 'Empty folder']] as const) {
      const { container, unmount } = await renderTab([min([], { size })]);
      expect(within(el(container, 'f')).getByText(note, { exact: true }), size).toBeInTheDocument();
      unmount();
    }
  });
  it('is a button named for the folder and its item count; no pop-over (aria-haspopup) any more', async () => {
    await renderTab([min(kids(3))]);
    const b = screen.getByRole('button', { name: 'f, folder with 3 tiles' });
    expect(b.hasAttribute('aria-haspopup')).toBe(false);
  });
  it('on a tab it is its own size at the top-left of the space it keeps (Large: 8 x 8)', async () => {
    const { container } = await renderTab([min(kids(1), { size: 'large' })]);
    expect(el(container, 'f').style.gridColumn).toBe('1 / span 8');
    expect(el(container, 'f').style.gridRow).toBe('1 / span 8');
  });
});

describe('opening in place: click, Enter and the restore control; neighbours never move', () => {
  it('a click opens it in place into the space it kept; the neighbour is unmoved; this browser remembers', async () => {
    const { container } = await renderTab([folder('f', kids(3), { folder: { open: false } }), tile('n', 14, 0)]);
    const before = el(container, 'n').getAttribute('style');
    expect(el(container, 'f').style.gridColumn).toBe('1 / span 4');
    await fireEvent.click(screen.getByRole('button', { name: /^f, (?:empty )?folder/ }));
    expect(el(container, 'f').style.gridColumn).toBe('1 / span 24');
    expect(el(container, 'f').style.gridRow).toBe('1 / span 12');
    expect(el(container, 'n').getAttribute('style')).toBe(before);
    expect(get(folderViewFor('d1'))).toEqual({ f: true });
    expect(document.querySelector('[role="dialog"]')).toBeNull(); // nothing pops over
  });
  it('Enter (and Space) open it in place too', async () => {
    const { container } = await renderTab([folder('f', kids(3), { folder: { open: false } })]);
    await fireEvent.keyDown(screen.getByRole('button', { name: /^f, (?:empty )?folder/ }), { key: 'Enter' });
    expect(el(container, 'f').style.gridColumn).toBe('1 / span 24');
  });
  it('the title bar has Minimise (no Maximise); minimising lasts this visit only (never stored); Restore brings the saved default back', async () => {
    const { container } = await renderTab([folder('f', kids(3)), tile('n', 14, 0)]);
    expect(screen.queryByRole('button', { name: 'Maximise folder' })).toBeNull();
    const before = el(container, 'n').getAttribute('style');
    await fireEvent.click(screen.getByRole('button', { name: 'Minimise f' }));
    expect(el(container, 'f').classList.contains('collapsed')).toBe(true);
    expect(el(container, 'f').style.gridColumn).toBe('1 / span 4');
    expect(el(container, 'n').getAttribute('style')).toBe(before);
    expect(localStorage.getItem('hops.folderView.d1')).toBeNull(); // one state for everyone: not remembered
    await fireEvent.click(screen.getByRole('button', { name: 'Restore f' }));
    expect(el(container, 'f').style.gridColumn).toBe('1 / span 24');
    expect(document.activeElement?.getAttribute('aria-label')).toBe('Minimise f');
  });
  it('an older build\'s stored view is ignored (and removed): the folder starts as saved', async () => {
    localStorage.setItem('hops.folderView.d1', JSON.stringify({ f: 'maximised' }));
    resetFolderViewsForTests();
    const { container } = await renderTab([folder('f', kids(1), { folder: { open: false } })]);
    expect(el(container, 'f').classList.contains('collapsed')).toBe(true);
    expect(localStorage.getItem('hops.folderView.d1')).toBeNull();
  });
});

describe('pages: only the current page renders', () => {
  it('everything fits: one page, no page bar', async () => {
    const { container } = await renderTab([folder('f', kids(10))]);
    expect(shownIds(container)).toHaveLength(10);
    expect(container.querySelector('[data-page-bar]')).toBeNull();
    expect(page(container).getAttribute('data-folder-id')).toBe('f');
    expect(page(container).getAttribute('data-folder-page')).toBe('0');
  });
  it('overfull: a page bar; page 1 holds what fits, › shows the rest; the page lasts the visit (never stored)', async () => {
    const { container } = await renderTab([folder('f', kids(12))]);
    // The bar takes 32 px: 302 - 32 = 270 → still 2 rows of 5 = 10 a page.
    expect(shownIds(container)).toEqual(kids(10).map((k) => k.id));
    expect(container.querySelector('[data-node-id="k11"]')).toBeNull();
    const next = container.querySelector('[data-page-bar="next"]') as HTMLButtonElement;
    // The first page has nothing before it: no ‹ (nor «); the last nothing after it: no › (nor »).
    expect(container.querySelector('[data-page-bar="prev"]')).toBeNull();
    await fireEvent.click(next);
    expect(shownIds(container)).toEqual(['k11', 'k12']);
    expect(page(container).getAttribute('data-folder-page')).toBe('1');
    expect(localStorage.getItem('hops.folderNav.d1')).toBeNull();
    expect(container.querySelector('[data-page-bar="next"]')).toBeNull();
    await fireEvent.click(container.querySelector('[data-page-bar="prev"]')!);
    expect(shownIds(container)).toHaveLength(10);
  });
  it('the page bar names each page; the current one is marked', async () => {
    const { container } = await renderTab([folder('f', kids(25))]);
    const bar = container.querySelector('nav.page-bar') as HTMLElement;
    expect(bar.getAttribute('aria-label')).toBe('f pages');
    await fireEvent.click(within(bar).getByRole('button', { name: 'Page 3' }));
    expect(within(bar).getByRole('button', { name: 'Page 3' }).getAttribute('aria-current')).toBe('page');
    expect(shownIds(container)).toEqual(['k21', 'k22', 'k23', 'k24', 'k25']);
  });
  it('a remembered page past the end (items removed, folder resized) shows the last page', async () => {
    setFolderPage('d1', 'f', 7);
    const { container } = await renderTab([folder('f', kids(12))]);
    expect(shownIds(container)).toEqual(['k11', 'k12']);
  });
  it('a bigger box shows more per page (a 24 x 6 box holds all twelve)', async () => {
    const { container } = await renderTab([folder('f', kids(12), { placement: { x: 0, y: 0, w: 24, h: 6 } })]);
    expect(shownIds(container)).toHaveLength(12);
    expect(container.querySelector('[data-page-bar]')).toBeNull();
  });
  it('items are drawn at the contents size: a Small-contents folder lays out one-cell tracks', async () => {
    const { container } = await renderTab([folder('f', kids(3), { folder: { contentSize: 'small' } })]);
    const flow = page(container).querySelector('[data-container-id="f"]') as HTMLElement;
    expect(flow.style.gridAutoRows).toBe('60px');
    expect(flow.style.gridTemplateColumns).toBe('repeat(11, 60px)'); // 702 px / 60 px
  });
  it('an empty open folder says "Empty folder"', async () => {
    const { container } = await renderTab([folder('f', [])]);
    expect(within(el(container, 'f')).getByText('Empty folder')).toBeInTheDocument();
  });
});

// A folder inside a folder opens IN PLACE: it is drawn in its block of the box's cells, where its tile
// was; items before it stay, items after it flow around it (option B). One open per parent, never
// saved, forgotten on reload. The box is drawn at its saved size, always (batch D): what does not fit pages.
const inPlaceEl = (c: ParentNode, id: string) => c.querySelector(`[data-open-in-place="${id}"]`) as HTMLElement | null;
const head = (c: ParentNode, id: string) => inPlaceEl(c, id)!.querySelector(':scope > .inplace-header') as HTMLElement;
/** The direct items of a box's page (not those inside a folder open in it), by id: their grid area. */
const slotsOf = (c: ParentNode, boxId: string) => {
  const flow = el(c, boxId).querySelector('.folder-body [data-container-id]') as HTMLElement;
  // In tab cells (30 px), whatever track unit the page's grid uses: "x / span w | y / span h".
  const track = Number(/repeat\(\d+, ([\d.]+)px\)/.exec(flow.style.gridTemplateColumns)?.[1] ?? 30);
  const u = Math.round(track / 30) || 1;
  const cells = (v: string) => { const [a, b] = /(\d+) \/ span (\d+)/.exec(v)!.slice(1).map(Number); return `${(a - 1) * u + 1} / span ${b * u}`; };
  return Object.fromEntries(
    Array.from(flow.children).filter((n) => n.hasAttribute('data-node-id')).map((n) => [
      n.getAttribute('data-node-id'), `${cells((n as HTMLElement).style.gridColumn)} | ${cells((n as HTMLElement).style.gridRow)}`
    ])
  );
};
const openSub = (name: string) => fireEvent.click(screen.getByRole('button', { name: new RegExp(`^${name}, (?:empty )?folder`) }));
describe('folders open in place inside a box (view mode)', () => {
  const own = { folder: { itemSizing: 'own' } };
  /** A 24 x 12 cell box at 30 px cells: content 702 px wide, so 5 Medium items a row (23 cells). */
  const tree = (extra: any = {}) => [
    folder('f', [kid('a'), kid('b'), sub('s', kids(5, 'x'), own), kid('c'), kid('d'), kid('e')], { ...extra, folder: { ...own.folder, ...extra.folder } }),
    tile('below', 0, 6)
  ];
  it('a sub-folder shows in the page as its minimised tile, whatever its saved display', async () => {
    const { container } = await renderTab(tree());
    expect(el(container, 's').classList.contains('collapsed')).toBe(true);
    expect(container.querySelector('[data-node-id="x1"]')).toBeNull();
    expect(inPlaceEl(container, 's')).toBeNull();
  });
  /** The same box 8 (3.1) rows tall: room for the sub-folder's block at its size (R6) on its first page. */
  const tall = { placement: { x: 0, y: 0, w: 12, h: 8 } };
  it('opening a sub-folder draws it in place; items before stay, after flow around (option B)', async () => {
    const { container } = await renderTab(tree(tall));
    const shut = slotsOf(container, 'f');
    await openSub('s');
    expect(get(openInPlaceFor('d1'))).toEqual({ f: 's' });
    const box = inPlaceEl(container, 's')!;
    expect(box).not.toBeNull();
    expect(box.getAttribute('data-node-id')).toBe('s'); // an item of the box's page
    expect(el(container, 'f').querySelector('.folder-body')!.contains(box)).toBe(true);
    const open = slotsOf(container, 'f');
    // In tab cells, whatever the page's track unit; compare where things start.
    const start = (v: string) => v.split(' | ').map((p) => Number(/^(\d+)/.exec(p)![1]));
    expect(open.a).toBe(shut.a); // before: unmoved
    expect(open.b).toBe(shut.b);
    // Its block starts where its tile was, else at the first place after it where it fits (it is
    // 4 Mediums across, its default maximum — wider than the room beside a and b).
    const [sx, sy] = start(open.s), [tx, ty] = start(shut.s);
    expect(sy > ty || (sy === ty && sx >= tx)).toBe(true);
    // After it: c, d were beside s on its row; now they flow into the first free places after its block.
    expect(start(open.c)[1]).toBeGreaterThan(start(shut.c)[1]);
    // The order is kept; what no longer fits after it goes to the box's next page (the box never grows: batch D).
    expect(Object.keys(open)).toEqual(['a', 'b', 's', 'c', 'd', 'e'].slice(0, Object.keys(open).length));
    expect(Object.keys(open)).toContain('s');
    // Those not on this page are on the box's next pages, in order: every item reachable once.
    const seenAll = [...Object.keys(open)];
    const pbar = el(container, 'f').querySelector('.folder-body > nav.page-bar') as HTMLElement | null;
    if (Object.keys(open).length < 6) {
      expect(pbar, 'the rest are on a next page').not.toBeNull();
      const cur = Number(pbar!.querySelector('[aria-current="page"]')!.textContent);
      const pages = Number(el(container, 'f').querySelector('.folder-body')!.getAttribute('data-folder-pages') ?? 0) || 99;
      for (let p = cur + 1; p <= pages; p++) {
        const b = within(el(container, 'f').querySelector('.folder-body > nav.page-bar') as HTMLElement).queryByRole('button', { name: `Page ${p}` });
        if (!b) break;
        await fireEvent.click(b);
        seenAll.push(...Object.keys(slotsOf(container, 'f')));
      }
    }
    expect(seenAll).toEqual(['a', 'b', 's', 'c', 'd', 'e']);
    // It holds all its items, at their slots, in its own body.
    expect(Array.from(box.querySelectorAll('.inplace-body [data-node-id]')).map((n) => n.getAttribute('data-node-id'))).toEqual(['x1', 'x2', 'x3', 'x4', 'x5']);
  });
  it('its bar: its name and minimise, compact (no tab); minimise closes it back to its tile', async () => {
    const { container } = await renderTab(tree());
    await openSub('s');
    const h = head(container, 's');
    expect(h.getAttribute('data-folder-bar')).toBe('s');
    expect(within(h).getByText('s')).toBeInTheDocument();
    expect(inPlaceEl(container, 's')!.querySelector('.shape-tab')).toBeNull();
    const controls = h.lastElementChild as HTMLElement;
    expect(controls.classList.contains('folder-controls')).toBe(true);
    await fireEvent.click(within(controls).getByRole('button', { name: 'Minimise s' }));
    expect(get(openInPlaceFor('d1'))).toEqual({});
    expect(inPlaceEl(container, 's')).toBeNull();
    await tick();
    expect(document.activeElement).toBe(el(container, 's').querySelector('.folder-collapsed-tile'));
  });
  it('closing puts every item back (same slots)', async () => {
    const { container } = await renderTab(tree());
    const shut = slotsOf(container, 'f');
    const below = el(container, 'below').getAttribute('style');
    await openSub('s');
    expect(slotsOf(container, 'f')).not.toEqual(shut);
    await fireEvent.click(within(head(container, 's')).getByRole('button', { name: 'Minimise s' }));
    expect(slotsOf(container, 'f')).toEqual(shut);
    expect(el(container, 'below').getAttribute('style')).toBe(below);
  });
  it('one open per parent: opening a sibling closes the first', async () => {
    const { container } = await renderTab([folder('f', [sub('s', kids(2, 'x'), own), sub('t', kids(2, 'y'), own)], own)]);
    await openSub('s');
    await openSub('t');
    expect(get(openInPlaceFor('d1'))).toEqual({ f: 't' });
    expect(inPlaceEl(container, 's')).toBeNull();
    expect(el(container, 's').classList.contains('collapsed')).toBe(true);
    expect(inPlaceEl(container, 't')).not.toBeNull();
  });
  it('opening a folder never draws the box bigger: what no longer fits goes to the next page; boxes below never move', async () => {
    const { container } = await renderTab(tree());
    expect(el(container, 'f').getAttribute('style')).toContain('grid-row: 1 / span 12');
    expect(el(container, 'below').getAttribute('style')).toContain('grid-row: 13 / span 4');
    expect(el(container, 'f').querySelector('.page-bar')).toBeNull();
    await openSub('s');
    await tick();
    expect(el(container, 'f').getAttribute('style')).toContain('grid-row: 1 / span 12');
    expect(el(container, 'below').getAttribute('style')).toContain('grid-row: 13 / span 4');
    // Its block (tiles at their size) is on the page shown; what no longer fits after it is on the next.
    expect(inPlaceEl(container, 's')).not.toBeNull();
    const bar = el(container, 'f').querySelector('.folder-body > .page-bar') as HTMLElement;
    expect(bar).not.toBeNull();
    // Every item is reachable through the page bar; the box is at its saved size on every page.
    const seen: string[] = [];
    for (const b of Array.from(bar.querySelectorAll('.page-num'))) {
      await fireEvent.click(b);
      seen.push(...Object.keys(slotsOf(container, 'f')));
      expect(el(container, 'f').getAttribute('style')).toContain('grid-row: 1 / span 12');
    }
    expect(seen).toEqual(['a', 'b', 's', 'c', 'd', 'e']);
    expect(get(openInPlaceFor('d1'))).toEqual({ f: 's' }); // still open, for when its page shows again
  });
  it('a folder opened inside a folder open in place that no longer fits on its page there: that folder shows the page it is on', async () => {
    // New folder's maximum is 2 x 1 Medium: Nova on its first page; Deep, opened, does not fit after it.
    const nf = sub('nf', [kid('nova'), sub('deep', kids(3, 'd'), own), kid('nile')], { folder: { ...own.folder, maxTiles: { cols: 2, rows: 1 } } });
    const { container } = await renderTab([folder('f', [nf], own)]);
    await openSub('nf');
    await tick();
    await openSub('deep');
    await tick();
    await tick();
    expect(inPlaceEl(container, 'deep')).not.toBeNull();
    expect(Number(inPlaceEl(container, 'nf')!.querySelector(':scope > .inplace-body')!.getAttribute('data-folder-page'))).toBeGreaterThan(0);
  });
  it('a sub-folder that does not fit after the items before it opens on the next page, and that page is shown', async () => {
    // Eight tiles, the sub-folder, six more: a 24 x 8 box (1 row of 5 a page) puts the sub-folder on page 2;
    // opened, it no longer fits after p6..p8 there, so it moves on to page 3 and the box shows page 3.
    const items = [...kids(8, 'p'), sub('s', kids(5, 'x'), own), ...kids(6, 'q')];
    setFolderPage('d1', 'f', 1);
    const { container } = await renderTab([folder('f', items, { ...own, placement: { x: 0, y: 0, w: 12, h: 4 } })]);
    expect(el(container, 'f').querySelector('.page-bar')).not.toBeNull();
    expect(el(container, 's')).not.toBeNull(); // on the page showing
    const style = el(container, 'f').getAttribute('style');
    await openSub('s');
    await tick();
    const box = inPlaceEl(container, 's')!;
    expect(box).not.toBeNull();
    expect(Object.keys(slotsOf(container, 'f'))[0]).toBe('s'); // first on its page
    expect(el(container, 'f').getAttribute('style')).toBe(style); // never bigger
    expect(el(container, 'f').querySelector('.folder-body > .page-bar [aria-current="page"]')!.textContent).toBe('3');
    // Page 2 holds the tiles before it, where they were.
    await fireEvent.click(within(el(container, 'f').querySelector('.folder-body > .page-bar') as HTMLElement).getByRole('button', { name: 'Page 2' }));
    expect(Object.keys(slotsOf(container, 'f'))).toEqual(['p6', 'p7', 'p8']);
  });
  it('an open inner folder holding more than its maximum is drawn at its maximum (4 x 3) and pages its own items; every item is reachable', async () => {
    const { container } = await renderTab([folder('f', [kid('a'), sub('s', kids(40, 'x'), own)], own)]);
    await openSub('s');
    await tick();
    const box = inPlaceEl(container, 's')!;
    expect(box).not.toBeNull();
    // Its page arrows are in its own bar ("‹ n/m ›"), never a page bar under its items.
    const ownBar = box.querySelector(':scope > .inplace-header nav.inplace-pages') as HTMLElement;
    expect(ownBar).not.toBeNull();
    expect(ownBar.getAttribute('aria-label')).toBe('s pages');
    expect(box.querySelector('.inplace-body > nav.page-bar')).toBeNull();
    // « ‹ … x y z … › »: on its first page, the first page marked and no ‹.
    expect(within(ownBar).getByRole('button', { name: 'Page 1' }).getAttribute('aria-current')).toBe('page');
    expect(within(ownBar).queryByRole('button', { name: 'Previous page' })).toBeNull();
    const seen: string[] = [];
    const shownInner = () => Array.from(inPlaceEl(container, 's')!.querySelectorAll('.inplace-body [data-container-id] > [data-node-id]')).map((n) => n.getAttribute('data-node-id')!);
    const pages = Number(box.querySelector('.inplace-body')!.getAttribute('data-folder-pages'));
    expect(pages).toBeGreaterThan(1);
    for (let p = 0; p < pages; p++) {
      if (p > 0) {
        const nav = inPlaceEl(container, 's')?.querySelector(':scope > .inplace-header nav.inplace-pages') as HTMLElement;
        await fireEvent.click(within(nav).getByRole('button', { name: 'Next page' }));
      }
      seen.push(...shownInner());
    }
    expect(seen).toEqual(kids(40, 'x').map((k: any) => k.id));
    // The box keeps its saved size; at its maximum s fits beside a, on the box's one page.
    expect(el(container, 'f').querySelector('.folder-body > nav.page-bar')).toBeNull();
    expect(Object.keys(slotsOf(container, 'f'))).toEqual(['a', 's']);
  });
  it('a hand-chosen page is kept when the box is drawn again (a tab switch): only a NEW open moves it', async () => {
    // The box on page 1 by hand while s, open, is on a later page.
    const items = [...kids(8, 'p'), sub('s', kids(5, 'x'), own), ...kids(6, 'q')];
    openInPlace('d1', 'f', 's');
    setFolderPage('d1', 'f', 0);
    const { container } = await renderTab([folder('f', items, { ...own, placement: { x: 0, y: 0, w: 12, h: 4 } })]);
    await tick();
    expect(el(container, 'f').querySelector('.folder-body > .page-bar [aria-current="page"]')!.textContent).toBe('1');
    expect(inPlaceEl(container, 's')).toBeNull(); // still open, on its own page
    expect(get(openInPlaceFor('d1'))).toEqual({ f: 's' });
  });
  it('the saved layout is never touched: config deep-equal before and after open, close and an inner page flip (view mode)', async () => {
    const { container } = await renderTab([folder('f', [sub('s', kids(40, 'x'), own)], own)]);
    const before = JSON.stringify(get(layoutDoc));
    await openSub('s');
    const bar = inPlaceEl(container, 's')!.querySelector(':scope > .inplace-header nav.inplace-pages') as HTMLElement;
    await fireEvent.click(within(bar).getByRole('button', { name: 'Next page' }));
    await fireEvent.click(within(head(container, 's')).getByRole('button', { name: 'Minimise s' }));
    expect(JSON.stringify(get(layoutDoc))).toBe(before);
  });
  it('the draft is never touched in edit mode: deep-equal before and after open, close and an inner page flip', async () => {
    const { container } = await renderEditing([folder('f', [sub('s', kids(40, 'x'), own)], own)]);
    const draftBefore = JSON.stringify(get(session)!.draft);
    const docBefore = JSON.stringify(get(layoutDoc));
    openInPlace('d1', 'f', 's');
    await tick();
    const bar = inPlaceEl(container, 's')!.querySelector(':scope > .inplace-header nav.inplace-pages') as HTMLElement;
    await fireEvent.click(within(bar).getByRole('button', { name: 'Next page' }));
    await fireEvent.click(within(head(container, 's')).getByRole('button', { name: 'Minimise s' }));
    expect(JSON.stringify(get(session)!.draft)).toBe(draftBefore);
    expect(JSON.stringify(get(layoutDoc))).toBe(docBefore);
    expect(get(session)!.undo).toHaveLength(0);
  });
  it('closing a folder that paged its own items forgets its page: reopened, it shows its first page', async () => {
    const { container } = await renderTab([folder('f', [sub('s', kids(40, 'x'), own)], own)]);
    await openSub('s');
    const bar = () => inPlaceEl(container, 's')!.querySelector(':scope > .inplace-header nav.inplace-pages') as HTMLElement;
    const shownPage = () => inPlaceEl(container, 's')!.querySelector('.inplace-body')!.getAttribute('data-folder-page');
    await fireEvent.click(within(bar()).getByRole('button', { name: 'Next page' }));
    expect(shownPage()).toBe('1');
    await fireEvent.click(within(head(container, 's')).getByRole('button', { name: 'Minimise s' }));
    await openSub('s');
    expect(shownPage()).toBe('0');
  });
  it('three levels open at once: each inside the last, each with its own bar; nothing overlaps its parent\'s items', async () => {
    const { container } = await renderTab([
      folder('f', [kid('a'), sub('s', [kid('m'), sub('s2', [kid('L1', { size: 'large' }), kid('n')], own)], { ...own, size: 'small' })], own)
    ]);
    await openSub('s');
    await openSub('s2');
    expect(get(openInPlaceFor('d1'))).toEqual({ f: 's', s: 's2' });
    const s = inPlaceEl(container, 's')!;
    const s2 = inPlaceEl(s, 's2')!;
    expect(s2).not.toBeNull();
    expect(within(head(s, 's2')).getByText('s2')).toBeInTheDocument();
    expect(s2.querySelector('[data-node-id="L1"]')).not.toBeNull();
    // Never a "no room" note (batch D): what doesn't fit pages.
    expect(container.querySelector('[data-folder-open-no-room]')).toBeNull();
  });
  it('opening never changes the stored layout: the config is deep-equal before and after opening and closing', async () => {
    const { container } = await renderTab(tree(tall));
    const before = JSON.stringify(get(config));
    await openSub('s');
    await fireEvent.click(within(head(container, 's')).getByRole('button', { name: 'Minimise s' }));
    expect(JSON.stringify(get(config))).toBe(before);
    expect(localStorage.getItem('hops.folderNav.d1')).toBeNull(); // nothing about it remembered either
  });
  it('reload forgets inner open folders (new store instance): the box draws as stored', async () => {
    const r = await renderTab(tree());
    await openSub('s');
    r.unmount();
    resetOpenInPlaceForTests(); // a page load: the module's memory starts empty
    const { container } = await renderTab(tree());
    expect(inPlaceEl(container, 's')).toBeNull();
    expect(el(container, 's').classList.contains('collapsed')).toBe(true);
  });
  it('a removed/moved open folder is pruned, no error: the parent redraws closed, and says so', async () => {
    const { container, rerender, dash } = await renderTab(tree());
    await openSub('s');
    toast.clear();
    const gone = { ...dash, tabs: [{ ...dash.tabs[0], items: [folder('f', [kid('a')], own), sub('s', kids(5, 'x'), { ...own, placement: { x: 30, y: 0, w: 12, h: 12 } })] }] };
    config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [gone] } as any);
    await rerender({ dashboard: gone, tab: gone.tabs[0] });
    await tick();
    expect(get(openInPlaceFor('d1'))).toEqual({});
    expect(inPlaceEl(container, 's')).toBeNull();
    expect(get(toast).at(-1)?.message).toMatch(/A folder you had open was changed elsewhere and has been closed/);
  });
  it.each([
    ['leaving edit mode with Discard', async () => { const left = end(); closeConfirmModal('alternate'); expect(await left).toBe(true); }],
    ['leaving the page with Discard', async () => { expect(abandon()).toBe(true); }],
    ['signed out while editing', async () => { expect(park()).toBe(true); }]
  ])('a folder made in the edit and opened, then %s: it goes with the edit, and nothing is said to have been changed elsewhere', async (_, leave) => {
    const { dash } = mk(tree());
    config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash] } as any);
    begin('d1');
    editMode.set(true);
    apply('Add folder', (d) => {
      const n = JSON.parse(JSON.stringify(d));
      n.tabs[0].items[0].folder.items.push(sub('new', kids(1, 'n'), own));
      return n;
    });
    const d = get(session)!.draft;
    const r = render(TabCanvas, { dashboard: d, tab: d.tabs[0], editing: true });
    await tick();
    openInPlace('d1', 'f', 'new');
    await tick();
    expect(inPlaceEl(r.container, 'new')).not.toBeNull();
    toast.clear();
    await leave();
    editMode.set(false);
    r.unmount();
    // View mode draws the saved dashboard, which never had the folder.
    render(TabCanvas, { dashboard: dash, tab: dash.tabs[0] });
    await tick();
    expect(get(toast).map((t) => t.message)).toEqual([]);
    expect(get(openInPlaceFor('d1'))).toEqual({});
  });
  it('closing a folder closes the ones open inside it; minimising the box closes them all: reopened, they show closed', async () => {
    const { container } = await renderTab([
      folder('f', [kid('a'), sub('A', [sub('B', [sub('C', [kid('deep')], own)], own)], own)], own)
    ]);
    await openSub('A');
    await openSub('B');
    await openSub('C');
    expect(get(openInPlaceFor('d1'))).toEqual({ f: 'A', A: 'B', B: 'C' });
    await fireEvent.click(within(head(container, 'B')).getByRole('button', { name: 'Minimise B' }));
    expect(get(openInPlaceFor('d1'))).toEqual({ f: 'A' });
    await openSub('B');
    expect(inPlaceEl(container, 'C')).toBeNull();
    expect(el(container, 'C').classList.contains('collapsed')).toBe(true);
    // The box minimised: every folder open in it closes.
    await openSub('C');
    await fireEvent.click(screen.getByRole('button', { name: 'Minimise f' }));
    await tick();
    expect(get(openInPlaceFor('d1'))).toEqual({});
    await fireEvent.click(screen.getByRole('button', { name: /^f, (?:empty )?folder/ }));
    expect(inPlaceEl(container, 'A')).toBeNull();
    expect(el(container, 'A').classList.contains('collapsed')).toBe(true);
  });
  it('Enter opens it too', async () => {
    const { container } = await renderTab(tree());
    await fireEvent.keyDown(screen.getByRole('button', { name: /^s, (?:empty )?folder/ }), { key: 'Enter' });
    expect(inPlaceEl(container, 's')).not.toBeNull();
  });
  it('an empty sub-folder opens to a block that says "Empty folder"', async () => {
    const { container } = await renderTab([folder('f', [kid('a'), sub('s', [], own)], own)]);
    await openSub('s');
    expect(within(inPlaceEl(container, 's')!).getByText('Empty folder')).toBeInTheDocument();
  });
  it('an untitled sub-folder\'s bar says "Untitled" (muted), and its minimise is named so', async () => {
    const { container } = await renderTab([folder('f', [kid('a'), sub('s', [kid('deep')], { folder: { ...own.folder, showTitle: false } })], own)]);
    await fireEvent.click(screen.getByRole('button', { name: /folder with 1 tile/ }));
    const h = head(container, 's');
    expect(within(h).getByText('Untitled').closest('.nested-name')!.classList.contains('muted')).toBe(true);
    expect(within(h).getByRole('button', { name: 'Minimise Untitled' })).toBeInTheDocument();
  });
  it('a folder of Large items opened in a box too narrow for them opens (never "no room"): its Large tile is drawn smaller and named', async () => {
    // A 6-cell-wide box: the sub-folder's Large tile can't be drawn at its size inside it.
    const { container } = await renderTab([
      folder('f', [sub('s', [kid('L', { size: 'large', name: 'Plex' })], own)], { ...own, placement: { x: 0, y: 0, w: 3, h: 10 } })
    ]);
    await openSub('s');
    expect(inPlaceEl(container, 's')).not.toBeNull();
    expect(inPlaceEl(container, 's')!.querySelector('[data-node-id="L"]')).not.toBeNull();
    expect(container.querySelector('[data-folder-open-no-room]')).toBeNull();
    expect(container.textContent).not.toMatch(/Not enough room/);
    const note = el(container, 'f').querySelector('[data-folder-item-too-big]') as HTMLElement;
    expect(note.getAttribute('role')).toBe('status');
    expect(note.textContent).toMatch(/"Plex" can't be shown at its full size/);
    expect(note.textContent).not.toMatch(/too small/i);
  });
  it('notes never cover an item or each other, and the box is never drawn bigger for them: an item drawn smaller, a sub-folder of Large items open', async () => {
    // A 6-cell-wide box (5 columns of content): its Large tile is drawn smaller, and so is the Large tile
    // inside the sub-folder. One note names both, in a strip below the items, inside the saved box (24 rows
    // high: room for the strip below every item, else the note is in the title bar, A38-1).
    const items = [kid('L', { size: 'large', name: 'Plex' }), sub('s', [kid('in', { size: 'large' })], own), kid('m1'), kid('m2')];
    const { container } = await renderTab([folder('f', items, { ...own, placement: { x: 0, y: 0, w: 3, h: 12 } }), tile('below', 0, 12)]);
    await openSub('s');
    const box = el(container, 'f');
    expect(el(container, 'below').getAttribute('style')).toContain('grid-row: 25 /');
    const strip = box.querySelector('.folder-body > .box-notes') as HTMLElement;
    expect(strip).not.toBeNull();
    const shown = Array.from(strip.querySelectorAll('[role="status"]')).map((n) => n.textContent!.trim());
    // Plex and the Large tile inside s are both on the page, both drawn smaller.
    expect(shown).toHaveLength(1);
    expect(shown[0]).toMatch(/"(in|Plex)".* can't be shown at (?:its|their) full size/);
    expect(shown[0]).not.toMatch(/too small/i);
    expect(container.textContent).not.toMatch(/Not enough room/);
    // The strip is in the flow, after the page (never an overlay on it).
    const page = box.querySelector('.folder-body > .page') as HTMLElement;
    expect(page.compareDocumentPosition(strip) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    // The saved box holds the page's rows, its page bar AND the strip: item rects stay clear of the notes.
    const content = openFolderContentBox({ widthPx: 6 * 30, heightPx: 24 * 30 });
    const flow = page.querySelector('[data-container-id]') as HTMLElement;
    const track = Number(/repeat\(\d+, ([\d.]+)px\)/.exec(flow.style.gridTemplateColumns)![1]);
    const bottom = Math.max(...Array.from(flow.children).map((n) => {
      const [row, h] = /(\d+) \/ span (\d+)/.exec((n as HTMLElement).style.gridRow)!.slice(1).map(Number);
      return (row - 1 + h) * track;
    }));
    const bar = box.querySelector('.folder-body > .page-bar') ? 32 : 0;
    expect(bottom + bar + notesHeightPx(boxNotes({ editing: false, scaled: [{ name: 'in' } as any], belowMin: null }), content.widthPx)).toBeLessThanOrEqual(content.heightPx + 0.5);
    // Plex, drawn smaller, is named on its page (s beside it, or s on the next page: ‹ 2 ›).
    const pbar = box.querySelector('.folder-body > nav.page-bar') as HTMLElement | null;
    if (pbar && within(pbar).queryByRole('button', { name: 'Previous page' })) await fireEvent.click(within(pbar).getByRole('button', { name: 'Previous page' }));
    expect(box.querySelector('.box-notes')!.textContent).toMatch(/"Plex".* can't be shown at (?:its|their) full size/);
  });
  it('a notes strip whose words overflow its room is a tab stop named for its folder and fades at its bottom until scrolled to its end; one that fits is neither', async () => {
    // Task 38 review 3, N4: on overlay-scrollbar screens (macOS, phones) nothing else shows that it scrolls.
    const { container } = await renderTab([
      folder('f', [sub('s', [kid('L', { size: 'large', name: 'Plex' })], own)], { ...own, name: 'Media', placement: { x: 0, y: 0, w: 3, h: 10 } })
    ]);
    await openSub('s');
    const strip = el(container, 'f').querySelector('.folder-body > .box-notes') as HTMLElement;
    expect(strip.textContent).toMatch(/"Plex" can't be shown at its full size/);
    // Its words fit (jsdom lays nothing out: 0 of 0): no tab stop, no fade; it is still a named group.
    expect(strip.getAttribute('role')).toBe('group');
    expect(strip.getAttribute('aria-label')).toBe('Notes for Media');
    expect(strip.hasAttribute('tabindex')).toBe(false);
    expect(strip.hasAttribute('data-notes-overflow')).toBe(false);
    // Its words wrap past its room: 54 px of text in a 30 px strip.
    let top = 0;
    Object.defineProperty(strip, 'scrollHeight', { configurable: true, get: () => 54 });
    Object.defineProperty(strip, 'clientHeight', { configurable: true, get: () => 30 });
    Object.defineProperty(strip, 'scrollTop', { configurable: true, get: () => top });
    await fireEvent.scroll(strip);
    await tick();
    expect(strip.getAttribute('tabindex')).toBe('0');
    expect(strip.getAttribute('aria-label')).toBe('Notes for Media (scroll to read them all)');
    expect(strip.getAttribute('data-notes-overflow')).toBe('more');
    // Scrolled to its end: nothing more below, so no fade; still reachable.
    top = 24;
    await fireEvent.scroll(strip);
    await tick();
    expect(strip.getAttribute('data-notes-overflow')).toBe('end');
    expect(strip.getAttribute('tabindex')).toBe('0');
    // Its words fit again (a wider window): as before.
    Object.defineProperty(strip, 'scrollHeight', { configurable: true, get: () => 30 });
    top = 0;
    await fireEvent.scroll(strip);
    await tick();
    expect(strip.hasAttribute('tabindex')).toBe(false);
    expect(strip.hasAttribute('data-notes-overflow')).toBe(false);
    // The fade is drawn only while there is more below.
    const css = readFileSync('src/lib/components/layout/Folder.svelte', 'utf8');
    expect(css).toMatch(/\.box-notes\[data-notes-overflow='more'\]:not\(:focus-visible\) \{[^}]*mask-image: linear-gradient\(to bottom/);
  });
  it('a focused notes strip stays a tab stop when its words stop overflowing, and loses it on blur (focus is never dropped)', async () => {
    const { container } = await renderTab([
      folder('f', [sub('s', [kid('L', { size: 'large', name: 'Plex' })], own)], { ...own, name: 'Media', placement: { x: 0, y: 0, w: 3, h: 10 } })
    ]);
    await openSub('s');
    const strip = el(container, 'f').querySelector('.folder-body > .box-notes') as HTMLElement;
    let sh = 54;
    Object.defineProperty(strip, 'scrollHeight', { configurable: true, get: () => sh });
    Object.defineProperty(strip, 'clientHeight', { configurable: true, get: () => 30 });
    await fireEvent.scroll(strip);
    await tick();
    strip.focus();
    await tick();
    expect(document.activeElement).toBe(strip);
    sh = 30;
    await fireEvent.scroll(strip);
    await tick();
    expect(strip.hasAttribute('data-notes-overflow')).toBe(false);
    expect(strip.getAttribute('tabindex')).toBe('0');
    expect(document.activeElement).toBe(strip);
    strip.blur();
    await tick();
    expect(strip.hasAttribute('tabindex')).toBe(false);
  });
  it('phone: a folder opened inside a box takes the full width on its own row, its maximum rows tall; more of its items page', async () => {
    width = 400; // 12 phone cells of 33.3 px; the box is the full width: 11 whole cells inside
    const { container } = await renderTab([folder('f', [kid('a'), sub('s', kids(7, 'x'), own), kid('b')], own)]);
    await openSub('s');
    await tick();
    const box = inPlaceEl(container, 's')!;
    expect(box.style.getPropertyValue('--nest-cell')).toBe(`${400 / 12}px`);
    // Its own row, the full width of the box's 11 cells, below the Medium before it.
    expect(box.style.gridColumn).toBe('1 / span 11');
    // Two Mediums across its 10 inner cells, its rows capped by its maximum (and its parent's page):
    // its 7 items page, its navigator in its bar.
    // Exactly 2 across × 2 rows (its parent's page leaves it 2 of its 3 maximum rows) — Task 7 review M2.
    const shown = box.querySelectorAll('.inplace-body [data-node-id]').length;
    expect(shown).toBe(4);
    expect(within(box.querySelector('.inplace-header') as HTMLElement).getByRole('button', { name: /Next page/ })).toBeInTheDocument();
  });
});

describe('every box\'s controls are named for their box: no two controls share a name', () => {
  const names = (c: ParentNode) =>
    Array.from(c.querySelectorAll('button')).map((b) => b.getAttribute('aria-label') ?? b.textContent?.trim() ?? '');
  it('two open folders and a folder open in place: "Minimise <name>" each, every button name unique', async () => {
    openInPlace('d1', 'Lights', 'Lamps');
    const { container } = await renderTab([
      folder('Lights', [kid('a'), sub('Lamps', [kid('b')])]),
      folder('Media', kids(2), { placement: { x: 12, y: 0, w: 12, h: 6 } }),
      folder('', kids(1, 'u'), { id: 'blank', placement: { x: 0, y: 6, w: 12, h: 6 } })
    ]);
    expect(screen.getByRole('button', { name: 'Minimise Lights' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Minimise Media' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Minimise Lamps' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Minimise Untitled' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Minimise folder' })).toBeNull();
    const all = names(container);
    expect(all.length).toBeGreaterThan(3);
    expect(new Set(all).size, `duplicate names: ${all.join(' | ')}`).toBe(all.length);
  });
  it('Restore is "Restore <name>" on the open bar and on the minimised tile', async () => {
    setFolderView('d1', 'Lights', false);
    setFolderView('d1', 'Media', true); // saved minimised, open here: Restore is on its open bar
    const { container } = await renderTab([
      folder('Lights', kids(2)),
      folder('Media', kids(2), { folder: { open: false }, placement: { x: 12, y: 0, w: 12, h: 6 } })
    ]);
    expect(el(container, 'Lights').classList.contains('collapsed')).toBe(true);
    expect(el(container, 'Media').classList.contains('collapsed')).toBe(false);
    const all = names(container);
    expect(new Set(all).size, `duplicate names: ${all.join(' | ')}`).toBe(all.length);
    expect(screen.getByRole('button', { name: 'Restore Lights' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Restore Media' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Restore folder' })).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: 'Restore Lights' }));
    // Back to the saved default (open): focus lands on its own minimise, found by its hook, not its label.
    expect(document.activeElement?.getAttribute('aria-label')).toBe('Minimise Lights');
  });
});

describe('a folder with a blank name is announced as "Untitled", on the tab as inside a folder', () => {
  it('open: its group, its title, its page arrows; minimised: its tile', async () => {
    const { container, unmount } = await renderTab([folder('f', kids(30), { name: ' ' })]);
    expect(el(container, 'f').getAttribute('aria-label')).toBe('Untitled folder');
    expect(screen.getByRole('button', { name: 'Untitled: minimise' })).toBeInTheDocument();
    expect(screen.getByRole('navigation', { name: 'Untitled pages' })).toBeInTheDocument();
    unmount();
    await renderTab([folder('f', kids(3), { name: ' ', folder: { open: false } })]);
    expect(screen.getByRole('button', { name: 'Untitled, folder with 3 tiles' })).toBeInTheDocument();
  });
});

describe('untitled folders (showTitle: false): the bar shows only the controls', () => {
  it('no name in the bar, but Minimise is there; a sub-folder opens in place inside it', async () => {
    const { container } = await renderTab([folder('f', [sub('s', [kid('deep')])], { folder: { showTitle: false }, name: 'Hidden' })]);
    const bar = el(container, 'f').querySelector('.folder-header') as HTMLElement;
    expect(within(bar).queryByText('Hidden')).toBeNull();
    // Named as an inset box is: a hidden title reads "Untitled", as it does there.
    expect(within(bar).getByRole('button', { name: 'Minimise Untitled' })).toBeInTheDocument();
    await fireEvent.click(screen.getByRole('button', { name: /^s, (?:empty )?folder/ }));
    expect(within(bar).queryByText('Hidden')).toBeNull(); // never a breadcrumb in its bar
    expect(bar.getAttribute('data-folder-bar')).toBe('f');
    expect(within(head(container, 's')).getByRole('button', { name: 'Minimise s' })).toBeInTheDocument();
  });
  it('while shapes are not drawn, a "folder-paper" folder draws the same rounded box', async () => {
    const { container } = await renderTab([folder('f', kids(1), { folder: { shape: 'folder-paper' } })]);
    expect(el(container, 'f').classList.contains('folder-style')).toBe(false);
  });
});

describe('a minimised folder can show its own icon', () => {
  addIcon('mdi:home', { body: '<path d="M0 0h24v24H0z"/>', width: 24, height: 24 }); // offline: no fetch
  addIcon('mdi:folder', { body: '<path d="M0 0h24v24H0z"/>', width: 24, height: 24 });
  const min = (extra: any = {}, children: any[] = kids(3)) => folder('f', children, { ...extra, folder: { open: false, ...extra.folder } });
  const tileOf = (c: ParentNode) => el(c, 'f').querySelector('.folder-collapsed-tile') as HTMLElement;
  it('own icon replaces the previews', async () => {
    const { container } = await renderTab([min({ folder: { minimisedIcon: 'own' }, icon: 'yours:f' })]);
    const own = tileOf(container).querySelector('[data-own-icon]')!;
    expect(own.querySelector('img')!.getAttribute('src')).toBe('/pictures/f.png');
    expect(tileOf(container).querySelector('.preview-grid')).toBeNull();
    expect(within(tileOf(container)).getByText('f')).toBeInTheDocument();
  });
  it('an iconify icon is drawn too, on its backing colour', async () => {
    const { container } = await renderTab([min({ folder: { minimisedIcon: 'own' }, icon: 'mdi:home', iconBgColor: '#336699' })]);
    const own = tileOf(container).querySelector('[data-own-icon]') as HTMLElement;
    expect(own.querySelector('svg')).not.toBeNull();
    expect(own.style.backgroundColor).toBe('rgb(51, 102, 153)');
    expect(own.classList.contains('has-bg')).toBe(true);
  });
  it('a brand icon lost on the folder or its icon background: a coloured one is shifted, a black one drawn as a plain icon (A30-6, R29-6, R29-7)', async () => {
    const css = (hex: string) => `rgb(${parseHex(hex)!.join(', ')})`;
    const drawn = async (name: string, extra: object) => {
      addIcon(`simple-icons:${name}`, { body: '<path d="M0 0h24v24H0z"/>', width: 24, height: 24 });
      const { container, unmount } = await renderTab([min({ folder: { minimisedIcon: 'own' }, icon: `simple-icons:${name}`, ...extra })]);
      const colour = (tileOf(container).querySelector('[data-own-icon] svg') as SVGElement).style.color;
      unmount();
      return colour;
    };
    expect(await drawn('github', {})).toBe('');
    for (const extra of [{ color: '#ffffff' }, { iconBgColor: '#ffffff' }]) expect(await drawn('github', extra), JSON.stringify(extra)).toBe(css('#181717'));
    const slack = brandColourOn('simple-icons:slack', '#1e293b', '#ffffff')!; // the dark theme's surface
    expect(slack.toLowerCase()).not.toBe('#4a154b');
    expect(await drawn('slack', {})).toBe(css(slack));
    // The folder's own text colour is no better there (Dark text on the dark theme): shifted, never lost.
    expect(await drawn('github', { textColor: 'dark' })).not.toBe('');
  });
  it('one of your pictures is drawn as its picture, never as an iconify icon too (one pointer)', async () => {
    const { container } = await renderTab([min({ folder: { minimisedIcon: 'own' }, icon: 'yours:f' })]);
    const own = tileOf(container).querySelector('[data-own-icon]')!;
    expect(own.querySelector('img')!.getAttribute('src')).toBe('/pictures/f.png');
    expect(own.querySelector('svg')).toBeNull();
  });
  it('"A folder icon" with no icon set shows a plain folder icon, never the icons inside (no note needed)', async () => {
    for (const editing of [false, true]) {
      const { container, unmount } = editing ? await renderEditing([min({ folder: { minimisedIcon: 'own' } })]) : await renderTab([min({ folder: { minimisedIcon: 'own' } })]);
      const own = tileOf(container).querySelector('[data-own-icon]');
      expect(own, String(editing)).not.toBeNull();
      expect(own!.querySelector('svg')).not.toBeNull();
      expect(own!.querySelector('img')).toBeNull();
      expect(tileOf(container).querySelector('.preview-grid')).toBeNull();
      expect(container.querySelector('[data-own-icon-missing]')).toBeNull();
      expect(within(el(container, 'f')).queryByText(/shows the icons inside/)).toBeNull();
      unmount();
    }
  });
  it('an empty folder set to "A folder icon" with none set shows the folder icon, not "Empty folder"', async () => {
    const { container } = await renderTab([min({ folder: { minimisedIcon: 'own' } }, [])]);
    expect(tileOf(container).querySelector('[data-own-icon] svg')).not.toBeNull();
    expect(within(tileOf(container)).queryByText('Empty folder')).toBeNull();
  });
  it('a closed folder inside a folder, set to "A folder icon" with none set, shows the folder icon', async () => {
    const { container } = await renderTab([folder('f', [sub('s', kids(3), { folder: { minimisedIcon: 'own' } })])]);
    const t = el(container, 's').querySelector('.folder-collapsed-tile') as HTMLElement;
    expect(t.querySelector('[data-own-icon] svg')).not.toBeNull();
    expect(t.querySelector('.preview-grid')).toBeNull();
  });
  it('contents or absent keeps the previews', async () => {
    for (const extra of [{}, { folder: { minimisedIcon: 'contents' } }]) {
      const { container, unmount } = await renderTab([min({ ...extra, icon: 'yours:f' })]);
      expect(tileOf(container).querySelector('.preview-grid')).not.toBeNull();
      expect(tileOf(container).querySelector('[data-own-icon]')).toBeNull();
      unmount();
    }
  });
  it('a Small tile shows the own icon, under its name (as a Small tile shows its icon)', async () => {
    const { container } = await renderTab([min({ folder: { minimisedIcon: 'own' }, icon: 'yours:f', size: 'small' })]);
    expect(tileOf(container).querySelector('[data-own-icon]')).not.toBeNull();
    expect(tileOf(container).querySelector('.preview-grid')).toBeNull();
    expect(tileOf(container).querySelector('.collapsed-name')).not.toBeNull();
  });
  it('a tab look shows it on the front panel, under the name', async () => {
    const { container } = await renderTab([min({ folder: { minimisedIcon: 'own', shape: 'folder-paper' }, icon: 'yours:f' })]);
    const t = tileOf(container);
    expect(t.classList.contains('tabbed')).toBe(true);
    expect(t.querySelector('.collapsed-name')!.compareDocumentPosition(t.querySelector('[data-own-icon]')!) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });
  it('untitled with own still shows its icon', async () => {
    const { container } = await renderTab([min({ folder: { minimisedIcon: 'own', showTitle: false }, icon: 'yours:f' })]);
    expect(tileOf(container).querySelector('[data-own-icon]')).not.toBeNull();
  });
  it('an empty folder with an own icon shows the icon, not "Empty folder"', async () => {
    const { container } = await renderTab([min({ folder: { minimisedIcon: 'own' }, icon: 'yours:f' }, [])]);
    expect(tileOf(container).querySelector('[data-own-icon]')).not.toBeNull();
    expect(within(tileOf(container)).queryByText('Empty folder')).toBeNull();
  });
  it('an uploaded image that will not load shows a folder glyph, never an empty face', async () => {
    const { container } = await renderTab([min({ folder: { minimisedIcon: 'own' }, icon: 'yours:gone' })]);
    const img = tileOf(container).querySelector('[data-own-icon] img') as HTMLImageElement;
    await fireEvent.error(img);
    await tick();
    const own = tileOf(container).querySelector('[data-own-icon]')!;
    expect(own.querySelector('img')).toBeNull();
    expect(own.querySelector('svg')).not.toBeNull();
    expect(own.hasAttribute('data-own-icon-fallback')).toBe(true);
    expect(within(tileOf(container)).getByText('f')).toBeInTheDocument();
  });
  it('a folder inside a folder shows its own icon on its minimised tile', async () => {
    const { container } = await renderTab([folder('f', [sub('s', [kid('deep')], { folder: { minimisedIcon: 'own' }, icon: 'yours:s' })])]);
    expect(el(container, 's').querySelector('.folder-collapsed-tile [data-own-icon] img')).not.toBeNull();
  });
});

describe('a folder opened inside another shows its icon', () => {
  const drill = async () => fireEvent.click(screen.getByRole('button', { name: /^s, (?:empty )?folder/ }));
  it('its bar shows its icon (rounded)', async () => {
    const { container } = await renderTab([folder('f', [sub('s', [kid('deep')], { icon: 'yours:s' })])]);
    await drill();
    const img = head(container, 's').querySelector('img.folder-icon-img') as HTMLImageElement;
    expect(img).not.toBeNull();
    expect(img.getAttribute('src')).toBe('/pictures/s.png');
  });
  it('a tab-shape folder opened in place keeps its tab: its icon is on the tab', async () => {
    const { container } = await renderTab([folder('f', [sub('s', [kid('deep')], { icon: 'yours:s', folder: { shape: 'folder-paper' } })], { folder: { shape: 'folder-paper' } })]);
    await drill();
    const t = head(container, 's').querySelector('[data-folder-tab="s"]') as HTMLElement;
    expect(t).not.toBeNull();
    expect((t.querySelector('img.tab-icon') as HTMLImageElement).getAttribute('src')).toBe('/pictures/s.png');
  });
  it('an iconify icon too (in the bar of a Rounded one, on the tab of a tab shape)', async () => {
    addIcon('mdi:home', { body: '<path d="M0 0h24v24H0z"/>', width: 24, height: 24 }); // offline: no fetch
    const { container, unmount } = await renderTab([folder('f', [sub('s', [kid('deep')], { icon: 'mdi:home' })], { folder: { shape: 'folder-paper' } })]);
    await drill();
    expect(head(container, 's').querySelector('.folder-icon-backing svg')).not.toBeNull();
    unmount();
    resetOpenInPlaceForTests();
    const r = await renderTab([folder('f', [sub('s', [kid('deep')], { icon: 'mdi:home', folder: { shape: 'folder-paper' } })], { folder: { shape: 'folder-paper' } })]);
    await drill();
    expect(head(r.container, 's').querySelector('[data-folder-tab="s"] svg.tab-icon')).not.toBeNull();
  });
  it('untitled: no icon', async () => {
    const { container } = await renderTab([folder('f', [sub('s', [kid('deep')], { icon: 'yours:s', folder: { showTitle: false } })])]);
    await fireEvent.click(screen.getByRole('button', { name: /folder with 1 tile/ }));
    expect(head(container, 's').querySelector('img')).toBeNull();
  });
});

describe('a tab-shape folder open in place keeps its tab look (Jonathan 2026-11-09)', () => {
  const own = { folder: { itemSizing: 'own' } };
  const shapeEl = (c: ParentNode, id: string) => inPlaceEl(c, id)!.querySelector(':scope > [data-folder-shape]') as HTMLElement;
  for (const tabPosition of ['left', 'centre', 'right'] as const) {
    it(`${tabPosition}: its own shape and tab position (never Rounded); its name on the tab, which is in its bar`, async () => {
      const { container } = await renderTab([folder('f', [kid('a'), sub('s', kids(3, 'x'), { folder: { ...own.folder, shape: 'folder-flat', tabPosition }, color: '#0891b2' })], own)]);
      await openSub('s');
      const s = shapeEl(container, 's');
      expect(s.getAttribute('data-folder-shape')).toBe('folder-flat');
      expect(s.getAttribute('data-shape-state')).toBe('nested');
      expect(s.getAttribute('data-tab-position')).toBe(tabPosition);
      const h = head(container, 's');
      expect(h.getAttribute('data-folder-bar')).toBe('s');
      const t = h.querySelector(':scope > [data-folder-tab="s"]') as HTMLElement;
      expect(t).not.toBeNull();
      expect(t.getAttribute('data-tab-position')).toBe(tabPosition);
      expect(within(t).getByRole('button', { name: 's: minimise' })).toBeInTheDocument();
      // No name in the row beside the tab: the tab is its title.
      expect(h.querySelector(':scope > .nested-name')).toBeNull();
      // Its controls stay in the bar, minimise last.
      const controls = h.lastElementChild as HTMLElement;
      expect(controls.classList.contains('folder-controls')).toBe(true);
      expect(within(controls).getByRole('button', { name: 'Minimise s' })).toBeInTheDocument();
    });
  }
  it('a click on the name on its tab closes it; so does its minimise', async () => {
    const tree = () => [folder('f', [kid('a'), sub('s', kids(3, 'x'), { folder: { ...own.folder, shape: 'folder-cartoon' } })], own)];
    const { container } = await renderTab(tree());
    await openSub('s');
    await fireEvent.click(head(container, 's').querySelector('[data-folder-tab="s"] [data-folder-title-close="s"]')!);
    expect(get(openInPlaceFor('d1'))).toEqual({});
    await openSub('s');
    await fireEvent.click(within(head(container, 's')).getByRole('button', { name: 'Minimise s' }));
    expect(get(openInPlaceFor('d1'))).toEqual({});
  });
  it('an untitled one: an empty tab (as a folder open on a tab), its minimise still there', async () => {
    const { container } = await renderTab([folder('f', [sub('s', kids(2, 'x'), { folder: { showTitle: false, shape: 'simple-tab' } })])]);
    await fireEvent.click(screen.getByRole('button', { name: /folder with 2 tiles/ }));
    const t = head(container, 's').querySelector('[data-folder-tab="s"]') as HTMLElement;
    expect(t).not.toBeNull();
    expect(t.textContent!.trim()).toBe('');
    const min = within(head(container, 's')).getByRole('button', { name: 'Minimise Untitled' });
    // A real button (in the tab order), and it closes it.
    expect(min.tagName).toBe('BUTTON');
    expect(min.tabIndex).toBe(0);
    await fireEvent.click(min);
    expect(get(openInPlaceFor('d1'))).toEqual({});
  });
  it('a Rounded folder open in place still draws its bar (no tab)', async () => {
    const { container } = await renderTab([folder('f', [sub('s', kids(2, 'x'))], { folder: { shape: 'folder-paper' } })]);
    await openSub('s');
    expect(shapeEl(container, 's').getAttribute('data-folder-shape')).toBe('rounded');
    expect(head(container, 's').querySelector('[data-folder-tab]')).toBeNull();
    expect(head(container, 's').querySelector(':scope > .nested-name')).not.toBeNull();
  });
  it('its page arrows stay in its bar beside the tab, and work', async () => {
    const { container } = await renderTab([folder('f', [kid('a'), sub('s', kids(40, 'x'), { folder: { ...own.folder, shape: 'folder-open', tabPosition: 'right' } })], own)]);
    await openSub('s');
    const h = head(container, 's');
    expect(h.querySelector('[data-folder-tab="s"]')).not.toBeNull();
    const nav = h.querySelector(':scope > nav.inplace-pages') as HTMLElement;
    expect(nav).not.toBeNull();
    await fireEvent.click(within(nav).getByRole('button', { name: 'Next page' }));
    expect(inPlaceEl(container, 's')!.querySelector('.inplace-body')!.getAttribute('data-folder-page')).toBe('1');
  });
  it('edit mode: its tick box is the badge on its corner, not in its tab, which it keeps as in view mode; ticking keeps the rest', async () => {
    const tree = () => [folder('f', [kid('a'), sub('s', kids(40, 'x'), { folder: { ...own.folder, shape: 'folder-open', tabPosition: 'right' } })], own)];
    openInPlace('d1', 'f', 's');
    const view = await renderTab(tree());
    const viewNav = head(view.container, 's').querySelector(':scope > nav.inplace-pages')!.textContent;
    view.unmount();
    const { container } = await renderEditing(tree());
    const h = head(container, 's');
    const t = h.querySelector('[data-folder-tab="s"]') as HTMLElement;
    expect(t).not.toBeNull();
    expect(h.querySelector('[data-tick-box]')).toBeNull(); // not in the bar or its tab (Task 120)
    const box = within(inPlaceEl(container, 's')!).getByRole('checkbox', { name: 'Select s' });
    expect(box.parentElement).toBe(inPlaceEl(container, 's'));
    expect(head(container, 's').querySelector(':scope > nav.inplace-pages')!.textContent).toBe(viewNav);
    toggleNode('a', true);
    await fireEvent.click(box);
    expect([...get(selectedNodes)].sort()).toEqual(['a', 's']);
  });
  it('edit mode: its edit handle edits it; a right-click on its tab opens its menu; a double-click on the tab edits it', async () => {
    openInPlace('d1', 'f', 's');
    const { container } = await renderEditing([folder('f', [kid('a'), sub('s', kids(2, 'x'), { folder: { shape: 'folder-paper', tabPosition: 'centre' } })], { placement: { x: 0, y: 0, w: 24, h: 12 } })]);
    const h = head(container, 's');
    const t = h.querySelector('[data-folder-tab="s"]') as HTMLElement;
    expect(t).not.toBeNull();
    try {
      await fireEvent.click(within(h).getByRole('button', { name: 'Edit s' }));
      expect(get(editorDialog)).toEqual({ kind: 'folder', id: 's'  });
      editorDialog.set(null);
      await fireEvent.dblClick(t);
      expect(get(editorDialog)).toEqual({ kind: 'folder', id: 's'  });
      editorDialog.set(null);
      await fireEvent.contextMenu(t, { clientX: 50, clientY: 60 });
      expect(get(editorMenu)?.target).toEqual({ kind: 'node', id: 's' });
    } finally {
      editorDialog.set(null);
      editorMenu.set(null);
    }
  });
});

describe('edit mode looks the same (WYSIWYG), plus handles', () => {
  it('the page bar and folders open in place are the same; Minimise sets the draft\'s saved default (one undo step)', async () => {
    openInPlace('d1', 'f', 's');
    const { container } = await renderEditing([folder('f', [kid('a'), sub('s', kids(3, 'x'))], { placement: { x: 0, y: 0, w: 24, h: 12 } })]);
    expect(inPlaceEl(container, 's')).not.toBeNull(); // open in place works while editing
    expect(screen.getByRole('button', { name: 'Edit f' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Minimise f' }).getAttribute('title')).toBe('Minimise f (sets how it starts)');
    await fireEvent.click(screen.getByRole('button', { name: 'Minimise f' }));
    const s = get(session)!;
    expect((s.draft.tabs[0].items[0] as any).folder.open).toBe(false);
    expect(s.undo).toHaveLength(1);
    expect(get(folderViewFor('d1'))).toEqual({});
    expect(get(selectedNodes).has('f')).toBe(false);
  });
  it('edit mode draws the saved box, as view mode does: a folder open inside that needs more room pages, never a note', async () => {
    const { container } = await renderEditing([folder('f', [kid('a'), sub('s', kids(12, 'x'), { folder: { itemSizing: 'own' } })], { folder: { itemSizing: 'own' } })]);
    // Opened while shown (as a click does): the box shows the page it is on.
    openInPlace('d1', 'f', 's');
    await tick();
    expect(inPlaceEl(container, 's')).not.toBeNull();
    expect(container.querySelector('[data-folder-open-no-room]')).toBeNull();
    expect(container.textContent).not.toMatch(/Not enough room/);
    // At its maximum (4 x 3) it fits beside a: drawn inside the saved box, on the page shown.
    expect(el(container, 'f').querySelector('.folder-body')!.contains(inPlaceEl(container, 's'))).toBe(true);
  });
  it('edit mode, a short saved box with one row and an open sub-folder: it is drawn (paging its items), no note', async () => {
    const { container } = await renderEditing([folder('f', [kid('a'), sub('s', kids(12, 'x'))], { placement: { x: 0, y: 0, w: 12, h: 5 } })]);
    // Opened while shown (as a click does): the box shows the page it is on.
    openInPlace('d1', 'f', 's');
    await tick();
    const box = el(container, 'f');
    expect(box.querySelector('[data-folder-too-small]')).toBeNull();
    expect(inPlaceEl(container, 's')).not.toBeNull();
    expect(box.querySelector('.box-notes')).toBeNull();
    expect(container.textContent).not.toMatch(/Not enough room/);
    // a is where it was: on the box's first page (with s beside it, or s on the next page).
    const bar = box.querySelector('.folder-body > nav.page-bar') as HTMLElement | null;
    if (bar) await fireEvent.click(within(bar).getByRole('button', { name: 'Page 1' }));
    expect(box.querySelector('[data-node-id="a"]')).not.toBeNull();
  });
  it('edit mode, a saved box too short for one row AND its note: the page is drawn and the note moves into its bar, with its fix (never dropped, never "Too small")', async () => {
    const { container } = await renderEditing([folder('f', [kid('a'), sub('s', kids(12, 'x'))], { placement: { x: 0, y: 0, w: 12, h: 3 } })]);
    // Opened while shown (as a click does): the box shows the page it is on.
    openInPlace('d1', 'f', 's');
    await tick();
    const box = el(container, 'f');
    expect(box.querySelector('[data-folder-too-small]')).toBeNull();
    expect(container.querySelector('[data-folder-open-no-room]')).toBeNull();
    // The folder open in it is drawn, with its bar (its close) reachable.
    expect(within(head(container, 's')).getByRole('button', { name: 'Minimise s' })).toBeInTheDocument();
    // Its below-minimum note is still said: in the strip, or (no room for it) in the box's bar.
    const inBar = box.querySelector('[data-folder-notes-in-bar]') as HTMLElement | null;
    const inStrip = box.querySelector('.box-notes [data-folder-below-min], .box-notes [data-folder-item-too-big]');
    expect(inBar ?? inStrip).not.toBeNull();
    if (inBar) {
      expect(inBar.getAttribute('role')).toBe('status');
      // Below its minimum: what is drawn smaller is named (never a silent clip), or the box says it is below it.
      expect(inBar.textContent).toMatch(/This folder isn't big enough for what's in it|can't be shown at (?:its|their) full size/);
      expect(inBar.textContent).not.toMatch(/too small/i);
      expect(within(inBar).getByRole('button', { name: 'Make this folder big enough' })).toBeInTheDocument();
    }
  });
  it('K2: the bar\'s red mark is the one warning (its name and popup say the notes, no native title); its fix is named, and tipped, only for what it does', async () => {
    const { container } = await renderEditing([folder('f', [kid('a'), sub('s', kids(12, 'x'))], { placement: { x: 0, y: 0, w: 12, h: 3 } })]);
    openInPlace('d1', 'f', 's');
    await tick();
    const box = el(container, 'f');
    const inBar = box.querySelector('[data-folder-notes-in-bar]') as HTMLElement;
    expect(inBar, 'this box has no room for a strip: its notes are in its bar').not.toBeNull();
    // No native title beside the HOPS pop-up (M2: no double pop-ups); the mark's name says the notes.
    expect(inBar.hasAttribute('title')).toBe(false);
    const notes = (inBar.querySelector('[data-folder-notes-mark]') as HTMLElement).getAttribute('aria-label')!;
    expect(notes).toMatch(/This folder isn't big enough for what's in it|can't be shown at (?:its|their) full size/);
    // The fix: its tip and accessible name are exactly what a click does, never the note.
    const fix = inBar.querySelector('.bar-fix') as HTMLButtonElement;
    // An icon-only button always keeps its hover name (only the warning mark drops the native title).
    expect(fix.getAttribute('title')).toBe('Make this folder big enough');
    expect(fix.getAttribute('aria-label')).toBe('Make this folder big enough');
    // The mark: a button named by the notes; a press shows them with the fix (the tightest bar's only way to it).
    const mark = inBar.querySelector('[data-folder-notes-mark]') as HTMLElement;
    expect(mark.getAttribute('role')).toBe('button');
    expect(mark.getAttribute('aria-label')).toBe(notes);
    await fireEvent.click(mark);
    const pop = document.querySelector('[data-reveal-note]') as HTMLElement;
    expect(pop.textContent).toContain(notes);
    expect(within(pop).getByRole('button', { name: 'Make this folder big enough' })).toBeInTheDocument();
    await fireEvent.click(mark);
    expect(document.querySelector('[data-reveal-note]')).toBeNull();
  });
  it('a folder open in place: a warning in its bar is a button that shows its words over the page, as the outer folder\'s are (its parent cuts nothing off)', async () => {
    allowOddConfigThisTest('a folder colour that can\'t be read: the warning says so');
    failedBackgroundPictures.set(['preset:dark-gradient.jpg']);
    try {
      const { container } = await renderEditing([folder('f', [
        sub('s', kids(2, 'x'), { color: 'blob', folder: { background: { kind: 'picture', picture: 'preset:dark-gradient.jpg' } } }), kid('a')
      ])]);
      openInPlace('d1', 'f', 's');
      await tick();
      const bar = inPlaceEl(container, 's')!.querySelector('.inplace-header') as HTMLElement;
      for (const [sel, words, danger] of [
        ['[data-bg-failed]', "Background couldn't be loaded. To choose another, right-click the folder, choose its Edit…, then click Background…", true],
        ['[data-colour-unreadable]', NOTE_TEXT.unreadableColour, false]
      ] as const) {
        const mark = bar.querySelector(sel) as HTMLElement;
        expect(mark.getAttribute('role'), sel).toBe('button');
        expect(mark.getAttribute('aria-label')).toBe(words);
        expect(mark.getAttribute('title'), 'one pop-up, not the browser\'s as well').toBeNull();
        await fireEvent.click(mark);
        const pop = document.querySelector('[data-reveal-note]') as HTMLElement;
        expect(pop.textContent).toBe(words);
        expect(pop.parentElement, 'on the page itself, outside every folder').toBe(document.body);
        expect(pop.classList.contains('danger')).toBe(danger);
        expect(get(selectedNodes).size, 'the press never also ticks the folder').toBe(0);
        await fireEvent.click(mark);
        expect(document.querySelector('[data-reveal-note]')).toBeNull();
      }
      // No second way: nothing in the bar holds words its parent could cut.
      expect(bar.querySelector('.note-tip')).toBeNull();
    } finally {
      failedBackgroundPictures.set([]);
    }
  });
  it('right-click on a folder open in place\'s bar opens THAT sub-folder\'s menu', async () => {
    openInPlace('d1', 'f', 's');
    const { container } = await renderEditing([folder('f', [kid('a'), sub('s', kids(2, 'x'))], { placement: { x: 0, y: 0, w: 24, h: 12 } })]);
    try {
      await fireEvent.contextMenu(head(container, 's'), { clientX: 50, clientY: 60 });
      expect(get(editorMenu)?.target).toEqual({ kind: 'node', id: 's' });
      // In its body: its own container menu.
      editorMenu.set(null);
      await fireEvent.contextMenu(inPlaceEl(container, 's')!.querySelector('.inplace-body')!, { clientX: 50, clientY: 90 });
      expect(get(editorMenu)?.target).toEqual({ kind: 'container', ref: { tabId: 't1', folderId: 's' } });
      // On the top folder's own bar it is still the top folder's.
      editorMenu.set(null);
      await fireEvent.contextMenu(el(container, 'f').querySelector('.folder-header')!, { clientX: 50, clientY: 20 });
      expect(get(editorMenu)?.target).toEqual({ kind: 'node', id: 'f' });
    } finally {
      editorMenu.set(null);
    }
  });
  it('a folder open in place has its own edit handle, which edits it; its minimise closes it (never the draft)', async () => {
    openInPlace('d1', 'f', 's');
    const { container } = await renderEditing([folder('f', [kid('a'), sub('s', kids(2, 'x'))], { placement: { x: 0, y: 0, w: 24, h: 12 } })]);
    const h = head(container, 's');
    try {
      await fireEvent.click(within(h).getByRole('button', { name: 'Edit s' }));
      expect(get(editorDialog)).toEqual({ kind: 'folder', id: 's'  });
      expect(get(selectedNodes).has('f')).toBe(false); // the click is the handle's own
      editorDialog.set(null);
      await fireEvent.click(within(h).getByRole('button', { name: 'Minimise s' }));
      expect(get(openInPlaceFor('d1'))).toEqual({});
      expect(get(editorDialog)).toBeNull();
      expect(get(selectedNodes).has('f')).toBe(false);
      expect(get(session)!.undo).toHaveLength(0);
    } finally {
      editorDialog.set(null);
    }
  });
  // Click, Enter and the menu's Open ALL open a minimised folder, in edit
  // mode too — the draft's saved default, one undo step. A double-click still only edits.
  const savedOpen = () => (get(session)!.draft.tabs[0].items[0] as any).folder.open;
  it('a click on a minimised folder opens it (the draft, one undo step) and selects it', async () => {
    vi.useFakeTimers();
    try {
      await renderEditing([folder('f', kids(2), { folder: { open: false } })]);
      await fireEvent.click(screen.getByRole('button', { name: /^f, (?:empty )?folder/ }), { detail: 1 });
      expect(get(selectedNodes).has('f')).toBe(true);
      await vi.advanceTimersByTimeAsync(1000);
      expect(savedOpen()).toBe(true);
      expect(get(session)!.undo).toHaveLength(1);
      expect(get(session)!.lastLabel).toBe('Open folder');
    } finally {
      vi.useRealTimers();
    }
  });
  it('tick box on a minimised folder ticks without opening it', async () => {
    vi.useFakeTimers();
    try {
      await renderEditing([folder('f', kids(2), { folder: { open: false } }), tile('t', 14, 0)]);
      toggleNode('t', true); // another item already ticked: kept
      await fireEvent.click(screen.getByRole('checkbox', { name: 'Select f' }), { detail: 1 });
      expect([...get(selectedNodes)].sort()).toEqual(['f', 't']);
      await vi.advanceTimersByTimeAsync(300);
      await vi.advanceTimersByTimeAsync(700);
      expect(savedOpen()).toBe(false);
      expect(get(session)!.undo).toHaveLength(0);
      expect(screen.getByRole('checkbox', { name: 'Select f' }).getAttribute('aria-checked')).toBe('true');
    } finally {
      vi.useRealTimers();
    }
  });
  it('an open folder\'s tick box is the badge on its corner (Task 120); it ticks the folder and keeps the rest', async () => {
    const { container } = await renderEditing([folder('f', kids(2)), tile('t', 14, 0)]);
    toggleNode('t', true); // another item already ticked: kept
    const box = screen.getByRole('checkbox', { name: 'Select f' });
    expect(box.parentElement).toBe(el(container, 'f'));
    expect(box.closest('[data-folder-bar]')).toBeNull();
    await fireEvent.click(box);
    expect([...get(selectedNodes)].sort()).toEqual(['f', 't']);
    await tick();
    expect(el(container, 'f').classList.contains('selected')).toBe(true);
  });
  it('Enter opens it like the menu\'s Open', async () => {
    await renderEditing([folder('f', kids(2), { folder: { open: false } })]);
    await fireEvent.keyDown(screen.getByRole('button', { name: /^f, (?:empty )?folder/ }), { key: 'Enter' });
    expect(savedOpen()).toBe(true);
    expect(get(session)!.undo).toHaveLength(1);
  });
  it('a double-click edits it and never also opens it', async () => {
    vi.useFakeTimers();
    try {
      await renderEditing([folder('f', kids(2), { folder: { open: false } })]);
      const t = screen.getByRole('button', { name: /^f, (?:empty )?folder/ });
      await fireEvent.click(t, { detail: 1 });
      await fireEvent.click(t, { detail: 2 });
      await fireEvent.dblClick(t, { detail: 2 });
      expect(get(editorDialog)).toEqual({ kind: 'folder', id: 'f'  });
      await vi.advanceTimersByTimeAsync(1000);
      expect(savedOpen()).toBe(false);
      expect(get(session)!.undo).toHaveLength(0);
    } finally {
      vi.useRealTimers();
      editorDialog.set(null);
    }
  });
  it('Ctrl+click only adds it to the selection (it does not open)', async () => {
    vi.useFakeTimers();
    try {
      await renderEditing([folder('f', kids(2), { folder: { open: false } }), tile('t9', 20, 0)]);
      await fireEvent.click(screen.getByRole('button', { name: /^f, (?:empty )?folder/ }), { detail: 1, ctrlKey: true });
      await vi.advanceTimersByTimeAsync(1000);
      expect(get(selectedNodes).has('f')).toBe(true);
      expect(savedOpen()).toBe(false);
    } finally {
      vi.useRealTimers();
    }
  });
  it('a click on a sub-folder on a page opens it in place (never the draft), without selecting it', async () => {
    vi.useFakeTimers();
    try {
      const before = () => JSON.stringify(get(session)!.draft);
      const { container } = await renderEditing([folder('f', [kid('a'), sub('s', kids(3, 'x'))], { placement: { x: 0, y: 0, w: 24, h: 12 } })]);
      const draft = before();
      await fireEvent.click(screen.getByRole('button', { name: /^s, (?:empty )?folder/ }), { detail: 1 });
      await vi.advanceTimersByTimeAsync(1000);
      await tick();
      expect(inPlaceEl(container, 's')).not.toBeNull();
      expect(get(selectedNodes).has('s')).toBe(false);
      expect(get(session)!.undo).toHaveLength(0);
      expect(before()).toBe(draft); // opening never changes the draft
    } finally {
      vi.useRealTimers();
    }
  });
  it('remembered views are not applied while editing (the saved layout shows), so no Restore', async () => {
    setFolderView('d1', 'f', false);
    const { container } = await renderEditing([folder('f', kids(2))]);
    expect(el(container, 'f').classList.contains('collapsed')).toBe(false);
    expect(screen.queryByRole('button', { name: /^Restore / })).toBeNull();
  });
});

describe('phone (stacked): the same component at full width', () => {
  it('an open folder spans the row at its stored height and pages its items; its items keep their size; a minimised one is a tile', async () => {
    width = 500; // 15 phone cells of 33.3 px (ruling 7)
    const { container } = await renderTab([folder('f', kids(30)), folder('m', kids(2), { folder: { open: false }, placement: { x: 0, y: 6, w: 6, h: 4 } })]);
    expect(el(container, 'f').getAttribute('style')).toContain('grid-column: 1 / span 15');
    // Its stored height (12 cells) is its maximum: 30 Mediums page (the one paging rule).
    expect(container.querySelector('[data-node-id="f"] [data-page-bar]')).not.toBeNull();
    // Exactly 3 across × 2 rows a page (Task 7 review M2).
    expect(shownIds(container).length).toBe(6);
    expect(el(container, 'm').classList.contains('collapsed')).toBe(true);
    // Items are a Medium tab tile's 4 phone cells (500 / 15 x 4 = 133.33 px): 3 across its 14 whole cells.
    const flow = page(container).querySelector('[data-container-id="f"]') as HTMLElement;
    expect(flow.style.gridTemplateColumns).toBe('repeat(3, 133.33px)');
    expect(flow.querySelector('button.entry')!.classList.contains('fill')).toBe(true);
  });

});

describe('the pop-over and maximise are gone', () => {
  it('no overlay, maximised panel or their stores remain', async () => {
    const mods = import.meta.glob('/src/lib/**/*.{ts,svelte}');
    for (const gone of ['FolderOverlay.svelte', 'MaximisedFolder.svelte', 'FolderView.svelte', 'FolderControls.svelte', 'stores/folderOverlay.ts']) {
      expect(Object.keys(mods).some((k) => k.endsWith(gone)), gone).toBe(false);
    }
  });
});

// The drag reads the folder's own targets from the DOM (hitTest), and holding a crumb
// or a page arrow during a drag shows which one is being held.
describe('drag targets on an open folder', () => {
  it('each bar names its folder: the box, and a folder open in place inside it (its own body is its page)', async () => {
    const { container } = await renderTab([folder('f', [kid('a'), sub('s', [kid('deep')])])]);
    expect(container.querySelector('.folder-header')!.getAttribute('data-folder-bar')).toBe('f');
    await fireEvent.click(screen.getByRole('button', { name: /^s, (?:empty )?folder/ }));
    expect(Array.from(container.querySelectorAll('[data-folder-bar]')).map((b) => b.getAttribute('data-folder-bar'))).toEqual(['f', 's']);
    const body = inPlaceEl(container, 's')!.querySelector('.inplace-body') as HTMLElement;
    expect(body.getAttribute('data-folder-id')).toBe('s');
    expect(body.getAttribute('data-folder-page')).toBe('0');
  });
  it('a minimised folder has no title bar target', async () => {
    const { container } = await renderTab([folder('f', kids(2), { folder: { open: false } })]);
    expect(container.querySelector('[data-folder-bar]')).toBeNull();
  });
});

// Backstop: a box below its minimum — which the server refuses, so
// only reachable by a bug — says so visibly instead of clipping its item or page bar.
describe('an undersized open box is flagged, never clipped silently', () => {
  // A 24 x 4 box (the Medium minimum at the reference cell) at 1024 px: cells of 42.7 px,
  // content 106 px high, the page bar a full row needs leaves 74 px < one 85 px item.
  it('view mode: a 24 x 4 box at 1024 px with a full row is drawn at its SAVED size, as in edit mode (Task 38): its page, items drawn smaller and named, never "too small"', async () => {
    width = 1024;
    const { container } = await renderTab([
      folder('f', kids(12), { placement: { x: 0, y: 0, w: 24, h: 4 } }),
      folder('g', kids(1), { placement: { x: 0, y: 4, w: 24, h: 4 } })
    ]);
    expect(el(container, 'f').querySelector('[data-folder-too-small]')).toBeNull();
    expect(el(container, 'f').getAttribute('style')).toContain('grid-row: 1 / span 8');
    expect(el(container, 'f').querySelector('[data-folder-page-content]')).not.toBeNull();
    // Its items are drawn (smaller) on its page, and a visible note names them.
    expect(el(container, 'f').querySelectorAll('[data-folder-page-content] [data-node-id]').length).toBeGreaterThan(0);
    const notes = Array.from(el(container, 'f').querySelectorAll('[data-folder-item-too-big], [data-folder-notes-in-bar]'));
    expect(notes.length, 'a note').toBeGreaterThan(0);
    for (const n of notes) expect(n.getAttribute('role')).toBe('status');
    expect(notes.map((n) => `${n.getAttribute('title') ?? ''} ${n.textContent ?? ''}`).join(' ')).toMatch(/can't be shown at (?:its|their) full size/);
    // The folder below stays where it is stored.
    expect(el(container, 'g').getAttribute('style')).toContain('grid-row: 9 / span 8');
  });
  // Task 38 fix round 2 (review 2, M6): a page whose box has no whole cell for any item draws its first
  // item fitted to the box (pagedFolder fitPx): that one cell, fitPx square, on a one-track grid fitPx wide
  // and tall, so the page is no taller than it; it is named as drawn smaller.
  for (const mode of ['view', 'edit'] as const) {
    it(`${mode} mode: a Small box at its minimum on a 16.7 px cell draws one item fitted to the box, named`, async () => {
      width = 800;
      const items = [folder('f', Array.from({ length: 6 }, (_, i) => kid(`s${i + 1}`, { size: 'small' })), { folder: { contentSize: 'small', shape: 'rounded' }, placement: { x: 0, y: 0, w: 2, h: 3 } })];
      const { container } = mode === 'view' ? await renderTab(items) : await renderEditing(items);
      const page = el(container, 'f').querySelector('[data-folder-page-content]')!;
      const cells = Array.from(page.querySelectorAll(':scope [data-container-id] > [data-node-id]')) as HTMLElement[];
      expect(cells.map((c) => c.getAttribute('data-node-id'))).toEqual(['s1']);
      const px = parseFloat(cells[0].style.width);
      expect(px).toBeGreaterThanOrEqual(1);
      expect(px).toBeLessThan(800 / 48); // smaller than one cell: fitted
      expect(cells[0].style.height).toBe(cells[0].style.width);
      expect(cells[0].style.gridColumn).toBe('1 / span 1');
      const flow = page.querySelector('[data-container-id]') as HTMLElement;
      expect(flow.style.gridTemplateColumns).toBe(cells[0].style.width);
      expect(flow.style.gridAutoRows).toBe(cells[0].style.width);
      const said = Array.from(el(container, 'f').querySelectorAll('[data-folder-item-too-big], [data-folder-notes-in-bar]')).map((n) => `${n.getAttribute('title') ?? ''} ${n.textContent ?? ''}`).join(' ');
      expect(said).toMatch(/"s1" can't be shown at its full size/);
    });
  }
  it('edit mode: the SAVED box is drawn with its page — its items drawn smaller and named, never "too small" (R5)', async () => {
    width = 1024;
    const { container } = await renderEditing([folder('f', kids(12), { placement: { x: 0, y: 0, w: 24, h: 4 } })]);
    expect(el(container, 'f').getAttribute('style')).toContain('grid-row: 1 / span 8');
    expect(el(container, 'f').querySelector('[data-folder-too-small]')).toBeNull();
    expect(el(container, 'f').querySelector('[data-folder-page-content]')).not.toBeNull();
    expect(el(container, 'f').textContent).not.toMatch(/too small/i);
  });
  it('edit mode: a box stored BELOW its minimum draws its page (items drawn smaller, named) and its min note, never "too small"', async () => {
    width = 1024;
    const { container } = await renderEditing([folder('f', kids(12), { placement: { x: 0, y: 0, w: 24, h: 2 } })]);
    expect(el(container, 'f').querySelector('[data-folder-too-small]')).toBeNull();
    expect(el(container, 'f').querySelector('[data-folder-page-content]')).not.toBeNull();
    expect(el(container, 'f').textContent).not.toMatch(/too small/i);
    expect(el(container, 'f').querySelector('[data-folder-below-min], [data-folder-item-too-big], [data-folder-notes-in-bar]')).not.toBeNull();
  });
  // Fix round 1 (I2): the upgrade fixture's boxes below one item (3.1 cells 1 x 1, 2 x 1, 1 x 3, 2 x 2: doubled on
  // load), view and edit mode at 1024, 1280 and 1920: no item drawn at or past the box's edge, and a visible note
  // naming what is drawn smaller or not shown (in its strip, or in its title bar when the body has no room).
  for (const W of [1024, 1280, 1920]) for (const [w, h] of [[1, 1], [2, 1], [1, 3], [2, 2]]) for (const mode of ['view', 'edit']) {
    it(`a ${w} x ${h} box (3.1 cells) at ${W}, ${mode} mode: nothing outside it, what is smaller or not shown is named`, async () => {
      width = W;
      const items = [folder('f', [kid('k1', { name: 'K 1' }), kid('k2', { name: 'K 2' }), kid('k3', { name: 'K 3' })], { placement: { x: 0, y: 0, w, h } })];
      const { container } = mode === 'view' ? await renderTab(items) : await renderEditing(items);
      const box = el(container, 'f');
      const said = Array.from(box.querySelectorAll('[data-folder-item-too-big], [data-folder-notes-in-bar]')).map((n) => (n.getAttribute('title') ?? '') + (n.textContent ?? ''));
      expect(said.join(' '), 'a note names K 1').toMatch(/"K 1"/);
      for (const n of box.querySelectorAll('[data-folder-item-too-big], [data-folder-notes-in-bar]')) expect(n.getAttribute('role')).toBe('status');
      // Every item drawn has its slot (its grid area): none is auto-placed past the page.
      const flow = box.querySelector('.folder-body [data-container-id]') as HTMLElement | null;
      for (const n of flow ? Array.from(flow.children).filter((x) => x.hasAttribute('data-node-id')) : []) {
        expect((n as HTMLElement).style.gridRow, `${n.getAttribute('data-node-id')} has its slot`).toMatch(/^\d+ \/ span \d+$/);
      }
    });
  }
  it('edit mode: a MINIMISED folder is its own-size tile, never covered by the below-minimum note', async () => {
    width = 1280;
    const { container } = await renderEditing([folder('f', kids(3), { folder: { open: false }, placement: { x: 0, y: 0, w: 3, h: 5 } })]);
    expect(el(container, 'f').querySelector('[data-folder-below-min]')).toBeNull();
    expect(container.querySelector('[data-folder-below-min]')).toBeNull();
  });
  it('the same folder one row taller has no note, in either mode', async () => {
    width = 1024;
    const { container } = await renderTab([folder('f', kids(12), { placement: { x: 0, y: 0, w: 24, h: 5 } })]);
    expect(el(container, 'f').querySelector('[data-folder-too-small]')).toBeNull();
  });
});

// Item 16 / 18: every folder look takes its Auto text from the ONE rule tiles use (most readable);
// an outline is see-through, so Light and Dark are used as chosen and Auto is readable on what it lies on.
describe('folder text colour: one rule with tiles', () => {
  const openText = (c: HTMLElement, id: string) =>
    (c.querySelector(`[aria-label="${id} folder"]`) as HTMLElement).style.color;
  // Batch B 2 (option A): APCA picks white on #3b82f6 (the colour is drawn darker so it reaches 4.5:1).
  it.each(['rounded', 'folder-flat', 'simple-tab'])('#3b82f6 gives white text on a %s folder', async (shape) => {
    const { container } = await renderTab([folder('f', [kid('a')], { color: '#3b82f6', folder: { shape } })]);
    expect(openText(container, 'f')).toBe('rgb(255, 255, 255)');
  });
  it('an outlined folder with a colour: its name is white on the dashboard, Light and Dark as chosen; its line keeps its colour', async () => {
    for (const [tc, want] of [['light', 'rgb(255, 255, 255)'], ['dark', 'rgb(0, 0, 0)'], ['auto', 'rgb(255, 255, 255)'], [undefined, 'rgb(255, 255, 255)']] as const) {
      const { container, unmount } = await renderTab([folder('f', [kid('a')], { color: '#3b82f6', textColor: tc, folder: { shape: 'folder-outline' } })]);
      expect(openText(container, 'f')).toBe(want);
      for (const p of el(container, 'f').querySelectorAll(':scope > .folder-shape path.panel')) expect(p.getAttribute('stroke')).toBe('#3b82f6');
      unmount();
    }
  });
  // Batch A defect 1: Light / Dark made no difference on a folder with no colour of its own (Auto there
  // stays the theme's text). Every place the folder's own text shows takes the choice.
  const WANT = { light: 'rgb(255, 255, 255)', dark: 'rgb(0, 0, 0)' } as const;
  it.each(['rounded', 'folder-flat', 'simple-tab'])('a folder with no colour of its own: Light and Dark are used on an open %s folder', async (shape) => {
    for (const tc of ['light', 'dark'] as const) {
      const { container, unmount } = await renderTab([folder('f', [kid('a')], { folder: { shape }, textColor: tc })]);
      expect(openText(container, 'f'), tc).toBe(WANT[tc]);
      unmount();
    }
  });
  it('a closed folder with no colour of its own: Light and Dark reach its name (and its tab)', async () => {
    for (const shape of ['rounded', 'folder-flat']) {
      for (const tc of ['light', 'dark'] as const) {
        const { container, unmount } = await renderTab([folder('f', [kid('a')], { folder: { shape, open: false }, textColor: tc })]);
        const face = el(container, 'f').querySelector('.folder-collapsed-tile') as HTMLElement;
        expect(face.style.color, `${shape} ${tc}`).toBe(WANT[tc]);
        unmount();
      }
    }
  });
  // Batch B 1: Auto on a folder with no colour draws on the theme surface, so its text is the theme's
  // text token, never inherited from a coloured folder around it (black on dark slate was ~1.3:1).
  const THEME_TEXT = 'var(--text-primary)';
  it('a folder open in place with no colour of its own draws the theme surface: Light and Dark as chosen, Auto the theme text (never a coloured parent\'s, but for an outline)', async () => {
    for (const shape of ['rounded', 'folder-flat', 'folder-outline']) {
      for (const tc of ['light', 'dark', 'auto'] as const) {
        openInPlace('d1', 'f', 's');
        const { container, unmount } = await renderTab([
          folder('f', [sub('s', [kid('deep')], { folder: { shape }, textColor: tc })], { color: '#8b5cf6', textColor: 'light' })
        ]);
        // An outline is see-through: its Auto text is its parent's, readable on the parent's surface.
        const want = tc !== 'auto' ? WANT[tc] : shape === 'folder-outline' ? WANT.light : THEME_TEXT;
        const box = inPlaceEl(container, 's')!;
        if (shape === 'rounded') expect(box.style.color, `${shape} ${tc}`).toBe(want);
        else {
          // A tab shape keeps its tab: its text is on its tab and its body; the row beside the tab is its parent's
          // (an outline's own Light or Dark reaches it: nothing of its own is behind its tab either).
          expect(box.style.color, `${shape} ${tc}: the row beside the tab`).toBe(shape === 'folder-outline' ? want : WANT.light);
          expect((box.querySelector('[data-folder-tab="s"]') as HTMLElement).style.color, `${shape} ${tc}: tab`).toBe(want);
          expect((box.querySelector(':scope > .inplace-body') as HTMLElement).style.color, `${shape} ${tc}: body`).toBe(want);
        }
        unmount();
        resetOpenInPlaceForTests();
      }
    }
  });
  it('a folder open in place with a colour of its own: Auto on that colour', async () => {
    openInPlace('d1', 'f', 's');
    const { container } = await renderTab([folder('f', [sub('s', [kid('deep')], { color: '#3b82f6' })], { color: '#8b5cf6' })]);
    expect(inPlaceEl(container, 's')!.style.color).toBe(WANT.light);
  });
  // A folder inside a folder, closed: its tile.
  const faceText = (c: HTMLElement, id: string) => (el(c, id).querySelector('.folder-collapsed-tile') as HTMLElement).style.color;
  it.each(['rounded', 'folder-flat', 'simple-tab'])('a closed %s folder with no colour of its own inside a coloured one: Auto is the theme text', async (shape) => {
    const { container } = await renderTab([folder('f', [sub('s', [kid('deep')], { folder: { shape, open: false } })], { color: '#8b5cf6', textColor: 'light' })]);
    expect(faceText(container, 's')).toBe(THEME_TEXT);
    expect(openText(container, 'f')).toBe(WANT.light);
  });
  it('an open folder with no colour of its own: Auto is the theme text', async () => {
    const { container } = await renderTab([folder('f', [kid('a')])]);
    expect(openText(container, 'f')).toBe(THEME_TEXT);
  });
  it('in edit mode too: Auto on a folder with no colour is the theme text', async () => {
    const { container } = await renderEditing([folder('f', [sub('s', [kid('deep')], { folder: { open: false } })], { color: '#8b5cf6' })]);
    expect(faceText(container, 's')).toBe(THEME_TEXT);
  });
  it('in edit mode, Light still reaches an open folder with no colour', async () => {
    const { container } = await renderEditing([folder('f', [kid('a')], { textColor: 'light' })]);
    expect(openText(container, 'f')).toBe(WANT.light);
  });

  // Task 9.55: an outlined folder with no colour draws its name, its line and all else straight on what is behind it.
  describe('an outlined folder with no colour', () => {
    const OUT = { shape: 'folder-outline' as const };
    const WHITE = 'rgb(255, 255, 255)', BLACK = 'rgb(0, 0, 0)';
    const lineOf = (box: Element) =>
      [...new Set([...box.querySelectorAll(':scope > .folder-shape path.panel, :scope > .tile-face > .folder-shape path.panel')].map((p) => p.getAttribute('stroke')))];
    const openLook = (c: HTMLElement, id: string) => {
      const box = el(c, id);
      return [box.style.color, (box.querySelector(`[data-folder-tab="${id}"]`) as HTMLElement).style.color, lineOf(box)];
    };
    const shutLook = (c: HTMLElement, id: string) => [faceText(c, id), lineOf(el(c, id))];
    const inPlaceLook = (c: HTMLElement, id: string) => {
      const box = inPlaceEl(c, id)!;
      return [(box.querySelector(`[data-folder-tab="${id}"]`) as HTMLElement).style.color, (box.querySelector(':scope > .inplace-body') as HTMLElement).style.color, lineOf(box)];
    };

    for (const mode of ['view', 'edit'] as const) {
      const draw = mode === 'view' ? renderTab : renderEditing;
      it(`on the dashboard itself it is white, open and closed (${mode} mode)`, async () => {
        const { container } = await draw([
          folder('f', [kid('a')], { folder: OUT }),
          folder('m', [kid('b')], { folder: { ...OUT, open: false }, placement: { x: 12, y: 0, w: 6, h: 8 } })
        ]);
        expect(openLook(container, 'f')).toEqual([WHITE, WHITE, ['#ffffff']]);
        expect(shutLook(container, 'm')).toEqual([WHITE, ['#ffffff']]);
      });
    }

    it('its line takes the Light or Dark chosen for its text', async () => {
      for (const [textColor, text, line] of [['light', WHITE, '#ffffff'], ['dark', BLACK, '#000000']] as const) {
        const { container, unmount } = await renderTab([folder('f', [kid('a')], { textColor, folder: OUT })]);
        expect(openLook(container, 'f')).toEqual([text, text, [line]]);
        unmount();
      }
    });

    it('with a colour inside a filled folder: the name as that folder\'s own text, the line in its colour', async () => {
      const inner = [sub('s', [kid('x')], { color: '#3b82f6', folder: { ...OUT, open: false } })];
      const shut = await renderTab([folder('f', inner, { color: '#fde68a' })]);
      expect(shutLook(shut.container, 's')).toEqual([BLACK, ['#3b82f6']]);
      shut.unmount();
      openInPlace('d1', 'f', 's');
      const open = await renderTab([folder('f', inner, { color: '#fde68a' })]);
      expect(inPlaceLook(open.container, 's')).toEqual([BLACK, BLACK, ['#3b82f6']]);
    });

    it('a colour that can\'t be read is no colour', async () => {
      const { container } = await renderTab([folder('f', [kid('a')], { color: 'banana', folder: OUT })]);
      expect(openLook(container, 'f')).toEqual([WHITE, WHITE, ['#ffffff']]);
    });

    it('inside outlined folders only, with a colour or without, it is still on the dashboard', async () => {
      for (const color of [undefined, '#3b82f6']) {
        openInPlace('d1', 'f', 's');
        const { container, unmount } = await renderTab([
          folder('f', [sub('s', [sub('deep', [kid('x')], { folder: { ...OUT, open: false } })], { folder: OUT })], { color, folder: OUT })
        ]);
        expect(inPlaceLook(container, 's')).toEqual([WHITE, WHITE, ['#ffffff']]);
        expect(shutLook(container, 'deep')).toEqual([WHITE, ['#ffffff']]);
        unmount();
        resetOpenInPlaceForTests();
      }
    });

    // R55-2: the outer folder's Light or Dark is for its own text. The row beside the tab holds the "−" and page arrows.
    it('open in place in an outlined folder set to Dark, its whole bar is white on the dashboard, and as chosen when it has its own choice', async () => {
      for (const [look, row, name] of [
        [{ folder: OUT }, WHITE, WHITE],
        [{ folder: OUT, color: '#3b82f6' }, WHITE, WHITE],
        [{ folder: OUT, textColor: 'dark' as const }, BLACK, BLACK],
        [{ folder: { shape: 'folder-flat' as const }, color: '#fde68a' }, WHITE, BLACK] // filled: its tab alone is its own
      ] as const) {
        openInPlace('d1', 'f', 's');
        const { container, unmount } = await renderTab([folder('f', [sub('s', [kid('x')], look as never)], { textColor: 'dark', folder: OUT })]);
        expect(openLook(container, 'f').slice(0, 2)).toEqual([BLACK, BLACK]);
        expect(inPlaceEl(container, 's')!.style.color).toBe(row);
        expect(inPlaceLook(container, 's').slice(0, 2)).toEqual([name, name]);
        unmount();
        resetOpenInPlaceForTests();
      }
    });

    // Fix round 2: with a Light or Dark of its own, its whole bar is as chosen in a filled folder too, as its name is.
    it('open in place in a filled folder, its "−" and page arrows follow its own Light or Dark, else that folder\'s text', async () => {
      for (const [color, textColor, want] of [
        ['#8b5cf6', 'dark', BLACK], ['#fde68a', 'light', WHITE], ['#8b5cf6', 'auto', WHITE], ['#fde68a', 'auto', BLACK], [undefined, 'dark', BLACK]
      ] as const) {
        openInPlace('d1', 'f', 's');
        const { container, unmount } = await renderTab([folder('f', [sub('s', [kid('x')], { textColor, folder: OUT })], { color, folder: { shape: 'folder-flat' } })]);
        expect([inPlaceEl(container, 's')!.style.color, ...inPlaceLook(container, 's').slice(0, 2)], `${textColor} in ${color}`).toEqual([want, want, want]);
        unmount();
        resetOpenInPlaceForTests();
      }
    });

    it.each([
      ['the text of its colour (white)', { color: '#8b5cf6' }, '#ffffff', WHITE],
      ['the text of its colour (black)', { color: '#fde68a' }, '#000000', BLACK],
      ['the Dark chosen for it', { color: '#8b5cf6', textColor: 'dark' as const }, '#000000', BLACK],
      ["the theme's text, with no colour", {}, THEME_TEXT, THEME_TEXT]
    ])('inside a filled folder it is as that folder\'s own text: %s', async (_what, look, line, text) => {
      const filled = [sub('s', [kid('x')], { folder: { ...OUT, open: false } })];
      const shut = await renderTab([folder('f', filled, { ...look, folder: { shape: 'folder-flat' } })]);
      expect(shutLook(shut.container, 's')).toEqual([text, [line]]);
      shut.unmount();
      openInPlace('d1', 'f', 's');
      const open = await renderTab([folder('f', filled, { ...look, folder: { shape: 'folder-flat' } })]);
      expect(inPlaceLook(open.container, 's')).toEqual([text, text, [line]]);
    });

    it('with a background of its own, its name and line lie on the dashboard and its front is a surface', async () => {
      const { container } = await renderTab([folder('f', [sub('s', [kid('x')], { folder: { ...OUT, open: false } })], {
        folder: { ...OUT, background: { kind: 'color', color: '#eeeeee' } as never }
      })]);
      expect(openLook(container, 'f')).toEqual([THEME_TEXT, WHITE, ['#ffffff']]);
      expect(shutLook(container, 's')).toEqual([THEME_TEXT, [THEME_TEXT]]);
    });

    it('with a colour and a picture of its own: what lies on the picture has the theme\'s text, never the text for a colour that is not behind it', async () => {
      const own = { ...OUT, background: { kind: 'picture', picture: 'preset:dark-gradient.jpg' } as never };
      const closed = { icon: 'app:github', folder: { ...OUT, open: false, minimisedIcon: 'own' as const } } as never;
      for (const [textColor, text, line] of [['auto', THEME_TEXT, 'var(--ring-over)'], ['light', WHITE, THEME_TEXT]] as const) {
        const { container, unmount } = await renderTab([
          folder('f', [sub('s', [kid('x')], { folder: { ...OUT, open: false } })], { color: '#fde68a', textColor, folder: own }),
          folder('e', [], { color: '#fde68a', textColor, folder: own, placement: { x: 12, y: 0, w: 6, h: 8 } }),
          folder('m', [], { ...(closed as object), color: '#fde68a', textColor, folder: { ...own, open: false, minimisedIcon: 'own' }, placement: { x: 18, y: 0, w: 6, h: 8 } })
        ]);
        expect(openLook(container, 'f')).toEqual([text, WHITE, ['#fde68a']]);
        expect((el(container, 'e').querySelector('.empty-note') as HTMLElement).style.color).toBe(text);
        expect(faceText(container, 'm')).toBe(text);
        // The test page is in the dark theme: the version of its icon for a dark background.
        expect((el(container, 'm').querySelector('[data-own-icon] img') as HTMLImageElement).getAttribute('src')).toContain('/github-light.svg');
        // A folder's Light is for its own text and what lies on its picture.
        expect(shutLook(container, 's')).toEqual(textColor === 'light' ? [WHITE, ['#ffffff']] : [text, [line]]);
        unmount();
      }
    });

    it('its miniature in a closed folder follows what that folder is', async () => {
      for (const [look, line] of [[{ folder: OUT }, '#ffffff'], [{ color: '#fde68a' }, '#000000'], [{}, THEME_TEXT]] as const) {
        const { container, unmount } = await renderTab([folder('f', [sub('s', [kid('x')], { folder: OUT })], { ...look, folder: { ...('folder' in look ? look.folder : {}), open: false } })]);
        const mini = container.querySelector('[data-mini="folder"]') as HTMLElement;
        expect(mini.style.getPropertyValue('--mini-text')).toBe(line);
        expect([...new Set([...mini.querySelectorAll('path.panel')].map((p) => p.getAttribute('stroke')))]).toEqual([line]);
        unmount();
      }
    });

    // The miniature's 1 px edge is drawn over its line: in the colour around it, it hid a Light or Dark chosen for the line.
    it('its miniature is all in the Light or Dark chosen for it, its edge too; a colour of its own keeps the edge that shows on any folder', async () => {
      for (const [look, line, edge] of [[{ textColor: 'dark' }, '#000000', '#000000'], [{}, '#ffffff', '#ffffff'], [{ color: '#2563eb' }, '#2563eb', 'currentColor']] as const) {
        const { container, unmount } = await renderTab([folder('f', [sub('s', [kid('x')], { ...look, folder: OUT } as never)], { color: '#8b5cf6', folder: { open: false } })]);
        const mini = container.querySelector('[data-mini="folder"]') as HTMLElement;
        expect([mini.querySelector('path.panel.front')!.getAttribute('stroke'), mini.querySelector('[data-mini-edge]')!.getAttribute('stroke')], JSON.stringify(look)).toEqual([line, edge]);
        unmount();
      }
    });

    it('its built-in icon is the version for a dark background on the dashboard in a light theme, and the folder\'s own in a filled one', async () => {
      document.documentElement.setAttribute('data-theme', 'light');
      onTestFinished(() => document.documentElement.setAttribute('data-theme', 'dark'));
      const icon = 'app:github';
      const closed = { folder: { ...OUT, open: false, minimisedIcon: 'own' as const }, icon } as never;
      const { container } = await renderTab([
        folder('m', [kid('a')], { ...(closed as object), placement: { x: 0, y: 0, w: 6, h: 8 } }),
        folder('f', [sub('s', [kid('b')], closed)], { placement: { x: 12, y: 0, w: 12, h: 12 } })
      ]);
      const src = (id: string) => (el(container, id).querySelector('[data-own-icon] img') as HTMLImageElement).getAttribute('src');
      expect(src('m')).toContain('/github-light.svg');
      expect(src('s')).toContain('/github.svg');
    });

    it('its bar on the dashboard has the filled warning marks; in a filled folder the plain ones', async () => {
      for (const [parentShape, on] of [['folder-outline', true], ['folder-flat', false]] as const) {
        openInPlace('d1', 'f', 's');
        const { container, unmount } = await renderTab([folder('f', [sub('s', [kid('x')], { folder: OUT })], { folder: { shape: parentShape } })]);
        expect(el(container, 'f').classList.contains('bar-on-dashboard')).toBe(on);
        expect(inPlaceEl(container, 's')!.classList.contains('bar-on-dashboard')).toBe(on);
        unmount();
        resetOpenInPlaceForTests();
      }
    });

    it('"Empty folder" is in its text\'s colour; a filled folder\'s is as it was', async () => {
      const { container } = await renderTab([
        folder('f', [], { folder: OUT }),
        folder('m', [], { folder: { ...OUT, open: false }, placement: { x: 12, y: 0, w: 6, h: 8 } }),
        folder('g', [], { placement: { x: 18, y: 0, w: 6, h: 8 } })
      ]);
      const note = (id: string) => (el(container, id).querySelector('.empty-note') as HTMLElement).style.color;
      expect([note('f'), note('m'), note('g')]).toEqual([WHITE, WHITE, '']);
    });
  });
});

// Task 9.55 (a): no one text colour is readable on every picture, so on Auto what lies on a folder's own picture has a small
// panel of its own behind it (the class on-picture). Nothing else has one.
describe('names and controls on a folder\'s own picture', () => {
  const PIC = { kind: 'picture', picture: 'preset:dark-gradient.jpg' } as never;
  const SHOW = { kind: 'slideshow', images: ['preset:dark-gradient.jpg', 'preset:network-grid.jpg'] } as never;
  const OUT = { shape: 'folder-outline' as const };
  afterEach(() => failedBackgroundPictures.set([]));
  const KINDS = [
    ['.page-bar', 'page numbers'], ['.inplace-pages', 'page numbers in a bar'], ['.folder-controls button', 'buttons'], ['.restore-btn', 'Restore'],
    ['.empty-note', 'empty'], ['.shape-tab', 'name on its tab'], ['h3, .nested-name', 'name in its bar'], ['.collapsed-name', 'closed name'],
    ['.icon-slot', 'icon']
  ] as const;
  /** What of folder `id` itself (not of the folders in it) has a panel. */
  const panels = (c: HTMLElement, id: string) => {
    const box = el(c, id);
    const out = new Set<string>();
    for (const e of box.querySelectorAll('.on-picture')) {
      if (e.closest('[data-node-id]') !== box) continue;
      out.add(KINDS.find(([sel]) => e.closest(sel))?.[1] ?? e.className);
    }
    return [...out].sort();
  };
  const many = () => Array.from({ length: 60 }, (_, i) => kid(`k${i}`));

  it.each([['a picture', PIC], ['a slideshow', SHOW]])('%s: an open folder\'s controls, and its name where the picture is behind that too', async (_what, background) => {
    for (const color of [undefined, '#8b5cf6']) {
      for (const [shape, want] of [
        ['folder-flat', ['buttons', 'page numbers']], ['folder-outline', ['buttons', 'page numbers']], ['simple-tab', ['buttons', 'page numbers']],
        ['rounded', ['buttons', 'name in its bar', 'page numbers']]
      ] as const) {
        const { container, unmount } = await renderTab([folder('f', many(), { color, folder: { shape, background } })]);
        expect(panels(container, 'f'), `${shape} ${color}`).toEqual(want);
        unmount();
      }
    }
  });

  // No size is measured here, so a tab shape's name is on its front too (as on a small one's).
  it('a closed folder: its name on its front, and "Empty folder"', async () => {
    for (const [shape, want] of [['rounded', ['closed name', 'empty']], ['folder-flat', ['closed name', 'empty']]] as const) {
      const { container, unmount } = await renderTab([folder('m', [], { folder: { shape, open: false, background: PIC }, placement: { x: 0, y: 0, w: 12, h: 8 } })]);
      expect(panels(container, 'm'), shape).toEqual(want);
      unmount();
    }
  });

  it('an outlined folder on that picture: its name and controls have the panel, and its uncoloured line a second tone', async () => {
    const inner = [sub('s', [kid('x')], { folder: { ...OUT, open: false } }), sub('b', [kid('y')], { color: '#2563eb', folder: { ...OUT, open: false } }), sub('g', [kid('z')], { folder: { shape: 'folder-flat', open: false } })];
    const f = folder('f', inner, { color: '#8b5cf6', folder: { shape: 'folder-flat', background: PIC } });
    const shut = await renderTab([f]);
    expect([panels(shut.container, 's'), panels(shut.container, 'b'), panels(shut.container, 'g')]).toEqual([['closed name'], ['closed name'], []]);
    const under = (c: HTMLElement, id: string) => el(c, id).querySelectorAll('.line-under').length;
    expect([under(shut.container, 's') > 0, under(shut.container, 'b'), under(shut.container, 'g')]).toEqual([true, 0, 0]);
    shut.unmount();
    openInPlace('d1', 'f', 's');
    const open = await renderTab([f]);
    expect(panels(open.container, 's')).toEqual(['buttons', 'name on its tab']);
    expect((el(open.container, 's').querySelector('[data-folder-tab="s"]') as HTMLElement).style.color).toBe('var(--text-primary)');
  });

  it('an outlined folder set to Light or Dark, open in place on that picture: its whole bar is as chosen, with no panel', async () => {
    const pages = Array.from({ length: 60 }, (_, i) => kid(`x${i}`));
    for (const shape of ['rounded', 'folder-flat'] as const) {
      for (const [textColor, want, row] of [['light', [], 'rgb(255, 255, 255)'], ['dark', [], 'rgb(0, 0, 0)'], ['auto', ['buttons', 'name on its tab', 'page numbers'], null]] as const) {
        openInPlace('d1', 'f', 's');
        const { container, unmount } = await renderTab([folder('f', [sub('s', pages, { textColor, folder: OUT })], { folder: { shape, background: PIC } })]);
        expect(panels(container, 's').map((k) => k.replace(' in a bar', '')), `${shape} ${textColor}`).toEqual(want);
        if (row) expect(inPlaceEl(container, 's')!.style.color).toBe(row);
        unmount();
        resetOpenInPlaceForTests();
      }
    }
  });

  it('an icon with a light and a dark version is the one for the panel it lies on, never for the folder\'s colour, which is not behind it', async () => {
    onTestFinished(() => document.documentElement.setAttribute('data-theme', 'dark'));
    const icon = 'app:github';
    for (const [theme, want, onYellow] of [['dark', '/github-light.svg', '/github.svg'], ['light', '/github.svg', '/github.svg']] as const) {
      document.documentElement.setAttribute('data-theme', theme);
      for (const [color, failed, title] of [['#8b5cf6', [], want], ['#fde68a', [], want], ['#fde68a', ['preset:dark-gradient.jpg'], onYellow], ['#8b5cf6', ['preset:dark-gradient.jpg'], '/github-light.svg']] as const) {
        failedBackgroundPictures.set([...failed]);
        const { container, unmount } = await renderTab([
          folder('f', [kid('a')], { color, icon, folder: { shape: 'rounded', background: PIC } }),
          folder('m', [], { color, icon, folder: { shape: 'rounded', open: false, minimisedIcon: 'own', background: PIC }, placement: { x: 12, y: 0, w: 6, h: 8 } }),
          folder('t', [kid('b')], { color, icon, folder: { shape: 'folder-flat', background: PIC }, placement: { x: 18, y: 0, w: 6, h: 8 } })
        ]);
        const src = (id: string, sel: string) => el(container, id).querySelector(sel)!.getAttribute('src');
        expect([src('f', '.icon-slot img'), src('m', '[data-own-icon] img')], `${theme} ${color} ${failed}`).toEqual([expect.stringContaining(title), expect.stringContaining(title)]);
        // On a tab its colour is behind it.
        expect(src('t', '.icon-slot img'), `${theme} ${color}: tab`).toContain(color === '#fde68a' ? '/github.svg' : '/github-light.svg');
        unmount();
      }
    }
  });

  it('in the preview of a closed folder with a picture, an outlined folder\'s edge has its second tone on Auto only', async () => {
    const inner = (['auto', 'light', 'dark'] as const).map((textColor) => sub(textColor, [kid(`k${textColor}`)], { textColor, folder: { ...OUT, open: false } }));
    const { container } = await renderTab([folder('f', inner, { folder: { shape: 'rounded', open: false, background: PIC } })]);
    const mini = (id: string) => container.querySelector(`[data-mini-id="${id}"]`)!;
    expect(['auto', 'light', 'dark'].map((id) => mini(id).querySelectorAll('.line-under').length > 0)).toEqual([true, false, false]);
    const lines = (id: string) => [...new Set([...mini(id).querySelectorAll('path.panel, [data-mini-edge]')].map((p) => p.getAttribute('stroke')))];
    expect([lines('auto'), lines('light'), lines('dark')]).toEqual([['var(--ring-over)'], ['#ffffff'], ['#000000']]);
  });

  it('an icon drawn straight on the picture: the large own one, and those in the preview', async () => {
    const own = { minimisedIcon: 'own' as const, open: false };
    const big = async (o: object, folderPart: object) => {
      const { container, unmount } = await renderTab([folder('m', [kid('a')], { ...o, folder: { shape: 'rounded', background: PIC, ...own, ...folderPart } } as never)]);
      const has = el(container, 'm').querySelector('[data-own-icon]')!.classList.contains('on-picture');
      unmount();
      return has;
    };
    for (const icon of ['app:github', 'mdi:star', '']) expect(await big({ icon }, {}), icon).toBe(true);
    expect(await big({ icon: 'mdi:star', color: '#8b5cf6' }, { shape: 'folder-outline' })).toBe(true);
    // Its own icon background is behind it, no picture is, or Light or Dark is chosen.
    for (const [o, f] of [[{ iconBgColor: '#336699' }, {}], [{}, { background: undefined }], [{ textColor: 'light' }, {}], [{ textColor: 'dark' }, {}]]) expect(await big({ icon: 'mdi:star', ...o }, f!), JSON.stringify([o, f])).toBe(false);

    const o = (id: string, kids: any[], extra: any = {}, f: any = {}) => sub(id, kids, { ...extra, folder: { ...OUT, open: false, ...f } });
    const inner = [
      o('items', [kid('a'), kid('b')]), o('own', [], { icon: 'app:github' }, own), o('backed', [], { icon: 'mdi:star', iconBgColor: '#336699' }, own), o('chosen', [kid('c')], { textColor: 'dark' }),
      sub('filled', [kid('d')], { color: '#8b5cf6', folder: { shape: 'folder-flat', open: false } }), o('empty', []), kid('tile')
    ];
    const preview = async (look: object) => {
      const { container, unmount } = await renderTab([folder('f', inner, { ...look, folder: { shape: 'rounded', open: false, minimisedIcon: 'contents9', ...(look as any).folder } } as never)]);
      const out = Object.fromEntries(inner.map(({ id }) => [id, [...container.querySelectorAll(`[data-mini-id="${id}"] .on-picture`)].map((e) => e.className.split(' ')[0])]));
      unmount();
      return out;
    };
    // Each folder's plain glyph stands in for it in a cell too small for more, so it has one whatever the folder is.
    const glyph = 'mini-glyph';
    expect(await preview({ folder: { background: PIC } })).toEqual({
      items: ['mini-item', 'mini-item', glyph], own: ['mini-own', glyph], backed: [glyph], chosen: [glyph], filled: [glyph], empty: [glyph], tile: []
    });
    for (const look of [{}, { textColor: 'light', folder: { background: PIC } }]) expect(Object.values(await preview(look)).flat()).toEqual([]);
  });

  it('no panel where nothing lies on a picture: none of its own, a picture that can\'t be loaded, or Light or Dark chosen', async () => {
    const inner = () => [sub('s', [kid('x')], { folder: { ...OUT, open: false } })];
    const none = async (o: object, failed: string[] = []) => {
      failedBackgroundPictures.set(failed);
      const { container, unmount } = await renderTab([folder('f', inner(), o as never)]);
      expect(container.querySelectorAll('.on-picture, .line-under'), JSON.stringify(o)).toHaveLength(0);
      const text = el(container, 'f').style.color;
      unmount();
      return text;
    };
    for (const shape of ['rounded', 'folder-flat', 'folder-outline']) {
      await none({ folder: { shape } });
      for (const textColor of ['light', 'dark']) await none({ textColor, folder: { shape, background: PIC } });
      // Its colour stands in for a picture that can't be loaded, so the text is the one for that colour.
      expect(await none({ color: '#fde68a', folder: { shape, background: PIC } }, ['preset:dark-gradient.jpg'])).toBe('rgb(0, 0, 0)');
    }
    // One picture of a slideshow that still loads is a picture.
    failedBackgroundPictures.set(['preset:dark-gradient.jpg']);
    const { container } = await renderTab([folder('f', [kid('a')], { folder: { shape: 'rounded', background: SHOW } })]);
    expect(panels(container, 'f')).toEqual(['buttons', 'name in its bar']);
  });

  // An outlined folder's front had the theme's text on the folder's colour here: near-white on yellow in a dark theme.
  it('a picture that can\'t be loaded, on a folder with a colour: all on its front has the text for that colour', async () => {
    failedBackgroundPictures.set(['preset:dark-gradient.jpg']);
    for (const shape of ['rounded', 'folder-flat', 'folder-outline'] as const)
      for (const [color, want] of [['#fde68a', 'rgb(0, 0, 0)'], ['#1e3a8a', 'rgb(255, 255, 255)']] as const) {
        const look = (open: boolean, x: number) => ({ color, folder: { shape, open, background: PIC }, placement: { x, y: 0, w: 6, h: 8 } });
        const { container, unmount } = await renderTab([
          folder('f', [sub('s', [kid('x')], { folder: { ...OUT, open: false } })], look(true, 0)), folder('e', [], look(true, 6)), folder('m', [], look(false, 12))
        ]);
        const text = (e: Element) => { let n: HTMLElement | null = e as HTMLElement; while (n && !n.style.color) n = n.parentElement; return n!.style.color; };
        const at = (id: string, sel: string) => text(el(container, id).querySelector(sel)!);
        expect({ page: at('f', '.page'), inner: at('s', '.collapsed-name'), empty: at('e', '.empty-note'), closed: at('m', '.collapsed-name'), closedEmpty: at('m', '.empty-note') }, `${shape} ${color}`)
          .toEqual({ page: want, inner: want, empty: want, closed: want, closedEmpty: want });
        unmount();
      }
  });

  it('a name with no panel has no element of its own for one', async () => {
    const { container } = await renderTab([folder('f', [kid('a')]), folder('m', [kid('b')], { folder: { open: false }, placement: { x: 12, y: 0, w: 6, h: 8 } })]);
    for (const id of ['a', 'm']) expect(el(container, id).querySelector('.tc-name')!.children, id).toHaveLength(0);
    expect(el(container, 'f').querySelector('.title-text')!.children).toHaveLength(0);
  });

  it('the same in edit mode', async () => {
    for (const draw of [renderTab, renderEditing]) {
      const { container, unmount } = await draw([folder('f', many(), { folder: { shape: 'rounded', background: PIC } })]);
      expect(panels(container, 'f')).toEqual(['buttons', 'name in its bar', 'page numbers']);
      unmount();
    }
  });
});

describe('the hover popup (one for tiles and folders): the name, then the description', () => {
  // Rendered once in the root layout; here beside the tab.
  const card = () => document.body.querySelector('[data-testid="hover-card"]') as HTMLElement | null;
  const keyboardFocus = async (target: HTMLElement) => {
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Tab' }));
    target.dispatchEvent(new FocusEvent('focusin', { bubbles: true }));
    await tick();
  };
  beforeEach(() => {
    resetHoverCard();
    render(HoverCard);
  });

  it('a minimised folder: its name and description, no native title; the description is its accessible description', async () => {
    const { container } = await renderTab([folder('f', kids(2), { folder: { open: false }, name: 'Media', description: 'Films and music' })]);
    const slot = el(container, 'f');
    const t = slot.querySelector('.folder-collapsed-tile') as HTMLElement;
    expect(slot.hasAttribute('title')).toBe(false);
    expect(t.hasAttribute('title')).toBe(false);
    // Its description first; then its preview (each item's name, fix round 1 M-2).
    const ids = t.getAttribute('aria-describedby')!.split(' ');
    expect(document.getElementById(ids[0])?.textContent).toBe('Films and music');
    expect(document.getElementById(ids[1])?.classList.contains('preview-grid')).toBe(true);
    expect(Array.from(document.getElementById(ids[1])!.querySelectorAll('[data-mini]')).map((e) => e.getAttribute('aria-label'))).toEqual(['k1', 'k2']);
    await keyboardFocus(t);
    expect(card()?.querySelector('.hc-name')?.textContent).toBe('Media');
    expect(card()?.querySelector('.hc-desc')?.textContent).toBe('Films and music');
    expect(card()?.getAttribute('aria-hidden')).toBe('true');
  });

  it('hovered: shows after the delay; a minimised folder with no description has its name only', async () => {
    vi.useFakeTimers();
    try {
      const { container } = await renderTab([folder('f', kids(2), { folder: { open: false }, name: 'Media' })]);
      const t = el(container, 'f').querySelector('.folder-collapsed-tile') as HTMLElement;
      t.dispatchEvent(new Event('pointerenter'));
      await tick();
      expect(card()).toBeNull();
      vi.advanceTimersByTime(HOVER_DELAY_MS);
      await tick();
      expect(card()?.textContent?.trim()).toBe('Media');
      t.dispatchEvent(new Event('pointerleave'));
      await tick();
      expect(card()).toBeNull();
    } finally {
      vi.useRealTimers();
    }
  });

  it('edit mode: the minimised hint is in the popup (folded in), never a native title; still described for screen readers', async () => {
    const { container } = await renderEditing([folder('f', kids(2), { folder: { open: false }, name: 'Media', description: 'Films' })]);
    const slot = el(container, 'f');
    const t = slot.querySelector('.folder-collapsed-tile') as HTMLElement;
    expect(slot.hasAttribute('title')).toBe(false);
    const described = t.getAttribute('aria-describedby')!.split(' ').map((id) => document.getElementById(id));
    expect(described.map((e) => e?.classList.contains('preview-grid') ? 'preview' : e?.textContent)).toEqual(['Films', 'preview', COLLAPSED_HINT]);
    await keyboardFocus(t);
    expect(card()?.querySelector('.hc-desc')?.textContent).toBe('Films');
    expect(Array.from(card()!.querySelectorAll('.hc-line')).map((l) => l.textContent)).toEqual([COLLAPSED_HINT]);
  });

  it("an open folder's title shows it, and a folder open in place's name shows its own (in the popup, not a native title)", async () => {
    const { container } = await renderTab([folder('f', [sub('s', kids(2), { description: 'Inner' })], { name: 'Outer', description: 'The box' })]);
    const h3 = el(container, 'f').querySelector('.folder-header h3') as HTMLElement;
    h3.dispatchEvent(new Event('pointerenter'));
    await new Promise((r) => setTimeout(r, HOVER_DELAY_MS + 20));
    await tick();
    expect(card()?.querySelector('.hc-name')?.textContent).toBe('Outer');
    expect(card()?.querySelector('.hc-desc')?.textContent).toBe('The box');
    h3.dispatchEvent(new Event('pointerleave'));
    openInPlace('d1', 'f', 's');
    await tick();
    const inner = head(container, 's').querySelector('.nested-name') as HTMLElement;
    expect(inner.hasAttribute('title')).toBe(false);
    await keyboardFocus(inner);
    expect(card()?.querySelector('.hc-name')?.textContent).toBe('s');
    expect(card()?.querySelector('.hc-desc')?.textContent).toBe('Inner');
  });

  const describedText = (n: Element) =>
    (n.getAttribute('aria-describedby') ?? '').split(' ').filter(Boolean).map((id) => document.getElementById(id)?.textContent ?? `(missing #${id})`);

  it('an open folder is described by its description (an element that exists while it is open)', async () => {
    const { container } = await renderTab([folder('f', kids(2), { name: 'Outer', description: 'The box' })]);
    const group = el(container, 'f');
    expect(group.getAttribute('role')).toBe('group');
    expect(describedText(group)).toEqual(['The box']);
  });

  it('a folder open in place is a group named for its folder and described by its description', async () => {
    const { container } = await renderTab([folder('f', [sub('s', kids(2), { name: 'Inner', description: 'Inside' })], { name: 'Outer' })]);
    openInPlace('d1', 'f', 's');
    await tick();
    const box = inPlaceEl(container, 's')!;
    expect(box.getAttribute('role')).toBe('group');
    expect(box.getAttribute('aria-label')).toBe('Inner folder');
    expect(describedText(box)).toEqual(['Inside']);
  });

  it('an untitled one is announced "Untitled folder" (not "Untitled folder folder")', async () => {
    const { container } = await renderTab([folder('f', [sub('s', kids(2), { name: '' })], { name: 'Outer' })]);
    openInPlace('d1', 'f', 's');
    await tick();
    expect(inPlaceEl(container, 's')!.getAttribute('aria-label')).toBe('Untitled folder');
  });
});

// 3.2: a folder's items are each at their own size ('own', every folder made in HOPS) or all at its
// contents size ('one'; missing = one, every 3.1 folder). A page is drawn from the in-place engine's
// slots, placed explicitly on the tab's cells; a box too short for its items pages by whole items.
describe('item sizing inside an open folder', () => {
  /** The cells a page item covers each way: its grid span times the flow's track, in 30 px tab cells. */
  const cellsOf = (c: ParentNode, id: string) => {
    const flow = page(c).querySelector('[data-container-id]') as HTMLElement;
    const track = Number(/repeat\(\d+, ([\d.]+)px\)/.exec(flow.style.gridTemplateColumns)![1]);
    const cell = el(page(c), id);
    const w = Number(/span (\d+)/.exec(cell.style.gridColumn)![1]) * track;
    const h = Number(/span (\d+)/.exec(cell.style.gridRow)![1]) * track;
    return [w / 30, h / 30];
  };
  it('a folder with no itemSizing draws its items at contentSize (their own sizes ignored, as 3.1)', async () => {
    const { container } = await renderTab([folder('f', [kid('L', { size: 'large' }), kid('s', { size: 'small' })], { folder: { contentSize: 'small' } })]);
    const flow = page(container).querySelector('[data-container-id="f"]') as HTMLElement;
    expect(flow.style.gridTemplateColumns).toBe('repeat(11, 60px)'); // 3.1's tracks: 702 px / 60 px
    expect(flow.style.gridAutoRows).toBe('60px');
    expect(cellsOf(container, 'L')).toEqual([2, 2]);
    expect(cellsOf(container, 's')).toEqual([2, 2]);
    expect(el(page(container), 's').style.gridColumn).toBe('2 / span 1');
  });
  it('own: a Large tile inside draws 8 cells square; a Small one beside it 2', async () => {
    const { container } = await renderTab([folder('f', [kid('L', { size: 'large' }), kid('s', { size: 'small' })], { folder: { itemSizing: 'own' } })]);
    expect(cellsOf(container, 'L')).toEqual([8, 8]);
    expect(cellsOf(container, 's')).toEqual([2, 2]);
    expect(shownIds(container)).toEqual(['L', 's']);
  });
  it('own: a folder inside draws its closed square at its own size', async () => {
    const { container } = await renderTab([folder('f', [kid('a'), sub('g', kids(2, 'g'), { size: 'mediumplus' })], { folder: { itemSizing: 'own' } })]);
    expect(cellsOf(container, 'g')).toEqual([6, 6]);
  });
  it('own: a box too short for its items pages by whole items (page 2 starts with the first item that did not fit)', async () => {
    // 702 x 302 px of 30 px cells; with the page bar 23 x 9 cells: two Large side by side, the third
    // (and the Medium after it, though it would fit beside them) on page 2.
    const items = [kid('L1', { size: 'large' }), kid('L2', { size: 'large' }), kid('L3', { size: 'large' }), kid('m')];
    const { container } = await renderTab([folder('f', items, { folder: { itemSizing: 'own' } })]);
    expect(shownIds(container)).toEqual(['L1', 'L2']);
    expect(container.querySelector('nav.page-bar')).not.toBeNull();
    await fireEvent.click(container.querySelector('[data-page-bar="next"]')!);
    expect(shownIds(container)).toEqual(['L3', 'm']);
    expect(el(page(container), 'L3').style.gridColumn).toMatch(/^1 \//); // flowed from the top of its page
    expect(page(container).getAttribute('data-folder-page-start')).toBe('2');
  });
  it('one: pages are 3.1\'s (10 Medium a page in this box)', async () => {
    const { container } = await renderTab([folder('f', kids(23), { folder: { itemSizing: 'one' } })]);
    expect(shownIds(container)).toEqual(kids(10).map((k) => k.id));
    await fireEvent.click(within(container.querySelector('nav.page-bar') as HTMLElement).getByRole('button', { name: 'Page 3' }));
    expect(shownIds(container)).toEqual(['k21', 'k22', 'k23']);
  });
});

describe('the closed preview: 2 × 2 or 3 × 3', () => {
  const min = (extra: any = {}, children: any[] = kids(12)) => folder('f', children, { ...extra, folder: { open: false, ...extra.folder } });
  const tileOf = (c: ParentNode) => el(c, 'f').querySelector('.folder-collapsed-tile') as HTMLElement;
  it('3 × 3 preview shows 9 items, in a three-column grid', async () => {
    const { container } = await renderTab([min({ folder: { minimisedIcon: 'contents9' } })]);
    expect(tileOf(container).querySelectorAll('.preview-cell')).toHaveLength(9);
    expect(tileOf(container).querySelector('.preview-grid')!.classList.contains('nine')).toBe(true);
  });
  it('2 × 2 (contents, or absent) still shows 4', async () => {
    for (const extra of [{}, { folder: { minimisedIcon: 'contents' } }]) {
      const { container, unmount } = await renderTab([min(extra)]);
      expect(tileOf(container).querySelectorAll('.preview-cell')).toHaveLength(4);
      expect(tileOf(container).querySelector('.preview-grid')!.classList.contains('nine')).toBe(false);
      unmount();
    }
  });
});

// An own-size folder's minimum counts its largest item, so a box made by HOPS always holds it. A box
// that still can't (stored before the item came in, or narrower on this screen) draws the item smaller,
// inside the box — never past its edge or over a neighbour — and says so.
describe('an item bigger than its own-size folder\'s box', () => {
  const bigNote = (c: ParentNode, id: string) => el(c, id).querySelector('[data-folder-item-too-big]') as HTMLElement | null;
  const cellsOf = (c: ParentNode, id: string) => {
    const flow = page(c).querySelector('[data-container-id]') as HTMLElement;
    const track = Number(/repeat\(\d+, ([\d.]+)px\)/.exec(flow.style.gridTemplateColumns)![1]);
    const cell = el(page(c), id);
    const [col, w] = /(\d+) \/ span (\d+)/.exec(cell.style.gridColumn)!.slice(1).map(Number);
    const [row, h] = /(\d+) \/ span (\d+)/.exec(cell.style.gridRow)!.slice(1).map(Number);
    return { x: ((col - 1) * track) / 30, y: ((row - 1) * track) / 30, w: (w * track) / 30, h: (h * track) / 30 };
  };
  it('a Large tile merged into a default new folder: its box is big enough, no note', async () => {
    // The merged folder's box is at least its minimum, 10 x 12 cells for a Large item (5 x 6 in 3.1 cells).
    const { container } = await renderTab([folder('f', [kid('a'), kid('L', { size: 'large' })], { folder: { itemSizing: 'own' }, placement: { x: 0, y: 0, w: 5, h: 6 } })]);
    expect(bigNote(container, 'f')).toBeNull();
    expect(container.querySelector('[data-folder-too-small]')).toBeNull();
    expect(cellsOf(container, 'a')).toMatchObject({ w: 4, h: 4 });
    expect(el(container, 'f').querySelector('.folder-body')!.classList.contains('spills')).toBe(false);
  });
  it('an existing box too short for a Large tile (edit mode, the saved box): drawn smaller inside it, and the note says so', async () => {
    // 24 x 8 cells: 6 content rows (~30 px cells). A strip for its note would take a row from the tile, so the
    // tile is drawn 6 x 6, inside, and the note, which names it and offers the fix, is in the title bar (A38-1).
    const { container } = await renderEditing([folder('f', [kid('L', { name: 'Plex', size: 'large' })], { folder: { itemSizing: 'own' }, placement: { x: 0, y: 0, w: 12, h: 4 } })]);
    const c = cellsOf(container, 'L');
    expect({ x: c.x, w: c.w, h: c.h }).toEqual({ x: 0, w: 6, h: 6 });
    expect((c.y + c.h) * 30).toBeLessThanOrEqual(openFolderContentBox({ widthPx: 720, heightPx: 240 }).heightPx + 0.5);
    expect(el(container, 'f').querySelector('.box-notes')).toBeNull();
    const note = el(container, 'f').querySelector('[data-folder-notes-in-bar]') as HTMLElement;
    expect(note.textContent).toMatch(/"Plex" can't be shown at its full size\./);
    expect(within(note).getByRole('button', { name: 'Make this folder big enough' })).toBeInTheDocument();
    expect(note.getAttribute('role')).toBe('status');
    // One note, not two: the general "smaller than it can be drawn" note gives way to it.
    expect(el(container, 'f').querySelector('[data-folder-below-min]')).toBeNull();
  });
  it('a Large tile in a 6-cell-wide own box (view mode): drawn the box\'s width, and the note is visible', async () => {
    isAuthenticated.set(true);
    const { container } = await renderTab([folder('f', [kid('L', { size: 'large' })], { folder: { itemSizing: 'own' }, placement: { x: 0, y: 0, w: 3, h: 10 } })]);
    const c = cellsOf(container, 'L');
    expect(c.w).toBeLessThanOrEqual(5); // 162 px of content: 5 cells
    expect(bigNote(container, 'f')!.textContent).toMatch(/"L" can't be shown at its full size — make this folder bigger in edit mode\./);
    // Signed out (a visitor can't edit): only what is shown smaller, with the same tiles and the same room (A38-3).
    const strip = () => (el(container, 'f').querySelector('.box-notes') as HTMLElement).getAttribute('style');
    const was = strip();
    isAuthenticated.set(false);
    await tick();
    expect(bigNote(container, 'f')!.textContent!.trim()).toBe(`"L" can't be shown at its full size.`);
    expect(cellsOf(container, 'L')).toEqual(c);
    expect(strip()).toBe(was);
  });
  it('signed out, the title bar\'s mark says only what is shown smaller (A38-3)', async () => {
    const { container } = await renderTab([folder('f', [kid('L', { name: 'Plex', size: 'large' })], { folder: { itemSizing: 'own' }, placement: { x: 0, y: 0, w: 12, h: 4 } })]);
    const mark = el(container, 'f').querySelector('[data-folder-notes-mark]') as HTMLElement;
    expect(mark.getAttribute('aria-label')).toMatch(/"Plex" can't be shown at its full size\./);
    expect(mark.getAttribute('aria-label')).not.toMatch(/edit mode/);
  });
});

describe('clicking an open folder\'s title closes it (view mode, batch C; edit mode too, batch F)', () => {
  const own = { folder: { itemSizing: 'own' } };
  it('a box on the tab: its title is a "<name>: minimise" button (aria-expanded); a click minimises it for this visit', async () => {
    const { container } = await renderTab([folder('f', kids(3)), tile('n', 14, 0)]);
    const title = screen.getByRole('button', { name: 'f: minimise' });
    expect(title.getAttribute('tabindex')).toBe('0');
    expect(title.getAttribute('aria-expanded')).toBe('true');
    expect(title.textContent).toBe('f');
    await fireEvent.click(title);
    expect(el(container, 'f').classList.contains('collapsed')).toBe(true);
    expect(localStorage.getItem('hops.folderView.d1')).toBeNull();
    // Closed, its tile says it opens and is not expanded.
    expect(screen.getByRole('button', { name: /^f, (?:empty )?folder/ }).getAttribute('aria-expanded')).toBe('false');
    expect(screen.queryByRole('button', { name: 'f: minimise' })).toBeNull();
  });
  it('Enter and Space on the title close it too', async () => {
    const { container } = await renderTab([folder('f', kids(3)), folder('g', kids(2), { placement: { x: 0, y: 7, w: 12, h: 6 } })]);
    await fireEvent.keyDown(screen.getByRole('button', { name: 'f: minimise' }), { key: 'Enter' });
    expect(el(container, 'f').classList.contains('collapsed')).toBe(true);
    await fireEvent.keyDown(screen.getByRole('button', { name: 'g: minimise' }), { key: ' ' });
    expect(el(container, 'g').classList.contains('collapsed')).toBe(true);
  });
  it('a tab-shaped box: the name in its tab closes it', async () => {
    const { container } = await renderTab([folder('f', kids(3), { folder: { shape: 'folder-flat' } })]);
    const title = screen.getByRole('button', { name: 'f: minimise' });
    expect(title.closest('.shape-tab')).not.toBeNull();
    await fireEvent.click(title);
    expect(el(container, 'f').classList.contains('collapsed')).toBe(true);
  });
  it('a folder open in place: its title closes it and every folder open inside it; the box stays open', async () => {
    const { container } = await renderTab([folder('f', [kid('a'), sub('A', [sub('B', [kid('deep')], own)], own)], own)]);
    await openSub('A');
    await openSub('B');
    expect(get(openInPlaceFor('d1'))).toEqual({ f: 'A', A: 'B' });
    const title = within(head(container, 'A')).getByRole('button', { name: 'A: minimise' });
    expect(title.getAttribute('aria-expanded')).toBe('true');
    await fireEvent.click(title);
    expect(get(openInPlaceFor('d1'))).toEqual({});
    expect(inPlaceEl(container, 'A')).toBeNull();
    expect(el(container, 'f').classList.contains('collapsed')).toBe(false);
    await tick();
    expect(document.activeElement).toBe(el(container, 'A').querySelector('.folder-collapsed-tile'));
  });
  // Batch F (Jonathan, 2026-11-07): in edit mode too — a click (Enter, Space) on the title closes, as
  // the minimise control does there; a press that moves is a drag (the drag engine swallows its click).
  // Fix round 1: in edit mode the click's close waits out the double-click window, and a double-click
  // edits instead (the dialog, the folder still open, the draft untouched).
  const later = async (f: () => Promise<void>) => {
    vi.useFakeTimers();
    try {
      await f();
    } finally {
      vi.useRealTimers();
      editorDialog.set(null);
    }
  };
  it('edit mode: an open inner folder\'s title is a "<name>: minimise" button; a click closes it (after the double-click window) and does not select the box', () => later(async () => {
    const { container } = await renderEditing([folder('f', [kid('a'), sub('A', [kid('x')], own)], own)]);
    openInPlace('d1', 'f', 'A');
    await tick();
    expect(get(openInPlaceFor('d1'))).toEqual({ f: 'A' });
    const title = within(head(container, 'A')).getByRole('button', { name: 'A: minimise' });
    expect(title.getAttribute('aria-expanded')).toBe('true');
    await fireEvent.click(title, { detail: 1 });
    expect(get(openInPlaceFor('d1'))).toEqual({ f: 'A' }); // not yet: a double-click may follow
    await vi.advanceTimersByTimeAsync(1000);
    expect(get(openInPlaceFor('d1'))).toEqual({});
    expect(get(selectedNodes).size).toBe(0);
  }));
  it('edit mode: a box on the tab: a click on its title minimises it as its minimise control does (in the draft)', () => later(async () => {
    await renderEditing([folder('f', kids(3)), tile('n', 14, 0)]);
    const title = screen.getByRole('button', { name: 'f: minimise' });
    await fireEvent.click(title, { detail: 1 });
    await vi.advanceTimersByTimeAsync(1000);
    expect((get(session)!.draft.tabs[0].items[0] as any).folder.open).toBe(false);
    expect(get(selectedNodes).size).toBe(0);
  }));
  it('edit mode: a double-click on a box\'s title opens its dialog; it stays open and the draft is untouched', () => later(async () => {
    await renderEditing([folder('f', kids(3)), tile('n', 14, 0)]);
    const title = screen.getByRole('button', { name: 'f: minimise' });
    await fireEvent.click(title, { detail: 1 });
    await fireEvent.click(title, { detail: 2 });
    await fireEvent.dblClick(title, { detail: 2 });
    expect(get(editorDialog)).toEqual({ kind: 'folder', id: 'f'  });
    await vi.advanceTimersByTimeAsync(1000);
    expect((get(session)!.draft.tabs[0].items[0] as any).folder.open).toBe(true);
    expect(get(session)!.undo).toHaveLength(0);
  }));
  it('edit mode: a double-click on an open inner folder\'s title opens its dialog; it stays open', () => later(async () => {
    const { container } = await renderEditing([folder('f', [kid('a'), sub('A', [kid('x')], own)], own)]);
    openInPlace('d1', 'f', 'A');
    await tick();
    const title = within(head(container, 'A')).getByRole('button', { name: 'A: minimise' });
    await fireEvent.click(title, { detail: 1 });
    await fireEvent.click(title, { detail: 2 });
    await fireEvent.dblClick(title, { detail: 2 });
    expect(get(editorDialog)).toEqual({ kind: 'folder', id: 'A'  });
    await vi.advanceTimersByTimeAsync(1000);
    expect(get(openInPlaceFor('d1'))).toEqual({ f: 'A' });
    expect(get(session)!.undo).toHaveLength(0);
  }));
  it('edit mode: the release of a long-press that opened the menu does not close', () => later(async () => {
    await renderEditing([folder('f', kids(3)), tile('n', 14, 0)]);
    editorMenu.set({ x: 1, y: 1, target: { kind: 'node', id: 'f' } } as any);
    await fireEvent.click(screen.getByRole('button', { name: 'f: minimise' }), { detail: 1 });
    await vi.advanceTimersByTimeAsync(1000);
    expect((get(session)!.draft.tabs[0].items[0] as any).folder.open).toBe(true);
    editorMenu.set(null);
  }));
  it('view mode: a double-click on a box\'s title closes it once and does not open it again', async () => {
    const { container } = await renderTab([folder('f', kids(3)), tile('n', 14, 0)]);
    await fireEvent.click(screen.getByRole('button', { name: 'f: minimise' }), { detail: 1 });
    expect(el(container, 'f').classList.contains('collapsed')).toBe(true);
    // The second click of the double-click lands on the minimised tile now under the pointer.
    await fireEvent.click(screen.getByRole('button', { name: /^f, (?:empty )?folder/ }), { detail: 2 });
    expect(el(container, 'f').classList.contains('collapsed')).toBe(true);
  });
  it('edit mode: Enter and Space on the title close it', async () => {
    const { container } = await renderEditing([folder('f', [kid('a'), sub('A', [kid('x')], own)], own), folder('g', kids(2), { placement: { x: 0, y: 7, w: 12, h: 6 } })]);
    openInPlace('d1', 'f', 'A');
    await tick();
    await fireEvent.keyDown(within(head(container, 'A')).getByRole('button', { name: 'A: minimise' }), { key: 'Enter' });
    expect(get(openInPlaceFor('d1'))).toEqual({});
    await fireEvent.keyDown(screen.getByRole('button', { name: 'g: minimise' }), { key: ' ' });
    expect((get(session)!.draft.tabs[0].items[1] as any).folder.open).toBe(false);
  });
});

// Task 6 fix round 1 (I2): a folder a drag opened by holding over it is drawn through openInPlace's drag
// layer, paged per R1 like a clicked open. When it opens on its parent's next page, the box follows it — on
// the drag's own page (setDragPage), never this browser's page memory — and goes back when the drag ends.
describe('drag layer: a folder opened by a drag\'s hold follows R1 paging, nothing remembered', () => {
  it('opening on the parent\'s next page: the box shows that page for the drag only, then returns', async () => {
    // f holds 10 a page; S is its 10th item, so drawn open it no longer fits after the 9 before it (R1).
    const { container } = await renderEditing([folder('f', [...kids(9), sub('S', kids(3, 's'), { folder: { open: false } }), kid('z')])]);
    expect(page(container).getAttribute('data-folder-page')).toBe('0');
    expect(inPlaceEl(container, 'S')).toBeNull();
    setDragOpens('d1', [{ id: 'S', parent: 'f' }]);
    await tick();
    await tick();
    await tick();
    expect(inPlaceEl(container, 'S'), 'drawn open').not.toBeNull();
    expect(page(container).getAttribute('data-folder-page'), 'the box follows it onto its next page').toBe('1');
    expect(get(dragOpenLayer)?.pages).toEqual({ f: 1 });
    expect(get(folderNavFor('d1')).page, "never this browser's page memory").toEqual({});
    expect(localStorage.getItem('hops.folderNav.d1')).toBeNull();
    expect(openChildOf('d1', 'f'), 'the real open state is untouched').toBeNull();
    clearDragOpens();
    await tick();
    await tick();
    expect(inPlaceEl(container, 'S')).toBeNull();
    expect(page(container).getAttribute('data-folder-page'), 'back where it was').toBe('0');
    expect(get(folderNavFor('d1')).page).toEqual({});
  });

  it('an inner folder paged by its maximum (maxTiles) pages inside the drag too, on its own page of the layer', async () => {
    const { container } = await renderEditing([folder('f', [kid('a'), sub('S', kids(6, 's'), { folder: { open: false, maxTiles: { cols: 2, rows: 1 } } })], {
      placement: { x: 0, y: 0, w: 16, h: 10 }
    })]);
    setDragOpens('d1', [{ id: 'S', parent: 'f' }]);
    await tick();
    await tick();
    const s = inPlaceEl(container, 'S')!;
    const body = s.querySelector(':scope > .inplace-body') as HTMLElement;
    expect(body.getAttribute('data-folder-pages')).toBe('3');
    expect(body.getAttribute('data-folder-page')).toBe('0');
    setDragPage('d1', 'S', 1);
    await tick();
    expect((inPlaceEl(container, 'S')!.querySelector(':scope > .inplace-body') as HTMLElement).getAttribute('data-folder-page')).toBe('1');
    expect(get(inPlacePagesFor('d1'))).toEqual({ S: 1 });
    clearDragOpens();
    await tick();
    expect(get(inPlacePagesFor('d1')), 'forgotten with the drag').toEqual({});
  });
});

// Task 6 bug (Jonathan, dev): an inner folder showed 2 pages in view mode but 3 in edit mode. The cause:
// edit mode drew a folder open inside it at its maximum and flowed the rest around that, so it paged
// differently. Edit mode now draws exactly view mode's blocks and pages, with the maximum as an outline only.
describe('the same pages in view and edit mode (Task 6 bug: page count)', () => {
  for (const w of [1440, 1920]) it(`an open inner folder holding an open folder: same page count and items a page, ${w} px`, async () => {
    width = w;
    const nf = () => sub('NF', [...kids(9, 'g'), sub('NF2', kids(1, 'h'), { folder: { open: false } }), ...kids(6, 'j')], { folder: { open: false, maxTiles: { cols: 6, rows: 3 } } });
    const shape = () => [folder('svc', [nf()], { placement: { x: 0, y: 0, w: 12.5, h: 6 } })];
    const read = (c: ParentNode) => {
      const b = c.querySelector('[data-open-in-place="NF"] > .inplace-body') as HTMLElement;
      const ids = Array.from(b.querySelectorAll(':scope > .page > [data-container-id] > [data-node-id]')).map((e) => e.getAttribute('data-node-id'));
      return { pages: b.getAttribute('data-folder-pages'), start: b.getAttribute('data-folder-page-start'), ids };
    };
    openInPlace('d1', 'svc', 'NF');
    openInPlace('d1', 'NF', 'NF2');
    const v = await renderTab(shape());
    const view = read(v.container);
    v.unmount();
    resetShownChainsForTests();
    const e = await renderEditing(shape());
    const edit = read(e.container);
    expect(view.pages).toBe('2');
    expect(view.ids.length).toBeGreaterThan(5);
    expect(edit).toEqual(view);
    // R3': its own edge is the dashed edit edge, its three handles are its own children (inside its drawn area),
    // and its maximum shows in its bar.
    const nf2 = e.container.querySelector('[data-open-in-place="NF2"]') as HTMLElement;
    expect(nf2.querySelector(':scope > [data-max-outline]')).not.toBeNull();
    expect(nf2.querySelectorAll(':scope > [data-resize]')).toHaveLength(3);
    expect(nf2.querySelector(':scope > .inplace-header [data-max-readout]')?.textContent).toMatch(/^max [1-4] × [1-3]$/); // 4 × 3, clamped to its room
  });
});

// What each folder last showed (the follow-the-open-folder memory) is
// kept per dashboard and folder across drawings, and pruned when it can no longer matter: a folder that is
// closed forgets it, and one no longer drawn anywhere (deleted, its tab or dashboard gone) is dropped.
describe('the follow memory is pruned on close and removal', () => {
  const keys = () => shownChainKeysForTests().map((k) => k.split('\u0000').join('/')).sort();
  const settle = () => new Promise((r) => setTimeout(r, 0));
  it('a closed folder forgets; a folder drawn nowhere is dropped', async () => {
    openInPlace('d1', 'f', 'S');
    const { unmount } = await renderTab([folder('f', [kid('a'), sub('S', kids(2, 's'), { folder: { open: false } })])]);
    await tick();
    expect(keys(), 'the box and the folder open in it').toEqual(['d1/S', 'd1/f']);
    closeInPlace('d1', 'f');
    await tick();
    await tick();
    expect(keys(), 'S closed: forgotten').toEqual(['d1/f']);
    setFolderView('d1', 'f', false);
    await tick();
    await tick();
    expect(keys(), 'the box minimised: forgotten').toEqual([]);
    setFolderView('d1', 'f', true);
    await tick();
    await tick();
    expect(keys(), 'shown again: remembered afresh').toEqual(['d1/f']);
    unmount();
    await settle();
    expect(keys(), 'drawn nowhere: dropped').toEqual([]);
  });

  it('a drawing replaced in the same update keeps the memory (its follow still works)', async () => {
    openInPlace('d1', 'f', 'S');
    const { container } = await renderTab([folder('f', [kid('a'), sub('S', [sub('T', kids(2, 't'), { folder: { open: false } })], { folder: { open: false } })])]);
    await tick();
    expect(keys()).toContain('d1/S');
    openInPlace('d1', 'S', 'T');
    await tick();
    await tick();
    await settle();
    expect(inPlaceEl(container, 'T'), 'T open inside S').not.toBeNull();
    expect(keys(), 'S still remembered after its block was drawn anew').toEqual(['d1/S', 'd1/T', 'd1/f']);
  });
});

// Audit #13: a folder's own text and icon opacity, as a tile's (clamped; missing = 1).
describe('a folder\'s text and icon opacity apply where it draws its name and its own icon', () => {
  addIcon('mdi:home', { body: '<path d="M0 0h24v24H0z"/>', width: 24, height: 24 });
  it('minimised: the name and the own icon are faded, the items\' previews are not', async () => {
    const { container } = await renderTab([folder('f', kids(3), { folder: { open: false, minimisedIcon: 'own' }, icon: 'mdi:home', textOpacity: 0.4, iconOpacity: 0.3 })]);
    const t = el(container, 'f').querySelector('.folder-collapsed-tile') as HTMLElement;
    expect((t.querySelector('.collapsed-name') as HTMLElement).style.opacity).toBe('0.4');
    expect((t.querySelector('[data-own-icon]') as HTMLElement).style.opacity).toBe('0.3');
  });
  it('open: the title bar\'s name and icon are faded; out-of-range values are clamped, missing ones are 1', async () => {
    const { container } = await renderTab([
      folder('f', kids(2), { icon: 'mdi:home', textOpacity: 7, iconOpacity: 0.25 }),
      folder('g', kids(1), { icon: 'mdi:home', placement: { x: 13, y: 0, w: 6, h: 6 } })
    ]);
    const f = el(container, 'f');
    expect((f.querySelector('.title-text') as HTMLElement).style.opacity).toBe('1');
    expect((f.querySelector('.folder-icon-backing') as HTMLElement).style.opacity).toBe('0.25');
    const g = el(container, 'g');
    expect((g.querySelector('.title-text') as HTMLElement).style.opacity).toBe('1');
    expect((g.querySelector('.folder-icon-backing') as HTMLElement).style.opacity).toBe('1');
  });
  it('open with a faded name', async () => {
    const { container } = await renderTab([folder('f', kids(2), { textOpacity: 0.5 })]);
    expect((el(container, 'f').querySelector('.title-text') as HTMLElement).style.opacity).toBe('0.5');
  });
});

describe('Task 34: a closed folder previews a folder inside it as a miniature of that folder', () => {
  it('its colour and shape, and its first items inside it, never a plain folder glyph', async () => {
    const inner = sub('inner', [kid('yt', { icon: 'mdi:youtube' }), kid('gh', { icon: 'mdi:github' })], {
      folder: { open: false, shape: 'folder-flat' }, color: '#22c55e'
    });
    const { container } = await renderTab([folder('f', [inner, kid('a')], { folder: { open: false } })]);
    const t = el(container, 'f').querySelector('.folder-collapsed-tile') as HTMLElement;
    const mini = t.querySelector('[data-mini="folder"]') as HTMLElement;
    expect(mini).not.toBeNull();
    expect(mini.getAttribute('aria-label')).toBe('inner (folder)');
    expect(mini.getAttribute('data-mini-inside')).toBe('items');
    expect(mini.querySelector('[data-folder-shape="folder-flat"]')).not.toBeNull();
    expect(mini.querySelector('[data-mini-items="2"]')).not.toBeNull();
  });
  it('its own icon when it shows one closed; an empty one is the folder glyph in its colour', async () => {
    const own = sub('own', [kid('x')], { folder: { open: false, minimisedIcon: 'own' }, icon: 'mdi:star' });
    const empty = sub('empty', [], { folder: { open: false }, color: '#22c55e' });
    const { container } = await renderTab([folder('f', [own, empty], { folder: { open: false } })]);
    const t = el(container, 'f').querySelector('.folder-collapsed-tile') as HTMLElement;
    const [a, b] = Array.from(t.querySelectorAll('[data-mini="folder"]')) as HTMLElement[];
    expect(a.getAttribute('data-mini-inside')).toBe('own');
    expect(b.getAttribute('data-mini-inside')).toBe('glyph');
    expect(b.querySelector('[data-mini-glyph] svg, [data-mini-glyph] [style*="color"]')).not.toBeNull();
  });
});

describe('Task 34: preview items are mini tiles', () => {
  it('each carries its colour, background opacity and icon opacity, its name as its label', async () => {
    const { container } = await renderTab([folder('f', [
      kid('red', { color: '#dc2626', opacity: 0.5, iconOpacity: 0.3 }), kid('plain')
    ], { folder: { open: false } })]);
    const t = el(container, 'f').querySelector('.folder-collapsed-tile') as HTMLElement;
    const [red, plain] = Array.from(t.querySelectorAll('[data-mini="tile"]')) as HTMLElement[];
    expect(red.getAttribute('aria-label')).toBe('red');
    expect(red.getAttribute('title')).toBe('red');
    const bg = red.querySelector('[data-mini-bg]') as HTMLElement;
    expect(bg.style.backgroundColor).not.toBe('');
    expect(bg.style.opacity).toBe('0.5');
    expect((red.querySelector('[data-mini-icon]') as HTMLElement).style.opacity).toBe('0.3');
    // No colour: the theme's tile surface (a token in the stylesheet, nothing inline).
    expect((plain.querySelector('[data-mini-bg]') as HTMLElement).style.backgroundColor).toBe('');
    expect((plain.querySelector('[data-mini-bg]') as HTMLElement).style.opacity).toBe('0.95');
    // Names are not drawn (too small): only the labels say them.
    expect(t.querySelector('.preview-grid')!.textContent!.trim()).toBe('');
  });
  it('a checked tile shows its status dot in miniature', async () => {
    const { container } = await renderTab([folder('f', [kid('up', { link: { url: 'http://x.test', statusCheck: true } })], { folder: { open: false } })]);
    const t = el(container, 'f').querySelector('.folder-collapsed-tile') as HTMLElement;
    expect(t.querySelector('[data-mini-wrap] [data-mini-dot="status"]')).not.toBeNull();
  });
});

// Task 120 (the corner badge): an open folder's bar is the same in view and edit mode: its icon stays in its slot
// (no tick box there any more), and a folder with no icon has no slot in either mode. Its tick box is the badge
// on the folder's corner, the folder's own child; the − stays at the right.
describe('an open folder\'s bar is the same in both modes; its tick box is on its corner', () => {
  it('with an icon: the icon in its slot in both modes, no tick box in the bar; the − stays', async () => {
    const tree = () => [folder('f', [kid('a')], { icon: 'mdi:server' })];
    const view = await renderTab(tree());
    const vslot = el(view.container, 'f').querySelector(':scope > .folder-header > .icon-slot') as HTMLElement;
    expect(vslot.querySelector('.folder-icon-backing')).not.toBeNull();
    view.unmount();
    const { container } = await renderEditing(tree());
    const bar = el(container, 'f').querySelector(':scope > .folder-header') as HTMLElement;
    const slot = bar.querySelector(':scope > .icon-slot') as HTMLElement;
    expect(slot.querySelector('.folder-icon-backing')).not.toBeNull();
    expect(slot.classList.contains('editing')).toBe(false);
    expect(bar.querySelectorAll('[data-tick-box]')).toHaveLength(0);
    expect(within(bar).getByRole('button', { name: 'Minimise f' })).toBeInTheDocument();
    expect(el(container, 'f').querySelectorAll(':scope > [data-tick-box]')).toHaveLength(1);
  });
  it('with no icon: no slot in either mode, so the name never moves', async () => {
    const view = await renderTab([folder('f', [kid('a')])]);
    expect(el(view.container, 'f').querySelector(':scope > .folder-header > .icon-slot')).toBeNull();
    view.unmount();
    const { container } = await renderEditing([folder('f', [kid('a')])]);
    expect(el(container, 'f').querySelector(':scope > .folder-header > .icon-slot')).toBeNull();
    expect(within(el(container, 'f')).getAllByRole('checkbox', { name: 'Select f' })).toHaveLength(1);
  });
});
