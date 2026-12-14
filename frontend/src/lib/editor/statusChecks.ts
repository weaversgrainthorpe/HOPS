/**
 * Status checks: the server's gates, so the dialogs can say what a setting does while it is still a
 * draft. Which tiles are checked is decided by the server (store.CheckedTiles runs every case of
 * backend/internal/store/testdata/status_checks_cases.json, and so does this file's test);
 * the dialogs show its answers.
 *
 * Only link tiles are checked. A tile is On (its link's statusCheck true) or Off.
 * Everything above a tile is a gate, Enabled or Disabled: the global setting, the dashboard, the
 * tab, then its folders (outermost first). A tile is checked when it is On and every gate on its
 * path is Enabled. A tab or folder with stopsStatusChecks is Disabled (decision 7); the dashboard's own
 * gate is its settings.statusChecksEnabled false. (Since phase 3.10 the server reads the tables, whose
 * gates are typed, so its status answers never name source "invalid"; disabledTooltip still has words for it.)
 */
import type { FolderItem, ConfigDashboard, TreeDashboard, TreeItem, TreeTab } from '$lib/types/layout';
import type { ContainerRef } from './treeOps';
import { locate } from './treeOps';
import { UNTITLED } from '$lib/utils/untitled';

export type CheckSource = 'global' | 'dashboard' | 'tab' | 'folder' | 'tile' | 'invalid';
export type GateLevel = 'global' | 'dashboard' | 'tab' | 'folder';

export interface Resolution {
  on: boolean;
  /** Checked: "tile". Not checked: "tile" (the tile is Off), the outermost Disabled gate, or "invalid". */
  source: CheckSource;
  /** The deciding level's id; "" for the global setting. */
  sourceId: string;
}

/** The two gates above every tab: the global setting and the dashboard's own. */
export interface DashboardBase {
  dashboardId: string;
  /** The global setting status.checks_enabled. */
  global: boolean;
  /** The dashboard's own gate: false only when its settings.statusChecksEnabled is false. */
  dashboard: boolean;
}

export type TileSetting = 'on' | 'off';
export type GateSetting = 'enabled' | 'disabled' | 'invalid';

type Level = { id?: unknown; stopsStatusChecks?: boolean };
/** A folder as a gate: its own part says whether it stops the checks below it. */
type FolderLevel = { id?: unknown; folder?: { stopsStatusChecks?: boolean } };

/** The dashboard's own gate as Edit dashboard › Settings reads it: false is Disabled; true, null and absent are Enabled. */
export function gateSetting(v: unknown): GateSetting {
  if (v === undefined || v === null || v === true) return 'enabled';
  if (v === false) return 'disabled';
  return 'invalid';
}

/** A tile's own setting: its link's statusCheck true is On; anything else (false, no link part) is Off. */
export function tileSetting(tile: { link?: { statusCheck?: boolean } }): TileSetting {
  return tile.link?.statusCheck === true ? 'on' : 'off';
}

/**
 * The two top gates from GET /api/dashboards/{id}/settings (the dashboard's stored override) and
 * the global setting. Only a stored false disables the dashboard; a wrong type there is ignored,
 * as the backend's Resolve ignores it.
 */
export function dashboardBase(dashboardId: string, override: unknown, global: boolean): DashboardBase {
  return { dashboardId, global, dashboard: override !== false };
}

const idOf = (o: Level | FolderLevel | null | undefined): string => (typeof o?.id === 'string' ? o.id : '');

/** What stops the checks below a level. `more` counts the other Disabled gates on the path. */
export interface Block {
  source: GateLevel;
  sourceId: string;
  more: number;
}

/**
 * The gates above a level: null when they are all Enabled (the level is allowed), a Block when one
 * stops it, or undefined when the answer needs `base` and it is not known yet — never a guess.
 * `skipDashboard` leaves the dashboard gate out (the dashboard's own dialog asks what is above it).
 * With tileSetting, twin of the server's store.CheckedTiles gates (backend/internal/store/status_tiles.go);
 * shared cases: backend/internal/store/testdata/status_checks_cases.json.
 */
export function gatesAbove(
  base: DashboardBase | null,
  tab: Level | null,
  folders: FolderLevel[],
  skipDashboard = false
): Block | null | undefined {
  if (!base) return undefined;
  const closed: { source: GateLevel; sourceId: string }[] = [];
  if (!base.global) closed.push({ source: 'global', sourceId: '' });
  if (!skipDashboard && !base.dashboard) closed.push({ source: 'dashboard', sourceId: base.dashboardId });
  if (tab?.stopsStatusChecks === true) closed.push({ source: 'tab', sourceId: idOf(tab) });
  for (const f of folders) {
    if (f.folder?.stopsStatusChecks === true) closed.push({ source: 'folder', sourceId: idOf(f) });
  }
  return closed.length ? { ...closed[0], more: closed.length - 1 } : null;
}

/**
 * True when the checker could ever probe this tile: a link tile with an address; anything else (a note, a script
 * tile, a link with no address) is skipped whatever its setting says. Twin of the server's store.Checkable
 * (backend/internal/store/check_links.go); shared cases: backend/internal/store/testdata/checkable_tile_cases.json.
 */
export function isCheckableTile(tile: { kind?: unknown; link?: { url?: unknown } } | null | undefined): boolean {
  if (!tile || typeof tile !== 'object' || tile.kind !== 'link') return false;
  const url = tile.link?.url;
  return typeof url === 'string' && url !== '';
}

/** True when the tile's own setting could let it be checked (so its status is worth asking for). */
export function tileMayBeChecked(tile: { link?: { statusCheck?: boolean } }): boolean {
  return tileSetting(tile) === 'on';
}

