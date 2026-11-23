<script lang="ts">
  /**
   * THE bigger picture for a thumbnail (Settings › Icons; Settings › Backgrounds next, with a
   * picture): the thumbnail is a button; hovering or focusing it shows a larger preview, about
   * 160 px, with the name and the source, in a popover beside it. A tap or Enter toggles it and
   * Escape closes it. The popover is an overlay (position: fixed, placed inside the window), so it
   * never moves the layout and stays on screen on a 375 px phone.
   *
   * `picture(size)` draws the picture at `size` px: once small in the button, once large in the
   * popover. It is placed and drawn as the tiles' hover card is (`placeCard`: below the thumbnail, else
   * above; the same corner radius, text sizes, fade and hover delay), and a scroll hides it, as the
   * hover card's does. `shape` 'picture' makes the large one wider, as a background is: `largeSize` wide (Settings ›
   * Backgrounds: 320), at the picture's own proportions (`aspect`, width ÷ height; 16:9 until known),
   * never wider than the window allows.
   * Its hover name is the popover (its name is the popover's first line), never a `title` too (rulebook
   * 33: no native title where a HOPS pop-up shows the same words): data-hover-popup marks it, as the
   * hover card's action marks a tile (utils/hoverCard.ts HOVER_POPUP_ATTR).
   */
  import type { Snippet } from 'svelte';
  import { onDestroy, untrack } from 'svelte';
  import { FOCUS_SCROLL_MS, HOVER_DELAY_MS, placeCard } from '$lib/utils/hoverCard';

  interface Props {
    /** What the picture is: the button's name ("Preview Plex") and the popover's first line. */
    name: string;
    /** Where it comes from, the popover's second line ("Dashboard Icons", "Uploaded"). */
    source?: string;
    picture: Snippet<[number]>;
    /** The thumbnail's size in px. */
    size?: number;
    /** The large preview's size in px (its width for a picture). */
    largeSize?: number;
    shape?: 'icon' | 'picture';
    /** A picture's width ÷ height, so the large one keeps its proportions. */
    aspect?: number | null;
    /** Called each time the preview opens (e.g. to look up a file size). */
    onopen?: () => void;
  }

  let { name, source = '', picture, size = 32, largeSize = 160, shape = 'icon', aspect = null, onopen }: Props = $props();

  const popId = $props.id();
  let btn = $state<HTMLButtonElement | null>(null);
  let pop = $state<HTMLElement | null>(null);
  let hovered = $state(false);
  let focused = $state(false);
  // A tap or Enter: shown (true) or hidden (false) whatever hover and focus say, until they change.
  let toggled = $state<boolean | null>(null);
  let open = $derived(toggled ?? (hovered || focused));
  let pos = $state<{ left: number; top: number } | null>(null);
  // When hover or focus last opened it: the click of the same tap must not close it again.
  let shownAt = 0;

  let hoverTimer: ReturnType<typeof setTimeout> | undefined;
  const stopTimer = () => {
    if (hoverTimer !== undefined) clearTimeout(hoverTimer);
    hoverTimer = undefined;
  };

  function show(kind: 'hover' | 'focus') {
    // A new hover or focus shows it again, even after Escape or a tap closed it.
    if (kind === 'hover' ? !hovered : !focused) toggled = null;
    if (!open) shownAt = Date.now();
    if (kind === 'hover') hovered = true;
    else focused = true;
  }

  /** Pointing shows it after the hover card's delay (a pointer passing over shows nothing). */
  function pointIn() {
    stopTimer();
    hoverTimer = setTimeout(() => {
      hoverTimer = undefined;
      show('hover');
    }, HOVER_DELAY_MS);
  }

  function hide(kind: 'hover' | 'focus') {
    if (kind === 'hover') {
      stopTimer();
      hovered = false;
    } else focused = false;
    if (!hovered && !focused) toggled = null;
  }

  function onclick(e: MouseEvent) {
    stopTimer();
    // A pointer tap that has just opened it by hover or focus (a touch screen sends both) keeps it open.
    if (e.detail > 0 && open && Date.now() - shownAt < 500) {
      toggled = true;
      return;
    }
    toggled = !open;
    if (toggled) shownAt = Date.now();
  }

  function onkeydown(e: KeyboardEvent) {
    if (e.key === 'Escape' && open) {
      e.preventDefault();
      e.stopPropagation();
      toggled = false;
    }
  }

  // Placed as the hover card is (placeCard): below the thumbnail, else above, inside the window.
  function place() {
    if (!btn || !pop) return;
    const p = placeCard(
      btn.getBoundingClientRect(),
      { width: pop.offsetWidth, height: pop.offsetHeight },
      { width: document.documentElement.clientWidth || window.innerWidth, height: window.innerHeight }
    );
    pos = { left: p.left, top: p.top };
  }

  /** A scroll or resize moves the thumbnail: the preview goes rather than float loose (as the hover card). */
  function dismiss() {
    stopTimer();
    hovered = false;
    focused = false;
    toggled = null;
  }

  $effect(() => {
    if (!open) {
      pos = null;
      return;
    }
    untrack(() => onopen?.());
    place();
    // Escape closes it wherever focus is: a preview opened by pointing has no focus of its own
    // (WCAG 1.4.13, content on hover is dismissible).
    const escape = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && hovered && document.activeElement !== btn) toggled = false;
    };
    // The scroll that opening causes (a focus or tap scrolling the thumbnail into view) places it
    // again, as the hover card keeps a keyboard focus's popup; any later scroll hides it.
    const scrolled = () => (Date.now() - shownAt < FOCUS_SCROLL_MS ? place() : dismiss());
    window.addEventListener('scroll', scrolled, true);
    window.addEventListener('resize', dismiss);
    window.addEventListener('keydown', escape);
    return () => {
      window.removeEventListener('scroll', scrolled, true);
      window.removeEventListener('resize', dismiss);
      window.removeEventListener('keydown', escape);
    };
  });

  onDestroy(() => {
    stopTimer();
    pos = null;
  });
