<script lang="ts">
  /**
   * THE category drop-down (Settings › Icons; Settings › Backgrounds next): Uploads, Discovered, a
   * faint separator, then every other category A–Z ignoring case ($lib/utils/categoryOrder). Each
   * option can show a count, "Media (14)". The separator is an <hr> inside the select (Chrome, Firefox
   * and Safari draw it as a line): it is not an option, has no text, can't be chosen, and is not in the
   * accessibility tree (checked with Playwright's ariaSnapshot in Chromium 148 and Firefox 150: the
   * combobox lists only the options).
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
  const fmt = (n: number) => n.toLocaleString('en-GB');
  const label = (c: { id: string; name: string }) => (counts ? `${c.name} (${fmt(counts.get(c.id) ?? 0)})` : c.name);
</script>

<select bind:value {...rest}>
  {#if allLabel !== undefined}
    <option value="">{allLabel}{allCount !== undefined ? ` (${fmt(allCount)})` : ''}</option>
  {/if}
  {#each ordered.head as c (c.id)}
    <option value={c.id}>{label(c)}</option>
  {/each}
  {#if ordered.head.length > 0 && ordered.rest.length > 0}
    <hr class="category-separator" data-separator />
  {/if}
  {#each ordered.rest as c (c.id)}
    <option value={c.id}>{label(c)}</option>
  {/each}
</select>

<style>
  .category-separator {
    border: 0;
    border-top: 1px solid var(--border);
    margin: 0.2em 0;
  }
</style>
