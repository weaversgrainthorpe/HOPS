// Task 34: Fit to contents, and why an open folder can't get any narrower (one rule with the handles).
import { describe, it, expect, beforeEach } from 'vitest';
import { get } from 'svelte/store';
import { FOLDER_PAD_CELLS, fitToContentsCells, folderMinReason } from './folderFit';
import { folderMinCells, MIN_HEIGHT_CHROME_CELLS, openFolderContentBox, REFERENCE_CELL_PX } from './geometry';
import { pagedFolder } from './inPlace';
import type { FolderItem, TreeDashboard, TreeItem } from '#lib/types/layout.ts';
import {
  FIT_ALREADY, FIT_COLLAPSED, FIT_INNER, fitReason, fitState, fitToContents, resizeBy, resizeTarget
} from '#lib/editor/resize.ts';
import { session, undo, redo, dirty } from '#lib/stores/editSession.ts';
import { toast } from '#lib/stores/toast.ts';
import { cells, draft, folder, nodeIn, resetEditor, setLayout, startSession, tile } from '#lib/components/editor/editorTestKit.ts';

const t = (id: string, extra: Record<string, unknown> = {}) => tile(id, undefined, extra);
const f = (children: TreeItem[], over: Omit<Partial<FolderItem>, 'folder'> & { folder?: Partial<FolderItem['folder']> } = {}) => folder('f', cells(0, 0, 32, 13), children, over);

/**
 * A real case (a copy of the Sample's Services folder): 32 x 13, Small contents, one size; a
 * folder "this folder has a much longer name" (Medium contents, own sizes would be its own; it holds 16
 * items, one of them a folder "New folder" with own-size items) and two remote script tiles.
 */
function services(): FolderItem {
  const google = (i: number) => t(`g${i}`, { icon: 'mdi:google' });
  const newFolder = folder('nf', undefined, [google(100), google(101), t('note', { kind: 'note', link: undefined })], {
    name: 'New folder', folder: { itemSizing: 'own', open: false, shape: 'folder-flat' }
  });
  const long = folder('long', undefined, [
    t('yt', { icon: 'mdi:youtube' }), t('gh', { icon: 'mdi:github' }), ...Array.from({ length: 7 }, (_, i) => google(i)), newFolder,
    ...Array.from({ length: 6 }, (_, i) => google(10 + i))
  ], { name: 'this folder has a much longer name', folder: { open: false, shape: 'folder-flat', maxTiles: { cols: 6, rows: 3 } } });
  const script = (id: string) => t(id, { kind: 'script', name: 'Slow count', icon: 'mdi:script-text-play-outline', link: undefined, script: { computer: 'nas', action: 'count', showOutput: true, whenClicked: 'run', signedInOnly: true } });
  return folder('svc', cells(11, 0, 32, 13), [long, script('s1'), script('s2')], {
    name: 'Services', folder: { contentSize: 'small', open: true, shape: 'rounded' }, color: '#8b5cf6'
  });
}
function dashWith(...kids: TreeItem[]): TreeDashboard {
  return { id: 'd1', name: 'Home', path: '/home', position: 0, revision: 1, adminOnly: false, tabs: [{ id: 't1', name: 'Main', stopsStatusChecks: false, items: kids }] } as TreeDashboard;
}

beforeEach(() => resetEditor());

describe('the owner\'s case: why "Services" stops getting narrower', () => {
  it('its minimum is the folder inside it opening in place (and the folder inside that), not its three small items', () => {
    const svc = services();
    const min = folderMinCells(svc);
    // Three Small items in a row would need 3 x 2 + padding = 8 columns; the folder inside must be able to
    // open there with its 11-cell title bar around "New folder" open inside it: 11 + 1 + 2 = 14.
    expect(min).toEqual({ w: 14, h: 10 });
    const why = folderMinReason(svc);
    expect(why.w).toBe('room for "this folder has a much longer name" to open inside it, with its title bar and a row of what\'s inside');
  });
  it('the handles\' note names that folder, with the columns it stops at', () => {
    const d = dashWith(services());
    const r = resizeTarget(d, 'svc', 8, 13);
    if (r.kind !== 'resize') throw new Error(r.reason);
    expect(r.at.w).toBe(14);
    expect(r.limit).toBe(
      'It can\'t be any narrower: it needs room for "this folder has a much longer name" to open inside it, with its title bar and a row of what\'s inside.'
    );
  });
  it('Shift+Arrow says the same reason', () => {
    const svc = services();
    svc.placement = cells(11, 0, 14, 13);
    setLayout([dashWith(svc)]);
    startSession('d1');
    resizeBy('svc', -1, 0);
    expect(get(toast).at(-1)?.message).toBe('"Services" can\'t get any narrower: it needs room for "this folder has a much longer name" to open inside it, with its title bar and a row of what\'s inside.');
  });
  it('a folder of tiles only says it needs room for one of its items', () => {
    const why = folderMinReason(f([t('a'), t('b')], { folder: { contentSize: 'small' } }));
    expect(why.w).toBe('room for one of its Small tiles or folders');
  });
  it('Fit to contents makes it its true minimum (the same rule): 14 x 10', () => {
    expect(fitToContentsCells(services(), 32, 13)).toEqual({ w: 14, h: 10 });
  });
});

