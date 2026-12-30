import { describe, it, expect, beforeEach, vi } from 'vitest';
import { boxOf } from '#lib/layout/geometry.ts';
import { get } from 'svelte/store';
import {
  folderViewFor, setFolderView, clearFolderView, drawnOpen, applyFolderViews, resetFolderViewsForTests,
  folderNavFor, setFolderPage, revealInFolders, revealItemPage, pageReveal, takePageReveal, clearPageReveal, forgetFolderMemory,
  forgetTemporaryFolderViews, dropStoredLeftovers
} from './folderView';
import { openInPlace, openInPlaceFor, resetOpenInPlaceForTests } from './openInPlace';
import type { TreeDashboard } from '#lib/types/layout.ts';

const KEY = 'hops.folderView.d1';
const f = (id: string, extra: any = {}): any => ({
  kind: 'folder', id, name: id, placement: { x: 0, y: 0, w: 4, h: 4 }, size: 'medium', ...extra, folder: { open: true, contentSize: 'medium', items: [], showTitle: true, stopsStatusChecks: false, ...extra.folder }
});

beforeEach(() => {
  vi.restoreAllMocks();
  localStorage.clear();
  resetFolderViewsForTests();
  resetOpenInPlaceForTests();
});

describe('folderView store: for this visit only (owner ruling 2026-11-19, one state for everyone)', () => {
  it.each([false, true])('open %s is held in memory and never stored', (s) => {
    const spy = vi.spyOn(Storage.prototype, 'setItem');
    setFolderView('d1', 'f1', s);
    expect(get(folderViewFor('d1'))).toEqual({ f1: s });
    expect(localStorage.getItem(KEY)).toBeNull();
    expect(spy).not.toHaveBeenCalled();
  });
  it('an older build\'s stored views are ignored and removed quietly', () => {
    localStorage.setItem(KEY, JSON.stringify({ a: 'expanded', c: 'collapsed' }));
    expect(get(folderViewFor('d1'))).toEqual({});
    expect(localStorage.getItem(KEY)).toBeNull();
  });
  it('a reload (a new store) shows every folder as it starts', () => {
    setFolderView('d1', 'a', true);
    resetFolderViewsForTests();
    expect(get(folderViewFor('d1'))).toEqual({});
  });
  it('entering edit mode drops every temporary view first, folders opened inside folders too (R4)', () => {
    setFolderView('d1', 'a', true);
    setFolderView('d2', 'b', false);
    openInPlace('d1', 'a', 's');
    forgetTemporaryFolderViews();
    expect(get(folderViewFor('d1'))).toEqual({});
    expect(get(folderViewFor('d2'))).toEqual({});
    expect(get(openInPlaceFor('d1'))).toEqual({});
  });
  it('Restore removes the entry', () => {
    setFolderView('d1', 'a', false);
    clearFolderView('d1', 'a');
    expect(get(folderViewFor('d1'))).toEqual({});
  });
  it('storage throwing: works in memory, no error', () => {
    vi.spyOn(Storage.prototype, 'removeItem').mockImplementation(() => { throw new Error('denied'); });
    expect(() => setFolderView('d1', 'a', false)).not.toThrow();
    expect(get(folderViewFor('d1'))).toEqual({ a: false });
  });
  it('dashboards are independent', () => {
    setFolderView('d1', 'a', false);
    expect(get(folderViewFor('d2'))).toEqual({});
  });
});

describe('drawnOpen', () => {
  it('follows the saved open without an entry', () => {
    expect(drawnOpen(f('a'), undefined)).toBe(true);
    expect(drawnOpen(f('a', { folder: { open: false } }), undefined)).toBe(false);
  });
  it('a remembered view beats the saved default, including after the default changes', () => {
    expect(drawnOpen(f('a', { folder: { open: true } }), false)).toBe(false);
    expect(drawnOpen(f('a', { folder: { open: false } }), false)).toBe(false);
    expect(drawnOpen(f('a', { folder: { open: false } }), true)).toBe(true);
  });
});

describe('applyFolderViews', () => {
  const dash = (children: any[]): TreeDashboard => ({ adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
    id: 'd1', name: 'D', path: '/d', position: 0, revision: 1,
    tabs: [{ id: 't1', name: 'T', stopsStatusChecks: false, items: children }]
  });
  it('returns the same tab when nothing is remembered; ignores unknown ids', () => {
    const d = dash([f('a')]);
    expect(applyFolderViews(d, d.tabs[0], {})).toBe(d.tabs[0]);
    expect(applyFolderViews(d, d.tabs[0], { gone: false })).toBe(d.tabs[0]);
  });
  it('a minimised Medium folder becomes one Medium tile (4 x 4) at its x,y; siblings are untouched', () => {
    const d = dash([f('a', { placement: { x: 12, y: 4, w: 16, h: 12 } }), f('b', { placement: { x: 28, y: 0, w: 8, h: 8 } })]);
    const t = applyFolderViews(d, d.tabs[0], { a: false });
    const [a, b] = t.items as any[];
    expect(a.folder.open).toBe(false);
    expect(boxOf(a as never)).toMatchObject({ x: 12, y: 4, w: 4, h: 4 });
    expect(a.content).toBe((d.tabs[0].items[0] as any).content); // its contents are untouched
    expect(b).toBe(d.tabs[0].items[1]);
  });
  it('a minimised folder is a tile of its own size', () => {
    const d = dash([f('a', { size: 'large', placement: { x: 20, y: 40, w: 16, h: 12 } })]);
    const t = applyFolderViews(d, d.tabs[0], { a: false });
    expect(boxOf((t.items[0] as any) as never)).toEqual({ x: 20, y: 40, w: 8, h: 8 });
  });
  it('expanded overrides a saved collapsed default, keeping its placement', () => {
    const d = dash([f('a', { folder: { open: false } }), f('b', { folder: { open: false } })]);
    const t = applyFolderViews(d, d.tabs[0], { a: true, b: true });
    expect((t.items as any[]).map((c) => c.folder.open)).toEqual([true, true]);
    expect(boxOf((t.items[0] as any) as never)).toEqual({ x: 0, y: 0, w: 4, h: 4 });
  });
  it('a saved-collapsed (Medium) folder is one Medium tile with no remembered view; stored data is untouched', () => {
    const d = dash([f('a', { folder: { open: false }, placement: { x: 4, y: 8, w: 48, h: 12 } })]);
    const orig = JSON.stringify(d);
    const t = applyFolderViews(d, d.tabs[0], {});
    expect(boxOf((t.items[0] as any) as never)).toMatchObject({ x: 4, y: 8, w: 4, h: 4 });
    expect(JSON.stringify(d)).toBe(orig);
  });
  it('reaches nested folders', () => {
    const d = dash([f('o', { folder: { items: [{ ...f('i'), placement: undefined }] } })]);
    const t = applyFolderViews(d, d.tabs[0], { i: false });
    expect(((t.items[0] as any).folder.items[0]).folder.open).toBe(false);
  });
});

