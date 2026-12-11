<script lang="ts">
  import { LOGS_HAVE_REASON } from '$lib/utils/reportWhere';
  import { iconSrc, showChosenIcon } from '$lib/utils/packagedIcon';
  import { countWords, formatCount } from '$lib/utils/formatCount';
  import { themeBackdrop } from '$lib/stores/themeBackdrop';
  import { onMount, tick } from 'svelte';
  import { markRow, pageHolding } from '$lib/utils/revealRow';
  import { goto } from '$app/navigation';
  import Icon from '@iconify/svelte';
  import { drawnIconName } from '$lib/icons/iconSets';
  import { drawnIcon, isAppIcon } from '$lib/icons/iconPointer';
  import { DASHBOARD_ICON_PREFIX } from '$lib/utils/iconSuggest';
  import Button from '$lib/components/shared/Button.svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import LoadError from '$lib/components/shared/LoadError.svelte';
  import { errorReason } from '$lib/utils/errors';
  import { isAuthenticated, waitForAuthChecked } from '$lib/stores/auth';
  import { toast } from '$lib/stores/toast';
  import { confirm } from '$lib/stores/confirmModal';
  import {
    listDetectors, createDetector, updateDetector, deleteDetector,
    keepOverride, resetAllOverrides,
    type DiscoveryDetector, type DiscoveryDetectorInput,
    type DetectorProblem,
  } from '$lib/utils/api';
  import DiscoveryCategoryManager from '$lib/components/admin/DiscoveryCategoryManager.svelte';
  import ManageCategoriesButton from '$lib/components/admin/ManageCategoriesButton.svelte';
  import { openManageCategoriesFromAddress, clearManageCategoriesAddress } from '$lib/icons/manageCategoriesAddress';
  import { discoveryCategories, loadDiscoveryCategories, categoryShown } from '$lib/settings/discoveryCategories';
  import Modal from '$lib/components/shared/Modal.svelte';
  import DetectorEditModal from '$lib/components/admin/DetectorEditModal.svelte';
  import DetectorHonestyNote from '$lib/components/settings/DetectorHonestyNote.svelte';
  import Pager from '$lib/components/shared/Pager.svelte';
  import SearchField from '$lib/components/shared/SearchField.svelte';
  import EmptyState from '$lib/components/shared/EmptyState.svelte';
  import SortBy from '$lib/components/shared/SortBy.svelte';
  import { clearLabel, nothingMatches } from '$lib/utils/noMatch';
  import { paginate, readPageSize } from '$lib/utils/pager';

  let detectors = $state<DiscoveryDetector[]>([]);
  let loading = $state(true);
  let loadError = $state('');
  // Stored rows the server could not read, and the last failed action: both
  // shown as banners, never only as a toast.
  let problems = $state<DetectorProblem[]>([]);
  let actionError = $state('');
  let comparing = $state<DiscoveryDetector | null>(null);
  let filter = $state<'all' | 'bundled' | 'user'>('all');
  let editing = $state<DiscoveryDetector | null>(null);
  let creating = $state(false);

  // One sort control, the "Sort by" drop-down Settings › Icons and Backgrounds use (Task 67, audit 2 F1).
  type SortKey = 'name' | 'category' | 'ports' | 'source';
  let sortKey = $state<SortKey>('name');
  const SORTS: { value: SortKey; label: string }[] = [
    { value: 'name', label: 'Name' },
    { value: 'category', label: 'Category' },
    { value: 'ports', label: 'Ports' },
    { value: 'source', label: 'Source' }
  ];

  // The shared pager (Task 67, audit 2 L2): it shows once the list is longer than 25.
  const LIST_KEY = 'settings-detectors';
  let page = $state(1);
  let pageSize = $state(readPageSize(LIST_KEY));
  function setFilter(f: typeof filter) { filter = f; page = 1; }
  // Clear filters puts focus on the All button it pressed.
  let allChip = $state<HTMLButtonElement>();
  $effect(() => {
    void sortKey;
    page = 1;
  });

  function sortValue(d: DiscoveryDetector, key: SortKey): string | number {
    switch (key) {
      case 'name': return d.name.toLowerCase();
      case 'category': return categoryLabel(d.category).toLowerCase();
      case 'ports': return d.ports[0] ?? 0;
      case 'source':
        // bundled-unmodified < bundled-modified < user — gives a natural grouping.
        if (d.source === 'user') return 2;
        return d.overridden ? 1 : 0;
    }
  }

  // The search (SearchField, rulebook 28): name, category or a port.
  let query = $state('');
  let searchBox = $state<HTMLInputElement>();
  const matchesQuery = (d: DiscoveryDetector) => {
    const q = query.trim().toLowerCase();
    if (!q) return true;
    return [d.name, categoryLabel(d.category), d.ports.join(' ')].some((t) => t.toLowerCase().includes(q));
  };
  const filtered = $derived(
    (filter === 'all' ? detectors : detectors.filter((d) => d.source === filter))
      .filter(matchesQuery)
      .slice()
      .sort((a, b) => {
        const av = sortValue(a, sortKey);
        const bv = sortValue(b, sortKey);
        if (av < bv) return -1;
        if (av > bv) return 1;
        // Tiebreak by name ascending for stable, predictable order.
        return a.name.toLowerCase().localeCompare(b.name.toLowerCase());
      })
  );

  const shown = $derived(paginate(filtered, page, pageSize).items);
  const FILTER_LABEL = { all: '', bundled: 'Built-in', user: 'Yours' } as const;

  const counts = $derived({
    all: detectors.length,
    bundled: detectors.filter((d) => d.source === 'bundled').length,
    user: detectors.filter((d) => d.source === 'user').length,
  });

  const staleCount = $derived(detectors.filter((d) => d.updatedSinceCustomised).length);
  const overrideCount = $derived(detectors.filter((d) => d.overridden).length);

  // THE Manage categories dialog (Task 96): the button beside Add detector, or ?manage=categories
  // (&category= marks one). Closing it reads the detectors and categories again, so every detector's
  // category and the Category drop-downs show a change at once; a failed read is said by the page's
  // LoadErrors (the detectors, the discovery categories).
  let managing = $state<{ reveal: string } | null>(null);
  openManageCategoriesFromAddress((reveal) => (managing = { reveal }));
  function closeManager() {
    managing = null;
    clearManageCategoriesAddress();
    void loadDiscoveryCategories();
    void refresh();
  }

  onMount(async () => {
    await waitForAuthChecked();
    if (!$isAuthenticated) {
      goto('/settings', { replaceState: true }); // logged out: Settings asks for the password in place
      return;
    }
    // The categories every detector's category is named from (the Manage categories dialog reads them too).
    void loadDiscoveryCategories();
    await refresh();
  });

  // Said under Match signatures for a detector the server flags (nothingToMatch): scans skip it.
  /** Under the ports of a detector that also recognises its app on any port (Task 110). */
  const ANY_PORT_NOTE = 'And any other port: HOPS knows it by how it answers';
  const NOTHING_TO_MATCH = 'This detector has nothing to match any more: site icons are no longer used. Add another rule or delete it.';

  function normalise(d: DiscoveryDetector): DiscoveryDetector {
    return {
      ...d,
      ports: d.ports ?? [],
      paths: d.paths ?? [],
      bodyContains: d.bodyContains ?? [],
      titleContains: d.titleContains ?? [],
      headerKeys: d.headerKeys ?? [],
      bodyPatterns: d.bodyPatterns ?? [],
      titlePatterns: d.titlePatterns ?? [],
      headerPatterns: d.headerPatterns ?? [],
      certNames: d.certNames ?? [],
      certPatterns: d.certPatterns ?? [],
      ...(d.builtin ? { builtin: normalise(d.builtin) } : {}),
    };
  }

  async function refresh() {
    loading = true;
    loadError = '';
    try {
      const resp = await listDetectors();
      // Defensive normalisation: each detector's array fields must be
      // arrays (not null/undefined) so downstream `.length` access
      // doesn't crash. Belt-and-braces alongside the backend's
      // nil-to-empty fix.
      detectors = (resp?.detectors ?? []).map(normalise);
      problems = resp?.problems ?? [];
    } catch (e) {
      loadError = errorReason(e);
      console.error('listDetectors failed:', e);
    } finally {
      loading = false;
    }
  }

  async function handleToggle(d: DiscoveryDetector) {
    if (d.source !== 'user') return;
    actionError = '';
    // Toggle is implemented as a PATCH with enabled flipped.
    const input: DiscoveryDetectorInput = wireInputFromDetector(d);
    input.enabled = !d.enabled;
    try {
      await updateDetector(d.id, input);
      d.enabled = !d.enabled;
      toast.success(`${d.enabled ? 'Turned on' : 'Turned off'} "${d.name}"`);
    } catch (e) {
      actionError = `Couldn't turn ${d.enabled ? 'off' : 'on'} "${d.name}": ${errorReason(e)}`;
    }
  }

  async function handleDelete(d: DiscoveryDetector) {
    if (d.source !== 'user') return;
    const ok = await confirm({
      title: `Delete "${d.name}"?`,
      message: "Scan results that already used this detector stay as they are; only new scans are affected. This can't be undone.",
      confirmText: 'Delete',
      confirmStyle: 'danger',
    });
    if (!ok) return;
    try {
      await deleteDetector(d.id);
      detectors = detectors.filter((x) => x.id !== d.id);
      toast.success(`Deleted "${d.name}"`);
    } catch (e) {
      actionError = `Couldn't delete "${d.name}": ${errorReason(e)}`;
    }
  }

  // Delete a damaged stored row (by its id, which is never shown: it is named by its name when
  // that much could be read). The row could not be read, so it cannot be edited; deleting is the
  // way out. The technical reason is in HOPS's log alone (fix round 25).
  function problemLabel(p: DetectorProblem): string {
    return p.name?.trim() ? `the unreadable detector "${p.name.trim()}"` : 'an unreadable detector';
  }
  async function handleDeleteProblem(p: DetectorProblem) {
    const label = problemLabel(p);
    const ok = await confirm({
      title: `Delete ${label}?`,
      message: p.name?.trim()
        ? `This saved detector can't be read, so scans skip it. This can't be undone.`
        : `One saved detector can't be read, so its name isn't known and scans skip it. This can't be undone.`,
      confirmText: 'Delete',
      confirmStyle: 'danger',
    });
    if (!ok) return;
    actionError = '';
    try {
      await deleteDetector(p.id);
      problems = problems.filter((x) => x.id !== p.id);
      toast.success(`Deleted ${label}`);
    } catch (e) {
      actionError = `Couldn't delete ${label}: ${errorReason(e)}`;
    }
  }

  // Keep my customised copy of a built-in that changed in this version.
  async function handleKeepMine(d: DiscoveryDetector) {
    actionError = '';
    try {
      await keepOverride(d.id);
      comparing = null;
      await refresh();
      toast.success(`Keeping your version of "${d.name}"`);
    } catch (e) {
      actionError = `Couldn't keep your version of "${d.name}": ${errorReason(e)}`;
    }
  }

  // Reset one bundled detector to its shipped defaults by deleting
  // the override row. The bundled definition then takes over on the
  // next scan. We refresh after so the UI shows the original fields.
  async function handleResetOverride(d: DiscoveryDetector) {
    if (d.source !== 'bundled' || !d.overridden) return;
    const ok = await confirm({
      title: `Reset "${d.name}" to built-in?`,
      message: 'Your changes to this detector will be discarded.',
      confirmText: 'Reset to built-in',
      confirmStyle: 'warning',
    });
    if (!ok) return;
    actionError = '';
    try {
      await deleteDetector(d.id);
      comparing = null;
      await refresh();
      toast.success(`Reset "${d.name}" to built-in`);
    } catch (e) {
      actionError = `Couldn't reset "${d.name}": ${errorReason(e)}`;
    }
  }

  // Bulk reset every bundled override. Leaves user/ customs alone.
  async function handleResetAll() {
    if (overrideCount === 0) return;
    const ok = await confirm({
      title: `Reset all ${countWords(overrideCount, 'customised detector')} to built-in?`,
      message: 'Every built-in detector you have customised goes back to its built-in version. Your own detectors are untouched.',
      confirmText: 'Reset all to built-in',
      confirmStyle: 'warning',
    });
    if (!ok) return;
    actionError = '';
    try {
      const { resetCount } = await resetAllOverrides();
      await refresh();
      toast.success(`Reset ${countWords(resetCount, 'detector')} to built-in`);
    } catch (e) {
      actionError = `Couldn't reset the detectors to built-in: ${errorReason(e)}`;
    }
  }

  function openCreate() {
    creating = true;
    editing = null;
  }

  // openEdit handles all three "open the form" cases:
  //   - user detector — edit existing user row
  //   - bundled with override — edit the existing override row
  //   - bundled without override — customize: form pre-populated with
  //     the bundled fields, save creates a new override row
  function openEdit(d: DiscoveryDetector) {
    editing = d;
    creating = false;
  }

  // Save dispatches based on the editing target:
  //   - editing user detector (id starts with user/) → PATCH /detectors/<id>
  //   - editing bundled override → PATCH /detectors/<id> (id is bundled ID)
  //   - first-time customize of bundled → PATCH /detectors/<id> (server upserts)
  //   - creating a brand-new user detector (no editing) → POST /detectors
  // A refused save throws: the form shows the server's reason inline and stays open.
  async function handleSave(input: DiscoveryDetectorInput) {
    let id: string;
    if (editing) {
      // PATCH against the existing or to-be-overridden ID.
      id = editing.id;
      await updateDetector(id, input);
      await refresh(); // re-pull so source/overridden flags refresh
      toast.success(`Saved "${input.name}"`);
    } else {
      const created = await createDetector(input);
      id = created.id;
      detectors = [...detectors, normalise(created)];
      toast.success(`Created "${input.name}"`);
    }
    editing = null;
    creating = false;
    await revealDetector(id);
  }

  /**
   * A detector was just created or changed: switch the Show buttons to All if they hide it, show the
   * page that holds it and mark it briefly ($lib/utils/revealRow), so it never lands unseen.
   */
  async function revealDetector(id: string) {
    const it = (d: DiscoveryDetector) => d.id === id;
    if (!filtered.some(it) && detectors.some(it)) setFilter('all');
    await tick();
    const p = pageHolding(filtered, it, pageSize);
    if (p) page = p;
    await markRow(`tbody[data-detector-id="${CSS.escape(id)}"]`);
  }

  // From the server's list (a category that no longer exists shows as Other, with the row's note).
  const categoryLabel = (slug: string) => categoryShown($discoveryCategories.list, slug).name;

  function wireInputFromDetector(d: DiscoveryDetector): DiscoveryDetectorInput {
    return {
      name: d.name,
      icon: d.icon,
      category: d.category,
      description: d.description,
      ports: d.ports,
      paths: d.paths,
      urlPath: d.urlPath,
      bodyContains: d.bodyContains,
      titleContains: d.titleContains,
      headerKeys: d.headerKeys,
      bodyPatterns: d.bodyPatterns,
      titlePatterns: d.titlePatterns,
      headerPatterns: d.headerPatterns,
      certNames: d.certNames,
      certPatterns: d.certPatterns,
      confidence: d.confidence,
      enabled: d.enabled,
    };
  }

  // Compact summary of the match grammar for the list row — e.g.
  // "title × 1, body × 3, header × 1".
  function signatureSummary(d: DiscoveryDetector): string {
    const parts: string[] = [];
    const title = d.titleContains.length + d.titlePatterns.length;
    const body = d.bodyContains.length + d.bodyPatterns.length;
    const header = d.headerKeys.length + d.headerPatterns.length;
    const cert = d.certNames.length + d.certPatterns.length;
    if (title > 0) parts.push(`title × ${title}`);
    if (body > 0) parts.push(`body × ${body}`);
    if (header > 0) parts.push(`header × ${header}`);
    if (cert > 0) parts.push(`certificate × ${cert}`);
    return parts.join(', ') || '—';
  }

  const COMPARE_FIELDS: Array<[string, (d: DiscoveryDetector) => string[]]> = [
    ['Body contains', (d) => d.bodyContains],
    ['Title contains', (d) => d.titleContains],
    ['Header keys', (d) => d.headerKeys],
    ['Body patterns', (d) => d.bodyPatterns],
    ['Title patterns', (d) => d.titlePatterns],
    ['Header patterns', (d) => d.headerPatterns],
    ['Certificate names', (d) => d.certNames],
    ['Certificate patterns', (d) => d.certPatterns],
    ['Ports', (d) => d.ports.map(String)],
    ['Probe paths', (d) => d.paths],
  ];

  function portsSummary(ports: number[]): string {
    if (ports.length === 0) return '—';
    if (ports.length <= 4) return ports.join(', ');
    return `${ports.slice(0, 4).join(', ')}, +${ports.length - 4}`;
  }
