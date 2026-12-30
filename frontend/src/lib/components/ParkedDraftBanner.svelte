<script lang="ts">
  import ActionButton from '#lib/components/shared/ActionButton.svelte';
  import { parkedDraft, discardParked } from '#lib/stores/editSession.ts';
  import { isAuthenticated } from '#lib/stores/auth.ts';
  import { layoutDoc, findLayoutDashboard } from '#lib/stores/config.ts';
  import Icon from '@iconify/svelte';

  const name = $derived(
    $parkedDraft ? (findLayoutDashboard($parkedDraft.dashboardId, $layoutDoc)?.name ?? $parkedDraft.saved.name) : ''
  );
</script>

<!-- Unsaved edit-session changes kept after the user was signed out. Persistent
     until they are restored (Edit on that dashboard) or discarded on purpose. -->
{#if $parkedDraft}
  <div class="parked-banner status-banner" role="alert">
    <Icon icon="mdi:content-save-alert-outline" width="20" />
    <span class="text">
      {#if $isAuthenticated}
        Your unsaved changes to <strong>{name}</strong> were kept — open that dashboard and click the pencil in the top bar to save them.
      {:else}
        You were signed out — sign in to save your changes to <strong>{name}</strong>.
      {/if}
    </span>
    <ActionButton action="discard" small onclick={() => void discardParked()} />
  </div>
{/if}

<style>
  /* The look is app.css .status-banner (warning tone): the theme's colours, never fixed ones. */
  .text {
    line-height: 1.4;
    flex: 1;
  }
</style>
