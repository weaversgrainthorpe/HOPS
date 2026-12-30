import { describe, it, expect } from 'vitest';
import cases from '../../../../backend/internal/api/testdata/read_cases.generated.json';
import type { Header } from '#lib/generated/wire.ts';
import type { Background as TodaysBackground, DashboardSettings } from '#lib/types/index.ts';
import type { FolderItem, FolderPart, TreeDashboard, TreeItem, TreeTab, GridBox as TodaysPlacement, TileItem } from '#lib/types/layout.ts';
import { isFolderItem } from '#lib/types/views.ts';
import { blankFolder, blankTile } from '#lib/editor/editorActions.ts';
import { addTab, copyNodes, deleteNodes, duplicateNode, duplicateTab, extractFolder, firstFreeCell, groupIntoNewFolder, mergeIntoNewFolder, moveBetween, moveNodes, pasteSnapshot, pushAside, reorderTabs, resizeNode, setFolderOpen, updateTab } from '#lib/editor/treeOps.ts';
import { applyTabFields, insertNew, sizeFor, sizeTarget, withNodeEdit, withOwnerBackground } from '#lib/editor/editorActions.ts';
import type { GridBox } from '#lib/types/layout.ts';
import { WIRE_DASHBOARD_ANSWER_ONLY } from '#lib/generated/wire.ts';
import { savedDashboard } from '#lib/utils/api.ts';

// Every field a save sends is one the server knows (replaces known_fields.json and its test, data rework phase
// 3.2; owner approval needed for the guard change). Since 3.2a a save is the design §4.1 tree, whose types are
// GENERATED from the server's Go model (#lib/generated/wire, R28), and the server refuses any other field by name
// (backend/internal/api/dashboards_tables.go, decodeWireDashboard). So:
//   - each `Required<…>` below has EVERY field of its generated type: a field the Go model gains or loses fails
//     svelte-check here, so these key lists are the server's, never typed out by hand;
//   - every field the editor writes (every field of today's types, and what blankTile, blankFolder and addTab
//     make), turned into the tree by the save adapter, uses only those keys.

import { link, note, script, unknownKeys, draftShapeProblems, saveShapeProblems } from '../../test/wireShape';
type Obj = Record<string, unknown>;

// Today's shape with every field the editor can write (as the retired known_fields test held them).
const todaysPlacement: Required<TodaysPlacement> = { x: 0, y: 0, w: 4, h: 4 };
const todaysBackground: Required<TodaysBackground> = {
  kind: 'slideshow', color: '#000', opacity: 1, picture: 'preset:a.jpg', images: ['preset:a.jpg'], interval: 30, fit: 'cover',
  transition: 'crossfade', transitionDuration: 1, overlayOpacity: 0.7, overlayBlur: 10
};
const todaysHeader: Required<Header> = { left: 'own', leftText: 'l', title: 'own', titleText: 'c' };
const todaysSettings: Required<DashboardSettings> = { statusChecksEnabled: false, statusCheckIntervalMinutes: 5, statusCheckTimeoutSeconds: 5,
  editIdleTimeoutMinutes: 5, animatedFolderBackgrounds: true };
const tile = (kind: TileItem['kind']): Required<Omit<TileItem, 'folder'>> => ({
  kind, id: `t-${kind}`, name: 'n', link, icon: 'mdi:home',
  description: '', size: 'medium', color: '#000', opacity: 1, textOpacity: 1, iconOpacity: 1,
  note, script, iconBgColor: '#000', textColor: 'auto', placement: todaysPlacement
});
const todaysPart: Required<FolderPart> = {
  open: true, contentSize: 'medium', itemSizing: 'one', maxTiles: { cols: 4, rows: 3 }, shape: 'rounded', tabPosition: 'left',
  minimisedIcon: 'contents9', showTitle: true, stopsStatusChecks: true, background: todaysBackground,
  items: [{ ...tile('link'), placement: undefined }, blankTile() as unknown as Obj] as never
};
const todaysFolder: Required<Omit<FolderItem, 'link' | 'note' | 'script'>> = {
  kind: 'folder', id: 'f', name: 'n', description: '', icon: 'mdi:home', iconBgColor: '#000', color: '#000', opacity: 1,
  textOpacity: 1, iconOpacity: 1, textColor: 'auto', size: 'medium', placement: todaysPlacement, folder: todaysPart
};
const todaysTab: TreeTab = { id: 't', name: 'n', icon: 'mdi:home', background: todaysBackground, stopsStatusChecks: true,
  items: [tile('link'), tile('note'), tile('script'), todaysFolder, blankFolder()] as never };
