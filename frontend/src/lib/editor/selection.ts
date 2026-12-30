import type { FolderPart, TreeDashboard, TreeItem } from '#lib/types/layout.ts';
import { readingOrder } from '#lib/layout/geometry.ts';
import { locate } from './treeOps';
import { countWords, formatCount } from '#lib/utils/formatCount.ts';
import { named } from '#lib/utils/untitled.ts';

// Pure helpers every multi-select action shares: the order a group is acted on in (reading order),
// and the items it acts on (a ticked folder carries its contents, so an item inside it counts once).

const kids = (f: FolderPart | undefined): TreeItem[] => (Array.isArray(f?.items) ? f!.items : []);

/**
 * Each item's place in the dashboard's reading order: tab by tab; on a tab its items by rows then
 * columns (readingOrder); a folder right before its contents, which follow in the folder's order.
 */
function readingRanks(d: TreeDashboard): Map<string, number> {
  const rank = new Map<string, number>();
  const walk = (list: TreeItem[]) => {
    for (const n of list) {
      if (!n || typeof n.id !== 'string' || rank.has(n.id)) continue;
      rank.set(n.id, rank.size);
      if (n.kind === 'folder') walk(kids(n.folder));
    }
  };
  for (const t of d.tabs ?? []) walk(readingOrder((t.items ?? [])));
  return rank;
}

/** These ids in reading order (tab order, then the container path). Ids not in `d` are dropped. */
export function inReadingOrder(d: TreeDashboard, ids: string[]): string[] {
  const rank = readingRanks(d);
  return [...new Set(ids)].filter((id) => rank.has(id)).sort((a, b) => rank.get(a)! - rank.get(b)!);
}

/**
 * These ids minus every item inside one of the selected folders (it goes with its folder), in the
 * order given. Ids not in `d` are dropped.
 */
export function topLevel(d: TreeDashboard, ids: string[]): string[] {
  const set = new Set(ids);
  const seen = new Set<string>();
  return ids.filter((id) => {
    if (seen.has(id)) return false;
    seen.add(id);
    const loc = locate(d, id);
    return !!loc && !loc.folderChain.some((f) => set.has(f));
  });
}

/** What a multi-select action acts on: the top-level items, in reading order. */
export function selectionTargets(d: TreeDashboard, ids: string[]): string[] {
  return topLevel(d, inReadingOrder(d, ids));
}

/**
 * The tiles an action on tiles reaches (pure): each ticked tile, and every tile inside a ticked
 * folder, at any depth (a ticked folder carries everything inside it), each once, in reading order.
 * `folders`: how many folders were passed through (the ticked ones and every folder inside them);
 * `emptyFolders`: how many ticked folders hold no tile at any depth. Ids not in `d` are dropped.
 */
export function tilesReached(d: TreeDashboard, ids: string[]): { tiles: string[]; folders: number; emptyFolders: number } {
  const found: string[] = [];
  let folders = 0;
  let emptyFolders = 0;
  const walk = (list: TreeItem[]): number => {
    let n = 0;
    for (const c of list) {
      if (!c || typeof c.id !== 'string') continue;
      if (c.kind === 'folder') {
        folders++;
        n += walk(kids(c.folder));
      } else {
        found.push(c.id);
        n++;
      }
    }
    return n;
  };
  for (const id of selectionTargets(d, ids)) {
    const node = findNode(d, id);
    if (!node) continue;
    if (node.kind === 'folder') {
      folders++;
      if (walk(kids(node.folder)) === 0) emptyFolders++;
    } else found.push(id);
  }
  return { tiles: inReadingOrder(d, found), folders, emptyFolders };
}

function findNode(d: TreeDashboard, id: string): TreeItem | undefined {
  let hit: TreeItem | undefined;
  const walk = (list: TreeItem[]) => {
    for (const n of list) {
      if (hit) return;
      if (!n) continue;
      if (n.id === id) hit = n;
      else if (n.kind === 'folder') walk(kids(n.folder));
    }
  };
  for (const t of d.tabs ?? []) walk((t.items ?? []));
  return hit;
}


