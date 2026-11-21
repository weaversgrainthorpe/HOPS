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
   *  - A Pinned note's pin (NotePin: push, round, flat or a thumbtack, in its colour or metal) and where a
   *    Taped note's tape goes (Task 111) come from the note's own fields; missing ones are the defaults.
   */
  import { getContext } from 'svelte';
  import type { NotePin as NotePinKind, NoteShape, NoteTape, PinMetal } from '$lib/types/layout';
  import { noteRules, noteShapeParts } from '$lib/layout/noteShapePaths';
  import { notePinOf, noteTapeOf, pinColourOf, pinMetalOf } from '$lib/layout/geometry';
  import NotePin from './NotePin.svelte';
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
    /** Pinned note (Task 111): its pin, the pin's colour and a thumbtack's metal; missing = a red push pin, brass. */
    pin?: NotePinKind | string;
    pinColor?: string;
    pinMetal?: PinMetal | string;
    /** Taped note (Task 111): where its tape goes; missing = Top. */
    tape?: NoteTape | string;
  }
  let {
    shape, paper, opacity = 1, widthPx, heightPx, measure = false, onSize, headPx = 32, linePx = 20, firstLinePx,
    pin, pinColor, pinMetal, tape
  }: Props = $props();

  let w = $state(0);
  let h = $state(0);
  const ctx = getContext<ShapeMeasure | undefined>(SHAPE_MEASURE_CONTEXT);
  // A unique name for this note's tape sheen (several notes share the page).
  const uid = $props.id();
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
  const parts = $derived(noteShapeParts(shape, box, { tape }));
  const lines = $derived(shape === 'index-card' ? noteRules(box, headPx, linePx, firstLinePx) : null);
  const op = $derived(String(Math.min(1, Math.max(0, Number.isFinite(opacity) ? opacity : 1))));
</script>

{#if shape !== 'plain'}
  <div class="note-shape" aria-hidden="true" data-note-shape={shape} data-item-surface={paper ?? 'var(--bg-secondary)'}
    data-note-tape={shape === 'taped' ? noteTapeOf(tape) : undefined} use:measured>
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
        <!-- See-through tape (Task 111): a faint shadow just below it (so it shows on pale paper), the strip with
             a soft warm-white sheen across it, and a soft light edge, never a hard dark outline. -->
        <defs>
          <linearGradient id="tape-sheen-{uid}" x1="0" y1="0" x2="1" y2="1">
            <stop offset="0" stop-color="#fffbef" stop-opacity="0.82" />
            <stop offset="0.45" stop-color="#e6dcbc" stop-opacity="0.7" />
            <stop offset="0.55" stop-color="#efe6cb" stop-opacity="0.74" />
            <stop offset="1" stop-color="#fffdf4" stop-opacity="0.8" />
          </linearGradient>
        </defs>
        {#each parts.tape as d, i (i)}
          <path class="tape-shadow" {d} transform="translate(0.6 1.2)" />
          <path class="tape" {d} fill="url(#tape-sheen-{uid})" />
        {/each}
      {/if}
      {#if parts.pin}
        <NotePin kind={notePinOf(pin)} colour={pinColourOf(pinColor)} metal={pinMetalOf(pinMetal)} {...parts.pin} />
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
    stroke: rgba(255, 255, 255, 0.55);
    stroke-width: 0.8;
    stroke-linejoin: round;
  }
  .tape-shadow {
    fill: rgba(15, 23, 42, 0.17);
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
