<script lang="ts">
  /** Nothing is at the address: no such dashboard, or no such page of HOPS (tenet 12). It is the page's main landmark. */
  import GoHomeLink from './shared/GoHomeLink.svelte';

  let { title, text }: { title: string; text: string } = $props();
</script>

<main class="not-found">
  <h1>{title}</h1>
  <p>{text}</p>
  <GoHomeLink />
</main>

<style>
  .not-found {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    min-height: 100vh;
    text-align: center;
    padding: 2rem;
  }

  .not-found > :global(a) {
    margin-top: 1rem;
  }
</style>
