<script lang="ts">
  // A detector's or Discovery category's ONE stored icon string, drawn small (a chip, a table cell): as
  // YourCategories draws it (splitOneIcon). A picture goes through iconSrc (a web address HOPS couldn't
  // copy is HOPS's generic icon, never loaded: Task 166), a name through drawnIconName (a set HOPS
  // doesn't include is the generic icon); no icon draws nothing.
  import Icon from '@iconify/svelte';
  import { splitOneIcon } from '$lib/icons/oneIcon';
  import { drawnIconName } from '$lib/icons/iconSets';
  import { iconSrc, chosenIconOnError } from '$lib/utils/packagedIcon';
  import { themeBackdrop } from '$lib/stores/themeBackdrop';

  let { icon, size }: { icon: string | null | undefined; size: number } = $props();
  const f = $derived(splitOneIcon(icon));
</script>

{#if f.iconUrl}<img use:chosenIconOnError={f.iconUrl} src={iconSrc(f.iconUrl, $themeBackdrop)} alt="" width={size} height={size} data-one-icon="picture" />{:else if f.icon}<span data-one-icon="name" data-drawn={drawnIconName(f.icon)}><Icon icon={drawnIconName(f.icon)} width={size} /></span>{/if}
