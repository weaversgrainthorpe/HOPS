import { describe, it, expect, beforeEach, vi } from 'vitest';
import { get } from 'svelte/store';
import {
  folderViewFor, setFolderView, clearFolderView, effectiveDisplay, applyFolderViews, resetFolderViewsForTests,
  folderNavFor, setFolderPage, revealInFolders, revealItemPage, pageReveal, takePageReveal, clearPageReveal, forgetFolderMemory
} from './folderView';
import { openInPlace, openInPlaceFor, resetOpenInPlaceForTests } from './openInPlace';
import type { LayoutDashboard } from '$lib/types/layout';

const KEY = 'hops.folderView.d1';
const f = (id: string, extra: any = {}): any => ({
  kind: 'folder', id, name: id, display: 'expanded', placement: { x: 0, y: 0, w: 4, h: 4 }, size: 'medium', contentSize: 'medium', content: { children: [] }, ...extra
});

beforeEach(() => {
  vi.restoreAllMocks();
  localStorage.clear();
  resetFolderViewsForTests();
  resetOpenInPlaceForTests();
});

describe('folderView store', () => {
  it.each(['collapsed', 'expanded'] as const)('persists %s under the exact key', (s) => {
    setFolderView('d1', 'f1', s);
    expect(JSON.parse(localStorage.getItem(KEY)!)).toEqual({ f1: s });
    expect(get(folderViewFor('d1'))).toEqual({ f1: s });
  });
  it('two states only: a stored "maximised" (older build) reads as expanded (open)', () => {
    localStorage.setItem(KEY, JSON.stringify({ a: 'maximised', b: 'maximised', c: 'collapsed' }));
    expect(get(folderViewFor('d1'))).toEqual({ a: 'expanded', b: 'expanded', c: 'collapsed' });
  });
  it('Restore removes the entry', () => {
    setFolderView('d1', 'a', 'collapsed');
    clearFolderView('d1', 'a');
    expect(get(folderViewFor('d1'))).toEqual({});
    expect(JSON.parse(localStorage.getItem(KEY)!)).toEqual({});
  });
  it('setItem throwing: works in memory, no error', () => {
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('quota'); });
    expect(() => setFolderView('d1', 'a', 'collapsed')).not.toThrow();
    expect(get(folderViewFor('d1'))).toEqual({ a: 'collapsed' });
  });
  it('getItem throwing: empty, no error', () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => { throw new Error('denied'); });
    expect(get(folderViewFor('d1'))).toEqual({});
  });
  it('corrupt JSON reads as empty', () => {
    localStorage.setItem(KEY, '{nope');
    expect(get(folderViewFor('d1'))).toEqual({});
  });
  it('non-object JSON and invalid values are dropped', () => {
    localStorage.setItem(KEY, '[1]');
    expect(get(folderViewFor('d1'))).toEqual({});
    resetFolderViewsForTests();
    localStorage.setItem(KEY, JSON.stringify({ a: 'collapsed', b: 'weird', c: 3 }));
    expect(get(folderViewFor('d1'))).toEqual({ a: 'collapsed' });
  });
  it('dashboards are independent', () => {
    setFolderView('d1', 'a', 'collapsed');
    expect(get(folderViewFor('d2'))).toEqual({});
  });
});

describe('effectiveDisplay', () => {
  it('follows the saved display without an entry', () => {
    expect(effectiveDisplay(f('a'), undefined)).toBe('expanded');
    expect(effectiveDisplay(f('a', { display: 'collapsed' }), undefined)).toBe('collapsed');
  });
  it('a remembered view beats the saved default, including after the default changes', () => {
    expect(effectiveDisplay(f('a', { display: 'expanded' }), 'collapsed')).toBe('collapsed');
    expect(effectiveDisplay(f('a', { display: 'collapsed' }), 'collapsed')).toBe('collapsed');
    expect(effectiveDisplay(f('a', { display: 'collapsed' }), 'expanded')).toBe('expanded');
  });
});