</script>

<div class="page">
  <header class="section-header">
    <h2 class="section-title">Detectors</h2>
    <div class="section-actions">
      {#if overrideCount > 0}
        <Button variant="secondary" icon="mdi:restart" onclick={handleResetAll}>
          Reset all to built-in ({formatCount(overrideCount)})
        </Button>
      {/if}
      <ManageCategoriesButton onclick={() => (managing = { reveal: '' })} />
      <ActionButton action="add" label="Add detector" onclick={openCreate} />
    </div>
  </header>

  <p class="lede">
    HOPS comes with detectors for {counts.bundled > 0 ? counts.bundled : 'many'} common home-lab apps. You can
    change any of them, and <b>Reset to built-in</b> puts one back. Add your own to recognise things HOPS doesn't
    recognise yet. Changes apply to the <em>next</em> scan you
    start — if a scan is already running, let it finish (or cancel it)
    first.
  </p>
  <DetectorHonestyNote />

  <div class="filter-bar">
    <SearchField bind:value={query} bind:input={searchBox} placeholder="Name, category or port…" oninput={() => (page = 1)}
      found={filtered.length} total={detectors.length} narrowed={filter !== 'all'} />
    <div class="filter-toggles" role="group" aria-label="Show">
      <button type="button" aria-pressed={filter === 'all'} onclick={() => setFilter('all')} bind:this={allChip}>
        All <span class="count" aria-label={`${counts.all} in all`}>{counts.all}</span>
      </button>
      <button type="button" aria-pressed={filter === 'bundled'} onclick={() => setFilter('bundled')}>
        Built-in <span class="count" aria-label={`${counts.bundled} in all`}>{counts.bundled}</span>
      </button>
      <button type="button" aria-pressed={filter === 'user'} onclick={() => setFilter('user')}>
        Yours <span class="count" aria-label={`${counts.user} in all`}>{counts.user}</span>
      </button>
    </div>
    <SortBy bind:value={sortKey} options={SORTS} />
  </div>

  {#if actionError && !comparing}
    <div class="alert-error notice" role="alert">{actionError}</div>
  {/if}

  {#if problems.length > 0}
    <div class="alert-error notice problems" role="alert">
      <!-- What it means and what to do, in plain words; the technical reason is in HOPS's log alone (owner, 2026-12-08:
           "failure technical details should go"; fix round 25). -->
      {#if problems.length === 1}
        <b>1 saved detector can't be read</b>: its saved settings are damaged, so scans skip it. Delete it to clear this
        message, then click Add detector at the top of the page to add it again if you still need it.
      {:else}
        <b>{formatCount(problems.length)} saved detectors can't be read</b>: their saved settings are damaged, so scans skip
        them. Delete them to clear this message, then click Add detector at the top of the page to add again any you still
        need.
      {/if}
      {LOGS_HAVE_REASON}.
      <ul>
        {#each problems as p, i (p.id)}
          <li>
            {p.name?.trim() ? `"${p.name.trim()}"` : `Unreadable detector ${i + 1}`}
            <ActionButton action="delete" small ariaLabel="Delete {p.name?.trim() ? `the unreadable detector ${p.name.trim()}` : `unreadable detector ${i + 1}`}" onclick={() => handleDeleteProblem(p)} />
          </li>
        {/each}
      </ul>
    </div>
  {/if}

  <!-- The Category column depends on this list: said above the table, as on scan results. -->
  {#if $discoveryCategories.error}
    <LoadError what="the discovery categories" error={$discoveryCategories.error} stale={$discoveryCategories.loaded} retryLabel="Retry the discovery categories" onretry={loadDiscoveryCategories} />
  {/if}

  {#if loading}
    <p class="muted">Loading…</p>
  {:else if loadError}
    <LoadError what="the detectors" error={loadError} onretry={refresh} />
  {:else if filtered.length === 0}
    {#if detectors.length === 0}
      <EmptyState icon="mdi:radar" text="No detectors yet. Click Add detector at the top of the page to add one." />
    {:else if filter === 'user' && !query.trim()}
      <EmptyState icon="mdi:radar" text="No detectors of your own yet. Click Add detector at the top of the page to add one." />
    {:else}
      <EmptyState
        text={nothingMatches(query, [FILTER_LABEL[filter]])}
        clear={{ label: clearLabel([FILTER_LABEL[filter]]), onclick: () => { query = ''; setFilter('all'); }, focus: () => (query.trim() ? searchBox : allChip) }}
      />
    {/if}
  {:else}
    <div class="table-scroll"><table class="data-table detectors">
      <thead>
        <tr>
          <th>Icon</th>
          <th>Name</th>
          <th>Category</th>
          <th>Ports</th>
          <th>Match signatures</th>
          <th>Source</th>
        </tr>
      </thead>
      <!-- Each detector is its own <tbody>: its fields, then a full-width line with its actions (as
           Discovery's results), so the buttons are always inside the table, at any width. -->
      {#each shown as d (d.id)}
        <tbody class="detector row-group" class:disabled={!d.enabled && d.source === 'user'} data-detector-id={d.id}>
          <tr class="fields">
            <td class="icon-cell">
              {#if !d.icon}
                <Icon icon="mdi:radar" width="22" />
              {:else if d.icon.startsWith('/') || d.icon.startsWith('http')}
                <img src={iconSrc(d.icon, $themeBackdrop)} alt="" width="22" height="22" onerror={(e) => { const img = e.currentTarget as HTMLImageElement; if (!showChosenIcon(img, d.icon)) img.style.display = 'none'; }} />
              {:else if d.icon.includes(':') && !isAppIcon(d.icon)}
                <Icon icon={drawnIconName(d.icon)} width="22" />
              {:else}
                {@const packaged = (isAppIcon(d.icon) ? drawnIcon(d.icon).address : undefined) ?? `${DASHBOARD_ICON_PREFIX}${d.icon}.svg`}
                <!-- An app: pointer is drawn as everywhere else (drawnIcon); a bare name is an older detector's. -->
                <img src={iconSrc(packaged, $themeBackdrop)} alt="" width="22" height="22" onerror={(e) => { const img = e.currentTarget as HTMLImageElement; if (!showChosenIcon(img, packaged)) img.style.display = 'none'; }} />
              {/if}
            </td>
            <td>
              <div class="name">{d.name}</div>
              {#if d.description}
                <div class="desc">{d.description}</div>
              {/if}
            </td>
            <td>
              {categoryLabel(d.category)}
              {#if d.categoryNote}<div class="desc cat-note" data-testid="category-note">{d.categoryNote}</div>{/if}
            </td>
            <td>
              <span class="mono">{portsSummary(d.ports)}</span>
              {#if d.anyPort}<div class="desc" data-testid="any-port-note">{ANY_PORT_NOTE}</div>{/if}
            </td>
            <td class="muted">
              {signatureSummary(d)}
              <!-- Server-set, as categoryNote: a detector of yours that only had site icons (no longer used). -->
              {#if d.nothingToMatch}<div class="desc" data-testid="nothing-to-match-note">{NOTHING_TO_MATCH}</div>{/if}
            </td>
            <td>
              <span class="badge badge--{d.source === 'user' ? 'success' : 'info'}">{d.source === 'user' ? 'Yours' : 'Built-in'}</span>
              {#if d.source === 'bundled' && d.overridden}
                <span class="badge badge--warning badge--pill" title="You've customised this built-in detector">Customised</span>
              {/if}
              {#if d.source === 'user' && !d.enabled}
                <span class="badge badge--neutral badge--pill">Off</span>
              {/if}
            </td>
          </tr>
          <tr class="actions-line">
            <td colspan="6">
              <div class="row-actions" role="group" aria-label="Actions for {d.name}">
              {#if d.source === 'user'}
                <ActionButton action={d.enabled ? 'turn-off' : 'turn-on'} small ariaLabel="{d.enabled ? 'Turn off' : 'Turn on'} detector {d.name}" onclick={() => handleToggle(d)} />
                <ActionButton action="edit" small ariaLabel="Edit detector {d.name}" onclick={() => openEdit(d)} />
                <ActionButton action="delete" small ariaLabel="Delete detector {d.name}" onclick={() => handleDelete(d)} />
              {:else if d.overridden}
                <ActionButton action="edit" small ariaLabel="Edit {d.name}" onclick={() => openEdit(d)} />
                <ActionButton action="reset" small label="Reset to built-in" ariaLabel="Reset {d.name} to built-in" onclick={() => handleResetOverride(d)} />
              {:else}
                <ActionButton action="edit" small ariaLabel="Edit {d.name}" title="Edit… (saves your own copy of the built-in)" onclick={() => openEdit(d)} />
              {/if}
              </div>
            </td>
          </tr>
          {#if d.updatedSinceCustomised}
            <tr class="stale-row">
              <td colspan="6">
                <div class="stale-banner status-banner boxed">
                  <Icon icon="mdi:alert-outline" width="18" />
                  <span class="stale-text"><b>Updated in this version since you customised it.</b> The built-in {d.name} changed; your customised copy still applies and is not updated automatically.</span>
                  <span class="stale-actions">
                    <Button variant="secondary" onclick={() => { actionError = ''; comparing = d; }}>Compare</Button>
                    <Button variant="secondary" onclick={() => handleKeepMine(d)}>Keep mine</Button>
                    <Button variant="secondary" onclick={() => handleResetOverride(d)}>Reset to built-in</Button>
                  </span>
                </div>
              </td>
            </tr>
          {/if}
        </tbody>
      {/each}
    </table></div>
    <Pager listKey={LIST_KEY} total={filtered.length} bind:page bind:size={pageSize} name="Detectors" />
  {/if}
</div>

{#if managing}
  <!-- As on Settings › Icons and Settings › Backgrounds. A change re-reads the detectors (their categories may move). -->
  <DiscoveryCategoryManager reveal={managing.reveal} onchanged={() => void refresh()} onclose={closeManager} />
{/if}

{#if comparing}
  <Modal id="detector-compare-modal" title="Compare — {comparing.name}" titleIcon="mdi:compare" size="large" onClose={() => { comparing = null; actionError = ''; }}>
    {#if actionError}
      <div class="alert-error notice" role="alert">{actionError}</div>
    {/if}
    <p class="muted small">Read-only. The built-in is what this version ships; yours is what is in use.</p>
    <div class="compare">
      <div class="compare-head">Field</div>
      <div class="compare-head">Built-in (this version)</div>
      <div class="compare-head">Yours</div>
      {#each COMPARE_FIELDS as [label, pick] (label)}
        {@const mine = pick(comparing)}
        {@const theirs = comparing.builtin ? pick(comparing.builtin) : []}
        {#if mine.length > 0 || theirs.length > 0}
          <div class="compare-label">{label}</div>
          <ul class="compare-col" class:differs={JSON.stringify(mine) !== JSON.stringify(theirs)}>
            {#each theirs as t (t)}<li class="mono">{t}</li>{:else}<li class="muted">none</li>{/each}
          </ul>
          <ul class="compare-col" class:differs={JSON.stringify(mine) !== JSON.stringify(theirs)}>
            {#each mine as t (t)}<li class="mono">{t}</li>{:else}<li class="muted">none</li>{/each}
          </ul>
        {/if}
      {/each}
    </div>
    {#snippet footer()}
      <div class="stale-actions">
        <!-- Cancel beside the actions (the × closes it too); never a footer Close. -->
        <ActionButton action="cancel" onclick={() => { comparing = null; actionError = ''; }} />
        {#if comparing}
          {@const c = comparing}
          {#if c.updatedSinceCustomised}
            <Button variant="secondary" onclick={() => handleKeepMine(c)}>Keep mine</Button>
          {/if}
          <Button variant="secondary" onclick={() => handleResetOverride(c)}>Reset to built-in</Button>
        {/if}
      </div>
    {/snippet}
  </Modal>
{/if}

{#if creating || editing}
  <DetectorEditModal
    detector={editing}
    onSave={handleSave}
    onCancel={() => { creating = false; editing = null; }}
  />
{/if}

<style>
  /* Width, title and header-action layout come from the settings shell. */
  .page { color: var(--text-primary); }
  /* .lede ships from app.css */
  .muted { color: var(--text-secondary); }
  .muted.small { font-size: var(--font-small); }

  .filter-bar { display: flex; flex-wrap: wrap; align-items: flex-end; justify-content: space-between; gap: 0.75rem 1rem; margin-bottom: 1rem; }
  .notice { margin-bottom: 1rem; }
  .problems ul { margin: 0.5rem 0 0; padding-left: 1.2rem; }
  .problems li { margin: 0.3rem 0; }
  .stale-row td { padding: 0 var(--space-3) 0.6rem; }
  /* The look is app.css .status-banner (boxed, warning): the theme's colours. */
  .stale-banner { flex-wrap: wrap; gap: 0.6rem; padding: 0.6rem 0.8rem; }
  .stale-text { flex: 1 1 16rem; min-width: 0; }
  .stale-actions { display: inline-flex; gap: 0.4rem; flex-wrap: wrap; }
  .compare { display: grid; grid-template-columns: 9rem 1fr 1fr; gap: 0.4rem 0.8rem; font-size: var(--font-small); margin-top: 0.6rem; }
  .compare-head { font-weight: 600; border-bottom: 1px solid var(--border); padding-bottom: 0.3rem; }
  .compare-label { color: var(--text-secondary); }
  .compare-col { list-style: none; margin: 0; padding: 0; overflow-wrap: anywhere; }
  .compare-col.differs { background: var(--bg-tertiary); }


  /* table.detectors chrome ships from .data-table (its headers don't sort: Sort by does). Only the
     disabled-row tweak specific to this page remains. */
  table.detectors th, table.detectors td { padding: 0.6rem var(--space-3); font-size: var(--font-small); vertical-align: middle; }
  table.detectors tbody.disabled { opacity: 0.55; }
  /* One detector = one <tbody class="row-group"> (app.css), as Discovery's results. */
  .mono { font-family: var(--font-mono); }

  .icon-cell { width: 36px; text-align: center; }
  .name { font-weight: 500; }
  .desc { color: var(--text-secondary); font-size: var(--font-small); margin-top: 0.1rem; }

  /* .badge / .badge--{tone} live in app.css: the words as written ("Built-in"), never forced capitals. */
  .badge--warning.badge--pill,
  .badge--neutral.badge--pill { margin-left: 0.3rem; }

</style>
