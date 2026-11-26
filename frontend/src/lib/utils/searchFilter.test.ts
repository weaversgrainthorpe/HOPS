import { describe, it, expect, beforeEach, vi, afterEach } from 'vitest';
import { loadKinds, saveKinds, toggleKind, allOn, allKinds, noMatchParts, lastKindReason, kindFilterNote, KINDS_KEY } from './searchFilter';
import type { SearchKind } from './searchIndex';

const set = (...k: SearchKind[]) => new Set<SearchKind>(k);
const counts = (tab: number, folder: number, tile: number) => ({ tab, folder, tile });

beforeEach(() => localStorage.clear());
afterEach(() => vi.restoreAllMocks());

describe('search type filter', () => {
  it('ticks and unticks each type on its own', () => {
    expect([...toggleKind(allKinds(), 'tab').next]).toEqual(['folder', 'tile']);
    expect(toggleKind(set('tile'), 'tab')).toEqual({ next: set('tile', 'tab'), refused: false });
    expect(allOn(set('tab', 'folder', 'tile'))).toBe(true);
    expect(allOn(set('tab', 'tile'))).toBe(false);
  });
  it('never unticks the last one on: refused, unchanged, and the reason says why', () => {
    const r = toggleKind(set('tile'), 'tile');
    expect(r.refused).toBe(true);
    expect([...r.next]).toEqual(['tile']);
    expect(lastKindReason('tile')).toMatch(/^Tiles stays on: search needs at least one type/);
  });
  it('remembers the choice in this browser; nothing stored, junk or an empty list means all', () => {
    expect(loadKinds()).toEqual(allKinds());
    saveKinds(set('tile', 'tab'));
    expect(localStorage.getItem(KINDS_KEY)).toBe('["tab","tile"]');
    expect(loadKinds()).toEqual(set('tab', 'tile'));
    for (const junk of ['nonsense', '[]', '{"a":1}', '["box"]']) {
      localStorage.setItem(KINDS_KEY, junk);
      expect(loadKinds()).toEqual(allKinds());
    }
  });
  it('works when storage throws: all on, and saving does not throw', () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => { throw new Error('blocked'); });
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('blocked'); });
    expect(loadKinds()).toEqual(allKinds());
    expect(() => saveKinds(set('tab'))).not.toThrow();
  });
  it('the no-results wording names the types on, and what matches under the types off', () => {
    expect(noMatchParts(allKinds(), counts(0, 0, 0))).toEqual({ what: 'tabs, folders or tiles', hidden: '' });
    expect(noMatchParts(set('tile'), counts(1, 0, 0))).toEqual({ what: 'tiles', hidden: '1 tab matches (Tabs is off)' });
    expect(noMatchParts(set('folder', 'tile'), counts(2, 0, 0)).hidden).toBe('2 tabs match (Tabs is off)');
    expect(noMatchParts(set('tile'), counts(1, 3, 0))).toEqual({
      what: 'tiles', hidden: '1 tab and 3 folders match (Tabs and Folders are off)'
    });
    expect(noMatchParts(set('tab'), counts(0, 0, 0))).toEqual({ what: 'tabs', hidden: '' });
  });
  it('the no-results counts use the one number style, as the chips beside them do', () => {
    expect(noMatchParts(set('tile'), counts(1200, 1500, 0)).hidden).toBe('1,200 tabs and 1,500 folders match (Tabs and Folders are off)');
  });
});

describe('kindFilterNote', () => {
  it('names the types shown, or nothing when all are on', () => {
    expect(kindFilterNote(new Set<SearchKind>(['tab', 'folder', 'tile']))).toBe('');
    expect(kindFilterNote(new Set<SearchKind>(['tile']))).toBe('only tiles are shown');
    expect(kindFilterNote(new Set<SearchKind>(['tile', 'tab']))).toBe('only tabs and tiles are shown');
  });
});