// partial and signedOutView: per-request marks, never sent in a save (saveDashboard refuses either).
const todaysDashboard: Omit<Required<TreeDashboard>, 'partial' | 'signedOutView' | 'header' | 'settings'> & Pick<TreeDashboard, 'header' | 'settings'> = {
  id: 'd', name: 'n', path: '/d', position: 0, revision: 1, adminOnly: true, background: todaysBackground, newItemSize: 'large', display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false },
  icons: [{ ref: 'mdi:home' }], backgrounds: [{ ref: 'preset:a.jpg' }],
  tabs: [todaysTab]
};

describe('every field a save sends is one the server knows (the generated wire types)', () => {
  it('the editor\'s every field, as the save adapter sends it', () => {
    const d = { ...todaysDashboard, header: todaysHeader, settings: todaysSettings } as unknown as Obj;
    const tree = savedDashboard(d as never);
    expect(unknownKeys('dashboard', JSON.parse(JSON.stringify(tree)))).toEqual([]);
    // The proof can see what it vouches for: every level is in the tree it checked.
    const text = JSON.stringify(tree);
    for (const k of ['"header"', '"settings"', '"background"', '"placement"', '"folder"', '"maxTiles"', '"link"', '"upCodes"', '"note"', '"script"']) {
      expect(text).toContain(k);
    }
  });

  it('a new tab, as the editor makes it', () => {
    const d = addTab({ id: 'd', name: 'n', path: '/d', position: 0, revision: 1, adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [], tabs: [] }, 'Tab').dashboard as unknown as Obj;
    expect(unknownKeys('dashboard', JSON.parse(JSON.stringify(savedDashboard(d as never))))).toEqual([]);
  });

  it('fails on a field the server doesn\'t know (the check can fail)', () => {
    expect(unknownKeys('dashboard', { id: 'd', tabs: [{ id: 't', items: [{ id: 'i', order: 0, link: { showStatus: false } }] }] }))
      .toEqual(['dashboard.tabs[0].items[0].order', 'dashboard.tabs[0].items[0].link.showStatus']);
  });
});

// Review #9 (phase 3.2b step 16): the editor's own output, over every dashboard of the fixtures as the server reads
// them (backend/internal/api/testdata/read_cases.generated.json, made by Go from configdoc's fixtures of every
// released form, the Sample and two in this HOPS's layout). The draft is the read as received plus the editor's
// changes: it may hold the read's own fields (WIRE_DASHBOARD_ANSWER_ONLY) and nothing else outside the generated
// types; what a save sends holds no key outside them at all.
const fixtureDashboards: [string, TreeDashboard][] = (cases as { fixture: string; wire: unknown[] }[]).flatMap((c) =>
  (c.wire as TreeDashboard[]).map((d): [string, TreeDashboard] => [`${c.fixture} ${d.id}`, d]));
const answerOnly: readonly string[] = WIRE_DASHBOARD_ANSWER_ONLY;


function allItems(d: TreeDashboard): TreeItem[] {
  const out: TreeItem[] = [];
  const walk = (items: TreeItem[]) => items.forEach((i) => { out.push(i); if (i.kind === 'folder') walk(i.folder.items); });
  d.tabs.forEach((t) => walk(t.items));
  return out;
}

const ids = (d: TreeDashboard) => new Set([...allItems(d).map((i) => i.id), ...d.tabs.map((t) => t.id)]);

