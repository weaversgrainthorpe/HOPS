<script lang="ts">
  // Settings › Dashboards › Dashboard order: the dashboards' display order (Settings, the navbar's
  // dashboard menu, "/"), in THE order list Tab order uses (OrderList): move, tick several, Sort by
  // name, Undo, Discard and one Save. Nothing is written until Save, and leaving with an unsaved
  // order asks first. The order is not dashboard content (no revision is bumped and it is never
  // part of an edit session), so a dashboard being edited does not stop it. When dashboards were
  // added or removed elsewhere since, Save sends nothing: the user's order is applied to the latest
  // list, says what changed, and waits for Save again.
  import { untrack } from 'svelte';
  import { get } from 'svelte/store';
  import { config, configError, dashboards, loadConfig, reorderDashboards } from '$lib/stores/config';
  import { MigrationFailedError } from '$lib/utils/api';
  import { mergeAfterConflict, sameOrder } from '$lib/editor/tabOrder';
  import { toast } from '$lib/stores/toast';
  import OrderList from './OrderList.svelte';

  const names = $derived(new Map($dashboards.map((d) => [d.id, d.name])));
  const storedIds = $derived($dashboards.map((d) => d.id));

  /** The working order (dashboard ids). `saved` is the stored order; Discard returns to it. */
  let order = $state<string[]>([]);
  let saved = $state<string[]>([]);
  let busy = $state(false);
  let problem = $state('');
  let list = $state<OrderList>();
  /** The dashboards (ids and names) the working copy started from (or was last merged onto). */
  let base = $state<{ id: string; name: string }[]>([]);

  const dirty = $derived(!sameOrder(order, saved));

  // Follow the stored order while nothing is unsaved (a save here, a change elsewhere, the config
  // arriving). With an unsaved order the user's arrangement stays; Save merges it onto the latest.
  $effect(() => {
    const ids = storedIds;
    untrack(() => {
      if (dirty) return;
      order = ids;
      saved = ids;
      base = get(dashboards).map((d) => ({ id: d.id, name: d.name }));
    });
  });

  async function save() {
    if (busy || !dirty) return;
    problem = '';
    const fresh = get(dashboards).map((d) => ({ id: d.id, name: d.name }));
    // Dashboards were added or removed since this order was made: never send it (the server
    // would refuse it); apply it to the latest list and ask for a check. The SAME dashboards put in
    // another order elsewhere meanwhile are not detected: the order has no revision, so the last
    // Save wins (a display order only; the guide says so).
    if (!sameOrder([...order].sort(), fresh.map((d) => d.id).sort())) {
      applyMerge(fresh);
      return;
    }
    busy = true;
    const attempt = order;
    try {
      await reorderDashboards(attempt);
      saved = attempt;
      base = fresh;
      list?.settle(false);
      toast.success('Dashboard order saved');
    } catch (e) {
      problem = e instanceof MigrationFailedError
        ? 'Not saved: HOPS could not read its stored configuration. Your order is kept.'
        : `Not saved: ${e instanceof Error && e.message ? e.message.trim().replace(/\.+$/, '') : 'the request failed'}. Your order is kept.`;
    } finally {
      busy = false;
    }
  }

  /** Re-apply the user's order to `fresh`; nothing is sent until Save is clicked again. */
  function applyMerge(fresh: { id: string; name: string }[]) {
    const user = order.map((id) => ({ id, name: base.find((d) => d.id === id)?.name ?? names.get(id) ?? id }));
    const m = mergeAfterConflict(user, fresh);
    saved = fresh.map((d) => d.id);
    base = fresh;
    order = m.order;
    list?.settle(true);
    const changes =
      (m.added.length ? ` — new dashboards added at the end: ${m.added.join(', ')}` : '') +
      (m.removed.length ? ` — dashboards no longer there: ${m.removed.join(', ')}` : '');
    const lead = 'Not saved: dashboards were added or removed somewhere else';
    problem = sameOrder(m.order, saved)
      ? `${lead}. They are already in your order, so there is nothing to save${changes}.`
      : `${lead}. Your order is kept and applied to the latest list${changes}. Check it and Save again.`;
  }
</script>

<section class="dashboard-order">
  {#if !$config && $configError}
    <!-- Never "Loading…" forever: the configuration could not be read. -->
    <div class="error" role="alert">
      <p>The dashboards could not be loaded: {$configError}</p>
      <button type="button" class="btn-secondary" onclick={() => loadConfig()}>Retry</button>
    </div>
  {:else if !$config}
    <p class="muted" role="status">Loading…</p>
  {:else if $dashboards.length === 0}
    <h2 class="section-title">Dashboard order</h2>
    <!-- Success with nothing in it is said, never shown as an empty list. -->
    <p>There are no dashboards yet, so there is nothing to order.</p>
    <p><a href="/settings/dashboards">Back to Settings › Dashboards</a></p>
  {:else if $dashboards.length < 2 && !dirty}
    <h2 class="section-title">Dashboard order</h2>
    <p>There is only one dashboard, so there is nothing to reorder.</p>
    <p><a href="/settings/dashboards">Back to Settings › Dashboards</a></p>
  {:else}
    <h2 class="section-title">Dashboard order <span class="count">({order.length} dashboards)</span></h2>
    <p class="muted">The order of the dashboards here, in the navbar's dashboard menu and for the first one HOPS opens. Drag a row by its handle, use the arrow buttons, or type a position. Tick several rows to move them together. Nothing changes until you Save.</p>
    <OrderList bind:this={list} bind:order bind:saved bind:problem {names} noun="dashboard" rowAttr="data-dashboard-row" {busy} onSave={save} />
  {/if}
</section>

<style>
  p { margin: 0.4rem 0; line-height: 1.45; }
  .muted { color: var(--text-secondary); font-size: 0.9rem; }
  .count { font-weight: normal; color: var(--text-secondary); font-size: 0.9em; }
  .error { color: var(--color-error, #ef4444); }
</style>
