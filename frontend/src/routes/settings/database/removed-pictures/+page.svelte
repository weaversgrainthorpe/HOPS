<script lang="ts">
  /**
   * Settings › Database › Removed pictures (Task 195, owner 2026-11-27): when old data arrives (the first
   * start after an update or a restore, or an import), HOPS tries once to copy each icon or background
   * picture at a web address on another site into HOPS (once more, at the next start, only if
   * an update didn't finish). Those it couldn't copy were removed, and so were pictures of the admin's own whose file was
   * missing or couldn't be used; each pass that found any is one list here, kept until the admin deletes it (never
   * replaced by a newer one): when it ran and what brought it, then each picture's old address (with any
   * password or key taken out), why, and where it was used (THE places list: Locate, and Edit… for a tile).
   * The model is the earlier "Not copied into HOPS yet" list (address, why, places), without Retry.
   * Download text and Download CSV are the Logs page's two buttons (one per format). The admin notice
   * after a pass links here.
   */
  import { onMount } from 'svelte';
  import Button from '#lib/components/shared/Button.svelte';
  import ActionButton from '#lib/components/shared/ActionButton.svelte';
  import EmptyState from '#lib/components/shared/EmptyState.svelte';
  import LoadError from '#lib/components/shared/LoadError.svelte';
  import Pager from '#lib/components/shared/Pager.svelte';
  import UsagePlaces from '#lib/components/shared/UsagePlaces.svelte';
  import { getRemovedPictures, deleteRemovedPictures, type RemovedRecord } from '#lib/utils/api.ts';
  import { refreshServerNotices } from '#lib/stores/config.ts';
  import { confirm } from '#lib/stores/confirmModal.ts';
  import { toast } from '#lib/stores/toast.ts';
  import { errorReason } from '#lib/utils/errors.ts';
  import { downloadBlob } from '#lib/utils/download.ts';
  import { formatDate, dateStyle } from '#lib/utils/dateTime.ts';
  import { paginate, readPageSize } from '#lib/utils/pager.ts';
  import { eventWords, summaryLine, afterRemoval, placesOf, removedText, removedCsv, removedFileName, DAMAGED_LIST } from '#lib/pictures/removedPictures.ts';

  const LIST_KEY = 'settings-removed-pictures';

  let records = $state<RemovedRecord[] | null>(null);
  let fetchedAt = $state('');
  let loadError = $state('');
  let loading = $state(true);
  let deleting = $state<number | null>(null);
  /** Each list's page (1-based), by its id; one rows-per-page for all. */
  let pages = $state<Record<number, number>>({});
  let size = $state(readPageSize(LIST_KEY));

  async function load() {
    loadError = '';
    try {
      const r = await getRemovedPictures();
      records = r.records;
      fetchedAt = r.fetchedAt;
      for (const rec of r.records) if (!(rec.id in pages)) pages[rec.id] = 1;
    } catch (e) {
      loadError = errorReason(e);
    } finally {
      loading = false;
    }
  }
  onMount(() => void load());

  const when = (iso: string) => formatDate(iso, 'dateTime', $dateStyle);

  async function remove(rec: RemovedRecord) {
    const ok = await confirm({
      title: `Delete the list from ${when(rec.at)}?`,
      message: `${eventWords(rec)}, HOPS removed these pictures. Deleting the list doesn't bring them back or change anything else. This can't be undone.`,
      confirmText: 'Delete',
      confirmStyle: 'danger'
    });
    if (!ok) return;
    deleting = rec.id;
    try {
      await deleteRemovedPictures(rec.id);
      toast.success(`Deleted the list from ${when(rec.at)}`);
      void refreshServerNotices();
    } catch (e) {
      toast.error(`Couldn't delete the list: ${errorReason(e)}`);
    } finally {
      deleting = null;
    }
    await load();
  }

  function download(kind: 'txt' | 'csv') {
    if (!records) return;
    const body = kind === 'txt' ? removedText(records, fetchedAt) : removedCsv(records);
    downloadBlob(new Blob([body], { type: kind === 'txt' ? 'text/plain;charset=utf-8' : 'text/csv;charset=utf-8' }), removedFileName(kind));
  }
</script>