/** The editor's actions, each over a fresh copy of d; an action the dashboard has nothing for is left out. */
function editorActions(d0: TreeDashboard): [string, () => TreeDashboard][] {
  const d = () => structuredClone(d0);
  const tab = d0.tabs[0];
  const items = allItems(d0);
  const top = tab?.items[0];
  const folder = items.find(isFolderItem);
  const out: [string, () => TreeDashboard][] = [
    ['a new tab', () => addTab(d(), 'New').dashboard],
    ['the dashboard background', () => withOwnerBackground(d(), { kind: 'dashboard' }, { kind: 'colour', color: '#123456' })]
  ];
  if (tab) {
    out.push(
      ['a new tile', () => insertNew(d(), { ...blankTile(d0), id: 'new-tile', name: 'New', link: { url: 'https://new.example.com', statusCheck: false } } as TileItem, { tabId: tab.id })],
      ['a new folder', () => insertNew(d(), { ...blankFolder(d0), id: 'new-folder', name: 'New' }, { tabId: tab.id })],
      ['a tab renamed', () => updateTab(d(), tab.id, { name: 'Renamed' })],
      // The tab dialog's status-check setting (editTab), both ways: stopsStatusChecks is required on a save.
      ["a tab's status checks stopped", () => applyTabFields(d(), tab.id, { name: tab.name, stopsStatusChecks: true })],
      ["a tab's status checks back on", () => applyTabFields(applyTabFields(d(), tab.id, { name: tab.name, stopsStatusChecks: true }), tab.id, { name: tab.name, stopsStatusChecks: false })],
      ['a tab duplicated', () => duplicateTab(d(), tab.id, ids(d0)).dashboard],
      ['the tabs reordered', () => reorderTabs(d(), [...d0.tabs].reverse().map((t) => t.id))],
      ['a tab background', () => withOwnerBackground(d(), { kind: 'tab', id: tab.id }, { kind: 'colour', color: '#654321' })]
    );
  }
  if (top) {
    out.push(
      ['a tile or folder renamed', () => withNodeEdit(d(), top.id, { name: 'Renamed' })],
      ['a tile or folder duplicated', () => duplicateNode(d(), top.id, ids(d0)).dashboard],
      ['a tile or folder deleted', () => deleteNodes(d(), [top.id])],
      ['put in a new folder', () => groupIntoNewFolder(d(), [top.id], ids(d0)).dashboard]
    );
  }
  const rootFolder = tab?.items.find(isFolderItem);
  if (rootFolder) out.push(['a folder resized (to the size it has)', () => { const { w, h } = sizeFor(rootFolder); return resizeNode(d(), rootFolder.id, w, h); }]);
  if (folder) {
    out.push(
      ['a folder opened or closed', () => setFolderOpen(d(), folder.id, !folder.folder.open)],
      ['a folder background', () => withOwnerBackground(d(), { kind: 'folder', id: folder.id }, { kind: 'picture', picture: 'preset:network-grid.jpg' })]
    );
  }
  // Review 4, finding 4: moves, copies, paste, push-aside, extract, merge and a tile's Size.
  const rootTiles = (tab?.items ?? []).filter((n) => n.kind !== 'folder');
  const inner = folder?.folder.items[0];
  const cellFor = (n: TreeItem): GridBox => { const { w, h } = sizeFor(n); return firstFreeCell(tab!.items, w, h); };
  if (rootTiles[0] && rootFolder) {
    out.push(['moved into a folder', () => moveNodes(d(), [rootTiles[0].id], { tabId: tab!.id, folderId: rootFolder.id }, [])]);
  }
  if (inner && tab) {
    out.push(['moved out of a folder onto the tab', () => moveBetween(d(), [inner.id], { tabId: tab.id }, [cellFor(inner)])]);
    out.push(['pasted onto the tab (from inside a folder)', () => pasteSnapshot(d(), [structuredClone(inner)], { tabId: tab.id }, [cellFor(inner)], ids(d0)).dashboard]);
  }
  if (top && tab) {
    const other = d0.tabs[1] ?? tab;
    const at = firstFreeCell(other.items, sizeFor(top).w, sizeFor(top).h);
    out.push(['Move or copy: copied to a tab', () => copyNodes(d(), [top.id], { tabId: other.id }, [at], ids(d0)).dashboard]);
    if (other !== tab) out.push(['Move or copy: moved to another tab', () => moveBetween(d(), [top.id], { tabId: other.id }, [at])]);
    if (rootFolder && rootFolder.id !== top.id) {
      out.push(['Move or copy: copied into a folder', () => copyNodes(d(), [top.id], { tabId: tab.id, folderId: rootFolder.id }, Number.MAX_SAFE_INTEGER, ids(d0)).dashboard]);
    }
    out.push(['pasted onto the tab', () => pasteSnapshot(d(), [structuredClone(top)], { tabId: tab.id }, [cellFor(top)], ids(d0)).dashboard]);
  }
  if (rootTiles.length >= 2 && tab) {
    const [a, b] = rootTiles;
    const target = { ...b.placement!, w: sizeFor(a).w, h: sizeFor(a).h } as GridBox;
    out.push(['dropped onto another tile, the rest pushed aside', () => {
      const push = pushAside(tab.items, new Set([a.id]), target);
      return moveNodes(d(), [a.id], { tabId: tab.id }, [target], push);
    }]);
    out.push(['two tiles merged into a new folder', () => mergeIntoNewFolder(d(), [a.id], b.id, ids(d0)).dashboard]);
  }
  if (rootFolder) out.push(['a folder taken apart (extract)', () => extractFolder(d(), rootFolder.id)]);
  if (rootTiles[0]) {
    const t0 = rootTiles[0];
    out.push(['a tile\'s Size changed', () => {
      const r = sizeTarget(d0, t0.id, 'small');
      if (r.kind === 'invalid') throw new Error(r.reason);
      return withNodeEdit(d(), t0.id, {}, { size: 'small' });
    }]);
  }
  if (inner && inner.kind !== 'folder') out.push(['a tile\'s Size changed inside a folder', () => withNodeEdit(d(), inner.id, {}, { size: 'large' })]);
  return out;
}

