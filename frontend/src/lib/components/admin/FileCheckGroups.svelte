<script lang="ts">
  import { LOGS_HAVE_REASON } from '$lib/utils/reportWhere';
  /**
   * Where every address of a file went (Task 142): the number found in the file, then each place an
   * address can be, with its count, adding up to it. The rows are the results list itself (those already
   * on your dashboards are in it, unticked: Task 146, said here but not a group of their own); every
   * other group is folded here (Diagnostics' Not
   * listed look: the heading and its count as the summary) and lists its addresses with why. Public
   * sites are listed by host name only. Nothing is only counted.
   */
  import Icon from '@iconify/svelte';
  import { formatCount } from '$lib/utils/formatCount';
  import type { FileCheckNotes } from '$lib/utils/api';
  import { fileAccounting, fileFoundText, groupListedText, nmapLines, pathsFoundText, FILE_GROUPS, ENTRIES_UNSAVED } from '$lib/settings/fileSites';
  import { alreadyCountText } from '$lib/settings/onDashboards';

  interface Props {
    notes: FileCheckNotes | null;
    /** The file's rows in the list, and how many of them are already on a dashboard. */
    rows: number;
    alreadyRows: number;
    /** The dashboards could be read (else HOPS can't say which rows are already tiles, and that is said on the page). */
    dashboardsKnown: boolean;
  }
  let { notes, rows, alreadyRows, dashboardsKnown }: Props = $props();

  const acc = $derived(fileAccounting(notes, rows));
  const extra = $derived([...nmapLines(notes), pathsFoundText(notes)].filter(Boolean));
  const whyOf = (id: string) => FILE_GROUPS.find((g) => g.id === id)?.why ?? 'Why';
</script>

{#if acc}
  <section class="file-groups status-banner boxed tone-info" data-testid="file-groups" aria-label="Where each address of your file went">
    <Icon icon="mdi:information-outline" width="20" />
    <div class="body">
      <p class="lead" data-testid="file-found">{fileFoundText(acc.found)}</p>
      <ul class="lines">
        {#each acc.lines as l (l.key)}
          {#if l.key === 'rows'}
            <li data-testid="file-line-rows">
              {formatCount(l.n)} {l.label}{#if dashboardsKnown && alreadyRows > 0}<span data-testid="file-already">. {alreadyCountText(alreadyRows)}</span>{/if}
            </li>
          {:else if l.n === 0}
            <!-- Only "Behind your proxy" is kept at 0 (a proxy's settings, Task 161): nothing to list. -->
            <li data-testid={`file-line-${l.key}`}>{l.label} <span class="heading-count">(0)</span></li>
          {:else}
            <li data-testid={`file-line-${l.key}`}>
              <details>
                <summary>{l.label} <span class="heading-count">({formatCount(l.n)})</span></summary>
                {#if !l.group}
                  <p class="muted">Reload the page to see them.</p>
                {:else if l.group.total === 0 && notes?.summary?.entriesUnsaved}
                  <!-- Task 161: the list couldn't be saved when the check ran (never said as a backup). -->
                  <p class="muted" data-testid="group-unsaved">{ENTRIES_UNSAVED}</p>
                {:else if l.group.total === 0}
                  <!-- A check restored from a backup: these names are never in a backup, so only the count is left. -->
                  <p class="muted" data-testid="group-not-in-backup">These addresses aren't kept in backups (some may be public sites), so this copy of the check can't list them.</p>
                {:else}
                  {#if groupListedText(l.n, l.group)}
                    <p class="muted" data-testid="group-listed">{groupListedText(l.n, l.group)}</p>
                  {/if}
                  {#if l.key === 'public'}
                    <p class="muted">Counted, not checked: they aren't on your home network. Listed by name only; HOPS doesn't keep their full links.</p>
                  {/if}
                  <div class="table-scroll"><table class="data-table" aria-label={l.label}>
                    <thead><tr><th>{l.key === 'public' ? 'Name' : 'Address'}</th>{#if l.key !== 'public'}<th>{whyOf(l.key)}</th>{/if}</tr></thead>
                    <tbody>
                      {#each l.group.items as e, i (i)}
                        <tr><td class="address">{e.address}</td>{#if l.key !== 'public'}<td>{e.reason ?? ''}</td>{/if}</tr>
                      {/each}
                    </tbody>
                  </table></div>
                {/if}
              </details>
            </li>
          {/if}
        {/each}
      </ul>
      {#if !acc.addsUp}
        <p class="warn" role="alert" data-testid="file-not-adding-up">These don't add up to the {formatCount(acc.found)} in your file: some rows may have been removed, or HOPS lost count. {LOGS_HAVE_REASON}.</p>
      {/if}
      {#each extra as line (line)}<p class="muted">{line}</p>{/each}
    </div>
  </section>
{/if}

<style>
  .file-groups { align-items: flex-start; margin-bottom: 1rem; }
  .body { flex: 1; min-width: 0; }
  .lead { margin: 0 0 0.4rem; }
  .lines { margin: 0 0 0.4rem; padding-left: 1.2rem; }
  .lines li { margin: 0.15rem 0; }
  summary { cursor: pointer; color: var(--accent-text); }
  .muted { color: var(--text-secondary); font-size: var(--font-small); margin: 0.3rem 0; }
  .warn { color: var(--color-error-text); margin: 0.3rem 0; }
  .address { overflow-wrap: anywhere; }
</style>
