<script lang="ts">
  import Icon from '@iconify/svelte';
  import { getIconColor } from '#lib/utils/iconColors.ts';
  import { failedIcons } from '#lib/icons/hopsIcons.ts';
  import { iconSetIncluded } from '#lib/icons/iconSets.ts';

  interface Props {
    icon: string;
    width?: number | string;
    color?: string;
  }

  let { icon: wanted, width = 24, color }: Props = $props();

  // A built-in icon HOPS couldn't send shows the plain icon, never a blank space; so does a name from
  // an icon set HOPS doesn't include (Task 166: never fetched; the icon dialog says why).
  const icon = $derived($failedIcons.has(wanted) || !iconSetIncluded(wanted) ? 'mdi:application' : wanted);

  // Get brand color if available, otherwise use provided color
  const brandColor = $derived(getIconColor(icon));
  const finalColor = $derived(color || brandColor);
</script>

{#if finalColor}
  <Icon {icon} {width} height={width} style="color: {finalColor}" />
{:else}
  <Icon {icon} {width} height={width} />
{/if}
