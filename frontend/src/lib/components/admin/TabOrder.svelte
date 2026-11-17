<script lang="ts">
  import BackLink from '$lib/components/shared/BackLink.svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  // Settings › Dashboards › Tab order: a list for big reorders of one dashboard's tabs (moving one
  // tab a long way, or rearranging many). Nothing changes on the dashboard until Save, which is one
  // revision-checked save of that dashboard with only the tab order changed (the same operation the
  // editor uses). It is refused visibly while that dashboard is being edited, and when the
  // dashboard changed elsewhere the user's arrangement is kept and re-applied to the latest version.
  import { get } from 'svelte/store';
  import { config, configError, layoutFormProblem, noteMigrationFailure, applySavedLayout, showSaveWarning, loadConfig, findLayoutDashboard } from '$lib/stores/config';
  import { beingEditedRefusal } from '$lib/stores/editSession';
  import { saveDashboardV3, ConflictError, MigrationFailedError } from '$lib/utils/api';
  import { reorderTabs } from '$lib/editor/treeOps';
  import { mergeAfterConflict, sameOrder } from '$lib/editor/tabOrder';
  import { toast } from '$lib/stores/toast';
  import OrderList from './OrderList.svelte';

  let { dashboardId }: { dashboardId: string } = $props();

  const dash = $derived(findLayoutDashboard(dashboardId, $config));
  const nameOf = $derived(new Map((dash?.tabs ?? []).map((t) => [t.id, t.name])));

  /** The working order (tab ids). `saved` is the order stored on the server; Discard returns to it. */
  let order = $state<string[]>([]);
  let saved = $state<string[]>([]);
  let busy = $state(false);
  let problem = $state('');
  let ready = $state(false);
  let list = $state<OrderList>();
  /** The revision and tabs the working copy started from (or was last merged onto). */
  let base = $state<{ revision: number; tabs: { id: string; name: string }[] }>({ revision: 0, tabs: [] });

  // Take the dashboard's order once it is known; later config changes (a save, a reload) are
  // handled by the save itself, so a background refresh never throws the user's arrangement away.
  $effect(() => {
    if (!ready && dash) {
      const ids = dash.tabs.map((t) => t.id);
      order = ids;
      saved = ids;
      base = { revision: dash.revision, tabs: dash.tabs.map((t) => ({ id: t.id, name: t.name })) };
      ready = true;
    }
  });

  const dirty = $derived(!sameOrder(order, saved));

  async function save() {
    if (busy || !dash || !dirty) return;
    problem = '';
    // Refuse before anything is sent if this dashboard is open for editing.
    const editing = beingEditedRefusal(dash.id, dash.name, 'Not saved', 'save the tab order');
    if (editing) {
      problem = editing;
      return;
    }
    // Never write this layout form into a document of another version.
    const formProblem = layoutFormProblem(get(config));
    if (formProblem) {
      problem = formProblem;
      return;
    }
    const d = dash;
    // The page was loaded from another revision than the one the store holds now: the dashboard
    // changed under the user's arrangement. Never send it with the newer revision (that would
    // overwrite what was set elsewhere); merge onto the latest and ask for a check.
    if (d.revision !== base.revision) {
      applyMerge(d, 'Not saved: this dashboard was changed somewhere else');
      return;
    }
    busy = true;
    const attempt = order;
    try {
      const resp = await saveDashboardV3(d.id, reorderTabs(d, attempt), d.revision);
      applySavedLayout(resp);
      if (resp.warning) showSaveWarning(resp.warning);
      saved = attempt;
      const now = findLayoutDashboard(dashboardId, get(config));
      base = { revision: resp.revision, tabs: (now?.tabs ?? d.tabs).map((t) => ({ id: t.id, name: t.name })) };
      list?.settle(false);
      toast.success('Tab order saved');
    } catch (e) {
      if (e instanceof ConflictError) await afterConflict();
      else if (e instanceof MigrationFailedError) {
        noteMigrationFailure(e);
        problem = 'Not saved: HOPS could not read its stored configuration. Your order is kept.';
      } else problem = `Not saved: ${e instanceof Error ? e.message.trim().replace(/\.+$/, '') : 'the request failed'}. Your order is kept.`;
    } finally {
      busy = false;
    }
  }

  /** After a 409: reload the dashboard, then re-apply the user's arrangement to it. */
  async function afterConflict() {
    const oldRevision = base.revision;
    await loadConfig();
    const fresh = findLayoutDashboard(dashboardId, get(config));
    if (get(configError) || !fresh || fresh.revision === oldRevision) {
      problem = fresh && !get(configError)
        ? 'Not saved: this dashboard was changed somewhere else, but its latest version could not be read. Your order is kept. Try Save again.'
        : `Not saved: this dashboard was changed somewhere else, and its latest version could not be read${get(configError) ? ` (${get(configError)})` : ''}. Your order is kept. Reload the page before trying again.`;
      return;
    }
    applyMerge(fresh, 'Not saved: this dashboard was changed somewhere else');
  }

  /** Re-apply the user's order to `fresh`; nothing is sent until Save is clicked again. */
  function applyMerge(fresh: NonNullable<typeof dash>, lead: string) {
    const userTabs = order.map((id) => ({ id, name: base.tabs.find((t) => t.id === id)?.name ?? id }));
    const m = mergeAfterConflict(userTabs, fresh.tabs);
    saved = fresh.tabs.map((t) => t.id);
    base = { revision: fresh.revision, tabs: fresh.tabs.map((t) => ({ id: t.id, name: t.name })) };
    order = m.order;
    list?.settle(true);
    const changes =
      (m.added.length ? ` — new tabs added at the end: ${m.added.join(', ')}` : '') +
      (m.removed.length ? ` — tabs no longer there: ${m.removed.join(', ')}` : '');
    // The latest version may already be in the user's order: then Save is off, so don't ask for it.
    const same = sameOrder(m.order, saved);
    problem = same
      ? `${lead}. Its tabs are already in your order, so there is nothing to save${changes}.`
      : `${lead}. Your order is kept and applied to the latest version${changes}. Check it and Save again.`;
  }
</script>

<section class="tab-order">
  <!-- Not in the sidebar (it is opened from a dashboard's row): the way back, at the top, in every state. -->
  <BackLink href="/settings/dashboards" label="Dashboards" />
  {#if !dash && $configError}
    <h2 class="section-title">Tab order</h2>
    <!-- Never "Loading…" forever: the configuration could not be read. -->
    <div class="error" role="alert">
      <p>The dashboards could not be loaded: {$configError}</p>
      <ActionButton action="retry" onclick={() => loadConfig()} />
    </div>
  {:else if !dash && !$config}
    <h2 class="section-title">Tab order</h2>
    <p class="muted" role="status">Loading…</p>
  {:else if !dash}
    <h2 class="section-title">Tab order</h2>
    <p>This dashboard no longer exists. It may have been deleted.</p>
  {:else if dash.tabs.length < 2}
    <h2 class="section-title">Tab order: {dash.name}</h2>
    <p class="lede">This dashboard has only one tab, so there is nothing to reorder.</p>
  {:else}
    <h2 class="section-title">Tab order: {dash.name} <span class="count">({order.length} tabs)</span></h2>
    <p class="lede">Drag a row by its handle, use the arrow buttons, or type a position. Tick several rows to move them together. Nothing changes on the dashboard until you Save.</p>
    <OrderList bind:this={list} bind:order bind:saved bind:problem names={nameOf} noun="tab" rowAttr="data-tab-row" {busy} onSave={save} />
  {/if}
</section>

<style>
  p { margin: 0.4rem 0; line-height: 1.45; }
  .muted { color: var(--text-secondary); font-size: 0.9rem; }
  .count { font-weight: normal; color: var(--text-secondary); font-size: 0.9em; }
  .error { color: var(--color-error, #ef4444); }
</style>
