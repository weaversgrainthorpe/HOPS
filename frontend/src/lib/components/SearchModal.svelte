<script lang="ts">
  import { onMount, tick } from 'svelte';
  import { get } from 'svelte/store';
  import Icon from '@iconify/svelte';
  import { layoutDoc, currentRoute, hasPartialDashboards, dashboardFetches } from '$lib/stores/config';
  import OtherDashboardsStatus from './OtherDashboardsStatus.svelte';
  import { showOnDashboard } from '$lib/utils/showIt';
  import { portal } from '$lib/utils/portal';
  import { safeOpenUrl, isValidUrl } from '$lib/utils/url';
  import { isSshUrl, openSshInPlace } from '$lib/utils/ssh';
  import { buildSearchIndex, rankSearch, type SearchItem } from '$lib/utils/searchIndex';
  import { tileOpenUrl } from '$lib/utils/tileUrl';
  import { awayMode } from '$lib/stores/awayMode';
  import { recordTileOpen } from '$lib/utils/recentTiles';
  import { dialogContentKeydown, dialogWindowEscape } from '$lib/utils/dialogKeys';

  interface Props {
    onClose: () => void;
  }

  let { onClose }: Props = $props();

  type Result = SearchItem;

  let query = $state('');
  let selectedIndex = $state(0);
  let inputEl: HTMLInputElement | undefined = $state();
  let panelEl: HTMLElement | undefined = $state();

  // On a dashboard page (resolved by the same route resolver the page uses)
  // search only that dashboard; anywhere else search them all.
  const scopedId = get(currentRoute)?.id;
  const scoped = scopedId !== undefined;
  // Indexed per open, and again when the document changes (the other dashboards arriving): tiles
  // AND folders, at any depth; each keystroke only filters it. Index entries are never searched.
  let index = $derived(buildSearchIndex($layoutDoc, scopedId));
  const RESULT_CAP = 50;
  // No layout held, or the current dashboard's layout is absent from it
  // (failed load / stale): say so instead of "no matches".
  let layoutMissing = $derived(
    !$layoutDoc || (scoped && !($layoutDoc.dashboards ?? []).some((d) => d.id === scopedId))
  );
  // This dashboard is held only as an index entry (its content is on its way).
  let scopedLoading = $derived(scoped && ($layoutDoc?.dashboards ?? []).some((d) => d.id === scopedId && d.partial === true));
  // The one-dashboard read for it failed (the page shows the same, with Retry).
  let scopedFailed = $derived.by(() => {
    const f = scopedLoading && scopedId !== undefined ? $dashboardFetches[scopedId] : undefined;
    return typeof f === 'object' ? f.error : null;
  });
  // Searching all dashboards while some have not arrived: only the loaded ones are searched, and
  // the results say so (never presented as all results).
  let partial = $derived(!scoped && hasPartialDashboards($layoutDoc));
  let loadedNames = $derived(
    ($layoutDoc?.dashboards ?? []).filter((d) => d.partial !== true).map((d) => d.name || 'an untitled dashboard').join(', ')
  );

  let ranked = $derived(rankSearch(index, query, RESULT_CAP));
  let results = $derived(ranked.items);

  // Clamp the selection cursor whenever the result set shrinks.
  $effect(() => {
    if (selectedIndex >= results.length) selectedIndex = 0;
  });

  onMount(async () => {
    await tick();
    inputEl?.focus();
  });

  // "Locate" (shared with the dead-link report): reveal it on its dashboard, then close.
  function showResult(r: Result, activate = false) {
    showOnDashboard(r, activate);
    onClose();
  }

  // Enter: open the tile exactly as a click would (plain URL for now; same modes as Entry). A folder,
  // a note, or a tile that opens in a dialog is shown (and, for the dialog kinds, clicked there).
  function openResult(r: Result) {
    const e = r.entry;
    if (r.kind !== 'tile' || !e || e.type === 'note') return showResult(r);
    // The dialog kinds are shown and clicked on the dashboard, which records them like any click.
    // An SSH script tile too: its click (on the dashboard) confirms if asked, runs and shows the output.
    if (e.type === 'sshScript' || e.openMode === 'iframe' || e.openMode === 'popup') return showResult(r, true);
    // Home/Away: the same address a click would open (tileUrl.ts).
    const url = tileOpenUrl(e, get(awayMode));
    recordTileOpen(r.dashboardId, e.id);
    if (isSshUrl(url)) {
      if (isValidUrl(url)) openSshInPlace(url);
      onClose();
      return;
    }
    safeOpenUrl(url, e.openMode === 'sametab' ? '_self' : '_blank');
    onClose();
  }

  function handleKeydown(e: KeyboardEvent) {
    if (e.key === 'Escape') {
      e.preventDefault();
      onClose();
      return;
    }
    if (e.key === 'ArrowDown') {
      e.preventDefault();
      if (results.length > 0) selectedIndex = (selectedIndex + 1) % results.length;
      return;
    }
    if (e.key === 'ArrowUp') {
      e.preventDefault();
      if (results.length > 0) selectedIndex = (selectedIndex - 1 + results.length) % results.length;
      return;
    }
    if (e.key === 'Enter') {
      e.preventDefault();
      const r = results[selectedIndex];
      if (r) (e.shiftKey ? showResult(r) : openResult(r));
      return;
    }
  }
