<script lang="ts">
  import { formatCount } from '$lib/utils/formatCount';
  /**
   * THE category drop-down (Settings › Icons and Settings › Backgrounds): Uploads, Discovered, a
   * divider, then every other category A–Z ignoring case ($lib/utils/categoryOrder). Each option can
   * show a count, "Media (14)".
   *
   * The divider is the heading of an <optgroup label="Other categories"> around the rest (Task 58).
   * - It used to be an <hr>. A native list ignores every style on an <hr>: Chromium 148 always draws it
   *   as a thin black line (invisible on a dark list) and Firefox 150 as its own faint grey one
   *   (checked by screenshots of the open list on dark and light themes). Chromium's real
   *   accessibility tree also lists the <hr> as a "separator" (Playwright's ariaSnapshot leaves it
   *   out, which is why that looked fine before).
   * - The group's bold heading is drawn by both browsers on dark and light lists. It can't be chosen
   *   and is not an option (the options count only real categories); a screen reader gives it as the
   *   group's name, not as one of the list's options.
   * - A browser that ignored <optgroup> would still list every option, in the same order.
   */
  import type { HTMLSelectAttributes } from 'svelte/elements';
  import { orderCategories, FIRST_CATEGORY_IDS } from '$lib/utils/categoryOrder';

  interface Props extends Omit<HTMLSelectAttributes, 'value'> {
    categories: readonly { id: string; name: string }[];
    value: string;
    /** Shown after each name as "(n)" when given; a category it doesn't list counts 0. */
    counts?: ReadonlyMap<string, number> | null;
    /** A first option with the value '' (e.g. "All categories"); none when not given. */
    allLabel?: string;
    /** The count shown on the '' option, when given. */
    allCount?: number;
    firstIds?: readonly string[];
  }

  let {
    categories, value = $bindable(), counts = null, allLabel, allCount, firstIds = FIRST_CATEGORY_IDS, ...rest
  }: Props = $props();

  let ordered = $derived(orderCategories(categories, firstIds));
  /** The heading of the group after Uploads and Discovered. */
  const OTHERS_LABEL = 'Other categories';
  const label = (c: { id: string; name: string }) => (counts ? `${c.name} (${formatCount(counts.get(c.id) ?? 0)})` : c.name);
</script>

<select bind:value {...rest}>
  {#if allLabel !== undefined}
    <option value="">{allLabel}{allCount !== undefined ? ` (${formatCount(allCount)})` : ''}</option>
  {/if}
  {#each ordered.head as c (c.id)}
    <option value={c.id}>{label(c)}</option>
  {/each}
  {#if ordered.head.length > 0 && ordered.rest.length > 0}
    <optgroup label={OTHERS_LABEL} data-separator>
      {#each ordered.rest as c (c.id)}
        <option value={c.id}>{label(c)}</option>
      {/each}
    </optgroup>
  {:else}
    {#each ordered.rest as c (c.id)}
      <option value={c.id}>{label(c)}</option>
    {/each}
  {/if}
</select>
