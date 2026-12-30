<script lang="ts">
  import type { TextColorMode } from '#lib/generated/lists.ts';
  /**
   * One note look's preview in the tile dialog's picker (Task 108), as the folder dialog's LookPreview: the
   * shape in the note's colour on the same light neutral card (PREVIEW_CARD), so every look reads whatever
   * the colour. Rounded (stored as `plain`) is drawn exactly as the folder dialog's Rounded preview (Task 134):
   * the same corner, and the same edge only when the colour needs it on the card. Decoration only (aria-hidden); the radio beside it
   * is named by its label.
   */
  import NoteShapeView from '../layout/NoteShape.svelte';
  import { PREVIEW_CARD, PREVIEW_EDGE, previewNeedsEdge } from './LookPreview.svelte';
  import { noteDroop, notePaperColour } from '#lib/layout/noteShapePaths.ts';
  import { textColourOn } from '#lib/utils/colorContrast.ts';
  import type { NoteFold, NotePin, NotePinAt, NoteShape, NoteTail, NoteTape, PinMetal } from '#lib/types/layout.ts';

  interface Props {
    shape: NoteShape;
    color?: string;
    textColor?: TextColorMode;
    /** A Pinned note's pin and a Taped note's tape (Task 111): the pin and tape pickers show each choice. */
    pin?: NotePin;
    pinColor?: string;
    pinMetal?: PinMetal;
    tape?: NoteTape;
    /** Task 139: the tail (or bubbles), pin position, fold and droop pickers show each choice; a droop as on the note. */
    tail?: NoteTail;
    pinAt?: NotePinAt;
    fold?: NoteFold;
    droop?: boolean;
  }
  let { shape, color, textColor, pin, pinColor, pinMetal, tape, tail, pinAt, fold, droop }: Props = $props();

  const W = 72;
  const H = 56;
  // A pin or tape lies across the paper's top edge as on the note (Task 132), reaching into the card's padding
  // (0.4rem) above the shape, never past it.
  const ROOM = 6;
  // The paper as the note draws it: its colour (moved by the text rule when Auto needs it), the shape's
  // own paper (sticky yellow, index-card white), else the theme's tile colour.
  const text = $derived(textColourOn(notePaperColour(shape, color), textColor));
  const paper = $derived(text.themed ? undefined : (text.fill ?? undefined));
  // The folder's Rounded preview rule: an edge only when the colour is too close to the card (a themed one always).
  const edged = $derived(shape === 'plain' && previewNeedsEdge(color, textColor));
  const turned = $derived(noteDroop(shape, { widthPx: W, heightPx: H }, { pin, pinAt, droop, clearOfHandles: false }));
</script>

<span class="look-card" data-note-preview={shape} style:background-color={PREVIEW_CARD} aria-hidden="true">
  <span class="look-shape" style:--edge={PREVIEW_EDGE} style:transform={turned?.transform} style:transform-origin={turned ? '0 0' : undefined}>
    {#if shape === 'plain'}
      <span class="plain" class:edged style:background-color={paper}></span>
    {:else}
      <NoteShapeView {shape} {paper} widthPx={W} heightPx={H} headPx={14} linePx={9} {pin} {pinColor} {pinMetal} {tape} {tail} {pinAt} {fold} clearOfHandles={false} room={ROOM} />
    {/if}
    <!-- Two lines standing for the note's text, in its text colour, inside the shape's room. -->
    <span class="lines" data-shape={shape} data-tape={shape === 'taped' ? (tape ?? 'top') : undefined} style:color={text.themed ? undefined : text.text}>
      <span class="line head"></span>
      <span class="line"></span>
    </span>
  </span>
</span>

<style>
  .look-card {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    padding: 0.4rem 0.5rem;
    border-radius: 0.375rem;
  }
  .look-shape {
    position: relative;
    isolation: isolate;
    display: block;
    width: 72px;
    height: 56px;
    color: var(--text-primary);
  }
  .plain {
    position: absolute;
    inset: 0;
    z-index: -1;
    border-radius: var(--rounded-radius);
    background: var(--bg-secondary);
  }
  /* LookPreview's .look-shape.rounded.edged, the same line. */
  .plain.edged {
    box-shadow: 0 0 0 1.5px var(--edge);
  }
  .lines {
    position: absolute;
    left: 10px;
    right: 14px;
    top: 10px;
    display: flex;
    flex-direction: column;
    gap: 5px;
  }
  .lines[data-shape='pinned'] {
    top: 25px;
  }
  .lines[data-tape='top-corners'],
  .lines[data-tape='corners'] {
    left: 13px;
    right: 13px;
  }
  .lines[data-shape='taped'] {
    top: 13px;
  }
  .lines[data-shape='thought'] {
    left: 12px;
    top: 11px;
  }
  .line {
    display: block;
    height: 3px;
    width: 70%;
    border-radius: 2px;
    background: currentColor;
    opacity: 0.55;
  }
  .line.head {
    width: 50%;
    height: 4px;
    opacity: 0.9;
  }
</style>
