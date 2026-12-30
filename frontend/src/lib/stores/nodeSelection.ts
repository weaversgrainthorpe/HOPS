import { writable, derived, get, type Readable } from 'svelte/store';
import { session, setCrossMoveRestoredHook } from './editSession';
import { locate } from '#lib/editor/treeOps.ts';
import { showTabRequest } from '#lib/editor/editorUi.ts';
import { countedIds } from '#lib/editor/selection.ts';
import { toast } from './toast';
import type { TreeDashboard, TreeItem } from '#lib/types/layout.ts';
import { named } from '#lib/utils/untitled.ts';

// Edit-mode selection, keyed by node id (tiles and folders alike). A plain
// click selects one item; Ctrl/Cmd-click or a tick box adds or removes; Escape clears.
// Lives only for the edit session it was made in.

/**
 * How an item came to be selected. A plain click (or an action selecting its result: Add,
 * Duplicate, Paste) keeps today's single selection; a tick box, Ctrl/Cmd-click or Select all
 * starts multi-select, where every tick box and the ticked row show.
 */
export type SelectVia = 'click' | 'tick' | 'all' | 'action';

interface SelectionState {
  ids: Set<string>;
  /** Something was ticked, Ctrl/Cmd-clicked or Select-all'd since the selection last started over. */
  ticked: boolean;
}

const state = writable<SelectionState>({ ids: new Set(), ticked: false });
export const selectedNodes: Readable<Set<string>> = derived(state, (s) => s.ids);

/**
 * A note the ticked row's live region reads out with the count (then clears), for what the count
 * alone can't say: e.g. Select all ticked items that aren't drawn.
 */
export const selectionNotice = writable<string | null>(null);

const multiVia = (via: SelectVia) => via === 'tick' || via === 'all';

// ---- what "ticked" means (Task 130 part B, owner 2026-11-22, option (a)): only what you ticked shows a tick, so the
// number of ticks you can see always equals the count in the ticked row. Tiles and folders mix freely; tabs are their
// own level. A ticked folder carries what is inside it: those items show no tick or tick box of their own while it is
// ticked (coveredNodes), can't be ticked or unticked on their own, and are never in the selection beside it.

const nameOf = (d: TreeDashboard, id: string): string => {
  let hit: TreeItem | undefined;
  const walk = (list: TreeItem[] | undefined) => {
    for (const n of list ?? []) {
      if (hit || !n) return;
      if (n.id === id) hit = n;
      else if (n.kind === 'folder') walk(n.folder?.items);
    }
  };
  for (const t of d.tabs ?? []) walk(t.items);
  return named(hit?.name);
};

/** These ids without any that lie inside another of them (a ticked folder carries its contents). */
function withoutCovered(d: TreeDashboard | undefined, ids: Iterable<string>): Set<string> {
  const all = new Set(ids);
  if (!d) return all;
  return new Set([...all].filter((id) => !(locate(d, id)?.folderChain ?? []).some((f) => all.has(f))));
}

/** Say why ticks went (the ticked row's live region reads it out with the count): never silently. */
function sayDropped(note: string): void {
  selectionNotice.set(note);
}

/**
 * additive = Ctrl/Cmd held (or a tick box): toggle this id in the selection; otherwise select only it.
 * `via` defaults to 'tick' when additive, else 'click'.
 *
 * Ticking a folder drops the ticks of what is inside it (now included with it: said). While ticking, adding an item
 * inside a ticked folder is refused, with a message (it has no tick box then; Ctrl/Cmd-click still reaches it): the
 * folder already carries it. A folder only clicked (not ticking) doesn't cover: Ctrl/Cmd-click or a tick box inside it
 * starts ticking with that item, in place of the folder's plain selection (as Explorer does).
 */
export function toggleNode(id: string, additive: boolean, via?: SelectVia): void {
  const how = via ?? (additive ? 'tick' : 'click');
  selectionNotice.set(null);
  const hadTabs = get(liveTabSelection).length > 0;
  clearTabSelection(); // one kind at a time: selecting an item clears ticked tabs
  if (hadTabs) sayDropped('Tabs unticked');
  if (!additive) {
    state.set({ ids: new Set([id]), ticked: multiVia(how) });
    return;
  }
  const cur = get(state);
  const d = get(session)?.draft;
  const next = new Set(cur.ids);
  if (next.has(id)) next.delete(id);
  else {
    const loc = d ? locate(d, id) : undefined;
    const outer = (loc?.folderChain ?? []).filter((f) => next.has(f));
    if (outer.length > 0 && d) {
      if (get(ticking)) {
        const f = nameOf(d, outer[0]);
        toast.info(`"${nameOf(d, id)}" is already included with "${f}": untick "${f}" to tick it on its own.`);
        return;
      }
      for (const f of outer) next.delete(f); // a folder only clicked: ticking inside it starts over with this item
    }
    next.add(id);
    if (d) {
      const inside = [...next].filter((x) => x !== id && (locate(d, x)?.folderChain ?? []).includes(id));
      if (inside.length > 0) {
        for (const x of inside) next.delete(x);
        const n = inside.length;
        sayDropped(`${countedIds(d, inside)} ${n === 1 ? 'is' : 'are'} now included with "${nameOf(d, id)}"`);
      }
    }
  }
  state.set({ ids: next, ticked: next.size > 0 && (cur.ticked || multiVia(how)) });
}

