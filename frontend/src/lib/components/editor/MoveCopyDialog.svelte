<script lang="ts">
  import { isWholeDashboard } from '#lib/types/layout.ts';
  import Button from '#lib/components/shared/Button.svelte';
  import ActionButton from '#lib/components/shared/ActionButton.svelte';
  // THE one Move or copy dialog ("Move or copy to…" in the ticked row, the item menu, and the
  // tile and folder dialogs), with a tree picker: every dashboard > tab > folder (any depth). The
  // current dashboard is read from the session draft (so unsaved folders appear); the others come
  // from the stored layout. Same dashboard: edits the draft (one undo step). Another dashboard: the
  // transfer endpoint, saved on both at once, so only while the draft has no unsaved changes (it
  // offers Save). A destination that can't take the items (a dashboard's size limits) says why
  // before anything is sent; the server checks again. After a move, keyboard focus goes to the
  // nearest item that stayed.
  //
  // Whole tabs (Task 18, `tabIds`): the destination is a dashboard (the tabs go at the end of its tab
  // strip), this one included for Copy. The same pre-checks: size limits (tabs and items per
  // dashboard), being edited elsewhere, busy, and Save first while the draft has unsaved changes; a
  // move never leaves this dashboard without a tab.
  import { onDestroy } from 'svelte';
  import Modal from '../shared/Modal.svelte';
  import DestinationTree, { type TreeRow } from './DestinationTree.svelte';
  import { isDescendant, type ContainerRef } from '#lib/editor/treeOps.ts';
  import { containerOfNode, findIn } from '#lib/editor/editorActions.ts';
  import { countedIds, selectionTargets } from '#lib/editor/selection.ts';
  import { SAVE_FIRST, landingLimitProblem, moveOrCopyHere, transferSelection } from '#lib/editor/selectionActions.ts';
  import { allTabsReason, copyTabsHere, tabLandingProblem, tabsOf, transferTabs } from '#lib/editor/tabActions.ts';
  import { beingEditedMessage, dashboardsBeingEdited, session, dirty, save } from '#lib/stores/editSession.ts';
  import { dashboards as allDashboards, findLayoutDashboard, layoutDoc } from '#lib/stores/config.ts';
  import type { TreeDashboard, TreeItem } from '#lib/types/layout.ts';
  import { countWords, formatCount } from '#lib/utils/formatCount.ts';
  import { named } from '#lib/utils/untitled.ts';

  interface Props {
    ids: string[];
    /** Whole tabs to move or copy (then `ids` is empty and the destination is a dashboard). */
    tabIds?: string[];
    onClose: () => void;
  }
  let { ids, tabIds = [], onClose }: Props = $props();

  // svelte-ignore state_referenced_locally
  const tabMode = tabIds.length > 0;
  /** The tabs that go, in the tab strip's order. */
  const tabs = $derived(tabMode && $session ? tabsOf($session.draft, tabIds) : []);

  const current = $derived($session?.draft ?? null);
  /**
   * What moves: the top-level items, in reading order. An item inside a selected folder goes with
   * its folder (sending both would be refused by the server, and count twice).
   */
  const targets = $derived(current ? selectionTargets(current, ids) : ids);
  const currentId = $derived($session?.dashboardId ?? '');
  const dashboards = $derived.by((): TreeDashboard[] =>
    $allDashboards.filter(isWholeDashboard).map((d) => (d.id === currentId && current ? current : d))
  );

  const homes = $derived.by(() => {
    const s = new Set<string>();
    if (current)
      for (const id of targets) {
        const r = containerOfNode(current, id);
        s.add(r ? (r.folderId ? `f:${currentId}:${r.folderId}` : `t:${currentId}:${r.tabId}`) : '');
      }
    return s;
  });

  const BEING_EDITED = 'Being edited';
  /**
   * Other dashboards with an edit session or unsaved draft open (another browser tab, or parked):
   * they take no move or copy until that is saved or discarded. Read again whenever the layout changes.
   */
  const editingElsewhere = $derived.by(() => {
    void $allDashboards;
    void $session;
    return dashboardsBeingEdited();
  });
  /** The full reason for a chosen destination on a dashboard that is being edited. */
  const editingReason = $derived.by(() => {
    const r = dest;
    if (!r || r.dashboardId === currentId || !editingElsewhere.has(r.dashboardId)) return '';
    const name = named(dashboards.find((d) => d.id === r.dashboardId)?.name);
    return beingEditedMessage(r.dashboardId, name, 'Not moved or copied', 'move or copy here');
  });

  /** Which rows can take the items, and why not. */
  function annotate(r: TreeRow) {
    const other = r.dashboardId !== currentId;
    if (tabMode) {
      // Tabs: every dashboard is a destination (its tabs are not listed).
      r.selectable = true;
      if (!other) {
        r.noMove = 'Already here';
        r.reason = 'Already here (copy only)';
      } else if (editingElsewhere.has(r.dashboardId)) {
        r.noMove = r.noCopy = BEING_EDITED;
        r.reason = BEING_EDITED;
      } else if ($dirty) {
        r.noMove = r.noCopy = SAVE_FIRST;
        r.reason = SAVE_FIRST;
      }
      return;
    }
    if (r.kind === 'dashboard') {
      if (other && editingElsewhere.has(r.dashboardId)) r.reason = BEING_EDITED;
      else if (other && $dirty) r.reason = SAVE_FIRST;
      return;
    }
    const self = r.kind === 'folder' && !other && !!current && targets.some((id) => id === r.folderId || isDescendant(current, id, r.folderId!));
    if (self) {
      r.selectable = false;
      r.noMove = r.noCopy = "A folder can't go inside itself";
      r.reason = r.noCopy;
    } else if (other) {
      if (editingElsewhere.has(r.dashboardId)) {
        // The shared "being edited" rule: said in full below the tree when chosen.
        r.noMove = r.noCopy = BEING_EDITED;
        r.reason = BEING_EDITED;
      } else if ($dirty) {
        // Still choosable: the dialog then offers Save, and the move goes ahead once saved.
        r.noMove = r.noCopy = SAVE_FIRST;
        r.reason = SAVE_FIRST;
      }
    } else if (homes.size === 1 && homes.has(r.key)) {
      r.noMove = 'Already here';
      r.reason = 'Already here (copy only)';
    }
  }

  let chosen = $state('');
  let dest = $state<TreeRow | undefined>(undefined);
  let gone = $state(false);
  /** Which button's request is on its way (its spinner shows). */
  let running = $state<'move' | 'copy' | null>(null);
  const busy = $derived(running !== null);
  let saving = $state(false);
  // The dialog has gone (the browser's Back, or editing ended): a move or copy still on its way must not close the
  // dialog opened next.
  let closed = false;
  onDestroy(() => (closed = true));
  const done = () => {
    if (!closed) onClose();
  };
  const count = $derived(
    tabMode
      ? tabs.length === 1 ? 'this tab' : `these ${countWords(tabs.length, 'tab')}`
      : targets.length === 1 ? (current && findIn(current, targets[0])?.kind === 'folder' ? 'this folder' : 'this tile') : `these ${current ? countedIds(current, targets) : `${formatCount(targets.length)} tiles and folders`}`
  );

  const destRef = (r: TreeRow): ContainerRef => (r.folderId ? { tabId: r.tabId!, folderId: r.folderId } : { tabId: r.tabId! });
  /** The chosen destination is on another dashboard, and the draft has unsaved changes. */
  const needsSave = $derived(!!dest && dest.dashboardId !== currentId && $dirty && !editingElsewhere.has(dest.dashboardId));

  /**
   * Why the chosen destination can't take the items, for each mode (null: it can): the same size
   * limits a save checks, said before anything is sent.
   */
  const limits = $derived.by((): { move: string | null; copy: string | null } => {
    const none = { move: null, copy: null };
    const r = dest;
    if (tabMode) {
      if (!r || !current || tabs.length === 0) return none;
      // A move never leaves this dashboard without a tab (the rule a Delete of tabs keeps too).
      const keepOne = tabs.length >= current.tabs.length ? allTabsReason(current.tabs.length) : null;
      if (r.dashboardId === currentId) return { move: null, copy: tabLandingProblem(current, tabs) };
      const target = findLayoutDashboard(r.dashboardId, $layoutDoc);
      if (!target || !Array.isArray(target.tabs)) return { move: keepOne, copy: null }; // said when sent (transferTabs)
      const p = tabLandingProblem(target, tabs, { named: true });
      return { move: keepOne ?? p, copy: p };
    }
    if (!r || !current || r.kind === 'dashboard' || !r.tabId) return none;
    const nodes = targets.map((id) => findIn(current, id)).filter((n): n is TreeItem => !!n);
    if (nodes.length === 0) return none;
    const to = destRef(r);
    if (r.dashboardId === currentId) {
      return {
        move: landingLimitProblem(current, to, nodes, { leaving: targets }),
        copy: landingLimitProblem(current, to, nodes)
      };
    }
    const target = findLayoutDashboard(r.dashboardId, $layoutDoc);
    if (!target || !Array.isArray(target.tabs)) return none; // said when sent (transferSelection)
    const p = landingLimitProblem(target, to, nodes, { named: true });
    return { move: p, copy: p };
  });

  /** Every tab of the dashboard ticked: Move is off from the start (a dashboard keeps at least one tab). */
  const allTabsTicked = $derived(tabMode && !!current && tabs.length > 0 && tabs.length >= current.tabs.length);
  const moveOff = $derived(allTabsTicked || !dest || busy || saving || !!dest.noMove || !!limits.move);
  const copyOff = $derived(!dest || busy || saving || !!dest.noCopy || !!limits.copy);

  async function saveFirst() {
    if (saving) return;
    saving = true;
    try {
      await save(); // says itself when it can't save
    } finally {
      saving = false;
    }
  }

  async function go(mode: 'move' | 'copy') {
    const r = dest;
    const s = $session;
    if (!r || !s || busy) return;
    if (tabMode) {
      if (r.dashboardId === s.dashboardId) {
        if (mode === 'copy') copyTabsHere(tabIds, { onDone: done });
        return;
      }
      running = mode;
      try {
        await transferTabs(tabIds, mode, r.dashboardId, { onDone: done });
      } finally {
        running = null;
      }
      return;
    }
    const to = destRef(r);
    if (r.dashboardId === s.dashboardId) {
      moveOrCopyHere(targets, mode, to, { onDone: done });
      return;
    }
    running = mode;
    try {
      await transferSelection(targets, mode, r.dashboardId, to, { onDone: done });
    } finally {
      running = null;
    }
  }
