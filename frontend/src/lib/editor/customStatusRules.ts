/**
 * Tiles with their own status rules (timeout, counts-as-up codes, page-must-contain text), at any
 * depth, across the dashboards. Pure. Lists a tile whatever its gates say: only the tile's own
 * setting (checkIsOn) is reported; dashboard, tab, folder and global gates are not evaluated here.
 */
import type { LayoutDashboard, LayoutNode } from '$lib/types/layout';
import { isCheckableTile, tileSetting } from './statusChecks';
import { upCodesText } from './upCodes';

export interface CustomRulesRow {
  key: string;            // `${dashboardId}:${tileId}`; unique
  dashboardId: string;
  tileId: string;
  tabId: string;
  /** Folder ids from the outermost to the tile's own. */
  folderIds: string[];
  /** Names from the tab down to the tile: tab, folders..., tile. */
  path: string[];
  timeoutSeconds?: number;
  upCodes?: string;
  mustContain?: string;
  checkIsOn: boolean;
}

const kids = (c: unknown): LayoutNode[] => {
  const ch = (c as { children?: unknown } | null | undefined)?.children;
  return Array.isArray(ch) ? (ch as LayoutNode[]) : [];
};
const nameOf = (n: { name?: unknown }): string => (typeof n.name === 'string' ? n.name : '');

export function findCustomRules(dashboards: LayoutDashboard[]): CustomRulesRow[] {
  const rows: CustomRulesRow[] = [];
  for (const d of dashboards) {
    const visit = (list: LayoutNode[], tabId: string, folderIds: string[], path: string[]) => {
      for (const n of list) {
        if (!n || typeof n !== 'object') continue;
        const p = [...path, nameOf(n)];
        if (n.kind === 'folder') {
          visit(kids(n.content), tabId, [...folderIds, n.id], p);
          continue;
        }
        if (!isCheckableTile(n) || !n.link) continue;
        const { timeoutSeconds, upCodes, mustContain } = n.link;
        const row: CustomRulesRow = {
          key: `${d.id}:${n.id}`, dashboardId: d.id, tileId: n.id, tabId, folderIds, path: p,
          checkIsOn: tileSetting(n) === 'on'
        };
        if (typeof timeoutSeconds === 'number' && timeoutSeconds > 0) row.timeoutSeconds = timeoutSeconds;
        if (upCodes?.length) row.upCodes = upCodesText(upCodes);
        if (typeof mustContain === 'string' && mustContain !== '') row.mustContain = mustContain;
        if (row.timeoutSeconds === undefined && row.upCodes === undefined && row.mustContain === undefined) continue;
        rows.push(row);
      }
    };
    for (const tab of Array.isArray(d.tabs) ? d.tabs : []) visit((tab.items ?? []), tab.id, [], [nameOf(tab)]);
  }
  return rows;
}
