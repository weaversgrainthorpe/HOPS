<script lang="ts">
  /**
   * THE note shape (Task 108): one component draws a note's look — Speech bubble, Thought bubble, Sticky
   * note, Pinned note, Taped note or Index card — behind the note's real text (z-index -1 in the tile's
   * stacking context), and the dialog's previews. Decoration only (aria-hidden). Plain draws nothing: it is
   * the tile's own surface.
   *  - Static SVG paths from noteShapePaths.noteShapeParts, sized to the note's real box (measured by the
   *    canvas's one ResizeObserver, as folder shapes are; a given size in the previews). No images, no
   *    filters, no animation: offline and Pi Zero friendly.
   *  - The paper takes the note's colour (or the shape's own paper: yellow for a sticky note, white for an
   *    index card; else the theme's tile colour, so it follows light and dark) at the note's opacity. The
   *    pin, tape, fold and lines are never faded with it.
   */
  import { getContext } from 'svelte';
  import type { NoteShape } from '$lib/types/layout';
  import { noteRules, noteShapeParts } from '$lib/layout/noteShapePaths';
  import { SHAPE_MEASURE_CONTEXT, type ShapeMeasure } from '$lib/layout/shapeMeasure';

  interface Props {
    shape: NoteShape;
    /** The paper's colour (the note's own, or the shape's default); missing = the theme's tile colour. */
    paper?: string;
    /** 0–1: the paper's opacity (the note's background opacity). */
    opacity?: number;
    /** A given size (the dialog's previews, a first frame before measuring); on a canvas it is measured. */
    widthPx?: number;
    heightPx?: number;
    /** Measure on the canvas even when a size is given (the given one is then only the first frame's). */
    measure?: boolean;
    /** Told the measured size (the note lays its text out inside the shape's room). */
    onSize?: (widthPx: number, heightPx: number) => void;
    /** Index card: where its red margin line goes (px from the top) and its ruled lines' spacing. */
    headPx?: number;
    linePx?: number;
    /** Index card: where its first ruled line goes (under the body's first line). */
    firstLinePx?: number;
  }
  let { shape, paper, opacity = 1, widthPx, heightPx, measure = false, onSize, headPx = 32, linePx = 20, firstLinePx }: Props = $props();

  let w = $state(0);
  let h = $state(0);
  const ctx = getContext<ShapeMeasure | undefined>(SHAPE_MEASURE_CONTEXT);
  function measured(el: HTMLElement) {
    if (!ctx || (!measure && widthPx !== undefined && heightPx !== undefined)) return;
    const stop = ctx.observe(el, (mw, mh) => {
      w = mw;
      h = mh;
      onSize?.(mw, mh);
    });
    return { destroy: stop };
  }
  const box = $derived({
    widthPx: w > 0 ? w : (widthPx ?? 160),
    heightPx: h > 0 ? h : (heightPx ?? 120)
  });
  const parts = $derived(noteShapeParts(shape, box));
  const lines = $derived(shape === 'index-card' ? noteRules(box, headPx, linePx, firstLinePx) : null);
  const op = $derived(String(Math.min(1, Math.max(0, Number.isFinite(opacity) ? opacity : 1))));
</script>

{#if shape !== 'plain'}
  <div class="note-shape" aria-hidden="true" data-note-shape={shape} data-item-surface={paper ?? 'var(--bg-secondary)'} use:measured>
    <svg class="note-svg" width="100%" height="100%" viewBox="0 0 {box.widthPx} {box.heightPx}" preserveAspectRatio="none" focusable="false">
      {#if parts.shadow}
        <path class="shadow" d={parts.shadow} />
      {/if}
      <g style:opacity={op} data-note-paper>
        <path class="paper" class:themed={!paper} d={parts.paper} style:fill={paper} />
        {#if parts.trail}
          <path class="paper" class:themed={!paper} d={parts.trail} style:fill={paper} />
        {/if}
      </g>
      {#if parts.fold}
        <path class="fold" d={parts.fold} />
      {/if}
      {#if lines}
        <path class="rules" d={lines.rules} />
        <path class="margin" d={lines.margin} />
      {/if}
      {#if parts.tape}
        <path class="tape" d={parts.tape} />
      {/if}
      {#if parts.pin}
        <path class="pin-shadow" d={parts.pin.shadow} />
        <path class="pin-head" d={parts.pin.head} />
        <path class="pin-shine" d={parts.pin.shine} />
      {/if}
    </svg>
  </div>
{/if}

<style>
  .note-shape {
    position: absolute;
    inset: 0;
    z-index: -1;
    pointer-events: none;
  }
  .note-svg {
    position: absolute;
    inset: 0;
    display: block;
    overflow: visible;
  }
  /* The paper: the note's colour (inline) or the theme's tile colour, with a thin edge that reads on the
     page around it in light and dark themes. */
  .paper {
    stroke: rgba(0, 0, 0, 0.22);
    stroke-width: 1;
    stroke-linejoin: round;
  }
  .paper.themed {
    fill: var(--bg-secondary);
    stroke: var(--border);
  }
  .shadow {
    fill: rgba(0, 0, 0, 0.22);
  }
  .fold {
    fill: rgba(0, 0, 0, 0.16);
    stroke: rgba(0, 0, 0, 0.22);
    stroke-width: 1;
    stroke-linejoin: round;
  }
  /* See-through tape: a pale strip that shows on white, coloured and dark paper alike. */
  .tape {
    fill: rgba(226, 232, 240, 0.62);
    stroke: rgba(15, 23, 42, 0.18);
    stroke-width: 1;
  }
  .pin-shadow {
    fill: rgba(0, 0, 0, 0.25);
  }
  .pin-head {
    fill: #dc2626;
    stroke: #7f1d1d;
    stroke-width: 1;
  }
  .pin-shine {
    fill: rgba(255, 255, 255, 0.6);
  }
  .rules {
    fill: none;
    stroke: rgba(59, 130, 246, 0.28);
    stroke-width: 1;
  }
  .margin {
    fill: none;
    stroke: rgba(239, 68, 68, 0.75);
    stroke-width: 1;
  }
</style>
