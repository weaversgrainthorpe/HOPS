<script lang="ts">
  import Icon from '@iconify/svelte';
  import { getIconColor } from '$lib/utils/iconColors';
  import { failedFontAwesome } from '$lib/icons/fontAwesome';
  import { iconSetIncluded } from '$lib/icons/iconSets';

  interface Props {
    icon: string;
    width?: number | string;
    height?: number | string;
    color?: string;
  }

  let { icon: wanted, width = 24, height = width, color }: Props = $props();

  // A built-in Font Awesome icon HOPS couldn't send shows the generic icon, never a blank space; so does
  // a name from an icon set HOPS doesn't include (Task 166: never fetched; the icon dialog says why).
  const icon = $derived($failedFontAwesome.has(wanted) || !iconSetIncluded(wanted) ? 'mdi:application' : wanted);

  // Get brand color if available, otherwise use provided color
  const brandColor = $derived(getIconColor(icon));
  const finalColor = $derived(color || brandColor);
</script>

{#if finalColor}
  <Icon {icon} {width} {height} style="color: {finalColor}" />
{:else}
  <Icon {icon} {width} {height} />
{/if}