/** Every tile and folder inside these folders, at any depth (pure). */
export function heldBy(folders: TreeItem[]): { tiles: number; folders: number } {
  let tiles = 0;
  let subs = 0;
  const walk = (list: TreeItem[]) => {
    for (const n of list) {
      if (!n) continue;
      if (n.kind === 'folder') {
        subs++;
        walk(kids(n.folder));
      } else tiles++;
    }
  };
  for (const f of folders) if (f?.kind === 'folder') walk(kids(f.folder));
  return { tiles, folders: subs };
}

/** "3 tiles and 1 folder", "4 tiles", "1 folder" (nothing counted: ""). */
export function counted(tiles: number, folders: number): string {
  const parts: string[] = [];
  if (tiles > 0) parts.push(countWords(tiles, 'tile'));
  if (folders > 0) parts.push(countWords(folders, 'folder'));
  return parts.join(' and ');
}

/**
 * These items, as a move's messages name them: "the tile", "the folder", "the 4 tiles", "the 3 tiles
 * and 1 folder" (nothing: "the tiles and folders").
 */
export function theseItems(nodes: TreeItem[]): string {
  const folders = nodes.filter((n) => n?.kind === 'folder').length;
  const tiles = nodes.length - folders;
  if (nodes.length === 1) return folders ? 'the folder' : 'the tile';
  return nodes.length === 0 ? 'the tiles and folders' : `the ${counted(tiles, folders)}`;
}

/**
 * The ids' tiles and folders counted ("2 tiles and a folder" as counted() says it), from the
 * dashboard d; when some are no longer there, "<n> tiles and folders" (never "items").
 */
export function countedIds(d: TreeDashboard | null | undefined, ids: string[]): string {
  const nodes = d ? ids.map((id) => findNode(d, id)).filter((n): n is TreeItem => !!n) : [];
  if (nodes.length !== ids.length || nodes.length === 0) return `${formatCount(ids.length)} tiles and folders`;
  const folders = nodes.filter((n) => n.kind === 'folder').length;
  return counted(nodes.length - folders, folders);
}

/**
 * What the ticked row says is ticked (Task 130 part B; format ruled 2026-11-22 for option (a)): the TOTAL first, equal to
 * the ticks you can see, then what they are: "3 ticked: 3 tiles", "3 ticked: 2 tiles and 1 folder". Exactly one ticked
 * folder is named, with what it holds: "1 ticked: Services (and the 2 tiles in it)", "3 ticked: 2 tiles and Services
 * (and what's in it)"; several: "and 2 folders (and what's in them)". What is inside a ticked folder is never counted on
 * its own (it shows no tick either). The nouns are Delete's label's (counted). Ids not in `d`: "<n> ticked" alone.
 */
export function tickedParts(d: TreeDashboard, ids: string[]): { total: string; what: string } {
  const top = selectionTargets(d, ids);
  const total = `${formatCount(top.length)} ticked`;
  const nodes = top.map((id) => findNode(d, id)).filter((n): n is TreeItem => !!n);
  if (nodes.length !== top.length || nodes.length === 0) return { total, what: '' };
  const folders = nodes.filter((n) => n.kind === 'folder');
  const tiles = nodes.length - folders.length;
  if (folders.length === 0) return { total, what: counted(tiles, 0) };
  const held = heldBy(folders);
  const many = folders.length > 1;
  const inside = held.folders > 0 || (many && held.tiles > 0)
    ? ` (and what's in ${many ? 'them' : 'it'})`
    : held.tiles > 0 ? ` (and the ${countWords(held.tiles, 'tile')} in it)` : '';
  const folderWords = many ? countWords(folders.length, 'folder') : named(folders[0].name);
  return { total, what: `${tiles > 0 ? `${counted(tiles, 0)} and ` : ''}${folderWords}${inside}` };
}

/** Ticked tabs, as the ticked row says it: "1 ticked: 1 tab", "2 ticked: 2 tabs". */
export function tabsTickedParts(n: number): { total: string; what: string } {
  return { total: `${formatCount(n)} ticked`, what: countWords(n, 'tab') };
}

/** The ticked tabs, as a menu names them: "the 1 ticked tab", "the 2 ticked tabs" (the same noun rule as countWords). */
export function theTickedTabs(n: number): string {
  return `the ${formatCount(n)} ticked ${n === 1 ? 'tab' : 'tabs'}`;
}
