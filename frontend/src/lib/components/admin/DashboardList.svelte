<script lang="ts">
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import {
    config, configError, dashboards, loadConfig, createDashboard, deleteDashboard, dashboardHref,
    reorderDashboards, duplicateDashboard
  } from '$lib/stores/config';
  import { confirm } from '$lib/stores/confirmModal';
  import { beingEditedRefusal, dashboardsBeingEdited } from '$lib/stores/editSession';
  import { animationsAllowed } from '$lib/editor/drag/dropAnimation';
  import { toast } from '$lib/stores/toast';
  import { goto } from '$app/navigation';
  import { exportDashboards } from '$lib/utils/exportDashboards';
  import { MigrationFailedError } from '$lib/utils/api';
  import { sameOrder } from '$lib/editor/tabOrder';
  import type { LayoutDashboard } from '$lib/types/layout';
  import { tick, untrack } from 'svelte';
  import { get } from 'svelte/store';
  import Icon from '@iconify/svelte';
  import ImportModal from './ImportModal.svelte';
  import OrderList from './OrderList.svelte';
  import { suggestDashboardPath } from '$lib/utils/dashboardPath';
  import QRCodeModal from './QRCodeModal.svelte';
  import DashboardEditModal from '$lib/components/editor/DashboardEditModal.svelte';

  // Settings › Dashboards. Every row action writes straight away through its own endpoint (create,
  // the Edit dashboard dialog's save at the stored revision, delete with the revision); a refusal is
  // shown and the form or dialog stays as it was, so nothing unsaved ever looks saved.
  //
  // The list is also where the dashboards are put in order, in THE order list Tab order uses
  // (OrderList): move, tick several, Sort by name, Undo, Discard and one Save. The order is the one
  // thing here that waits for Save; leaving with it unsaved asks first. It is not dashboard content
  // (no revision is bumped and it is never part of an edit session), so a dashboard being edited does
  // not stop it, and when the same dashboards were put in another order elsewhere the last Save wins
  // (the guide says so). When dashboards are created, imported or deleted (here or elsewhere) while
  // the order is unsaved, the unsaved order follows at once: a deleted one drops out, a new one joins
  // the end (a Duplicate's copy: right after its original, as stored), and the page says which. So
  // Save never brings a deleted dashboard back nor leaves a new one out.

  /** The dashboard whose Edit dashboard dialog is open (saves straight to the server). */
  let editingId = $state<string | null>(null);
  let showImport = $state(false);
  let exportingId = $state<string | null>(null);
  let exportingAll = $state(false);
  let qrDashboard = $state<LayoutDashboard | null>(null);
  let creatingNew = $state(false);
  let newName = $state('');
  let newPath = $state('');
  // The path follows the name until the user types in the path field themselves.
  let pathEdited = $state(false);
  let busy = $state(false);

  // ---- The order ----
  const byId = $derived(new Map($dashboards.map((d) => [d.id, d])));
  const names = $derived(new Map($dashboards.map((d) => [d.id, d.name])));
  const storedIds = $derived($dashboards.map((d) => d.id));
  /** The working order (dashboard ids). `saved` is the stored order; Discard returns to it. */
  let order = $state<string[]>([]);
  let saved = $state<string[]>([]);
  let saving = $state(false);
  let problem = $state('');
  let list = $state<OrderList>();
  const dirty = $derived(!sameOrder(order, saved));
  /** Dashboards that joined or left the unsaved order (by name), said under the list until it is saved or discarded. */
  let joined = $state<string[]>([]);
  let left = $state<string[]>([]);
  /** Duplicates that joined the unsaved order right after their originals. */
  let copiedIn = $state<string[]>([]);
  /** The names last seen, so a dashboard that is gone can still be named. */
  let lastNames = new Map<string, string>();

  // Follow the stored list. With nothing unsaved the order is the stored one. With an unsaved
  // order the user's arrangement stays, minus dashboards that are gone, plus new ones at the end.
  $effect(() => {
    const ids = storedIds;
    const current = names;
    untrack(() => {
      if (!dirty) {
        order = ids;
        saved = ids;
        // Undo may still hold earlier arrangements (moved and moved back): they follow too.
        list?.follow(ids, copyAnchors(ids));
      } else {
        const have = new Set(ids);
        const kept = order.filter((id) => have.has(id));
        const known = new Set(kept);
        const added = ids.filter((id) => !known.has(id));
        const removed = order.filter((id) => !have.has(id));
        const next = [...kept];
        const afterOriginal: string[] = [];
        for (const id of added) {
          // A Duplicate's copy is stored right after its original: it joins the unsaved order there.
          const before = ids[ids.indexOf(id) - 1];
          const at = before !== undefined && duplicating.has(before) ? next.indexOf(before) : -1;
          if (at >= 0) {
            next.splice(at + 1, 0, id);
            afterOriginal.push(id);
          } else next.push(id);
        }
        order = next;
        saved = ids;
        list?.follow(order, new Map(afterOriginal.map((id) => [id, ids[ids.indexOf(id) - 1]])));
        if (dirty) {
          joined = [...joined, ...added.filter((id) => !afterOriginal.includes(id)).map((id) => current.get(id) ?? id)];
          copiedIn = [...copiedIn, ...afterOriginal.map((id) => current.get(id) ?? id)];
          left = [...left, ...removed.map((id) => lastNames.get(id) ?? id)];
        }
      }
      lastNames = new Map(current);
    });
  });
  // Saved or discarded: nothing left to say about the unsaved order.
  $effect(() => {
    if (!dirty) {
      untrack(() => {
        joined = [];
        copiedIn = [];
        left = [];
      });
    }
  });

  const idSet = (ids: string[]) => [...ids].sort();

  /** New ids stored right after a dashboard being duplicated: each copy's original. */
  function copyAnchors(ids: string[]): Map<string, string> {
    const out = new Map<string, string>();
    ids.forEach((id, i) => {
      if (i > 0 && duplicating.has(ids[i - 1]) && !lastNames.has(id)) out.set(id, ids[i - 1]);
    });
    return out;
  }

  async function save() {
    if (saving || !dirty) return;
    problem = '';
    saving = true;
    const attempt = order;
    try {
      await reorderDashboards(attempt);
      saved = attempt;
      list?.settle(false);
      toast.success('Dashboard order saved');
    } catch (e) {
      problem = e instanceof MigrationFailedError
        ? 'Not saved: HOPS could not read its stored configuration. Your order is kept.'
        : `Not saved: ${e instanceof Error && e.message ? e.message.trim().replace(/\.+$/, '') : 'the request failed'}. Your order is kept.`;
      if (!(e instanceof MigrationFailedError)) await afterRefusal(attempt);
    } finally {
      saving = false;
    }
  }

  /**
   * A refused Save may mean dashboards were added or deleted somewhere else and this page has not
   * heard yet: read the list again. If it changed, the unsaved order has already followed it
   * (above), so say that instead of the server's "reload".
   */
  async function afterRefusal(attempt: string[]) {
    const before = get(config);
    try {
      await loadConfig({ quiet: true, background: true });
    } catch {
      /* said below: nothing new arrived */
    }
    await tick();
    if (get(config) === before) {
      // The re-read did not land: never leave a "reload" hint that would lose the order.
      problem = `${problem.replace(/ Your order is kept\.$/, '').replace(/\.? *Reload and try again\.?$/i, '').replace(/\.$/, '')}. The list could not be read again to check for changes made elsewhere. Your order is kept: click Save again, or Discard.`;
      return;
    }
    if (!sameOrder(idSet(attempt), idSet(get(dashboards).map((d) => d.id)))) {
      problem = 'Not saved: dashboards were added or deleted somewhere else. Your order is kept, with the changes listed below. Check it and click Save again.';
    }
  }

  // ---- Duplicate (straight away) ----
  /** The dashboards being duplicated right now (their copies join an unsaved order after them). */
  const duplicating = new Set<string>();
  let duplicatingId = $state<string | null>(null);
  const COPY_MARK_MS = 1500; // Task 31's new-copy outline (Dashboard.markCopies)

  async function handleDuplicate(dashboard: LayoutDashboard) {
    if (duplicatingId) return;
    // Reading is enough, so a dashboard being edited can be copied: its SAVED version is.
    const unsavedHere = dashboardsBeingEdited().has(dashboard.id);
    duplicatingId = dashboard.id;
    duplicating.add(dashboard.id);
    let copy: { id: string; name: string; path: string };
    try {
      copy = await duplicateDashboard(dashboard.id);
    } catch {
      return; // not duplicated; the store already said why
    } finally {
      await tick(); // the list has followed the stored one (the copy after its original) first
      duplicating.delete(dashboard.id);
      duplicatingId = null;
    }
    const note = unsavedHere ? ' It copied the saved version: your unsaved changes aren\'t in the copy.' : '';
    toast.add({
      type: 'success',
      message: `Duplicated "${dashboard.name}" as "${copy.name}", at ${copy.path}.${note}`,
      duration: note ? 10000 : 6000,
      action: { label: 'Open', onClick: () => void goto(dashboardHref(copy.path)) }
    });
    await tick();
    await markCopy(copy.id);
  }

  /** The new row's brief outline (the editor's new-copy mark; still when motion is off). */
  async function markCopy(id: string) {
    // A Find that hides the new row is cleared, so the row can be shown.
    if (list?.showRow(id)) await tick();
    const el = document.querySelector<HTMLElement>(`[data-dashboard-row="${CSS.escape(id)}"]`);
    if (!el) return;
    const motion = animationsAllowed(id);
    el.scrollIntoView?.({ block: 'nearest', behavior: motion ? 'smooth' : 'auto' });
    el.setAttribute('data-copy-hit', motion ? 'pulse' : 'still');
    setTimeout(() => el.removeAttribute('data-copy-hit'), COPY_MARK_MS);
  }

  // ---- Row actions (straight away) ----
  async function handleNew() {
    creatingNew = true;
    newName = '';
    newPath = '';
    pathEdited = false;
    // Programmatic focus after the next render — friendlier than `autofocus`
    // which steals focus mid-page-read for screen-reader users (WCAG 2.4.3).
    await tick();
    document.getElementById('new-name')?.focus();
  }

  function cancelNew() {
    creatingNew = false;
    newName = '';
    newPath = '';
  }

  async function saveNew() {
    if (!newName.trim() || busy) return;
    busy = true;
    try {
      await createDashboard(newName.trim(), newPath.trim() || suggestedPath());
    } catch {
      return; // not created; the store already showed why. Keep the form as-is.
    } finally {
      busy = false;
    }
    cancelNew();
  }

  function suggestedPath() {
    return suggestDashboardPath(newName, $dashboards.map((d) => d.path));
  }

  function onNewNameInput() {
    if (!pathEdited) newPath = newName.trim() ? suggestedPath() : '';
  }

  /** Refused (before and after the question) while this dashboard has an open edit session or draft. */
  function deleteRefused(dashboard: LayoutDashboard): boolean {
    const why = beingEditedRefusal(dashboard.id, dashboard.name, 'Not deleted', 'delete the dashboard');
    if (why) toast.error(why, 0);
    return !!why;
  }

  async function handleDelete(dashboard: LayoutDashboard) {
    if (deleteRefused(dashboard)) return;
    const confirmed = await confirm({
      title: 'Delete dashboard',
      message: `Delete "${dashboard.name}" with all its tabs, folders and tiles? This can't be undone.`,
      confirmText: 'Delete',
      confirmStyle: 'danger'
    });
    if (!confirmed || deleteRefused(dashboard)) return;
    try {
      await deleteDashboard(dashboard.id);
    } catch {
      // not deleted; the store already raised a toast/banner.
    }
  }

  async function openDashboard(dashboard: LayoutDashboard) {
    // Land on the dashboard in view mode. Admins toggle edit mode from the
    // navbar when they actually want to make changes — auto-enabling it on
    // arrival meant a stray click could change tiles before the admin had
    // even looked at the dashboard.
    await goto(dashboardHref(dashboard.path));
  }

  /** Every dashboard in one file (dashboards only: not a backup), which Import reads back. */
  async function handleExportAll() {
    exportingAll = true;
    try {
      await exportDashboards('all');
    } finally {
      exportingAll = false;
    }
  }

  async function handleExport(dashboard: LayoutDashboard) {
    exportingId = dashboard.id;
    try {
      await exportDashboards({ id: dashboard.id, name: dashboard.name });
    } finally {
      exportingId = null;
    }
  }
