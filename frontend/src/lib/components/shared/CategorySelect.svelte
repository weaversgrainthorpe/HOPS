<script lang="ts">
  import { formatCount } from '$lib/utils/formatCount';
  /**
   * THE category drop-down (Settings › Icons and Settings › Backgrounds, the Edit… dialogs, Delete
   * category, Discovery): the first group (Uploads, Discovered), then every other category A–Z ignoring
   * case ($lib/utils/categoryOrder), then, where the list filters icons, "No category". Each option can
   * show a count, "Media (14)".
   *
   * The groups are named like the page's sections (Task 148): the first is <optgroup label={headLabel}>
   * ("Your icons", "Your backgrounds"), the rest <optgroup label={restLabel}> ("Categories"). A list
   * whose first entries aren't "yours" (Discovery's Other) gives no headLabel: they stay plain options
   * above the "Categories" group. "No category" is the last option of the "Categories" group.
   *
   * Why optgroups and not an <hr> (Task 58):
   * - An <hr> was the divider. A native list ignores every style on an <hr>: Chromium 148 always draws it
   *   as a thin black line (invisible on a dark list) and Firefox 150 as its own faint grey one
   *   (checked by screenshots of the open list on dark and light themes). Chromium's real
   *   accessibility tree also lists the <hr> as a "separator" (Playwright's ariaSnapshot leaves it
   *   out, which is why that looked fine before).
   * - A group's bold heading is drawn by both browsers on dark and light lists. It can't be chosen
   *   and is not an option (the options count only real categories); a screen reader gives it as the
   *   group's name, not as one of the list's options.
   * - A browser that ignored <optgroup> would still list every option, in the same order.
   */
  import type { HTMLSelectAttributes } from 'svelte/elements';
  import { orderCategories, FIRST_CATEGORY_IDS, NO_CATEGORY } from '$lib/utils/categoryOrder';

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
    /** Listed after the rest A–Z (a set's "Other": R3.4 fifth-builder ruling b). */
    lastIds?: readonly string[];
    /** The heading of the first group (Uploads, Discovered): "Your icons", "Your backgrounds". None = those stay plain options. */
    headLabel?: string;
    /** The heading of the group after it. */
    restLabel?: string;
    /** Adds a last option "No category" (value NO_CATEGORY), shown with this name. */
    noCategoryLabel?: string;
    /** Its count, shown as "(n)" when given. */
    noCategoryCount?: number;
  }

  let {
    categories, value = $bindable(), counts = null, allLabel, allCount, firstIds = FIRST_CATEGORY_IDS, lastIds = [],
    headLabel, restLabel = 'Categories', noCategoryLabel, noCategoryCount, ...rest
  }: Props = $props();

  let ordered = $derived(orderCategories(categories, firstIds, lastIds));
  const label = (c: { id: string; name: string }) => (counts ? `${c.name} (${formatCount(counts.get(c.id) ?? 0)})` : c.name);
</script>

<select bind:value {...rest}>
  {#if allLabel !== undefined}
    <option value="">{allLabel}{allCount !== undefined ? ` (${formatCount(allCount)})` : ''}</option>
  {/if}
  {#if headLabel && ordered.head.length > 0}
    <optgroup label={headLabel} data-head>
      {#each ordered.head as c (c.id)}
        <option value={c.id}>{label(c)}</option>
      {/each}
    </optgroup>
  {:else}
    {#each ordered.head as c (c.id)}
      <option value={c.id}>{label(c)}</option>
    {/each}
  {/if}
  {#snippet restOptions()}
    {#each ordered.rest as c (c.id)}
      <option value={c.id}>{label(c)}</option>
    {/each}
    {#if noCategoryLabel}
      <option value={NO_CATEGORY}>{noCategoryLabel}{noCategoryCount !== undefined ? ` (${formatCount(noCategoryCount)})` : ''}</option>
    {/if}
  {/snippet}
  {#if ordered.head.length > 0 && (ordered.rest.length > 0 || noCategoryLabel)}
    <optgroup label={restLabel} data-separator>
      {@render restOptions()}
    </optgroup>
  {:else}
    {@render restOptions()}
  {/if}
</select>
