<script lang="ts">
  import DatabaseCheck from '$lib/components/admin/DatabaseCheck.svelte';
  import { refreshServerNotices } from '$lib/stores/config';

  // Settings → Database (Task 172, owner NF7: "its own setting page rather than backup"): Check database,
  // the last checks and the problem list, the same component it was on Settings › Backups. The layout is
  // Settings › Password's: the title, the lede, then the one component. A finished check reads the notices
  // again, so the banner follows it.
</script>

<h2 class="section-title">Database</h2>
<p class="lede">
  See whether HOPS's database is sound, and any problems in your saved data, with where each one is. Checking never
  changes anything. Only Remove them, under Outside pictures, changes something.
</p>
<DatabaseCheck onfinished={() => void refreshServerNotices()} />
