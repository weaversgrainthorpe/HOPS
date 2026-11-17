<script lang="ts">
  import BackupsPanel from '$lib/components/admin/BackupsPanel.svelte';

  // Settings → Backups: the backups themselves (list, create, restore, upload, clean-up), directly on the page.
</script>

<h2 class="section-title">Backups</h2>
<p class="lede">
  A backup is the whole of HOPS: dashboards, settings, icons and backgrounds. HOPS makes one when it starts and before every
  save. Restore one to go back to it, or download it to keep a copy somewhere else.
</p>
<BackupsPanel />
