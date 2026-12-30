<script lang="ts">
  import { isWholeDashboard } from '#lib/types/layout.ts';
  import OneIcon from '#lib/components/shared/OneIcon.svelte';
  import { countWords, formatCount } from '#lib/utils/formatCount.ts';
  import { suggestDashboardPath, dashboardPathProblem } from '#lib/utils/dashboardPath.ts';
  import ActionButton from '#lib/components/shared/ActionButton.svelte';
  // Discovery "Promote to tiles": where the new tiles land. Pick a
  // tab (one folder per category is created there, an existing top-level
  // folder with that category's name is reused) or any existing folder at
  // any depth (every tile goes into it), from the same tree as Move/Copy; or
  // a new tab, or a new dashboard. A dashboard with an open edit session or an
  // unsaved (parked) draft is refused here, with the reason (beingEditedRefusal).
  import Modal from '../shared/Modal.svelte';
  import DestinationTree, { type TreeRow } from '../editor/DestinationTree.svelte';
  import { dashboards } from '#lib/stores/config.ts';
  import type { PromoteTarget } from '#lib/utils/api.ts';
  import type { PictureEntry } from '#lib/generated/wire.ts';
  import { beingEditedRefusal } from '#lib/stores/editSession.ts';

  /** A category in the selection: its ref, name, icon (its pointer with its entry; none: undefined) and count. */
  interface Category { ref: string; label: string; icon: PictureEntry | undefined; count: number }
  interface Props {
    /** How many tiles will be added. */
    count: number;
    /** The categories in the selection (with counts), for the preview. */
    categories: Category[];
    busy: boolean;
    onSubmit: (target: PromoteTarget) => void;
    onCancel: () => void;
  }
  let { count, categories, busy, onSubmit, onCancel }: Props = $props();

  type Mode = 'existing' | 'new-tab' | 'new-dashboard';
  let mode = $state<Mode>('existing');
  let chosen = $state('');
  let dest = $state<TreeRow | undefined>(undefined);
  let gone = $state(false);
  let newTabName = $state('');
  /** The first tab of a new dashboard: the same name the server gives one made in Settings › Dashboards. */
  const NEW_DASHBOARD_TAB = 'Home';
  let newDashName = $state('');
  // The one new-dashboard rule (as Settings › Dashboards' New dashboard): a name, and an address
  // made from it that can be changed.
  let newDashPath = $state('');
  let pathEdited = $state(false);
  const takenPaths = $derived($dashboards.map((d) => d.path ?? ''));
  $effect(() => {
    if (!pathEdited) newDashPath = newDashName.trim() ? suggestDashboardPath(newDashName, takenPaths) : '';
  });
  const pathProblem = $derived(mode === 'new-dashboard' && newDashName.trim() ? dashboardPathProblem(newDashPath, '', $dashboards) : '');
  // A new tab's dashboard: the same tree, dashboards only (as Move or copy chooses one for a whole tab).
  let tabDashChosen = $state('');
  let tabDashRow = $state<TreeRow | undefined>(undefined);
  function annotateDashboards(r: TreeRow) {
    r.selectable = r.kind === 'dashboard';
  }

  // Dashboards are only containers of tabs here; tabs and folders are targets.
  function annotate(r: TreeRow) {
    if (r.kind === 'dashboard') r.selectable = false;
  }

  const tiles = $derived(countWords(count, 'tile'));
  const tabDash = $derived(tabDashRow?.dashboardId ?? '');

  const target = $derived.by((): PromoteTarget | null => {
    if (mode === 'existing') {
      if (!dest || !dest.tabId) return null;
      return dest.folderId
        ? { dashboardId: dest.dashboardId, tabId: dest.tabId, folderId: dest.folderId }
        : { dashboardId: dest.dashboardId, tabId: dest.tabId };
    }
    if (mode === 'new-tab') return tabDash && newTabName.trim() ? { dashboardId: tabDash, newTab: { name: newTabName.trim() } } : null;
    // A new dashboard starts with one tab called Home, as Settings › Dashboards' New dashboard does (owner 2026-11-23).
    return newDashName.trim() && !pathProblem
      ? { newDashboard: { name: newDashName.trim(), path: newDashPath.trim() }, newTab: { name: NEW_DASHBOARD_TAB } }
      : null;
  });

  /** Why Add is off, said beside it (rulebook 18: a disabled button says why). */
  const whyNot = $derived.by((): string => {
    if (target) return '';
    if (mode === 'existing') return 'Choose a tab or folder above.';
    if (mode === 'new-tab' && !tabDash) return 'Choose a dashboard above.';
    if (mode === 'new-dashboard' && !newDashName.trim()) return 'Type a name for the new dashboard.';
    if (mode === 'new-dashboard' && pathProblem) return 'Give the new dashboard an address that can be used.';
    return 'Type a name for the new tab.';
  });

  /** A refused Add (the target dashboard is being edited), shown above the buttons. */
  let problem = $state('');

  function submit() {
    if (!target || busy) return;
    problem = '';
    const id = target.dashboardId;
    if (id) {
      const name = $dashboards.find((d) => d.id === id)?.name ?? '';
      problem = beingEditedRefusal(id, name, 'Not added', 'add the tiles');
      if (problem) return;
    }
    onSubmit(target);
  }
</script>