/** A tick box: toggle this item without clearing the rest. */
export function tickNode(id: string): void {
  toggleNode(id, true, 'tick');
}

/**
 * Replace the selection with exactly these ids (in this order). `via` defaults to 'action': the
 * result of a paste, copy or drop, which shows the bar only when it is two or more items.
 */
export function selectOnly(ids: string[], via: SelectVia = 'action'): void {
  const d = get(session)?.draft;
  const next = withoutCovered(d, ids);
  selectionNotice.set(null);
  // Ticking a folder from its menu (Tick) over items ticked inside it: they are now included with it, said as the tick
  // box says it (review M2).
  const was = get(liveSelection);
  const dropped = [...new Set(ids)].filter((id) => !next.has(id) && was.includes(id));
  if (d && via === 'tick' && dropped.length > 0) {
    const by = (locate(d, dropped[0])?.folderChain ?? []).find((f) => next.has(f));
    if (by) sayDropped(`${countedIds(d, dropped)} ${dropped.length === 1 ? 'is' : 'are'} now included with "${nameOf(d, by)}"`);
  }
  if (next.size > 0 && get(liveTabSelection).length > 0) {
    clearTabSelection(); // one kind at a time
    sayDropped('Tabs unticked');
  }
  state.set({ ids: next, ticked: next.size > 0 && multiVia(via) });
}

export function clearSelection(): void {
  selectionNotice.set(null);
  const cur = get(state);
  if (cur.ids.size > 0 || cur.ticked) state.set({ ids: new Set(), ticked: false });
}

/** The selected ids that still exist in the session draft (in selection order). */
export function selectionInDraft(): string[] {
  return get(liveSelection);
}

/**
 * The selected ids still in the session draft, in selection order: an undo, redo or delete that
 * removes an item drops it here at once (the store keeps it, so a redo that brings it back shows it
 * ticked again).
 */
export const liveSelection: Readable<string[]> = derived([state, session], ([st, s]) => {
  if (!s) return [];
  return [...st.ids].filter((id) => locate(s.draft, id) !== undefined);
});

/**
 * Multi-select is on (decision 1): every tick box and the ticked row show. True while two or
 * more live items are selected, or one or more once anything was ticked, Ctrl/Cmd-clicked or
 * Select-all'd. A plain click's single selection is not ticking.
 */
export const ticking: Readable<boolean> = derived([state, liveSelection], ([st, live]) =>
  live.length >= 2 || (st.ticked && live.length >= 1)
);

// ---- ticked tabs (Task 18): tabs are selected on their own, never together with items.
//
// Ticking a tab (its tick box, or Ctrl/Cmd-click on it) clears ticked tiles and folders, and selecting
// an item clears ticked tabs, so the ticked row is always about one kind ("2 tabs selected").
// The tab strip is always in view, so switching the tab shown keeps ticked tabs (clearSelection, the
// items' clear on a tab switch, leaves them). Tiles have no Shift-click range, so tabs have none
// either: the same gestures as tiles (tick box, Ctrl/Cmd-click, long-press menu › Select).

const tabState = writable<Set<string>>(new Set());

/** Tick or untick tab `id`, keeping the other ticked tabs (its tick box). */
export function tickTab(id: string): void {
  toggleTab(id, true);
}

/**
 * additive (Ctrl/Cmd-click, a tick box): toggle tab `id` among the ticked tabs; otherwise tick only it.
 * Either way ticked items are cleared first.
 */
export function toggleTab(id: string, additive: boolean): void {
  clearItemsForTabs();
  tabState.update((cur) => {
    if (!additive) return new Set([id]);
    const next = new Set(cur);
    if (next.has(id)) next.delete(id);
    else next.add(id);
    return next;
  });
}

/** Tick exactly these tabs (an Undo bringing them back, the copies of a Duplicate). */
export function selectTabsOnly(ids: string[]): void {
  if (ids.length > 0) clearItemsForTabs();
  tabState.set(new Set(ids));
}

/** Untick every tab (items are left alone). */
export function clearTabSelection(): void {
  if (get(tabState).size > 0) tabState.set(new Set());
}

