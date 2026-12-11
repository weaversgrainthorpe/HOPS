<script lang="ts">
  /**
   * Where every address of a file went (Task 142): the server's counts line (how many the file had, and how many
   * went to each place; a count HOPS doesn't know is said as unknown, never 0), then each group folded here
   * (Diagnostics' Not listed look: the heading and its count as the summary), listing its addresses with why. The
   * rows are the results list itself (those already on your dashboards are in it, unticked: Task 146, said here).
   * Public sites are listed by host name only. Shown once the check has ended (the counts are final then).
   */
  import Icon from '@iconify/svelte';
  import { formatCount } from '$lib/utils/formatCount';
  import type { LatestScan } from '$lib/utils/api';
  import { fileGroupLines, groupListedText, nmapLines, pathsFoundText } from '$lib/settings/fileSites';
  import { alreadyCountText } from '$lib/settings/onDashboards';

  interface Props {
    scan: LatestScan;
    /** How many of the file's own rows (not the path-word finds) are already on a dashboard. */
    alreadyRows: number;
    /** The dashboards could be read (else HOPS can't say which rows are already tiles, and that is said on the page). */
    dashboardsKnown: boolean;
  }
  let { scan, alreadyRows, dashboardsKnown }: Props = $props();

  const counts = $derived(scan.file?.countsWords ?? '');
  const lines = $derived(fileGroupLines(scan));
  const extra = $derived([...nmapLines(scan.file), pathsFoundText(scan.results.filter((r) => r.pathWord).length)].filter(Boolean));
</script>

{#if counts}
  <section class="file-groups status-banner boxed tone-info" data-testid="file-groups" aria-label="Where each address of your file went">
    <Icon icon="mdi:information-outline" width="20" />
    <div class="body">
      <p class="lead" data-testid="file-found">{counts}{#if dashboardsKnown && alreadyRows > 0}{' '}<span data-testid="file-already">{alreadyCountText(alreadyRows)}.</span>{/if}</p>
      {#if scan.privateEntriesWords}
        <!-- A check restored from a backup: the groups that may name a public site aren't kept (Task 142). -->
        <p class="muted" data-testid="private-entries">{scan.privateEntriesWords}.</p>
      {/if}
      {#if lines.length > 0}
        <ul class="lines">
          {#each lines as l (l.id)}
            <li data-testid={`file-line-${l.id}`}>
              {#if l.entries.length === 0}
                <!-- Only "Behind your proxy" is kept at 0 (a proxy's settings, Task 161): nothing to list. -->
                {l.title} <span class="heading-count">({formatCount(l.n ?? 0)})</span>
              {:else}
                <details>
                  <summary>{l.title}{#if l.n !== undefined}{' '}<span class="heading-count">({formatCount(l.n)})</span>{/if}</summary>
                  {#if groupListedText(l.n, l.entries.length)}
                    <p class="muted" data-testid="group-listed">{groupListedText(l.n, l.entries.length)}</p>
                  {/if}
                  {#if l.id === 'public'}
                    <p class="muted">Counted, not checked: they aren't on your home network. Listed by name only; HOPS doesn't keep their full links.</p>
                  {/if}
                  <div class="table-scroll"><table class="data-table" aria-label={l.title}>
                    <thead><tr><th>{l.id === 'public' ? 'Name' : 'Address'}</th>{#if l.id !== 'public'}<th>{l.why}</th>{/if}</tr></thead>
                    <tbody>
                      {#each l.entries as e, i (i)}
                        <tr><td class="address">{e.address}</td>{#if l.id !== 'public'}<td>{e.words}</td>{/if}</tr>
                      {/each}
                    </tbody>
                  </table></div>
                </details>
              {/if}
            </li>
          {/each}
        </ul>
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
  .address { overflow-wrap: anywhere; }
</style>