describe('the editor\'s own output over every fixture (review #9)', () => {
  it('has fixtures to check', () => {
    expect(fixtureDashboards.length).toBeGreaterThan(6);
    expect(fixtureDashboards.some(([, d]) => allItems(d).some(isFolderItem))).toBe(true);
  });

  it.each(fixtureDashboards)('%s: after each editor action, no key outside the generated types', (_name, d0) => {
    expect(draftShapeProblems(d0)).toEqual([]);
    const actions = editorActions(d0);
    expect(actions.length).toBeGreaterThanOrEqual(d0.tabs.length ? 8 : 2);
    for (const [what, act] of actions) {
      const draft = act();
      expect({ what, keys: draftShapeProblems(draft) }).toEqual({ what, keys: [] });
      expect({ what, keys: saveShapeProblems(savedDashboard(draft)) }).toEqual({ what, keys: [] });
    }
  });

  it.each(fixtureDashboards)('%s: read, edit nothing, save: what is sent is the read less its own fields, byte for byte', (_name, d0) => {
    const read = JSON.stringify(d0);
    const want = JSON.stringify(Object.fromEntries(Object.entries(JSON.parse(read) as Obj).filter(([k]) => !answerOnly.includes(k))));
    expect(JSON.stringify(savedDashboard(structuredClone(d0)))).toBe(want);
  });

  it('every editor action runs on at least one fixture', () => {
    const ran = new Set(fixtureDashboards.flatMap(([, d]) => editorActions(d).map(([what]) => what)));
    expect([...ran].sort()).toEqual([
      'Move or copy: copied into a folder', 'Move or copy: copied to a tab', 'Move or copy: moved to another tab', 'a folder background',
      'a folder opened or closed', 'a folder resized (to the size it has)', 'a folder taken apart (extract)', 'a new folder', 'a new tab',
      'a new tile', 'a tab background', 'a tab duplicated', 'a tab renamed', "a tab's status checks back on", "a tab's status checks stopped", 'a tile or folder deleted', 'a tile or folder duplicated',
      'a tile or folder renamed', "a tile's Size changed", "a tile's Size changed inside a folder", 'dropped onto another tile, the rest pushed aside',
      'moved into a folder', 'moved out of a folder onto the tab', 'pasted onto the tab', 'pasted onto the tab (from inside a folder)',
      'put in a new folder', 'the dashboard background', 'the tabs reordered', 'two tiles merged into a new folder'
    ].sort());
  });

  it('a known key in the wrong place fails', () => {
    const [, d0] = fixtureDashboards.find(([, d]) => allItems(d).some(isFolderItem) && d.tabs[0]?.items.some(isFolderItem))!;
    const d = structuredClone(d0);
    const f = d.tabs[0].items.find(isFolderItem)!;
    const placedInside = { ...structuredClone(f.folder.items[0] ?? d.tabs[0].items[0]), placement: { x: 0, y: 0 } } as TreeItem;
    f.folder.items = [placedInside];
    (f as unknown as { link: unknown }).link = { url: 'https://x.example.com', statusCheck: false };
    delete (f.placement as Partial<GridBox>).w;
    expect(draftShapeProblems(d)).toEqual([
      'dashboard.tabs[0].items[' + d.tabs[0].items.indexOf(f) + '].placement (a folder without its size)',
      'dashboard.tabs[0].items[' + d.tabs[0].items.indexOf(f) + '].link (on a folder)',
      'dashboard.tabs[0].items[' + d.tabs[0].items.indexOf(f) + '].folder.items[0].placement (inside a folder)'
    ]);
  });

  it('the draft check can fail', () => {
    const [, d0] = fixtureDashboards[0];
    expect(draftShapeProblems({ ...structuredClone(d0), slug: 'x' } as never)).toEqual(['dashboard.slug']);
  });
});
