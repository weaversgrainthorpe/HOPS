<!-- Stands in for @iconify/svelte's Icon in tests that must see which icon was drawn (jsdom's Iconify
     draws nothing, so an empty icon and no icon look the same there). -->
<script lang="ts">
  let { icon }: { icon?: string; [k: string]: unknown } = $props();
</script>

<i data-icon-stub={icon ?? ''}></i>
