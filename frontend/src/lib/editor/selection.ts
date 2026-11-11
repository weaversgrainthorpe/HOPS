import type { Container, LayoutDashboard, LayoutNode } from '$lib/types/layout';
import { readingOrder } from '$lib/layout/geometry';
import { locate } from './treeOps';

// Pure helpers every multi-select action shares: the order a group is acted on in (reading order),
// and the items it acts on (a ticked folder carries its contents, so an item inside it counts once).

const kids = (c: Container | undefined): LayoutNode[] => (Array.isArray(c?.children) ? c!.children : []);

/**
 * Each item's place in the dashboard's reading order: tab by tab; on a tab its items by rows then
 * columns (readingOrder); a folder right before its contents, which follow in the folder's order.
 */
function readingRanks(d: LayoutDashboard): Map<string, number> {
  const rank = new Map<string, number>();
  const walk = (list: LayoutNode[]) => {
    for (const n of list) {
      if (!n || typeof n.id !== 'string' || rank.has(n.id)) continue;
      rank.set(n.id, rank.size);
      if (n.kind === 'folder') walk(kids(n.content));
    }
  };
  for (const t of d.tabs ?? []) walk(readingOrder(kids(t.root)));
  return rank;
}

/** These ids in reading order (tab order, then the container path). Ids not in `d` are dropped. */
export function inReadingOrder(d: LayoutDashboard, ids: string[]): string[] {
  const rank = readingRanks(d);
  return [...new Set(ids)].filter((id) => rank.has(id)).sort((a, b) => rank.get(a)! - rank.get(b)!);
}

/**
 * These ids minus every item inside one of the selected folders (it goes with its folder), in the
 * order given. Ids not in `d` are dropped.
 */
export function topLevel(d: LayoutDashboard, ids: string[]): string[] {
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
export function selectionTargets(d: LayoutDashboard, ids: string[]): string[] {
  return topLevel(d, inReadingOrder(d, ids));
}

const plural = (n: number, one: string) => `${n} ${n === 1 ? one : `${one}s`}`;

/** "3 tiles and 1 folder", "4 tiles", "1 folder" (nothing counted: ""). */
export function counted(tiles: number, folders: number): string {
  const parts: string[] = [];
  if (tiles > 0) parts.push(plural(tiles, 'tile'));
  if (folders > 0) parts.push(plural(folders, 'folder'));
  return parts.join(' and ');
}

/**
 * These items, as a move's messages name them: "the tile", "the folder", "the 4 tiles", "the 3 tiles
 * and 1 folder" (nothing: "the items").
 */
export function theseItems(nodes: LayoutNode[]): string {
  const folders = nodes.filter((n) => n?.kind === 'folder').length;
  const tiles = nodes.length - folders;
  if (nodes.length === 1) return folders ? 'the folder' : 'the tile';
  return nodes.length === 0 ? 'the items' : `the ${counted(tiles, folders)}`;
}
