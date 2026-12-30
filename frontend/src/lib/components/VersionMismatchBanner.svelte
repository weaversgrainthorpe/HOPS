<script lang="ts">
  import { uiVersionMismatch } from '#lib/stores/network.ts';
  import Icon from '@iconify/svelte';

  const uiVersion = __APP_VERSION__;
</script>

<!-- The UI bundle and the server disagree on version: the page is an old
     copy (a reload or a cleared cache fixes it). In a dev build it can also be
     a stale on-disk UI. Never let that pass silently. -->
{#if $uiVersionMismatch}
  <div class="version-banner status-banner tone-error" role="alert">
    <Icon icon="mdi:alert-outline" width="20" />
    <span class="text">
      This page is from HOPS <strong>v{uiVersion}</strong> but HOPS is now
      <strong>v{$uiVersionMismatch}</strong>. Reload the page. If this message stays,
      reload without the saved copy: Ctrl+Shift+R (Cmd+Shift+R on a Mac). If it still
      stays, something in front of HOPS (such as a reverse proxy) is keeping an old
      copy: clear its cache.
    </span>
  </div>
{/if}

<style>
  /* The look is app.css .status-banner (error tone): the theme's colours, never fixed ones. */
  .text {
    line-height: 1.4;
  }

</style>
