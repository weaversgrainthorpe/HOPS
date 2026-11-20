<script lang="ts">
  import { formatDate, dateStyle } from '$lib/utils/dateTime';
  import { formatCount } from '$lib/utils/formatCount';
  import { onMount } from 'svelte';
  import { goto } from '$app/navigation';
  import Button from '$lib/components/shared/Button.svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import LoadError from '$lib/components/shared/LoadError.svelte';
  import EmptyState from '$lib/components/shared/EmptyState.svelte';
  import { errorReason } from '$lib/utils/errors';
  import DetectorHonestyNote from '$lib/components/settings/DetectorHonestyNote.svelte';
  import { isAuthenticated, waitForAuthChecked } from '$lib/stores/auth';
  import { toast } from '$lib/stores/toast';
  import { confirm } from '$lib/stores/confirmModal';
  import {
    listScans, deleteScan, cancelScan,
    type DiscoveryScan, type ScanState, type DiscoveryScanChanges,
  } from '$lib/utils/api';
  import { scanAddresses, jobNoun, deleteScanQuestion, isFileScan } from '$lib/settings/fileSites';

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
      loadError = errorReason(e);
    } finally {
      loading = false;
    }
  }

  async function handleCancel(scan: DiscoveryScan) {
    const noun = jobNoun(scan);
    try {
      await cancelScan(scan.id);
      toast.success(`Cancelled the ${noun}`);
      await refresh();
    } catch (e) {
      toast.error(`Couldn't cancel the ${noun}: ${errorReason(e)}`);
    }
  }

  async function handleDelete(scan: DiscoveryScan) {
    const noun = jobNoun(scan);
    const ok = await confirm(deleteScanQuestion(scan, fmtTime(scan.createdAt)));
    if (!ok) return;
    try {
      await deleteScan(scan.id);
      toast.success(`Deleted the ${noun}`);
      await refresh();
    } catch (e) {
      toast.error(`Couldn't delete the ${noun}: ${errorReason(e)}`);
    }
  }

  /** A row's name for its buttons (rulebook 16: "Delete Home" where a list repeats the button). */
  function rowName(scan: DiscoveryScan): string {
    return isFileScan(scan) ? `the check from ${fmtTime(scan.createdAt)}` : `the scan of ${scan.cidr} from ${fmtTime(scan.createdAt)}`;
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

  const fmtTime = (ts?: string) => formatDate(ts, 'dateTime', $dateStyle);
</script>

<div class="page">
  <header class="section-header">
    <h2 class="section-title">Discovery</h2>
    <div class="section-actions">
      <!-- The pages under Discovery, named as the sidebar names them, then the main action last on the
           right (rulebook 15). -->
      <Button variant="secondary" icon="mdi:file-search-outline" onclick={() => goto('/settings/discovery/file')}>
        Sites from a file
      </Button>
      <Button variant="secondary" icon="mdi:radar" onclick={() => goto('/settings/discovery/detectors')}>
        Detectors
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
      <Button variant="primary" icon="mdi:radar" onclick={() => goto('/settings/discovery/new')}>
        New scan
      </Button>
    </div>
  </header>

  <p class="lede">
    Scan your home network for devices and services — web apps, NAS drives,
    smart-home devices, printers, UPSes — or check the sites listed in a file you
    already have (Sites from a file), then add the ones you want as tiles.
    Results are kept, so you can start a scan now and pick from it later.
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
    <LoadError what="the scans" error={loadError} onretry={refresh} />
  {:else if scans.length === 0}
    <EmptyState icon="mdi:radar">No scans yet. Click <b>New scan</b> to find what's running on your home network.</EmptyState>
  {:else}
    {#if startProblem}
      <div class="alert-error notice" role="alert">{startProblem}</div>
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
          {@const name = rowName(scan)}
          <tr>
            <td>{fmtTime(scan.createdAt)}</td>
            <!-- A check of the addresses from your file has no range: it says so. -->
            <td class:mono={scan.intensity !== 'file'}>{scanAddresses(scan)}</td>
            <td>
              <span class="badge {b.class}">{b.label}</span>
              {#if scan.state === 'failed' && scan.errorMessage}
                <div class="fail-why">{scan.errorMessage}</div>
              {/if}
            </td>
            <td>
              {#if scan.progressTotal > 0}
                {formatCount(scan.progressDone)} of {formatCount(scan.progressTotal)}
              {:else}
                —
              {/if}
            </td>
            <td class="since">
              {#if changesErrors[scan.id]}
                <span class="badge badge--danger" title={`Couldn't compare with the previous ${jobNoun(scan)}: ${changesErrors[scan.id]}`}>Not compared</span>
              {:else if changes[scan.id]}
                {@const c = changes[scan.id]}
                <span class="badge badge--success" title="{c.new} new since the previous {jobNoun(scan)}">+{c.new}</span>
                <span class="badge badge--danger" title="{c.gone} gone since the previous {jobNoun(scan)}">−{c.gone}</span>
                {#if c.changed > 0}<span class="muted" title="{c.changed} changed"> ~{c.changed}</span>{/if}
              {:else}
                <span class="muted">—</span>
              {/if}
            </td>
            <!-- A check's label is "From your file", as its Addresses say: said once. -->
            <td>{scan.label && scan.label !== scanAddresses(scan) ? scan.label : ''}</td>
            <td class="actions">
              <ActionButton action="open" iconOnly title="Open the results" ariaLabel={`Open the results of ${name}`} onclick={() => goto(`/settings/discovery/${scan.id}`)} />
              {#if scan.state === 'running' || scan.state === 'pending'}
                <ActionButton action="cancel" iconOnly title={`Cancel the ${jobNoun(scan)}`} ariaLabel={`Cancel ${name}`} onclick={() => handleCancel(scan)} />
              {/if}
              <ActionButton action="delete" iconOnly title={`Delete the ${jobNoun(scan)}`} ariaLabel={`Delete ${name}`} onclick={() => handleDelete(scan)} />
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
  .fail-why { margin-top: 0.25rem; font-size: var(--font-small); color: var(--text-secondary); max-width: 22rem; }
  .notice { margin-bottom: 1rem; }

  /* table.scans chrome ships from .data-table in app.css */
  .mono { font-family: var(--font-mono); }

  /* .badge + .badge--{tone} now live in app.css — see the badge taxonomy. */

  .actions-col { width: 1%; white-space: nowrap; }
  .actions { display: flex; gap: 0.35rem; }
</style>
