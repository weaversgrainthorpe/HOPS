<script lang="ts">
  // Test-only: a list of `total` numbered rows paged by the shared Pager (Pager.test.ts).
  import Pager from './Pager.svelte';
  import { untrack } from 'svelte';
  import { paginate, readPageSize } from '#lib/utils/pager.ts';

  let { total, listKey = 'test-list' }: { total: number; listKey?: string } = $props();
  let page = $state(1);
  let size = $state(untrack(() => readPageSize(listKey)));
  let rows = $derived(Array.from({ length: total }, (_, i) => i + 1));
  let shown = $derived(paginate(rows, page, size));
</script>

<ul aria-label="Rows">
  {#each shown.items as r (r)}<li>Row {r}</li>{/each}
</ul>
<Pager {listKey} {total} bind:page bind:size name="Test" />
