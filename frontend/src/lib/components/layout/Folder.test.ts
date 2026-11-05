// ONE Folder component draws every folder, everywhere — minimised (a tile of its size with
// its name and up to four icons), open (a box with a title bar, one page of items at its contents
// size, and a page bar only when there is more than one page) and drilled into a sub-folder (a folder
// inside a folder: an inset box a level). No pop-over and no maximise.
import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { render, screen, fireEvent, within } from '@testing-library/svelte';
import { tick } from 'svelte';
import { addIcon } from '@iconify/svelte';
import { get } from 'svelte/store';
import TabCanvas from './TabCanvas.svelte';
import { config } from '$lib/stores/config';
import { editMode } from '$lib/stores/editMode';
import {
  folderViewFor, folderNavFor, setFolderView, setFolderPage, setFolderDrill, resetFolderViewsForTests
} from '$lib/stores/folderView';
import type { LayoutDashboard, LayoutTab } from '$lib/types/layout';
import { begin, session, resetEditSessionForTests } from '$lib/stores/editSession';
import { selectedNodes, clearSelection } from '$lib/stores/nodeSelection';
import { toast } from '$lib/stores/toast';
import { editorDialog, editorMenu } from '$lib/editor/editorUi';
import HoverCard from '../shared/HoverCard.svelte';
import { resetHoverCard, HOVER_DELAY_MS } from '$lib/utils/hoverCard';
import { COLLAPSED_HINT } from '$lib/editor/resize';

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
const tile = (id: string, x = 0, y = 0): any => ({ kind: 'tile', id, name: id, url: 'http://x.test', icon: 'mdi:home', openMode: 'newtab', size: 'medium', order: 0, placement: { x, y, w: 2, h: 2 } });
const kid = (id: string, extra: any = {}): any => ({ kind: 'tile', id, name: id, url: 'http://x.test', icon: 'mdi:home', openMode: 'newtab', size: 'medium', order: 0, ...extra });
const kids = (n: number, prefix = 'k') => Array.from({ length: n }, (_, i) => kid(`${prefix}${i + 1}`));
const sub = (id: string, children: any[], extra: any = {}): any => ({
  kind: 'folder', id, name: id, display: 'expanded', size: 'medium', contentSize: 'medium', content: { children }, ...extra
});
/** A 12 x 6 open folder in 3.1 cells (24 x 12 here) at 30 px cells: content 702 x 302 px → 5 Medium items a row, 2 rows (10 a page). */
const folder = (id: string, children: any[], extra: any = {}): any => ({
  kind: 'folder', id, name: id, display: 'expanded', size: 'medium', contentSize: 'medium',
  placement: { x: 0, y: 0, w: 12, h: 6 }, content: { children }, ...extra
});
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
  return { dash: { id: 'd1', name: 'Home', path: '/home', revision: 1, tabs: [tab] }, tab };
}
async function renderTab(children: any[]) {
  const { dash, tab } = mk(children);
  config.set({ schemaVersion: 3, layoutVersion: 3, dashboards: [dash] } as any);
  const r = render(TabCanvas, { dashboard: dash, tab });
  await tick();
  return { ...r, dash, tab };
}
async function renderEditing(children: any[]) {
  const { dash } = mk(children);
  config.set({ schemaVersion: 3, layoutVersion: 3, dashboards: [dash] } as any);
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
  width = 1440;
  localStorage.clear();
  resetFolderViewsForTests();
  editMode.set(false);
  resetEditSessionForTests();
  clearSelection();
  vi.stubGlobal('ResizeObserver', FakeRO);
});
afterEach(() => { vi.unstubAllGlobals(); config.set(null); editMode.set(false); });

describe('minimised: a tile of its size with its name and up to four icons', () => {
  const min = (children: any[], extra: any = {}) => folder('f', children, { display: 'collapsed', ...extra });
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
    const b = screen.getByRole('button', { name: 'f, folder with 3 items' });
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
    const { container } = await renderTab([folder('f', kids(3), { display: 'collapsed' }), tile('n', 14, 0)]);
    const before = el(container, 'n').getAttribute('style');
    expect(el(container, 'f').style.gridColumn).toBe('1 / span 4');
    await fireEvent.click(screen.getByRole('button', { name: /^f, folder with/ }));
    expect(el(container, 'f').style.gridColumn).toBe('1 / span 24');
    expect(el(container, 'f').style.gridRow).toBe('1 / span 12');
    expect(el(container, 'n').getAttribute('style')).toBe(before);
    expect(get(folderViewFor('d1'))).toEqual({ f: 'expanded' });
    expect(document.querySelector('[role="dialog"]')).toBeNull(); // nothing pops over
  });
  it('Enter (and Space) open it in place too', async () => {
    const { container } = await renderTab([folder('f', kids(3), { display: 'collapsed' })]);
    await fireEvent.keyDown(screen.getByRole('button', { name: /^f, folder with/ }), { key: 'Enter' });
    expect(el(container, 'f').style.gridColumn).toBe('1 / span 24');
  });
  it('the title bar has Minimise (no Maximise); minimising is remembered; Restore brings the saved default back', async () => {
    const { container } = await renderTab([folder('f', kids(3)), tile('n', 14, 0)]);
    expect(screen.queryByRole('button', { name: 'Maximise folder' })).toBeNull();
    const before = el(container, 'n').getAttribute('style');
    await fireEvent.click(screen.getByRole('button', { name: 'Minimise f' }));
    expect(el(container, 'f').classList.contains('collapsed')).toBe(true);
    expect(el(container, 'f').style.gridColumn).toBe('1 / span 4');
    expect(el(container, 'n').getAttribute('style')).toBe(before);
    expect(JSON.parse(localStorage.getItem('hops.folderView.d1')!)).toEqual({ f: 'collapsed' });
    await fireEvent.click(screen.getByRole('button', { name: 'Restore f' }));
    expect(el(container, 'f').style.gridColumn).toBe('1 / span 24');
    expect(document.activeElement?.getAttribute('aria-label')).toBe('Minimise f');
  });
  it('a remembered "maximised" (an older build) draws open in place', async () => {
    localStorage.setItem('hops.folderView.d1', JSON.stringify({ f: 'maximised' }));
    const { container } = await renderTab([folder('f', kids(1), { display: 'collapsed' })]);
    expect(el(container, 'f').style.gridColumn).toBe('1 / span 24');
    expect(document.querySelector('[role="dialog"]')).toBeNull();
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
  it('overfull: a page bar; page 1 holds what fits, › shows the rest, and this browser remembers the page', async () => {
    const { container } = await renderTab([folder('f', kids(12))]);
    // The bar takes 32 px: 302 - 32 = 270 → still 2 rows of 5 = 10 a page.
    expect(shownIds(container)).toEqual(kids(10).map((k) => k.id));
    expect(container.querySelector('[data-node-id="k11"]')).toBeNull();
    const next = container.querySelector('[data-page-bar="next"]') as HTMLButtonElement;
    const prev = container.querySelector('[data-page-bar="prev"]') as HTMLButtonElement;
    expect(prev.disabled).toBe(true);
    await fireEvent.click(next);
    expect(shownIds(container)).toEqual(['k11', 'k12']);
    expect(page(container).getAttribute('data-folder-page')).toBe('1');
    expect(get(folderNavFor('d1')).page).toEqual({ f: 1 });
    expect((container.querySelector('[data-page-bar="next"]') as HTMLButtonElement).disabled).toBe(true);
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
    const { container } = await renderTab([folder('f', kids(3), { contentSize: 'small' })]);
    const flow = page(container).querySelector('[data-container-id="f"]') as HTMLElement;
    expect(flow.style.gridAutoRows).toBe('60px');
    expect(flow.style.gridTemplateColumns).toBe('repeat(11, 60px)'); // 702 px / 60 px
  });
  it('an empty open folder says "Empty folder"', async () => {
    const { container } = await renderTab([folder('f', [])]);
    expect(within(el(container, 'f')).getByText('Empty folder')).toBeInTheDocument();
  });
});

