<script lang="ts">
  // Edit-mode indicator for a level whose background image(s) failed to load
  //. It lists only URLs the level still references,
  // and is never drawn over a dashboard's or an open folder's content: `inline` sits in a header
  // bar. A closed folder is too narrow for its words, so it has only a "!" mark that opens them:
  // `corner` just OUTSIDE the box's top-left edge; `inside`, for a folder on another folder's page
  // (which would cut off what is past its edge), in the box's bottom-left corner, as its other marks
  // are in its corners (the parent must be positioned for both).
  import type { Background } from '#lib/types/index.ts';
  import { failedBackgroundPictures, failedFor } from '#lib/stores/backgroundErrors.ts';
  import { backgroundNote } from '#lib/layout/barNoteTexts.ts';
  import { revealNote } from '#lib/utils/revealNote.ts';
  import { hoverCard } from '#lib/utils/hoverCard.ts';

  interface Props {
    background?: Background;
    /** Edit mode only; nothing is drawn otherwise. */
    editing: boolean;
    level: 'dashboard' | 'tab' | 'folder';
    placement: 'inline' | 'corner' | 'inside';
    /** Optional suffix, e.g. "(dashboard)". */
    label?: string;
    /** Its full text also on a press (tap, click, Enter / Space: utils/revealNote) — for a bar where it may
     *  shrink to a bare "!" (an open folder's title bar). Always so for a closed folder's mark. */
    reveal?: boolean;
  }
  let { background, editing, level, placement, label, reveal = false }: Props = $props();
  const failed = $derived(editing ? failedFor(background, $failedBackgroundPictures) : []);
  // It couldn't be loaded, and where to choose another (barNoteTexts.ts).
  const text = $derived(backgroundNote(level, label ?? ''));
  // HOPS's own note, where it has one: then the browser's pop-up would be a second one.
  const mark = $derived(placement !== 'inline');
  const note = $derived(reveal || mark ? { text, danger: true } : null);
</script>

{#if failed.length > 0}
  <span class="bg-failed-badge placement-{placement}" data-bg-failed={level} role="status" title={note ? undefined : text}
    use:revealNote={note} use:hoverCard={mark ? { name: text } : null}>{text}</span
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
  /* A closed folder's mark: the bar's bare 16 px "!" (Folder.svelte), in a 24 px target, with a white edge that
     shows on the dashboard's dark layer as on the folder. */
  .placement-corner,
  .placement-inside {
    position: absolute;
    left: 0;
    z-index: 3;
    box-sizing: border-box;
    width: 24px;
    height: 24px;
    padding: 0 0 0 16px;
    border: 4px solid transparent;
    border-radius: 12px;
    background-clip: padding-box;
    box-shadow: inset 0 0 0 1px #fff;
    line-height: 16px;
    text-overflow: clip;
    cursor: pointer;
  }
  .placement-corner {
    bottom: 100%;
  }
  .placement-inside {
    bottom: 0;
  }
  .placement-corner::before,
  .placement-inside::before {
    content: '!';
    /* Drawn only: its accessible name is its words (revealNote's aria-label). */
    content: '!' / '';
    position: absolute;
    inset: 0;
    text-align: center;
    font-weight: 700;
  }
  .placement-corner:focus-visible,
  .placement-inside:focus-visible {
    outline: 2px solid var(--ring-over);
    outline-offset: -3px;
    box-shadow: 0 0 0 1px var(--ring-under);
  }
</style>
