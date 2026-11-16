<script lang="ts">
  import { onMount } from 'svelte';
  import { goto } from '$app/navigation';
  import Icon from '@iconify/svelte';
  import Button from '$lib/components/shared/Button.svelte';
  import DetectorHonestyNote from '$lib/components/settings/DetectorHonestyNote.svelte';
  import { isAuthenticated, waitForAuthChecked } from '$lib/stores/auth';
  import { toast } from '$lib/stores/toast';
  import { confirm } from '$lib/stores/confirmModal';
  import {
    listScans, deleteScan, cancelScan,
    type DiscoveryScan, type ScanState, type DiscoveryScanChanges,
  } from '$lib/utils/api';

  let scans = $state<DiscoveryScan[]>([]);
  let loading = $state(true);
  let loadError = $state('');
  // Off only when the list loaded and is empty: a failed load says so itself and leaves it on.
  let noScansYet = $derived(!loading && !loadError && scans.length === 0);
  const diagnosticsOffReason = 'Not available until you have run a scan: Diagnostics shows what your scans found.';
  let changes = $state<Record<string, DiscoveryScanChanges>>({});
  let changesErrors = $state<Record<string, string>>({});
  let startProblem = $state('');

  onMount(async () => {
    await waitForAuthChecked();
    if (!$isAuthenticated) {
      goto('/settings', { replaceState: true }); // logged out: Settings asks for the password in place
      return;
    }
    await refresh();
  });

  async function refresh() {
    loading = true;
    loadError = '';
    try {
      const { scans: list, changes: changesMap, changesErrors: errMap, startProblem: sp } = await listScans();
      startProblem = sp ?? '';
      scans = list;
      changes = changesMap ?? {};
      changesErrors = errMap ?? {};
    } catch (e) {
      loadError = `Couldn't load the scans: ${e instanceof Error && e.message ? e.message : 'HOPS gave no reason'}`;
    } finally {
      loading = false;
    }
  }

  async function handleCancel(id: string) {
    try {
      await cancelScan(id);
      toast.success('Scan cancelled');
      await refresh();
    } catch (e) {
      toast.error(`Couldn't cancel the scan: ${e instanceof Error && e.message ? e.message : 'HOPS gave no reason'}`);
    }
  }

  async function handleDelete(id: string) {
    const ok = await confirm({
      title: 'Delete scan',
      message: 'Delete this scan and its results? This can\'t be undone.',
      confirmText: 'Delete',
      confirmStyle: 'danger',
    });
    if (!ok) return;
    try {
      await deleteScan(id);
      toast.success('Scan deleted');
      await refresh();
    } catch (e) {
      toast.error(`Couldn't delete the scan: ${e instanceof Error && e.message ? e.message : 'HOPS gave no reason'}`);
    }
  }

  function stateBadge(state: ScanState): { label: string; class: string } {
    switch (state) {
      case 'running':  return { label: 'Running',   class: 'badge--info' };
      case 'pending':  return { label: 'Pending',   class: 'badge--warning' };
      case 'complete': return { label: 'Complete',  class: 'badge--success' };
      case 'promoted': return { label: 'Added',  class: 'badge--accent' };
      case 'cancelled':return { label: 'Cancelled', class: 'badge--neutral' };
      case 'failed':   return { label: 'Failed',    class: 'badge--danger' };
    }
  }

  function fmtTime(ts?: string): string {
    if (!ts) return '';
    const d = new Date(ts);
    if (isNaN(d.getTime())) return ts;
    return d.toLocaleString();
  }
</script>

<svelte:head>
  <title>Network discovery — HOPS</title>
</svelte:head>

