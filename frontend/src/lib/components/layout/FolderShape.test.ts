// ONE FolderShape draws every folder state — minimised, open and nested — in each of the
// seven looks. Tab shapes put the name on the tab and the minimise
// control and edit handle at the top-right of the body; Rounded keeps the plain title bar. An unknown
// shape draws as Rounded with a visible note in edit mode. The shape is decoration (aria-hidden).
import { allowOddConfigThisTest } from '../../../test/configShapeCheck';
import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { READ_FORMAT } from '#lib/generated/wire.ts';
import { render, screen, within } from '@testing-library/svelte';
import { tick } from 'svelte';
import { addIcon } from '@iconify/svelte';
import { get } from 'svelte/store';
import TabCanvas from './TabCanvas.svelte';
import FolderShape from './FolderShape.svelte';
import { config } from '#lib/stores/config.ts';
import { editMode } from '#lib/stores/editMode.ts';
import { resetFolderViewsForTests } from '#lib/stores/folderView.ts';
import { openInPlace, resetOpenInPlaceForTests } from '#lib/stores/openInPlace.ts';
import type { TreeDashboard, TreeTab } from '#lib/types/layout.ts';
import { begin, session, resetEditSessionForTests } from '#lib/stores/editSession.ts';
import { clearSelection } from '#lib/stores/nodeSelection.ts';
import { FOLDER_SHAPES, TAB_POSITIONS } from '#lib/layout/geometry.ts';
import { deriveFolderColours } from '#lib/layout/folderColours.ts';

let width = 1440;
let shapeH: number | undefined; // the measured height of every folder shape (the canvas's one observer)
class FakeRO {
  cb: ResizeObserverCallback;
  constructor(cb: ResizeObserverCallback) { this.cb = cb; }
  observe(el: Element) {
    this.cb([{ target: el, contentRect: { width, height: shapeH } } as unknown as ResizeObserverEntry], this as unknown as ResizeObserver);
  }
  unobserve() {}
  disconnect() {}
}
const kid = (id: string): any => ({ kind: 'link', id, name: id, link: { url: 'http://x.test', statusCheck: false }, icon: 'mdi:home', size: 'medium' });
const kids = (n: number, p = 'k') => Array.from({ length: n }, (_, i) => kid(`${p}${i + 1}`));
const sub = (id: string, children: any[], extra: any = {}): any => ({
  kind: 'folder', id, name: id, size: 'medium', ...extra, folder: { open: true, contentSize: 'medium', items: children, showTitle: true, stopsStatusChecks: false, ...extra.folder }
});
const folder = (id: string, children: any[], extra: any = {}): any => ({
  kind: 'folder', id, name: id, size: 'medium',
  placement: { x: 0, y: 0, w: 12, h: 8 }, ...extra, folder: { open: true, contentSize: 'medium', items: children, showTitle: true, stopsStatusChecks: false, ...extra.folder }
});
function mk(children: any[]): { dash: TreeDashboard; tab: TreeTab } {
  const tab: TreeTab = { id: 't1', name: 'Main', stopsStatusChecks: false, items: children };
  // The pictures of yours the tests point at, as the server sends them with the dashboard (phase 3.2b step 12).
  return { dash: { id: 'd1', name: 'Home', path: '/home', position: 0, revision: 1, adminOnly: false, display: { animatedFolderBackgrounds: true, animations: 'on', stickyBars: true }, backgrounds: [], icons: [{ ref: 'yours:f', address: '/pictures/f.png' }, { ref: 'yours:gone', address: '/pictures/gone.png' }, { ref: 'yours:s', address: '/pictures/s.png' }], tabs: [tab] }, tab };
}
async function renderTab(children: any[]) {
  const { dash, tab } = mk(children);
  config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash] } as any);
  const r = render(TabCanvas, { dashboard: dash, tab });
  await tick();
  return r;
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
const shapeOfEl = (e: Element) => e.querySelector('[data-folder-shape]') as HTMLElement;

