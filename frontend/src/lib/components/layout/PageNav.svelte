<script lang="ts">
  /**
   * A folder's page navigator, « ‹ … x y z … › » (layout/pageNav: which parts show, and which fit):
   * a folder on the tab and a phone's folder draw it as their page bar under their items (`bar`), a
   * folder open in place in its title bar (`inline`, its parts as tall as that bar, each a 24 px target).
   * The current page is bold and boxed (aria-current="page"); « ‹ › » are buttons named "First page" ..
   * "Last page"; a … is not interactive; the nav says "Page x of n". ‹ and › keep `data-page-bar`
   * ("prev" / "next"): a drag held over one turns the page (`holding` shows the hold).
   */
  import type { HTMLAttributes } from 'svelte/elements';
  import { PAGE_BAR_COMPACT, fitNav, navParts, navWidthPx, numberSlotPx, type NavMetrics } from '#lib/layout/pageNav.ts';

  interface Props extends HTMLAttributes<HTMLElement> {
    page: number;
    pages: number;
    /** The folder's name: the nav is "<name> pages". */
    name: string;
    go: (e: Event, page: number) => void;
    /** A drag holding over the arrow to `page` (shown). */
    holding?: (page: number) => boolean;
    /** The room it has (px): parts drop until it fits (null: all). */
    budgetPx?: number | null;
    /** The width it can really draw in (px; a tab folder's bar may use the box's side padding): below ‹ current ›, ‹ › alone. */
    roomPx?: number | null;
    metrics: NavMetrics;
    variant: 'bar' | 'inline';
    /** It lies straight on a picture: each part has the theme's panel behind it (Folder's on-picture). */
    panel?: boolean;
  }
  let { page, pages, name, go, holding = () => false, budgetPx = null, roomPx = null, metrics, variant, panel = false, ...rest }: Props = $props();

  /**
   * A page bar too narrow for even ‹ current › at its 28 px buttons draws 24 px ones, touching (PAGE_BAR_COMPACT:
   * still 24 px targets, never overlapping). Chosen from the folder's pages and room only, never its page, so
   * it is the same on every page.
   */
  const compact = $derived(
    variant === 'bar' && budgetPx !== null && navWidthPx(navParts(0, pages, 3), metrics, pages) > budgetPx + 0.5
  );
  const m = $derived(compact ? PAGE_BAR_COMPACT : metrics);
  const parts = $derived(fitNav(page, pages, budgetPx, m, roomPx));
  /** Every number's slot is as wide as the widest page number's (less the bar's 4 px spacing), so none moves. */
  const numMin = $derived(numberSlotPx(pages, m) - (variant === 'bar' && !compact ? 4 : 0));
  const descId = $props.id();
  const labels = { first: 'First page', prev: 'Previous page', next: 'Next page', last: 'Last page' } as const;
  const glyphs = { first: '«', prev: '‹', next: '›', last: '»' } as const;
</script>

<nav
  {...rest}
  class={variant === 'bar' ? 'page-nav page-bar' : 'page-nav inplace-pages'}
  class:compact
  class:on-picture={panel}
  aria-label="{name} pages"
  aria-describedby={descId}
  data-nav-parts={parts.length}
