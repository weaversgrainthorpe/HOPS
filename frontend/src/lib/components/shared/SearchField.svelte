<script lang="ts">
  /**
   * THE search box for a list (UI rulebook 28, same-job audit D8): a type="search" box labelled
   * "Search", whose placeholder lists what is searched and ends with "…". The list's no-match line
   * (EmptyState) has the Clear button and puts focus back here (`bind:input`).
   *
   * Beside it, the number found (owner ruling, rulebook 47): whenever the search, a category or a filter
   * chip narrows the list, "Found n of m", read out politely as it changes. Give `found` and `total`.
   */
  import { formatCount } from '$lib/utils/formatCount';

  interface Props {
    value?: string;
    /** What is searched, ending "…" ("Name, or where it is used…"). */
    placeholder: string;
    /** The <input>, for Clear to put focus back. */
    input?: HTMLInputElement;
    id?: string;
    /** The layout class the list's toolbar gives its fields (e.g. "field grow"). */
    class?: string;
    /** How many the search and filters leave, and how many there are with none on. */
    found?: number;
    total?: number;
    /** The list is narrowed although every row matches (a filter is on): still say so. */
    narrowed?: boolean;
    /**
     * What the counts are of, when one search narrows more than one list on the page (n and m are then
     * across all of them): said after the count, e.g. "in Your icons and Built-in icons".
     */
    across?: string;
    oninput?: (text: string) => void;
  }

  let {
    value = $bindable(''), placeholder, input = $bindable(), id, class: className = '', found, total, narrowed = false, across, oninput
  }: Props = $props();

  const ownId = $props.id();
  const inputId = $derived(id ?? `${ownId}-search`);
  const counting = $derived(found !== undefined && total !== undefined);
  const showFound = $derived(counting && (found! < total! || narrowed || value.trim() !== ''));
</script>

<!-- The number found sits outside the label, so the box's name stays "Search". -->
<div class="search-field {className}">
  <label for={inputId}>Search</label>
  <span class="search-row">
    <input
      bind:this={input}
      id={inputId}
      type="search"
      {placeholder}
      autocomplete="off"
      bind:value
      oninput={() => oninput?.(value)}
    />
    {#if counting}
      <span class="found" role="status" aria-live="polite" data-found>{showFound ? `Found ${formatCount(found!)} of ${formatCount(total!)}${across ? ` ${across}` : ''}` : ''}</span>
    {/if}
  </span>
</div>

<style>
  .search-field {
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
    min-width: 0;
    flex: 1 1 14rem;
  }
  .search-row {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.25rem 0.75rem;
    min-width: 0;
  }
  .search-row input {
    flex: 1 1 10rem;
    width: 100%;
    min-width: 0;
  }
  /* On its own line when the row is narrow; a long count ("… in Your icons and Built-in icons") wraps. */
  .found {
    flex: 0 1 auto;
    min-width: 0;
    font-size: var(--font-small);
    font-weight: 400;
    color: var(--text-secondary);
    overflow-wrap: anywhere;
  }
</style>