</script>

<button
  type="button"
  class="preview-thumb"
  bind:this={btn}
  aria-label={`Preview ${name}`}
  aria-expanded={open}
  aria-describedby={open ? popId : undefined}
  data-preview-thumb
  data-hover-popup
  onmouseenter={pointIn}
  onmouseleave={() => hide('hover')}
  onfocus={() => show('focus')}
  onblur={() => hide('focus')}
  {onclick}
  {onkeydown}
>
  {@render picture(size)}
</button>
{#if open}
  <div
    class="preview-pop"
    class:picture={shape === 'picture'}
    id={popId}
    role="tooltip"
    bind:this={pop}
    data-preview-pop
    style:left="{pos?.left ?? 0}px"
    style:top="{pos?.top ?? 0}px"
    style:visibility={pos ? 'visible' : 'hidden'}
  >
    {#if shape === 'picture'}
      <div class="large" style:width="{largeSize}px" style:aspect-ratio={aspect && aspect > 0 && Number.isFinite(aspect) ? String(aspect) : '16 / 9'}>
        {@render picture(largeSize)}
      </div>
    {:else}
    <div class="large" style:width="{largeSize}px" style:height="{largeSize}px">
      {@render picture(largeSize)}
    </div>
    {/if}
    <div class="pop-name" style:max-width={shape === 'picture' ? `${largeSize}px` : undefined}>{name}</div>
    {#if source}<div class="pop-source" style:max-width={shape === 'picture' ? `${largeSize}px` : undefined}>{source}</div>{/if}
  </div>
{/if}

<style>
  .preview-thumb {
    display: flex;
    align-items: center;
    justify-content: center;
    width: 100%;
    height: 100%;
    margin: 0;
    padding: 0;
    border: 0;
    border-radius: inherit;
    background: none;
    color: inherit;
    font: inherit;
    cursor: zoom-in;
  }

  .preview-thumb:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: -2px;
  }

  /* An overlay: fixed, above the page, never in its flow. */
  .preview-pop {
    position: fixed;
    z-index: var(--z-tooltip);
    max-width: calc(100vw - 16px);
    box-sizing: border-box;
    padding: 0.6rem;
    border: 1px solid var(--border);
    border-radius: 0.5rem;
    background: var(--bg-secondary);
    color: var(--text-primary);
    box-shadow: var(--shadow-modal);
    pointer-events: none;
  }

  /* The hover card's fade (shared/HoverCard.svelte). */
  .preview-pop {
    animation: preview-in 0.12s ease-out;
  }
  @keyframes preview-in {
    from {
      opacity: 0;
    }
    to {
      opacity: 1;
    }
  }

  .large {
    display: flex;
    align-items: center;
    justify-content: center;
    max-width: 100%;
    border-radius: 0.4rem;
    background: var(--bg-tertiary);
    overflow: hidden;
  }

  /* More specific than a host's own thumbnail rule (UsageGroup sets 32 px on its images). */
  .preview-pop .large :global(img) {
    max-width: 100%;
    max-height: 100%;
    width: auto;
    height: auto;
    object-fit: contain;
  }

  /* The whole picture, at its own proportions (the box has them once they are known). */
  .preview-pop.picture .large :global(img) {
    width: 100%;
    height: 100%;
    object-fit: contain;
  }

  /* The hover card's text: the name at 1rem, the second line at 0.875rem. */
  .pop-name {
    margin-top: 0.4rem;
    max-width: 160px;
    font-size: 1rem;
    line-height: 1.3;
    font-weight: 600;
    overflow-wrap: anywhere;
  }

  .pop-source {
    max-width: 160px;
    font-size: var(--font-small);
    line-height: 1.35;
    color: var(--text-secondary);
    overflow-wrap: anywhere;
  }
</style>
