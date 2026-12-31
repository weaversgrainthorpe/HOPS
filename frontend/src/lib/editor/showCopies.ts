/**
 * After Duplicate or Paste (and Copy in Move or copy to…), take you to the new copies (Task 31);
 * after an Add, to the new tile or folder the same way (owner, 2026-12-03).
 *
 * - On the tab in view: the Dashboard's one reveal path (stores/reveal.ts, Dashboard.svelte reveal())
 *   scrolls the first copy into view only if it isn't fully visible, moves keyboard focus to it,
 *   and marks every copy there briefly (about 1.5 s; a static outline without motion).
 * - A copy inside a folder that is closed (minimised, or not open in place) can't be seen: that folder
 *   is shown and marked instead. Nothing is opened, and the draft never changes.
 * - On another tab of this dashboard: the tab stays; a message says where, with Show (the same reveal).
 * - On another dashboard: the same message, and Show opens that dashboard first (showOnDashboard).
 */
import type { FolderItem, TreeDashboard, TreeItem } from '#lib/types/layout.ts';
import { locate } from './treeOps';
import { openChildOf } from '#lib/stores/openInPlace.ts';
import { requestReveal, type RevealRequest } from '#lib/stores/reveal.ts';
import { keepSelectionOnSwitchTo, viewedTabId } from '#lib/stores/nodeSelection.ts';
import { toast, type Toast } from '#lib/stores/toast.ts';
import { showTabRequest } from './editorUi';
import { logError } from '#lib/utils/errors.ts';
import type { ShowTarget } from '#lib/utils/showIt.ts';
import { formatCount } from '#lib/utils/formatCount.ts';
import { named } from '#lib/utils/untitled.ts';

/** Where a new copy can be seen. `targetId` is the copy itself, or the first closed folder holding it. */
export interface CopyPlace {
  tabId: string;
  /** The open folders on the way to `targetId`, outermost first. */
  folderIds: string[];
  targetId: string;
  /** False when `targetId` is a closed folder holding the copy. */
  isCopy: boolean;
}

function nodeIn(children: TreeItem[], id: string): TreeItem | undefined {
  for (const n of children) {
    if (n.id === id) return n;
    if (n.kind === 'folder') {
      const f = nodeIn(n.folder?.items ?? [], id);
      if (f) return f;
    }
  }
  return undefined;
}

/**
 * Where copy `id` on dashboard `d` can be seen (pure but for this browser's open-in-place folders):
 * a folder on the tab is open unless it is saved minimised; a folder inside a folder is open only
 * while it is open in place there.
 */
export function copyPlace(d: TreeDashboard, id: string): CopyPlace | null {
  const loc = locate(d, id);
  if (!loc) return null;
  const tab = d.tabs.find((t) => t.id === loc.tabId);
  const kids = tab?.items ?? [];
  const open: string[] = [];
  for (let i = 0; i < loc.folderChain.length; i++) {
    const f = loc.folderChain[i];
    const isOpen = i === 0
      ? (nodeIn(kids, f) as FolderItem | undefined)?.folder.open !== false
      : openChildOf(d.id, loc.folderChain[i - 1]) === f;
    if (!isOpen) return { tabId: loc.tabId, folderIds: open, targetId: f, isCopy: false };
    open.push(f);
  }
  return { tabId: loc.tabId, folderIds: open, targetId: id, isCopy: true };
}

/**
 * A dashboard is drawn for editing (Dashboard mounted, edit mode on): only then is there anything to
 * show, and only then is a reveal request taken (one left waiting would expire with a false message).
 */
function editingCanvas(): boolean {
  return typeof document !== 'undefined' && !!document.querySelector('.canvas-panel.editing');
}

/** The reveal for `places` (all on one tab): the first is focused and scrolled to, every one marked. */
function revealFor(dashboardId: string, places: CopyPlace[], called?: string): RevealRequest {
  const first = places[0];
  const also = [...new Set(places.slice(1).map((p) => p.targetId))].filter((id) => id !== first.targetId);
  return {
    dashboardId, tabId: first.tabId, folderIds: first.folderIds, tileId: first.targetId, kind: 'tile', mark: 'copies', also,
    ...(called ? { called } : {})
  };
}

/** How a new item is named in the messages after an Add: "The new tile", "The new folder", "The new note". */
export function newItemWords(kind: TreeItem['kind']): { what: string; called: string; made: string } {
  const noun = kind === 'folder' ? 'folder' : kind === 'note' ? 'note' : 'tile';
  return { what: `The new ${noun}`, called: `the new ${noun}`, made: `The ${noun} was added` };
}

function tabName(d: TreeDashboard, tabId: string): string {
  return named(d.tabs.find((t) => t.id === tabId)?.name);
}

/**
 * Show the new copies `ids` on the dashboard being edited (`d`, the draft as it is now), as above.
 * `what` names them for the message when they are on another tab ("The copy", "The 2 copies", "The new
 * tile"); `called` names the first in "Couldn't show …" when it isn't drawn ("the new copy" if not given).
 */