beforeEach(() => {
  width = 1440;
  shapeH = undefined;
  localStorage.clear();
  resetFolderViewsForTests();
  resetOpenInPlaceForTests();
  editMode.set(false);
  resetEditSessionForTests();
  clearSelection();
  vi.stubGlobal('ResizeObserver', FakeRO);
});
afterEach(() => { vi.unstubAllGlobals(); config.set(null); editMode.set(false); });

const TAB_SHAPES = FOLDER_SHAPES.filter((s) => s !== 'rounded');

describe('every shape at every state draws through FolderShape', () => {
  for (const shape of FOLDER_SHAPES) {
    it(`${shape}: minimised, open and open in place, in view and edit mode`, async () => {
      for (const editing of [false, true]) {
        const tree = [
          folder('m', kids(3), { folder: { shape, open: false } }),
          folder('o', [sub('s', kids(2), { folder: { shape } })], { folder: { shape }, placement: { x: 12, y: 0, w: 12, h: 10 } })
        ];
        const r = editing ? await renderEditing(tree) : await renderTab(tree);
        const min = shapeOfEl(el(r.container, 'm'));
        expect(min.getAttribute('data-folder-shape')).toBe(shape);
        expect(min.getAttribute('data-shape-state')).toBe('minimised');
        const open = el(r.container, 'o');
        expect(open.querySelector(':scope > [data-folder-shape]')!.getAttribute('data-shape-state')).toBe('open');
        openInPlace('d1', 'o', 's');
        await tick();
        // Open in place, every look draws its own shape (a tab shape keeps its tab: Jonathan 2026-11-09).
        const inPlace = open.querySelector('[data-open-in-place="s"]') as HTMLElement;
        const ns = inPlace.querySelector(':scope > [data-folder-shape]')!;
        expect(ns.getAttribute('data-shape-state')).toBe('nested');
        expect(ns.getAttribute('data-folder-shape')).toBe(shape);
        expect(!!inPlace.querySelector(':scope > .inplace-header > [data-folder-tab="s"]')).toBe(shape !== 'rounded');
        r.unmount();
        resetFolderViewsForTests();
        resetOpenInPlaceForTests();
        resetEditSessionForTests();
        editMode.set(false);
      }
    });
  }
  it('the shape is decoration: aria-hidden, and never in the accessibility tree', async () => {
    const { container } = await renderTab([folder('o', kids(2), { folder: { shape: 'folder-paper' }, color: '#2563eb' })]);
    const s = shapeOfEl(el(container, 'o'));
    expect(s.getAttribute('aria-hidden')).toBe('true');
    expect(s.querySelector('svg')).toBeTruthy();
    expect(s.querySelectorAll('linearGradient').length).toBeLessThanOrEqual(1);
    expect(s.querySelector('filter, animate, animateTransform')).toBeNull();
  });
});

