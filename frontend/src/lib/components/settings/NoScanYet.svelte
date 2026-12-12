<script lang="ts">
  /**
   * Discovery's "no scan" state (held decision 2 "a", 3.7c c7): HOPS keeps no scan, because none was ever run or the
   * last one was cleared. One wording, said by Settings › Discovery and by Diagnostics. Shown only when a read worked
   * and found no scan, never for a read that failed. The buttons it names are in Settings › Discovery's header; on any
   * other page (`elsewhere`) it says where they are, with a link there.
   */
  import EmptyState from '$lib/components/shared/EmptyState.svelte';

  let { elsewhere = false }: { elsewhere?: boolean } = $props();
</script>

<EmptyState icon="mdi:radar" data-testid="no-scan">
  No scan yet, or you cleared the last one.
  {#if elsewhere}On <a href="/settings/discovery">Settings › Discovery</a>, click{:else}Click{/if}
  <b>New scan</b> to find what's running on your home network, or <b>Sites from a file</b> to check a list you
  already have.
</EmptyState>
