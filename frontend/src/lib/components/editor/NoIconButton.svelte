<script lang="ts">
  /** THE "No icon" button beside an icon summary (tile, folder and tab dialogs): removes the icon. */
  import Icon from '@iconify/svelte';
  let { onclick }: { onclick: () => void } = $props();
</script>

<button type="button" class="no-icon-btn" {onclick}>
  <Icon icon="mdi:image-off-outline" width="16" />
  No icon
</button>

<style>
  .no-icon-btn {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    flex: 0 0 auto;
    padding: 0 0.75rem;
    min-height: 44px;
    border: 1px solid var(--border);
    border-radius: 0.5rem;
    background: var(--bg-secondary);
    color: var(--text-primary);
    font: inherit;
    font-size: var(--font-small);
    cursor: pointer;
  }
  .no-icon-btn:hover,
  .no-icon-btn:focus-visible {
    background: var(--bg-tertiary);
  }
</style>
