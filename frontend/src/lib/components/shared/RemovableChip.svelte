<script lang="ts">
  /**
   * A chosen thing with a × to take it out again: the file chosen in Import and in Sites from a file, and New scan's
   * addresses. The × is a target of at least 24 px (R10).
   */
  import type { Snippet } from 'svelte';
  import Icon from '@iconify/svelte';

  interface Props {
    /** The ×'s accessible name ("Remove sites.txt"). */
    removeLabel: string;
    onremove: () => void;
    disabled?: boolean;
    title?: string;
    /** Something left out ("NOT 192.168.1.1"): the chip takes the error tone. */
    exclude?: boolean;
    testid?: string;
    children: Snippet;
  }
  let { removeLabel, onremove, disabled = false, title, exclude = false, testid, children }: Props = $props();
</script>

<span class="chip" class:chip-exclude={exclude} {title} data-testid={testid}>
  {@render children()}
  <button type="button" class="chip-remove" onclick={onremove} {disabled} title="Remove" aria-label={removeLabel}>
    <Icon icon="mdi:close" width="14" />
  </button>
</span>

<style>
  .chip {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    background: var(--bg-tertiary);
    border: 1px solid var(--border);
    border-radius: 999px;
    padding: 0.05rem 0.2rem 0.05rem 0.7rem;
    font-size: var(--font-small);
    overflow-wrap: anywhere;
  }
  .chip-exclude {
    background: color-mix(in srgb, var(--color-error) 12%, transparent);
    border-color: color-mix(in srgb, var(--color-error) 35%, transparent);
  }
  .chip :global(code) {
    background: transparent;
    font-family: var(--font-mono);
    font-size: var(--font-small);
    padding: 0;
  }
  .chip :global(.chip-size) {
    color: var(--text-secondary);
  }
  .chip-remove {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 24px;
    height: 24px;
    padding: 0;
    background: transparent;
    border: none;
    border-radius: 50%;
    color: var(--text-secondary);
    cursor: pointer;
  }
  .chip-remove:hover {
    background: color-mix(in srgb, var(--color-error) 15%, transparent);
    color: var(--color-error);
  }
</style>
