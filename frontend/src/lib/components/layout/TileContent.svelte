<script lang="ts">
  /**
   * What is drawn inside a tile or a minimised folder, by ONE rule at every size (Small, Small+, Medium,
   * Medium+, Large; Small+ follows Small's name rule and Medium+ Medium's),
   * for every tile style and on a phone:
   *  - the name keeps its place at the top;
   *  - ONE description line is reserved under the icon for every tile of a size (the same reserve whether
   *    or not a tile has a description, so tiles in a row line up). None is reserved when a line can't
   *    fit at its floor (a Small tile on the grid);
   *  - the icon (a minimised folder: its preview or its own icon) takes the rest of the height, capped by
   *    the width. It gives way only to a two-line Small name. At Small the icon's box is the full inner
   *    width (a minimised folder's preview can then be one row of two);
   *  - the description fills the reserve (two lines when there is room, with an ellipsis).
   * Shares are of the box (a size container, so 1cqmin is 1% of its shorter side): padding 8cqmin, gaps
   * 2.5cqmin, the name 10cqmin and the description 8cqmin, with readable floors. Nothing spills out.
   * Long words: a word wider than the tile shrinks its font to fit (down to NAME_FIT_MIN_PX). At Small a
   * camel-case word too wide even then breaks at its case boundary ("Home / Assistant"), and only a word
   * with no such boundary breaks mid-word.
   */
  import type { Snippet } from 'svelte';
  import { camelParts, longestWordEm, widestSegmentEm } from '#lib/layout/nameFit.ts';
  import type { ItemSize } from '#lib/types/layout.ts';

  interface Props {
    name: string;
    /**
     * The size drawn: Small's and Small+'s name takes up to two lines; Medium's, Medium+'s and Large's one.
     */
    size: ItemSize;
    description?: string;
    /** The description element's id (the tile points its accessible description at it, shown or not). */
    descriptionId?: string;
    /** Extra room at the top (a tab shape's tab): the content sits inside the body. */
    topPx?: number;
    /** False: the name is drawn elsewhere (a minimised tab shape's tab); the icon box takes the whole body. */
    showName?: boolean;
    /** The name's own class (a hook for its component: Entry's title, a folder's collapsed-name). */
    nameClass?: string;
    textOpacity?: string;
    /** The name lies straight on a picture: the theme's panel behind it (Folder's on-picture). */
    namePanel?: boolean;
    /** A dot (status, or a script's computer) is drawn in the tile's top-right: the name gives way to it. */
    cornerMark?: boolean;
    /** The icon box's content (an icon, the preview, or a short note). */
    icon: Snippet;
  }

  let { name, size: shownSize, description, descriptionId, topPx = 0, showName = true, nameClass = 'title', textOpacity, namePanel = false, cornerMark = false, icon }: Props = $props();
  /** The text rule a size follows: Small+ takes Small's (two-line name), Medium+ Medium's. */
  const size = $derived(shownSize === 'smallplus' ? 'small' : shownSize === 'mediumplus' ? 'medium' : shownSize === 'small' || shownSize === 'large' ? shownSize : 'medium');
  const wordEm = $derived(longestWordEm(name));
  const segEm = $derived(widestSegmentEm(name));
  /** The name as words and their camel-case parts: a line may break between the parts (<wbr>). */
  const parts = $derived(String(name ?? '').split(/(\s+)/).map((w) => (/^\s+$/.test(w) ? [w] : camelParts(w))));
</script>