/** Clear everything ticked: tabs and items (Escape, Untick all in the ticked row). */
export function clearAllSelection(): void {
  clearTabSelection();
  clearSelection();
}

function clearItemsForTabs(): void {
  selectionNotice.set(null);
  const cur = get(state);
  const wasTicking = get(ticking);
  if (cur.ids.size > 0 || cur.ticked) state.set({ ids: new Set(), ticked: false });
  if (wasTicking) sayDropped('Tiles and folders unticked');
}

/** The ticked tabs still in the session draft, in the tab strip's order (an Undo that removes one drops it). */
export const liveTabSelection: Readable<string[]> = derived([tabState, session], ([ticked, s]) => {
  if (!s || ticked.size === 0) return [];
  return s.draft.tabs.filter((t) => ticked.has(t.id)).map((t) => t.id);
});

/** Tabs are ticked: every tab's tick box and the ticked row (with the tabs' actions) show. */
export const tabTicking: Readable<boolean> = derived(liveTabSelection, (l) => l.length > 0);

/**
 * The tiles and folders inside a ticked folder, at any depth, while ticking (Task 130 part B; review M1: a folder only
 * clicked covers nothing): they show no tick box of their own (the folder's highlight covers them), so the ticks you
 * can see are exactly what is counted.
 */
export const coveredNodes: Readable<Set<string>> = derived([liveSelection, session, ticking], ([live, s, on]) => {
  const out = new Set<string>();
  if (!s || !on || live.length === 0) return out;
  const ticked = new Set(live);
  const walk = (list: TreeItem[] | undefined, inside: boolean) => {
    for (const n of list ?? []) {
      if (!n) continue;
      if (inside) out.add(n.id);
      if (n.kind === 'folder') walk(n.folder?.items, inside || ticked.has(n.id));
    }
  };
  for (const t of s.draft.tabs ?? []) walk(t.items, false);
  return out;
});

// A selection never outlives its session (or follows it to another dashboard).
let heldDashboard: string | null = null;
session.subscribe((s) => {
  const id = s ? s.dashboardId : null;
  if (id !== heldDashboard) {
    heldDashboard = id;
    clearSelection();
    tabState.set(new Set());
  }
});

// ---- the tab in view (Jonathan's ruling, M1): an action only ever acts on items you can see.

let viewedTab: string | null = null;
/** A tab the editor is about to show on purpose, keeping the selection (consumed by the switch). */
let keepFor: string | null = null;

/**
 * The editor's tab in view changed (dragController.setActiveTab reports it). Switching tab clears the
 * selection, unless the switch keeps it: one a drag makes itself (`keep`: the dragged group goes
 * along), or one asked for by showTabKeepingSelection (Select everything on another tab, an Undo bringing
 * ticked items back on their tab).
 */
export function viewedTabChanged(tabId: string | null, opts: { keep?: boolean } = {}): void {
  const prev = viewedTab;
  viewedTab = tabId;
  if (prev === tabId) return;
  const keep = !!opts.keep || (keepFor !== null && tabId === keepFor);
  keepFor = null;
  if (prev !== null && !keep) clearSelection();
}

/** The editor's tab in view (null before the editor has reported one). */
export function viewedTabId(): string | null {
  return viewedTab;
}

/** The next switch to `tabId` keeps the selection (a Show that goes to new copies on another tab). */
export function keepSelectionOnSwitchTo(tabId: string): void {
  if (tabId !== viewedTab) keepFor = tabId;
}

/** Show tab `tabId` (Dashboard takes showTabRequest), keeping the selection through the switch. */
export function showTabKeepingSelection(tabId: string): void {
  if (tabId !== viewedTab) keepFor = tabId;
  showTabRequest.set(tabId);
}

/** Forget the tab in view (tests). */
export function resetViewedTabForTests(): void {
  viewedTab = null;
  keepFor = null;
}

// An Undo (of a move to another dashboard, a group Delete or Make a folder) brings the items back
// ticked, so the user sees what came back. When they are on another tab than the one in view, the
// editor shows their tab: "N selected" is never about items you can't see.
setCrossMoveRestoredHook((ids) => {
  const s = get(session);
  // Tabs brought back (a Delete of tabs, a move of tabs to another dashboard): ticked again as tabs.
  if (s && ids.length > 0 && ids.every((id) => s.draft.tabs.some((t) => t.id === id))) {
    selectTabsOnly(ids);
    return;
  }
  selectOnly(ids, 'tick');
  const tab = s ? ids.map((id) => locate(s.draft, id)?.tabId).find((t) => t !== undefined) : undefined;
  if (tab !== undefined && viewedTab !== null && tab !== viewedTab) showTabKeepingSelection(tab);
});
