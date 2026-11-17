<script lang="ts">
  /**
   * THE bigger picture for a thumbnail (Settings › Icons; Settings › Backgrounds next, with a
   * picture): the thumbnail is a button; hovering or focusing it shows a larger preview, about
   * 160 px, with the name and the source, in a popover beside it. A tap or Enter toggles it and
   * Escape closes it. The popover is an overlay (position: fixed, placed inside the window), so it
   * never moves the layout and stays on screen on a 375 px phone.
   *
   * `picture(size)` draws the picture at `size` px: once small in the button, once large in the
   * popover. `shape` 'picture' makes the large one wider, as a background is: `largeSize` wide (Settings ›
   * Backgrounds: 320), at the picture's own proportions (`aspect`, width ÷ height; 16:9 until known),
   * never wider than the window allows.
   */
  import type { Snippet } from 'svelte';
  import { onDestroy, untrack } from 'svelte';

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

  function show(kind: 'hover' | 'focus') {
    // A new hover or focus shows it again, even after Escape or a tap closed it.
    if (kind === 'hover' ? !hovered : !focused) toggled = null;
    if (!open) shownAt = Date.now();
    if (kind === 'hover') hovered = true;
    else focused = true;
  }

  function hide(kind: 'hover' | 'focus') {
    if (kind === 'hover') hovered = false;
    else focused = false;
    if (!hovered && !focused) toggled = null;
  }

  function onclick(e: MouseEvent) {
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

  // Placed beside the thumbnail, inside the window (8 px from every edge): on the right when it fits,
  // else on the left, else over it.
  function place() {
    if (!btn || !pop) return;
    const r = btn.getBoundingClientRect();
    const w = pop.offsetWidth;
    const h = pop.offsetHeight;
    const vw = document.documentElement.clientWidth || window.innerWidth;
    const vh = window.innerHeight;
    const gap = 8;
    let left = r.right + gap;
    if (left + w > vw - gap) left = r.left - gap - w;
    left = Math.max(gap, Math.min(left, vw - gap - w));
    const top = Math.max(gap, Math.min(r.top + r.height / 2 - h / 2, vh - gap - h));
    pos = { left, top };
  }

  $effect(() => {
    if (!open) {
      pos = null;
      return;
    }
    untrack(() => onopen?.());
    place();
    const again = () => place();
    // Escape closes it wherever focus is: a preview opened by pointing has no focus of its own
    // (WCAG 1.4.13, content on hover is dismissible).
    const escape = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && hovered && document.activeElement !== btn) toggled = false;
    };
    window.addEventListener('scroll', again, true);
    window.addEventListener('resize', again);
    window.addEventListener('keydown', escape);
    return () => {
      window.removeEventListener('scroll', again, true);
      window.removeEventListener('resize', again);
      window.removeEventListener('keydown', escape);
    };
  });

  onDestroy(() => (pos = null));
</script>

<button
  type="button"
  class="preview-thumb"
  bind:this={btn}
  aria-label={`Preview ${name}`}
  aria-expanded={open}
  aria-describedby={open ? popId : undefined}
  data-preview-thumb
  onmouseenter={() => show('hover')}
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
    border-radius: var(--radius-md);
    background: var(--bg-secondary);
    color: var(--text-primary);
    box-shadow: var(--shadow-modal);
    pointer-events: none;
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

  .pop-name {
    margin-top: 0.4rem;
    max-width: 160px;
    font-weight: 600;
    overflow-wrap: anywhere;
  }

  .pop-source {
    max-width: 160px;
    font-size: 0.8rem;
    color: var(--text-secondary);
    overflow-wrap: anywhere;
  }
</style>