</script>

<!-- While its move, copy or Save is on its way it can't be closed (Cancel, ×, a click outside, Escape), as Edit
     dashboard while it saves: closing wouldn't stop it. -->
<Modal id="move-copy" title="Move or copy" titleIcon="mdi:folder-move-outline" onClose={onClose} onBeforeClose={() => !busy && !saving} size="medium">
  <div class="body">
    <span class="field-label" id="move-copy-lbl">Destination</span>
    {#if tabMode}
      <p class="hint">Move or copy {count} to another dashboard (at the end of its tabs), or copy {tabs.length === 1 ? 'it' : 'them'} on this one.</p>
      {#if allTabsTicked}
        <p class="why" role="status" data-testid="move-all-tabs-off">
          Move isn't available: a dashboard needs at least one tab, and {tabs.length === 1 ? 'this is its only one' : `these are all ${formatCount(tabs.length)} of its tabs`}.
          {tabs.length === 1 ? 'Use Copy.' : 'Untick one tab to move the rest, or use Copy.'}
        </p>
      {/if}
    {:else}
      <p class="hint">Move or copy {count} to a tab or folder, on this dashboard or another.</p>
    {/if}
    <DestinationTree
      {dashboards}
      {annotate}
      dashboardsOnly={tabMode}
      labelledby="move-copy-lbl"
      idPrefix="mc"
      initiallyExpanded={currentId && !tabMode ? [`d:${currentId}`] : []}
      {currentId}
      bind:chosen
      bind:selected={dest}
      bind:gone
    />
    {#if gone}
      <p class="why" role="status">That destination no longer exists. Choose another.</p>
    {:else if chosen && !dest}
      <p class="why" role="status">The destination you chose is inside a row you closed. Open that row, or choose another destination.</p>
    {/if}
    {#if editingReason}
      <p class="why" role="status">{editingReason}</p>
    {:else if needsSave}
      <p class="why save-first" role="status">
        {SAVE_FIRST}:
        <!-- The edit toolbar's Save: the same shared button, variant (primary), small size and save icon. -->
        <ActionButton action="save" small busy={saving} onclick={saveFirst} />
      </p>
      <p class="hint note">Moving or copying to another dashboard saves both dashboards straight away.</p>
    {:else if allTabsTicked && !limits.copy}
      <!-- Move's reason is said above, from the start. -->
    {:else if limits.copy && (dest?.noMove || limits.move)}
      <!-- Neither can be done here: Copy is never offered. -->
      <p class="why" role="status">{limits.copy} Choose another destination.</p>
    {:else if dest?.noMove}
      <p class="why" role="status">{dest.noMove}: choose Copy, or another destination to move.</p>
    {:else if limits.move}
      <p class="why" role="status">Can't move here: {limits.move} Choose Copy, or another destination.</p>
    {:else if limits.copy}
      <p class="why" role="status">Can't copy here: {limits.copy} Choose Move, or another destination.</p>
    {/if}
  </div>
  {#snippet footer()}
    <div class="actions">
      <ActionButton action="cancel" onclick={onClose} disabled={busy || saving} />
      <ActionButton action="copy" busy={running === 'copy'} disabled={copyOff} onclick={() => go('copy')} />
      <Button variant="primary" icon="mdi:folder-move" loading={running === 'move'} disabled={moveOff} onclick={() => go('move')}>Move</Button>
    </div>
  {/snippet}
</Modal>

<style>
  .body { display: flex; flex-direction: column; gap: 0.5rem; }
  .hint { margin: 0; }
  .why { margin: 0; color: var(--color-warning-text); font-size: var(--font-small); }
  .save-first { display: flex; align-items: center; gap: 0.5rem; flex-wrap: wrap; }
  /* The look is app.css .hint (CA3-12); this only spaces it. */
  .note { margin: 0; }
  .actions { display: flex; justify-content: flex-end; gap: 0.5rem; width: 100%; }
  .actions :global(button) { display: inline-flex; align-items: center; gap: 0.35rem; }
</style>
