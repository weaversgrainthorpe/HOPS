import { describe, it, expect, beforeEach } from 'vitest';
import { get } from 'svelte/store';
import { config } from './config';
import { apply, begin, undo, resetEditSessionForTests } from './editSession';
import {
  clearAllSelection, clearSelection, clearTabSelection, liveSelection, liveTabSelection, resetViewedTabForTests,
  selectOnly, selectTabsOnly, tabTicking, tickNode, tickTab, ticking, toggleNode, toggleTab, viewedTabChanged
} from './nodeSelection';
import type { Config } from '$lib/types';
import type { TreeDashboard, TreeItem } from '$lib/types/layout';

const tile = (id: string, x: number): TreeItem =>
  ({ kind: 'link', id, name: id, link: { url: 'http://x', statusCheck: false }, placement: { x, y: 0, w: 2, h: 2 } }) as unknown as TreeItem;
const d = (id: string): TreeDashboard => ({ adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
  id, name: id, path: '/' + id, position: 0, revision: 1,
  tabs: ['1', '2', '3'].map((n) => ({ stopsStatusChecks: false,
    id: `${id}-t${n}`, name: `T${n}`, items: [tile(`${id}${n}a`, 0), tile(`${id}${n}b`, 2)]
  }))
});

beforeEach(() => {
  resetEditSessionForTests();
  resetViewedTabForTests();
  clearAllSelection();
  config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [d('p'), d('q')] } as unknown as Config);
  begin('p');
});

describe('tab selection (Task 18)', () => {
  it('ticking tabs adds and removes them; the live list is in the tab strip order', () => {
    tickTab('p-t3');
    tickTab('p-t1');
    expect(get(liveTabSelection)).toEqual(['p-t1', 'p-t3']);
    expect(get(tabTicking)).toBe(true);
    tickTab('p-t3');
    expect(get(liveTabSelection)).toEqual(['p-t1']);
    tickTab('p-t1');
    expect(get(liveTabSelection)).toEqual([]);
    expect(get(tabTicking)).toBe(false);
  });

  it('Ctrl/Cmd-click toggles a tab (additive); a plain toggle ticks only it', () => {
    toggleTab('p-t1', true);
    toggleTab('p-t2', true);
    expect(get(liveTabSelection)).toEqual(['p-t1', 'p-t2']);
    toggleTab('p-t1', true);
    expect(get(liveTabSelection)).toEqual(['p-t2']);
    toggleTab('p-t3', false);
    expect(get(liveTabSelection)).toEqual(['p-t3']);
  });

  it('ticking a tab clears ticked tiles, and the other way round', () => {
    tickNode('p1a');
    tickNode('p1b');
    expect(get(ticking)).toBe(true);
    tickTab('p-t2');
    expect(get(liveSelection)).toEqual([]);
    expect(get(ticking)).toBe(false);
    expect(get(liveTabSelection)).toEqual(['p-t2']);
    tickNode('p1a');
    expect(get(liveTabSelection)).toEqual([]);
    expect(get(liveSelection)).toEqual(['p1a']);
    selectTabsOnly(['p-t1', 'p-t2']);
    expect(get(liveSelection)).toEqual([]);
    selectOnly(['p1a', 'p1b'], 'tick');
    expect(get(liveTabSelection)).toEqual([]);
    toggleTab('p-t1', true);
    toggleNode('p1a', false);
    expect(get(liveTabSelection)).toEqual([]);
  });

  it('switching the tab in view keeps ticked tabs (they are in the strip, always in view)', () => {
    viewedTabChanged('p-t1');
    tickTab('p-t2');
    tickTab('p-t3');
    viewedTabChanged('p-t2');
    expect(get(liveTabSelection)).toEqual(['p-t2', 'p-t3']);
    // clearSelection (the items' clear) leaves the tabs; clearAllSelection / clearTabSelection clear them.
    clearSelection();
    expect(get(liveTabSelection)).toEqual(['p-t2', 'p-t3']);
    clearTabSelection();
    expect(get(liveTabSelection)).toEqual([]);
    tickTab('p-t1');
    clearAllSelection();
    expect(get(liveTabSelection)).toEqual([]);
  });

  it('a tab removed from the draft drops out of the live list; Undo brings it back ticked', () => {
    tickTab('p-t1');
    tickTab('p-t2');
    apply('Delete tab', (dd) => ({ ...dd, tabs: dd.tabs.filter((t) => t.id !== 'p-t2') }));
    expect(get(liveTabSelection)).toEqual(['p-t1']);
    undo();
    expect(get(liveTabSelection)).toEqual(['p-t1', 'p-t2']);
  });

  it('is cleared when the session moves to another dashboard', () => {
    tickTab('p-t1');
    resetEditSessionForTests();
    begin('q');
    expect(get(liveTabSelection)).toEqual([]);
    expect(get(tabTicking)).toBe(false);
  });
});
