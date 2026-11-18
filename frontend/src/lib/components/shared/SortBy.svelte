<script lang="ts" generics="T extends string">
  /**
   * THE sort control for a list (Task 67, consistency audit 2 F1): a "Sort by" drop-down, used by
   * Settings › Icons, Settings › Backgrounds and Detectors. It works on narrow screens, where a
   * table's clickable headers would scroll out of reach, so no list sorts by its headers.
   */
  interface Props {
    value: T;
    options: readonly { value: T; label: string }[];
  }

  let { value = $bindable(), options }: Props = $props();
</script>

<label class="sort-by">
  <span>Sort by</span>
  <select bind:value>
    {#each options as o (o.value)}
      <option value={o.value}>{o.label}</option>
    {/each}
  </select>
</label>

<style>
  /* The look of the toolbar fields beside it (label above, the same height as a search box). */
  .sort-by {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    font-size: var(--font-small);
    color: var(--text-secondary);
  }

  select {
    min-width: 0;
    box-sizing: border-box;
    min-height: 2.4rem;
  }
</style>