describe('tab shapes: the name on the tab, the controls at the top-right of the body', () => {
  for (const shape of TAB_SHAPES) {
    it(`${shape}: name on the tab; minimise and edit handle in the body's controls row`, async () => {
      const { container } = await renderEditing([folder('o', kids(2), { folder: { shape }, name: 'Media' })]);
      const box = el(container, 'o');
      const tab = box.querySelector('[data-folder-tab]') as HTMLElement;
      expect(tab.textContent).toContain('Media');
      const header = box.querySelector(':scope > .folder-header') as HTMLElement;
      const ctl = header.querySelector('.folder-controls')!;
      expect(tab.contains(ctl)).toBe(false);
      expect(header.querySelector('.handle-slot')).toBeTruthy();
      expect(tab.querySelector('.handle-slot, .folder-controls')).toBeNull();
      expect(header.querySelector('h3')).toBeNull(); // the name is not repeated in the body
    });
  }
  it('Rounded keeps the plain title bar: name, handle and minimise in one bar; no tab', async () => {
    const { container } = await renderEditing([folder('o', kids(2), { folder: { shape: 'rounded' }, name: 'Media' })]);
    const box = el(container, 'o');
    expect(box.querySelector('[data-folder-tab]')).toBeNull();
    const header = box.querySelector(':scope > .folder-header') as HTMLElement;
    expect(within(header).getByText('Media')).toBeTruthy();
    expect(header.querySelector('.folder-controls')).toBeTruthy();
  });
  it('an untitled tab-shape folder has an empty tab', async () => {
    const { container } = await renderTab([folder('o', kids(2), { folder: { shape: 'folder-flat', showTitle: false } })]);
    const tab = el(container, 'o').querySelector('[data-folder-tab]') as HTMLElement;
    expect(tab.textContent!.trim()).toBe('');
  });
  for (const pos of TAB_POSITIONS) {
    it(`tab position ${pos} is drawn (data-tab-position) and moves the label`, async () => {
      const { container } = await renderTab([folder('o', kids(2), { folder: { shape: 'folder-flat', tabPosition: pos } })]);
      const box = el(container, 'o');
      expect(shapeOfEl(box).getAttribute('data-tab-position')).toBe(pos);
      expect((box.querySelector('[data-folder-tab]') as HTMLElement).getAttribute('data-tab-position')).toBe(pos);
    });
  }
  it('a tab shape opened in place keeps its tab: its name on the tab, in its bar\'s row (Jonathan 2026-11-09)', async () => {
    const { container } = await renderTab([folder('o', [sub('s', kids(2), { folder: { shape: 'folder-cartoon' }, name: 'Inner' })], { folder: { shape: 'folder-flat' }, placement: { x: 0, y: 0, w: 12, h: 10 } })]);
    openInPlace('d1', 'o', 's');
    await tick();
    const inPlace = el(container, 'o').querySelector('[data-open-in-place="s"]') as HTMLElement;
    const tab = inPlace.querySelector(':scope > .inplace-header > [data-folder-tab="s"]') as HTMLElement;
    expect(tab.textContent).toContain('Inner');
    // The drawn tab is exactly where the name's tab is.
    const shape = inPlace.querySelector(':scope > [data-folder-shape]') as HTMLElement;
    expect(shape.getAttribute('data-folder-shape')).toBe('folder-cartoon');
    expect(tab.querySelector('.handle-slot, .folder-controls')).toBeNull();
    // The box it is in keeps its own tab.
    expect(el(container, 'o').querySelector(':scope > .folder-header [data-folder-tab]')).not.toBeNull();
  });
});

