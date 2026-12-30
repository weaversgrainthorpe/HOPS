<script lang="ts">
  import DatabaseCheck from '#lib/components/admin/DatabaseCheck.svelte';
  import { refreshServerNotices } from '#lib/stores/config.ts';

  // Settings → Database (Task 172, owner NF7: "its own setting page rather than backup"): Check database,
  // the last checks and the problem list, the same component it was on Settings › Backups. The layout is
  // Settings › Password's: the title, the lede, then the one component. A finished check reads the notices
  // again, so the banner follows it.
</script>

<h2 class="section-title">Database</h2>
<p class="lede">
  Check database makes sure your saved dashboards aren't damaged. If something is wrong, it lists each problem and
  where to find it. Running the check doesn't change anything.
</p>
<DatabaseCheck onfinished={() => void refreshServerNotices()} />