describe('applyFolderViews', () => {
  const dash = (children: any[]): LayoutDashboard => ({
    id: 'd1', name: 'D', path: '/d', revision: 1,
    tabs: [{ id: 't1', name: 'T', root: { columns: 48, children } }]
  });
  it('returns the same tab when nothing is remembered; ignores unknown ids', () => {
    const d = dash([f('a')]);
    expect(applyFolderViews(d, d.tabs[0], {})).toBe(d.tabs[0]);
    expect(applyFolderViews(d, d.tabs[0], { gone: 'collapsed' })).toBe(d.tabs[0]);
  });
  it('a minimised Medium folder becomes one Medium tile (4 x 4) at its x,y; siblings are untouched', () => {
    const d = dash([f('a', { placement: { x: 12, y: 4, w: 16, h: 12 } }), f('b', { placement: { x: 28, y: 0, w: 8, h: 8 } })]);
    const t = applyFolderViews(d, d.tabs[0], { a: 'collapsed' });
    const [a, b] = t.root.children as any[];
    expect(a.display).toBe('collapsed');
    expect(a.placement).toMatchObject({ x: 12, y: 4, w: 4, h: 4 });
    expect(a.content).toBe((d.tabs[0].root.children[0] as any).content); // its contents are untouched
    expect(b).toBe(d.tabs[0].root.children[1]);
  });
  it('a minimised folder is a tile of its own size', () => {
    const d = dash([f('a', { size: 'large', placement: { x: 20, y: 40, w: 16, h: 12 } })]);
    const t = applyFolderViews(d, d.tabs[0], { a: 'collapsed' });
    expect((t.root.children[0] as any).placement).toEqual({ x: 20, y: 40, w: 8, h: 8 });
  });
  it('expanded overrides a saved collapsed default, keeping its placement', () => {
    const d = dash([f('a', { display: 'collapsed' }), f('b', { display: 'collapsed' })]);
    const t = applyFolderViews(d, d.tabs[0], { a: 'expanded', b: 'expanded' });
    expect((t.root.children as any[]).map((c) => c.display)).toEqual(['expanded', 'expanded']);
    expect((t.root.children[0] as any).placement).toEqual({ x: 0, y: 0, w: 4, h: 4 });
  });
  it('a saved-collapsed (Medium) folder is one Medium tile with no remembered view; stored data is untouched', () => {
    const d = dash([f('a', { display: 'collapsed', placement: { x: 4, y: 8, w: 48, h: 12 } })]);
    const orig = JSON.stringify(d);
    const t = applyFolderViews(d, d.tabs[0], {});
    expect((t.root.children[0] as any).placement).toMatchObject({ x: 4, y: 8, w: 4, h: 4 });
    expect(JSON.stringify(d)).toBe(orig);
  });
  it('reaches nested folders', () => {
    const d = dash([f('o', { content: { children: [{ ...f('i'), placement: undefined }] } })]);
    const t = applyFolderViews(d, d.tabs[0], { i: 'collapsed' });
    expect(((t.root.children[0] as any).content.children[0]).display).toBe('collapsed');
  });
});

// Per-browser page memory (a viewer convenience, never saved to the layout). Which folder is open
// inside a folder is openInPlace's (never stored).
const NAV = 'hops.folderNav.d1';

describe('page memory', () => {
  it('remembers each box\'s page under its own key', () => {
    setFolderPage('d1', 'f1', 2);
    expect(get(folderNavFor('d1'))).toEqual({ page: { f1: 2 } });
    expect(JSON.parse(localStorage.getItem(NAV)!)).toEqual({ page: { f1: 2 } });
    expect(get(folderNavFor('d2'))).toEqual({ page: {} });
  });
  it('page 0 forgets the entry', () => {
    setFolderPage('d1', 'f1', 2);
    setFolderPage('d1', 'f1', 0);
    expect(get(folderNavFor('d1'))).toEqual({ page: {} });
  });
  it('a bad page is refused loudly (a caller bug), never stored', () => {
    for (const bad of [-1, 1.5, NaN, Infinity]) expect(() => setFolderPage('d1', 'f1', bad)).toThrow();
    expect(get(folderNavFor('d1'))).toEqual({ page: {} });
  });
  it('corrupt or unreadable storage reads as no memory (a viewing convenience, not data)', () => {
    localStorage.setItem(NAV, '{nope');
    expect(get(folderNavFor('d1'))).toEqual({ page: {} });
    resetFolderViewsForTests();
    localStorage.setItem(NAV, JSON.stringify({ page: { a: 1, b: -2, c: 'x', d: 1.5 } }));
    expect(get(folderNavFor('d1'))).toEqual({ page: { a: 1 } });
    resetFolderViewsForTests();
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => { throw new Error('denied'); });
    expect(get(folderNavFor('d1'))).toEqual({ page: {} });
  });
  it('an older build\'s drill memory is ignored on load and dropped at the next write; nothing opens from it', () => {
    localStorage.setItem(NAV, JSON.stringify({ page: { a: 1 }, drill: { a: ['s'] } }));
    expect(get(folderNavFor('d1'))).toEqual({ page: { a: 1 } });
    expect(get(openInPlaceFor('d1'))).toEqual({});
    setFolderPage('d1', 'b', 2);
    expect(JSON.parse(localStorage.getItem(NAV)!)).toEqual({ page: { a: 1, b: 2 } });
  });
  it('setItem throwing: works in memory, no error', () => {
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('quota'); });
    expect(() => setFolderPage('d1', 'a', 1)).not.toThrow();
    expect(get(folderNavFor('d1')).page).toEqual({ a: 1 });
  });
});

