<script lang="ts">
  /**
   * THE close of an in-page panel that is not a dialog (Backups' previews, the helpers page's panels,
   * a list notice, the Add to HOPS result): the dialogs' × (CloseButton), at the panel's top right.
   * Put it first in the panel: it floats right, and the panel's text flows beside it. In a flex row
   * it goes last and keeps to the right. Its tip is just its name: Escape doesn't close a panel.
   */
  import CloseButton from './CloseButton.svelte';

  let { onclick, label = 'Close' }: { onclick: () => void; label?: string } = $props();
</script>

<span class="panel-close" data-panel-close><CloseButton {onclick} {label} esc={false} /></span>

<style>
  .panel-close {
    float: right;
    order: 99;
    align-self: flex-start;
    margin: -0.4rem -0.4rem 0.25rem 0.5rem;
  }
</style>
