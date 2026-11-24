<script lang="ts">
  /**
   * A text box with one small icon button inside its right end (an address with its Open or Copy icon).
   * Same look as the password box's eye (PasswordField): the button sits over the box's right end, and
   * the box is padded so what is typed never runs under it. Give the button as `children`: an <a> or a
   * <button> with the `field-icon` class, and its own aria-label and title.
   */
  import type { Snippet } from 'svelte';

  interface Props {
    value: string;
    ariaLabel: string;
    disabled?: boolean;
    /** Classes for the box itself ("inline-input mono"). */
    class?: string;
    onblur?: () => void;
    /** Enter pressed in the box (a typed value is committed, as on blur). */
    onenter?: () => void;
    children: Snippet;
  }

  let { value = $bindable(), ariaLabel, disabled = false, class: className = '', onblur, onenter, children }: Props = $props();
</script>

<div class="input-with-icon">
  <input class={className} type="text" aria-label={ariaLabel} bind:value {disabled} {onblur}
    onkeydown={onenter ? (e) => { if (e.key === 'Enter') onenter(); } : undefined} />
  <span class="field-end">{@render children()}</span>
</div>

<style>
  .input-with-icon {
    position: relative;
  }
  input {
    width: 100%;
    /* room for the icon: 1.75rem button plus a little air */
    padding-right: 2.25rem;
  }
  .field-end {
    position: absolute;
    top: 0;
    right: 0.25rem;
    bottom: 0;
    display: flex;
    align-items: center;
  }
  .field-end :global(.field-icon) {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 1.75rem;
    height: 1.75rem;
    min-width: 1.5rem;
    min-height: 1.5rem;
    padding: 0;
    background: none;
    border: none;
    border-radius: 4px;
    color: var(--text-secondary);
    cursor: pointer;
  }
  .field-end :global(.field-icon:hover:not(:disabled):not([aria-disabled='true'])) {
    background: none;
    color: var(--text-primary);
  }
  .field-end :global(.field-icon:disabled) {
    cursor: not-allowed;
    opacity: var(--disabled-opacity);
  }
</style>