describe('minimised', () => {
  it('a tab shape shows its name at every size, Small too, inside the body below the tab', async () => {
    for (const [h, size] of [[120, 'medium'], [50, 'small']] as const) {
      shapeH = h;
      const r = await renderTab([folder('m', kids(3), { folder: { shape: 'folder-flat', open: false }, size })]);
      const t = el(r.container, 'm');
      expect(t.querySelector('.collapsed-name')!.textContent).toBe('m');
      expect(t.querySelectorAll('.preview-cell')).toHaveLength(3);
      // The content starts below the tab: the front panel's top (shapeParts), never over the tab.
      const top = parseFloat((t.querySelector('.tc-box') as HTMLElement).style.getPropertyValue('--tc-top'));
      expect(top).toBeGreaterThan(0);
      expect(screen.getByRole('button', { name: /^m, folder with 3 tiles/ })).toBeTruthy();
      r.unmount();
    }
  });
  it('a tab shape tall enough carries its name IN its tab (aria-hidden: the tile already says it); a short one keeps it in the body', async () => {
    shapeH = 120;
    const r = await renderTab([folder('m', kids(3), { folder: { shape: 'folder-paper', open: false }, icon: 'yours:f' })]);
    const tab = el(r.container, 'm').querySelector('[data-folder-mini-tab]') as HTMLElement;
    expect(tab).toBeTruthy();
    expect(tab.getAttribute('aria-hidden')).toBe('true');
    expect(tab.textContent!.trim()).toBe('m');
    expect(tab.querySelector('.tab-icon')).toBeTruthy(); // the small icon, as the open tab shows it
    expect(el(r.container, 'm').querySelector('.tc-name')).toBeNull(); // the body holds only the preview
    expect(el(r.container, 'm').querySelector('.tc.preview-only')).toBeTruthy();
    expect(screen.getByRole('button', { name: /^m, folder with 3 tiles/ })).toBeTruthy();
    r.unmount();
    shapeH = 60;
    const s = await renderTab([folder('m', kids(3), { folder: { shape: 'folder-paper', open: false }, size: 'small' })]);
    expect(el(s.container, 'm').querySelector('[data-folder-mini-tab]')).toBeNull();
    expect(el(s.container, 'm').querySelector('.tc-name')!.textContent!.trim()).toBe('m');
    s.unmount();
    shapeH = 120;
    const u = await renderTab([folder('m', kids(3), { folder: { shape: 'folder-paper', open: false, showTitle: false } })]);
    expect(el(u.container, 'm').querySelector('[data-folder-mini-tab]')).toBeNull();
  });
  it('an outlined one on a folder\'s picture: the icon in its tab has the theme\'s panel, as its name has; not with Light or Dark chosen', async () => {
    addIcon('mdi:home', { body: '<path d="M0 0h1v1z"/>', width: 24, height: 24 });
    shapeH = 120;
    const inner = (['auto', 'dark'] as const).flatMap((textColor) => ['app:github', 'mdi:home'].map((icon) => sub(`${textColor}${icon.slice(0, 3)}`, kids(1, `${textColor}${icon.slice(0, 3)}`), { icon, textColor, folder: { shape: 'folder-outline', open: false } })));
    const { container } = await renderTab([folder('f', inner, { placement: { x: 0, y: 0, w: 24, h: 24 }, folder: { shape: 'rounded', background: { kind: 'picture', picture: 'preset:dark-gradient.jpg' } } })]);
    const has = (id: string) => ['.tab-icon', '.tab-name span'].map((sel) => el(container, id).querySelector(`[data-folder-mini-tab] ${sel}`)?.classList.contains('on-picture') ?? null);
    expect([has('autoapp'), has('automdi')]).toEqual([[true, true], [true, true]]);
    expect([has('darkapp'), has('darkmdi')]).toEqual([[false, null], [false, null]]);
  });
  it('a Rounded tile at every size: its name above the 2 x 2 preview (one rule with the tiles; no Small-only layout)', async () => {
    for (const [h, size] of [[48, 'small'], [120, 'medium'], [250, 'large']] as const) {
      shapeH = h;
      const r = await renderTab([folder('m', kids(4), { folder: { open: false }, size })]);
      const t = el(r.container, 'm');
      expect(t.querySelector('.tc')!.classList.contains(size)).toBe(true);
      expect(t.querySelector('.collapsed-name')!.textContent).toBe('m');
      expect(t.querySelectorAll('.preview-cell')).toHaveLength(4);
      expect(parseFloat((t.querySelector('.tc-box') as HTMLElement).style.getPropertyValue('--tc-top'))).toBe(0);
      r.unmount();
    }
  });
  it('a Small tile keeps both notes readable: shorter words', async () => {
    shapeH = 48;
    const r = await renderTab([folder('m', [], { folder: { open: false }, size: 'small' })]);
    expect(el(r.container, 'm').querySelector('.empty-note')!.textContent).toBe('Empty');
    r.unmount();
    allowOddConfigThisTest('a folder child of a kind HOPS has never had: the page says so instead of drawing nothing');
    const broken = await renderTab([folder('m', [{ kind: 'mystery', id: 'x' }], { folder: { open: false }, size: 'small' })]);
    const t = el(broken.container, 'm');
    expect(t.querySelector('.empty-note.unreadable')!.textContent).toBe("Can't display");
    expect(t.querySelector('.collapsed-name')!.textContent).toBe('m');
  });
  it('the shapes are measured by the canvas\'s one ResizeObserver (Tenet 4)', async () => {
    let made = 0;
    class CountingRO extends FakeRO { constructor(cb: ResizeObserverCallback) { super(cb); made++; } }
    vi.stubGlobal('ResizeObserver', CountingRO);
    await renderTab([folder('m', kids(3), { folder: { shape: 'folder-flat', open: false } }), folder('o', kids(2), { folder: { shape: 'folder-paper' }, placement: { x: 12, y: 0, w: 12, h: 8 } })]);
    expect(made).toBe(1);
  });
});

