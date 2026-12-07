/**
 * The SSH script tiles that run on a helper computer (their `computer` is its id), across every
 * stored dashboard, in dashboard, tab and reading order: what Remove from HOPS lists before it asks.
 * Each has its path (dashboard › tab › folders › tile) and where Locate goes. Pure.
 */
import type { FolderItem, ConfigDashboard, TreeDashboard, TreeItem } from '$lib/types/layout';
import type { Place } from '$lib/components/shared/PlacesList.svelte';
import { named } from '$lib/utils/untitled';

const str = (n: unknown): string => (typeof n === 'string' ? n : '');

const kids = (f: unknown): TreeItem[] => {
  const ch = (f as { items?: unknown } | null | undefined)?.items;
  return Array.isArray(ch) ? (ch as TreeItem[]) : [];
};

export function tilesUsingComputer(dashboards: readonly ConfigDashboard[], computerId: string): Place[] {
  const out: Place[] = [];
  for (const d of dashboards) {
    const dashName = named(str(d.name));
    for (const tab of Array.isArray(d.tabs) ? d.tabs : []) {
      const visit = (list: TreeItem[], folders: FolderItem[]) => {
        for (const n of list) {
          if (!n || typeof n !== 'object') continue;
          if (n.kind === 'folder') {
            visit(kids(n.folder), [...folders, n]);
            continue;
          }
          const t = n as { kind?: unknown; script?: { computer?: unknown }; name?: unknown; id: string };
          if (t.kind !== 'script' || t.script?.computer !== computerId) continue;
          const path = [dashName, named(str(tab.name)), ...folders.map((f) => named(str(f.name))), named(str(t.name))];
          out.push({
            key: `${d.id}:${t.id}`,
            label: path.join(' › '),
            locate: {
              kind: 'tile', id: t.id, dashboardId: d.id, dashboardPath: d.path, dashboardName: d.name,
              tabId: tab.id, folderIds: folders.map((f) => f.id)
            }
          });
        }
      };
      visit((tab.items ?? []), []);
    }
  }
  return out;
}
