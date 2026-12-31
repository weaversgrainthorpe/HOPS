<script lang="ts">
  import CloseButton from '#lib/components/shared/CloseButton.svelte';
  import { countWords, formatCount } from '#lib/utils/formatCount.ts';
  import { tick } from 'svelte';
  import ActionButton from '#lib/components/shared/ActionButton.svelte';
  import LoadError from '#lib/components/shared/LoadError.svelte';
  import EmptyState from '#lib/components/shared/EmptyState.svelte';
  import { nothingMatches, clearLabel } from '#lib/utils/noMatch.ts';
  import { get } from 'svelte/store';
  import Icon from '@iconify/svelte';
  import { visibleLayoutDoc as layoutDoc } from '#lib/stores/viewerVisible.ts';
  import { currentRoute, hasPartialDashboards, dashboardFetches, otherDashboards, sortedDashboards, fetchDashboard } from '#lib/stores/config.ts';
  import OtherDashboardsStatus from './OtherDashboardsStatus.svelte';
  import { toldWhy } from '#lib/stores/auth.ts';
  import { showOnDashboard } from '#lib/utils/showIt.ts';
  import { portal } from '#lib/utils/portal.ts';
  import { focusTrap } from '#lib/utils/focusTrap.ts';
  import { backdropClose } from '#lib/utils/backdropClose.ts';
  import { named } from '#lib/utils/untitled.ts';
  import { safeOpenUrl, tileUrlProblem } from '#lib/utils/url.ts';
  import { isSshUrl, openSshInPlace } from '#lib/utils/ssh.ts';
  import { buildSearchIndex, rankSearch, SEARCH_KINDS, type SearchItem, type SearchKind, type DashboardGrouping } from '#lib/utils/searchIndex.ts';
  import { loadKinds, saveKinds, toggleKind, allKinds, allOn, lastKindReason, noMatchParts, kindFilterNote, KIND_LABEL } from '#lib/utils/searchFilter.ts';
  import { tileOpenUrl } from '#lib/utils/tileUrl.ts';
  import { awayMode } from '#lib/stores/awayMode.ts';
  import { recordTileOpen } from '#lib/utils/recentTiles.ts';
  import { dialogContentKeydown, dialogWindowEscape } from '#lib/utils/dialogKeys.ts';

  interface Props {
    onClose: () => void;
  }

  let { onClose }: Props = $props();

  type Result = SearchItem;

  let query = $state('');
  let selectedIndex = $state(0);
  let inputEl: HTMLInputElement | undefined = $state();
  let panelEl: HTMLElement | undefined = $state();

  // On a dashboard page (resolved by the same route resolver the page uses) the viewer picks: this
  // dashboard (the default) or all dashboards; anywhere else search them all, with no switch.
  const scopedId = get(currentRoute)?.id;
  const onDashboard = scopedId !== undefined;
  // The last choice, remembered per browser (no accounts). Storage may be missing or throw (private
  // window, blocked site data): the dialog then simply starts on "This dashboard".
  const SCOPE_KEY = 'hops_search_scope';
  function storedScope(): 'this' | 'all' {
    try {
      return localStorage.getItem(SCOPE_KEY) === 'all' ? 'all' : 'this';
    } catch {
      return 'this';
    }
  }
  let scope = $state<'this' | 'all'>(onDashboard ? storedScope() : 'all');
  let scoped = $derived(onDashboard && scope === 'this');
  function chooseScope(next: 'this' | 'all') {
    try {
      localStorage.setItem(SCOPE_KEY, next);
    } catch {
      // nsf: allow The choice isn't remembered in this browser, but it still applies to this search.
    }
    scope = next;
    selectedIndex = 0;
    refusedKind = null; // the "stays on" note was about the last chip press, not this
    // Keep typing where you were: the query stays and re-runs at once in the new scope.
    inputEl?.focus();
  }
  // Type filter chips (Tabs, Folders, Tiles; All turns all three on), remembered per browser like the
  // switch. The last one on can't be unticked: the filter never silently hides everything.
  let kinds = $state<Set<SearchKind>>(loadKinds());
  let refusedKind = $state<SearchKind | null>(null);
  function setKinds(next: Set<SearchKind>) {
    kinds = next;
    saveKinds(next);
    selectedIndex = 0;
  }
  function chipToggle(kind: SearchKind) {
    const { next, refused } = toggleKind(kinds, kind);
    refusedKind = refused ? kind : null;
    if (!refused) setKinds(next);
    inputEl?.focus();
  }
  function chipAll() {
    refusedKind = null;
    if (!allOn(kinds)) setKinds(allKinds());
    inputEl?.focus();
  }
  const KIND_ICON: Record<SearchKind, string> = { tab: 'mdi:tab', folder: 'mdi:folder-outline', tile: 'mdi:application-outline' };
  const matchLabel = (n: number) => countWords(n, 'match', 'matches');
  // Indexed per open, and again when the document changes (the other dashboards arriving): tiles
  // AND folders at any depth, and the tabs; each keystroke only filters it. Index entries are never searched.
  let index = $derived(buildSearchIndex($layoutDoc, scoped ? scopedId : undefined));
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
  const nameOf = (d: { name?: string }) => named(d.name);
  let loadedNames = $derived(
    ($layoutDoc?.dashboards ?? []).filter((d) => d.partial !== true).map((d) => `"${nameOf(d)}"`).join(', ')
  );
  // The dashboards left out of a partial search, named (never silently skipped):
  // - its own fetch failed: named with the error and its own Retry (fetchDashboard);
  // - the background load of the other dashboards failed: named; the Retry is the one in
  //   OtherDashboardsStatus just above (one failure, one Retry);
  // - still on their way.
  let notSearched = $derived.by(() => {
    const fetchFailed: { id: string; name: string; error: string }[] = [];
    const otherFailed: string[] = [];
    const loading: string[] = [];
    for (const d of sortedDashboards($layoutDoc?.dashboards)) {
      if (d.partial !== true) continue;
      const f = $dashboardFetches[d.id];
      if (typeof f === 'object') fetchFailed.push({ id: d.id, name: nameOf(d), error: f.error });
      else if (f !== 'loading' && typeof $otherDashboards === 'object') otherFailed.push(`"${nameOf(d)}"`);
      else loading.push(`"${nameOf(d)}"`);
    }
    return { fetchFailed, otherFailed: otherFailed.join(', '), loading: loading.join(', ') };
  });
  let title = $derived(scoped ? 'Search this dashboard' : partial ? 'Search the loaded dashboards' : 'Search all dashboards');

  // All dashboards from a dashboard: this dashboard's matches first, then the others in dashboard order.
  let grouping = $derived<DashboardGrouping | undefined>(
    onDashboard && !scoped && scopedId !== undefined
      ? { first: scopedId, order: sortedDashboards($layoutDoc?.dashboards).map((d) => d.id) }
      : undefined
  );
  let ranked = $derived(rankSearch(index, query, RESULT_CAP, grouping, kinds));
  let results = $derived(ranked.items);
  let counting = $derived(query.trim() !== '');
  let allCount = $derived(ranked.counts.tab + ranked.counts.folder + ranked.counts.tile);
  let noMatch = $derived(noMatchParts(kinds, ranked.counts));
  /** No results (Task 5.A8c, S4): the shared "Nothing matches …" with Clear search, or Clear filters when a type
   *  chip is off (it turns every type back on as well). What matches under the types that are off is said after. */
  let typesChosen = $derived(allOn(kinds) ? [] : [noMatch.what]);
  let noMatchText = $derived.by(() => {
    const h = noMatch.hidden;
    return nothingMatches(query, typesChosen) + (h ? ` ${h.charAt(0).toUpperCase()}${h.slice(1)}.` : '');
  });
  function clearNoMatch() {
    query = '';
    if (!allOn(kinds)) setKinds(allKinds());
  }

  // Clamp the selection cursor whenever the result set shrinks.
  $effect(() => {
    if (selectedIndex >= results.length) selectedIndex = 0;
  });

  // "Locate" (shared with the dead-link report): reveal it on its dashboard, then close. A click on a
  // result locates it (owner 2026-11-24); Enter opens it.
  // A tab: switches to it (Shift+Enter also marks its tab briefly).
  function showResult(r: Result, activate = false, locate = false) {
    showOnDashboard(r, activate, r.kind === 'tab' && locate ? { mark: 'copies' } : {});
    onClose();
  }

  // Enter: open the tile exactly as a click would (plain URL for now; same modes as Entry). A tab is
  // switched to; a folder, a note, or a tile that opens in a dialog is shown (and, for the dialog kinds, clicked there).
  function openResult(r: Result) {
    const e = r.entry;
    if (r.kind !== 'tile' || !e || e.kind === 'note') return showResult(r);
    // The dialog kinds are shown and clicked on the dashboard, which records them like any click.
    // A remote script tile too: its click (on the dashboard) confirms if asked, runs and shows the output.
    if (e.kind === 'script' || e.link?.openMode === 'iframe' || e.link?.openMode === 'popup') return showResult(r, true);
    // Home/Away: the same address a click would open (tileUrl.ts).
    const url = tileOpenUrl(e, get(awayMode));
    // One that can't open is clicked on its dashboard too, so its own message says why; not a use of it (A29-1).
    if (tileUrlProblem(url)) return showResult(r, true);
    recordTileOpen(r.dashboardId, e.id);
    if (isSshUrl(url)) {
      openSshInPlace(url);
      onClose();
      return;
    }
    safeOpenUrl(url, e.link?.openMode === 'sametab' ? '_self' : '_blank');
    onClose();
  }

  /** ↑ and ↓: the highlight moves by one, round the ends, and stays in sight. */
  function moveSelection(by: 1 | -1) {
    if (results.length === 0) return;
    selectedIndex = (selectedIndex + by + results.length) % results.length;
    void tick().then(() => panelEl?.querySelector('.search-results li.selected')?.scrollIntoView?.({ block: 'nearest' }));
  }

  function handleKeydown(e: KeyboardEvent) {
    if (e.isComposing) return; // the key belongs to the word being composed, as in dialogKeys
    if (e.key === 'Escape') {
      e.preventDefault();
      onClose();
      return;
    }
    if (e.key === 'ArrowDown') {
      e.preventDefault();
      moveSelection(1);
      return;
    }
    if (e.key === 'ArrowUp') {
      e.preventDefault();
      moveSelection(-1);
      return;
    }
    if (e.key === 'Enter') {
      e.preventDefault();
      const r = results[selectedIndex];
      if (r) (e.shiftKey ? showResult(r, false, true) : openResult(r));
      return;
    }
  }