</script>

<div class="dashboard-list">
  <div class="list-header">
    <h2>Dashboards</h2>
    <div class="header-actions">
      <button onclick={() => showImport = true} class="btn-secondary">
        <Icon icon="mdi:tray-arrow-down" width="20" />
        Import
      </button>
      <button onclick={handleExportAll} class="btn-secondary" disabled={exportingAll || $dashboards.length === 0}>
        <Icon icon={exportingAll ? 'mdi:loading' : 'mdi:tray-arrow-up'} width="20" class={exportingAll ? 'spin' : ''} />
        Export all
      </button>
      <button onclick={handleNew} class="btn-primary">
        <Icon icon="mdi:plus" width="20" />
        New dashboard
      </button>
    </div>
  </div>

  <p class="export-note" data-testid="export-all-note">
    <strong>Export all</strong> saves every dashboard in one file, which Import reads back. It is not a backup:
    a backup is the whole app (settings, icons and so on), in <a href="/settings/backups">Backups</a>.
  </p>

  {#if creatingNew}
    <div class="dashboard-item card new-dashboard-form">
      <div class="dashboard-edit-form">
        <div class="edit-fields">
          <div class="field">
            <label for="new-name">Name</label>
            <input
              id="new-name"
              type="text"
              bind:value={newName}
              oninput={onNewNameInput}
              placeholder="e.g., Home"
            />
          </div>
          <div class="field">
            <label for="new-path">Address <span class="optional">(made from the name; change if needed)</span></label>
            <input
              id="new-path"
              type="text"
              bind:value={newPath}
              oninput={() => (pathEdited = true)}
              placeholder="/my-dashboard"
            />
          </div>
        </div>
        <div class="edit-actions">
          <ActionButton action="cancel" small onclick={cancelNew} />
          <ActionButton action="create" small onclick={saveNew} disabled={!newName.trim() || busy} busy={busy} />
        </div>
      </div>
    </div>
  {/if}

  {#if !$config && $configError}
    <!-- Never "No dashboards yet" when they could not be read. -->
    <div class="load-error" role="alert">
      <p>The dashboards could not be loaded: {$configError}</p>
      <button type="button" class="btn-secondary" onclick={() => loadConfig()}>Retry</button>
    </div>
  {:else if !$config}
    <p class="muted" role="status">Loading…</p>
  {:else if $dashboards.length > 0}
    {#if order.length > 1 || dirty}
      <p class="order-note" data-testid="order-note">
        <strong>Order:</strong> the top dashboard is the one HOPS opens first, and the dashboard menu in the top bar
        menu uses this order too. Drag a row by its handle, use a row's arrow buttons, or tick several rows
        and move them together. The order changes only when you click <strong>Save</strong> under the list;
        every other button on a row works straight away.
      </p>
    {/if}
    <OrderList
      bind:this={list}
      bind:order
      bind:saved
      bind:problem
      {names}
      noun="dashboard"
      rowAttr="data-dashboard-row"
      rowClass="dashboard-item"
      scroll={false}
      ordering={order.length > 1 || dirty}
      busy={saving}
      onSave={save}
    >
      {#snippet main(id)}
        {@const dashboard = byId.get(id)}
        {#if dashboard}
          <button class="dashboard-info" onclick={() => openDashboard(dashboard)} title="Open dashboard">
            <h3>{dashboard.name}</h3>
            <p class="path">{dashboard.path}</p>
            <p class="meta">{dashboard.tabs.length} {dashboard.tabs.length === 1 ? 'tab' : 'tabs'}</p>
          </button>
        {/if}
      {/snippet}
      {#snippet actions(id)}
        {@const dashboard = byId.get(id)}
        {#if dashboard}
          <span class="dashboard-actions" data-dashboard-id={dashboard.id}>
            <button onclick={() => (editingId = dashboard.id)} class="btn-secondary" aria-label="Edit dashboard {dashboard.name}" title="Edit dashboard">
              <Icon icon="mdi:pencil" width="20" />
            </button>
            <a href="/settings/dashboards/tab-order/{encodeURIComponent(dashboard.id)}" class="btn-secondary" aria-label="Tab order for {dashboard.name}" title="Tab order">
              <Icon icon="mdi:sort" width="20" />
            </a>
            <button
              onclick={() => handleDuplicate(dashboard)}
              class="btn-secondary"
              aria-label="Duplicate {dashboard.name}"
              title="Duplicate"
              disabled={duplicatingId !== null}
            >
              <Icon icon={duplicatingId === dashboard.id ? 'mdi:loading' : 'mdi:content-duplicate'} width="20" class={duplicatingId === dashboard.id ? 'spin' : ''} />
            </button>
            <button onclick={() => handleExport(dashboard)} class="btn-secondary" aria-label="Export {dashboard.name}" title="Export" disabled={exportingId === dashboard.id}>
              {#if exportingId === dashboard.id}
                <Icon icon="mdi:loading" width="20" class="spin" />
              {:else}
                <Icon icon="mdi:tray-arrow-up" width="20" />
              {/if}
            </button>
            <button
              onclick={() => (qrDashboard = dashboard)}
              class="btn-secondary"
              title="Show QR code (scan with phone)"
              aria-label="Show QR code for {dashboard.name}"
            >
              <Icon icon="mdi:qrcode" width="20" />
            </button>
            <a href={dashboardHref(dashboard.path)} target="_blank" class="btn-secondary" aria-label="Open {dashboard.name} in a new tab" title="Open in new tab">
              <Icon icon="mdi:open-in-new" width="20" />
            </a>
            <button onclick={() => handleDelete(dashboard)} class="btn-danger" aria-label="Delete {dashboard.name}" title="Delete">
              <Icon icon="mdi:trash-can" width="20" />
            </button>
          </span>
        {/if}
      {/snippet}
    </OrderList>
    {#if dirty && (joined.length || copiedIn.length || left.length)}
      <div class="order-changes" role="status" data-testid="order-changes">
        {#if joined.length}<p>Added at the end of your unsaved order: {joined.join(', ')}.</p>{/if}
        {#if copiedIn.length}<p>Added right after its original in your unsaved order: {copiedIn.join(', ')}.</p>{/if}
        {#if left.length}<p>Deleted, so taken out of your unsaved order: {left.join(', ')}.</p>{/if}
      </div>
    {/if}
  {:else}
    <div class="empty-state">
      <Icon icon="mdi:view-dashboard-outline" width="64" />
      <p>No dashboards yet</p>
      <button onclick={handleNew} class="btn-primary">Create your first dashboard</button>
    </div>
  {/if}
</div>

{#if showImport}
  <ImportModal onClose={() => showImport = false} onImportSuccess={loadConfig} />
{/if}

{#if editingId}
  <DashboardEditModal dashboardId={editingId} saveTo="server" onClose={() => (editingId = null)} />
{/if}

{#if qrDashboard}
  <QRCodeModal dashboard={qrDashboard} onClose={() => (qrDashboard = null)} />
{/if}

<style>
  .dashboard-list {
    width: 100%;
  }

  .list-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 0.75rem;
    margin-bottom: 1.5rem;
  }

  h2 {
    margin: 0;
    font-size: 1.5rem;
  }

  .export-note {
    margin: -0.75rem 0 1.5rem;
    font-size: 0.875rem;
    color: var(--text-secondary);
  }

  .export-note a {
    color: var(--accent-text);
  }

  .header-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 0.75rem;
  }

  .muted {
    color: var(--text-secondary);
  }

  .load-error {
    color: var(--color-error, #ef4444);
  }

  .order-note {
    margin: 0 0 0.25rem;
    font-size: 0.875rem;
    line-height: 1.45;
    color: var(--text-secondary);
  }

  .order-changes p {
    margin: 0.4rem 0;
    font-size: 0.9rem;
    color: var(--color-warning, #f59e0b);
  }

  /* A row of the order list (OrderList draws the row; this page fills it). */
  .dashboard-list :global(.row.dashboard-item) {
    flex-wrap: wrap;
    padding: 0.75rem;
    gap: 0.75rem;
  }

  .dashboard-list :global(.row.dashboard-item .main) {
    flex: 1 1 10rem;
  }

  .dashboard-list :global(.row.dashboard-item .acts) {
    margin-left: auto;
    justify-content: flex-end;
  }

  /* The New dashboard form. */
  .dashboard-item {
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    padding: 1.5rem;
    gap: 1rem;
    min-width: 0;
  }

  .dashboard-info {
    flex: 1 1 14rem;
    min-width: 0;
    overflow-wrap: anywhere;
    text-align: left;
    background: transparent;
    border: none;
    cursor: pointer;
    padding: 0.5rem;
    margin: -0.5rem;
    border-radius: 0.5rem;
    transition: background 0.2s;
  }

  .dashboard-info:hover {
    background: var(--bg-tertiary);
  }

  .dashboard-info h3 {
    margin: 0 0 0.25rem 0;
    font-size: 1.125rem;
    color: var(--text-primary);
  }

  .path {
    margin: 0.25rem 0;
    color: var(--accent-text);
    font-size: 0.875rem;
    font-family: monospace;
  }

  .meta {
    margin: 0.5rem 0 0 0;
    color: var(--text-secondary);
    font-size: 0.875rem;
  }

  /* Wraps onto a second line when the row is narrow, so nothing runs past the edge. */
  .dashboard-actions {
    display: inline-flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: 0.5rem;
    max-width: 100%;
  }

  .dashboard-actions :global(.btn-secondary),
  .dashboard-actions .btn-danger {
    min-width: 44px;
    min-height: 44px;
    padding: 0;
  }

  .dashboard-edit-form {
    flex: 1;
    display: flex;
    flex-direction: column;
    gap: 1rem;
  }

  .edit-fields {
    display: flex;
    flex-wrap: wrap;
    gap: 1rem;
  }

  .field {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
  }

  .field label {
    font-size: 0.75rem;
    font-weight: 500;
    color: var(--text-secondary);
  }

  .field label .optional {
    font-weight: 400;
    opacity: 0.7;
  }

  .field input {
    width: 100%;
    padding: 0.5rem;
    border: 1px solid var(--border);
    border-radius: 0.375rem;
    background: var(--bg-secondary);
    color: var(--text-primary);
  }

  .edit-actions {
    display: flex;
    justify-content: flex-end;
    gap: 0.5rem;
  }

  /* Base .btn-primary, .btn-secondary, .btn-danger and .btn-sm styles are in app.css */
  /* The row's Delete is the one Delete look (red fill, bin): no local override. */

  .empty-state {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    padding: 4rem 2rem;
    text-align: center;
    color: var(--text-secondary);
  }

  .empty-state p {
    margin: 1rem 0 1.5rem 0;
  }

  @media (max-width: 640px) {
    .dashboard-item {
      flex-direction: column;
      align-items: flex-start;
    }

    /* The buttons go under the name, from the left. */
    .dashboard-list :global(.row.dashboard-item .acts) {
      flex-basis: 100%;
      margin-left: 0;
      justify-content: flex-start;
    }

    .dashboard-actions {
      justify-content: flex-start;
      flex-wrap: wrap;
    }

    .edit-fields {
      flex-direction: column;
    }
  }

  :global(.spin) {
    animation: spin 1s linear infinite;
  }

  @keyframes spin {
    from { transform: rotate(0deg); }
    to { transform: rotate(360deg); }
  }
</style>
