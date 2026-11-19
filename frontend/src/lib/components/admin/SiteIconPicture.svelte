<script lang="ts">
  /**
   * A site icon's picture (Task 89). With no picture (a built-in or imported fingerprint, an older
   * row, a detector's site icon kept before pictures were) it shows `fallback` (the fingerprint's own
   * icon), else the ? icon: never blank, and never the icon's number.
   */
  import Icon from '@iconify/svelte';
  import FingerprintIcon from '$lib/components/FingerprintIcon.svelte';

  /** src: a picture just got (a data: address) or a stored one (its admin-only address, loaded lazily). */
  let { src = '', fallback = '', size = 22 }: { src?: string; fallback?: string; size?: number } = $props();
  let broken = $state(false);
  $effect(() => { src; broken = false; });
</script>

{#if src && !broken}
  <img class="site-icon-picture" {src} alt="Site icon" width={size} height={size} loading="lazy" onerror={() => (broken = true)} />
{:else if fallback}
  <span title="No picture of the site's icon: this is the fingerprint's icon" data-testid="site-icon-fallback"><FingerprintIcon icon={fallback} /></span>
{:else}
  <span title="No picture of the site's icon" data-testid="site-icon-none"><Icon icon="mdi:help-circle-outline" width={size} /></span>
{/if}

<style>
  .site-icon-picture { object-fit: contain; }
</style>
