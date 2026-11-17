<script lang="ts">
  import BackupsPanel from '$lib/components/admin/BackupsPanel.svelte';

  // Settings → Backups: the backups themselves (list, create, restore, upload, clean-up), directly on the page.
</script>

<h2 class="section-title">Backups</h2>
<!-- The page's one explanation: what a backup holds, when HOPS makes one, and what to do with one. -->
<p class="lede">
  A backup holds your dashboards, settings, a scrambled copy of the password, and Discovery scans and detectors. It never
  holds a sign-in. It isn't encrypted: keep a downloaded backup somewhere private.
  HOPS backs up automatically: when it starts, before every save, before a restore or a factory reset, and before an
  upgrade. You can also create one yourself. Restoring takes a safety backup first, then restarts HOPS to apply it.
  Download gives a file that also holds the icons and backgrounds the backup uses: keep it somewhere other than the
  HOPS computer.
</p><BackupsPanel />
