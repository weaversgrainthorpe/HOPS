<script lang="ts">
  // The selection bar's "Move to another dashboard…" menu: every tab of every OTHER dashboard, as
  // "Dashboard › Tab" (within this dashboard you drag instead). Its items are role="menuitem" buttons,
  // so the bar's menu (role="menu", its keys and placing) drives them. A move saves both dashboards
  // straight away, so while the draft has unsaved changes every entry is off, the menu says why and
  // offers Save.
  import { tick } from 'svelte';
  import { get } from 'svelte/store';
  import { dirty, save, session } from '$lib/stores/editSession';
  import { dashboards } from '$lib/stores/config';
  import { MOVE_DIRTY_REASON, moveSelectionToDashboard } from '$lib/editor/selectionActions';

  interface Props {
    /** The selected ids (the move acts on the top-level ones, in reading order). */
    ids: string[];
    onClose: () => void;
  }
  let { ids, onClose }: Props = $props();

  type Entry = { key: string; label: string; dashboardId: string; tabId: string | null };

  const currentId = $derived($session?.dashboardId ?? '');
  const entries = $derived.by((): Entry[] => {
    const out: Entry[] = [];
    for (const d of $dashboards) {
      if (d.id === currentId) continue;
      const name = d.name || 'Untitled dashboard';
      const tabs = Array.isArray(d.tabs) ? d.tabs : [];
      // A dashboard with no tabs is listed, off, so it never just goes missing from the list.
      if (tabs.length === 0) out.push({ key: `${d.id}:`, label: `${name} (no tabs)`, dashboardId: d.id, tabId: null });
      for (const t of tabs) out.push({ key: `${d.id}:${t.id}`, label: `${name} › ${t.name || 'Untitled tab'}`, dashboardId: d.id, tabId: t.id });
    }
    return out;
  });

  let saving = $state(false);

  async function saveFirst(ev: MouseEvent) {
    if (saving) return;
    const menu = (ev.currentTarget as HTMLElement).parentElement;
    saving = true;
    try {
      await save(); // says itself when it can't save
    } finally {
      saving = false;
    }
    // Saved: Save goes, and the entries are on. Focus moves to the first, never to the page body.
    if (!get(dirty) && menu?.isConnected) {
      await tick();
      menu.querySelector<HTMLElement>('[role="menuitem"]')?.focus();
    }
  }

  function choose(e: Entry) {
    if ($dirty || !e.tabId) return;
    onClose();
    void moveSelectionToDashboard(ids, e.dashboardId, e.tabId);
  }
</script>

{#if $dirty}
  <!-- Inside a menu only menuitems and groups are read out: the reason is the group's name (and each
       entry's description); its visible text is hidden from assistive tech so it isn't read twice. -->
  <div role="group" aria-label={MOVE_DIRTY_REASON}>
    <p class="why" id="move-dashboard-why" aria-hidden="true">{MOVE_DIRTY_REASON}</p>
    <button type="button" role="menuitem" class="mi save" tabindex="-1" aria-describedby="move-dashboard-why" aria-disabled={saving ? 'true' : undefined} onclick={saveFirst}>
      {saving ? 'Saving…' : 'Save'}
    </button>
  </div>
{/if}
{#each entries as e (e.key)}
  <button
    type="button"
    role="menuitem"
    class="mi"
    tabindex="-1"
    aria-disabled={$dirty || !e.tabId ? 'true' : undefined}
    aria-describedby={$dirty ? 'move-dashboard-why' : undefined}
    title={e.label}
    onclick={() => choose(e)}
  >{e.label}</button>
{:else}
  <button type="button" role="menuitem" class="mi" tabindex="-1" aria-disabled="true">There are no other dashboards to move to.</button>
{/each}

<style>
  .why {
    margin: 0.25rem 0.5rem 0.35rem;
    max-width: 18rem;
    white-space: normal;
    font-size: 0.8125rem;
    color: var(--text-secondary);
  }
  .mi {
    display: block;
    box-sizing: border-box;
    width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    min-height: 2rem;
    padding: 0.35rem 0.75rem;
    border: none;
    border-radius: 0.375rem;
    background: transparent;
    color: inherit;
    font: inherit;
    font-size: 0.875rem;
    text-align: left;
    white-space: nowrap;
    cursor: pointer;
  }
  .mi:hover:not([aria-disabled='true']),
  .mi:focus-visible {
    background: var(--bg-tertiary);
    outline: none;
  }
  .mi:focus-visible {
    box-shadow: inset 0 0 0 2px var(--accent-solid);
  }
  .mi[aria-disabled='true'] {
    color: var(--text-secondary);
    cursor: not-allowed;
  }
  .mi.save {
    font-weight: 600;
  }
</style>