describe('Fit to contents: the smallest box that shows every item at its size', () => {
  it('0 items: the folder\'s minimum', () => {
    const e = f([]);
    expect(fitToContentsCells(e, 32, 13)).toEqual(folderMinCells(e));
  });
  it('1 item: the minimum (one item and the chrome)', () => {
    const one = f([t('a')], { folder: { contentSize: 'medium' } });
    expect(fitToContentsCells(one, 32, 13)).toEqual({ w: 4 + FOLDER_PAD_CELLS, h: 4 + MIN_HEIGHT_CHROME_CELLS });
  });
  it('many items: as many a row as fit its current width, the rows they take', () => {
    // 10 Medium items in a 22-wide box: 20 columns of room, 5 a row, 2 rows → 22 x 12.
    const many = f(Array.from({ length: 10 }, (_, i) => t(`k${i}`)), { folder: { contentSize: 'medium' } });
    expect(fitToContentsCells(many, 22, 13)).toEqual({ w: 5 * 4 + FOLDER_PAD_CELLS, h: 2 * 4 + MIN_HEIGHT_CHROME_CELLS });
    // 3 Small items in a 32-wide box: one row of three → 8 x 6, raised to the Small minimum's height.
    const small = f([t('a'), t('b'), t('c')], { folder: { contentSize: 'small' } });
    expect(fitToContentsCells(small, 32, 13)).toEqual({ w: 3 * 2 + FOLDER_PAD_CELLS, h: Math.max(2 + MIN_HEIGHT_CHROME_CELLS, folderMinCells(small).h) });
  });
  it('a box too small for them all grows taller, never wider', () => {
    const many = f(Array.from({ length: 12 }, (_, i) => t(`k${i}`)), { folder: { contentSize: 'medium' } });
    expect(fitToContentsCells(many, 10, 13)).toEqual({ w: 10, h: 6 * 4 + MIN_HEIGHT_CHROME_CELLS });
  });
  it('mixed item sizes (each at its own size): first-fit as drawn', () => {
    // Room 20: Large (8) + Medium (4) + Small (2) + Small (2) on one row = 16 columns, 8 rows high.
    const mixed = f([t('L', { size: 'large' }), t('M', { size: 'medium' }), t('s1', { size: 'small' }), t('s2', { size: 'small' })], { folder: { itemSizing: 'own' } });
    expect(fitToContentsCells(mixed, 22, 13)).toEqual({ w: 16 + FOLDER_PAD_CELLS, h: 8 + MIN_HEIGHT_CHROME_CELLS });
  });
});

// Task 9.38 (A38-4): it counted 2 cells of padding where the folder loses less than 1, so a folder showing all its
// tiles could be re-arranged and made bigger.
describe('Fit to contents never re-arranges or enlarges a folder that already shows everything (A38-4)', () => {
  const shown = (n: FolderItem) => {
    const box = openFolderContentBox({ widthPx: n.placement!.w! * REFERENCE_CELL_PX, heightPx: n.placement!.h! * REFERENCE_CELL_PX }, n.folder.shape, 'left');
    const p = pagedFolder(n, box, REFERENCE_CELL_PX, () => null, 0);
    return { all: p.pages === 1 && p.scaled.length + p.hidden.length === 0, at: p.slots.map((s) => `${s.node.id}@${s.x},${s.y}`).join(' ') };
  };
  const fitted = (n: FolderItem) => {
    setLayout([dashWith(n)]);
    startSession('d1');
    fitToContents(['f']);
    const out = nodeIn(draft(), 'f') as FolderItem;
    resetEditor();
    return out;
  };
  const rounded = (w: number, h: number, sizes: string[], itemSizing: 'own' | 'one' = 'one', shape = 'rounded') =>
    f(sizes.map((size, i) => t(`k${i}`, { size })), { placement: cells(0, 0, w, h), folder: { contentSize: 'medium', itemSizing, shape } as never });
  it('13 x 8 with 3 Medium tiles in a row stays as it is', () => {
    expect(fitted(rounded(13, 8, ['medium', 'medium', 'medium'])).placement).toMatchObject({ w: 13, h: 8 });
  });
  it('every folder that shows everything still does, in the same places, and is no bigger', () => {
    const bad: string[] = [];
    let n = 0;
    for (const sizing of ['own', 'one'] as const) for (const shape of ['rounded', 'folder-flat'])
      for (const sizes of [Array(3).fill('medium'), Array(8).fill('medium'), ['large', 'small', 'medium', 'small']])
        for (let w = 6; w <= 30; w++) for (let h = 8; h <= 20; h += 2) {
          const was = rounded(w, h, sizes, sizing, shape);
          const min = folderMinCells(was);
          const before = shown(was);
          if (w < min.w || h < min.h || !before.all) continue;
          n++;
          const now = fitted(was);
          const after = shown(now);
          if (now.placement!.w! > w || now.placement!.h! > h || !after.all || after.at !== before.at) bad.push(`${sizing} ${shape} ${sizes.length} ${w} x ${h}: ${now.placement!.w} x ${now.placement!.h}`);
        }
    expect(n).toBeGreaterThan(200);
    expect(bad).toEqual([]);
  });
});