describe('revealInFolders: search opens the chain in place and asks the box for the page holding it', () => {
  it('search reveals an item three folders deep: the box opens, each folder opens in its parent, the box pages to the chain', () => {
    revealInFolders('d1', ['top', 'a', 'b'], 'deep');
    expect(get(folderViewFor('d1'))).toEqual({ top: 'expanded' });
    expect(get(openInPlaceFor('d1'))).toEqual({ top: 'a', a: 'b' });
    // Each folder on the way is asked for the page holding the chain's next step (one that pages its own
    // items flips to it; batch D).
    expect(get(pageReveal)).toEqual([
      { dashboardId: 'd1', folderId: 'top', itemId: 'a' },
      { dashboardId: 'd1', folderId: 'a', itemId: 'b' },
      { dashboardId: 'd1', folderId: 'b', itemId: 'deep' }
    ]);
    expect(takePageReveal('d1', 'zz')).toBeNull();
    expect(takePageReveal('d1', 'top')).toEqual({ dashboardId: 'd1', folderId: 'top', itemId: 'a' });
    expect(takePageReveal('d1', 'b')).toEqual({ dashboardId: 'd1', folderId: 'b', itemId: 'deep' });
    expect(get(pageReveal)).toEqual([{ dashboardId: 'd1', folderId: 'a', itemId: 'b' }]);
    clearPageReveal();
    expect(get(pageReveal)).toEqual([]);
    expect(localStorage.getItem(NAV)).toBeNull(); // nothing about inner folders is stored
  });
  it('an item directly in the box: the box pages to the item itself', () => {
    revealInFolders('d1', ['top'], 'x');
    expect(get(openInPlaceFor('d1'))).toEqual({});
    expect(get(pageReveal)).toEqual([{ dashboardId: 'd1', folderId: 'top', itemId: 'x' }]);
  });
  it('edit mode (view: false) opens the inner chain and asks for the page but never writes the viewer\'s view', () => {
    revealInFolders('d1', ['top', 'a'], 'x', { view: false });
    expect(get(folderViewFor('d1'))).toEqual({});
    expect(get(openInPlaceFor('d1'))).toEqual({ top: 'a' });
    expect(get(pageReveal)).toEqual([
      { dashboardId: 'd1', folderId: 'top', itemId: 'a' },
      { dashboardId: 'd1', folderId: 'a', itemId: 'x' }
    ]);
  });
  it('a tile on the tab itself needs no folder memory', () => {
    revealInFolders('d1', [], 'x');
    expect(get(folderViewFor('d1'))).toEqual({});
    expect(get(pageReveal)).toEqual([]);
  });
  it('revealItemPage (an item added or duplicated): asks each folder shown on the way, opens nothing, replaces older asks', () => {
    openInPlace('d1', 'top', 'a');
    revealItemPage('d1', ['top', 'a'], 'x');
    revealItemPage('d1', ['top', 'a'], 'y');
    expect(get(openInPlaceFor('d1'))).toEqual({ top: 'a' });
    expect(get(pageReveal)).toEqual([
      { dashboardId: 'd1', folderId: 'top', itemId: 'a' },
      { dashboardId: 'd1', folderId: 'a', itemId: 'y' }
    ]);
  });
  it('revealItemPage never queues an ask for a folder that is not shown (it would wait forever)', () => {
    revealItemPage('d1', ['top', 'a', 'b'], 'x'); // nothing open inside top
    expect(get(pageReveal)).toEqual([{ dashboardId: 'd1', folderId: 'top', itemId: 'a' }]);
  });
});

describe('forgetFolderMemory', () => {
  it('clears the open/minimised view and the page of those folders only', () => {
    setFolderView('d1', 'sub', 'expanded');
    setFolderView('d1', 'keep', 'collapsed');
    setFolderPage('d1', 'sub', 2);
    setFolderPage('d1', 'keep', 1);
    forgetFolderMemory('d1', ['sub']);
    expect(get(folderViewFor('d1'))).toEqual({ keep: 'collapsed' });
    expect(get(folderNavFor('d1'))).toEqual({ page: { keep: 1 } });
    expect(JSON.parse(localStorage.getItem(KEY)!)).toEqual({ keep: 'collapsed' });
    expect(JSON.parse(localStorage.getItem('hops.folderNav.d1')!)).toEqual({ page: { keep: 1 } });
  });
  it('nothing remembered: no change and no write', () => {
    const spy = vi.spyOn(Storage.prototype, 'setItem');
    forgetFolderMemory('d1', ['none']);
    expect(spy).not.toHaveBeenCalled();
  });
});
