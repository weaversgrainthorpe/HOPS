import { writable, derived, get, type Readable } from 'svelte/store';
import { session, setCrossMoveRestoredHook } from './editSession';
import { locate } from '$lib/editor/treeOps';
import { showTabRequest } from '$lib/editor/editorUi';

// Edit-mode selection, keyed by node id (tiles and folders alike). A plain
// click selects one item; Ctrl/Cmd-click or a tick box adds or removes; Escape clears.
// Lives only for the edit session it was made in.

/**
 * How an item came to be selected. A plain click (or an action selecting its result: Add,
 * Duplicate, Paste) keeps today's single selection; a tick box, Ctrl/Cmd-click or Select all
 * starts multi-select, where every tick box and the selection bar show.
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
 * A note the selection bar's live region reads out with the count (then clears), for what the count
 * alone can't say: e.g. Select all ticked items that aren't drawn.
 */
export const selectionNotice = writable<string | null>(null);

const multiVia = (via: SelectVia) => via === 'tick' || via === 'all';

/**
 * additive = Ctrl/Cmd held (or a tick box): toggle this id in the selection; otherwise select only it.
 * `via` defaults to 'tick' when additive, else 'click'.
 */
export function toggleNode(id: string, additive: boolean, via?: SelectVia): void {
  const how = via ?? (additive ? 'tick' : 'click');
  selectionNotice.set(null);
  if (!additive) {
    state.set({ ids: new Set([id]), ticked: multiVia(how) });
    return;
  }
  state.update((cur) => {
    const next = new Set(cur.ids);
    if (next.has(id)) next.delete(id);
    else next.add(id);
    return { ids: next, ticked: next.size > 0 && (cur.ticked || multiVia(how)) };
  });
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
  const next = new Set(ids);
  selectionNotice.set(null);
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
 * Multi-select is on (decision 1): every tick box and the selection bar show. True while two or
 * more live items are selected, or one or more once anything was ticked, Ctrl/Cmd-clicked or
 * Select-all'd. A plain click's single selection is not ticking.
 */
export const ticking: Readable<boolean> = derived([state, liveSelection], ([st, live]) =>
  live.length >= 2 || (st.ticked && live.length >= 1)
);

// A selection never outlives its session (or follows it to another dashboard).
let heldDashboard: string | null = null;
session.subscribe((s) => {
  const id = s ? s.dashboardId : null;
  if (id !== heldDashboard) {
    heldDashboard = id;
    clearSelection();
  }
});

// ---- the tab in view (Jonathan's ruling, M1): an action only ever acts on items you can see.

let viewedTab: string | null = null;
/** A tab the editor is about to show on purpose, keeping the selection (consumed by the switch). */
let keepFor: string | null = null;

/**
 * The editor's tab in view changed (dragController.setActiveTab reports it). Switching tab clears the
 * selection, unless the switch keeps it: one a drag makes itself (`keep`: the dragged group goes
 * along), or one asked for by showTabKeepingSelection (Select all in another tab, an Undo bringing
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
  selectOnly(ids, 'tick');
  const s = get(session);
  const tab = s ? ids.map((id) => locate(s.draft, id)?.tabId).find((t) => t !== undefined) : undefined;
  if (tab !== undefined && viewedTab !== null && tab !== viewedTab) showTabKeepingSelection(tab);
});
