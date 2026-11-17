<script lang="ts">
  /**
   * "Manage categories in Settings › Discovery › Detectors": the link near a discovery Category
   * drop-down (icon fingerprints, scan results), in the style of the background picker's manage link
   * (BackgroundSection .manage-link). From a dialog it opens in a new browser tab, so the dialog and
   * its unsaved changes stay as they are.
   */
  interface Props {
    newTab?: boolean;
  }

  let { newTab = false }: Props = $props();
</script>

<p class="manage-link">
  {#if newTab}
    <a href="/settings/discovery/detectors#your-categories" target="_blank" rel="noopener">Manage categories in Settings › Discovery › Detectors</a>
  {:else}
    <a href="/settings/discovery/detectors#your-categories">Manage categories in Settings › Discovery › Detectors</a>
  {/if}
  (add, rename, change icon, delete)
</p>

<style>
  .manage-link {
    margin: 0.25rem 0 0.75rem;
    font-size: 0.85rem;
    color: var(--text-secondary);
  }

  .manage-link a {
    color: var(--text-primary);
    text-decoration: underline;
  }
</style>
