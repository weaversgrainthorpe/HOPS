<script lang="ts">
  import { iconSrc } from '$lib/utils/packagedIcon';
  import { onMount } from 'svelte';
  import { goto } from '$app/navigation';
  import Icon from '@iconify/svelte';
  import Button from '$lib/components/shared/Button.svelte';
  import { isAuthenticated, waitForAuthChecked } from '$lib/stores/auth';
  import { toast } from '$lib/stores/toast';
  import { confirm } from '$lib/stores/confirmModal';
  import {
    listDetectors, createDetector, updateDetector, deleteDetector,
    keepOverride, resetAllOverrides,
    CATEGORY_LIST,
    type DiscoveryDetector, type DiscoveryDetectorInput, type DiscoveryCategory,
    type DetectorProblem,
  } from '$lib/utils/api';
  import Modal from '$lib/components/shared/Modal.svelte';
  import DetectorEditModal from '$lib/components/admin/DetectorEditModal.svelte';
  import DetectorHonestyNote from '$lib/components/settings/DetectorHonestyNote.svelte';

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

  type SortKey = 'name' | 'category' | 'ports' | 'source';
  let sortKey = $state<SortKey>('name');
  let sortAsc = $state(true);

  function sortBy(key: SortKey) {
    if (sortKey === key) {
      sortAsc = !sortAsc;
    } else {
      sortKey = key;
      sortAsc = true;
    }
  }

  function sortValue(d: DiscoveryDetector, key: SortKey): string | number {
    switch (key) {
      case 'name': return d.name.toLowerCase();
      case 'category': return d.category;
      case 'ports': return d.ports[0] ?? 0;
      case 'source':
        // bundled-unmodified < bundled-modified < user — gives a natural grouping.
        if (d.source === 'user') return 2;
        return d.overridden ? 1 : 0;
    }
  }

  const filtered = $derived(
    (filter === 'all' ? detectors : detectors.filter((d) => d.source === filter))
      .slice()
      .sort((a, b) => {
        const av = sortValue(a, sortKey);
        const bv = sortValue(b, sortKey);
        if (av < bv) return sortAsc ? -1 : 1;
        if (av > bv) return sortAsc ? 1 : -1;
        // Tiebreak by name ascending for stable, predictable order.
        return a.name.toLowerCase().localeCompare(b.name.toLowerCase());
      })
  );

  const counts = $derived({
    all: detectors.length,
    bundled: detectors.filter((d) => d.source === 'bundled').length,
    user: detectors.filter((d) => d.source === 'user').length,
  });

  const staleCount = $derived(detectors.filter((d) => d.updatedSinceCustomised).length);
  const overrideCount = $derived(detectors.filter((d) => d.overridden).length);

  onMount(async () => {
    await waitForAuthChecked();
    if (!$isAuthenticated) {
      goto('/settings', { replaceState: true }); // logged out: Settings asks for the password in place
      return;
    }
    await refresh();
  });

  function normalise(d: DiscoveryDetector): DiscoveryDetector {
    return {
      ...d,
      ports: d.ports ?? [],
      paths: d.paths ?? [],
      bodyContains: d.bodyContains ?? [],
      titleContains: d.titleContains ?? [],
      headerKeys: d.headerKeys ?? [],
      faviconHashes: d.faviconHashes ?? [],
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
      loadError = e instanceof Error ? e.message : 'Failed to load detectors';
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
      toast.success(d.enabled ? 'Detector enabled' : 'Detector disabled');
    } catch (e) {
      actionError = `Couldn't ${d.enabled ? 'disable' : 'enable'} "${d.name}": ${e instanceof Error ? e.message : 'toggle failed'}`;
    }
  }

  async function handleDelete(d: DiscoveryDetector) {
    if (d.source !== 'user') return;
    const ok = await confirm({
      title: `Delete detector "${d.name}"?`,
      message: 'Existing scan results that already used this detector stay intact — only new scans are affected.',
      confirmText: 'Delete',
      confirmStyle: 'danger',
    });
    if (!ok) return;
    try {
      await deleteDetector(d.id);
      detectors = detectors.filter((x) => x.id !== d.id);
      toast.success('Detector deleted');
    } catch (e) {
      actionError = `Couldn't delete "${d.name}": ${e instanceof Error ? e.message : 'HOPS gave no reason'}`;
    }
  }

  // Delete a damaged stored row (by its id, which is never shown: it is named by its name when
  // that much could be read). The row could not be read, so it cannot be edited; deleting is the
  // way out. The technical reason stays behind the row's Details.
  function problemLabel(p: DetectorProblem): string {
    return p.name?.trim() ? `the unreadable detector "${p.name.trim()}"` : 'an unreadable detector';
  }
  async function handleDeleteProblem(p: DetectorProblem) {
    const label = problemLabel(p);
    const ok = await confirm({
      title: `Delete ${label}?`,
      message: p.name?.trim()
        ? `This saved detector can't be read, so scans skip it. Deleting it removes it for good.`
        : `One saved detector can't be read, so its name isn't known and scans skip it. Deleting it removes it for good.`,
      confirmText: 'Delete',
      confirmStyle: 'danger',
    });
    if (!ok) return;
    actionError = '';
    try {
      await deleteDetector(p.id);
      problems = problems.filter((x) => x.id !== p.id);
      toast.success('Unreadable detector deleted');
    } catch (e) {
      actionError = `Couldn't delete ${label}: ${e instanceof Error ? e.message : 'HOPS gave no reason'}`;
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
      actionError = `Couldn't keep your version of "${d.name}": ${e instanceof Error ? e.message : 'request failed'}`;
    }
  }

  // Reset one bundled detector to its shipped defaults by deleting
  // the override row. The bundled definition then takes over on the
  // next scan. We refresh after so the UI shows the original fields.
  async function handleResetOverride(d: DiscoveryDetector) {
    if (d.source !== 'bundled' || !d.overridden) return;
    const ok = await confirm({
      title: `Reset "${d.name}" to defaults?`,
      message: 'Your changes to this detector will be discarded.',
      confirmText: 'Reset',
      confirmStyle: 'warning',
    });
    if (!ok) return;
    actionError = '';
    try {
      await deleteDetector(d.id);
      comparing = null;
      await refresh();
      toast.success(`"${d.name}" reset to built-in`);
    } catch (e) {
      actionError = `Couldn't reset "${d.name}": ${e instanceof Error && e.message ? e.message : 'HOPS gave no reason'}`;
    }
  }

  // Bulk reset every bundled override. Leaves user/ customs alone.
  async function handleResetAll() {
    if (overrideCount === 0) return;
    const ok = await confirm({
      title: `Reset all ${overrideCount} customisation${overrideCount === 1 ? '' : 's'}?`,
      message: 'Every built-in detector you have customised goes back to its built-in version. Your own detectors are untouched.',
      confirmText: 'Reset all',
      confirmStyle: 'warning',
    });
    if (!ok) return;
    actionError = '';
    try {
      const { resetCount } = await resetAllOverrides();
      await refresh();
      toast.success(`${resetCount} customisation${resetCount === 1 ? '' : 's'} reset`);
    } catch (e) {
      actionError = `Couldn't reset customisations: ${e instanceof Error ? e.message : 'reset failed'}`;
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
    if (editing) {
      // PATCH against the existing or to-be-overridden ID.
      await updateDetector(editing.id, input);
      await refresh(); // re-pull so source/overridden flags refresh
      toast.success(editing.source === 'bundled' ? 'Customisation saved' : 'Detector saved');
    } else {
      const created = await createDetector(input);
      detectors = [...detectors, normalise(created)];
      toast.success('Detector created');
    }
    editing = null;
    creating = false;
  }

  function categoryLabel(slug: DiscoveryCategory): string {
    return CATEGORY_LIST.find((c) => c.slug === slug)?.label ?? slug;
  }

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
      faviconHashes: d.faviconHashes,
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
    if ((d.faviconHashes?.length ?? 0) > 0) parts.push(`favicon × ${d.faviconHashes.length}`);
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
    ['Favicon hashes', (d) => (d.faviconHashes ?? []).map(String)],
    ['Ports', (d) => d.ports.map(String)],
    ['Probe paths', (d) => d.paths],
  ];

  function portsSummary(ports: number[]): string {
    if (ports.length === 0) return '—';
    if (ports.length <= 4) return ports.join(', ');
    return `${ports.slice(0, 4).join(', ')}, +${ports.length - 4}`;
  }
