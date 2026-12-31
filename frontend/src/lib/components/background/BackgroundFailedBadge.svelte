<script lang="ts">
  // Edit-mode indicator for a level whose background image(s) failed to load
  //. It lists only URLs the level still references,
  // and is never drawn over the level's content: `inline` sits in a header
  // bar; `corner` is a small tab just OUTSIDE the box's top-left edge (the
  // parent must be positioned).
  import type { Background } from '#lib/types/index.ts';
  import { failedBackgroundPictures, failedFor } from '#lib/stores/backgroundErrors.ts';
  import { backgroundNote } from '#lib/layout/barNoteTexts.ts';
  import { revealNote } from '#lib/utils/revealNote.ts';

  interface Props {
    background?: Background;
    /** Edit mode only; nothing is drawn otherwise. */
    editing: boolean;
    level: 'dashboard' | 'tab' | 'folder';
    placement: 'inline' | 'corner';
    /** Optional suffix, e.g. "(dashboard)". */
    label?: string;
    /** Its full text also on a press (tap, click, Enter / Space: utils/revealNote) — for a bar where it may
     *  shrink to a bare "!" (an open folder's title bar). */
    reveal?: boolean;
  }
  let { background, editing, level, placement, label, reveal = false }: Props = $props();
  const failed = $derived(editing ? failedFor(background, $failedBackgroundPictures) : []);
  // It couldn't be loaded, and where to choose another (barNoteTexts.ts).
  const text = $derived(backgroundNote(failed, level, label ?? ''));
  // HOPS's own note, where it has one: then the browser's pop-up would be a second one.
  const note = $derived(reveal && placement === 'inline' ? { text, danger: true } : null);
</script>

{#if failed.length > 0}
  <span class="bg-failed-badge placement-{placement}" data-bg-failed={level} role="status" title={note ? undefined : text}
    use:revealNote={note}>{text}</span
  >
{/if}

<style>
  .bg-failed-badge {
    padding: 0.1rem 0.45rem;
    border-radius: 0.25rem;
    font-size: var(--font-tiny);
    line-height: 1.35;
    font-weight: 500;
    background: var(--danger-solid);
    color: #fff;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    min-width: 0;
    flex: 0 1 auto;
  }
  /* A tab hanging just outside the box's top-left edge: never on the content. */
  .placement-corner {
    position: absolute;
    left: 0.5rem;
    bottom: 100%;
    z-index: 3;
    max-width: calc(100% - 1rem);
    border-radius: 0.25rem 0.25rem 0 0;
    pointer-events: none;
  }
</style>
