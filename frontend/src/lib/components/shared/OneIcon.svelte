<script lang="ts">
  // A Discovery category's icon, drawn small (a chip, a table cell): its pointer with its entry, as the server sends
  // it (the Discovery categories are on the tables since phase 3.7b b13), drawn as every pointer is (drawnIcon). A
  // picture goes through iconSrc, a name through drawnIconName (a set HOPS doesn't include is the plain icon); a
  // picture this HOPS can't draw is HOPS's plain icon; none draws nothing.
  import Icon from '@iconify/svelte';
  import type { PictureEntry } from '#lib/generated/wire.ts';
  import { drawnIcon } from '#lib/icons/iconPointer.ts';
  import { drawnIconName } from '#lib/icons/iconSets.ts';
  import { iconSrc, chosenIconOnError } from '#lib/utils/packagedIcon.ts';
  import { themeBackdrop } from '#lib/stores/themeBackdrop.ts';

  let { icon, size }: { icon: PictureEntry | null | undefined; size: number } = $props();
  // An entry with no picture's address is no help (a built-in app icon is then drawn by its key; one of yours is missing).
  const d = $derived(icon?.ref ? drawnIcon(icon.ref, icon.address ? [[icon]] : []) : {});
</script>

{#if d.address}<img use:chosenIconOnError={d.address} src={iconSrc(d.address, $themeBackdrop)} alt="" width={size} height={size} data-one-icon="picture" />{:else if d.name}<span data-one-icon="name" data-drawn={drawnIconName(d.name)}><Icon icon={drawnIconName(d.name)} width={size} /></span>{/if}