>
  <span id={descId} class="sr-only" aria-live="polite">Page {page + 1} of {pages}</span>
  {#each parts as p (p.kind === 'page' ? `p${p.to}` : p.kind === 'gap' ? `g${p.side}` : p.kind)}
    {#if p.hidden}
      <!-- Nothing that way on this page: its slot is kept, hidden (not shown, not focusable), so the other
           parts never move between pages (a drag held over › stays over it). -->
      <span class="nav-spacer" class:gap={p.kind === 'gap'} aria-hidden="true" data-nav-spacer={p.kind === 'gap' ? `gap-${p.side}` : p.kind}
        >{p.kind === 'gap' ? '…' : p.kind === 'page' ? '' : glyphs[p.kind]}</span
      >
    {:else if p.kind === 'gap'}
      <span class="nav-gap" aria-hidden="true" data-nav-gap={p.side}>…</span>
    {:else if p.kind === 'page'}
      <button
        type="button"
        style:min-width="{numMin}px"
        class="page-num"
        class:current={p.current}
        aria-label="Page {p.to + 1}"
        aria-current={p.current ? 'page' : undefined}
        onclick={(e) => go(e, p.to)}>{p.to + 1}</button
      >
    {:else}
      <button
        type="button"
        class="nav-arrow"
        aria-label={labels[p.kind]}
        data-page-bar={p.kind === 'prev' || p.kind === 'next' ? p.kind : undefined}
        data-nav={p.kind}
        class:holding={(p.kind === 'prev' || p.kind === 'next') && holding(p.to)}
        onclick={(e) => go(e, p.to)}>{glyphs[p.kind]}</button
      >
    {/if}
  {/each}
</nav>

<style>
  .page-nav {
    display: flex;
    align-items: center;
    white-space: nowrap;
  }
  .nav-spacer {
    visibility: hidden;
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    box-sizing: border-box;
    line-height: 1;
  }
  .page-nav button {
    background: none;
    border: 1px solid transparent;
    color: inherit;
    font: inherit;
    cursor: pointer;
    line-height: 1;
    box-sizing: border-box;
  }
  /* The current page: bold and boxed in the theme's accent, with the text colour on the accent round it: in an outlined
     (see-through) folder the dashboard's layer, dark in light themes too, is right behind it. */
  .page-nav button.current {
    font-weight: 700;
    border-color: var(--accent-solid);
    box-shadow: 0 0 0 1px var(--on-accent);
  }
  .nav-gap {
    text-align: center;
    flex: none;
  }

  /* All at full strength: a colour picked for white text has just 4.5 to 1 with it, so a fainter number has less. */
  /* A page bar under a folder's items: 28 px buttons, 4 px apart (PAGE_BAR_NAV). */
  .page-bar {
    margin-top: auto;
    height: 32px;
    box-sizing: border-box;
    flex: none;
    justify-content: center;
    gap: 0.25rem;
    font-size: 1rem;
  }
  .page-bar button,
  .page-bar .nav-spacer:not(.gap) {
    min-width: 1.75rem;
    height: 1.75rem;
    padding: 0 0.35rem;
    border-radius: 0.375rem;
  }
  .page-bar .nav-gap,
  .page-bar .nav-spacer.gap {
    width: 1rem;
  }
  .page-bar button:hover,
  .page-bar button:focus-visible {
    background: rgba(128, 128, 128, 0.25);
  }
  /* A drag holding here: it turns the page once the hold ripens (OPEN_DWELL_MS). */
  .page-bar button.holding {
    outline: 2px solid var(--accent-solid);
    outline-offset: 1px;
    box-shadow: 0 0 0 1px var(--on-accent);
  }

  /* In a folder open in place's title bar: each part is a 24 px wide box drawn no taller than the bar
     (--ctl, --bar: Folder.svelte's bar), its 24 x 24 target its
     ::before — from the folder's own top edge down, never over its parent's items above. Boxes touch,
     so targets never overlap. */
  .inplace-pages {
    flex: none;
    margin-left: auto;
    font-size: inherit;
    position: relative;
  }
  .inplace-pages .nav-spacer:not(.gap) {
    min-width: 24px;
    height: var(--ctl, 1.25rem);
    padding: 0 2px;
  }
  .inplace-pages button {
    position: relative;
    min-width: 24px;
    height: var(--ctl, 1.25rem);
    padding: 0 2px;
    border: none;
    border-radius: 0.25rem;
  }
  .inplace-pages .nav-gap,
  .inplace-pages .nav-spacer.gap {
    width: 1em;
  }
  .inplace-pages button::before {
    content: '';
    position: absolute;
    left: 0;
    right: 0;
    top: calc((var(--ctl, 1.25rem) - var(--bar, 28px)) / 2 - 1px);
    height: 24px;
  }
  /* Drawn edges are inset shadows (no border), so a box is exactly its 24 px. */
  .inplace-pages button:hover,
  .inplace-pages button:focus-visible,
  .inplace-pages button.holding {
    box-shadow: inset 0 0 0 1px var(--accent-solid), 0 0 0 1px var(--on-accent);
  }
  .inplace-pages button.current {
    box-shadow: inset 0 0 0 2px var(--accent-solid), 0 0 0 1px var(--on-accent);
  }
  .page-nav button:focus-visible {
    outline: 2px solid var(--ring-over);
    box-shadow: 0 0 0 5px var(--ring-under);
  }
  /* On a picture: the theme's panel behind each part. Colours only, so nothing moves. */
  .page-nav.on-picture button,
  .page-nav.on-picture .nav-gap {
    background: var(--bg-secondary);
    color: var(--text-primary);
  }
  .page-nav.on-picture button:hover,
  .page-nav.on-picture button:focus-visible {
    background: var(--bg-tertiary);
  }
  /* A page bar too narrow for its 28 px buttons (PAGE_BAR_COMPACT): 24 px buttons, touching (each its own
     24 x 24 target), the … one 12 px slot. */
  .page-bar.compact {
    gap: 0;
    font-size: var(--font-small);
  }
  .page-bar.compact button,
  .page-bar.compact .nav-spacer:not(.gap) {
    min-width: 24px;
    height: 24px;
    padding: 0 2px;
  }
  .page-bar.compact .nav-gap,
  .page-bar.compact .nav-spacer.gap {
    width: 12px;
  }
</style>