</script>

<!-- Escape from focus outside the panel (on the page behind): only the topmost dialog closes. -->
<svelte:window onkeydown={(e) => dialogWindowEscape(e, panelEl, onClose)} />

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
  use:portal
  class="search-backdrop"
  onclick={onClose}
  onkeydown={handleKeydown}
>
  <div
    bind:this={panelEl}
    class="search-panel"
    role="dialog"
    aria-modal="true"
    aria-label="Global search"
    onclick={(e) => e.stopPropagation()}
    onkeydown={(e) => dialogContentKeydown(e, onClose)}
  >
    <div class="search-input-row">
      <Icon icon="mdi:magnify" width="20" />
      <input
        bind:this={inputEl}
        bind:value={query}
        type="text"
        placeholder={scoped ? 'Search this dashboard' : partial ? 'Search the loaded dashboards' : 'Search all dashboards'}
        aria-label={scoped ? 'Search tiles on this dashboard by name, URL, or description' : partial ? `Search tiles on ${loadedNames || 'the loaded dashboards'} by name, URL, or description` : 'Search tiles on all dashboards by name, URL, or description'}
        onkeydown={handleKeydown}
      />
      <button type="button" class="esc-hint" aria-label="Close search" onclick={onClose}><kbd>Esc</kbd></button>
    </div>

    {#if layoutMissing}
      <div class="search-no-results" role="alert">Search unavailable: the dashboard layout hasn't loaded — reload the page.</div>
    {:else if scopedFailed}
      <div class="search-no-results" role="alert">Couldn't load this dashboard: {scopedFailed}</div>
    {:else if scopedLoading}
      <div class="search-no-results" role="status">Loading this dashboard…</div>
    {:else}
    {#if partial}
      <OtherDashboardsStatus />
    {/if}
    {#if partial && !loadedNames}
      <!-- Nothing loaded in full yet (an unknown address): nothing to search meanwhile. -->
    {:else if !query.trim()}
      <div class="search-empty-hint">
        Start typing to search {scoped ? 'this dashboard' : partial ? loadedNames : 'across all dashboards'}. <kbd>↑</kbd><kbd>↓</kbd> to navigate, <kbd>Enter</kbd> to open, <kbd>Shift</kbd>+<kbd>Enter</kbd> (or Shift/Ctrl-click) to locate it on its dashboard.
      </div>
    {:else if results.length === 0}
      <div class="search-no-results">No tiles or folders {#if partial}on {loadedNames} {/if}match <code>{query}</code></div>
    {:else}
      {#if partial}
        <div class="search-partial-note">Showing matches from {loadedNames} only.</div>
      {/if}
      <ul class="search-results">
        {#each results as r, i (r.dashboardId + '·' + r.tabId + '·' + r.kind + '·' + r.id)}
          <li class:selected={i === selectedIndex}>
            <button type="button" onclick={(ev) => (ev.shiftKey || ev.ctrlKey || ev.metaKey ? showResult(r) : openResult(r))} onmouseenter={() => selectedIndex = i}>
              <div class="result-icon">
                {#if r.kind === 'folder'}
                  <Icon icon="mdi:folder-outline" width="20" />
                {:else if r.entry?.type === 'note'}
                  <Icon icon="mdi:note-text-outline" width="20" />
                {:else}
                  <Icon icon="mdi:application-outline" width="20" />
                {/if}
              </div>
              <div class="result-text">
                <div class="result-name">{r.name}</div>
                <div class="result-meta">
                  {#if !scoped}{r.dashboardName} › {/if}<span class="result-path">{r.path}</span>
                  {#if r.entry && r.entry.type !== 'note' && r.entry.url}
                    <span class="result-url">— {r.entry.url}</span>
                  {/if}
                </div>
              </div>
            </button>
          </li>
        {/each}
      </ul>
      {#if ranked.total > results.length}
        <div class="search-capped" role="status">Showing the first {results.length} of {ranked.total} matches — type more to narrow them down.</div>
      {/if}
    {/if}
    {/if}
  </div>
</div>

<style>
  .search-backdrop {
    position: fixed;
    inset: 0;
    background: rgba(0, 0, 0, 0.55);
    backdrop-filter: blur(2px);
    display: flex;
    align-items: flex-start;
    justify-content: center;
    padding: 6rem 1rem 1rem;
    z-index: var(--z-modal-overlay, 1100);
  }

  .search-panel {
    width: 100%;
    max-width: 640px;
    background: var(--bg-secondary);
    border: 1px solid var(--border);
    border-radius: 0.75rem;
    box-shadow: 0 20px 60px rgba(0, 0, 0, 0.4);
    overflow: hidden;
    display: flex;
    flex-direction: column;
  }

  .search-input-row {
    display: flex;
    align-items: center;
    gap: 0.6rem;
    padding: 0.85rem 1rem;
    border-bottom: 1px solid var(--border);
    color: var(--text-secondary);
  }

  .search-input-row input {
    flex: 1;
    background: transparent;
    border: none;
    outline: none;
    color: var(--text-primary);
    font-size: 1.05rem;
  }

  kbd {
    font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
    font-size: 0.78rem;
    background: var(--bg-tertiary);
    border: 1px solid var(--border);
    border-radius: 0.25rem;
    padding: 0.1rem 0.4rem;
    color: var(--text-secondary);
  }

  .esc-hint {
    background: none;
    border: none;
    padding: 0;
    cursor: pointer;
    display: inline-flex;
  }
  .esc-hint:focus-visible kbd {
    outline: 2px solid var(--accent-solid);
  }

  .search-empty-hint,
  .search-no-results {
    padding: 1.25rem 1.1rem;
    color: var(--text-secondary);
    font-size: 0.92rem;
  }
  .search-partial-note {
    padding: 0.5rem 1.1rem 0;
    color: var(--text-secondary);
    font-size: 0.85rem;
  }

  .search-no-results code {
    color: var(--text-primary);
  }

  .search-capped {
    padding: 0.6rem 1.1rem;
    border-top: 1px solid var(--border);
    color: var(--text-secondary);
    font-size: 0.85rem;
  }

  .search-results {
    list-style: none;
    margin: 0;
    padding: 0.35rem 0;
    max-height: 60vh;
    overflow-y: auto;
  }

  .search-results li {
    margin: 0;
  }

  .search-results li button {
    width: 100%;
    display: flex;
    align-items: center;
    gap: 0.75rem;
    padding: 0.55rem 1rem;
    background: transparent;
    border: none;
    color: var(--text-primary);
    cursor: pointer;
    text-align: left;
  }

  .search-results li.selected button {
    background: var(--bg-tertiary);
  }

  .result-icon {
    color: var(--accent-text);
    display: flex;
    align-items: center;
    flex-shrink: 0;
  }

  .result-text {
    flex: 1;
    min-width: 0;
  }

  .result-name {
    font-weight: 600;
    font-size: 0.95rem;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .result-meta {
    color: var(--text-secondary);
    font-size: 0.82rem;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .result-url {
    opacity: 0.75;
  }
</style>
