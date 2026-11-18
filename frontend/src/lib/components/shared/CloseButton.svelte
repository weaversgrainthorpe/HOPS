<script lang="ts">
  import Icon from '@iconify/svelte';

  /**
   * THE dialog close button (×): the same icon, size, place (the header's right end) and focus ring in
   * every dialog — the shared Modal and the search pop-up. Escape closes the dialog too, so the tip says so.
   */
  interface Props {
    onclick: () => void;
    /** Its accessible name: "Close", or what it closes ("Close search"). */
    label?: string;
    /** Escape closes it too (a dialog), so the tip says "(Esc)". An in-page panel (PanelClose): false. */
    esc?: boolean;
  }
  let { onclick, label = 'Close', esc = true }: Props = $props();
</script>

<button type="button" class="close-btn" {onclick} aria-label={label} title={esc ? `${label} (Esc)` : label}>
  <Icon icon="mdi:close" width="24" />
</button>

<style>
  .close-btn {
    flex: none;
    background: none;
    border: none;
    color: var(--text-secondary);
    cursor: pointer;
    padding: 0.5rem;
    border-radius: 0.375rem;
    transition: all 0.2s;
    display: flex;
    align-items: center;
    justify-content: center;
  }

  .close-btn:hover {
    background: var(--bg-tertiary);
    color: var(--text-primary);
  }
</style>
