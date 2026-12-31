<script lang="ts">
  /**
   * THE icon shortcut: a button beside an icon summary that sets the icon in one click, without the icon editor
   * (No icon; in a Discovery result's Edit…, Use the page's own icon). One look for every such shortcut (tenet 12).
   */
  import Icon from '@iconify/svelte';
  import type { Snippet } from 'svelte';
  let { icon, onclick, disabled = false, children }: { icon: string; onclick: () => void; disabled?: boolean; children: Snippet } = $props();
</script>

<button type="button" class="icon-shortcut" {onclick} {disabled}>
  <Icon {icon} width="16" />
  {@render children()}
</button>

<style>
  .icon-shortcut {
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
  .icon-shortcut:hover:not(:disabled),
  .icon-shortcut:focus-visible {
    background: var(--bg-tertiary);
  }
  /* Off: as every off button beside it (app.css .btn-secondary): no fill, its edge kept, dimmed. */
  .icon-shortcut:disabled {
    background: transparent;
    cursor: not-allowed;
  }
</style>
