<script lang="ts" module>
  /** The dashboards being deleted right now (one, or the ticked ones): their rows show it, and no other can be deleted until
   *  HOPS answers. Kept outside the page, so one left and opened again meanwhile still shows it. */
  let deletingIds = $state<string[]>([]);
</script>

<script lang="ts">
  import { errorReason, errorReasonInline, mayBeDone } from '#lib/utils/errors.ts';
  import { countWords } from '#lib/utils/formatCount.ts';
  import EmptyState from '#lib/components/shared/EmptyState.svelte';
  import ActionButton from '#lib/components/shared/ActionButton.svelte';
  import LoadError from '#lib/components/shared/LoadError.svelte';
  import {
    config, configError, dashboards, loadConfig, createDashboard, deleteDashboard, deleteDashboards, dashboardHref,
    reorderDashboards, duplicateDashboard
  } from '#lib/stores/config.ts';
  import { deleteDashboardsLabel, deleteDashboardsRefusal, describeDashboardsDelete } from '#lib/settings/deleteDashboards.ts';
  import { confirm } from '#lib/stores/confirmModal.ts';
  import { beingEditedRefusal, dashboardsBeingEdited, session, parkedDraft } from '#lib/stores/editSession.ts';
  import { animationsAllowed } from '#lib/editor/drag/dropAnimation.ts';
  import { toast } from '#lib/stores/toast.ts';
  import { goto } from '$app/navigation';
  import { exportDashboards } from '#lib/utils/exportDashboards.ts';
  import { sameOrder } from '#lib/editor/tabOrder.ts';
  import type { TreeDashboard } from '#lib/types/layout.ts';
  import { isWholeDashboard } from '#lib/types/layout.ts';
  import { tick, untrack } from 'svelte';
  import { get } from 'svelte/store';
  import Icon from '@iconify/svelte';
  import Button from '#lib/components/shared/Button.svelte';
  import ImportModal from './ImportModal.svelte';
  import OrderList from './OrderList.svelte';
  import { suggestDashboardPath } from '#lib/utils/dashboardPath.ts';
  import QRCodeModal from './QRCodeModal.svelte';
  import DashboardEditModal from '#lib/components/editor/DashboardEditModal.svelte';
  import TabOrderDialog from './TabOrderDialog.svelte';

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
  /** The dashboard whose Tab order dialog is open (its Save saves straight to the server). */
  let tabOrderId = $state<string | null>(null);
  const ONE_TAB = 'This dashboard has only one tab, so there is nothing to reorder.';
  /** Off with its reason for a one-tab dashboard (aria-disabled, still focusable): a click says why. */
  function openTabOrder(d: TreeDashboard) {
    if (d.tabs.length < 2) {
      toast.info(ONE_TAB);
      return;
    }
    tabOrderId = d.id;
  }
  let showImport = $state(false);
  let exportingId = $state<string | null>(null);
  let exportingAll = $state(false);
  let qrDashboard = $state<TreeDashboard | null>(null);
  let creatingNew = $state(false);
  let newName = $state('');
  let newPath = $state('');
  // The path follows the name until the user types in the path field themselves.
  let pathEdited = $state(false);
  let busy = $state(false);

  // ---- The order ----
  const byId = $derived(new Map($dashboards.filter(isWholeDashboard).map((d) => [d.id, d])));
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
      toast.success('Saved the dashboard order');
    } catch (e) {
      problem = mayBeDone(e) ? errorReason(e) : `Not saved: ${errorReasonInline(e)}. Your order is kept.`;
      await afterRefusal(attempt);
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
      /* nsf: allow The refusal is said below, since nothing new arrived. */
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

  async function handleDuplicate(dashboard: TreeDashboard) {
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
  function deleteRefused(dashboard: TreeDashboard): boolean {
    const why = beingEditedRefusal(dashboard.id, dashboard.name, 'Not deleted', 'delete the dashboard');
    if (why) toast.error(why, 0);
    return !!why;
  }

  async function handleDelete(dashboard: TreeDashboard) {
    if (deletingIds.length || deleteRefused(dashboard)) return;
    const confirmed = await confirm({
      title: `Delete "${dashboard.name}"?`,
      message: "All its tabs, folders and tiles go with it. This can't be undone.",
      confirmText: 'Delete',
      confirmStyle: 'danger'
    });
    if (!confirmed || deleteRefused(dashboard)) return;
    deletingIds = [dashboard.id];
    try {
      await deleteDashboard(dashboard.id);
    } catch {
      // nsf: allow Nothing was deleted, and the store has already shown a toast or banner.
    } finally {
      deletingIds = [];
    }
  }

  // ---- Delete the ticked dashboards (Task 129) ----
  // One request, all or none (deleteDashboards). An unsaved order is kept, as after a single Delete:
  // the deleted ones drop out of it and the page says so (the effect above).
  const tickedOf = (ids: string[]) =>
    ids.map((id) => byId.get(id)).filter((d): d is TreeDashboard => !!d);
  // What is being edited in this browser, kept current so the button's off state and reason are
  // never stale: this tab's session and parked draft are stores; the other tabs are asked again
  // whenever this page comes back to the front (the click and the question check again anyway).
  let presenceTick = $state(0);
  const beingEdited = $derived.by(() => {
    void $session;
    void $parkedDraft;
    void presenceTick;
    return dashboardsBeingEdited();
  });
  const deleteTicked = {
    label: deleteDashboardsLabel,
    offReason: (ids: string[]) => deleteDashboardsRefusal(tickedOf(ids), beingEdited),
    run: async (ids: string[], info: { hidden: number }) => {
      const ticked = tickedOf(ids);
      if (ticked.length !== ids.length) {
        toast.error('Not deleted: some of those dashboards are no longer on HOPS. Reload the page.', 0);
        return false;
      }
      const ask = describeDashboardsDelete(ticked, { hidden: info.hidden, total: $dashboards.length });
      const confirmed = await confirm({ ...ask, confirmStyle: 'danger' });
      if (!confirmed) return false;
      // Checked again after the question (an edit may have started meanwhile).
      const why = deleteDashboardsRefusal(ticked, dashboardsBeingEdited(), 'Not deleted');
      if (why) {
        toast.error(why, 0);
        return false;
      }
      deletingIds = ticked.map((d) => d.id);
      try {
        await deleteDashboards(deletingIds);
        return true;
      } catch {
        return false; // not known to be deleted; the store already said what happened
      } finally {
        deletingIds = [];
      }
    },
    get busy() {
      return deletingIds.length > 0;
    }
  };

  function onPresenceMaybeChanged() {
    presenceTick++;
  }

  async function openDashboard(dashboard: TreeDashboard) {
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

  async function handleExport(dashboard: TreeDashboard) {
    exportingId = dashboard.id;
    try {
      await exportDashboards({ id: dashboard.id, name: dashboard.name });
    } finally {
      exportingId = null;
    }
  }
</script>

<svelte:window onfocus={onPresenceMaybeChanged} />
<svelte:document onvisibilitychange={onPresenceMaybeChanged} />

<div class="dashboard-list">
  <header class="section-header">
    <h2 class="section-title">Dashboards</h2>
    <div class="section-actions">
      <Button variant="secondary" icon="mdi:import" onclick={() => (showImport = true)}>Import</Button>
      <Button variant="secondary" icon="mdi:export" loading={exportingAll} disabled={$dashboards.length === 0} onclick={handleExportAll}>Export all</Button>
      <Button icon="mdi:plus" onclick={handleNew} disabled={busy}>New dashboard</Button>
    </div>
  </header>

  <p class="lede" data-testid="export-all-note">
    Add, rename, reorder and delete your dashboards. <strong>Export all</strong> saves every dashboard in one file, which
    Import reads back. It is not a backup: a backup is a copy of everything in HOPS (dashboards, settings and the rest), in
    <a href="/settings/backups">Backups</a>.
  </p>

  {#if creatingNew}
    <div class="dashboard-item card new-dashboard-form">
      <div class="dashboard-edit-form" inert={busy}>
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
          <ActionButton action="cancel" small onclick={cancelNew} disabled={busy} />
          <ActionButton action="create" small onclick={saveNew} disabled={!newName.trim() || busy} busy={busy} />
        </div>
      </div>
    </div>
  {/if}

  {#if !$config && $configError}
    <!-- Never "No dashboards yet" when they could not be read. -->
    <LoadError what="the dashboards" error={$configError} onretry={() => loadConfig()} />
  {:else if !$config}
    <p class="muted" role="status">Loading…</p>
  {:else if $dashboards.length > 0}
    {#if order.length > 1 || dirty}
      <p class="order-note" data-testid="order-note">
        <strong>Order:</strong> the top dashboard is the one HOPS opens first, and the dashboard menu in the top bar
        uses this order too. Drag a row by its handle, use a row's arrow buttons, or tick several rows
        and move them together (or delete them together). The order changes only when you click <strong>Save</strong> under the list;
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
      ordering={order.length > 1 || dirty}
      busy={saving}
      onSave={save}
      deleting={deleteTicked}
    >
      {#snippet main(id)}
        {@const dashboard = byId.get(id)}
        {#if dashboard}
          <button class="dashboard-info" onclick={() => openDashboard(dashboard)} title="Open dashboard">
            <!-- Admin only (Task 93): the small mark beside the name. -->
            <span class="row-title">{dashboard.name}{#if dashboard.adminOnly === true}{' '}<span class="badge badge--neutral" data-admin-only>Admin only</span>{/if}</span>
            <p class="path">{dashboard.path}</p>
            <p class="meta">{countWords(dashboard.tabs.length, 'tab')}</p>
          </button>
        {/if}
      {/snippet}
      {#snippet actions(id)}
        {@const dashboard = byId.get(id)}
        {@const deletingThis = deletingIds.includes(id)}
        {#if dashboard}
          <span class="dashboard-actions" class:busy={deletingThis} data-dashboard-id={dashboard.id}>
            <ActionButton action="edit" iconOnly ariaLabel="Edit dashboard {dashboard.name}" title="Edit dashboard…" disabled={deletingThis} onclick={() => (editingId = dashboard.id)} />
            <Button variant="secondary" class="btn-icon"
              onclick={() => openTabOrder(dashboard)}
              disabled={deletingThis}
              title={dashboard.tabs.length < 2 ? ONE_TAB : 'Tab order…'}
              aria-label="Tab order for {dashboard.name}"
              aria-disabled={dashboard.tabs.length < 2 ? 'true' : undefined}
              aria-describedby={dashboard.tabs.length < 2 ? `tab-order-off-${dashboard.id}` : undefined}
              data-tab-order-button
            >
              <Icon icon="mdi:sort" width="18" />
            </Button>
            {#if dashboard.tabs.length < 2}<span class="sr-only" id="tab-order-off-{dashboard.id}">{ONE_TAB}</span>{/if}
            <ActionButton
              action="duplicate"
              iconOnly
              ariaLabel="Duplicate {dashboard.name}"
              busy={duplicatingId === dashboard.id}
              disabled={duplicatingId !== null || deletingThis}
              onclick={() => handleDuplicate(dashboard)}
            />
            <ActionButton action="export" iconOnly ariaLabel="Export {dashboard.name}" busy={exportingId === dashboard.id} disabled={deletingThis} onclick={() => handleExport(dashboard)} />
            <Button variant="secondary" class="btn-icon"
              onclick={() => (qrDashboard = dashboard)}
             
              title="Show QR code (scan with phone)"
              aria-label="Show QR code for {dashboard.name}"
            >
              <Icon icon="mdi:qrcode" width="18" />
            </Button>
            <!-- Open, in the same tab (Task 123): the icon of the tile pop-up's "Open in this tab" (PopupModal). -->
            <a href={dashboardHref(dashboard.path)} class="btn btn-secondary btn-icon" aria-label="Open {dashboard.name}" title="Open">
              <Icon icon="mdi:link" width="18" />
            </a>
            <ActionButton action="delete" iconOnly ariaLabel="Delete {dashboard.name}" busy={deletingThis} disabled={deletingIds.length > 0} onclick={() => handleDelete(dashboard)} />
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
    <EmptyState icon="mdi:view-dashboard-outline" text="No dashboards yet. Create one, or import dashboards from a file or another dashboard app.">
      {#snippet action()}<Button variant="primary" onclick={handleNew}>Create your first dashboard</Button>{/snippet}
    </EmptyState>
  {/if}
</div>

{#if showImport}
  <ImportModal onClose={() => showImport = false} onImportSuccess={loadConfig} />
{/if}

{#if editingId}
  <DashboardEditModal dashboardId={editingId} saveTo="server" onClose={() => (editingId = null)} />
{/if}

{#if tabOrderId}
  <TabOrderDialog dashboardId={tabOrderId} saveTo="server" onClose={() => (tabOrderId = null)} />
{/if}

{#if qrDashboard}
  <QRCodeModal dashboard={qrDashboard} onClose={() => (qrDashboard = null)} />
{/if}

<style>
  .dashboard-list {
    width: 100%;
  }

  .muted {
    color: var(--text-secondary);
  }

  .order-note {
    margin: 0 0 0.25rem;
    font-size: var(--font-small);
    line-height: 1.45;
    color: var(--text-secondary);
  }

  .order-changes p {
    margin: 0.4rem 0;
    font-size: var(--font-small);
    color: var(--color-warning-text);
  }

  /* A row of the order list (OrderList draws the row; this page fills it). */
  .dashboard-list :global(.row.dashboard-item) {
    flex-wrap: wrap;
    padding: 0.75rem;
    gap: 0.75rem;
  }

  /* Being deleted: as a backup's row (BackupsPanel). */
  .dashboard-list :global(.row.dashboard-item:has(.dashboard-actions.busy)) {
    opacity: 0.6;
  }

  .dashboard-list :global(.row.dashboard-item .main) {
    flex: 1 1 10rem;
  }

  .dashboard-list :global(.row.dashboard-item .acts) {
    margin-left: auto;
    justify-content: flex-end;
  }

  /* The New dashboard form. */
  .new-dashboard-form {
    margin-bottom: 1.25rem;
  }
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

  /* The row's name: a span (a heading isn't allowed inside a button), drawn as before. */
  .dashboard-info .row-title {
    display: block;
    font-weight: 700;
    margin: 0 0 0.25rem 0;
    font-size: 1.125rem;
    color: var(--text-primary);
  }

  .path {
    margin: 0.25rem 0;
    color: var(--accent-text);
    font-size: var(--font-small);
    font-family: var(--font-mono);
  }

  .meta {
    margin: 0.5rem 0 0 0;
    color: var(--text-secondary);
    font-size: var(--font-small);
  }

  /* Wraps onto a second line when the row is narrow, so nothing runs past the edge. */
  .dashboard-actions {
    display: inline-flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: 0.5rem;
    max-width: 100%;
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

  .field label .optional {
    font-weight: 400;
    color: var(--text-secondary);
  }

  .field input {
    width: 100%;
  }

  .edit-actions {
    display: flex;
    justify-content: flex-end;
    gap: 0.5rem;
  }

  /* Base .btn-primary, .btn-secondary, .btn-danger and .btn-sm styles are in app.css */
  /* The row's Delete is the one Delete look (red fill, bin): no local override. */

  @media (max-width: 480px) {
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
</style>
