<script lang="ts">
  import { iconSrc } from '$lib/utils/packagedIcon';
  import Icon from '@iconify/svelte';
  let { icon }: { icon: string } = $props();
  // A packaged slug has an image; an uploaded icon's id has none at that address, so it
  // falls back to a visible "custom icon" placeholder rather than a blank preview.
  let failed = $state(false);
  $effect(() => { icon; failed = false; });
</script>

{#if icon.includes(':')}
  <Icon {icon} width="22" />
{:else if icon && !failed}
  <img src={iconSrc(`/api/icons/dashboard/${icon}.svg`)} alt="" width="22" height="22" loading="lazy" onerror={() => (failed = true)} />
{:else}
  <span title="Custom icon" data-testid="custom-icon"><Icon icon="mdi:image-outline" width="22" /></span>
{/if}