describe('Fit to contents in the editor: undoable, said when it can\'t', () => {
  function start(...kids: TreeItem[]) {
    setLayout([dashWith(...kids)]);
    startSession('d1');
  }
  it('resizes the open folder as one undo step and marks the draft changed; Undo puts it back', () => {
    start(services());
    expect(get(dirty)).toBe(false);
    expect(fitToContents(['svc'])).toBe(true);
    expect((nodeIn(draft(), 'svc') as FolderItem).placement).toMatchObject({ x: 11, y: 0, w: 14, h: 10 });
    expect(get(dirty)).toBe(true);
    expect(get(session)!.undo.length).toBe(1);
    undo();
    expect((nodeIn(draft(), 'svc') as FolderItem).placement).toMatchObject({ w: 32, h: 13 });
    redo();
    expect((nodeIn(draft(), 'svc') as FolderItem).placement).toMatchObject({ w: 14, h: 10 });
  });
  it("Shift+Right on a folder at the tab's right edge says why it can't get wider", () => {
    start(folder('edge', cells(28, 0, 20, 12), [t('x')]));
    expect(resizeBy('edge', 1, 0)).toBe(false);
    expect(get(toast).at(-1)?.message).toBe('"EDGE" can\'t be any wider here: it reaches the edge of the tab.');
    expect(get(session)!.undo.length).toBe(0);
  });
  it('off, saying why: already fits; minimised; inside a folder', () => {
    start(services(), folder('c', cells(0, 20, 8, 8), [t('y')], { folder: { open: false } }));
    expect(fitToContents(['svc'])).toBe(true);
    expect(fitState(draft(), 'svc').off).toBe(FIT_ALREADY);
    expect(fitToContents(['svc'])).toBe(false);
    expect(get(toast).at(-1)?.message).toBe(FIT_ALREADY);
    expect(fitReason(draft(), ['c'])).toBe(FIT_COLLAPSED);
    expect(fitReason(draft(), ['long'])).toBe(FIT_INNER);
    // Several, each for its own reason: every one named (M-4).
    expect(fitReason(draft(), ['svc', 'c'])).toBe(
      'None of these folders can change: "Services": Already fits its contents; "C": Open the folder to fit it to its contents (click it, or choose Open in its menu).'
    );
  });
  it('several ticked folders: each is fitted, in one undo step; one that can\'t is left and said', () => {
    start(
      folder('a', cells(0, 0, 20, 12), [t('a1')], { folder: { contentSize: 'small' } }),
      folder('b', cells(20, 0, 20, 12), [t('b1'), t('b2')], { folder: { contentSize: 'small' } }),
      folder('c', cells(0, 20, 8, 8), [t('y')], { folder: { open: false } })
    );
    expect(fitToContents(['a', 'b', 'c'])).toBe(true);
    const min = folderMinCells(nodeIn(draft(), 'a') as FolderItem);
    expect((nodeIn(draft(), 'a') as FolderItem).placement).toMatchObject({ w: min.w, h: min.h });
    expect((nodeIn(draft(), 'b') as FolderItem).placement).toMatchObject({ w: 2 * 2 + FOLDER_PAD_CELLS, h: min.h });
    expect(get(session)!.undo.length).toBe(1);
    expect(get(toast).at(-1)?.message).toBe(
      'Fitted 2 folders; left as they were: "C": Open the folder to fit it to its contents (click it, or choose Open in its menu).'
    );
    undo();
    expect((nodeIn(draft(), 'a') as FolderItem).placement).toMatchObject({ w: 20, h: 12 });
    expect((nodeIn(draft(), 'b') as FolderItem).placement).toMatchObject({ w: 20, h: 12 });
  });
});
