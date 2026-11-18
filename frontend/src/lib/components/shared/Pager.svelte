<script lang="ts">
  import { formatCount } from '$lib/utils/formatCount';
  /**
   * THE pager for a list (Settings › Icons, Icon fingerprints; Settings › Backgrounds next). It looks
   * and works like a folder's page navigator, « ‹ 1 2 3 … › » (it IS layout/PageNav.svelte, its page-bar
   * form: the current page bold and boxed with aria-current="page", the buttons "First page" to "Last
   * page"), with "Showing x–y of n" and "Rows per page [25 / 50 / 100 / 200]" beside it. 50 rows by
   * default; each list remembers its choice in this browser ($lib/utils/pager, storage in try/catch).
   * Changing the rows per page keeps the row that was first on screen in view.
   *
   * The caller owns `page` (1-based) and `size` (bind both) and slices its list with paginate().
   *
   * It is also the list's one count line (Task 67, audit 2 L2/L3). The caller always renders it:
   *  - longer than the smallest page size ($lib/utils/pager pagerShows): the pager, whose
   *    "Showing x–y of n" is the count;
   *  - shorter, with a filter on (`all`, the unfiltered total, is more than `total`): only
   *    "Showing n of m", in the pager's place and look;
   *  - shorter with no filter on, or empty: nothing (the heading's "(n)" is the count, and an empty
   *    or no-match list says so with shared/EmptyState).
   */
  import PageNav from '$lib/components/layout/PageNav.svelte';
  import { PAGE_BAR_NAV } from '$lib/layout/pageNav';
  import { PAGE_SIZES, pageKeepingFirstRow, pagerShows, writePageSize } from '$lib/utils/pager';

  interface Props {
    /** The list's key in this browser's storage, e.g. "settings-icons-packaged". */
    listKey: string;
    /** How many rows the list has (after its filters). */
    total: number;
    page: number;
    size: number;
    /** What is paged, plural: the navigation is "<name> pages" (e.g. "Built-in icons pages"). */
    name: string;
    /** How many rows the list has with no filter on; when more than `total`, a short list says "Showing n of m". */
    all?: number;
  }

  let { listKey, total, page = $bindable(), size = $bindable(), name, all }: Props = $props();

  let paged = $derived(pagerShows(total));
  let filteredCount = $derived(!paged && total > 0 && all !== undefined && total < all);

  let pages = $derived(Math.max(1, Math.ceil(total / Math.max(1, size))));
  let current = $derived(Math.min(Math.max(1, page), pages));
  let start = $derived(total === 0 ? 0 : (current - 1) * size + 1);
  let end = $derived(Math.min(total, current * size));
  const sizeId = $props.id();

  function setSize(e: Event) {
    const next = Number((e.currentTarget as HTMLSelectElement).value);
    if (!PAGE_SIZES.includes(next) || next === size) return;
    page = pageKeepingFirstRow(current, size, next, total);
    size = next;
    writePageSize(listKey, next);
  }
</script>

{#if paged}
  <div class="pager" data-pager={listKey}>
    <span class="showing" data-showing>Showing {formatCount(start)}–{formatCount(end)} of {formatCount(total)}</span>
    <PageNav page={current - 1} {pages} {name} go={(_e, to) => (page = to + 1)} metrics={PAGE_BAR_NAV} variant="bar" />
    <span class="size">
      <label for={sizeId}>Rows per page</label>
      <select id={sizeId} value={size} onchange={setSize}>
        {#each PAGE_SIZES as n (n)}
          <option value={n}>{n}</option>
        {/each}
      </select>
    </span>
  </div>
{:else if filteredCount}
  <div class="pager" data-pager={listKey} data-pager-count>
    <span class="showing" data-showing role="status">Showing {formatCount(total)} of {formatCount(all ?? total)}</span>
  </div>
{/if}

<style>
  .pager {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: center;
    gap: 0.5rem 1.25rem;
    margin-top: 0.75rem;
    color: var(--text-primary);
    font-size: var(--font-small);
  }

  .showing,
  .size {
    color: var(--text-secondary);
  }

  .size {
    display: inline-flex;
    align-items: center;
    gap: 0.5rem;
  }

</style>
