<script lang="ts">
  import Button from '$lib/components/shared/Button.svelte';
  import Icon from '@iconify/svelte';
  import { session, dirty, save, discard, undo, redo, UNDO_CAP, crossMoveUndoable, sessionBusy } from '$lib/stores/editSession';
  import { clearAllSelection, liveTabSelection, selectionInDraft } from '$lib/stores/nodeSelection';
  import { cancelCut, copySelection, cutSelection, pasteInto } from '$lib/stores/nodeClipboard';
  import { openDialog, currentContainer, canvasStacked } from '$lib/editor/editorUi';
  import { zOrderSelection } from '$lib/editor/editorActions';
  import { deleteSelection } from '$lib/editor/selectionActions';
  import { deleteTabs, TABS_NO_CLIPBOARD } from '$lib/editor/tabActions';
  import { selectionTargets } from '$lib/editor/selection';
  import { NARROW_HINT, resizeBy } from '$lib/editor/resize';
  import { toast } from '$lib/stores/toast';
  import { get } from 'svelte/store';
  import { drag } from '$lib/editor/drag/dragController';
  import { playSavedTick } from '$lib/editor/drag/flourishes';
  import BackgroundFailedBadge from '../background/BackgroundFailedBadge.svelte';
  import type { Background } from '$lib/types';
  import { ACTIONS } from '../shared/actions';
  import SelectionBar from './SelectionBar.svelte';

  interface Props {
    /** The active tab: adds and pastes without a target go to its root (a folder's menu adds into it). */
    tabId: string;
    onAddTab: () => void;
    /** The labelled "Dashboard" pencil opens the one dashboard dialog. */
    onEditDashboard?: () => void;
    /** The dashboard's and the active tab's own backgrounds: a failed image shows a compact warning here. */
    dashboardBackground?: Background;
    tabBackground?: Background;
    /**
     * Told how far up from the bottom of the screen the toolbar reaches (px), whenever that changes
     * (it wraps, a warning or the hint appears, the window resizes): the page keeps that much room.
     */
    onReach?: (px: number) => void;
  }
  let { tabId, onAddTab, onEditDashboard, dashboardBackground, tabBackground, onReach }: Props = $props();

  const TOOLBAR_REACH_VAR = '--edit-toolbar-reach';
  let barEl = $state<HTMLElement | null>(null);
  $effect(() => {
    const el = barEl;
    const report = onReach;
    if (!el || !report) return;
    const measure = () => report(Math.max(0, window.innerHeight - el.getBoundingClientRect().top));
    measure();
    const ro = typeof ResizeObserver === 'function' ? new ResizeObserver(measure) : null;
    ro?.observe(el);
    window.addEventListener('resize', measure);
    return () => {
      ro?.disconnect();
      window.removeEventListener('resize', measure);
    };
  });
  // Toasts sit above the toolbar (Toast.svelte reads this): an error left by a failed save must
  // never cover Save, the button that tries again.
  $effect(() => {
    const el = barEl;
    if (!el) return;
    const root = document.documentElement;
    const measure = () => root.style.setProperty(TOOLBAR_REACH_VAR, `${Math.max(0, window.innerHeight - el.getBoundingClientRect().top)}px`);
    measure();
    const ro = typeof ResizeObserver === 'function' ? new ResizeObserver(measure) : null;
    ro?.observe(el);
    window.addEventListener('resize', measure);
    return () => {
      ro?.disconnect();
      window.removeEventListener('resize', measure);
      root.style.removeProperty(TOOLBAR_REACH_VAR);
    };
  });

  let saving = $state(false);
  // Undo also takes back the last move to (or from) another dashboard, while that is safe (decision 5).
  const undoesMove = $derived(($session?.undo.length ?? 0) === 0 && $crossMoveUndoable);
  const canUndo = $derived(($session?.undo.length ?? 0) > 0 || $crossMoveUndoable);
  const canRedo = $derived(($session?.redo.length ?? 0) > 0);

  let tickEl = $state<HTMLElement | null>(null);
  async function doSave() {
    if (saving) return;
    saving = true;
    const dashboardId = $session?.dashboardId;
    const wasDirty = get(dirty);
    try {
      // The tick shows only after a save that really wrote something; a failure keeps its error.
      if ((await save()) === 'saved' && wasDirty) playSavedTick(dashboardId, tickEl);
    } finally {
      saving = false;
    }
  }

  const ARROWS: Record<string, [number, number]> = {
    ArrowRight: [1, 0],
    ArrowLeft: [-1, 0],
    ArrowDown: [0, 1],
    ArrowUp: [0, -1]
  };

  function isTyping(t: EventTarget | null): boolean {
    if (!(t instanceof HTMLElement)) return false;
    if (t.isContentEditable) return true;
    return t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.tagName === 'SELECT';
  }

  /**
   * A modal dialog is open, or an item menu has focus: either owns
   * the keyboard, so Delete / Ctrl+Z / Ctrl+C… pressed there never reach the editor's shortcuts.
   */
  function modalOpen(): boolean {
    if (document.querySelector('[role="dialog"][aria-modal="true"]')) return true;
    const active = document.activeElement;
    return active instanceof Element && !!active.closest('[role="menu"]');
  }

  /**
   * What the selection acts on, as everywhere else (the bar, the menus): an item inside a ticked
   * folder goes with it and counts once.
   */
  function targetsNow(): string[] {
    const s = get(session);
    return s ? selectionTargets(s.draft, selectionInDraft()) : [];
  }

  function onKey(e: KeyboardEvent) {
    if (!$session || e.defaultPrevented || isTyping(e.target) || modalOpen()) return;
    const mod = e.ctrlKey || e.metaKey;
    const k = e.key.length === 1 ? e.key.toLowerCase() : e.key;
    // Shift+Arrow: resize the selected item by one cell.
    const grow = ARROWS[e.key];
    if (grow && e.shiftKey && !mod && !e.altKey) {
      if (get(drag)) return; // a pointer drag or resize owns the item until it ends
      const ids = targetsNow();
      if (ids.length === 0) return; // nothing selected: leave Shift+Arrow to the page
      e.preventDefault();
      if (ids.length > 1) toast.info('Select one folder to resize it with Shift+Arrow keys.');
      else resizeBy(ids[0], grow[0], grow[1]);
      return;
    }
    if (mod && !e.altKey) {
      if (k === 'z' && !e.shiftKey) { e.preventDefault(); undo(); return; }
      if ((k === 'z' && e.shiftKey) || (k === 'y' && !e.shiftKey)) { e.preventDefault(); redo(); return; }
      if (k === 's' && !e.shiftKey) { e.preventDefault(); void doSave(); return; }
      if (e.shiftKey) return;
      // Ctrl+] / Ctrl+[: bring forward / send back (items never overlap, so it says so).
      // By the character typed (e.key), never e.code: on other layouts that key is e.g. "+" (zoom).
      const z = k === ']' ? 'forward' : k === '[' ? 'back' : null;
      if (z) {
        const ids = targetsNow();
        if (ids.length === 0) return;
        e.preventDefault();
        zOrderSelection(ids, z);
        return;
      }
      // Copy/cut only when no text is selected on the page (then the browser copies the text).
      const textSelected = (window.getSelection()?.toString().length ?? 0) > 0;
      // Ticked tabs: Cut and Copy are for tiles and folders (never a silent no-op).
      if ((k === 'c' || k === 'x') && !textSelected && get(liveTabSelection).length > 0) {
        e.preventDefault();
        toast.info(TABS_NO_CLIPBOARD);
        return;
      }
      if (k === 'c' && !textSelected && targetsNow().length > 0) { e.preventDefault(); copySelection(); return; }
      if (k === 'x' && !textSelected && targetsNow().length > 0) { e.preventDefault(); cutSelection(); return; }
      if (k === 'v') { e.preventDefault(); void pasteInto(currentContainer(tabId)); return; }
      return;
    }
    if (e.key === 'Escape') {
      // Not marked handled: another Escape handler (a menu, a dialog) may also want it.
      // Ticked items (or tabs) first; with nothing ticked, a pending cut is cancelled (its items return to normal).
      const hadTicks = selectionInDraft().length > 0 || get(liveTabSelection).length > 0;
      clearAllSelection();
      if (!hadTicks) cancelCut();
      return;
    }
    if ((e.key === 'Delete' || e.key === 'Backspace') && !e.shiftKey && !e.altKey) {
      // Ticked tabs (Task 18): Delete N tabs, the bar's Delete.
      const tabIds = get(liveTabSelection);
      if (tabIds.length > 0) {
        e.preventDefault();
        void deleteTabs(tabIds);
        return;
      }
      const ids = selectionInDraft();
      if (ids.length === 0) return;
      e.preventDefault();
      void deleteSelection(ids);
    }
  }