describe('a nested box always shows where it ends', () => {
  it('a themed look with no line of its own gets the edge a Rounded inset box has', () => {
    for (const shape of ['simple-tab', 'folder-flat', 'folder-paper', 'folder-open'] as const) {
      const { container, unmount } = render(FolderShape, { look: { shape }, variant: 'nested', dashboardId: 'd1', widthPx: 300, heightPx: 200 });
      expect(container.querySelector('.nested-edge'), shape).toBeTruthy();
      unmount();
    }
  });
  it('not on a coloured look, a look with its own line, or outside a nested box', () => {
    const none = [
      { look: { shape: 'folder-paper', color: '#336699' }, variant: 'nested' },
      { look: { shape: 'folder-outline' }, variant: 'nested' },
      { look: { shape: 'folder-cartoon' }, variant: 'nested' },
      { look: { shape: 'folder-paper' }, variant: 'open' }
    ] as const;
    for (const p of none) {
      const { container, unmount } = render(FolderShape, { ...p, dashboardId: 'd1', widthPx: 300, heightPx: 200 });
      expect(container.querySelector('.nested-edge'), JSON.stringify(p)).toBeNull();
      unmount();
    }
  });
});

describe('a folder with no look of its own', () => {
  it('is drawn Rounded, open and closed', async () => {
    const { container } = await renderEditing([folder('o', kids(2)), folder('m', kids(1), { folder: { open: false }, placement: { x: 12, y: 0, w: 6, h: 8 } })]);
    for (const id of ['o', 'm']) expect(shapeOfEl(el(container, id)).getAttribute('data-folder-shape'), id).toBe('rounded');
  });
});

describe('FolderShape alone (the picker previews use it too)', () => {
  it('Rounded with no background draws the plain surface; a tab shape draws paths in the folder colour', () => {
    const r = render(FolderShape, { look: { shape: 'rounded', color: '#2563eb' }, variant: 'open', dashboardId: 'd1' });
    expect(r.container.querySelector('[data-folder-shape="rounded"] svg')).toBeNull();
    r.unmount();
    const t = render(FolderShape, { look: { shape: 'folder-flat', color: '#2563eb' }, variant: 'minimised', dashboardId: 'd1' });
    const paths = t.container.querySelectorAll('[data-folder-shape="folder-flat"] path');
    expect(paths.length).toBeGreaterThanOrEqual(2);
  });
  it('opacity applies to the whole shape', () => {
    const r = render(FolderShape, { look: { shape: 'folder-flat', color: '#2563eb', opacity: 0.4 }, variant: 'open', dashboardId: 'd1' });
    expect((r.container.querySelector('[data-shape-paint]') as HTMLElement).style.opacity).toBe('0.4');
    // The focus ring is outside the faded layer (WCAG 2.4.7): nothing between it and the shape is faded.
    const ring = r.container.querySelector('[data-focus-ring]') as SVGElement;
    expect(ring.closest('[data-shape-paint]')).toBeNull();
    expect((r.container.querySelector('[data-folder-shape]') as HTMLElement).style.opacity).toBe('');
  });
  it('an outlined folder ignores a stored opacity: the see-through line is drawn solid', () => {
    const r = render(FolderShape, { look: { shape: 'folder-outline', color: '#2563eb', opacity: 0.2 }, variant: 'open', dashboardId: 'd1' });
    expect((r.container.querySelector('[data-shape-paint]') as HTMLElement).style.opacity).toBe('1');
  });
  it('a background picture fills the front panel, clipped to it', () => {
    const r = render(FolderShape, {
      look: { shape: 'folder-open', background: { kind: 'picture', picture: 'preset:network-grid.jpg' } as any, color: '#2563eb' },
      variant: 'open', dashboardId: 'd1'
    });
    const front = r.container.querySelector('[data-shape-front]') as HTMLElement;
    expect(front).toBeTruthy();
    expect(front.querySelector('.folder-surface')).toBeTruthy();
  });
});

