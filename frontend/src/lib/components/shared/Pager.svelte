<script lang="ts">
  /**
   * THE pager for a list (Settings › Icons, Icon fingerprints; Settings › Backgrounds next). It looks
   * and works like a folder's page navigator, « ‹ 1 2 3 … › » (it IS layout/PageNav.svelte, its page-bar
   * form: the current page bold and boxed with aria-current="page", the buttons "First page" to "Last
   * page"), with "Showing x–y of n" and "Rows per page [25 / 50 / 100 / 200]" beside it. 50 rows by
   * default; each list remembers its choice in this browser ($lib/utils/pager, storage in try/catch).
   * Changing the rows per page keeps the row that was first on screen in view.
   *
   * The caller owns `page` (1-based) and `size` (bind both) and slices its list with paginate().
   */
  import PageNav from '$lib/components/layout/PageNav.svelte';
  import { PAGE_BAR_NAV } from '$lib/layout/pageNav';
  import { PAGE_SIZES, pageKeepingFirstRow, writePageSize } from '$lib/utils/pager';

  interface Props {
    /** The list's key in this browser's storage, e.g. "settings-icons-packaged". */
    listKey: string;
    /** How many rows the list has (after its filters). */
    total: number;
    page: number;
    size: number;
    /** What is paged: the navigation is "<name> pages" (e.g. "Packaged icons pages"). */
    name: string;
  }

  let { listKey, total, page = $bindable(), size = $bindable(), name }: Props = $props();

  let pages = $derived(Math.max(1, Math.ceil(total / Math.max(1, size))));
  let current = $derived(Math.min(Math.max(1, page), pages));
  let start = $derived(total === 0 ? 0 : (current - 1) * size + 1);
  let end = $derived(Math.min(total, current * size));
  const fmt = (n: number) => n.toLocaleString('en-GB');
  const sizeId = $props.id();

  function setSize(e: Event) {
    const next = Number((e.currentTarget as HTMLSelectElement).value);
    if (!PAGE_SIZES.includes(next) || next === size) return;
    page = pageKeepingFirstRow(current, size, next, total);
    size = next;
    writePageSize(listKey, next);
  }
</script>

<div class="pager" data-pager={listKey}>
  <span class="showing" data-showing>Showing {fmt(start)}–{fmt(end)} of {fmt(total)}</span>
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

<style>
  .pager {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: center;
    gap: 0.5rem 1.25rem;
    margin-top: 0.75rem;
    color: var(--text-primary);
    font-size: 0.9rem;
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

  .size select {
    padding: 0.3rem 0.5rem;
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    background: var(--bg-secondary);
    color: var(--text-primary);
    font: inherit;
  }
</style>
