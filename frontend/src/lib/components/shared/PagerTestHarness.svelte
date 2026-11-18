<script lang="ts">
  // Test-only: a list of `total` numbered rows paged by the shared Pager (Pager.test.ts).
  import Pager from './Pager.svelte';
  import { untrack } from 'svelte';
  import { paginate, readPageSize } from '$lib/utils/pager';

  let { total, listKey = 'test-list', all }: { total: number; listKey?: string; all?: number } = $props();
  let page = $state(1);
  let size = $state(untrack(() => readPageSize(listKey)));
  let rows = $derived(Array.from({ length: total }, (_, i) => i + 1));
  let shown = $derived(paginate(rows, page, size));
</script>

<ul aria-label="Rows">
  {#each shown.items as r (r)}<li>Row {r}</li>{/each}
</ul>
<Pager {listKey} {total} {all} bind:page bind:size name="Test" />
