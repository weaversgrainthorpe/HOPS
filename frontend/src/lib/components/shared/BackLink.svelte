<script lang="ts">
  // The way back from a settings page that isn't in the sidebar (a scan's results, New discovery
  // scan, Tab order), above its title: "‹ <the page it belongs to>". Pages that ARE in the sidebar
  // (or its sub-list) have none: the sidebar is the way there. Styled by .back-link (settings layout).
  let { href, label }: { href: string; label: string } = $props();
</script>

<a class="back-link" {href}><span class="chevron" aria-hidden="true">‹</span> {label}</a>
