<script lang="ts">
  import BackupsPanel from '#lib/components/admin/BackupsPanel.svelte';

  // Settings → Backups: the backups themselves (list, create, restore, upload, clean-up), directly on the page.
  // Its title row (with the page's actions) and lede are BackupsPanel's, which owns those actions.
</script>

<BackupsPanel />
