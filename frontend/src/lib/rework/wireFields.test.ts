import { describe, it, expect } from 'vitest';
import type { Background, Dashboard, DashSettings, Folder, Header, Item, Link, MaxTiles, Note, Placement, Script, Tab } from '$lib/generated/wire';
import type { Background as TodaysBackground, DashboardSettings, HeaderConfig, StatusCheck } from '$lib/types';
import type { Container, FolderNode, LayoutDashboard, LayoutTab, Placement as TodaysPlacement, TileNode } from '$lib/types/layout';
import { blankFolder, blankTile } from '$lib/editor/editorActions';
import { addTab } from '$lib/editor/treeOps';
import { dashboardToWire } from './fromWire';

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
const header: Required<Header> = { leftText: 'l', title: 'own', titleText: 't' };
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
const todaysPlacement: Required<TodaysPlacement> = { x: 0, y: 0, w: 4, h: 4, z: 1 };
const todaysBackground: Required<TodaysBackground> = {
  type: 'slideshow', inherit: false, opacity: 1, value: '/presets/a.jpg', images: ['/presets/a.jpg'], interval: 30, fit: 'cover',
  transition: 'crossfade', transitionDuration: 1, overlayOpacity: 0.7, overlayBlur: 10
};
const statusCheck: Required<StatusCheck> = { type: 'http', enabled: true, interval: 60, timeoutSeconds: 10, upCodes: '200-299', mustContain: 'ok' };
const todaysHeader: Required<HeaderConfig> = { leftText: 'l', centerTitle: 'c', showLeft: true, showCenter: true };
const todaysSettings: Required<DashboardSettings> = { statusChecksEnabled: false, statusCheckIntervalMinutes: 5, statusCheckTimeoutSeconds: 5,
  editIdleTimeoutMinutes: 5, animatedFolderBackgrounds: true };
const tile = (type: NonNullable<TileNode['type']>): Required<TileNode> => ({
  kind: 'tile', id: `t-${type}`, type, name: 'n', url: 'https://example.com', awayUrl: 'https://example.net', icon: 'mdi:home', iconUrl: '',
  description: '', openMode: 'newtab', statusCheck, size: 'medium', color: '#000', opacity: 1, textOpacity: 1, iconOpacity: 1, noIcon: false,
  shape: 'pinned', pin: 'round', pinColor: '#3b82f6', pinMetal: 'silver', tape: 'corners', noteTail: 'centre', notePinAt: 'right',
  noteDroop: true, noteFold: 'left', computer: 'h1', action: 'backup', showOutput: true, whenClicked: 'run', stopAfterMinutes: 60,
  signedInOnly: false, iconBgColor: '#000', textColor: 'auto', order: 0, showStatus: true, placement: todaysPlacement
});
const container: Required<Container> = { columns: 48, children: [] };
const todaysFolder: Required<FolderNode> = {
  kind: 'folder', id: 'f', name: 'n', description: '', icon: 'mdi:home', iconUrl: '', iconBgColor: '#000', color: '#000', opacity: 1,
  textOpacity: 1, iconOpacity: 1, textColor: 'auto', display: 'expanded', size: 'medium', contentSize: 'medium', shape: 'rounded',
  tabPosition: 'left', minimisedIcon: 'contents9', itemSizing: 'one', maxTiles: { cols: 4, rows: 3 }, showTitle: true,
  background: todaysBackground, placement: todaysPlacement, stopsStatusChecks: true,
  content: { columns: 48, children: [{ ...tile('link'), placement: undefined }, blankTile() as unknown as Obj] as never }
};
const todaysTab: Required<LayoutTab> = { id: 't', name: 'n', background: todaysBackground, stopsStatusChecks: true,
  root: { ...container, children: [tile('link'), tile('note'), tile('sshScript'), todaysFolder, blankFolder()] as never } };
// partial and signedOutView: per-request marks, never sent in a save (saveDashboardV3 refuses either).
const todaysDashboard: Omit<Required<LayoutDashboard>, 'partial' | 'signedOutView'> = {
  id: 'd', name: 'n', path: '/d', position: 0, revision: 1, adminOnly: true, background: todaysBackground, newItemSize: 'large', display: {},
  tabs: [todaysTab]
};

describe('every field a save sends is one the server knows (the generated wire types)', () => {
  it('the editor\'s every field, as the save adapter sends it', () => {
    const d = { ...todaysDashboard, header: todaysHeader, settings: todaysSettings } as unknown as Obj;
    const { dashboard: tree } = dashboardToWire(d);
    expect(unknownKeys('dashboard', JSON.parse(JSON.stringify(tree)))).toEqual([]);
    // The proof can see what it vouches for: every level is in the tree it checked.
    const text = JSON.stringify(tree);
    for (const k of ['"header"', '"settings"', '"background"', '"placement"', '"folder"', '"maxTiles"', '"link"', '"upCodes"', '"note"', '"script"']) {
      expect(text).toContain(k);
    }
  });

  it('a new tab, as the editor makes it', () => {
    const d = addTab({ id: 'd', name: 'n', path: '/d', position: 0, revision: 1, tabs: [] }, 'Tab').dashboard as unknown as Obj;
    expect(unknownKeys('dashboard', JSON.parse(JSON.stringify(dashboardToWire(d).dashboard)))).toEqual([]);
  });

  it('fails on a field the server doesn\'t know (the check can fail)', () => {
    expect(unknownKeys('dashboard', { id: 'd', tabs: [{ id: 't', items: [{ id: 'i', order: 0, link: { showStatus: false } }] }] }))
      .toEqual(['dashboard.tabs[0].items[0].order', 'dashboard.tabs[0].items[0].link.showStatus']);
  });
});