</script>

<svelte:window onkeydown={onKey} />

<!-- The one editing bar (Task 130, owner 2026-11-22): floating, pinned to the bottom of the screen. It sits
     over the page and takes no layout space, so every tile, folder and tab stays where view mode puts it.
     Below every dialog: it never covers one. While something is ticked (or a cut waits for its paste) the
     ticked row (SelectionBar) shows above the usual row, so the bar grows upward; it comes first in the Tab
     order, as it is what you just acted on. -->
<div class="edit-toolbar" role="toolbar" aria-label="Editing" bind:this={barEl}>
  <SelectionBar tabId={tabId || null} />
  <div class="controls">
    <div class="group">
      <Button variant="secondary" size="small" class="tb" aria-label="Add tile" title="Add tile" onclick={() => openDialog({ kind: 'tile', to: currentContainer(tabId) })}>
        <Icon icon="mdi:plus" width="16" /><span class="label-folds">Add tile</span>
      </Button>
      <Button variant="secondary" size="small" class="tb" aria-label="Add folder" title="Add folder" onclick={() => openDialog({ kind: 'folder', to: currentContainer(tabId) })}>
        <Icon icon="mdi:folder-plus" width="16" /><span class="label-folds">Add folder</span>
      </Button>
      <Button variant="secondary" size="small" class="tb" aria-label="Add tab" title="Add tab" onclick={onAddTab}>
        <Icon icon="mdi:tab-plus" width="16" /><span class="label-folds">Add tab</span>
      </Button>
    </div>
    {#if onEditDashboard}
      <div class="group">
        <!-- The dashboard's own edit button: a pencil and "Dashboard", the same button as its neighbours. -->
        <Button variant="secondary" size="small" class="tb" onclick={onEditDashboard} aria-label="Edit dashboard" title="Edit dashboard">
          <Icon icon="mdi:pencil" width="16" /><span class="label-folds">Dashboard</span>
        </Button>
      </div>
    {/if}
    <!-- Save is last, as in every dialog: the main action sits at the right-hand end. -->
    <div class="group">
      <!-- Its space is always reserved (an invisible copy, drawn by CSS), so no button moves when it appears. -->
      <span class="unsaved-slot">
        {#if $sessionBusy}
          <span class="unsaved" role="status">
            <Icon icon="mdi:circle-medium" width="18" />{$sessionBusy}
          </span>
        {:else if $dirty}
          <span class="unsaved" role="status">
            <Icon icon="mdi:circle-medium" width="18" />Unsaved changes
          </span>
        {/if}
      </span>
      <Button variant="secondary" size="small" class="tb" aria-label={ACTIONS.undo.label} onclick={undo} disabled={!canUndo || !!$sessionBusy}
        title={!canUndo && $session?.undoDropped ? `Nothing more to undo: Undo keeps your last ${UNDO_CAP} changes` : undoesMove ? 'Undo the move to another dashboard: puts both dashboards back (Ctrl+Z)' : 'Undo (Ctrl+Z)'}>
        <Icon icon={ACTIONS.undo.icon} width="16" /><span class="label-folds">{ACTIONS.undo.label}</span>
      </Button>
      <Button variant="secondary" size="small" class="tb" aria-label={ACTIONS.redo.label} onclick={redo} disabled={!canRedo || !!$sessionBusy} title="Redo (Ctrl+Shift+Z or Ctrl+Y)">
        <Icon icon={ACTIONS.redo.icon} width="16" /><span class="label-folds">{ACTIONS.redo.label}</span>
      </Button>
      <Button variant="secondary" size="small" class="tb" aria-label={ACTIONS.discard.label} onclick={() => discard()} disabled={!$dirty || saving} title="Discard all unsaved changes">
        <Icon icon={ACTIONS.discard.icon} width="16" /><span class="label-folds">{ACTIONS.discard.label}</span>
      </Button>
      <span class="save-slot">
        <!-- While a save is in flight it says so (a big dashboard on a small server takes seconds). Both
             labels share one cell, so the button keeps its width and nothing beside it moves. -->
        <Button variant="primary" size="small" class={saving ? "tb saving" : "tb"} onclick={doSave} disabled={!$dirty || saving} aria-busy={saving} title="Save (Ctrl+S)">
          {#if saving}
            <Icon icon="mdi:loading" width="16" class="spin" />
          {:else}
            <Icon icon={ACTIONS.save.icon} width="16" />
          {/if}
          <span class="label-stack">
            <span class:shown={!saving} aria-hidden={saving}>{ACTIONS.save.label}</span>
            <span class:shown={saving} aria-hidden={!saving}>{ACTIONS.save.busyLabel}</span>
          </span>
        </Button>
        <!-- Drawn only while its flourish plays (invisible otherwise); the toast says "Changes saved" either way. -->
        <span class="saved-tick" data-saved-tick aria-hidden="true" bind:this={tickEl}><Icon icon="mdi:check-circle-outline" width="20" /></span>
      </span>
    </div>
  </div>
  <!-- A failed background image per level: compact, inside the toolbar, never moving the page. -->
  <div class="notes">
    <BackgroundFailedBadge background={dashboardBackground} editing level="dashboard" placement="inline" label="(dashboard)" />
    <BackgroundFailedBadge background={tabBackground} editing level="tab" placement="inline" label="(this tab)" />
    {#if $canvasStacked}
      <p class="narrow-hint" role="note">
        <Icon icon="mdi:information-outline" width="16" /><span>{NARROW_HINT}</span>
      </p>
    {/if}
  </div>
</div>

<style>
  .edit-toolbar {
    /* Floating: fixed to the bottom of the screen, over the page (it reserves no layout space; the
       canvas panel's bottom padding, the same in both modes, lets the last row scroll clear of it). */
    position: fixed;
    left: 50%;
    bottom: 0.75rem;
    transform: translateX(-50%);
    /* Above the page and the navbar, below every dialog, menus and toasts. */
    z-index: var(--z-edit-toolbar);
    box-sizing: border-box;
    width: max-content;
    max-width: calc(100vw - 1rem);
    display: flex;
    flex-direction: column;
    align-items: stretch;
    gap: 0.35rem;
    padding: 0.5rem 0.75rem;
    background: var(--bg-secondary);
    border: 1px solid var(--border);
    border-radius: 0.75rem;
    box-shadow: 0 6px 24px var(--shadow);
  }
  .controls {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: center;
    gap: 0.5rem 1rem;
    min-width: 0;
  }
  .notes {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: center;
    gap: 0.35rem 0.5rem;
    min-width: 0;
  }
  /* Nothing to say: no empty strip. */
  .notes:not(:has(> *)) {
    display: none;
  }
  .group {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.4rem;
  }
  /* The buttons are the shared page buttons (btn-secondary / btn-primary, small: app.css), so the
     toolbar's Undo, Discard and Save look exactly like Tab order's. Only layout lives here. */
  .edit-toolbar :global(.tb) {
    white-space: nowrap;
  }
  .save-slot {
    position: relative;
    display: inline-flex;
  }
  .saved-tick {
    position: absolute;
    top: -0.55rem;
    right: -0.55rem;
    display: inline-flex;
    color: var(--on-status-solid);
    background: var(--success-solid);
    border-radius: 50%;
    padding: 1px;
    opacity: 0;
    pointer-events: none;
    box-shadow: 0 2px 6px rgba(0, 0, 0, 0.35);
  }
  .edit-toolbar :global(.tb:focus-visible) {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }
  .label-stack {
    display: inline-grid;
  }
  .label-stack > span {
    grid-area: 1 / 1;
    visibility: hidden;
  }
  .label-stack > span.shown {
    visibility: visible;
  }
  .narrow-hint {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    margin: 0;
    color: var(--text-secondary);
    font-size: var(--font-tiny);
  }
  .unsaved-slot {
    display: inline-grid;
    align-items: center;
  }
  .unsaved-slot::before,
  .unsaved-slot::after {
    /* The reserved width: the icon (18px) and the longer of its two texts, invisible. */
    content: 'Unsaved changes';
    grid-area: 1 / 1;
    visibility: hidden;
    padding-left: 18px;
    font-size: var(--font-small);
    font-weight: 600;
    white-space: nowrap;
  }
  .unsaved-slot::after {
    content: 'Undoing the move\2026';
  }
  .unsaved-slot > .unsaved {
    grid-area: 1 / 1;
  }
  /* While an item is dragged or resized, the toolbar lets the pointer through: a cell under it
     still takes the drop (the drag engine hit-tests with elementFromPoint). */
  :global(body.hops-dragging) .edit-toolbar,
  :global(body.hops-resizing) .edit-toolbar {
    pointer-events: none;
    opacity: 0.4;
  }
  .unsaved {
    display: inline-flex;
    align-items: center;
    color: var(--color-warning-text);
    font-size: var(--font-small);
    font-weight: 600;
    white-space: nowrap;
  }
  /* Narrow screens (the phone width, 480 px and under: rulebook 61): the less-used buttons become icon-only
     (app.css .label-folds; their name stays their accessible name and tip), Save keeps its word, and the
     row wraps rather than scrolling sideways, so every button, Save above all, is always fully in view. */
  @media (max-width: 480px) {
    .edit-toolbar {
      left: 0.5rem;
      right: 0.5rem;
      bottom: 0.5rem;
      transform: none;
      width: auto;
      max-width: none;
      padding: 0.4rem 0.5rem;
    }
    .controls {
      gap: 0.4rem 0.5rem;
    }
    /* Comfortable touch targets on phones. */
    /* "Unsaved changes" keeps no reserved room here: it goes on a row of its own when it shows. */
    .unsaved-slot::before,
    .unsaved-slot::after {
      content: none;
    }
  }
  /* Comfortable touch targets wherever a finger is the pointer: phones, and portrait tablets too. */
  @media (pointer: coarse) {
    .edit-toolbar :global(.tb) {
      min-height: 2.5rem;
      min-width: 2.5rem;
    }
  }
</style>
