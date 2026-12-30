<script lang="ts">
  import Icon from '@iconify/svelte';
  import { brandColourOn } from '#lib/utils/iconColors.ts';
  import { parseHex } from '#lib/utils/colorContrast.ts';
  import { themeIconColours } from '#lib/stores/themeBackdrop.ts';
  import { failedIcons } from '#lib/icons/hopsIcons.ts';
  import { iconSetIncluded } from '#lib/icons/iconSets.ts';

  interface Props {
    icon: string;
    width?: number | string;
    /** A colour chosen for it: always the one drawn. */
    color?: string;
    /** The colour behind it (iconVariant.colourBehind); null = the theme's surface. */
    behind?: string | null;
    /** The colour an ordinary icon has there, on a coloured tile or folder: its text's. Not a #rrggbb = the theme's. */
    ordinary?: string | null;
  }

  let { icon: wanted, width = 24, color, behind = null, ordinary = null }: Props = $props();

  // A built-in icon HOPS couldn't send shows the plain icon, never a blank space; so does a name from
  // an icon set HOPS doesn't include (Task 166: never fetched; the icon dialog says why).
  const icon = $derived($failedIcons.has(wanted) || !iconSetIncluded(wanted) ? 'mdi:application' : wanted);

  // The chosen colour, else its brand's where that stands out, else none: the text colour around it.
  const finalColor = $derived(color || brandColourOn(icon, behind ?? $themeIconColours.surface, ordinary && parseHex(ordinary) ? ordinary : $themeIconColours.ordinary));
</script>

{#if finalColor}
  <Icon {icon} {width} height={width} style="color: {finalColor}" />
{:else}
  <Icon {icon} {width} height={width} />
{/if}