// Page memory: for this visit only (never stored, never saved to the layout). Which folder is open
// inside a folder is openInPlace's (never stored).
const NAV = 'hops.folderNav.d1';

describe('page memory: for this visit only (one state for everyone, 2026-11-19)', () => {
  it('each box\'s page is held in memory, never stored', () => {
    const spy = vi.spyOn(Storage.prototype, 'setItem');
    setFolderPage('d1', 'f1', 2);
    expect(get(folderNavFor('d1'))).toEqual({ page: { f1: 2 } });
    expect(localStorage.getItem(NAV)).toBeNull();
    expect(spy).not.toHaveBeenCalled();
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
  it('an older build\'s stored pages (and drill memory) are ignored and removed quietly; nothing opens from them', () => {
    localStorage.setItem(NAV, JSON.stringify({ page: { a: 1 }, drill: { a: ['s'] } }));
    expect(get(folderNavFor('d1'))).toEqual({ page: {} });
    expect(localStorage.getItem(NAV)).toBeNull();
    expect(get(openInPlaceFor('d1'))).toEqual({});
  });
  it('a reload (a new store) starts every folder on its first page', () => {
    setFolderPage('d1', 'a', 1);
    resetFolderViewsForTests();
    expect(get(folderNavFor('d1'))).toEqual({ page: {} });
  });
  it('storage throwing: works in memory, no error', () => {
    vi.spyOn(Storage.prototype, 'removeItem').mockImplementation(() => { throw new Error('denied'); });
    expect(() => setFolderPage('d1', 'a', 1)).not.toThrow();
    expect(get(folderNavFor('d1')).page).toEqual({ a: 1 });
  });
});

describe('revealInFolders: search opens the chain in place and asks the box for the page holding it', () => {
  it('search reveals an item three folders deep: the box opens, each folder opens in its parent, the box pages to the chain', () => {
    revealInFolders('d1', ['top', 'a', 'b'], 'deep');
    expect(get(folderViewFor('d1'))).toEqual({ top: true });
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
    setFolderView('d1', 'sub', true);
    setFolderView('d1', 'keep', false);
    setFolderPage('d1', 'sub', 2);
    setFolderPage('d1', 'keep', 1);
    forgetFolderMemory('d1', ['sub']);
    expect(get(folderViewFor('d1'))).toEqual({ keep: false });
    expect(get(folderNavFor('d1'))).toEqual({ page: { keep: 1 } });
    expect(localStorage.getItem(KEY)).toBeNull(); // views are never stored
    expect(localStorage.getItem('hops.folderNav.d1')).toBeNull(); // pages are never stored
  });
  it('nothing remembered: no change and no write', () => {
    const spy = vi.spyOn(Storage.prototype, 'setItem');
    forgetFolderMemory('d1', ['none']);
    expect(spy).not.toHaveBeenCalled();
  });
});

// One way to remove an older build's leftovers from the browser (tenet 12): the folder views use it,
// and so does any other store with a leftover (the signed-out buttons' old copy, config.ts).
describe('dropStoredLeftovers: an older build\'s keys removed quietly', () => {
  it('removes every key it is told is a leftover, and nothing else', () => {
    localStorage.setItem('hops.folderView.a', '1');
    localStorage.setItem('hops_old_hint', '1');
    localStorage.setItem('hops_theme_keep', 'x');
    dropStoredLeftovers((k) => k.startsWith('hops.folderView.') || k === 'hops_old_hint');
    expect(localStorage.getItem('hops.folderView.a')).toBeNull();
    expect(localStorage.getItem('hops_old_hint')).toBeNull();
    expect(localStorage.getItem('hops_theme_keep')).toBe('x');
  });
  it('with storage blocked, there is nothing stored to remove: no throw', () => {
    vi.spyOn(Storage.prototype, 'key').mockImplementation(() => {
      throw new Error('blocked');
    });
    localStorage.setItem('hops_old_hint', '1');
    expect(() => dropStoredLeftovers((k) => k === 'hops_old_hint')).not.toThrow();
  });
});