// Fix round 2 (N1): a #rrggbbaa folder keeps its transparency, like a tile and a tab in the same colour;
// its text is still chosen on the rgb part.
describe('a folder colour with an alpha part', () => {
  it('a painted look fades by the alpha (times its opacity); the text is chosen on the rgb', () => {
    const r = render(FolderShape, { look: { shape: 'folder-flat', color: '#3b82f680' }, variant: 'open', dashboardId: 'd1' });
    const o = Number((r.container.querySelector('[data-shape-paint]') as HTMLElement).style.opacity);
    expect(o).toBeCloseTo(0.95 * (0x80 / 255), 3);
    r.unmount();
    const s = render(FolderShape, { look: { shape: 'folder-flat', color: '#3b82f680', opacity: 0.5 }, variant: 'open', dashboardId: 'd1' });
    expect(Number((s.container.querySelector('[data-shape-paint]') as HTMLElement).style.opacity)).toBeCloseTo(0.5 * (0x80 / 255), 3);
    expect(deriveFolderColours('#3b82f680').text).toBe('#ffffff');
    expect(deriveFolderColours('#3b82f680').alpha).toBeCloseTo(0x80 / 255, 5);
    expect(deriveFolderColours('#3b82f6').alpha).toBe(1);
  });
  // Batch B 2 (option A): the shape is drawn in the rule's colour, never the stored one changed.
  it("Rounded fills with Auto's drawn colour (alpha kept); a choice that isn't Auto's pick fills as stored", () => {
    const surf = (c: HTMLElement) => (c.querySelector('.folder-surface-color') as HTMLElement).style.backgroundColor;
    const a = render(FolderShape, { look: { shape: 'rounded', color: '#3b82f6' }, variant: 'open', dashboardId: 'd1' });
    expect(surf(a.container)).toBe('rgb(52, 114, 216)');
    a.unmount();
    const h = render(FolderShape, { look: { shape: 'rounded', color: '#3b82f680' }, variant: 'open', dashboardId: 'd1' });
    expect(surf(h.container)).toBe('rgba(52, 114, 216, 0.5)');
    h.unmount();
    const d = render(FolderShape, { look: { shape: 'rounded', color: '#3b82f6', textColor: 'dark' }, variant: 'open', dashboardId: 'd1' });
    expect(surf(d.container)).toBe('rgb(59, 130, 246)');
  });
  it('a painted look is drawn from the drawn colour; the see-through Outlined line from the stored one', () => {
    const p = render(FolderShape, { look: { shape: 'simple-tab', color: '#3b82f6' }, variant: 'open', dashboardId: 'd1' });
    expect(p.container.querySelector('path.panel.body')?.getAttribute('fill')).toBe('#3472d8');
    p.unmount();
    const o = render(FolderShape, { look: { shape: 'folder-outline', color: '#3b82f6' }, variant: 'open', dashboardId: 'd1' });
    const strokes = [...o.container.querySelectorAll('path.panel')].map((x) => x.getAttribute('stroke'));
    expect(strokes.length).toBeGreaterThan(0);
    for (const s of strokes) expect(s).toBe('#3b82f6');
  });
  it('an opaque colour is unchanged (0.95 default)', () => {
    const r = render(FolderShape, { look: { shape: 'folder-flat', color: '#3b82f6' }, variant: 'open', dashboardId: 'd1' });
    expect((r.container.querySelector('[data-shape-paint]') as HTMLElement).style.opacity).toBe('0.95');
  });
});
