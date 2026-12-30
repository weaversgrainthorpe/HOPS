<script lang="ts">
  import Icon from '@iconify/svelte';
  import { brandColourOn } from '#lib/utils/iconColors.ts';
  import { themeSurface } from '#lib/stores/themeBackdrop.ts';
  import { failedIcons } from '#lib/icons/hopsIcons.ts';
  import { iconSetIncluded } from '#lib/icons/iconSets.ts';

  interface Props {
    icon: string;
    width?: number | string;
    /** A colour chosen for it: always the one drawn. */
    color?: string;
    /** The colour behind it (iconVariant.colourBehind); null = the theme's surface. */
    behind?: string | null;
  }

  let { icon: wanted, width = 24, color, behind = null }: Props = $props();

  // A built-in icon HOPS couldn't send shows the plain icon, never a blank space; so does a name from
  // an icon set HOPS doesn't include (Task 166: never fetched; the icon dialog says why).
  const icon = $derived($failedIcons.has(wanted) || !iconSetIncluded(wanted) ? 'mdi:application' : wanted);

  // The chosen colour, else its brand's (shifted as far as it needs to stand out), else none: the text colour around it.
  const finalColor = $derived(color || brandColourOn(icon, behind ?? $themeSurface));
</script>

{#if finalColor}
  <Icon {icon} {width} height={width} style="color: {finalColor}" />
{:else}
  <Icon {icon} {width} height={width} />
{/if}