<header class="section-header">
  <h2 class="section-title">Removed pictures</h2>
  <div class="section-actions" role="group" aria-label="Removed pictures actions">
    <!-- Two clear buttons, one per format (the Logs page's pattern). -->
    <Button variant="secondary" icon="mdi:download" onclick={() => download('txt')} disabled={!records || records.length === 0}>Download text</Button>
    <Button variant="secondary" icon="mdi:download" onclick={() => download('csv')} disabled={!records || records.length === 0}>Download CSV</Button>
  </div>
</header>
<p class="lede">
  HOPS shows only its own copy of a picture. When older data arrives (the first start after an update or a restore, or an
  import), HOPS tries once to copy each icon or background at a web address on another site into HOPS. Only if an update
  didn't finish does it try once more, at the next start. After that it never tries again by itself. The ones it
  couldn't copy were removed, and so was any picture of yours whose file was missing or couldn't be used. All of them are
  listed here with why and where they were used, until you delete the list. Where an icon was removed, a tile shows HOPS's plain icon, and a folder, tab or category has no icon; where a
  background was removed, what's behind it shows. To use a picture again, upload it or copy it in with From address on <a href="/settings/icons">Settings › Icons</a> or <a href="/settings/backgrounds">Settings › Backgrounds</a>,
  then choose it.
</p>

{#if loading}
  <p class="muted">Loading…</p>
{:else if loadError}
  <LoadError what="the list of removed pictures" error={loadError} stale={!!records} onretry={load} />
{/if}

{#if records && !loading}
  <div class:stale-data={!!loadError} data-testid="removed-pictures">
    {#if records.length === 0}
      <EmptyState data-state="none">
        No removed pictures yet. A picture HOPS couldn't keep, when older data arrived, is listed here.
      </EmptyState>
    {/if}
    {#each records as rec (rec.id)}
      {@const shown = paginate(rec.rows, pages[rec.id], size)}
      <section class="block record" aria-labelledby={`removed-${rec.id}`} data-record={rec.id} data-event={rec.event}>
        <div class="record-head">
          <h3 id={`removed-${rec.id}`} class="sub-title">{eventWords(rec)}, {when(rec.at)}</h3>
          <ActionButton action="delete" small busy={deleting === rec.id} disabled={deleting !== null} ariaLabel={`Delete the list from ${when(rec.at)}`} onclick={() => void remove(rec)} />
        </div>
        {#if rec.damaged}
          <p class="alert-error" role="alert" data-damaged>{DAMAGED_LIST}</p>
        {:else}
          <p class="muted" data-summary>{summaryLine(rec)}</p>
        {/if}
        {#each rec.notes ?? [] as note, i (i)}
          <p class="status-banner boxed" role="alert" data-note>{note}</p>
        {/each}
        {#if rec.rows.length > 0}
          <ul class="removed-rows" aria-label={`Pictures removed ${when(rec.at)}`}>
            {#each shown.items as row, i (`${rec.id}:${shown.start + i}`)}
              <li data-removed-row data-reason={row.reason}>
                <span class="removed-url">{row.address}</span>
                <span class="muted small">{row.picture === 'background' ? 'Background' : 'Icon'} removed: {row.why}. {afterRemoval(row)}</span>
                {#if placesOf(row).length}
                  <span class="muted small">Where it was used:</span>
                  <UsagePlaces indent={false} places={placesOf(row)} placesLabel={`Where ${row.address} was used`} onplacechanged={load} />
                {:else}
                  <span class="muted small">Where it was used: nowhere any more.</span>
                {/if}
              </li>
            {/each}
          </ul>
          <Pager listKey={LIST_KEY} total={rec.rows.length} bind:page={pages[rec.id]} bind:size name="Removed pictures" />
        {/if}
      </section>
    {/each}
  </div>
{/if}

<style>
  .block {
    margin-bottom: 1.75rem;
  }
  .record-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.75rem;
  }
  .removed-rows {
    list-style: none;
    margin: 0.75rem 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }
  .removed-rows li {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .removed-url {
    overflow-wrap: anywhere;
  }
  .muted {
    color: var(--text-secondary);
  }
  .small {
    font-size: var(--font-small);
  }
</style>