</script>

<svelte:head>
  <title>Discovery detectors — HOPS</title>
</svelte:head>

<div class="page">
  <!-- The way back to the Discovery list, at the top. -->
  <a class="back-link" href="/settings/discovery"><span class="chevron" aria-hidden="true">‹</span> Discovery</a>
  <header class="section-header">
    <h2 class="section-title">Discovery detectors</h2>
    <div class="section-actions">
      {#if overrideCount > 0}
        <Button variant="secondary" icon="mdi:restart" onclick={handleResetAll}>
          Reset all customisations ({overrideCount})
        </Button>
      {/if}
      <Button variant="primary" icon="mdi:plus" onclick={openCreate}>
        Add detector
      </Button>
    </div>
  </header>

  <p class="lede">
    HOPS comes with detectors for {counts.bundled > 0 ? counts.bundled : 'many'} common homelab services. You can
    tweak any of them, and any tweak you make can be undone in one click
    (Reset to built-in). Add your own to recognise things HOPS doesn't
    recognise yet. Changes apply to the <em>next</em> scan you
    start — if a scan is already running, let it finish (or cancel it)
    first.
  </p>
  <DetectorHonestyNote />

  <div class="filter-bar filter-toggles" role="group" aria-label="Show">
    <button type="button" aria-pressed={filter === 'all'} onclick={() => (filter = 'all')}>
      All ({counts.all})
    </button>
    <button type="button" aria-pressed={filter === 'bundled'} onclick={() => (filter = 'bundled')}>
      Built-in ({counts.bundled})
    </button>
    <button type="button" aria-pressed={filter === 'user'} onclick={() => (filter = 'user')}>
      Yours ({counts.user})
    </button>
  </div>

  {#if actionError && !comparing}
    <div class="error" role="alert">{actionError}</div>
  {/if}

  {#if problems.length > 0}
    <div class="error problems" role="alert">
      <b>{problems.length === 1 ? '1 saved detector' : `${problems.length} saved detectors`} can't be read</b>
      and {problems.length === 1 ? 'is' : 'are'} skipped by scans. Delete {problems.length === 1 ? 'it' : 'them'} to clear this message.
      <ul>
        {#each problems as p, i (p.id)}
          <li>
            {p.name?.trim() ? `"${p.name.trim()}"` : `Unreadable detector ${i + 1}`}
            <button type="button" class="action danger" aria-label="Delete {p.name?.trim() ? `the unreadable detector ${p.name.trim()}` : `unreadable detector ${i + 1}`}" onclick={() => handleDeleteProblem(p)}>
              <Icon icon="mdi:trash-can" width="16" /> Delete
            </button>
            <details class="problem-details"><summary>Details</summary>{p.reason}</details>
          </li>
        {/each}
      </ul>
    </div>
  {/if}

  {#if loading}
    <p class="muted">Loading…</p>
  {:else if loadError}
    <div class="error">{loadError}</div>
  {:else if filtered.length === 0}
    <div class="empty-state">
      <Icon icon="mdi:radar" width="48" />
      {#if filter === 'user'}
        <p>No user detectors yet. Press <b>Add detector</b> to define one.</p>
      {:else}
        <p>No detectors in this view.</p>
      {/if}
    </div>
  {:else}
    <div class="table-scroll"><table class="data-table detectors">
      <thead>
        <tr>
          <th>Icon</th>
          <th class="sortable">
            <button type="button" onclick={() => sortBy('name')}>
              Name {#if sortKey === 'name'}<span class="arrow">{sortAsc ? '▲' : '▼'}</span>{/if}
            </button>
          </th>
          <th class="sortable">
            <button type="button" onclick={() => sortBy('category')}>
              Category {#if sortKey === 'category'}<span class="arrow">{sortAsc ? '▲' : '▼'}</span>{/if}
            </button>
          </th>
          <th class="sortable">
            <button type="button" onclick={() => sortBy('ports')}>
              Ports {#if sortKey === 'ports'}<span class="arrow">{sortAsc ? '▲' : '▼'}</span>{/if}
            </button>
          </th>
          <th>Match signatures</th>
          <th class="sortable">
            <button type="button" onclick={() => sortBy('source')}>
              Source {#if sortKey === 'source'}<span class="arrow">{sortAsc ? '▲' : '▼'}</span>{/if}
            </button>
          </th>
          <th class="actions-col">Actions</th>
        </tr>
      </thead>
      <tbody>
        {#each filtered as d (d.id)}
          <tr class:disabled={!d.enabled && d.source === 'user'}>
            <td class="icon-cell">
              {#if !d.icon}
                <Icon icon="mdi:radar" width="22" />
              {:else if d.icon.startsWith('/') || d.icon.startsWith('http')}
                <img src={iconSrc(d.icon)} alt="" width="22" height="22" onerror={(e) => ((e.currentTarget as HTMLImageElement).style.display = 'none')} />
              {:else if d.icon.includes(':')}
                <Icon icon={d.icon} width="22" />
              {:else}
                <img src={iconSrc(`/api/icons/dashboard/${d.icon}.svg`)} alt="" width="22" height="22" onerror={(e) => ((e.currentTarget as HTMLImageElement).style.display = 'none')} />
              {/if}
            </td>
            <td>
              <div class="name">{d.name}</div>
              {#if d.description}
                <div class="desc">{d.description}</div>
              {/if}
            </td>
            <td>{categoryLabel(d.category)}</td>
            <td class="mono">{portsSummary(d.ports)}</td>
            <td class="muted">{signatureSummary(d)}</td>
            <td>
              <span class="badge badge--{d.source === 'user' ? 'success' : 'info'}">{d.source}</span>
              {#if d.source === 'bundled' && d.overridden}
                <span class="badge badge--warning badge--pill" title="You've customized this bundled detector">modified</span>
              {/if}
              {#if d.source === 'user' && !d.enabled}
                <span class="badge badge--neutral badge--pill">disabled</span>
              {/if}
            </td>
            <td class="actions">
              {#if d.source === 'user'}
                <button class="action" onclick={() => handleToggle(d)} title={d.enabled ? 'Disable' : 'Enable'} aria-label={(d.enabled ? 'Disable detector ' : 'Enable detector ') + d.name}>
                  <Icon icon={d.enabled ? 'mdi:eye' : 'mdi:eye-off'} width="18" />
                </button>
                <button class="action" onclick={() => openEdit(d)} title="Edit" aria-label="Edit detector {d.name}">
                  <Icon icon="mdi:pencil" width="18" />
                </button>
                <button class="action danger" onclick={() => handleDelete(d)} title="Delete" aria-label="Delete detector {d.name}">
                  <Icon icon="mdi:trash-can" width="18" />
                </button>
              {:else if d.overridden}
                <button class="action" onclick={() => openEdit(d)} aria-label="Edit {d.name}" title="Edit">
                  <Icon icon="mdi:pencil" width="18" />
                </button>
                <button class="action" onclick={() => handleResetOverride(d)} aria-label="Reset {d.name} to bundled defaults" title="Reset to bundled defaults">
                  <Icon icon="mdi:restart" width="18" />
                </button>
              {:else}
                <button class="action" onclick={() => openEdit(d)} aria-label="Edit {d.name}" title="Edit">
                  <Icon icon="mdi:tune" width="18" />
                </button>
              {/if}
            </td>
          </tr>
          {#if d.updatedSinceCustomised}
            <tr class="stale-row">
              <td colspan="7">
                <div class="stale-banner">
                  <span><b>Updated in this version since you customised it.</b> The built-in {d.name} changed; your customised copy still applies and is not updated automatically.</span>
                  <span class="stale-actions">
                    <Button variant="secondary" onclick={() => { actionError = ''; comparing = d; }}>Compare</Button>
                    <Button variant="secondary" onclick={() => handleKeepMine(d)}>Keep mine</Button>
                    <Button variant="secondary" onclick={() => handleResetOverride(d)}>Reset to built-in</Button>
                  </span>
                </div>
              </td>
            </tr>
          {/if}
        {/each}
      </tbody>
    </table></div>
  {/if}
</div>

{#if comparing}
  <Modal id="detector-compare-modal" title="Compare — {comparing.name}" titleIcon="mdi:compare" maxWidth="820px" onClose={() => { comparing = null; actionError = ''; }}>
    {#if actionError}
      <div class="error" role="alert">{actionError}</div>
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
        <Button variant="secondary" onclick={() => { comparing = null; actionError = ''; }}>Close</Button>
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
  .muted.small { font-size: 0.82rem; }

  .filter-bar { margin-bottom: 1rem; }
  .error { margin-bottom: 1rem; }
  .problems ul { margin: 0.5rem 0 0; padding-left: 1.2rem; }
  .problems li { margin: 0.3rem 0; }
  .stale-row td { padding: 0 var(--space-3) 0.6rem; }
  .stale-banner {
    display: flex; flex-wrap: wrap; gap: 0.6rem; align-items: center; justify-content: space-between;
    background: var(--bg-tertiary); border: 1px solid var(--color-warning, #d97706);
    border-radius: var(--radius-md); padding: 0.6rem 0.8rem; font-size: 0.88rem;
  }
  .stale-actions { display: inline-flex; gap: 0.4rem; flex-wrap: wrap; }
  .compare { display: grid; grid-template-columns: 9rem 1fr 1fr; gap: 0.4rem 0.8rem; font-size: 0.88rem; margin-top: 0.6rem; }
  .compare-head { font-weight: 600; border-bottom: 1px solid var(--border); padding-bottom: 0.3rem; }
  .compare-label { color: var(--text-secondary); }
  .compare-col { list-style: none; margin: 0; padding: 0; overflow-wrap: anywhere; }
  .compare-col.differs { background: var(--bg-tertiary); }

  .error { background: var(--bg-tertiary); border: 1px solid var(--color-error, #b00); border-radius: var(--radius-md); padding: 0.8rem 1rem; }

  /* table.detectors chrome ships from .data-table. Only sort-header
     + disabled-row tweaks specific to this page remain. */
  table.detectors th, table.detectors td { padding: 0.6rem var(--space-3); font-size: 0.92rem; vertical-align: middle; }
  table.detectors thead th.sortable { padding: 0; }
  table.detectors thead th.sortable button {
    width: 100%;
    text-align: left;
    background: transparent;
    border: 0;
    padding: 0.6rem var(--space-3);
    font: inherit;
    font-weight: 600;
    color: var(--text-primary);
    cursor: pointer;
    display: flex;
    align-items: center;
    gap: var(--space-1);
  }
  table.detectors thead th.sortable button:hover { background: var(--bg-secondary); }
  table.detectors thead th.sortable .arrow { font-size: 0.7rem; color: var(--text-secondary); }
  table.detectors tbody tr.disabled { opacity: 0.55; }
  .mono { font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; }

  .icon-cell { width: 36px; text-align: center; }
  .name { font-weight: 500; }
  .desc { color: var(--text-secondary); font-size: 0.82rem; margin-top: 0.1rem; }

  /* .badge / .badge--{tone} live in app.css. The page-local "source"
     badge stays uppercase via .badge--pill applied as needed. */
  .badge { text-transform: uppercase; letter-spacing: 0.04em; }
  .badge--warning.badge--pill,
  .badge--neutral.badge--pill { margin-left: 0.3rem; }

  .actions-col { width: 1%; white-space: nowrap; }
  .actions { display: flex; gap: 0.3rem; align-items: center; }
  .action {
    background: transparent; border: 1px solid var(--border);
    border-radius: var(--radius-md); padding: 0.3rem 0.45rem;
    color: var(--text-primary); cursor: pointer;
    display: inline-flex; align-items: center;
  }
  .action:hover { background: var(--bg-tertiary); }
  /* Delete is drawn one way everywhere: red fill, white bin (the btn-danger colours). */
  .action.danger { background: var(--danger-solid); border-color: var(--danger-solid); color: #fff; }
  .action.danger:hover { background: var(--danger-solid-hover); border-color: var(--danger-solid-hover); }
</style>
