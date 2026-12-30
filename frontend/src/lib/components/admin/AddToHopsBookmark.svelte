<script lang="ts">
  // Settings › Dashboards › Add to HOPS bookmark: the "Add to HOPS" bookmark (bookmarklet). Dragged to the bookmarks bar,
  // clicking it on any tool's page opens HOPS's /add page with that page's address, name and icon
  // filled in. It lives here because it adds tiles to dashboards, next to the dashboard list.
  import CopyButton from '#lib/components/shared/CopyButton.svelte';
  import { onMount } from 'svelte';
  import { buildBookmarklet } from '#lib/utils/addToHops.ts';
  import { toast } from '#lib/stores/toast.ts';

  let href = $state('');
  onMount(() => (href = buildBookmarklet(window.location.origin)));

</script>

<section class="bookmark" aria-labelledby="add-to-hops-title">
  <h2 id="add-to-hops-title" class="section-title">Add to HOPS bookmark</h2>
  <p class="lede">
    Drag this to your bookmarks bar. On any tool's page, click it: HOPS opens with that page's address,
    name and icon filled in, ready to add as a tile. It's the quickest way to add things Discovery can't find.
  </p>
  {#if href}
    <!-- svelte-ignore a11y_no_static_element_interactions -->
    <a class="bookmarklet" {href} draggable="true" onclick={(e) => { e.preventDefault(); toast.info("Drag this button to your bookmarks bar, then click it there while on a tool's page."); }}>Add to HOPS</a>
  {/if}
  <p class="muted">
    For desktop browsers. If your browser won't let you drag it, make a new bookmark and paste this as its address:
  </p>
  <!-- Copy copies the whole code. The code itself (about 3,600 characters) is in a fold, closed at first, as
       Settings › HOPS helpers folds its options; open, it is shown in full, wrapped, as a helper command
       is (a click selects all of it). -->
  <CopyButton text={href} what="bookmark code" pronoun="the code under Show the code" size="medium" />
  <details class="more" data-bookmark-fold>
    <summary>Show the code</summary>
    <code class="line" data-bookmark-code>{href}</code>
  </details>
  <p class="muted">
    Some sites block bookmarks like this one (a strict security policy), and nothing happens when you click it. There, copy
    the page's address and use Add tile on your dashboard instead.
  </p>
</section>

<style>
  p {
    margin: 0.4rem 0;
    line-height: 1.45;
    overflow-wrap: anywhere;
  }
  .muted {
    color: var(--text-secondary);
    font-size: var(--font-small);
  }
  .bookmarklet {
    display: inline-block;
    margin: 0.5rem 0;
    padding: 0.45rem 0.9rem;
    border-radius: 999px;
    background: var(--accent-solid);
    color: var(--on-accent);
    font-weight: 600;
    text-decoration: none;
    cursor: grab;
  }
  /* As Settings › HOPS helpers' fold (details.more) and command lines (.line). */
  details.more {
    margin-top: 0.5rem;
  }
  details.more summary {
    cursor: pointer;
    color: var(--text-secondary);
    font-size: var(--font-small);
  }
  details.more[open] {
    display: grid;
    gap: 0.5rem;
  }
  .line {
    min-width: 0;
    display: block;
    padding: 0.4rem 0.6rem;
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    background: var(--bg-primary);
    font-size: var(--font-tiny);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    user-select: all;
  }
</style>
