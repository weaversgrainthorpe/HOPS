import { describe, it, expect } from 'vitest';
import cases from '../../../../backend/internal/api/testdata/read_cases.generated.json';
import type { Background, Dashboard, DashSettings, Folder, Header, Item, Link, MaxTiles, Note, Placement, Script, Tab } from '$lib/generated/wire';
import type { Background as TodaysBackground, DashboardSettings } from '$lib/types';
import type { FolderItem, FolderPart, TreeDashboard, TreeItem, TreeTab, GridBox as TodaysPlacement, TileItem } from '$lib/types/layout';
import { isFolderItem } from '$lib/types/views';
import { blankFolder, blankTile } from '$lib/editor/editorActions';
import { addTab, deleteNodes, duplicateNode, duplicateTab, groupIntoNewFolder, reorderTabs, resizeNode, setFolderOpen, updateTab } from '$lib/editor/treeOps';
import { insertNew, sizeFor, withNodeEdit, withOwnerBackground } from '$lib/editor/editorActions';
import { WIRE_DASHBOARD_ANSWER_ONLY } from '$lib/generated/wire';
import { savedDashboard } from '$lib/utils/api';

// Every field a save sends is one the server knows (replaces known_fields.json and its test, data rework phase
// 3.2; owner approval needed for the guard change). Since 3.2a a save is the design §4.1 tree, whose types are
// GENERATED from the server's Go model ($lib/generated/wire, R28), and the server refuses any other field by name
// (backend/internal/api/dashboards_tables.go, decodeWireDashboard). So:
//   - each `Required<…>` below has EVERY field of its generated type: a field the Go model gains or loses fails
//     svelte-check here, so these key lists are the server's, never typed out by hand;
//   - every field the editor writes (every field of today's types, and what blankTile, blankFolder and addTab
//     make), turned into the tree by the save adapter, uses only those keys.

type Obj = Record<string, unknown>;

const placement: Required<Placement> = { x: 0, y: 0, w: 4, h: 4 };
const maxTiles: Required<MaxTiles> = { cols: 4, rows: 3 };
const background: Required<Background> = {
  kind: 'slideshow', color: '#000', picture: 'preset:a.jpg', images: ['preset:a.jpg'], opacity: 1, fit: 'cover', overlayOpacity: 0.5,
  overlayBlur: 2, interval: 30, transition: 'crossfade', transitionDuration: 1
};
const link: Required<Link> = { url: 'https://a.example.com', awayUrl: 'https://b.example.com', openMode: 'newtab', statusCheck: true,
  timeoutSeconds: 5, mustContain: 'ok', upCodes: [{ from: 200, to: 299 }] };
const note: Required<Note> = { shape: 'pinned', pin: 'round', pinColor: '#123456', pinMetal: 'brass', notePinAt: 'left', noteDroop: true,
  tape: 'corners', noteTail: 'left', noteFold: 'right' };
const script: Required<Script> = { computer: 'h1', action: 'backup', showOutput: true, whenClicked: 'run', stopAfterMinutes: 5, signedInOnly: true };
const folder: Required<Folder> = { open: true, contentSize: 'small', itemSizing: 'own', maxTiles, shape: 'rounded', tabPosition: 'left',
  minimisedIcon: 'own', showTitle: true, stopsStatusChecks: false, background, items: [] };
const item: Required<Item> = { id: 'i', kind: 'link', placement, size: 'small', name: 'n', description: 'd', icon: 'mdi:home',
  iconBgColor: '#000', color: '#000', opacity: 1, textOpacity: 1, iconOpacity: 1, textColor: 'auto', folder, link, note, script };
const tab: Required<Tab> = { id: 't', name: 'n', icon: 'mdi:home', iconBgColor: '#000', color: '#000', opacity: 1, textOpacity: 1,
  iconOpacity: 1, textColor: 'auto', stopsStatusChecks: false, background, items: [] };
const header: Required<Header> = { left: 'own', leftText: 'l', title: 'own', titleText: 't' };
const settings: Required<DashSettings> = { statusChecksEnabled: false, statusCheckIntervalMinutes: 1, statusCheckTimeoutSeconds: 1,
  editIdleTimeoutMinutes: 1, animatedFolderBackgrounds: true };
const dashboard: Required<Dashboard> = { id: 'd', name: 'n', path: '/d', position: 0, revision: 1, adminOnly: false, newItemSize: 'small',
  header, settings, background, tabs: [] };
