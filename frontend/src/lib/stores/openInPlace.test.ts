import { describe, it, expect, beforeEach } from 'vitest';
import { get } from 'svelte/store';
import {
  closeInPlace, closeMovedOpen, openChildOf, openInPlace, openInPlaceFor, pruneOpen, resetOpenInPlaceForTests
} from './openInPlace';
import type { TreeTab } from '#lib/types/layout.ts';

const tile = (id: string): any => ({ kind: 'link', id, name: id, link: { url: 'http://x.invalid', statusCheck: false }, size: 'medium' });
const folder = (id: string, children: any[]): any => ({ kind: 'folder', id, name: id, size: 'medium', folder: { items: children, open: false, showTitle: true, stopsStatusChecks: false } });
const tabOf = (children: any[]): TreeTab => ({ id: 't', name: 'T', stopsStatusChecks: false, items: children } as TreeTab);

beforeEach(() => {
  localStorage.clear();
  resetOpenInPlaceForTests();
});

describe('openInPlace: which folder inside a folder is open (never saved)', () => {
  it('one open per parent: opening a sibling closes the first', () => {
    openInPlace('d', 'box', 'a');
    expect(openChildOf('d', 'box')).toBe('a');
    openInPlace('d', 'box', 'b');
    expect(openChildOf('d', 'box')).toBe('b');
    expect(get(openInPlaceFor('d'))).toEqual({ box: 'b' });
  });
  it('each parent keeps its own open child, at every depth; dashboards are separate', () => {
    openInPlace('d', 'box', 'a');
    openInPlace('d', 'a', 'a1');
    openInPlace('e', 'box', 'z');
    expect(get(openInPlaceFor('d'))).toEqual({ box: 'a', a: 'a1' });
    expect(openChildOf('e', 'box')).toBe('z');
  });
  it('closeInPlace closes only that parent\'s open child', () => {
    openInPlace('d', 'box', 'a');
    openInPlace('d', 'a', 'a1');
    closeInPlace('d', 'a');
    expect(get(openInPlaceFor('d'))).toEqual({ box: 'a' });
    closeInPlace('d', 'nothing-open'); // no-op, no error
    expect(openChildOf('d', 'a')).toBeNull();
  });
  it('reload forgets inner open folders: nothing is written to storage, a new store starts empty', () => {
    openInPlace('d', 'box', 'a');
    expect(localStorage.length).toBe(0);
    resetOpenInPlaceForTests(); // the module's memory as on a fresh page load
    expect(get(openInPlaceFor('d'))).toEqual({});
    expect(openChildOf('d', 'box')).toBeNull();
  });
  it('a removed/moved open folder is pruned, no error; others stay open', () => {
    openInPlace('d', 'box', 'a');
    openInPlace('d', 'a', 'a1');
    openInPlace('d', 'other', 'gone');
    // a1 moved out of a (to box); 'gone' was deleted; box still holds a.
    const tab = tabOf([folder('box', [folder('a', [tile('x')]), folder('a1', [])]), folder('other', [tile('y')])]);
    expect(() => pruneOpen('d', tab)).not.toThrow();
    expect(get(openInPlaceFor('d'))).toEqual({ box: 'a' });
  });
  it('pruneOpen: an open folder turned into a tile id, or a parent emptied, is closed; parents on another tab are left alone', () => {
    openInPlace('d', 'box', 'a');
    openInPlace('d', 'elsewhere', 'q');
    const closed = pruneOpen('d', tabOf([folder('box', [tile('a')])]));
    expect(closed).toEqual(['box']);
    expect(get(openInPlaceFor('d'))).toEqual({ elsewhere: 'q' });
    expect(pruneOpen('d', tabOf([folder('box', [])]))).toEqual([]);
    expect(() => pruneOpen('d', { id: 't', name: 'T', root: undefined } as any)).not.toThrow();
  });
  it('closeMovedOpen closes a moved folder that was open, wherever it was', () => {
    openInPlace('d', 'box', 'a');
    openInPlace('d', 'a', 'a1');
    expect(closeMovedOpen('d', ['a1'])).toEqual(['a']);
    expect(get(openInPlaceFor('d'))).toEqual({ box: 'a' });
    expect(closeMovedOpen('d', ['nope'])).toEqual([]);
  });
  it('closing a folder closes every folder open below it: reopened, it shows them closed', () => {
    openInPlace('d', 'box', 'a');
    openInPlace('d', 'a', 'b');
    openInPlace('d', 'b', 'c');
    closeInPlace('d', 'a'); // b closes, and c inside it
    expect(get(openInPlaceFor('d'))).toEqual({ box: 'a' });
    openInPlace('d', 'a', 'b');
    expect(openChildOf('d', 'b')).toBeNull();
    // Minimising the box closes the whole chain under it.
    openInPlace('d', 'b', 'c');
    closeInPlace('d', 'box');
    expect(get(openInPlaceFor('d'))).toEqual({});
  });
  it('opening a sibling closes the first and everything open inside it', () => {
    openInPlace('d', 'box', 'a');
    openInPlace('d', 'a', 'a1');
    openInPlace('d', 'box', 'b');
    expect(get(openInPlaceFor('d'))).toEqual({ box: 'b' });
  });
  it('a parent no longer anywhere on the dashboard is dropped, with its chain; one on another tab is kept', () => {
    openInPlace('d', 'deleted', 'x');
    openInPlace('d', 'x', 'y');
    openInPlace('d', 'other', 'q');
    const tab = tabOf([folder('box', [tile('t')])]);
    const dash = { id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 1, tabs: [tab, { id: 't2', name: 'T2', stopsStatusChecks: false, items: [folder('other', [folder('q', [])])] }] } as any;
    expect(() => pruneOpen('d', tab, dash)).not.toThrow();
    expect(get(openInPlaceFor('d'))).toEqual({ other: 'q' });
  });
});

describe('an open folder that pages its own items: its page (batch D)', () => {
  it('is remembered while it is open and forgotten when it (or anything above it) closes', async () => {
    const { openInPlace, closeInPlace, setInPlacePage, inPlacePagesFor, resetOpenInPlaceForTests } = await import('./openInPlace');
    const { get } = await import('svelte/store');
    resetOpenInPlaceForTests();
    openInPlace('d', 'box', 'a');
    openInPlace('d', 'a', 'b');
    setInPlacePage('d', 'a', 2);
    setInPlacePage('d', 'b', 1);
    expect(get(inPlacePagesFor('d'))).toEqual({ a: 2, b: 1 });
    closeInPlace('d', 'a'); // b closes
    expect(get(inPlacePagesFor('d'))).toEqual({ a: 2 });
    openInPlace('d', 'a', 'b');
    expect(get(inPlacePagesFor('d'))).toEqual({ a: 2 }); // reopened: its first page
    closeInPlace('d', 'box'); // a and b close
    expect(get(inPlacePagesFor('d'))).toEqual({});
    setInPlacePage('d', 'a', 0);
    expect(get(inPlacePagesFor('d'))).toEqual({});
    expect(() => setInPlacePage('d', 'a', -1)).toThrow();
  });
});
