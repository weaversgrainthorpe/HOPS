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
      const { scans: list, changes: changesMap, changesErrors: errMap } = await listScans();
      scans = list;
      changes = changesMap ?? {};
      changesErrors = errMap ?? {};
    } catch (e) {
      loadError = e instanceof Error ? e.message : 'Failed to load scans';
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
      toast.error(e instanceof Error ? e.message : 'Cancel failed');
    }
  }

  async function handleDelete(id: string) {
    const ok = await confirm({
      title: 'Delete scan draft',
      message: 'Delete this draft and all its results?',
      confirmText: 'Delete',
      confirmStyle: 'danger',
    });
    if (!ok) return;
    try {
      await deleteScan(id);
      toast.success('Draft deleted');
      await refresh();
    } catch (e) {
      toast.error(e instanceof Error ? e.message : 'Delete failed');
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
    Scan your LAN for devices and services — web apps, NAS gear, smart-home
    devices, printers, UPSes — then bulk-add the ones you want as dashboard
    tiles. Drafts persist between sessions; start a scan now, curate it later.
  </p>
  <p class="lede-aside">
    Discovery is a head-start, not a magic wand — results depend on your
    network, firewalls, host-based AV, and whether services respond to
    unauthenticated probes. Expect some false positives and some missing
    apps. Every scan is a reviewable draft you curate before any tile
    lands on a dashboard; use the <b>Diagnostics</b> view to teach HOPS
    about anything it didn't recognise.
  </p>
  <DetectorHonestyNote />

  {#if loading}
    <p class="muted">Loading…</p>
  {:else if loadError}
    <div class="error">{loadError}</div>
  {:else if scans.length === 0}
    <div class="empty-state">
      <Icon icon="mdi:radar" width="48" />
      <p>No scans yet. Press <b>New scan</b> to discover services on your LAN.</p>
    </div>
  {:else}
    <div class="table-scroll"><table class="data-table scans">
      <thead>
        <tr>
          <th>Created</th>
          <th>Targets</th>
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
            <td><span class="badge {b.class}">{b.label}</span></td>
            <td>
              {#if scan.progressTotal > 0}
                {scan.progressDone} / {scan.progressTotal}
              {:else}
                —
              {/if}
            </td>
            <td class="since">
              {#if changesErrors[scan.id]}
                <span class="badge badge--danger" title={changesErrors[scan.id]}>comparison failed</span>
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
              <button class="action" onclick={() => goto(`/settings/discovery/${scan.id}`)} title="Open draft" aria-label="Open scan draft">
                <Icon icon="mdi:open-in-app" width="18" />
              </button>
              {#if scan.state === 'running' || scan.state === 'pending'}
                <button class="action" onclick={() => handleCancel(scan.id)} title="Cancel scan" aria-label="Cancel scan">
                  <Icon icon="mdi:stop" width="18" />
                </button>
              {/if}
              <button class="action danger" onclick={() => handleDelete(scan.id)} title="Delete draft" aria-label="Delete scan draft">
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
