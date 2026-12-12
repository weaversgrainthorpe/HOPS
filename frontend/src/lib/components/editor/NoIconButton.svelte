<script lang="ts">
  /** THE "No icon" button beside an icon summary (tile, folder and tab dialogs): removes the icon. */
  import IconShortcutButton from './IconShortcutButton.svelte';
  let { onclick }: { onclick: () => void } = $props();
</script>

<IconShortcutButton icon="mdi:image-off-outline" {onclick}>No icon</IconShortcutButton>
