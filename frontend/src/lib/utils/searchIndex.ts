import type { TileItem } from '#lib/types/index.ts';
import type { FolderItem, TreeConfig, TreeItem } from '#lib/types/layout.ts';

/** What a search result is. */
export type SearchKind = 'tab' | 'folder' | 'tile';
/** Every kind, in the order the filter chips show them. */
export const SEARCH_KINDS: readonly SearchKind[] = ['tab', 'folder', 'tile'];

/** One searchable thing: a tab, or a tile or a folder anywhere on any tab at any depth. */
export type SearchItem = {
  kind: SearchKind;
  id: string;
  name: string;
  /** Set for tiles. */
  entry?: TileItem;
  dashboardId: string;
  dashboardPath: string;
  dashboardName: string;
  /** For a tab: its own id. */
  tabId: string;
  /** Plain text "Tab › Folder › Sub › Name" (a tab: just its name; rendered as text, never markup). */
  path: string;
  /**
   * Folders to open, outermost first. A tile: every folder enclosing it. A folder: its enclosing
   * folders and itself (so showing it opens it). A tab: none.
   */
  folderIds: string[];
  /** Lower-cased match fields, computed once when the index is built. */
  lname: string;
  lhost: string;
  ldesc: string;
  lurl: string;
};

const SEP = ' › ';

/** "host:port" of a URL, or '' when it isn't a parseable URL. */
export function hostOf(url: string | undefined): string {
  if (!url) return '';
  try {
    return new URL(url).host;
  } catch {
    return '';
  }
}

function fields(name: string, entry?: TileItem) {
  const url = typeof entry?.link?.url === 'string' ? entry.link.url : '';
  return {
    lname: name.toLowerCase(),
    lhost: hostOf(url).toLowerCase(),
    ldesc: (typeof entry?.description === 'string' ? entry.description : '').toLowerCase(),
    lurl: url.toLowerCase()
  };
}

/** Index every tab, tile and folder of the document (one dashboard, or all when none is given). Built once per open. */
export function buildSearchIndex(doc: TreeConfig | null, onlyDashboardId?: string): SearchItem[] {
  if (!doc) return [];
  const out: SearchItem[] = [];
  for (const d of doc.dashboards ?? []) {
    if (onlyDashboardId !== undefined && d.id !== onlyDashboardId) continue;
    if (d.partial === true) continue; // an index entry: its content has not arrived
    for (const t of d.tabs ?? []) {
      if (!t || typeof t !== 'object' || typeof t.id !== 'string') continue;
      const base = { dashboardId: d.id, dashboardPath: d.path, dashboardName: d.name, tabId: t.id };
      // The tab itself, ahead of what it holds (layout order breaks ties).
      const tabName = typeof t.name === 'string' ? t.name : '';
      out.push({ kind: 'tab', id: t.id, name: tabName, ...base, path: tabName, folderIds: [], ...fields(tabName) });
      const walk = (list: TreeItem[] | undefined, chain: FolderItem[]) => {
        const kids = Array.isArray(list) ? list : [];
        for (const n of kids) {
          if (!n || typeof n !== 'object') continue;
          if (n.kind === 'folder' && typeof n.id === 'string') {
            const here = [...chain, n];
            const name = typeof n.name === 'string' ? n.name : '';
            out.push({
              kind: 'folder', id: n.id, name, ...base,
              path: [t.name, ...here.map((f) => f.name)].join(SEP),
              folderIds: here.map((f) => f.id),
              ...fields(name)
            });
            walk(n.folder?.items, here);
          } else if (n.kind !== 'folder' && typeof n.id === 'string') {
            const name = typeof n.name === 'string' ? n.name : '';
            out.push({
              kind: 'tile', id: n.id, name, entry: n, ...base,
              path: [t.name, ...chain.map((f) => f.name), name].join(SEP),
              folderIds: chain.map((f) => f.id),
              ...fields(name, n)
            });
          }
        }
      };
      walk(t.items, []);
    }
  }
  return out;
}

/** Lower is better; -1 = no match. */
function score(r: SearchItem, q: string): number {
  if (r.lname === q) return 0;
  if (r.lname.startsWith(q)) return 1;
  if (r.lname.includes(q)) return 2;
  if (r.lhost.includes(q)) return 3;
  if (r.ldesc.includes(q)) return 4;
  if (r.lurl.includes(q)) return 5;
  return -1;
}

/**
 * Tie-break for a search across every dashboard started from one of them: among matches of equal
 * quality, that dashboard's come first, then each other dashboard's in `order` (display order, by id).
 */
export type DashboardGrouping = { first: string; order: string[] };

/** Matches of each kind, counted before the type filter applies. */
export type KindCounts = Record<SearchKind, number>;
const noCounts = (): KindCounts => ({ tab: 0, folder: 0, tile: 0 });

/**
 * Matches best first (stable within a rank, so layout order breaks ties), at most `cap`, and how
 * many matched in all — so a capped list can say it is capped. With `group`, best matches still
 * come first; among equal matches the current dashboard leads, then dashboard order (see
 * DashboardGrouping), then layout order. `kinds` (the type filter chips) keeps only those kinds:
 * `total` counts the kept matches, `counts` every match by kind (so a chip that is off can still
 * say how many it would show).
 */
export function rankSearch(
  index: SearchItem[],
  query: string,
  cap: number,
  group?: DashboardGrouping,
  kinds?: ReadonlySet<SearchKind>
): { items: SearchItem[]; total: number; counts: KindCounts } {
  const q = query.trim().toLowerCase();
  const counts = noCounts();
  if (!q) return { items: [], total: 0, counts };
  const pos = new Map<string, number>();
  if (group) group.order.forEach((id, i) => pos.set(id, i));
  const groupOf = (r: SearchItem): number =>
    !group ? 0 : r.dashboardId === group.first ? -1 : (pos.get(r.dashboardId) ?? Number.MAX_SAFE_INTEGER);
  // [score, current dashboard first then dashboard order, layout order]
  const hits: Array<[number, number, number, SearchItem]> = [];
  for (let i = 0; i < index.length; i++) {
    const s = score(index[i], q);
    if (s < 0) continue;
    counts[index[i].kind]++;
    if (!kinds || kinds.has(index[i].kind)) hits.push([s, groupOf(index[i]), i, index[i]]);
  }
  hits.sort((a, b) => a[0] - b[0] || a[1] - b[1] || a[2] - b[2]);
  return { items: hits.slice(0, cap).map((h) => h[3]), total: hits.length, counts };
}