<!-- While the tiles are being added it can't be closed: closing wouldn't stop it (as Edit dashboard). -->
<Modal id="promote" title={`Add ${tiles} to a dashboard`} titleIcon="mdi:view-dashboard-outline" onClose={onCancel} onBeforeClose={() => !busy} size="medium">
  <div class="body">
    <fieldset class="where">
      <legend>Where should the tiles go?</legend>
      <label><input type="radio" name="promote-mode" value="existing" bind:group={mode} /> A tab or folder</label>
      <label><input type="radio" name="promote-mode" value="new-tab" bind:group={mode} /> A new tab on an existing dashboard</label>
      <label><input type="radio" name="promote-mode" value="new-dashboard" bind:group={mode} /> A new dashboard</label>
    </fieldset>

    {#if mode === 'existing'}
      <span class="field-label" id="promote-tree-lbl">Destination</span>
      {#if $dashboards.length === 0}
        <p class="why" role="status">There are no dashboards yet — choose "A new dashboard".</p>
      {:else}
        <DestinationTree
          dashboards={$dashboards.filter(isWholeDashboard)}
          {annotate}
          labelledby="promote-tree-lbl"
          idPrefix="promote"
          bind:chosen
          bind:selected={dest}
          bind:gone
        />
      {/if}
      {#if gone}
        <p class="why" role="status">That destination no longer exists. Choose another.</p>
      {/if}
    {:else}
      {#if mode === 'new-tab'}
        <div class="field">
          <span class="field-label" id="promote-dash-lbl">Dashboard</span>
          <DestinationTree
            dashboards={$dashboards.filter(isWholeDashboard)}
            annotate={annotateDashboards}
            labelledby="promote-dash-lbl"
            idPrefix="promote-dash"
            dashboardsOnly
            bind:chosen={tabDashChosen}
            bind:selected={tabDashRow}
          />
        </div>
      {:else}
        <div class="field">
          <label for="promote-new-dash">New dashboard name</label>
          <input id="promote-new-dash" type="text" placeholder="e.g. Media" bind:value={newDashName} autocomplete="off" />
        </div>
        <div class="field">
          <label for="promote-new-path">Address</label>
          <input
            id="promote-new-path"
            type="text"
            placeholder="e.g. /media"
            bind:value={newDashPath}
            oninput={() => (pathEdited = true)}
            autocomplete="off"
            aria-invalid={pathProblem ? 'true' : undefined}
            aria-describedby={pathProblem ? 'promote-new-path-error promote-new-path-hint' : 'promote-new-path-hint'}
          />
          {#if pathProblem}<p class="field-error" id="promote-new-path-error" role="alert">{pathProblem}.</p>{/if}
          <small class="hint" id="promote-new-path-hint">Made from the name; change it if you like.</small>
        </div>
      {/if}
      {#if mode === 'new-tab'}
        <div class="field">
          <label for="promote-new-tab">New tab name</label>
          <input id="promote-new-tab" type="text" bind:value={newTabName} autocomplete="off" />
        </div>
      {:else}
        <p class="hint" data-testid="promote-home-tab">The new dashboard starts with one tab, {NEW_DASHBOARD_TAB}, like any new dashboard. Rename it later if you like.</p>
      {/if}
    {/if}

    <div class="preview">
      {#if mode === 'existing' && dest?.folderId}
        <p>All {tiles} go into the folder "{dest.label}".</p>
      {:else}
        <p>Each category becomes a folder in the tab (a top-level folder with that name is reused):</p>
        <div class="chips">
          {#each categories as c (c.ref)}
            <span class="chip"><OneIcon icon={c.icon} size={16} /><span>{c.label}</span><span class="n">{formatCount(c.count)}</span></span>
          {/each}
        </div>
      {/if}
    </div>
    {#if problem}<p class="problem" role="alert" data-testid="promote-problem">{problem}</p>{/if}
    {#if whyNot}<p class="hint" id="promote-why" data-testid="promote-why">{whyNot}</p>{/if}
  </div>
  {#snippet footer()}
    <div class="actions">
      <ActionButton action="cancel" onclick={onCancel} disabled={busy} />
      <ActionButton action="add" busy={busy} disabled={!target} title={whyNot || undefined} aria-describedby={whyNot ? 'promote-why' : undefined} onclick={submit} />
    </div>
  {/snippet}
</Modal>

<style>
  .problem { margin: 0 0 0.5rem; color: var(--color-error-text); font-size: var(--font-small); }
  .body { display: flex; flex-direction: column; gap: 0.75rem; }
  .where { border: 0; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 0.35rem; }
  .where legend { margin-bottom: 0.25rem; }
  .where label { display: inline-flex; align-items: center; gap: 0.4rem; cursor: pointer; }
  .field { display: flex; flex-direction: column; gap: 0.3rem; }
  .why { margin: 0; color: var(--color-warning-text); font-size: var(--font-small); }
  .preview p { margin: 0 0 0.4rem; color: var(--text-secondary); font-size: var(--font-small); }
  .chips { display: flex; flex-wrap: wrap; gap: 0.4rem; }
  .chip {
    display: inline-flex; align-items: center; gap: 0.3rem; padding: 0.2rem 0.55rem;
    border: 1px solid var(--border); border-radius: 999px; font-size: var(--font-tiny);
  }
  .chip .n { color: var(--text-secondary); }
  .actions { display: flex; justify-content: flex-end; gap: 0.5rem; width: 100%; }
</style>
