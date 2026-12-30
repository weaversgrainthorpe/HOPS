<script lang="ts">
  import { iconSrc, showChosenIcon } from '#lib/utils/packagedIcon.ts';
  import { countWords, formatCount } from '#lib/utils/formatCount.ts';
  import { themeBackdrop } from '#lib/stores/themeBackdrop.ts';
  import { onMount, tick } from 'svelte';
  import { markRow, pageHolding } from '#lib/utils/revealRow.ts';
  import { goto } from '$app/navigation';
  import Icon from '@iconify/svelte';
  import { drawnIconName } from '#lib/icons/iconSets.ts';
  import { iconUrlSummary } from '#lib/icons/iconManage.ts';
  import { drawnIcon, isYoursIcon, provideIconEntries } from '#lib/icons/iconPointer.ts';
  import Button from '#lib/components/shared/Button.svelte';
  import ActionButton from '#lib/components/shared/ActionButton.svelte';
  import LoadError from '#lib/components/shared/LoadError.svelte';
  import { errorReason } from '#lib/utils/errors.ts';
  import { isAuthenticated, waitForAuthChecked } from '#lib/stores/auth.ts';
  import { toast } from '#lib/stores/toast.ts';
  import { confirm } from '#lib/stores/confirmModal.ts';
  import {
    listDetectors, createDetector, saveDetector, switchDetector, deleteDetector, resetDetector,
    keepChangedDetector, resetAllDetectors,
  } from '#lib/utils/api.ts';
  import type { DetectorSave, ListedDetector, PictureEntry } from '#lib/generated/wire.ts';
  import type { DetectorRuleKind } from '#lib/generated/lists.ts';
  import DiscoveryCategoryManager from '#lib/components/admin/DiscoveryCategoryManager.svelte';
  import ManageCategoriesButton from '#lib/components/admin/ManageCategoriesButton.svelte';
  import { openManageCategoriesFromAddress, clearManageCategoriesAddress } from '#lib/icons/manageCategoriesAddress.ts';
  import { discoveryCategories, loadDiscoveryCategories, categoryShown } from '#lib/settings/discoveryCategories.ts';
  import Modal from '#lib/components/shared/Modal.svelte';
  import DetectorEditModal from '#lib/components/admin/DetectorEditModal.svelte';
  import DetectorHonestyNote from '#lib/components/settings/DetectorHonestyNote.svelte';
  import Pager from '#lib/components/shared/Pager.svelte';
  import SearchField from '#lib/components/shared/SearchField.svelte';
  import EmptyState from '#lib/components/shared/EmptyState.svelte';
  import SortBy from '#lib/components/shared/SortBy.svelte';
  import { clearLabel, nothingMatches } from '#lib/utils/noMatch.ts';
  import { paginate, readPageSize } from '#lib/utils/pager.ts';

  // The list as the server sent it (from the tables since phase 3.7b b12): a detector that can't be read fails the
  // whole list, said by its LoadError with Retry, never the built-ins alone as if there were none of yours.
  let detectors = $state<ListedDetector[]>([]);
  /** The entries of the icons the detectors point at: one of yours is drawn from its entry (as a dashboard's are). */
  let icons = $state<PictureEntry[]>([]);
  provideIconEntries(() => icons);
  let loading = $state(true);
  /** The list has been read, so its counts are true: until then, and after a read that failed, none is shown (never "0"). */
  let counted = $state(false);
  let loadError = $state('');
  // The last failed action: shown as a banner, never only as a toast.
  let actionError = $state('');
  let comparing = $state<ListedDetector | null>(null);
  let filter = $state<'all' | 'bundled' | 'user'>('all');
  let editing = $state<ListedDetector | null>(null);
  let creating = $state(false);

  /** Which of the Show buttons a detector is under: HOPS's built-ins (as they are, or your copies) or yours. */
  const sourceOf = (d: ListedDetector): 'bundled' | 'user' => (d.builtIn ? 'bundled' : 'user');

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

  function sortValue(d: ListedDetector, key: SortKey): string | number {
    switch (key) {
      case 'name': return d.name.toLowerCase();
      case 'category': return categoryLabel(d.category).toLowerCase();
      case 'ports': return d.ports[0] ?? 0;
      case 'source':
        // built-in as HOPS has it < your copy of a built-in < yours — gives a natural grouping.
        if (!d.builtIn) return 2;
        return d.changed ? 1 : 0;
    }
  }

  // The search (SearchField, rulebook 28): name, category or a port.
  let query = $state('');
  let searchBox = $state<HTMLInputElement>();
  const matchesQuery = (d: ListedDetector) => {
    const q = query.trim().toLowerCase();
    if (!q) return true;
    return [d.name, categoryLabel(d.category), d.ports.join(' ')].some((t) => t.toLowerCase().includes(q));
  };
  const filtered = $derived(
    (filter === 'all' ? detectors : detectors.filter((d) => sourceOf(d) === filter))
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
    bundled: detectors.filter((d) => d.builtIn).length,
    user: detectors.filter((d) => !d.builtIn).length,
  });

  const overrideCount = $derived(detectors.filter((d) => d.changed && d.builtIn).length);
  // Of those, the ones that are Off: Reset to built-in keeps them Off (controller, re-check 2026-12-12), and the
  // question says so.
  const overrideOffCount = $derived(detectors.filter((d) => d.changed && d.builtIn && !d.enabled).length);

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
      goto('/settings', { replace: true }); // logged out: Settings asks for the password in place
      return;
    }
    // The categories every detector's category is named from (the Manage categories dialog reads them too).
    void loadDiscoveryCategories();
    await refresh();
  });

  // Said under Things to match for a detector the server flags (nothingToMatch): scans skip it.
  /** Under the ports of a detector that also recognises its app on any port (Task 110). */
  const ANY_PORT_NOTE = 'And any other port: HOPS knows it by how it answers';
  const NOTHING_TO_MATCH = 'This detector has nothing to match any more: site icons are no longer used. Add another thing to match, or delete it.';

  async function refresh() {
    loading = true;
    loadError = '';
    try {
      const resp = await listDetectors();
      detectors = resp.detectors;
      icons = resp.icons;
      counted = true;
    } catch (e) {
      counted = false;
      loadError = errorReason(e);
      console.error('listDetectors failed:', e);
    } finally {
      loading = false;
    }
  }

  // Turn on / Turn off, for a built-in as for one of yours (owner 2026-12-12, "off really means off": a scan runs
  // neither a built-in that is Off nor HOPS's own definition of it). Only On or Off changes (a built-in you never
  // changed stays HOPS's own, review F1 (a)), so the row changes in place and the button keeps the focus.
  async function handleToggle(d: ListedDetector) {
    if (d.unknown) return;
    actionError = '';
    try {
      await switchDetector(d.ref, !d.enabled);
      d.enabled = !d.enabled;
      toast.success(`${d.enabled ? 'Turned on' : 'Turned off'} "${d.name}"`);
    } catch (e) {
      actionError = `Couldn't turn ${d.enabled ? 'off' : 'on'} "${d.name}": ${errorReason(e)}`;
    }
  }

  async function handleDelete(d: ListedDetector) {
    if (d.builtIn && !d.unknown) return;
    const ok = await confirm({
      title: `Delete "${d.name}"?`,
      message: d.unknown
        ? "HOPS no longer has this built-in detector, so your copy of it is all there is. Scans stop using it, and any results it found in the latest scan are deleted with it (tiles you already added stay). This can't be undone."
        : "Scans stop using it, and any results it found in the latest scan are deleted with it (tiles you already added stay). This can't be undone.",
      confirmText: 'Delete',
      confirmStyle: 'danger',
    });
    if (!ok) return;
    actionError = '';
    try {
      if (d.unknown) {
        await resetDetector(d.ref);
        toast.success(`Deleted "${d.name}"`);
      } else {
        const { results } = await deleteDetector(d.ref);
        toast.success(results > 0 ? `Deleted "${d.name}" and ${countWords(results, 'result')} it found in the latest scan` : `Deleted "${d.name}"`);
      }
      await refresh();
    } catch (e) {
      actionError = `Couldn't delete "${d.name}": ${errorReason(e)}`;
    }
  }

  // Keep my customised copy of a built-in that changed in this version.
  async function handleKeepMine(d: ListedDetector) {
    actionError = '';
    try {
      await keepChangedDetector(d.ref);
      comparing = null;
      await refresh();
      toast.success(`Keeping your version of "${d.name}"`);
    } catch (e) {
      actionError = `Couldn't keep your version of "${d.name}": ${errorReason(e)}`;
    }
  }

  // Reset one built-in detector to HOPS's version: your copy of it is thrown away, and the built-in takes over on
  // the next scan, On or Off as your copy was (an Off one stays Off). The list is read again so it shows the built-in's fields.
  async function handleResetOverride(d: ListedDetector) {
    if (!d.builtIn || !d.changed) return;
    const ok = await confirm({
      title: `Reset "${d.name}" to built-in?`,
      message: d.enabled
        ? 'Your changes to this detector will be discarded.'
        : 'Your changes to this detector will be discarded. It stays Off.',
      confirmText: 'Reset to built-in',
      confirmStyle: 'warning',
    });
    if (!ok) return;
    actionError = '';
    try {
      await resetDetector(d.ref);
      comparing = null;
      await refresh();
      toast.success(`Reset "${d.name}" to built-in`);
    } catch (e) {
      actionError = `Couldn't reset "${d.name}": ${errorReason(e)}`;
    }
  }

  // Reset every built-in you changed, each kept On or Off. Leaves your own detectors alone.
  async function handleResetAll() {
    if (overrideCount === 0) return;
    const ok = await confirm({
      title: `Reset all ${countWords(overrideCount, 'customised detector')} to built-in?`,
      message: 'Every built-in detector you have customised goes back to its built-in version. Your own detectors are untouched.' +
        (overrideOffCount === 0 ? ''
          : overrideOffCount === 1
            ? ' 1 of the customised ones is Off and stays Off.'
            : ` ${formatCount(overrideOffCount)} of the customised ones are Off and stay Off.`),
      confirmText: 'Reset all to built-in',
      confirmStyle: 'warning',
    });
    if (!ok) return;
    actionError = '';
    try {
      const { reset } = await resetAllDetectors();
      await refresh();
      toast.success(`Reset ${countWords(reset, 'detector')} to built-in`);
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
  function openEdit(d: ListedDetector) {
    editing = d;
    creating = false;
  }

  // Save: Edit… saves the detector it opened by its ref (yours; or a built-in, kept as your copy of it, the first save
  // making the copy, unless only On changed: then the server only switches it, re-check G1); Add detector adds one of yours. A refused save throws: the form shows the server's reason
  // inline and stays open. The list is read again, so the row shows what was saved (and its icon's entry).
  async function handleSave(input: DetectorSave) {
    let ref: string;
    if (editing) {
      ref = (await saveDetector(editing.ref, input)).ref;
      toast.success(`Saved "${input.name}"`);
    } else {
      ref = (await createDetector(input)).ref;
      toast.success(`Created "${input.name}"`);
    }
    editing = null;
    creating = false;
    await refresh();
    await revealDetector(ref);
  }

  /**
   * A detector was just created or changed: switch the Show buttons to All if they hide it, show the
   * page that holds it and mark it briefly (#lib/utils/revealRow), so it never lands unseen.
   */
  async function revealDetector(ref: string) {
    const it = (d: ListedDetector) => d.ref === ref;
    if (!filtered.some(it) && detectors.some(it)) setFilter('all');
    await tick();
    const p = pageHolding(filtered, it, pageSize);
    if (p) page = p;
    await markRow(`tbody[data-detector-id="${CSS.escape(ref)}"]`);
  }

  // From the server's list (a category that no longer exists shows as Other, with the row's note).
  const categoryLabel = (slug: string) => categoryShown($discoveryCategories.list, slug).name;

  const rule = (d: ListedDetector, kind: DetectorRuleKind): string[] => d.rules[kind] ?? [];

  // Compact summary of the match grammar for the list row — e.g.
  // "title × 1, body × 3, header × 1".
  function signatureSummary(d: ListedDetector): string {
    const parts: string[] = [];
    const n = (...kinds: DetectorRuleKind[]) => kinds.reduce((sum, k) => sum + rule(d, k).length, 0);
    const title = n('title-contains', 'title-pattern');
    const body = n('body-contains', 'body-pattern');
    const header = n('header-key', 'header-pattern');
    const cert = n('cert-name', 'cert-pattern');
    if (title > 0) parts.push(`title × ${title}`);
    if (body > 0) parts.push(`body × ${body}`);
    if (header > 0) parts.push(`header × ${header}`);
    if (cert > 0) parts.push(`certificate × ${cert}`);
    return parts.join(', ') || '—';
  }

  /** An icon in words, as the icon field says it; none is no line. */
  function iconWords(pointer: string): string[] {
    const drawn = drawnIcon(pointer, [icons]);
    if (drawn.missing) return ['Icon missing'];
    if (drawn.address) return [iconUrlSummary(drawn.address, isYoursIcon(pointer) ? icons.find((e) => e.ref === pointer)?.name : '')];
    return drawn.name ? [drawn.name] : [];
  }

  type CompareField = [string, (d: ListedDetector) => string[]];
  // What a detector says about its app; then what a scan finds the app by. Reset to built-in puts back all of it.
  const ABOUT_FIELDS: CompareField[] = [
    ['Name', (d) => [d.name]],
    ['Description', (d) => (d.description ? [d.description] : [])],
    ['Icon', (d) => iconWords(d.icon)],
    ['Category', (d) => [categoryLabel(d.category)]],
    ['Page to open', (d) => (d.urlPath ? [d.urlPath] : [])],
    ['Confidence', (d) => [d.confidence.charAt(0).toUpperCase() + d.confidence.slice(1)]],
  ];
  // Header keys match in any capitals and ports in any order (a copy is kept in small letters and in number order), so
  // neither is a difference.
  const FIND_FIELDS: CompareField[] = [
    ['Body contains', (d) => rule(d, 'body-contains')],
    ['Title contains', (d) => rule(d, 'title-contains')],
    ['Header keys', (d) => rule(d, 'header-key').map((h) => h.toLowerCase())],
    ['Body patterns', (d) => rule(d, 'body-pattern')],
    ['Title patterns', (d) => rule(d, 'title-pattern')],
    ['Header patterns', (d) => rule(d, 'header-pattern')],
    ['Certificate names', (d) => rule(d, 'cert-name')],
    ['Certificate patterns', (d) => rule(d, 'cert-pattern')],
    ['Ports', (d) => [...d.ports].sort((a, b) => a - b).map(String)],
    ['Probe paths', (d) => rule(d, 'path')],
  ];
  /** The copy finds its app exactly as the built-in does now: only what it says about the app may differ. */
  const findsTheSame = (d: ListedDetector) =>
    !!d.builtInNow && FIND_FIELDS.every(([, pick]) => JSON.stringify(pick(d)) === JSON.stringify(pick(d.builtInNow!)));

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
      found={filtered.length} total={counted ? detectors.length : undefined} narrowed={filter !== 'all'} />
    <div class="filter-toggles" role="group" aria-label="Show">
      <button type="button" aria-pressed={filter === 'all'} onclick={() => setFilter('all')} bind:this={allChip}>
        All{' '}{#if counted}<span class="count" aria-label={`${counts.all} in all`}>{counts.all}</span>{/if}
      </button>
      <button type="button" aria-pressed={filter === 'bundled'} onclick={() => setFilter('bundled')}>
        Built-in{' '}{#if counted}<span class="count" aria-label={`${counts.bundled} in all`}>{counts.bundled}</span>{/if}
      </button>
      <button type="button" aria-pressed={filter === 'user'} onclick={() => setFilter('user')}>
        Yours{' '}{#if counted}<span class="count" aria-label={`${counts.user} in all`}>{counts.user}</span>{/if}
      </button>
    </div>
    <SortBy bind:value={sortKey} options={SORTS} />
  </div>

  {#if actionError && !comparing}
    <div class="alert-error notice" role="alert">{actionError}</div>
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
          <th>Things to match</th>
          <th>Source</th>
        </tr>
      </thead>
      <!-- Each detector is its own <tbody>: its fields, then a full-width line with its actions (as
           Discovery's results), so the buttons are always inside the table, at any width. -->
      {#each shown as d (d.ref)}
        {@const drawn = drawnIcon(d.icon, [icons])}
        <tbody class="detector row-group" data-detector-id={d.ref}>
          <tr class="fields">
            <td class="icon-cell">
              {#if drawn.address}
                {@const address = drawn.address}
                <!-- A pointer, drawn as everywhere else (drawnIcon): an app icon by its key, one of yours from its entry. -->
                <img src={iconSrc(address, $themeBackdrop)} alt="" width="22" height="22" onerror={(e) => { const img = e.currentTarget as HTMLImageElement; if (!showChosenIcon(img, address)) img.style.display = 'none'; }} />
              {:else if drawn.name}
                <Icon icon={drawnIconName(drawn.name)} width="22" />
              {:else}
                <Icon icon="mdi:radar" width="22" />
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
              <span class="badge badge--{d.builtIn ? 'info' : 'success'}">{d.builtIn ? 'Built-in' : 'Yours'}</span>
              {#if d.builtIn && d.changed}
                <span class="badge badge--warning badge--pill" title="You've customised this built-in detector">Customised</span>
              {/if}
              {#if !d.enabled}
                <span class="badge badge--neutral badge--pill">Off</span>
              {/if}
            </td>
          </tr>
          <tr class="actions-line">
            <td colspan="6">
              <div class="row-actions" role="group" aria-label="Actions for {d.name}">
              {#if !d.builtIn}
                <ActionButton action={d.enabled ? 'turn-off' : 'turn-on'} small ariaLabel="{d.enabled ? 'Turn off' : 'Turn on'} detector {d.name}" onclick={() => handleToggle(d)} />
                <ActionButton action="edit" small ariaLabel="Edit detector {d.name}" onclick={() => openEdit(d)} />
                <ActionButton action="delete" small ariaLabel="Delete detector {d.name}" onclick={() => handleDelete(d)} />
              {:else if d.unknown}
                <!-- A copy of a built-in this HOPS no longer has: nothing to edit it against or reset it to. -->
                <ActionButton action="delete" small ariaLabel="Delete detector {d.name}" onclick={() => handleDelete(d)} />
              {:else if d.changed}
                <ActionButton action={d.enabled ? 'turn-off' : 'turn-on'} small ariaLabel="{d.enabled ? 'Turn off' : 'Turn on'} detector {d.name}" onclick={() => handleToggle(d)} />
                <ActionButton action="edit" small ariaLabel="Edit {d.name}" onclick={() => openEdit(d)} />
                <ActionButton action="reset" small label="Reset to built-in" ariaLabel="Reset {d.name} to built-in" onclick={() => handleResetOverride(d)} />
              {:else}
                <ActionButton action={d.enabled ? 'turn-off' : 'turn-on'} small ariaLabel="{d.enabled ? 'Turn off' : 'Turn on'} detector {d.name}" onclick={() => handleToggle(d)} />
                <ActionButton action="edit" small ariaLabel="Edit {d.name}" title="Edit… (saves your own copy of the built-in)" onclick={() => openEdit(d)} />
              {/if}
              </div>
            </td>
          </tr>
          {#if d.unknown}
            <tr class="stale-row">
              <td colspan="6">
                <div class="stale-banner status-banner boxed" data-testid="unknown-built-in">
                  <Icon icon="mdi:alert-outline" width="18" />
                  <span class="stale-text"><b>HOPS no longer has this built-in detector.</b> Your customised copy of {d.name} still applies to scans. Nothing to do if you still want it; if not, click Delete just above.</span>
                </div>
              </td>
            </tr>
          {:else if d.outOfDate}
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
    {#if findsTheSame(comparing)}
      <p data-testid="finds-the-same">What HOPS finds the app by (its ports, pages and things to match) is the same in both, so you can keep yours.</p>
    {/if}
    <div class="compare">
      <div class="compare-head">Field</div>
      <div class="compare-head">Built-in (this version)</div>
      <div class="compare-head">Yours</div>
      {#each [...ABOUT_FIELDS, ...FIND_FIELDS] as [label, pick] (label)}
        {@const exact = FIND_FIELDS.some(([l]) => l === label)}
        {@const mine = pick(comparing)}
        {@const theirs = comparing.builtInNow ? pick(comparing.builtInNow) : []}
        {#if mine.length > 0 || theirs.length > 0}
          <div class="compare-label">{label}</div>
          <ul class="compare-col" class:differs={JSON.stringify(mine) !== JSON.stringify(theirs)}>
            {#each theirs as t (t)}<li class:mono={exact}>{t}</li>{:else}<li class="muted">none</li>{/each}
          </ul>
          <ul class="compare-col" class:differs={JSON.stringify(mine) !== JSON.stringify(theirs)}>
            {#each mine as t (t)}<li class:mono={exact}>{t}</li>{:else}<li class="muted">none</li>{/each}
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
          {#if c.outOfDate}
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


  /* table.detectors chrome ships from .data-table (its headers don't sort: Sort by does). */
  table.detectors th, table.detectors td { padding: 0.6rem var(--space-3); font-size: var(--font-small); vertical-align: middle; }
  /* One detector = one <tbody class="row-group"> (app.css), as Discovery's results. */
  .mono { font-family: var(--font-mono); }

  .icon-cell { width: 36px; text-align: center; }
  .name { font-weight: 500; }
  .desc { color: var(--text-secondary); font-size: var(--font-small); margin-top: 0.1rem; }

  /* .badge / .badge--{tone} live in app.css: the words as written ("Built-in"), never forced capitals. */
  .badge--warning.badge--pill,
  .badge--neutral.badge--pill { margin-left: 0.3rem; }

</style>