// A drilled-in sub-folder is a folder inside a folder — every level is an inset
// box inside the last, with its own title bar — identical to a top folder's: its name on the
// left, the same minimise (–) on the right. The top folder's title stays its own. There is no ‹.
const nested = (c: ParentNode, id: string) => c.querySelector(`.nested-box[data-nested-folder="${id}"]`) as HTMLElement;
const barName = (c: ParentNode) => (c.querySelector('.folder-header h3, .folder-header .title-button') as HTMLElement | null)?.textContent?.trim();
describe('drilling into a sub-folder: a folder inside a folder, one inset box a level', () => {
  const tree = () => [folder('f', [kid('a'), sub('s', [kid('deep'), sub('s2', [kid('deeper')])], { display: 'expanded' })])];
  it('a sub-folder shows in the page as its minimised tile, whatever its saved display', async () => {
    const { container } = await renderTab(tree());
    expect(el(container, 's').classList.contains('collapsed')).toBe(true);
    expect(container.querySelector('[data-node-id="deep"]')).toBeNull();
    expect(container.querySelector('.nested-box')).toBeNull();
  });
  it('a click drills in: the top title stays, the sub-folder is an inset box with its name and minimise holding the page', async () => {
    const { container } = await renderTab(tree());
    await fireEvent.click(screen.getByRole('button', { name: /^s, folder with/ }));
    expect(get(folderNavFor('d1')).drill).toEqual({ f: ['s'] });
    expect(container.querySelector('nav.crumbs')).toBeNull(); // no breadcrumb any more
    expect(barName(el(container, 'f'))).toBe('f'); // the top folder keeps its own title
    const box = nested(el(container, 'f'), 's');
    expect(box).not.toBeNull();
    expect(el(container, 'f').querySelector('.folder-body')!.contains(box)).toBe(true);
    const head = box.querySelector(':scope > .nested-header') as HTMLElement;
    // The same controls as the top folder's bar, last in the bar; no ‹ back control.
    expect(within(head).queryByRole('button', { name: /^Back to/ })).toBeNull();
    expect(head.textContent).not.toContain('‹');
    expect(within(head).getByText('s')).toBeInTheDocument();
    const controls = head.lastElementChild as HTMLElement;
    expect(controls.classList.contains('folder-controls')).toBe(true);
    expect(within(controls).getByRole('button', { name: 'Minimise s' })).toBeInTheDocument();
    const top = el(container, 'f').querySelector('.folder-header') as HTMLElement;
    expect((top.lastElementChild as HTMLElement).classList.contains('folder-controls')).toBe(true);
    // The items sit inside the inset box.
    expect(box.contains(page(container))).toBe(true);
    expect(page(container).getAttribute('data-folder-id')).toBe('s');
    expect(shownIds(container)).toEqual(['deep', 's2']);
  });
  it('2 deep: three titled boxes, each inside the last; the page is in the innermost', async () => {
    setFolderDrill('d1', 'f', ['s', 's2']);
    const { container } = await renderTab(tree());
    const s = nested(el(container, 'f'), 's');
    const s2 = nested(s, 's2');
    expect(s2).not.toBeNull();
    expect(barName(el(container, 'f'))).toBe('f');
    expect((s.querySelector(':scope > .nested-header') as HTMLElement).textContent).toContain('s');
    expect((s2.querySelector(':scope > .nested-header') as HTMLElement).textContent).toContain('s2');
    expect(s2.contains(page(container))).toBe(true);
    expect(shownIds(container)).toEqual(['deeper']);
    expect(container.querySelectorAll('[data-folder-page]')).toHaveLength(1); // only the innermost page is drawn
  });
  it('minimise on an inset box goes up one level (back to its tile); an outer box\'s title goes back to that level; this browser remembers', async () => {
    setFolderDrill('d1', 'f', ['s', 's2']);
    const { container } = await renderTab(tree());
    await fireEvent.click(within(nested(container, 's2')).getByRole('button', { name: 'Minimise s2' }));
    expect(get(folderNavFor('d1')).drill).toEqual({ f: ['s'] });
    expect(nested(container, 's2')).toBeNull();
    expect(shownIds(container)).toEqual(['deep', 's2']);
    // Focus lands on its tile in the parent (the minimised box's control is gone).
    await tick();
    expect(document.activeElement).toBe(el(container, 's2').querySelector('.folder-collapsed-tile'));
    // Deeper again, then the TOP title goes all the way back.
    setFolderDrill('d1', 'f', ['s', 's2']);
    await tick();
    await fireEvent.click(nested(container, 's').querySelector(':scope > .nested-header .title-button')!);
    expect(get(folderNavFor('d1')).drill).toEqual({ f: ['s'] });
    setFolderDrill('d1', 'f', ['s', 's2']);
    await tick();
    await fireEvent.click(el(container, 'f').querySelector('.folder-header .title-button')!);
    expect(get(folderNavFor('d1')).drill).toEqual({});
    expect(container.querySelector('.nested-box')).toBeNull();
    expect(shownIds(container)).toEqual(['a', 's']);
  });
  it('the outer title bars are the go-up targets (data-crumb); the innermost bar is the folder shown (data-folder-bar)', async () => {
    setFolderDrill('d1', 'f', ['s', 's2']);
    const { container } = await renderTab(tree());
    const top = el(container, 'f').querySelector('.folder-header') as HTMLElement;
    expect(top.getAttribute('data-crumb')).toBe('f');
    expect(top.hasAttribute('data-folder-bar')).toBe(false);
    const sHead = nested(container, 's').querySelector(':scope > .nested-header') as HTMLElement;
    expect(sHead.getAttribute('data-crumb')).toBe('s');
    const s2Head = nested(container, 's2').querySelector(':scope > .nested-header') as HTMLElement;
    expect(s2Head.getAttribute('data-folder-bar')).toBe('s2');
    expect(s2Head.hasAttribute('data-crumb')).toBe(false);
    // Its minimise is the top folder's control: not a go-up target of its own (no data-crumb).
    expect(within(s2Head).getByRole('button', { name: 'Minimise s2' }).hasAttribute('data-crumb')).toBe(false);
    // No inset box is an item: the drag never takes it for a node.
    expect(container.querySelector('.nested-box[data-node-id]')).toBeNull();
  });
  it('an inset box shows its own colour', async () => {
    setFolderDrill('d1', 'f', ['s']);
    const { container } = await renderTab([folder('f', [sub('s', [kid('x')], { color: '#123456' })])]);
    expect(nested(container, 's').querySelector('.folder-surface, [style*="#123456"], [style*="rgb(18, 52, 86)"]')).not.toBeNull();
  });
  it('Enter drills in too; the box (and the neighbours) never change', async () => {
    const { container } = await renderTab([...tree(), tile('n', 14, 0)]);
    const before = [el(container, 'f').getAttribute('style'), el(container, 'n').getAttribute('style')];
    await fireEvent.keyDown(screen.getByRole('button', { name: /^s, folder with/ }), { key: 'Enter' });
    expect(shownIds(container)).toEqual(['deep', 's2']);
    expect([el(container, 'f').getAttribute('style'), el(container, 'n').getAttribute('style')]).toEqual(before);
  });
  it('the remembered path is restored on the next visit, and a stale one goes as far as it still holds', async () => {
    setFolderDrill('d1', 'f', ['s', 'gone']);
    const { container } = await renderTab(tree());
    expect(page(container).getAttribute('data-folder-id')).toBe('s');
    expect(nested(container, 's')).not.toBeNull();
  });
  it('each level remembers its own page; edit mode pages the inset box in its stored (smaller) box', async () => {
    setFolderDrill('d1', 'f', ['s']);
    setFolderPage('d1', 's', 1);
    setFolderPage('d1', 'f', 1);
    // f's content 702 x 302; s's box inside it 684 x 256 → 5 a row, 2 rows; 12 items → page bar → 1 row of 5.
    const { container } = await renderEditing([folder('f', [...kids(11), sub('s', kids(12, 'x'))])]);
    expect(page(container).getAttribute('data-folder-per-page')).toBe('5');
    expect(shownIds(container)).toEqual(['x6', 'x7', 'x8', 'x9', 'x10']);
    expect(nested(container, 's').querySelector('[data-page-bar="next"]')).not.toBeNull();
    await fireEvent.click(el(container, 'f').querySelector('.folder-header .title-button')!);
    expect(shownIds(container)).toEqual(['k11', 's']); // f's own page 2
  });
  it('edit mode, not enough room in the stored box: a deep level says so visibly, and draws no clipped items', async () => {
    setFolderDrill('d1', 'f', ['s', 's2']);
    // 4 x 5 at 60 px cells: content 222 x 242; a level takes 70 px (24 tab allowance + 28 bar + 18):
    // s 204 x 172 (fits a 120 px item); s2 186 x 102 (does not).
    const { container } = await renderEditing([folder('f', [sub('s', [sub('s2', [kid('deeper')])])], { placement: { x: 0, y: 0, w: 4, h: 5 } })]);
    const note = el(container, 'f').querySelector('[data-folder-no-room]') as HTMLElement;
    expect(note).not.toBeNull();
    expect(note.textContent).toMatch(/Not enough room — make the folder bigger/);
    expect(note.getAttribute('role')).toBe('status');
    expect(container.querySelector('[data-node-id="deeper"]')).toBeNull();
    // s2's body (102 + 16 px) holds the note: it is drawn inside the innermost box.
    expect(nested(container, 's2').querySelector(':scope > .nested-body > [data-folder-no-room]')).toBe(note);
    // One level up there is room: no note.
    await fireEvent.click(within(nested(container, 's2')).getByRole('button', { name: 'Minimise s2' }));
    expect(el(container, 'f').querySelector('[data-folder-no-room]')).toBeNull();
    expect(shownIds(container)).toEqual(['s2']);
  });
  it('edit mode, room for one item but not for the page bar its items need: "Not enough room", nothing clipped', async () => {
    setFolderDrill('d1', 'f', ['a', 'b', 'c', 's']);
    // 4 x 8 at 60 px: content 222 x 422; four levels in (70 px each) s's box is 150 x 142: it holds
    // one 120 px item, but 3 items need a page bar (142 - 32 < 120).
    const deep = sub('a', [sub('b', [sub('c', [sub('s', kids(3, 'x'))])])]);
    const { container } = await renderEditing([folder('f', [deep], { placement: { x: 0, y: 0, w: 4, h: 8 } })]);
    expect(el(container, 'f').querySelector('[data-folder-no-room]')).not.toBeNull();
    expect(container.querySelector('[data-node-id="x1"]')).toBeNull();
    expect(container.querySelector('[data-page-bar]')).toBeNull();
  });
  it('edit mode, so deep the inset bars run out of room: the note is on the folder\'s own body, always seen', async () => {
    setFolderDrill('d1', 'f', ['a', 'b', 'c', 'd']);
    // 4 x 4 at 60 px: content 182 px high; four inset levels need 4 x 70 = 280 px of tabs, bars and padding.
    const deep = sub('a', [sub('b', [sub('c', [sub('d', [kid('z')])])])]);
    const { container } = await renderEditing([folder('f', [deep], { placement: { x: 0, y: 0, w: 4, h: 4 } })]);
    const note = el(container, 'f').querySelector(':scope > .folder-body > [data-folder-no-room]');
    expect(note).not.toBeNull();
    expect(note!.textContent).toMatch(/Not enough room — make the folder bigger/);
    expect(el(container, 'f').querySelectorAll('[data-folder-no-room]')).toHaveLength(1);
  });
  it('edit mode, an own-size level so deep the inset bars run out of room: still a visible note on the folder\'s own body', async () => {
    setFolderDrill('d1', 'f', ['a', 'b', 'c', 'd']);
    // As above, but the deepest level shows a Large tile at its own size: no box left for it, no clipped
    // item, and the note is where it is always seen.
    const deep = sub('a', [sub('b', [sub('c', [sub('d', [kid('z', { size: 'large' })], { itemSizing: 'own' })])])]);
    const { container } = await renderEditing([folder('f', [deep], { placement: { x: 0, y: 0, w: 4, h: 4 } })]);
    const note = el(container, 'f').querySelector(':scope > .folder-body > [data-folder-no-room]');
    expect(note).not.toBeNull();
    expect(note!.textContent).toMatch(/Not enough room — make the folder bigger/);
    expect(container.querySelector('[data-node-id="z"]')).toBeNull();
    expect(el(container, 'f').querySelector('[data-folder-item-too-big]')).toBeNull();
  });
  it('edit mode, a tight own-size level with room for a cell: its too-big item is drawn smaller and the note is inside it, visible', async () => {
    setFolderDrill('d1', 'f', ['s']);
    // 4 x 5 at 60 px: s's box is 204 x 172 px — 3 cells; the Large (8) tile is drawn 3 x 3 cells, with the note.
    const { container } = await renderEditing([folder('f', [sub('s', [kid('z', { size: 'large' })], { itemSizing: 'own' })], { placement: { x: 0, y: 0, w: 4, h: 5 } })]);
    const note = nested(container, 's').querySelector(':scope > .nested-body > [data-folder-item-too-big]');
    expect(note).not.toBeNull();
    expect(note!.textContent).toMatch(/Too small to show “z” at its size/);
    expect(container.querySelector('[data-node-id="z"]')).not.toBeNull();
  });
  it('outside edit mode the same folder is drawn taller and shows its items; the stored box is untouched', async () => {
    setFolderDrill('d1', 'f', ['s', 's2']);
    const f = folder('f', [sub('s', [sub('s2', [kid('deeper')])])], { placement: { x: 0, y: 0, w: 4, h: 5 } });
    const { container } = await renderTab([f]);
    expect(el(container, 'f').querySelector('[data-folder-no-room]')).toBeNull();
    expect(container.querySelector('[data-node-id="deeper"]')).not.toBeNull();
    expect(Number(el(container, 'f').getAttribute('data-render-grown'))).toBeGreaterThan(0);
    expect(f.placement.h).toBe(10);
  });
  it('outside edit mode, too narrow for one item: the note tells a viewer nothing about resizing', async () => {
    setFolderDrill('d1', 'f', ['s']);
    const f = folder('f', [sub('s', [kid('wide')], { contentSize: 'large' })], { placement: { x: 0, y: 0, w: 4, h: 5 } });
    const { container } = await renderTab([f]);
    const note = el(container, 'f').querySelector('[data-folder-no-room]');
    expect(note?.textContent).toBe('Not enough room to show this folder.');
    expect(container.querySelector('[data-node-id="wide"]')).toBeNull();
  });
  it('an empty sub-folder says "Empty folder", never "Not enough room", viewing and editing', async () => {
    const tree = () => [folder('f', [sub('s', [])], { placement: { x: 0, y: 0, w: 24, h: 4 } })];
    setFolderDrill('d1', 'f', ['s']);
    const viewing = await renderTab(tree());
    expect(nested(viewing.container, 's').querySelector('.empty-note')?.textContent).toBe('Empty folder');
    expect(el(viewing.container, 'f').querySelector('[data-folder-no-room]')).toBeNull();
    expect(el(viewing.container, 'f').hasAttribute('data-render-grown')).toBe(false);
    viewing.unmount();
    const { container } = await renderEditing(tree());
    expect(nested(container, 's').querySelector('.empty-note')?.textContent).toBe('Empty folder');
    expect(el(container, 'f').querySelector('[data-folder-no-room]')).toBeNull();
  });
  it('an untitled sub-folder\'s inset bar says "Untitled folder" (muted), and an outer one goes up', async () => {
    setFolderDrill('d1', 'f', ['s', 's2']);
    const { container } = await renderTab([folder('f', [sub('s', [sub('s2', [kid('z')])], { showTitle: false })])]);
    const head = nested(container, 's').querySelector(':scope > .nested-header') as HTMLElement;
    const label = within(head).getByRole('button', { name: 'Untitled folder' });
    expect(label.classList.contains('muted')).toBe(true);
    await fireEvent.click(label);
    expect(get(folderNavFor('d1')).drill).toEqual({ f: ['s'] });
    const inner = nested(container, 's').querySelector(':scope > .nested-header') as HTMLElement;
    expect(within(inner).getByText('Untitled folder').classList.contains('muted')).toBe(true);
    // Its minimise is still a labelled button.
    expect(within(inner).getByRole('button', { name: 'Minimise Untitled folder' })).toBeInTheDocument();
  });
  it('a sub-folder deleted elsewhere closes, saying so', async () => {
    setFolderDrill('d1', 'f', ['s']);
    const { container, rerender, dash } = await renderTab(tree());
    toast.clear();
    const gone = { ...dash, tabs: [{ ...dash.tabs[0], root: { columns: 24, children: [folder('f', [kid('a')])] } }] };
    config.set({ schemaVersion: 3, layoutVersion: 3, dashboards: [gone] } as any);
    await rerender({ dashboard: gone, tab: gone.tabs[0] });
    await tick();
    expect(shownIds(container)).toEqual(['a']);
    expect(get(toast).at(-1)?.message).toMatch(/A folder you had open was changed elsewhere and has been closed/);
  });
});

