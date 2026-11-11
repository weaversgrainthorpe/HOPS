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
