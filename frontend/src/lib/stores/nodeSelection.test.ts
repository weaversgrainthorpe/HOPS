import { describe, it, expect, beforeEach } from 'vitest';
import { get } from 'svelte/store';
import { config } from './config';
import { apply, begin, undo, resetEditSessionForTests } from './editSession';
import { insertNode } from '$lib/editor/treeOps';
import { selectedNodes, toggleNode, clearSelection, selectionInDraft, tickNode, selectOnly, liveSelection, ticking } from './nodeSelection';
import type { Config } from '$lib/types';
import type { TreeDashboard, TreeItem } from '$lib/types/layout';

const tile = (id: string, x: number): TreeItem =>
  ({ kind: 'link', id, name: id, link: { url: 'http://x', statusCheck: false }, placement: { x, y: 0, w: 2, h: 2 } }) as unknown as TreeItem;
const d = (id: string): TreeDashboard => ({ adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
  id, name: id, path: '/' + id, position: 0, revision: 1,
  tabs: [{ stopsStatusChecks: false, id: id + '-t', name: 'T', items: [tile(id + 'a', 0), tile(id + 'b', 2)] }]
});

beforeEach(() => {
  resetEditSessionForTests();
  clearSelection();
  config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [d('p'), d('q')] } as unknown as Config);
});

describe('nodeSelection', () => {
  it('a plain click selects one; Ctrl/Cmd-click adds and removes', () => {
    toggleNode('a', false);
    expect([...get(selectedNodes)]).toEqual(['a']);
    toggleNode('b', false);
    expect([...get(selectedNodes)]).toEqual(['b']);
    toggleNode('c', true);
    toggleNode('d', true);
    expect([...get(selectedNodes)].sort()).toEqual(['b', 'c', 'd']);
    toggleNode('c', true);
    expect([...get(selectedNodes)].sort()).toEqual(['b', 'd']);
  });

  it('a plain click on the only selected item keeps it selected', () => {
    toggleNode('a', false);
    toggleNode('a', false);
    expect([...get(selectedNodes)]).toEqual(['a']);
  });

  it('clearSelection empties it', () => {
    toggleNode('a', false);
    toggleNode('b', true);
    clearSelection();
    expect(get(selectedNodes).size).toBe(0);
  });

  it('is cleared when the session ends or moves to another dashboard', () => {
    begin('p');
    toggleNode('pa', false);
    resetEditSessionForTests();
    expect(get(selectedNodes).size).toBe(0);
    begin('p');
    toggleNode('pa', false);
    resetEditSessionForTests();
    begin('q');
    expect(get(selectedNodes).size).toBe(0);
  });

  it('selectionInDraft drops ids no longer in the draft', () => {
    begin('p');
    toggleNode('pa', false);
    toggleNode('gone', true);
    expect(selectionInDraft()).toEqual(['pa']);
  });

  it('tickNode adds without clearing others', () => {
    begin('p');
    tickNode('pa');
    tickNode('pb');
    expect(get(selectedNodes).size).toBe(2);
    expect(get(liveSelection)).toEqual(['pa', 'pb']);
    tickNode('pa');
    expect(get(liveSelection)).toEqual(['pb']);
  });

  it('plain click replaces and is not ticking', () => {
    begin('p');
    tickNode('pa');
    toggleNode('pb', false);
    expect(get(liveSelection)).toEqual(['pb']);
    expect(get(ticking)).toBe(false);
    // an action selecting its one result is not ticking either
    selectOnly(['pa']);
    expect(get(ticking)).toBe(false);
  });

  it('ticking after one tick, one ctrl-click, or two or more', () => {
    begin('p');
    tickNode('pa');
    expect(get(ticking)).toBe(true);
    clearSelection();
    expect(get(ticking)).toBe(false);
    toggleNode('pa', true); // Ctrl/Cmd-click
    expect(get(ticking)).toBe(true);
    clearSelection();
    selectOnly(['pa', 'pb']); // two or more, however they came
    expect(get(ticking)).toBe(true);
    selectOnly(['pa'], 'all'); // Select all, even of one
    expect(get(ticking)).toBe(true);
    // unticking the last one ends it; the next plain click is a single selection again
    tickNode('pa');
    expect(get(ticking)).toBe(false);
    toggleNode('pb', false);
    expect(get(ticking)).toBe(false);
  });

  it('liveSelection drops ids an undo removed', () => {
    begin('p');
    const added = { kind: 'link', id: 'new1', name: 'New', link: { url: 'http://x', statusCheck: false }, size: 'medium', placement: { x: 10, y: 0, w: 4, h: 4 } } as unknown as TreeItem;
    expect(apply('Add tile', (dd) => insertNode(dd, added, { tabId: 'p-t' }, { x: 10, y: 0, w: 4, h: 4 }))).toBe(true);
    tickNode('new1');
    expect(get(liveSelection)).toEqual(['new1']);
    expect(get(ticking)).toBe(true);
    undo();
    expect(get(liveSelection)).toEqual([]);
    expect(get(ticking)).toBe(false);
    expect(selectionInDraft()).toEqual([]);
  });

  it('cleared on dashboard change and on end', () => {
    begin('p');
    tickNode('pa');
    tickNode('pb');
    resetEditSessionForTests(); // the session ends
    expect(get(selectedNodes).size).toBe(0);
    expect(get(ticking)).toBe(false);
    begin('p');
    tickNode('pa');
    resetEditSessionForTests();
    begin('q'); // another dashboard
    expect(get(selectedNodes).size).toBe(0);
    expect(get(liveSelection)).toEqual([]);
  });
});