const known: Record<string, string[]> = {
  dashboard: Object.keys(dashboard), header: Object.keys(header), settings: Object.keys(settings), background: Object.keys(background),
  tab: Object.keys(tab), item: Object.keys(item), placement: Object.keys(placement), folder: Object.keys(folder),
  maxTiles: Object.keys(maxTiles), link: Object.keys(link), upCode: ['from', 'to'], note: Object.keys(note), script: Object.keys(script)
};

/** Every key of tree (the wire form) not in its generated type, by where it is. */
function unknownKeys(level: string, o: unknown, at = level): string[] {
  if (!o || typeof o !== 'object') return [];
  if (Array.isArray(o)) return o.flatMap((x, i) => unknownKeys(level, x, `${at}[${i}]`));
  const out: string[] = [];
  for (const [k, v] of Object.entries(o as Obj)) {
    if (!known[level].includes(k)) out.push(`${at}.${k}`);
    const sub = { header: 'header', settings: 'settings', background: 'background', tabs: 'tab', items: 'item', placement: 'placement',
      folder: 'folder', maxTiles: 'maxTiles', link: 'link', upCodes: 'upCode', note: 'note', script: 'script' }[k];
    if (sub) out.push(...unknownKeys(sub, v, `${at}.${k}`));
  }
  return out;
}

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
// partial and signedOutView: per-request marks, never sent in a save (saveDashboardV3 refuses either).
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
// released form, the Sample and a 3.2 development build). The draft is the read as received plus the editor's
// changes: it may hold the read's own fields (WIRE_DASHBOARD_ANSWER_ONLY) and nothing else outside the generated
// types; what a save sends holds no key outside them at all.
const fixtureDashboards: [string, TreeDashboard][] = (cases as { fixture: string; wire: unknown[] }[]).flatMap((c) =>
  (c.wire as TreeDashboard[]).map((d): [string, TreeDashboard] => [`${c.fixture} ${d.id}`, d]));
const answerOnly: readonly string[] = WIRE_DASHBOARD_ANSWER_ONLY;

/** Keys of a draft outside the generated types: the read's own fields are allowed at the top. */
function draftUnknownKeys(d: TreeDashboard): string[] {
  const top = Object.fromEntries(Object.entries(JSON.parse(JSON.stringify(d)) as Obj).filter(([k]) => !answerOnly.includes(k)));
  return unknownKeys('dashboard', top);
}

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
      ['a new tile', () => insertNew(d(), { ...blankTile(d0), id: 'new-tile', name: 'New', link: { url: 'https://new.example.com' } } as TileItem, { tabId: tab.id })],
      ['a new folder', () => insertNew(d(), { ...blankFolder(d0), id: 'new-folder', name: 'New' }, { tabId: tab.id })],
      ['a tab renamed', () => updateTab(d(), tab.id, { name: 'Renamed' })],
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
      ['a folder background', () => withOwnerBackground(d(), { kind: 'folder', id: folder.id }, { kind: 'colour', color: '#abcdef' })]
    );
  }
  return out;
}

describe('the editor\'s own output over every fixture (review #9)', () => {
  it('has fixtures to check', () => {
    expect(fixtureDashboards.length).toBeGreaterThan(6);
    expect(fixtureDashboards.some(([, d]) => allItems(d).some(isFolderItem))).toBe(true);
  });

  it.each(fixtureDashboards)('%s: after each editor action, no key outside the generated types', (_name, d0) => {
    expect(draftUnknownKeys(d0)).toEqual([]);
    const actions = editorActions(d0);
    expect(actions.length).toBeGreaterThanOrEqual(d0.tabs.length ? 8 : 2);
    for (const [what, act] of actions) {
      const draft = act();
      expect({ what, keys: draftUnknownKeys(draft) }).toEqual({ what, keys: [] });
      expect({ what, keys: unknownKeys('dashboard', JSON.parse(JSON.stringify(savedDashboard(draft)))) }).toEqual({ what, keys: [] });
    }
  });

  it.each(fixtureDashboards)('%s: read, edit nothing, save: what is sent is the read less its own fields, byte for byte', (_name, d0) => {
    const read = JSON.stringify(d0);
    const want = JSON.stringify(Object.fromEntries(Object.entries(JSON.parse(read) as Obj).filter(([k]) => !answerOnly.includes(k))));
    expect(JSON.stringify(savedDashboard(structuredClone(d0)))).toBe(want);
  });

  it('the draft check can fail', () => {
    const [, d0] = fixtureDashboards[0];
    expect(draftUnknownKeys({ ...structuredClone(d0), slug: 'x' } as never)).toEqual(['dashboard.slug']);
  });
});
