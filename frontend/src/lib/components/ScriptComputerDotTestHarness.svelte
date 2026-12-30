<script lang="ts">
  // Test-only (Entry.sshscript.test.ts): draws the dot from a tile store, so a test can give it a new
  // tile object (as an edit does) without the test library re-setting every prop. Imported by no page.
  import type { Readable } from 'svelte/store';
  import ScriptComputerDot from './ScriptComputerDot.svelte';
  interface Props {
    tile: Readable<{ id: string; script?: { signedInOnly?: boolean; computer?: string } }>;
  }
  let { tile }: Props = $props();
  // svelte-ignore state_referenced_locally
  const t = tile; // the store itself never changes: only its tile does
</script>

<ScriptComputerDot tile={$t} dashboardId="d1" />