// ------------------------------------------------------------------ names

const kids = (f: unknown): TreeItem[] => {
  const ch = (f as { items?: unknown } | null | undefined)?.items;
  return Array.isArray(ch) ? (ch as TreeItem[]) : [];
};

const label = (n: { name?: unknown }) => (typeof n.name === 'string' && n.name.trim() ? n.name : undefined);

function nameIn(dashboards: readonly ConfigDashboard[], id: string): string | undefined {
  const walk = (list: TreeItem[]): string | undefined => {
    for (const n of list) {
      if (!n || typeof n !== 'object') continue;
      if (n.id === id) return label(n) ?? UNTITLED;
      if (n.kind === 'folder') {
        const r = walk(kids(n.folder));
        if (r) return r;
      }
    }
    return undefined;
  };
  for (const d of dashboards) {
    if (d.id === id) return label(d) ?? 'this dashboard';
    for (const t of Array.isArray(d.tabs) ? d.tabs : []) {
      if (t.id === id) return label(t) ?? UNTITLED;
      const r = walk((t.items ?? []));
      if (r) return r;
    }
  }
  return undefined;
}

/** The name of the level a status response names ("Settings" for the global setting). */
export function levelNameIn(dashboards: TreeDashboard[], source: CheckSource | string, sourceId: string): string {
  if (source === 'global') return 'Settings';
  // Never the id: a level that is no longer there is said so.
  return nameIn(dashboards, sourceId) ?? `a ${source === 'invalid' ? 'tile or folder' : source} that is no longer on this dashboard`;
}

/**
 * Where a gate is, as the sentences say it: "in Settings › Global settings", or "for <level> <name>"
 * (a nameless one reads "for folder Untitled").
 */
export function gatePlace(source: GateLevel, name: string | undefined): string {
  if (source === 'global') return 'in Settings › Global settings';
  const n = name?.trim();
  return n ? `for ${source} ${n}` : `for ${source} ${UNTITLED}`;
}

/** The badge tooltip for a tile that is not checked. */
export function disabledTooltip(dashboards: readonly ConfigDashboard[], source?: string, sourceId?: string): string {
  if (!source || source === 'tile') return 'Status check is Off for this tile';
  if (source === 'invalid') {
    const name = nameIn(dashboards, sourceId ?? '');
    return name
      ? `Not checked: the status check setting of ${name} can't be read. Open its dialog and set Status check to On or Off.`
      : "Not checked: the status check setting above this tile can't be read. Open this tile's dialog and set Status check to On or Off.";
  }
  if (source === 'global') return `Not checked: status checks are Off ${gatePlace(source, undefined)}`;
  if (source === 'dashboard' || source === 'tab' || source === 'folder') {
    const name = nameIn(dashboards, sourceId ?? '');
    return name
      ? `Not checked: status checks are Off ${gatePlace(source, name)}`
      : `Not checked: status checks are Off for a ${source} above this tile`;
  }
  return 'Not checked';
}

// ------------------------------------------------------------------ dialog context

/** What a dialog needs to show its row: the dashboard and the levels above the edited one. */
export interface StatusContext {
  dashboardId: string;
  dashboardName: string;
  /** The tab above (null for the tab and dashboard dialogs). */
  tab: TreeTab | null;
  /** Folders above, outermost first. */
  folders: FolderItem[];
}

function folderById(d: TreeDashboard, id: string): FolderItem | undefined {
  const loc = locate(d, id);
  if (!loc) return undefined;
  let list = d.tabs.find((t) => t.id === loc.tabId)?.items ?? [];
  for (const fid of loc.folderChain) list = kids((list.find((n) => n.id === fid) as FolderItem | undefined)?.folder);
  const n = list[loc.index];
  return n && n.kind === 'folder' ? n : undefined;
}

/** Context for the item `nodeId` of the draft (its tab and folder chain). */
export function contextForNode(d: TreeDashboard, nodeId: string): StatusContext | undefined {
  const loc = locate(d, nodeId);
  if (!loc) return undefined;
  const folders = loc.folderChain.map((id) => folderById(d, id)).filter((f): f is FolderItem => !!f);
  return { dashboardId: d.id, dashboardName: d.name, tab: d.tabs.find((t) => t.id === loc.tabId) ?? null, folders };
}

/** Context for a new item going into `ref`. */
export function contextForContainer(d: TreeDashboard, ref: ContainerRef): StatusContext | undefined {
  const tab = d.tabs.find((t) => t.id === ref.tabId);
  if (!tab) return undefined;
  if (!ref.folderId) return { dashboardId: d.id, dashboardName: d.name, tab, folders: [] };
  const above = contextForNode(d, ref.folderId);
  const f = folderById(d, ref.folderId);
  if (!above || !f) return undefined;
  return { ...above, folders: [...above.folders, f] };
}

/** Context for a tab's own dialog (and the dashboard's: only its id and name are used). */
export function contextForTab(d: Pick<TreeDashboard, 'id' | 'name'>): StatusContext {
  return { dashboardId: d.id, dashboardName: d.name, tab: null, folders: [] };
}

/** The name of a gate in a dialog context (the dashboard, the tab or a folder); undefined if untitled. */
export function contextGateName(ctx: StatusContext, b: Block): string | undefined {
  if (b.source === 'global') return undefined;
  if (b.source === 'dashboard') return ctx.dashboardName?.trim() || 'this dashboard';
  const lv: { id: string; name?: unknown } | undefined =
    ctx.tab && ctx.tab.id === b.sourceId ? ctx.tab : ctx.folders.find((f) => f.id === b.sourceId);
  if (lv) return label(lv);
  return b.sourceId;
}