<div class="page">
  <header class="section-header">
    <h2 class="section-title">Discovery</h2>
    <div class="section-actions">
      <!-- The order people need them: scan first, then tune detectors, then diagnose. -->
      <Button variant="primary" icon="mdi:radar" onclick={() => goto('/settings/discovery/new')}>
        New scan
      </Button>
      <Button variant="secondary" icon="mdi:radar" onclick={() => goto('/settings/discovery/detectors')}>
        Manage detectors
      </Button>
      <!-- Diagnostics works from scan results: with none yet it is off, and says why (hover or focus). -->
      <span class="diag-wrap" title={noScansYet ? diagnosticsOffReason : undefined}>
        <Button
          variant="secondary"
          icon="mdi:magnify-scan"
          disabled={noScansYet}
          onclick={() => goto('/settings/discovery/diagnostics')}
        >
          Diagnostics
        </Button>
        {#if noScansYet}<span class="sr-only">({diagnosticsOffReason})</span>{/if}
      </span>
    </div>
  </header>

  <p class="lede">
    Scan your home network for devices and services — web apps, NAS drives,
    smart-home devices, printers, UPSes — then add the ones you want as tiles.
    A scan's results are kept, so you can start a scan now and pick from it later.
  </p>
  <p class="lede-aside">
    It's a head start, not magic: what it finds depends on your network and any
    firewalls or security software, so expect a few wrong guesses and a few
    misses. Nothing is added until you tick it in the scan's results. Use
    <b>Diagnostics</b> to teach HOPS about anything it didn't recognise.
  </p>
  <DetectorHonestyNote />

  {#if loading}
    <p class="muted">Loading…</p>
  {:else if loadError}
    <div class="error">{loadError}</div>
  {:else if scans.length === 0}
    <div class="empty-state">
      <Icon icon="mdi:radar" width="48" />
      <p>No scans yet. Press <b>New scan</b> to find what's running on your home network.</p>
    </div>
  {:else}
    {#if startProblem}
      <div class="error" role="alert">{startProblem}</div>
    {/if}
    <div class="table-scroll"><table class="data-table scans">
      <thead>
        <tr>
          <th>Created</th>
          <th>Addresses</th>
          <th>State</th>
          <th>Progress</th>
          <th>Since previous</th>
          <th>Label</th>
          <th class="actions-col">Actions</th>
        </tr>
      </thead>
      <tbody>
        {#each scans as scan (scan.id)}
          {@const b = stateBadge(scan.state)}
          <tr>
            <td>{fmtTime(scan.createdAt)}</td>
            <td class="mono">{scan.cidr}</td>
            <td>
              <span class="badge {b.class}">{b.label}</span>
              {#if scan.state === 'failed' && scan.errorMessage}
                <div class="fail-why">{scan.errorMessage}</div>
              {/if}
            </td>
            <td>
              {#if scan.progressTotal > 0}
                {scan.progressDone} / {scan.progressTotal}
              {:else}
                —
              {/if}
            </td>
            <td class="since">
              {#if changesErrors[scan.id]}
                <span class="badge badge--danger" title={changesErrors[scan.id]}>couldn't compare with the previous scan</span>
              {:else if changes[scan.id]}
                {@const c = changes[scan.id]}
                <span class="badge badge--success" title="{c.new} new since the previous scan">+{c.new}</span>
                <span class="badge badge--danger" title="{c.gone} gone since the previous scan">−{c.gone}</span>
                {#if c.changed > 0}<span class="muted" title="{c.changed} changed"> ~{c.changed}</span>{/if}
              {:else}
                <span class="muted">—</span>
              {/if}
            </td>
            <td>{scan.label ?? ''}</td>
            <td class="actions">
              <button class="action" onclick={() => goto(`/settings/discovery/${scan.id}`)} title="Open results" aria-label="Open results">
                <Icon icon="mdi:open-in-app" width="18" />
              </button>
              {#if scan.state === 'running' || scan.state === 'pending'}
                <button class="action" onclick={() => handleCancel(scan.id)} title="Cancel scan" aria-label="Cancel scan">
                  <Icon icon="mdi:stop" width="18" />
                </button>
              {/if}
              <button class="action danger" onclick={() => handleDelete(scan.id)} title="Delete scan" aria-label="Delete scan">
                <Icon icon="mdi:trash-can" width="18" />
              </button>
            </td>
          </tr>
        {/each}
      </tbody>
    </table></div>
  {/if}
</div>

<style>
  /* Width, title and header-action layout come from the settings shell. */
  .page { color: var(--text-primary); }
  /* .lede and .lede-aside ship from app.css */
  .muted { color: var(--text-secondary); }
  /* Why a scan failed, under its badge (e.g. a restart stopped it). */
  .fail-why { margin-top: 0.25rem; font-size: 0.85em; color: var(--text-secondary); max-width: 22rem; }
  .error {
    background: var(--bg-tertiary);
    border: 1px solid var(--color-error, #b00);
    border-radius: var(--radius-md);
    padding: 0.8rem 1rem;
  }

  /* table.scans chrome ships from .data-table in app.css */
  .mono { font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; }

  /* .badge + .badge--{tone} now live in app.css — see the badge taxonomy. */

  .actions-col { width: 1%; white-space: nowrap; }
  .actions { display: flex; gap: 0.35rem; }
  .action {
    background: transparent;
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    padding: 0.3rem 0.45rem;
    color: var(--text-primary);
    cursor: pointer;
    display: inline-flex;
    align-items: center;
  }
  .action:hover { background: var(--bg-tertiary); }
  /* Delete is drawn one way everywhere: red fill, white bin (the btn-danger colours). */
  .action.danger { background: var(--danger-solid); border-color: var(--danger-solid); color: #fff; }
  .action.danger:hover { background: var(--danger-solid-hover); border-color: var(--danger-solid-hover); }
</style>