describe('every box\'s controls are named for their box: no two controls share a name', () => {
  const names = (c: ParentNode) =>
    Array.from(c.querySelectorAll('button')).map((b) => b.getAttribute('aria-label') ?? b.textContent?.trim() ?? '');
  it('two open folders and a drilled inset box: "Minimise <name>" each, every button name unique', async () => {
    setFolderDrill('d1', 'Lights', ['Lamps']);
    const { container } = await renderTab([
      folder('Lights', [kid('a'), sub('Lamps', [kid('b')])]),
      folder('Media', kids(2), { placement: { x: 12, y: 0, w: 12, h: 6 } }),
      folder('', kids(1, 'u'), { id: 'blank', placement: { x: 0, y: 6, w: 12, h: 6 } })
    ]);
    expect(screen.getByRole('button', { name: 'Minimise Lights' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Minimise Media' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Minimise Lamps' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Minimise Untitled folder' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Minimise folder' })).toBeNull();
    const all = names(container);
    expect(all.length).toBeGreaterThan(3);
    expect(new Set(all).size, `duplicate names: ${all.join(' | ')}`).toBe(all.length);
  });
  it('Restore is "Restore <name>" on the open bar and on the minimised tile', async () => {
    setFolderView('d1', 'Lights', 'collapsed');
    setFolderView('d1', 'Media', 'expanded'); // saved minimised, open here: Restore is on its open bar
    const { container } = await renderTab([
      folder('Lights', kids(2)),
      folder('Media', kids(2), { display: 'collapsed', placement: { x: 12, y: 0, w: 12, h: 6 } })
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

describe('untitled folders (showTitle: false): the bar shows only the controls, drilled in or not', () => {
  it('no name in the bar, but Minimise is there; drilled in, the sub-folder is an inset box', async () => {
    const { container } = await renderTab([folder('f', [sub('s', [kid('deep')])], { showTitle: false, name: 'Hidden' })]);
    const bar = el(container, 'f').querySelector('.folder-header') as HTMLElement;
    expect(within(bar).queryByText('Hidden')).toBeNull();
    // Named as an inset box is: a hidden title reads "Untitled folder", as it does there.
    expect(within(bar).getByRole('button', { name: 'Minimise Untitled folder' })).toBeInTheDocument();
    await fireEvent.click(screen.getByRole('button', { name: /^s, folder with/ }));
    expect(within(bar).queryByText('Hidden')).toBeNull(); // never a breadcrumb in its bar
    expect(bar.getAttribute('data-crumb')).toBe('f'); // still the drag's go-up target
    expect(within(nested(container, 's')).getByRole('button', { name: 'Minimise s' })).toBeInTheDocument();
  });
  it('while shapes are not drawn, a "folder-paper" folder draws the same rounded box', async () => {
    const { container } = await renderTab([folder('f', kids(1), { shape: 'folder-paper' })]);
    expect(el(container, 'f').classList.contains('folder-style')).toBe(false);
  });
});

describe('a minimised folder can show its own icon', () => {
  addIcon('mdi:home', { body: '<path d="M0 0h24v24H0z"/>', width: 24, height: 24 }); // offline: no fetch
  addIcon('mdi:folder', { body: '<path d="M0 0h24v24H0z"/>', width: 24, height: 24 });
  const min = (extra: any = {}, children: any[] = kids(3)) => folder('f', children, { display: 'collapsed', ...extra });
  const tileOf = (c: ParentNode) => el(c, 'f').querySelector('.folder-collapsed-tile') as HTMLElement;
  it('own icon replaces the previews', async () => {
    const { container } = await renderTab([min({ minimisedIcon: 'own', iconUrl: '/icons/f.png' })]);
    const own = tileOf(container).querySelector('[data-own-icon]')!;
    expect(own.querySelector('img')!.getAttribute('src')).toBe('/icons/f.png');
    expect(tileOf(container).querySelector('.preview-grid')).toBeNull();
    expect(within(tileOf(container)).getByText('f')).toBeInTheDocument();
  });
  it('an iconify icon is drawn too, on its backing colour', async () => {
    const { container } = await renderTab([min({ minimisedIcon: 'own', icon: 'mdi:home', iconBgColor: '#336699' })]);
    const own = tileOf(container).querySelector('[data-own-icon]') as HTMLElement;
    expect(own.querySelector('svg')).not.toBeNull();
    expect(own.style.backgroundColor).toBe('rgb(51, 102, 153)');
    expect(own.classList.contains('has-bg')).toBe(true);
  });
  it('with both an uploaded image and an iconify icon, the image wins (as in the header)', async () => {
    const { container } = await renderTab([min({ minimisedIcon: 'own', iconUrl: '/icons/f.png', icon: 'mdi:home' })]);
    const own = tileOf(container).querySelector('[data-own-icon]')!;
    expect(own.querySelector('img')!.getAttribute('src')).toBe('/icons/f.png');
    expect(own.querySelector('svg')).toBeNull();
  });
  it('"A folder icon" with no icon set shows a plain folder icon, never the icons inside (no note needed)', async () => {
    for (const editing of [false, true]) {
      const { container, unmount } = editing ? await renderEditing([min({ minimisedIcon: 'own' })]) : await renderTab([min({ minimisedIcon: 'own' })]);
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
    const { container } = await renderTab([min({ minimisedIcon: 'own' }, [])]);
    expect(tileOf(container).querySelector('[data-own-icon] svg')).not.toBeNull();
    expect(within(tileOf(container)).queryByText('Empty folder')).toBeNull();
  });
  it('a closed folder inside a folder, set to "A folder icon" with none set, shows the folder icon', async () => {
    const { container } = await renderTab([folder('f', [sub('s', kids(3), { minimisedIcon: 'own' })])]);
    const t = el(container, 's').querySelector('.folder-collapsed-tile') as HTMLElement;
    expect(t.querySelector('[data-own-icon] svg')).not.toBeNull();
    expect(t.querySelector('.preview-grid')).toBeNull();
  });
  it('contents or absent keeps the previews', async () => {
    for (const extra of [{}, { minimisedIcon: 'contents' }]) {
      const { container, unmount } = await renderTab([min({ ...extra, iconUrl: '/icons/f.png' })]);
      expect(tileOf(container).querySelector('.preview-grid')).not.toBeNull();
      expect(tileOf(container).querySelector('[data-own-icon]')).toBeNull();
      unmount();
    }
  });
  it('a Small tile shows the own icon, under its name (as a Small tile shows its icon)', async () => {
    const { container } = await renderTab([min({ minimisedIcon: 'own', iconUrl: '/icons/f.png', size: 'small' })]);
    expect(tileOf(container).querySelector('[data-own-icon]')).not.toBeNull();
    expect(tileOf(container).querySelector('.preview-grid')).toBeNull();
    expect(tileOf(container).querySelector('.collapsed-name')).not.toBeNull();
  });
  it('a tab look shows it on the front panel, under the name', async () => {
    const { container } = await renderTab([min({ minimisedIcon: 'own', iconUrl: '/icons/f.png', shape: 'folder-paper' })]);
    const t = tileOf(container);
    expect(t.classList.contains('tabbed')).toBe(true);
    expect(t.querySelector('.collapsed-name')!.compareDocumentPosition(t.querySelector('[data-own-icon]')!) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });
  it('untitled with own still shows its icon', async () => {
    const { container } = await renderTab([min({ minimisedIcon: 'own', iconUrl: '/icons/f.png', showTitle: false })]);
    expect(tileOf(container).querySelector('[data-own-icon]')).not.toBeNull();
  });
  it('an empty folder with an own icon shows the icon, not "Empty folder"', async () => {
    const { container } = await renderTab([min({ minimisedIcon: 'own', iconUrl: '/icons/f.png' }, [])]);
    expect(tileOf(container).querySelector('[data-own-icon]')).not.toBeNull();
    expect(within(tileOf(container)).queryByText('Empty folder')).toBeNull();
  });
  it('an uploaded image that will not load shows a folder glyph, never an empty face', async () => {
    const { container } = await renderTab([min({ minimisedIcon: 'own', iconUrl: '/icons/gone.png' })]);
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
    const { container } = await renderTab([folder('f', [sub('s', [kid('deep')], { minimisedIcon: 'own', iconUrl: '/icons/s.png' })])]);
    expect(el(container, 's').querySelector('.folder-collapsed-tile [data-own-icon] img')).not.toBeNull();
  });
});

describe('a folder opened inside another shows its icon', () => {
  const drill = async () => fireEvent.click(screen.getByRole('button', { name: /^s, folder with/ }));
  it('nested folder header shows its icon (rounded)', async () => {
    const { container } = await renderTab([folder('f', [sub('s', [kid('deep')], { iconUrl: '/icons/s.png' })])]);
    await drill();
    const img = nested(container, 's').querySelector(':scope > .nested-header img.folder-icon-img') as HTMLImageElement;
    expect(img).not.toBeNull();
    expect(img.getAttribute('src')).toBe('/icons/s.png');
  });
  it('nested folder header shows its icon (folder-paper tab)', async () => {
    const { container } = await renderTab([folder('f', [sub('s', [kid('deep')], { iconUrl: '/icons/s.png', shape: 'folder-paper' })], { shape: 'folder-paper' })]);
    await drill();
    expect(container.querySelector('[data-folder-tab="s"] img.tab-icon')).not.toBeNull();
  });
  it('nested folder-paper tab shows an iconify icon', async () => {
    addIcon('mdi:home', { body: '<path d="M0 0h24v24H0z"/>', width: 24, height: 24 }); // offline: no fetch
    const { container } = await renderTab([folder('f', [sub('s', [kid('deep')], { icon: 'mdi:home', shape: 'folder-paper' })], { shape: 'folder-paper' })]);
    await drill();
    expect(container.querySelector('[data-folder-tab="s"] .tab-icon')).not.toBeNull();
  });
  it('untitled nested folder shows no icon', async () => {
    const { container } = await renderTab([folder('f', [sub('s', [kid('deep')], { iconUrl: '/icons/s.png', showTitle: false })])]);
    await drill();
    expect(nested(container, 's').querySelector(':scope > .nested-header img')).toBeNull();
  });
});

describe('edit mode looks the same (WYSIWYG), plus handles', () => {
  it('the page bar and nested boxes are the same; Minimise sets the draft\'s saved default (one undo step)', async () => {
    setFolderDrill('d1', 'f', ['s']);
    const { container } = await renderEditing([folder('f', [kid('a'), sub('s', kids(12, 'x'))])]);
    expect(page(container).getAttribute('data-folder-id')).toBe('s'); // drill-down works while editing
    expect(nested(container, 's').contains(page(container))).toBe(true);
    expect(container.querySelector('[data-page-bar="next"]')).not.toBeNull();
    expect(screen.getByRole('button', { name: 'Edit f' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Minimise f' }).getAttribute('title')).toBe('Minimise f (sets how it starts)');
    await fireEvent.click(screen.getByRole('button', { name: 'Minimise f' }));
    const s = get(session)!;
    expect((s.draft.tabs[0].root.children[0] as any).display).toBe('collapsed');
    expect(s.undo).toHaveLength(1);
    expect(get(folderViewFor('d1'))).toEqual({});
    expect(get(selectedNodes).has('f')).toBe(false);
  });
  it('right-click on an inset box\'s bar opens THAT sub-folder\'s menu', async () => {
    setFolderDrill('d1', 'f', ['s']);
    const { container } = await renderEditing([folder('f', [kid('a'), sub('s', kids(2, 'x'))])]);
    const head = nested(container, 's').querySelector(':scope > .nested-header') as HTMLElement;
    try {
      await fireEvent.contextMenu(head, { clientX: 50, clientY: 60 });
      expect(get(editorMenu)?.target).toEqual({ kind: 'node', id: 's' });
      // On the top folder's own bar it is still the top folder's.
      editorMenu.set(null);
      await fireEvent.contextMenu(el(container, 'f').querySelector('.folder-header')!, { clientX: 50, clientY: 20 });
      expect(get(editorMenu)?.target).toEqual({ kind: 'node', id: 'f' });
    } finally {
      editorMenu.set(null);
    }
  });
  it('each inset box has its own edit handle, which edits that sub-folder', async () => {
    setFolderDrill('d1', 'f', ['s']);
    const { container } = await renderEditing([folder('f', [kid('a'), sub('s', kids(2, 'x'))])]);
    const head = nested(container, 's').querySelector(':scope > .nested-header') as HTMLElement;
    try {
      await fireEvent.click(within(head).getByRole('button', { name: 'Edit s' }));
      expect(get(editorDialog)).toEqual({ kind: 'folder', id: 's' });
      expect(get(selectedNodes).has('f')).toBe(false); // the click is the handle's own
      // Its minimise in edit mode goes up (this browser's memory, never the draft), and never selects or edits.
      editorDialog.set(null);
      await fireEvent.click(within(head).getByRole('button', { name: 'Minimise s' }));
      expect(get(folderNavFor('d1')).drill).toEqual({});
      expect(get(editorDialog)).toBeNull();
      expect(get(selectedNodes).has('f')).toBe(false);
      expect(get(session)!.undo).toHaveLength(0);
    } finally {
      editorDialog.set(null);
    }
  });
  // Click, Enter and the menu's Open ALL open a minimised folder, in edit
  // mode too — the draft's saved default, one undo step. A double-click still only edits.
  const displayOf = () => (get(session)!.draft.tabs[0].root.children[0] as any).display;
  it('a click on a minimised folder opens it (the draft, one undo step) and selects it', async () => {
    vi.useFakeTimers();
    try {
      await renderEditing([folder('f', kids(2), { display: 'collapsed' })]);
      await fireEvent.click(screen.getByRole('button', { name: /^f, folder with/ }), { detail: 1 });
      expect(get(selectedNodes).has('f')).toBe(true);
      await vi.advanceTimersByTimeAsync(1000);
      expect(displayOf()).toBe('expanded');
      expect(get(session)!.undo).toHaveLength(1);
      expect(get(session)!.lastLabel).toBe('Open folder');
    } finally {
      vi.useRealTimers();
    }
  });
  it('Enter opens it like the menu\'s Open', async () => {
    await renderEditing([folder('f', kids(2), { display: 'collapsed' })]);
    await fireEvent.keyDown(screen.getByRole('button', { name: /^f, folder with/ }), { key: 'Enter' });
    expect(displayOf()).toBe('expanded');
    expect(get(session)!.undo).toHaveLength(1);
  });
  it('a double-click edits it and never also opens it', async () => {
    vi.useFakeTimers();
    try {
      await renderEditing([folder('f', kids(2), { display: 'collapsed' })]);
      const t = screen.getByRole('button', { name: /^f, folder with/ });
      await fireEvent.click(t, { detail: 1 });
      await fireEvent.click(t, { detail: 2 });
      await fireEvent.dblClick(t, { detail: 2 });
      expect(get(editorDialog)).toEqual({ kind: 'folder', id: 'f' });
      await vi.advanceTimersByTimeAsync(1000);
      expect(displayOf()).toBe('collapsed');
      expect(get(session)!.undo).toHaveLength(0);
    } finally {
      vi.useRealTimers();
      editorDialog.set(null);
    }
  });
  it('Ctrl+click only adds it to the selection (it does not open)', async () => {
    vi.useFakeTimers();
    try {
      await renderEditing([folder('f', kids(2), { display: 'collapsed' }), tile('t9', 20, 0)]);
      await fireEvent.click(screen.getByRole('button', { name: /^f, folder with/ }), { detail: 1, ctrlKey: true });
      await vi.advanceTimersByTimeAsync(1000);
      expect(get(selectedNodes).has('f')).toBe(true);
      expect(displayOf()).toBe('collapsed');
    } finally {
      vi.useRealTimers();
    }
  });
  it('a click on a sub-folder on a page drills into it (this browser\'s memory), without selecting it', async () => {
    vi.useFakeTimers();
    try {
      const { container } = await renderEditing([folder('f', [kid('a'), sub('s', kids(3, 'x'))])]);
      await fireEvent.click(screen.getByRole('button', { name: /^s, folder with/ }), { detail: 1 });
      await vi.advanceTimersByTimeAsync(1000);
      await tick();
      expect(page(container).getAttribute('data-folder-id')).toBe('s');
      expect(get(selectedNodes).has('s')).toBe(false);
      expect(get(session)!.undo).toHaveLength(0);
    } finally {
      vi.useRealTimers();
    }
  });
  it('remembered views are not applied while editing (the saved layout shows), so no Restore', async () => {
    setFolderView('d1', 'f', 'collapsed');
    const { container } = await renderEditing([folder('f', kids(2))]);
    expect(el(container, 'f').classList.contains('collapsed')).toBe(false);
    expect(screen.queryByRole('button', { name: /^Restore / })).toBeNull();
  });
});

describe('phone (stacked): the same component at full width', () => {
  it('an open folder spans the row and shows ALL its items, never paged; a minimised one is a tile', async () => {
    width = 500;
    const { container } = await renderTab([folder('f', kids(30)), folder('m', kids(2), { display: 'collapsed', placement: { x: 0, y: 6, w: 6, h: 4 } })]);
    expect(el(container, 'f').getAttribute('style')).toContain('grid-column: 1 / -1');
    expect(container.querySelector('[data-node-id="f"] [data-page-bar]')).toBeNull();
    expect(shownIds(container).length).toBe(30);
    expect(el(container, 'm').classList.contains('collapsed')).toBe(true);
    // Items are the phone tab tile's column wide (jsdom: a 1024 px window → 135 px minimum, 14 px gap):
    // the tab has 3 columns of (500 - 28) / 3 px; the folder (482 px inside) fits 2 of them.
    const flow = page(container).querySelector('[data-container-id="f"]') as HTMLElement;
    expect(flow.style.gridTemplateColumns).toBe('repeat(2, 157.33px)');
    expect(flow.style.gap).toBe('14px');
    // Unfitted, like a phone tab tile (its size's own minimum height).
    expect(flow.querySelector('button.entry')!.classList.contains('fill')).toBe(false);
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
  it('the innermost title bar names the folder it shows: itself, or the sub-folder drilled into', async () => {
    const { container } = await renderTab([folder('f', [kid('a'), sub('s', [kid('deep')])])]);
    expect(container.querySelector('.folder-header')!.getAttribute('data-folder-bar')).toBe('f');
    await fireEvent.click(screen.getByRole('button', { name: /^s, folder with/ }));
    expect(container.querySelectorAll('[data-folder-bar]')).toHaveLength(1);
    expect(container.querySelector('.nested-header')!.getAttribute('data-folder-bar')).toBe('s');
  });
  it('a minimised folder has no title bar target', async () => {
    const { container } = await renderTab([folder('f', kids(2), { display: 'collapsed' })]);
    expect(container.querySelector('[data-folder-bar]')).toBeNull();
  });
});

// Backstop: a box below its minimum — which the server refuses, so
// only reachable by a bug — says so visibly instead of clipping its item or page bar.
describe('an undersized open box is flagged, never clipped silently', () => {
  // A 24 x 4 box (the Medium minimum at the reference cell) at 1024 px: cells of 42.7 px,
  // content 106 px high, the page bar a full row needs leaves 74 px < one 85 px item.
  it('view mode: a 24 x 4 box at 1024 px with a full row is drawn taller on this screen (render-only), never "too small"', async () => {
    width = 1024;
    const { container } = await renderTab([
      folder('f', kids(12), { placement: { x: 0, y: 0, w: 24, h: 4 } }),
      folder('g', kids(1), { placement: { x: 0, y: 4, w: 24, h: 4 } })
    ]);
    expect(el(container, 'f').querySelector('[data-folder-too-small]')).toBeNull();
    expect(el(container, 'f').getAttribute('data-render-grown')).toBe('2');
    expect(el(container, 'f').getAttribute('style')).toContain('grid-row: 1 / span 10');
    expect(el(container, 'f').querySelector('[data-folder-page-content]')).not.toBeNull();
    // The folder below moves down by the same row; nothing is saved (the stored boxes are unchanged).
    expect(el(container, 'g').getAttribute('style')).toContain('grid-row: 11 / span 8');
  });
  it('edit mode (option A): the SAVED box is drawn and says, in place of its contents, that it is taller here', async () => {
    width = 1024;
    const { container } = await renderEditing([folder('f', kids(12), { placement: { x: 0, y: 0, w: 24, h: 4 } })]);
    expect(el(container, 'f').getAttribute('style')).toContain('grid-row: 1 / span 8');
    expect(el(container, 'f').hasAttribute('data-render-grown')).toBe(false);
    const note = el(container, 'f').querySelector('[data-folder-taller-here]');
    expect(note!.textContent).toMatch(/Taller on this screen — shown at its saved size while editing\. Edit on a wider screen, or make it bigger\./);
    // Nothing is drawn clipped behind the note: no page of items, no page bar.
    expect(el(container, 'f').querySelector('[data-folder-page-content]')).toBeNull();
    expect(el(container, 'f').querySelector('.page-bar')).toBeNull();
  });
  it('edit mode: a box stored BELOW its minimum keeps the "too small" backstop (and the min note)', async () => {
    width = 1024;
    const { container } = await renderEditing([folder('f', kids(12), { placement: { x: 0, y: 0, w: 24, h: 2 } })]);
    expect(el(container, 'f').querySelector('[data-folder-too-small]')!.textContent).toMatch(/Too small to show its contents — resize it/);
    expect(el(container, 'f').querySelector('[data-folder-taller-here]')).toBeNull();
    expect(el(container, 'f').querySelector('[data-folder-below-min]')).not.toBeNull();
  });
  it('edit mode: a MINIMISED folder is its own-size tile, never covered by the below-minimum note', async () => {
    width = 1280;
    const { container } = await renderEditing([folder('f', kids(3), { display: 'collapsed', placement: { x: 0, y: 0, w: 3, h: 5 } })]);
    expect(el(container, 'f').querySelector('[data-folder-below-min]')).toBeNull();
    expect(container.querySelector('[data-folder-below-min]')).toBeNull();
  });
  it('the same folder one row taller has no note, in either mode', async () => {
    width = 1024;
    const { container } = await renderTab([folder('f', kids(12), { placement: { x: 0, y: 0, w: 24, h: 5 } })]);
    expect(el(container, 'f').querySelector('[data-folder-too-small]')).toBeNull();
    expect(el(container, 'f').hasAttribute('data-render-grown')).toBe(false);
  });
});

// Item 16 / 18: every folder look takes its Auto text from the ONE rule tiles use (most readable);
// an outline is see-through, so Light and Dark are used as chosen and Auto is the theme's text.
describe('folder text colour: one rule with tiles', () => {
  const openText = (c: HTMLElement, id: string) =>
    (c.querySelector(`[aria-label="${id} folder"]`) as HTMLElement).style.color;
  // Batch B 2 (option A): APCA picks white on #3b82f6 (the colour is drawn darker so it reaches 4.5:1).
  it.each(['rounded', 'folder-flat', 'simple-tab'])('#3b82f6 gives white text on a %s folder', async (shape) => {
    const { container } = await renderTab([folder('f', [kid('a')], { color: '#3b82f6', shape })]);
    expect(openText(container, 'f')).toBe('rgb(255, 255, 255)');
  });
  it('an outlined folder uses Light and Dark as chosen; Auto is the theme text', async () => {
    for (const [tc, want] of [['light', 'rgb(255, 255, 255)'], ['dark', 'rgb(0, 0, 0)'], ['auto', 'inherit'], [undefined, 'inherit']] as const) {
      const { container, unmount } = await renderTab([folder('f', [kid('a')], { color: '#3b82f6', shape: 'folder-outline', textColor: tc })]);
      expect(openText(container, 'f')).toBe(want);
      unmount();
    }
  });
  // Batch A defect 1: Light / Dark made no difference on a folder with no colour of its own (Auto there
  // stays the theme's text). Every place the folder's own text shows takes the choice.
  const WANT = { light: 'rgb(255, 255, 255)', dark: 'rgb(0, 0, 0)' } as const;
  it.each(['rounded', 'folder-flat', 'simple-tab'])('a folder with no colour of its own: Light and Dark are used on an open %s folder', async (shape) => {
    for (const tc of ['light', 'dark'] as const) {
      const { container, unmount } = await renderTab([folder('f', [kid('a')], { shape, textColor: tc })]);
      expect(openText(container, 'f'), tc).toBe(WANT[tc]);
      unmount();
    }
  });
  it('a closed folder with no colour of its own: Light and Dark reach its name (and its tab)', async () => {
    for (const shape of ['rounded', 'folder-flat']) {
      for (const tc of ['light', 'dark'] as const) {
        const { container, unmount } = await renderTab([folder('f', [kid('a')], { shape, textColor: tc, display: 'collapsed' })]);
        const face = el(container, 'f').querySelector('.folder-collapsed-tile') as HTMLElement;
        expect(face.style.color, `${shape} ${tc}`).toBe(WANT[tc]);
        unmount();
      }
    }
  });
  // Batch B 1: Auto on a folder with no colour draws on the theme surface, so its text is the theme's
  // text token, never inherited from a coloured folder around it (black on dark slate was ~1.3:1).
  const THEME_TEXT = 'var(--text-primary)';
  it('a drilled level with no colour of its own: Light and Dark are used on its inset box; Auto is the theme text where the theme surface is drawn', async () => {
    for (const shape of ['rounded', 'folder-flat']) {
      for (const tc of ['light', 'dark', 'auto'] as const) {
        setFolderDrill('d1', 'f', ['s']);
        const { container, unmount } = await renderTab([
          folder('f', [sub('s', [kid('deep')], { shape, textColor: tc })], { color: '#8b5cf6' })
        ]);
        // A Rounded level with no look of its own draws no surface (the colour around it shows
        // through), so Auto there is still the text it sits in; a tab shape draws the theme surface.
        const want = tc !== 'auto' ? WANT[tc] : shape === 'rounded' ? '' : THEME_TEXT;
        expect(nested(el(container, 'f'), 's').style.color, `${shape} ${tc}`).toBe(want);
        unmount();
        resetFolderViewsForTests();
      }
    }
  });
  it('a drilled Rounded level with no colour but a background of its own draws the theme surface: Auto is the theme text', async () => {
    setFolderDrill('d1', 'f', ['s']);
    const { container } = await renderTab([
      folder('f', [sub('s', [kid('deep')], { shape: 'rounded', background: { type: 'color', value: '#123456' } })], { color: '#8b5cf6' })
    ]);
    expect(nested(el(container, 'f'), 's').style.color).toBe(THEME_TEXT);
  });
  // A folder inside a folder is always closed (its tile); opening it drills in (the test above).
  const faceText = (c: HTMLElement, id: string) => (el(c, id).querySelector('.folder-collapsed-tile') as HTMLElement).style.color;
  it.each(['rounded', 'folder-flat', 'simple-tab'])('a closed %s folder with no colour of its own inside a coloured one: Auto is the theme text', async (shape) => {
    const { container } = await renderTab([folder('f', [sub('s', [kid('deep')], { shape, display: 'collapsed' })], { color: '#8b5cf6', textColor: 'light' })]);
    expect(faceText(container, 's')).toBe(THEME_TEXT);
    expect(openText(container, 'f')).toBe(WANT.light);
  });
  it('an open folder with no colour of its own: Auto is the theme text', async () => {
    const { container } = await renderTab([folder('f', [kid('a')])]);
    expect(openText(container, 'f')).toBe(THEME_TEXT);
  });
  it('in edit mode too: Auto on a folder with no colour is the theme text', async () => {
    const { container } = await renderEditing([folder('f', [sub('s', [kid('deep')], { display: 'collapsed' })], { color: '#8b5cf6' })]);
    expect(faceText(container, 's')).toBe(THEME_TEXT);
  });
  it('in edit mode, Light still reaches an open folder with no colour', async () => {
    const { container } = await renderEditing([folder('f', [kid('a')], { textColor: 'light' })]);
    expect(openText(container, 'f')).toBe(WANT.light);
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
    const { container } = await renderTab([folder('f', kids(2), { display: 'collapsed', name: 'Media', description: 'Films and music' })]);
    const slot = el(container, 'f');
    const t = slot.querySelector('.folder-collapsed-tile') as HTMLElement;
    expect(slot.hasAttribute('title')).toBe(false);
    expect(t.hasAttribute('title')).toBe(false);
    expect(document.getElementById(t.getAttribute('aria-describedby')!)?.textContent).toBe('Films and music');
    await keyboardFocus(t);
    expect(card()?.querySelector('.hc-name')?.textContent).toBe('Media');
    expect(card()?.querySelector('.hc-desc')?.textContent).toBe('Films and music');
    expect(card()?.getAttribute('aria-hidden')).toBe('true');
  });

  it('hovered: shows after the delay; a minimised folder with no description has its name only', async () => {
    vi.useFakeTimers();
    try {
      const { container } = await renderTab([folder('f', kids(2), { display: 'collapsed', name: 'Media' })]);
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
    const { container } = await renderEditing([folder('f', kids(2), { display: 'collapsed', name: 'Media', description: 'Films' })]);
    const slot = el(container, 'f');
    const t = slot.querySelector('.folder-collapsed-tile') as HTMLElement;
    expect(slot.hasAttribute('title')).toBe(false);
    const described = t.getAttribute('aria-describedby')!.split(' ').map((id) => document.getElementById(id)?.textContent);
    expect(described).toEqual(['Films', COLLAPSED_HINT]);
    await keyboardFocus(t);
    expect(card()?.querySelector('.hc-desc')?.textContent).toBe('Films');
    expect(Array.from(card()!.querySelectorAll('.hc-line')).map((l) => l.textContent)).toEqual([COLLAPSED_HINT]);
  });

  it("an open folder's title shows it; drilled in, the go-up title says Back to (in the popup, not a native title)", async () => {
    const { container } = await renderTab([folder('f', [sub('s', kids(2), { description: 'Inner' })], { name: 'Outer', description: 'The box' })]);
    const h3 = el(container, 'f').querySelector('.folder-header h3') as HTMLElement;
    h3.dispatchEvent(new Event('pointerenter'));
    await new Promise((r) => setTimeout(r, HOVER_DELAY_MS + 20));
    await tick();
    expect(card()?.querySelector('.hc-name')?.textContent).toBe('Outer');
    expect(card()?.querySelector('.hc-desc')?.textContent).toBe('The box');
    h3.dispatchEvent(new Event('pointerleave'));
    setFolderDrill('d1', 'f', ['s']);
    await tick();
    const up = el(container, 'f').querySelector('.folder-header h3 .title-button') as HTMLElement;
    expect(up.hasAttribute('title')).toBe(false);
    await keyboardFocus(up);
    expect(Array.from(card()!.querySelectorAll('.hc-line')).map((l) => l.textContent)).toEqual(['Back to Outer']);
    const inner = container.querySelector('[data-nested-folder="s"] .nested-name') as HTMLElement;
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

  it('an inset (nested) box is a group named for its folder and described by its description', async () => {
    const { container } = await renderTab([folder('f', [sub('s', kids(2), { name: 'Inner', description: 'Inside' })], { name: 'Outer' })]);
    setFolderDrill('d1', 'f', ['s']);
    await tick();
    const box = container.querySelector('[data-nested-folder="s"]') as HTMLElement;
    expect(box.getAttribute('role')).toBe('group');
    expect(box.getAttribute('aria-label')).toBe('Inner folder');
    expect(describedText(box)).toEqual(['Inside']);
  });

  it('an untitled inset box is announced "Untitled folder" (not "Untitled folder folder")', async () => {
    const { container } = await renderTab([folder('f', [sub('s', kids(2), { name: '' })], { name: 'Outer' })]);
    setFolderDrill('d1', 'f', ['s']);
    await tick();
    const box = container.querySelector('[data-nested-folder="s"]') as HTMLElement;
    expect(box.getAttribute('aria-label')).toBe('Untitled folder');
  });

  it('a Rounded untitled folder drilled in: "Back to Untitled folder", as its first line says', async () => {
    const { container } = await renderTab([folder('f', [sub('s', kids(2))], { name: '' })]);
    setFolderDrill('d1', 'f', ['s']);
    await tick();
    const h3 = el(container, 'f').querySelector('.folder-header h3');
    expect(h3).not.toBeNull();
    const up = h3!.querySelector('.title-button') as HTMLElement;
    await keyboardFocus(up);
    expect(card()?.querySelector('.hc-name')?.textContent).toBe('Untitled folder');
    expect(Array.from(card()!.querySelectorAll('.hc-line')).map((l) => l.textContent)).toEqual(['Back to Untitled folder']);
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
    const { container } = await renderTab([folder('f', [kid('L', { size: 'large' }), kid('s', { size: 'small' })], { contentSize: 'small' })]);
    const flow = page(container).querySelector('[data-container-id="f"]') as HTMLElement;
    expect(flow.style.gridTemplateColumns).toBe('repeat(11, 60px)'); // 3.1's tracks: 702 px / 60 px
    expect(flow.style.gridAutoRows).toBe('60px');
    expect(cellsOf(container, 'L')).toEqual([2, 2]);
    expect(cellsOf(container, 's')).toEqual([2, 2]);
    expect(el(page(container), 's').style.gridColumn).toBe('2 / span 1');
  });
  it('own: a Large tile inside draws 8 cells square; a Small one beside it 2', async () => {
    const { container } = await renderTab([folder('f', [kid('L', { size: 'large' }), kid('s', { size: 'small' })], { itemSizing: 'own' })]);
    expect(cellsOf(container, 'L')).toEqual([8, 8]);
    expect(cellsOf(container, 's')).toEqual([2, 2]);
    expect(shownIds(container)).toEqual(['L', 's']);
  });
  it('own: a folder inside draws its closed square at its own size', async () => {
    const { container } = await renderTab([folder('f', [kid('a'), sub('g', kids(2, 'g'), { size: 'mediumplus' })], { itemSizing: 'own' })]);
    expect(cellsOf(container, 'g')).toEqual([6, 6]);
  });
  it('own: a box too short for its items pages by whole items (page 2 starts with the first item that did not fit)', async () => {
    // 702 x 302 px of 30 px cells; with the page bar 23 x 9 cells: two Large side by side, the third
    // (and the Medium after it, though it would fit beside them) on page 2.
    const items = [kid('L1', { size: 'large' }), kid('L2', { size: 'large' }), kid('L3', { size: 'large' }), kid('m')];
    const { container } = await renderTab([folder('f', items, { itemSizing: 'own' })]);
    expect(shownIds(container)).toEqual(['L1', 'L2']);
    expect(container.querySelector('nav.page-bar')).not.toBeNull();
    await fireEvent.click(container.querySelector('[data-page-bar="next"]')!);
    expect(shownIds(container)).toEqual(['L3', 'm']);
    expect(el(page(container), 'L3').style.gridColumn).toMatch(/^1 \//); // flowed from the top of its page
    expect(page(container).getAttribute('data-folder-page-start')).toBe('2');
  });
  it('one: pages are 3.1\'s (10 Medium a page in this box)', async () => {
    const { container } = await renderTab([folder('f', kids(23), { itemSizing: 'one' })]);
    expect(shownIds(container)).toEqual(kids(10).map((k) => k.id));
    await fireEvent.click(within(container.querySelector('nav.page-bar') as HTMLElement).getByRole('button', { name: 'Page 3' }));
    expect(shownIds(container)).toEqual(['k21', 'k22', 'k23']);
  });
});

describe('the closed preview: 2 × 2 or 3 × 3', () => {
  const min = (extra: any = {}, children: any[] = kids(12)) => folder('f', children, { display: 'collapsed', ...extra });
  const tileOf = (c: ParentNode) => el(c, 'f').querySelector('.folder-collapsed-tile') as HTMLElement;
  it('3 × 3 preview shows 9 items, in a three-column grid', async () => {
    const { container } = await renderTab([min({ minimisedIcon: 'contents9' })]);
    expect(tileOf(container).querySelectorAll('.preview-cell')).toHaveLength(9);
    expect(tileOf(container).querySelector('.preview-grid')!.classList.contains('nine')).toBe(true);
  });
  it('2 × 2 (contents, or absent) still shows 4', async () => {
    for (const extra of [{}, { minimisedIcon: 'contents' }]) {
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
    const { container } = await renderTab([folder('f', [kid('a'), kid('L', { size: 'large' })], { itemSizing: 'own', placement: { x: 0, y: 0, w: 5, h: 6 } })]);
    expect(bigNote(container, 'f')).toBeNull();
    expect(container.querySelector('[data-folder-too-small]')).toBeNull();
    expect(cellsOf(container, 'a')).toMatchObject({ w: 4, h: 4 });
    expect(el(container, 'f').querySelector('.folder-body')!.classList.contains('spills')).toBe(false);
  });
  it('an existing box too short for a Large tile (edit mode, the saved box): drawn smaller inside it, and the note says so', async () => {
    // 24 x 8 cells: 6 content rows. The Large tile is drawn 6 x 6, inside; the note names it and offers the fix.
    const { container } = await renderEditing([folder('f', [kid('L', { name: 'Plex', size: 'large' })], { itemSizing: 'own', placement: { x: 0, y: 0, w: 12, h: 4 } })]);
    const c = cellsOf(container, 'L');
    expect(c).toEqual({ x: 0, y: 0, w: 6, h: 6 });
    expect(c.y + c.h).toBeLessThanOrEqual(6);
    const note = bigNote(container, 'f')!;
    expect(note.textContent).toMatch(/Too small to show “Plex” at its size, so it is shown smaller\./);
    expect(within(note).getByRole('button', { name: 'Make it big enough' })).toBeInTheDocument();
    expect(note.getAttribute('role')).toBe('status');
    // One note, not two: the general "smaller than it can be drawn" note gives way to it.
    expect(el(container, 'f').querySelector('[data-folder-below-min]')).toBeNull();
  });
  it('a Large tile in a 6-cell-wide own box (view mode): drawn the box\'s width, and the note is visible', async () => {
    const { container } = await renderTab([folder('f', [kid('L', { size: 'large' })], { itemSizing: 'own', placement: { x: 0, y: 0, w: 3, h: 10 } })]);
    const c = cellsOf(container, 'L');
    expect(c.w).toBeLessThanOrEqual(5); // 162 px of content: 5 cells
    expect(bigNote(container, 'f')!.textContent).toMatch(/Too small to show “L” at its size, so it is shown smaller — resize it in edit mode\./);
  });
});
