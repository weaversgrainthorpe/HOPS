<script lang="ts">
  // "Other ways to restart HOPS": the one list, shared by Settings › Global settings › Restart HOPS and
  // the Settings › Backups banner for a restore that is still waiting. It names the server's real
  // service, never a guessed one (restartHops.ts, otherRestartWays).
  import { otherRestartWays, type RestartRuntime } from '#lib/settings/restartHops.ts';

  let { runtime = {} }: { runtime?: RestartRuntime } = $props();
  let ways = $derived(otherRestartWays(runtime));
</script>

<details class="other-ways" data-testid="other-restart-ways">
  <summary>Other ways to restart HOPS</summary>
  <ul>
    {#each ways as w (w.how)}
      <li>
        {w.how}: <code>{w.command}</code>
        {#if w.note}<span class="note">{w.note}</span>{/if}
      </li>
    {/each}
  </ul>
</details>

<style>
  .other-ways summary {
    cursor: pointer;
    color: var(--accent-text);
  }
  .other-ways ul {
    margin: 0.4rem 0 0;
    padding-left: 1.1rem;
  }
  .other-ways li {
    margin: 0.2rem 0;
    overflow-wrap: anywhere;
  }
  .other-ways .note {
    display: block;
    color: var(--text-secondary);
  }
  .other-ways code {
    background: var(--bg-tertiary);
    padding: 0 0.3em;
    border-radius: 3px;
  }
</style>
