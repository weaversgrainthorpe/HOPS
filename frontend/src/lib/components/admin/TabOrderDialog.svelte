<script lang="ts">
  import { IF_IT_KEEPS_HAPPENING } from '#lib/utils/reportWhere.ts';
  import { errorReason, errorReasonInline, errorReasonShort, mayBeDone, notSaved } from '#lib/utils/errors.ts';
  import { countWords } from '#lib/utils/formatCount.ts';
  // THE Tab order dialog (Task 147): a list for big reorders of one dashboard's tabs (moving one tab
  // a long way, or rearranging many), in THE order list (OrderList, with its own Undo, Discard and
  // Save). It looks and works the same from both places it opens; only Save differs:
  //   - in edit mode (right-click a tab › Tab order…) it works on the edit session's DRAFT: Save puts
  //     the tabs in this order with the editor's apply('Reorder tabs'), as one step in the editor's
  //     Undo / Redo, and closes. Nothing is sent; the editor's Save saves the dashboard as usual.
  //   - on Settings › Dashboards (a row's Tab order button) Save is one revision-checked save of that
  //     dashboard with only the tab order changed. It is refused visibly while that dashboard is being
  //     edited, and when the dashboard changed elsewhere the user's order is kept and re-applied to the
  //     latest version (the dialog stays open, saying so). A save that went through closes it.
  // A dialog is closed, not navigated away from, so its list never joins the page's leave guard
  // (OrderList pageGuard={false}): ×, Escape or Cancel just closes it and the unsaved order is dropped,
  // as every HOPS dialog does. Not while its save is on its way: closing wouldn't stop it (as Edit dashboard).
  import { get } from 'svelte/store';
  import { config, layoutFormProblem, noteMigrationFailure, applySavedLayout, showSaveWarning, loadConfig, findLayoutDashboard, configError } from '#lib/stores/config.ts';
  import { apply, beingEditedRefusal, session } from '#lib/stores/editSession.ts';
  import { saveDashboard, ConflictError, MigrationFailedError } from '#lib/utils/api.ts';
  import { reorderTabs } from '#lib/editor/treeOps.ts';
  import { mergeAfterConflict, sameOrder } from '#lib/editor/tabOrder.ts';
  import { toast } from '#lib/stores/toast.ts';
  import Modal from '#lib/components/shared/Modal.svelte';
  import LoadError from '#lib/components/shared/LoadError.svelte';
  import OrderList from './OrderList.svelte';

  interface Props {
    dashboardId: string;
    /**
     * 'draft' (edit mode, as DashboardEditModal's saveTo): the order is the edit session's draft and
     * Save changes the draft (one Undo step). 'server' (Settings › Dashboards): Save saves straight away.
     */
    saveTo?: 'draft' | 'server';
    onClose: () => void;
  }
  let { dashboardId, saveTo = 'draft', onClose }: Props = $props();
  const inEditor = $derived(saveTo === 'draft');

  const id = $props.id();

  const dash = $derived(
    inEditor
      ? ($session && $session.dashboardId === dashboardId ? $session.draft : undefined)
      : findLayoutDashboard(dashboardId, $config)
  );
  const nameOf = $derived(new Map((dash?.tabs ?? []).map((t) => [t.id, t.name])));

  /** The working order (tab ids). `saved` is the order it started from; Discard returns to it. */
  let order = $state<string[]>([]);
  let saved = $state<string[]>([]);
  let busy = $state(false);
  let problem = $state('');
  let ready = $state(false);
  let list = $state<OrderList>();
  /** The revision and tabs the working copy started from (or was last merged onto). */
  let base = $state<{ revision: number; tabs: { id: string; name: string }[] }>({ revision: 0, tabs: [] });
  /** The dashboard's name as the dialog opened (the title keeps it). */
  let openedName = $state('');

  // Take the dashboard's order once it is known; later changes (a save, a reload) are handled by the
  // save itself, so a background refresh never throws the user's arrangement away.
  $effect(() => {
    if (!ready && dash) {
      const ids = dash.tabs.map((t) => t.id);
      order = ids;
      saved = ids;
      base = { revision: dash.revision, tabs: dash.tabs.map((t) => ({ id: t.id, name: t.name })) };
      openedName = dash.name;
      ready = true;
    }
  });

  const dirty = $derived(!sameOrder(order, saved));
  const sameTabs = (a: string[], b: string[]) => a.length === b.length && a.every((x) => b.includes(x));

  function save(): Promise<void> {
    return inEditor ? Promise.resolve(saveToDraft()) : saveToServer();
  }

  /** Edit mode: the order goes into the draft as ONE editor step ("Reorder tabs"), and the dialog closes. */
  function saveToDraft() {
    if (busy || !dash) return;
    problem = '';
    const now = dash.tabs.map((t) => t.id);
    // The draft's tabs changed under the user's arrangement (never expected while the dialog is
    // open): never a refused or wrong order; merge onto the tabs there are now and ask for a check.
    if (!sameTabs(now, base.tabs.map((t) => t.id))) {
      applyMerge(dash, 'Not changed: the tabs on this dashboard changed while this was open');
      return;
    }
    if (sameOrder(order, now)) {
      onClose();
      return;
    }
    const ids = order;
    // A refusal (the editor is busy) is said by apply; the dialog stays open with the order.
    if (apply('Reorder tabs', (d) => reorderTabs(d, ids))) onClose();
  }

  async function saveToServer() {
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
    // The dialog was opened on another revision than the one the store holds now: the dashboard
    // changed under the user's arrangement. Never send it with the newer revision (that would
    // overwrite what was set elsewhere); merge onto the latest and ask for a check.
    if (d.revision !== base.revision) {
      applyMerge(d, 'Not saved: this dashboard was changed somewhere else');
      return;
    }
    busy = true;
    const attempt = order;
    let done = false;
    try {
      const resp = await saveDashboard(d.id, reorderTabs(d, attempt), d.revision);
      applySavedLayout(resp);
      if (resp.warning) showSaveWarning(resp.warning);
      saved = attempt;
      const now = findLayoutDashboard(dashboardId, get(config));
      base = { revision: resp.revision, tabs: (now?.tabs ?? d.tabs).map((t) => ({ id: t.id, name: t.name })) };
      list?.settle(false);
      toast.success('Saved the tab order');
      done = true;
    } catch (e) {
      if (e instanceof ConflictError) await afterConflict();
      else if (e instanceof MigrationFailedError) {
        noteMigrationFailure(e);
        problem = `Not saved: HOPS couldn't read your saved dashboards. Your order is kept. Reload the page; ${IF_IT_KEEPS_HAPPENING}.`;
      } else problem = mayBeDone(e) ? errorReason(e) : `${notSaved(`${errorReasonInline(e)}.`)} Your order is kept.`;
    } finally {
      busy = false;
    }
    if (done) onClose();
  }

  /** After a 409: reload the dashboard, then re-apply the user's arrangement to it. */
  async function afterConflict() {
    const oldRevision = base.revision;
    await loadConfig();
    const fresh = findLayoutDashboard(dashboardId, get(config));
    if (get(configError) || !fresh || fresh.revision === oldRevision) {
      problem = fresh && !get(configError)
        ? 'Not saved: this dashboard was changed somewhere else, but its latest version could not be read. Your order is kept. Try Save again.'
        : `Not saved: this dashboard was changed somewhere else, and its latest version could not be read${get(configError) ? ` (${errorReasonShort(get(configError))})` : ''}. Your order is kept. Reload the page before trying again.`;
      return;
    }
    applyMerge(fresh, 'Not saved: this dashboard was changed somewhere else');
  }

  /** Re-apply the user's order to `fresh`; nothing is sent or changed until Save is clicked again. */
  function applyMerge(fresh: NonNullable<typeof dash>, lead: string) {
    const userTabs = order.map((tid) => ({ id: tid, name: base.tabs.find((t) => t.id === tid)?.name ?? tid }));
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

<Modal id="{id}-tab-order" title="Tab order" titleName={openedName || dash?.name || undefined} titleIcon="mdi:sort" {onClose} onBeforeClose={() => !busy} size="large">
  <div class="tab-order" data-tab-order-dialog>
    {#if !dash && !inEditor && $configError}
      <!-- Never "Loading…" forever: the configuration could not be read. -->
      <LoadError what="the dashboards" error={$configError} onretry={() => loadConfig()} />
    {:else if !dash && !inEditor && !$config}
      <p class="muted" role="status">Loading…</p>
    {:else if !dash}
      <p>{inEditor ? 'This dashboard is no longer being edited.' : 'This dashboard no longer exists. It may have been deleted.'}</p>
    {:else if dash.tabs.length < 2 && !dirty}
      <p class="lede">This dashboard has only one tab, so there is nothing to reorder.</p>
    {:else}
      <p class="lede">
        {countWords(order.length, 'tab')}. Drag a row by its handle, use the arrow buttons, or type a position. Tick several rows to move them together.
        {#if inEditor}
          Save puts the tabs in this order on the dashboard you are editing, as one change you can undo with Undo in the bottom toolbar. Nothing is stored until you click Save in the bottom toolbar.
        {:else}
          Nothing changes on the dashboard until you Save. You can also drag tabs in edit mode.
        {/if}
      </p>
      <OrderList bind:this={list} bind:order bind:saved bind:problem names={nameOf} noun="tab" rowAttr="data-tab-row" rowClass="tab-order-row" {busy} onSave={save} pageGuard={false} />
    {/if}
  </div>
</Modal>

<style>
  p { margin: 0.4rem 0; line-height: 1.45; }
  /* One scroll area: the dialog's body (the list flows in it), so Save is reached by scrolling
     the dialog, never hidden under a list that scrolls on its own. A row wraps, as the Settings ›
     Dashboards list's rows do (DashboardList), so a long tab name never pushes the move buttons out.
     (The dialog is never drawn narrower than 720 px: Settings and edit mode both need that width.) */
  .tab-order :global(.row.tab-order-row) { flex-wrap: wrap; }
  .tab-order :global(.row.tab-order-row .acts) { margin-left: auto; justify-content: flex-end; }
  .muted { color: var(--text-secondary); font-size: var(--font-small); }
</style>