</script>

<!-- Escape from focus outside the panel (on the page behind): only the topmost dialog closes. -->
<svelte:window onkeydown={(e) => dialogWindowEscape(e, panelEl, onClose)} />

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
  use:portal
  use:backdropClose={onClose}
  class="search-backdrop"
  onkeydown={handleKeydown}
>
  <div
    bind:this={panelEl}
    class="search-panel"
    role="dialog"
    aria-modal="true"
    aria-labelledby="search-title"
    tabindex="-1"
    use:focusTrap={{ initialFocus: 'input' }}
    onclick={(e) => e.stopPropagation()}
    onkeydown={(e) => dialogContentKeydown(e, onClose)}
  >
    <div class="search-head">
      <h2 id="search-title" class="search-title">{title}</h2>
      {#if onDashboard}
        <div class="scope-switch" role="group" aria-label="Where to search">
          <button type="button" aria-pressed={scope === 'this'} onclick={() => chooseScope('this')}>This dashboard</button>
          <button type="button" aria-pressed={scope === 'all'} onclick={() => chooseScope('all')}>All dashboards</button>
        </div>
      {/if}
      <!-- The standard close button every dialog has (shared/CloseButton, as Modal's); Escape closes search too,
           wherever focus is. -->
      <span class="search-close"><CloseButton label="Close search" onclick={onClose} /></span>
      <div class="kind-chips filter-toggles" role="group" aria-label="What to show">
        <button type="button" aria-pressed={allOn(kinds)} onclick={chipAll} data-chip="all">
          <span>All</span>
          {#if counting}<span class="count" aria-label={matchLabel(allCount)}>{formatCount(allCount)}</span>{/if}
        </button>
        {#each SEARCH_KINDS as k (k)}
          {@const on = kinds.has(k)}
          {@const last = on && kinds.size === 1}
          <button
            type="button"
            aria-pressed={on}
            title={last ? lastKindReason(k) : undefined}
            onclick={() => chipToggle(k)}
            data-chip={k}
          >
            <Icon icon={KIND_ICON[k]} width="18" />
            <span>{KIND_LABEL[k]}</span>
            {#if counting}<span class="count" aria-label={matchLabel(ranked.counts[k])}>{formatCount(ranked.counts[k])}</span>{/if}
          </button>
        {/each}
      </div>
      {#if refusedKind}
        <p class="kind-note" role="status">{lastKindReason(refusedKind)}</p>
      {/if}
    </div>
    <div class="search-input-row">
      <Icon icon="mdi:magnify" width="20" />
      <span id="search-input-desc" class="sr-only">({scoped ? 'search tiles, folders and tabs on this dashboard by name, address or description' : partial ? `search tiles, folders and tabs on ${loadedNames || 'the loaded dashboards'} by name, address or description` : 'search tiles, folders and tabs on all dashboards by name, address or description'}{allOn(kinds) ? '' : `; ${kindFilterNote(kinds)}`})</span>
      <input
        bind:this={inputEl}
        bind:value={query}
        type="text"
        placeholder="Name, address or description…"
        aria-labelledby="search-title search-input-desc"
        oninput={() => {
          refusedKind = null;
          selectedIndex = 0; // Enter opens the best match of what is typed now
        }}
        onkeydown={handleKeydown}
      />
    </div>

    {#if layoutMissing}
      <!-- A failure, never drawn like "no matches": the shared error look (shared/LoadError). -->
      <div class="search-failed">
        <div class="alert-error" role="alert">Search unavailable: the dashboard layout hasn't loaded. Reload the page.</div>
      </div>
    {:else if scopedFailed && scopedId !== undefined}
      <div class="search-failed">
        <LoadError what="this dashboard" error={$toldWhy ? scopedFailed : null} onretry={() => fetchDashboard(scopedId)} />
      </div>
    {:else if scopedLoading}
      <div class="search-no-results" role="status">Loading this dashboard…</div>
    {:else}
    {#if partial}
      <OtherDashboardsStatus />
      {#each notSearched.fetchFailed as d (d.id)}
        <div class="search-not-searched failed" role="status">
          <span>Not searched (couldn't load): "{d.name}". {$toldWhy ? d.error : 'Click Retry in a minute.'}</span>
          <ActionButton action="retry" small ariaLabel={`Retry loading ${d.name}`} onclick={() => void fetchDashboard(d.id)} />
        </div>
      {/each}
      {#if notSearched.otherFailed}
        <p class="search-not-searched failed" role="status">Not searched (couldn't load): {notSearched.otherFailed}.</p>
      {/if}
      {#if notSearched.loading}
        <p class="search-not-searched">Not searched yet (still loading): {notSearched.loading}.</p>
      {/if}
    {/if}
    {#if partial && !loadedNames}
      <!-- Nothing loaded in full yet (an unknown address): nothing to search meanwhile. -->
    {:else if !query.trim()}
      <div class="search-empty-hint">
        Start typing to search {scoped ? 'this dashboard' : partial ? loadedNames : 'across all dashboards'}. Click a result (or <kbd>Shift</kbd>+<kbd>Enter</kbd>) to show where it is on its dashboard. <kbd>↑</kbd><kbd>↓</kbd> to move, <kbd>Enter</kbd> to open it. <kbd>Esc</kbd> to close.
      </div>
    {:else if results.length === 0}
      <div class="search-no-match">
        <EmptyState text={noMatchText} clear={{ label: clearLabel(typesChosen), onclick: clearNoMatch, focus: () => inputEl }} />
      </div>
    {:else}
      {#if partial}
        <div class="search-partial-note">Showing matches from {loadedNames} only.</div>
      {/if}
      <ul class="search-results">
        {#each results as r, i (r.dashboardId + '·' + r.tabId + '·' + r.kind + '·' + r.id)}
          <li class:selected={i === selectedIndex} data-kind={r.kind}>
            <button type="button" onclick={() => showResult(r, false, true)} onmousemove={() => selectedIndex = i}>
              <div class="result-icon">
                {#if r.kind === 'tab'}
                  <Icon icon="mdi:tab" width="20" />
                {:else if r.kind === 'folder'}
                  <Icon icon="mdi:folder-outline" width="20" />
                {:else if r.entry?.kind === 'note'}
                  <Icon icon="mdi:note-text-outline" width="20" />
                {:else}
                  <Icon icon="mdi:application-outline" width="20" />
                {/if}
              </div>
              <div class="result-text">
                <div class="result-name">{r.name}</div>
                <!-- Cut short on a narrow screen: the whole line is its hover name (rulebook 33). -->
                <div class="result-meta" title={`${scoped ? '' : `${r.dashboardName} › `}${r.path}${r.entry?.link?.url ? ` — ${r.entry.link.url}` : ''}`}>
                  {#if !scoped}{`${r.dashboardName} › `}{/if}<span class="result-path">{r.path}</span>
                  {#if r.entry?.link?.url}
                    <span class="result-url">— {r.entry.link.url}</span>
                  {/if}
                </div>
              </div>
            </button>
          </li>
        {/each}
      </ul>
      {#if ranked.total > results.length}
        <div class="search-capped" role="status">Showing the first {formatCount(results.length)} of {formatCount(ranked.total)} matches — type more to narrow them down.</div>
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
    /* 640 px, its width before Task 106 (that task moved the phone @media from 640 to 480 px and took this
       width with it, so on a desktop the head no longer fitted and the × wrapped under the title). */
    max-width: 640px;
    /* The head's layout follows the panel's own width (below), not the screen's. */
    container-type: inline-size;
    background: var(--bg-secondary);
    border: 1px solid var(--border);
    border-radius: 0.75rem;
    box-shadow: 0 20px 60px rgba(0, 0, 0, 0.4);
    overflow: hidden;
    display: flex;
    flex-direction: column;
  }

  .search-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 0.5rem 0.75rem;
    padding: 0.75rem 1rem 0;
  }
  .search-title {
    margin: 0 auto 0 0;
    font-size: 1rem;
    font-weight: 600;
    color: var(--text-primary);
  }
  .scope-switch {
    display: inline-flex;
    border: 1px solid var(--border);
    border-radius: 0.5rem;
    overflow: hidden;
  }
  .scope-switch button {
    background: transparent;
    border: none;
    color: var(--text-secondary);
    font-size: var(--font-small);
    padding: 0.35rem 0.75rem;
    min-height: 44px;
    cursor: pointer;
  }
  .scope-switch button + button {
    border-left: 1px solid var(--border);
  }
  .scope-switch button[aria-pressed='true'] {
    background: var(--accent-solid);
    color: var(--on-accent);
    font-weight: 600;
  }
  .scope-switch button:focus-visible {
    outline: 2px solid var(--text-primary);
    outline-offset: -3px;
  }
  /* The one chip look (app.css .filter-toggles, with its count), sized for touch here. */
  .kind-chips {
    flex-basis: 100%;
  }
  .kind-chips button {
    min-height: 44px;
  }
  .kind-note {
    flex-basis: 100%;
    margin: 0;
    color: var(--text-secondary);
    font-size: var(--font-small);
  }
  .search-not-searched {
    margin: 0;
    padding: 0 1.1rem 0.4rem;
    color: var(--text-secondary);
    font-size: var(--font-small);
  }
  .search-not-searched.failed {
    color: var(--color-error-text);
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 0.5rem;
  }
  .search-not-searched.failed :global(button) {
    min-height: 44px;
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
  }

  kbd {
    font-family: var(--font-mono);
    font-size: var(--font-tiny);
    background: var(--bg-tertiary);
    border: 1px solid var(--border);
    border-radius: 0.25rem;
    padding: 0.1rem 0.4rem;
    color: var(--text-secondary);
  }

  /* At the head's right end, as in every dialog; it never wraps under the title. */
  .search-close {
    display: flex;
    margin-right: -0.5rem;
  }
  /* A narrow panel (a phone, or a window up to about 600 px wide): the title and the × keep the first line (as
     every dialog's header); the scope toggle and the chips go on the lines under it (Task 56 fix round 1, M3).
     Measured on the panel, so the × never wraps under the title at any screen width: the head needs about
     36 rem for the longest title, the toggle and the × on one line. */
  @container (max-width: 38rem) {
    .scope-switch {
      order: 1;
      flex-basis: 100%;
    }
    .scope-switch button {
      flex: 1;
    }
    .kind-chips {
      order: 2;
    }
  }

  .search-empty-hint,
  .search-no-results {
    padding: 1.25rem 1.1rem;
    color: var(--text-secondary);
    font-size: var(--font-small);
  }
  .search-partial-note {
    padding: 0.5rem 1.1rem 0;
    color: var(--text-secondary);
    font-size: var(--font-small);
  }

  .search-failed {
    padding: 1rem 1.1rem;
  }
  .search-failed :global(.load-error) {
    margin: 0;
  }

  .search-no-match {
    padding: 0.75rem 1.1rem;
  }

  .search-capped {
    padding: 0.6rem 1.1rem;
    border-top: 1px solid var(--border);
    color: var(--text-secondary);
    font-size: var(--font-small);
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
    font-size: 1rem;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .result-meta {
    color: var(--text-secondary);
    font-size: var(--font-small);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  /* No fading: it keeps the hint colour's >= 4.5:1. */
  .result-url {
    font-weight: 400;
  }
</style>