export function showNewCopies(
  d: TreeDashboard, ids: string[], what = ids.length === 1 ? 'The copy' : `The ${formatCount(ids.length)} copies`, called?: string
): void {
  const places = ids.map((id) => copyPlace(d, id)).filter((p): p is CopyPlace => !!p);
  if (places.length === 0 || !editingCanvas()) return;
  const tabId = places[0].tabId;
  const sameTab = places.filter((p) => p.tabId === tabId);
  const viewed = viewedTabId();
  if (viewed === null || viewed === tabId) {
    requestReveal(revealFor(d.id, sameTab, called));
    return;
  }
  toast.add({
    type: 'info',
    message: `${what} ${ids.length === 1 ? 'is' : 'are'} on the tab "${tabName(d, tabId)}". Choose Show to go there.`,
    duration: 10000,
    action: {
      label: 'Show',
      onClick: () => {
        keepSelectionOnSwitchTo(tabId); // the copies stay ticked through the switch
        requestReveal(revealFor(d.id, sameTab, called));
      }
    }
  });
}

/**
 * Show new items `ids` on dashboard `d` (its draft) that the page is about to go to (Add to HOPS going back
 * to the editor), the same way as above: the reveal waits for that dashboard to open (stores/reveal.ts) and
 * switches to the items' tab itself; if it doesn't open in time, the reveal's own message says so. Throws
 * when none of `ids` is in `d` (showSafely then says the tile was added but couldn't be shown).
 */
export function showNewOnArrival(d: TreeDashboard, ids: string[], called?: string): void {
  const places = ids.map((id) => copyPlace(d, id)).filter((p): p is CopyPlace => !!p);
  if (places.length === 0) throw new Error(`showNewOnArrival: ${ids.join(', ')} not in dashboard ${d.id}`);
  requestReveal(revealFor(d.id, places.filter((p) => p.tabId === places[0].tabId), called));
}

/** showOnDashboard, loaded when Show is clicked (it needs the app's router; the editor's modules don't). */
function showThere(r: ShowTarget, extra: Pick<RevealRequest, 'mark' | 'also'>): void {
  import('#lib/utils/showIt.ts').then(
    (m) => m.showOnDashboard(r, false, extra),
    (e) => {
      console.error('Show copies: load failed', e);
      toast.error("Couldn't open that dashboard. Reload the page and try again.");
    }
  );
}

/**
 * The Show button for copies just saved on ANOTHER dashboard `target` (as stored now, after the copy):
 * opens it, switches to the tab and marks the copies. `tabs`: the copies are whole tabs.
 */
export function showElsewhereAction(target: TreeDashboard, ids: string[], tabs = false): Toast['action'] | undefined {
  if (ids.length === 0) return undefined;
  const at = { dashboardId: target.id, dashboardPath: target.path, dashboardName: named(target.name) };
  if (tabs) {
    return {
      label: 'Show',
      onClick: () => showThere({ ...at, kind: 'tab', id: ids[0], tabId: ids[0], folderIds: [] }, { mark: 'copies', also: ids.slice(1) })
    };
  }
  const places = ids.map((id) => copyPlace(target, id)).filter((p): p is CopyPlace => !!p);
  if (places.length === 0) return undefined;
  const r = revealFor(target.id, places.filter((p) => p.tabId === places[0].tabId));
  return {
    label: 'Show',
    onClick: () => showThere({ ...at, kind: 'tile', id: r.tileId, tabId: r.tabId, folderIds: r.folderIds }, { mark: 'copies', also: r.also })
  };
}

/** Mark whole tabs just duplicated on this dashboard: switch to the first, focus its tab and mark them all. */
export function showNewTabs(dashboardId: string, tabIds: string[]): void {
  if (tabIds.length === 0) return;
  if (!editingCanvas()) {
    showTabRequest.set(tabIds[0]); // no canvas to mark on: just switch, as before (taken when one mounts)
    return;
  }
  requestReveal({ dashboardId, tabId: tabIds[0], folderIds: [], tileId: tabIds[0], kind: 'tab', mark: 'copies', also: tabIds.slice(1) });
}

/**
 * Showing a copy failed (the copy itself was made): said every time, in its own words, and logged —
 * never folded into the animations' one-off notice. `made` says what was done ("The tile was added").
 */
export function sayShowFailure(e: unknown, made = 'The copy was made'): void {
  logError('Show the new copy', e);
  toast.error(`${made}, but HOPS couldn't take you to it. Look for it where you put it.`);
}

/** Run `fn` (a show of new copies); a throw is said by sayShowFailure. Returns its result, or null. */
export function showSafely<T>(fn: () => T, made?: string): T | null {
  try {
    return fn();
  } catch (e) {
    sayShowFailure(e, made);
    return null;
  }
}