{#snippet words()}{#if size === 'small'}{#each parts as word, i (i)}{#each word as part, j (j)}{#if j > 0}<wbr />{/if}{part}{/each}{/each}{:else}{name}{/if}{/snippet}

<div class="tc-box" style:--tc-top={`${Math.max(0, topPx)}px`} style:--name-word-em={wordEm} style:--name-seg-em={segEm}>
  <div class="tc {size}" class:preview-only={!showName} class:mark={cornerMark}>
    {#if showName}
    <div class="tc-name {nameClass}" style:opacity={textOpacity}>
      <!-- Only a Small name wraps; Chrome breaks at <wbr> even under nowrap, so one-line names get none. -->
      {#if namePanel}<span class="on-picture">{@render words()}</span>{:else}{@render words()}{/if}
    </div>
    {/if}
    <div class="tc-icon">
      {@render icon()}
    </div>
    {#if description}
      <div class="tc-desc-slot">
        <div class="tc-desc subtitle" id={descriptionId} style:opacity={textOpacity}>{description}</div>
      </div>
    {/if}
  </div>
</div>

<style>
  /* The box: the whole tile (inside its border). Everything below is a share of it. */
  .tc-box {
    position: absolute;
    inset: 0;
    container: tc / size;
    pointer-events: none;
    /* On a phone (stacked) the text follows the text-size buttons, as it always has there; the tab canvas
       sets --tile-text-scale only then. */
    --tk: var(--tile-text-scale, 1);
  }
  .tc {
    --pad: max(3px, 8cqmin);
    --gap: max(2px, 2.5cqmin);
    /* The box inside the padding (the tab, on a tab shape, comes off the top). */
    --inner-h: calc(100cqh - 2 * var(--pad) - var(--tc-top, 0px));
    --inner-w: calc(100cqw - 2 * var(--pad));
    /* The name: 10% of the box, a 12 px floor. */
    --name-nominal: calc(max(12px, 10cqmin) * var(--tk));
    --name-line: calc(var(--name-nominal) * 1.2);
    --name-fit: calc((100cqw - 6px) / var(--name-word-em, 1));
    /* The description: 8% of the box, an 11 px floor, at most 20 px. */
    --desc-font: calc(max(11px, min(8cqmin, 20px)) * var(--tk));
    /* ONE description line reserved for every tile of this size (and its gap); none on a Small grid tile. */
    --desc-reserve: calc(var(--desc-font) * 1.2 + var(--gap));
    /* The icon: the rest, capped by the width. */
    --icon: max(12px, min(var(--inner-w), calc(var(--inner-h) - var(--name-line) - var(--gap) - var(--desc-reserve))));
    position: absolute;
    inset: 0;
    box-sizing: border-box;
    padding: calc(var(--pad) + var(--tc-top, 0px)) var(--pad) var(--pad);
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: flex-start;
    gap: var(--gap);
    overflow: hidden;
  }
  /* The name is in the tab (a minimised tab shape): the preview takes the body's whole inner box. */
  .tc.preview-only {
    --icon: max(12px, min(var(--inner-w), var(--inner-h)));
  }
  /* Too short for a description line at its floor beside the name and an icon (a Small tile on the grid;
     a 100 px phone tile has room): nothing reserved, the icon takes it. */
  @container tc (max-height: 89.99px) {
    .tc {
      --desc-reserve: 0px;
    }
  }
  /* On a phone (a stacked tab) a description, like a name, takes up to two lines before "…": two lines are
     reserved, and the icon gives way to them. A tile too short for a line keeps none, as above. */
  :global(.tab-canvas[data-stacked]) .tc {
    --desc-reserve: calc(var(--desc-font) * 2.4 + var(--gap));
  }
  @container tc (max-height: 89.99px) {
    :global(.tab-canvas[data-stacked]) .tc {
      --desc-reserve: 0px;
    }
  }

  /* A dot in the tile's corner (Entry sets --dot-inset and --dot-box): the name keeps clear of it, in the
     padding, so the icon and description never move. At every size only the dot's (end) side is reserved,
     so the name keeps all the width it can (owner, 2026-11-14: more width over exact centring). The fit
     uses the room left. */
  .tc.mark {
    --mark-reserve: max(0px, calc(var(--dot-inset, 0.375rem) + var(--dot-box, 20px) + 1px - 3px));
    --name-fit: calc((100cqw - 6px - var(--mark-reserve)) / var(--name-word-em, 1));
  }
  .tc.mark .tc-name {
    box-sizing: border-box;
    padding-inline: 0 var(--mark-reserve);
  }
  .tc-name {
    flex: none;
    width: calc(100cqw - 6px);
    max-width: calc(100cqw - 6px);
    /* NAME_FIT_MIN_PX = 10: a word wider than the tile shrinks to fit, down to 10 px. */
    font-size: max(calc(10px * var(--tk)), min(var(--name-nominal), var(--name-fit)));
    font-weight: 600;
    line-height: 1.2;
    text-align: center;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .on-picture {
    background: var(--bg-secondary);
    color: var(--text-primary);
    border-radius: 0.25rem;
  }
  /* The panel cuts a long name itself (in one line or two, as .tc-name does), so its "…" is on the panel. */
  .tc-name > .on-picture {
    display: block;
    width: fit-content;
    max-width: 100%;
    margin-inline: auto;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  /* Small: the name takes up to two lines, wrapping at spaces and at camel-case boundaries (<wbr>). A word
     that fits once shrunk (to 10 px) is shrunk; one that doesn't is fitted by its widest camel-case part
     instead, so it breaks between its parts at a readable size; a word with no part to break at breaks
     mid-word rather than being lost. */
  .small .tc-name {
    --name-seg-fit: calc((100cqw - 6px - var(--mark-reserve, 0px)) / var(--name-seg-em, 1));
    /* The whole word's fit while it is at least 10 px; below that, its widest part's fit. */
    --name-fit-small: max(var(--name-fit), min(var(--name-seg-fit), calc((10px - var(--name-fit)) * 1000)));
    font-size: max(calc(10px * var(--tk)), min(var(--name-nominal), var(--name-fit-small)));
    line-height: 1.1;
    white-space: normal;
    overflow-wrap: anywhere;
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    line-clamp: 2;
  }
  /* On a phone (a stacked tab: TabCanvas data-stacked) there is no hover card to read a cut name in (it never
     opens on a touch), so every name takes up to two lines, as Small's does, before it is cut with "…"; the
     icon gives way to the second line, as it does for Small. A name longer than two lines is still cut. */
  :global(.tab-canvas[data-stacked]) .tc-name {
    white-space: normal;
    overflow-wrap: anywhere;
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    line-clamp: 2;
  }
  .small .tc-name > .on-picture,
  :global(.tab-canvas[data-stacked]) .tc-name > .on-picture {
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    line-clamp: 2;
  }
  /* Too short for two lines and an icon (SMALL_TWO_LINES_MIN_PX, a tile 50 px high with its 1 px border; the
     box here is inside the border): one line. */
  @container tc (max-height: 47.99px) {
    .small .tc-name {
      display: block;
      white-space: nowrap;
      line-height: 1.2;
    }
    .small .tc-name :global(wbr) {
      display: none;
    }
    /* The same on a phone: too short for two lines, one. */
    :global(.tab-canvas[data-stacked]) .tc-name {
      display: block;
      white-space: nowrap;
    }
    .small .tc-name > .on-picture,
    :global(.tab-canvas[data-stacked]) .tc-name > .on-picture {
      display: block;
    }
  }

  /* The icon's box: its size is fixed by the rule; it gives way only to a two-line name. */
  .tc-icon {
    flex: 0 1 var(--icon);
    width: var(--icon);
    height: var(--icon);
    max-width: 100%;
    min-height: 0;
    display: flex;
    align-items: center;
    justify-content: center;
  }
  /* Small: the full inner width, so a minimised folder's preview can lie as one row of two. */
  .small .tc-icon {
    width: 100%;
  }
  .tc-icon > :global(*) {
    max-width: 100%;
    max-height: 100%;
  }

  /* The description: the reserved line (more when there is room), never taking any from the icon. The
     slot is its own size container, so it shows only the whole lines that fit: two, one, or none. */
  .tc-desc-slot {
    flex: 1 1 0;
    min-height: 0;
    width: 100%;
    container: tcdesc / size;
    font-size: var(--desc-font);
    line-height: 1.2;
  }
  .tc-desc {
    font-size: inherit;
    line-height: inherit;
    color: var(--text-secondary);
    text-align: center;
    width: 100%;
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    overflow: hidden;
    overflow-wrap: anywhere;
  }
  @container tcdesc (max-height: 2.39em) {
    .tc-desc {
      -webkit-line-clamp: 1;
      line-clamp: 1;
    }
  }
  @container tcdesc (max-height: 1.19em) {
    .tc-desc {
      display: none;
    }
  }
</style>
