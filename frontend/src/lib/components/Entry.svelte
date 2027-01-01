<script lang="ts">
  import { clamp01 } from '#lib/utils/opacity.ts';
  import { iconSrc, chosenIconOnError } from '#lib/utils/packagedIcon.ts';
  import { colourBehind, iconBackdrop, type IconSurface } from '#lib/icons/iconVariant.ts';
  import { themeBackdrop } from '#lib/stores/themeBackdrop.ts';
  // One tile as the layout renderer draws it (view mode and inside the v3
  // editor, whose containers handle selection, menus and dialogs).
  import type { TileItem } from '#lib/types/index.ts';
  import ColoredIcon from './ColoredIcon.svelte';
  import IframeModal from './IframeModal.svelte';
  import PopupModal from './PopupModal.svelte';
  import StatusIndicator from './StatusIndicator.svelte';
  import ScriptComputerDot from './ScriptComputerDot.svelte';
  import TileContent from './layout/TileContent.svelte';
  import NoteShapeView from './layout/NoteShape.svelte';
  import { noteShapeOf, sizeOf } from '#lib/layout/geometry.ts';
  import { noteDroop, noteShapeParts, notePaperColour, noteReachesAbove } from '#lib/layout/noteShapePaths.ts';
  import { NOTE_TEXT, NOTE_WIDE_PAD } from '#lib/layout/noteFit.ts';
  import { safeOpenUrl, isValidUrl, safeFrameUrl, tileUrlProblem } from '#lib/utils/url.ts';
  import { toast } from '#lib/stores/toast.ts';
  import { isSshUrl, openSshInPlace } from '#lib/utils/ssh.ts';
  import { tileMayBeChecked } from '#lib/editor/statusChecks.ts';
  import { tileOpenUrl, hasAwayUrl } from '#lib/utils/tileUrl.ts';
  import { awayMode } from '#lib/stores/awayMode.ts';
  import { RECENT_CONTEXT, type RecentContext } from '#lib/utils/recentTiles.ts';
  import { textColourOn } from '#lib/utils/colorContrast.ts';
  import { hoverCard, tileHoverContent } from '#lib/utils/hoverCard.ts';
  import { runOutcome, runSshScript, scriptRuns, tileInfo } from '#lib/helper/runs.ts';
  import { config } from '#lib/stores/config.ts';
  import { drawnIcon, entryLists, hasIcon, iconEntriesGetter } from '#lib/icons/iconPointer.ts';
  import { animationsAllowed } from '#lib/editor/drag/dropAnimation.ts';
  import { playScriptEnd, type ScriptOutcome } from '#lib/editor/drag/flourishes.ts';
  import { getContext, tick } from 'svelte';
  import Button from './shared/Button.svelte';
  import Modal from './shared/Modal.svelte';
  import { SHAPE_MEASURE_CONTEXT, type ShapeMeasure } from '#lib/layout/shapeMeasure.ts';
  import { textSize } from '#lib/stores/textSize.ts';
  import Icon from '@iconify/svelte';

  interface Props {
    entry: TileItem;
    /**
     * The tile fills its cell exactly (no min-height of its own) and scales its
     * content with the cell (a size container). 'compact' marks a small
     * cell but draws the same arrangement; only a note tile drops its body there.
     */
    fit?: 'fill' | 'compact';
    /**
     * v3 editor: defined while editing — the tile is a selectable item (its
     * container handles clicks) and this says whether it is selected.
     * Undefined outside the editor.
     */
    editorSelected?: boolean;
    /**
     * The "Recently used" strip: a one-line chip (icon, name, status) instead of the tile. The
     * same entry and the same open path (handleClick below), so Home/Away, open mode, the address
     * check and the recorder behave exactly as on the grid.
     */
    chip?: boolean;
    /** The dashboard the tile is on: a remote script tile's run is keyed by <dashboardId>/<tileId>. */
    dashboardId?: string;
    /**
     * A wide note (Task 108; geometry.isWideNote, or the full width on a phone): its heading and body text
     * run across its width (an icon sits before the heading), all of it shown, never dropped as compact.
     */
    wide?: boolean;
    /** The box the layout gives the tile, px (a shaped note draws at it until it is measured). */
    boxPx?: { widthPx: number; heightPx: number };
  }

  let { entry, fit, editorSelected, chip = false, dashboardId, wide = false, boxPx }: Props = $props();
  const inEditor = $derived(editorSelected !== undefined);
  const compact = $derived(fit === 'compact');
  let showIframeModal = $state(false);
  let showPopupModal = $state(false);

  // Note tiles (kind 'note') are text-only: name and description, no address, no
  // status, no click-to-open behaviour.
  let isNote = $derived(entry.kind === 'note');
  // A remote script tile runs a script on its computer through HOPS: no address, never status-checked.
  const isScript = $derived(entry.kind === 'script');
  const scriptKey = $derived(isScript && dashboardId ? `${dashboardId}/${entry.id}` : '');
  const runsStore = scriptRuns().runs;
  const reattachProblem = scriptRuns().reattachProblem;
  const scriptRun = $derived(scriptKey ? $runsStore[scriptKey] : undefined);
  const scriptRunning = $derived(scriptRun?.phase === 'starting' || scriptRun?.phase === 'running');
  // The run on the tile itself (whether or not its pop-up is open): a slow ring traces the tile's edge
  // while it runs; at the end the ring closes with a tick (finished) or the tile shakes with a red edge
  // (failed). Stopped by you just ends. Only a run this tile saw running ends with a flourish (never on
  // first load), and only when the Animations setting allows motion here.
  const motionOk = $derived(!!dashboardId && !!$config && animationsAllowed(dashboardId));
  let runLook = $state<'running' | ScriptOutcome | null>(null);
  let tileEl = $state<HTMLElement | null>(null);
  let ringEl = $state<SVGElement | null>(null);
  let tickEl = $state<HTMLElement | null>(null);
  let sawRunning = false;
  // What its label says about the last run (the flourish is decoration; the words are the state).
  const lastRun = $derived(isScript && !scriptRunning && scriptRun ? runOutcome(scriptRun) : 'quiet');
  // A failed last run also shows on the tile itself, with or without motion: a still red edge, until
  // the next run starts (never silent; stopped by you shows nothing).
  const failedEdge = $derived(!inEditor && lastRun === 'failed');
  $effect(() => {
    const running = !inEditor && scriptRunning;
    const outcome = runOutcome(scriptRun);
    const motion = motionOk;
    if (running) {
      sawRunning = true;
      runLook = motion ? 'running' : null;
      return;
    }
    if (!sawRunning) return;
    sawRunning = false;
    if (outcome === 'quiet' || !motion) {
      runLook = null;
      return;
    }
    runLook = outcome;
    void tick().then(() => {
      if (runLook !== outcome) return;
      playScriptEnd(dashboardId, { tile: tileEl, ring: ringEl, tick: tickEl }, outcome, () => {
        if (runLook === outcome) runLook = null;
      });
    });
  });
  // HOPS couldn't say what is running on this dashboard: said quietly on each remote script tile (the
  // toast came once per browser tab session).
  const checkProblem = $derived(scriptKey && !inEditor && !scriptRunning ? $reattachProblem : null);
  // HOPS runs this tile's script but won't send its output to this page for now (too many streams or
  // viewers): a quiet marker with the reason while it lasts (its pop-up says it too).
  const refusedNote = $derived(!inEditor && scriptRun?.phase === 'lost' && scriptRun.refused ? scriptRun.error ?? null : null);
  // The tile tells the page's runs what it is (its name for a run found from HOPS's list)…
  $effect(() => {
    if (!scriptKey || inEditor) return;
    scriptRuns().register(tileInfo(entry, dashboardId!));
  });
  // …and while any remote script tile of a dashboard is shown, the page asks HOPS what runs there (at
  // once, then every few seconds), so runs from other browsers show here too.
  $effect(() => {
    if (!scriptKey || inEditor || !dashboardId) return;
    return scriptRuns().watchDashboard(dashboardId);
  });
  // A note may have an icon (batch T): then it is drawn like a link tile (name, icon, as much text as
  // fits), still inert. Without one it is text only, exactly as before.
  const noteIcon = $derived(isNote && hasIcon(entry.icon));
  // A wide note's icon sits before its heading (its text runs across the note); a square note with an icon
  // is drawn like a link tile.
  const wideNote = $derived(isNote && wide);
  // A note's shape (Task 108): Rounded (`plain`, missing or unknown) is the tile's own surface; any other is drawn by
  // NoteShape behind the text, which keeps inside the shape's room (its inset) and padding.
  const noteShape = $derived(isNote ? noteShapeOf(entry.note?.shape) : 'plain');
  const shaped = $derived(noteShape !== 'plain');
  // A pin or tape lies across a note's top edge and reaches above it (Task 132): the tile doesn't cut it off (its
  // text clips itself), and NoteShape keeps it inside whatever room a container or the tab leaves above.
  const reachesAbove = $derived(isNote && noteReachesAbove(noteShape));
  let measuredBox = $state<{ widthPx: number; heightPx: number } | null>(null);
  const shapeBox = $derived(measuredBox ?? boxPx ?? { widthPx: 160, heightPx: 120 });
  const noteLook = $derived({ tape: entry.note?.tape, pin: entry.note?.pin, tail: entry.note?.noteTail, pinAt: entry.note?.notePinAt, fold: entry.note?.noteFold });
  const shapeInset = $derived(shaped ? noteShapeParts(noteShape, shapeBox, noteLook).inset : null);
  /**
   * A drooping Pinned note (Task 139): the whole note (its paper, pin, text and More…) turns a little about its pin, the
   * same in view and edit mode (Task 194, owner 2026-11-27: "Droop in both modes"), so nothing moves when editing starts
   * or stops (R9). The editor's marks (tick box, pencil, width handle, selection ring) are the tile's own, outside this
   * turned part (ContainerView), so they stay on the tile's box. Static: no transition.
   */
  const droop = $derived(isNote ? noteDroop(noteShape, shapeBox, { ...noteLook, droop: entry.note?.noteDroop }) : null);
  /** The note's own padding inside its shape's room: fixed on a wide note, 5% of its shorter side on a square one. */
  const notePad = $derived.by(() => {
    if (wideNote) return NOTE_WIDE_PAD;
    const p = Math.max(3, 0.05 * Math.min(shapeBox.widthPx, shapeBox.heightPx));
    return { top: p, right: p, bottom: p, left: p };
  });
  const px = (v: number) => `${Math.round(v * 100) / 100}px`;
  /** A shaped (or wide) note's padding: its own inside the shape's room. Unset: the CSS default. */
  const notePadding = $derived.by(() => {
    if (!isNote || (!shaped && !wideNote) || (noteIcon && !wideNote)) return undefined;
    const i = shapeInset ?? { top: 0, right: 0, bottom: 0, left: 0 };
    return `${px(notePad.top + i.top)} ${px(notePad.right + i.right)} ${px(notePad.bottom + i.bottom)} ${px(notePad.left + i.left)}`;
  });
  /** A square shaped note with an icon: its content (TileContent) keeps inside the shape's room. */
  const contentInset = $derived(
    shaped && noteIcon && !wideNote && shapeInset ? `${px(shapeInset.top)} ${px(shapeInset.right)} ${px(shapeInset.bottom)} ${px(shapeInset.left)}` : undefined
  );
  // An Index card's red line sits just under the heading, in the gap before the body; its ruled lines sit
  // under each line of the body (the body's line spacing).
  const rem = 16;
  const bodyLinePx = NOTE_TEXT.bodyRem * rem * NOTE_TEXT.bodyLine;
  const cardTop = $derived(notePadding ? notePad.top + (shapeInset?.top ?? 0) : 0);
  const cardHeadLine = $derived(
    noteIcon && !wideNote
      ? 0.2 * Math.min(shapeBox.widthPx, shapeBox.heightPx)
      : Math.max(NOTE_TEXT.titleRem * rem * NOTE_TEXT.titleLine, wideNote && noteIcon ? NOTE_TEXT.iconRem * rem : 0)
  );
  const cardHead = $derived(cardTop + cardHeadLine + (NOTE_TEXT.bodyGapRem * rem) / 2);
  const cardFirstLine = $derived(cardTop + cardHeadLine + NOTE_TEXT.bodyGapRem * rem + bodyLinePx - 1);

  // The safety net (Task 108 fix round 1): a note's text that doesn't fit its tile (a narrower screen, a
  // larger text size) is never cut unseen. It fades out at the bottom and More… shows all of it. Checked when
  // the text's box changes size (the canvas's one ResizeObserver), when its text changes and when the text
  // size changes.
  let noteTextEl = $state<HTMLElement | null>(null);
  let textOverflow = $state(false);
  // A square note too small for its body (compact) drops it: that is said too, with More… (no fade: the body
  // isn't drawn at all).
  const bodyDropped = $derived(isNote && !noteIcon && !wideNote && compact && !!entry.description);
  const noteOverflow = $derived(textOverflow || bodyDropped);
  let showNoteText = $state(false);
  const measureCtx = getContext<ShapeMeasure | undefined>(SHAPE_MEASURE_CONTEXT);
  function checkOverflow() {
    const el = noteTextEl;
    textOverflow = !!el && el.scrollHeight > el.clientHeight + 1;
  }
  $effect(() => {
    const el = noteTextEl;
    if (!el) {
      textOverflow = false;
      return;
    }
    void entry.name;
    void entry.description;
    void $textSize;
    void tick().then(checkOverflow);
    return measureCtx?.observe(el, () => checkOverflow());
  });
  /**
   * More…'s own click (Task 194 fix round 1), as the edit pencil's (EditHandle ownEvents): a real listener that shows
   * the note's whole text and keeps the click and double-click from reaching the item, so in edit mode it never ticks,
   * selects or opens the tile's dialog, and in view mode nothing else hears it either. A press still drags the item.
   */
  function moreOwnEvents(el: HTMLElement) {
    const click = (e: Event) => {
      e.preventDefault();
      e.stopPropagation();
      showNoteText = true;
    };
    const stop = (e: Event) => e.stopPropagation();
    el.addEventListener('click', click);
    el.addEventListener('dblclick', stop);
    return {
      destroy() {
        el.removeEventListener('click', click);
        el.removeEventListener('dblclick', stop);
      }
    };
  }
  /** More… sits in the note's bottom-right corner, inside its padding and its shape's room. */
  const moreInset = $derived({
    right: px((notePadding ? notePad.right + (shapeInset?.right ?? 0) : 0) + 2),
    bottom: px((notePadding ? notePad.bottom + (shapeInset?.bottom ?? 0) : 0) + 2)
  });

  // Its icon pointer, drawn: a built-in by its key, one of yours from the dashboard's icon entries (iconPointer.ts).
  const ownIconEntries = iconEntriesGetter();
  const drawn = $derived(drawnIcon(entry.icon, entryLists(ownIconEntries(), $config)));
  // A link tile set to No icon (icon "none") is text only: its name and description, centred, still opening
  // its address. A link tile that simply has no icon chosen keeps the plain icon (as in 3.1).
  const textOnly = $derived(!isNote && drawn.none === true);
  // Home/Away (per browser): the address this tile opens now, the same for every way of opening it.
  const openUrl = $derived(tileOpenUrl(entry, $awayMode));
  const usingAway = $derived($awayMode && hasAwayUrl(entry));
  // An address outside the allow-list (javascript:, data:, rdp: …; the server
  // refuses new ones, but stored data may predate that) is never opened.
  // The tile stays visible, says so in edit mode, and a click explains why.
  const urlProblem = $derived(isNote || isScript ? null : tileUrlProblem(openUrl));
  const urlProblemText = $derived(
    urlProblem === 'unsafe' ? 'Unsafe address: this tile will not open' : urlProblem === 'blank' ? 'No address: this tile will not open' : ''
  );

  // "Recently used" (per browser): the dashboard's recorder. Every way a tile opens (click, Enter,
  // arrow-key focus then Enter, search's show-and-open, the row itself) comes through handleClick.
  const recent = getContext<RecentContext | undefined>(RECENT_CONTEXT);

  function handleClick() {
    // Note tiles are inert — no URL to open.
    if (isNote) return;
    if (isScript) {
      if (!inEditor && dashboardId) void runSshScript(entry, dashboardId);
      return;
    }
    if (urlProblem) {
      if (!inEditor) toast.error(`"${entry.name}" didn't open: ${urlProblem === 'unsafe' ? "its address isn't a web, FTP, SSH or email address. Edit the tile and fix its address" : 'it has no address yet. Edit the tile and add one'}.`);
      return;
    }
    if (!inEditor) recent?.record(entry.id);

    // ssh:// goes to the computer's SSH app in place: no empty new tab, and
    // never into the iframe/popup modals (whatever mode is stored).
    if (isSshUrl(openUrl)) {
      if (isValidUrl(openUrl)) openSshInPlace(openUrl);
      return;
    }

    const openMode = entry.link?.openMode ?? 'newtab';
    switch (openMode) {
      case 'sametab':
        safeOpenUrl(openUrl, '_self');
        break;
      case 'iframe':
      case 'popup':
        // The dialogs show only http(s) addresses; anything else is refused here too.
        if (!safeFrameUrl(openUrl)) {
          toast.error(`"${entry.name}" didn't open: only web addresses (http:// or https://) can open ${openMode === 'iframe' ? 'inside HOPS' : 'from the Ask each time window'}. Edit the tile and set "When clicked, open" to In a new tab.`);
          break;
        }
        if (openMode === 'iframe') showIframeModal = true;
        else showPopupModal = true;
        break;
      default:
        // In a new tab, and a tile with no setting.
        safeOpenUrl(openUrl, '_blank');
        break;
    }
  }

  // The hover popup (one for tiles and folders): the name, the description, then the notes. Away, a
  // tile opening its away address says so, and that its status dot is still the server's check of the
  // home address (the server is at home; no Away status is faked).
  const hover = $derived(
    tileHoverContent(entry, {
      away: usingAway ? { url: openUrl, checkedAtHome: tileMayBeChecked(entry) } : undefined,
      urlProblem: urlProblem ? urlProblemText : undefined
    })
  );

  // Opacity fades the tile's BACKGROUND only (a separate layer, as in
  // FolderSurface); the text and the icon have their own; the status badge never fades.
  // All three are clamped to 0–1 before they reach a style.
  const bgOpacity = $derived(String(clamp01(entry.opacity, 0.95)));
  const textOpacity = $derived(String(clamp01(entry.textOpacity, 1)));
  const iconOpacity = $derived(String(clamp01(entry.iconOpacity, 1)));

  // The description is the tile's accessible description, shown or not: a Small tile with no room
  // for it still has it for screen readers (and in its hover popup).
  const descId = $props.id();

  // The popup's notes for screen readers too (the popup is hidden from them): the away address and an
  // address problem. In the editor the address problem is already a visible note on the tile.
  const srNotes = $derived(
    (hover.lines ?? []).filter((l) => !(inEditor && urlProblem && l === urlProblemText)).join('. ')
  );
  const notesId = $derived(`${descId}-notes`);
  const describedBy = $derived(
    [(!isNote || noteIcon) && entry.description && !(textOnly && !compact) ? descId : '', srNotes ? notesId : ''].filter(Boolean).join(' ') || undefined
  );

  // The text on a coloured tile: THE one rule (textColourOn; folders use the same Auto choice). No
  // colour, or one that can't be read, is the theme's surface and text; an unreadable one says so in
  // edit mode (never a silent guess). The fill is drawn in the rule's colour (text.fill: the stored one,
  // or moved so Auto's text reaches 4.5:1); the stored colour is never changed.
  // A sticky note or an index card with no colour of its own is drawn on its own paper (yellow, white): the
  // text follows that paper by the same rule.
  const text = $derived(textColourOn(isNote ? notePaperColour(noteShape, entry.color) : entry.color, entry.textColor));
  const coloured = $derived(!text.themed);
  // What is behind its icon (Task 115): its icon background, else its colour as drawn, else (none, or
  // see-through) the theme's. A built-in icon is drawn in its light or dark version to suit it.
  // A brand icon's own colour is shifted as far as it needs to stand out from it; a black, white or grey one gives way (A30-6).
  const iconSurface = $derived<IconSurface>({ color: coloured ? text.fill : null, opacity: Number(bgOpacity), iconBgColor: entry.iconBgColor, iconBgOpacity: Number(iconOpacity) });
  const iconOn = $derived(iconBackdrop(iconSurface, $themeBackdrop));

  // The size class follows the tile (a changed Size shows at once, no reload).
  const sizeClass = $derived(sizeOf(entry.size));
</script>

{#snippet runMarks()}
  {#if runLook}
    <!-- The run on the tile, over its icon: a spinning ring while it runs; at its end the ring closes with
         a tick (finished), or flashes red (failed). -->
    <span class="run-marks" data-testid="script-ring" data-look={runLook} aria-hidden="true">
      <svg class="run-ring" class:running={runLook === 'running'} class:failed={runLook === 'failed'} viewBox="0 0 100 100"
        focusable="false" data-testid={runLook === 'running' ? 'script-running' : undefined}>
        <circle bind:this={ringEl} cx="50" cy="50" r="45" pathLength="100" />
      </svg>
      {#if runLook === 'finished'}
        <span class="run-tick" bind:this={tickEl} data-testid="script-tick">
          <Icon icon="mdi:check" width="100%" />
        </span>
      {/if}
    </span>
  {/if}
{/snippet}

{#snippet tileIcon()}
  <!-- icon-backing exists on every tile so layout doesn't shift when the optional background is
       added/removed. It's only visually present (padding + rounding + bg) when entry.iconBgColor is set. -->
  <!-- The icon's opacity is on its backing (the same look), so a run's ring over the icon is never faded. -->
  <div class="icon">
    <div class="icon-backing" class:has-bg={entry.iconBgColor} style:background-color={entry.iconBgColor} style:opacity={iconOpacity}>
      {#if drawn.address}
        <img use:chosenIconOnError={drawn.address} src={iconSrc(drawn.address, iconOn)} alt="" />
      {:else}
        <ColoredIcon icon={drawn.name || 'mdi:application'} width="100%" behind={colourBehind(iconSurface)} plain={coloured ? text.text : null} />
      {/if}
    </div>
    {#if isScript}{@render runMarks()}{/if}
  </div>
{/snippet}

{#if chip}
  <button
    type="button"
    class="recent-chip"
    class:url-broken={!!urlProblem}
    onclick={handleClick}
    use:hoverCard={hover}
    aria-label={`Open ${entry.name}${usingAway ? ' (away address)' : ''}`}
    aria-describedby={describedBy}
  >
    {#if entry.description}
      <!-- Its description for screen readers, as the tile's (the hover popup is hidden from them). -->
      <span id={descId} class="sr-only">{entry.description}</span>
    {/if}
    {#if srNotes}
      <span id={notesId} class="sr-only">{srNotes}</span>
    {/if}
    {#if !drawn.none}
      <span class="chip-icon" aria-hidden="true">
        {#if drawn.address}
          <img use:chosenIconOnError={drawn.address} src={iconSrc(drawn.address, $themeBackdrop)} alt="" />
        {:else}
          <ColoredIcon icon={drawn.name || 'mdi:application'} width="20" />
        {/if}
      </span>
    {/if}
    <span class="title chip-name">{entry.name}</span>
    {#if tileMayBeChecked(entry)}
      <StatusIndicator entryId={entry.id} />
    {/if}
  </button>
{:else}
<div class="entry-container" class:sized={!!fit} style:height={fit ? '100%' : undefined}
  class:drooping={!!droop} style:transform={droop?.transform} data-note-droop={droop ? droop.angle : undefined}>
  <button
    bind:this={tileEl}
    class="entry {sizeClass}"
    data-item-face
    class:fill={!!fit}
    class:compact
    style:height={fit ? '100%' : undefined}
    style:min-height={fit ? '0px' : undefined}
    style:box-sizing={fit ? 'border-box' : undefined}
    style:overflow={fit ? (reachesAbove ? 'visible' : 'hidden') : undefined}
    class:custom-color={coloured}
    style:--tile-text={coloured ? text.text : undefined}
    class:selected={editorSelected === true}
    class:entry-note={isNote}
    class:note-with-icon={noteIcon && !wideNote}
    class:wide-note={wideNote}
    class:shaped-note={shaped}
    data-note-shape={isNote ? noteShape : undefined}
    style:padding={notePadding}
    style:--note-content-inset={contentInset}
    class:text-only={textOnly}
    class:url-broken={!!urlProblem}
    onclick={handleClick}
    use:hoverCard={hover}
    aria-label={inEditor || isNote
      ? entry.name
      : isScript
        ? scriptRunning
          ? `${entry.name}: running. Show its output`
          : refusedNote
            ? `${entry.name}: running, but its output can't be shown here now. ${refusedNote.message}`
            : `Run ${entry.name}${checkProblem ? " (HOPS couldn't check whether it is still running)" : ''}${lastRun === 'finished' ? '. Last run finished' : lastRun === 'failed' ? '. Last run failed' : ''}`
        : `Open ${entry.name}${usingAway ? ' (away address)' : ''}`}
    aria-pressed={inEditor ? editorSelected : undefined}
    aria-describedby={describedBy}
  >
    {#if srNotes}
      <span id={notesId} class="sr-only">{srNotes}</span>
    {/if}
    {#if shaped}
      <NoteShapeView shape={noteShape} paper={coloured ? (text.fill ?? undefined) : undefined} opacity={Number(bgOpacity)}
        widthPx={boxPx?.widthPx} heightPx={boxPx?.heightPx} measure
        onSize={(w, h) => (measuredBox = w > 0 && h > 0 ? { widthPx: w, heightPx: h } : null)}
        headPx={cardHead} linePx={bodyLinePx} firstLinePx={noteIcon && !wideNote ? undefined : cardFirstLine}
        pin={entry.note?.pin} pinColor={entry.note?.pinColor} pinMetal={entry.note?.pinMetal} tape={entry.note?.tape}
        tail={entry.note?.noteTail} pinAt={entry.note?.notePinAt} fold={entry.note?.noteFold} />
    {:else}
      <span class="entry-bg" aria-hidden="true" data-item-surface={coloured && text.fill ? text.fill : 'var(--bg-secondary)'} style:background-color={coloured ? text.fill : undefined} style:opacity={bgOpacity}></span>
    {/if}
    {#if inEditor && text.invalid}
      <span class="url-problem colour-problem" data-testid="tile-colour-unreadable" role="note">Its colour can't be read, so the theme colour shows. Pick a colour in Edit tile.</span>
    {/if}
    {#if isNote && wideNote}
      <!-- A wide note (Task 108): its heading (after its icon, if it has one) and all its body text across
           its width; its height follows its text (noteFit). Text that still overflows fades out (More…). -->
      <div class="note-text" class:overflowing={textOverflow} bind:this={noteTextEl} data-note-text>
        <div class="note-head">
          {#if noteIcon}
            <span class="note-icon" aria-hidden="true">{@render tileIcon()}</span>
          {/if}
          <div class="note-title" style:opacity={textOpacity}>{entry.name}</div>
        </div>
        {#if entry.description}
          <div class="note-body" style:opacity={textOpacity}>{entry.description}</div>
        {/if}
      </div>
    {:else if isNote && !noteIcon}
      <!-- Note tile: just the name as a heading + description as body
           text. No icon, no status badge, no click-to-open. Text that doesn't fit fades out (More…). -->
      <div class="note-text" class:overflowing={textOverflow} bind:this={noteTextEl} data-note-text>
        <div class="note-title" style:opacity={textOpacity}>{entry.name}</div>
        {#if entry.description && !compact}
          <div class="note-body" style:opacity={textOpacity}>{entry.description}</div>
        {/if}
      </div>
    {:else if isNote}
      <!-- A note with an icon (batch T) is drawn like a link tile: the name above, the icon in the middle
           and as much of the body text as fits below (the hover popup shows all of it). Still inert. -->
      <TileContent name={entry.name} size={sizeClass} description={entry.description || undefined} descriptionId={descId} {textOpacity}>
        {#snippet icon()}{@render tileIcon()}{/snippet}
      </TileContent>
    {:else}
      {#if textOnly}
        <!-- No icon (icon "none"): the name and description only, centred, as a note without an icon is. -->
        <div class="note-title" style:opacity={textOpacity}>{entry.name}</div>
        {#if entry.description && !compact}
          <div class="note-body" style:opacity={textOpacity}>{entry.description}</div>
        {:else if entry.description}
          <span id={descId} class="sr-only">{entry.description}</span>
        {/if}
      {:else}
        <!-- ONE rule for what's inside (TileContent): the name at the top, the icon a fixed share of the
             tile, the description under it without moving the icon. -->
        <TileContent name={entry.name} size={sizeClass} description={entry.description || undefined} descriptionId={descId} {textOpacity}
          cornerMark={(!isScript && tileMayBeChecked(entry)) || (isScript && !!dashboardId)}>
          {#snippet icon()}{@render tileIcon()}{/snippet}
        </TileContent>
      {/if}

      <!-- Status checks: a tile switched On (or holding a setting HOPS can't read, shown as
           such) asks the server, which applies the gates above it; an Off tile is never checked. -->
      {#if inEditor && urlProblem}
        <span class="url-problem" data-testid="tile-url-problem" role="note">{urlProblemText}</span>
      {/if}

      {#if !isScript && tileMayBeChecked(entry)}
        <StatusIndicator entryId={entry.id} showOff={inEditor} />
      {/if}
      {#if isScript && dashboardId}
        <!-- A remote script tile's dot: is its computer connected (the helper's live link, not a check)?
             In the editor too, as a link tile's status dot is. -->
        <ScriptComputerDot tile={entry} {dashboardId} {inEditor} />
      {/if}
      {#if checkProblem}
        <span class="check-badge" data-testid="script-check-failed" aria-hidden="true"
          title={`HOPS couldn't check whether this script is still running. ${checkProblem.message}`}>
          <Icon icon="mdi:help-circle-outline" width="100%" />
        </span>
      {/if}
      {#if refusedNote}
        <span class="check-badge" data-testid="script-output-refused" aria-hidden="true"
          title={`Running, but its output can't be shown here now. ${refusedNote.message}`}>
          <Icon icon="mdi:help-circle-outline" width="100%" />
        </span>
      {/if}
      {#if failedEdge}
        <span class="run-failed-edge" data-testid="script-failed" aria-hidden="true"></span>
      {/if}
      {#if textOnly}
        <!-- No icon: the run's ring sits in the middle of the tile. -->
        <span class="run-centre">{@render runMarks()}</span>
      {/if}
      {#if scriptRunning && runLook !== 'running'}
        <!-- Without motion, the running marker: a small badge where a status dot would be. -->
        <span class="run-badge" data-testid="script-running" title="Running" aria-hidden="true">
          <Icon icon="mdi:loading" width="100%" />
        </span>
      {/if}
    {/if}
  </button>
  {#if noteOverflow}
    <!-- The safety net (Task 108 fix round 1): a note's text is never cut unseen. Its text fades out at the
         bottom, and More… shows all of it (outside the tile's own button: a button can't hold another). In both
         modes, in the same place (Task 194, R9); in edit mode its click only shows the text (moreOwnEvents). -->
    <span class="note-more" data-note-more use:moreOwnEvents style:right={moreInset.right} style:bottom={moreInset.bottom}>
      <!-- On a Small note just "…" (owner, 2026-12-02: "Compact '…' button"), so it stays inside the note's own box;
           its label, also its title, says what it does. -->
      <Button variant="secondary" size="small"
        aria-label={`More of "${entry.name}": show all of its text`} title={`More of "${entry.name}": show all of its text`}
        data-testid="note-more">{sizeClass === 'small' ? '…' : 'More…'}</Button>
    </span>
  {/if}
</div>
{/if}

{#if showNoteText}
  <!-- An information dialog: the note's whole text, closed with its × (UI rulebook 29, 30). -->
  <Modal id="note-text-{entry.id}" title={entry.name || 'Note'} titleIcon="mdi:note-text-outline" size="small" onClose={() => (showNoteText = false)}>
    {#if entry.description}
      <p class="note-full" data-testid="note-full-text">{entry.description}</p>
    {:else}
      <p class="note-full">This note has no more text than its heading.</p>
    {/if}
  </Modal>
{/if}

{#if showIframeModal}
  <!-- Open in a new tab (its "Blank?" line): the tile's own address, as its In a new tab setting opens it. -->
  <IframeModal url={openUrl} title={entry.name} onClose={() => showIframeModal = false}
    onNewTab={() => { showIframeModal = false; safeOpenUrl(openUrl, '_blank'); }} />
{/if}

{#if showPopupModal}
  <PopupModal url={openUrl} title={entry.name} onClose={() => showPopupModal = false} />
{/if}

<style>
  /* Recently used chip: 40px tall (the phone tap target), one line, the name truncated. Theme
     tokens only: --text-primary on --bg-secondary is the same pair every dialog uses (>= 4.5:1). */
  .recent-chip {
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
    flex: 0 0 auto;
    height: 40px;
    min-width: 40px;
    max-width: 12rem;
    padding: 0 0.6rem;
    border: 1px solid var(--border);
    border-radius: 0.5rem;
    background: var(--bg-secondary);
    color: var(--text-primary);
    font-size: var(--font-small);
    cursor: pointer;
  }
  .recent-chip:hover,
  .recent-chip:focus-visible {
    background: var(--bg-tertiary);
  }
  /* The two tones of a tile's ring, as the strip lies over the dashboard's background. */
  .recent-chip:focus-visible {
    outline: 2px solid var(--ring-over);
    outline-offset: 2px;
    box-shadow: 0 0 0 4px var(--ring-under);
  }
  .recent-chip.url-broken {
    border-style: dashed;
  }
  .chip-icon {
    display: inline-flex;
    flex: 0 0 20px;
    width: 20px;
    height: 20px;
  }
  .chip-icon img {
    width: 20px;
    height: 20px;
    object-fit: contain;
  }
  .chip-name {
    font-weight: 600;
    line-height: 1.2;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .recent-chip :global(.status-badge) {
    position: static;
    flex: 0 0 auto;
  }
  .url-problem {
    position: absolute;
    left: 0.25rem;
    right: 0.25rem;
    bottom: 0.25rem;
    padding: 0.125rem 0.25rem;
    border-radius: 0.25rem;
    background: var(--danger-solid);
    color: #fff;
    font-size: var(--font-tiny);
    line-height: 1.2;
    text-align: center;
    z-index: 2;
  }
  /* An unreadable colour's note sits at the top, so it never covers an address note. */
  .colour-problem {
    top: 0.25rem;
    bottom: auto;
  }

  .entry.url-broken {
    outline: 2px dashed var(--danger-solid);
    outline-offset: -2px;
  }

  .entry-container {
    position: relative;
    width: 100%;
    height: 100%;
  }
  /* A drooping Pinned note (Task 139): turned about its pin by its inline transform, from its top-left corner, the same
     in view and edit mode (Task 194). Never animated (nothing moves when editing starts or stops, with or without
     reduced motion). */
  .entry-container.drooping {
    transform-origin: 0 0;
    transition: none;
  }
  /* Task 194: a ticked drooping note shows its selection only by the cell's ring on the tile's own box (ContainerView
     .cell.selected::after), never by a second, turned edge on the note. */
  .entry-container.drooping .entry.selected {
    border-color: transparent;
    box-shadow: none;
  }

  .entry {
    display: flex;
    flex-direction: column;
    align-items: center;
    /* Name, icon and description kept together as one group, centred in the tile. */
    justify-content: center;
    gap: 0.5rem;
    padding: 1rem 1.5rem;
    /* The background is drawn by .entry-bg (its own opacity), never by the tile itself. */
    background: transparent;
    isolation: isolate;
    border: 1px solid var(--border);
    border-radius: 0.75rem;
    cursor: pointer;
    transition: all 0.2s;
    text-decoration: none;
    color: var(--text-primary);
    position: relative;
    min-height: 120px;
    width: 100%;
  }

  /* The tile's background layer: behind the content, inside the tile's own stacking
     context (isolation), so its opacity never fades the text, icon or status badge. */
  .entry-bg {
    position: absolute;
    inset: 0;
    z-index: -1;
    border-radius: inherit;
    background-color: var(--bg-secondary);
    pointer-events: none;
    transition: background-color 0.2s;
  }

  .entry:hover .entry-bg {
    background-color: var(--bg-tertiary);
  }

  .entry:hover {
    border-color: var(--accent-solid);
    transform: translateY(-2px);
    box-shadow: 0 4px 12px var(--shadow);
  }

  /* Keyboard focus ring — visible only for keyboard navigation (focus-visible),
     not after a click. Two tones (app.css --ring-*) so it stands out on any background. */
  .entry:focus-visible,
  .entry.selected:focus-visible {
    outline: 2px solid var(--ring-over);
    outline-offset: 1px;
    box-shadow: 0 0 0 5px var(--ring-under);
  }

  /* Note tiles: text-only, no hover lift (they don't open anything), and a
     left-aligned layout that reads more like a panel of text than a tile. */
  .entry-note {
    cursor: default;
    align-items: flex-start;
    justify-content: flex-start;
    text-align: left;
    padding: 1rem 1.25rem;
  }

  .entry-note:hover .entry-bg {
    background-color: var(--bg-secondary);
  }

  .entry-note:hover {
    /* Suppress the link-tile hover effect entirely. */
    border-color: var(--border);
    transform: none;
    box-shadow: none;
  }

  /* A Rounded note (stored as `plain`, Task 134) is drawn exactly as a Rounded folder (Folder.svelte's
     .folder): the shared --rounded-radius corner and a 1px var(--border) edge, coloured or not, which
     doesn't change on hover (the folder's doesn't). A selected note's ring still follows .entry.selected. */
  .entry-note:not(.shaped-note) {
    border-radius: var(--rounded-radius);
  }
  .entry.entry-note:not(.shaped-note):not(.selected),
  .entry.custom-color.entry-note:not(.shaped-note):not(.selected),
  .entry.custom-color.entry-note:not(.shaped-note):not(.selected):hover {
    border-color: var(--border);
  }
  .entry.custom-color.entry-note:not(.shaped-note):hover {
    filter: none;
  }
  /* A shaped note (Task 108): NoteShape draws its paper and edge, so the tile's own edge is hidden. The
     focus ring and the editor's selection ring still follow the tile's box. */
  .entry-note.shaped-note,
  .entry-note.shaped-note:hover,
  .entry.custom-color.entry-note.shaped-note {
    border-color: transparent;
  }
  /* Task 137: a paper note (Sticky, Pinned, Taped, Index card) draws its paper with the Rounded corner
     (noteShapePaths NOTE_PAPER_RADIUS_PX, the twin of --rounded-radius), so its box takes the same corner: the
     selection ring and the focus ring round a ticked or focused paper note follow the paper, never square nor
     rounder. Speech and Thought bubbles keep the tile's own. */
  .entry-note.shaped-note:is([data-note-shape='sticky'], [data-note-shape='pinned'], [data-note-shape='taped'], [data-note-shape='index-card']) {
    border-radius: var(--rounded-radius);
  }
  /* A square shaped note with an icon: its content keeps inside the shape's room. */
  .entry-note.note-with-icon.shaped-note :global(.tc-box) {
    inset: var(--note-content-inset, 0);
  }
  /* A note's text (heading and body): it takes the tile's room; text that doesn't fit fades out at the
     bottom (the safety net, with More…), never a hard cut. */
  .note-text {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: inherit;
    width: 100%;
    flex: 1 1 auto;
    min-height: 0;
    overflow: hidden;
  }
  .note-text.overflowing {
    -webkit-mask-image: linear-gradient(to bottom, #000 calc(100% - 2.5em), transparent);
    mask-image: linear-gradient(to bottom, #000 calc(100% - 2.5em), transparent);
  }
  .note-more {
    position: absolute;
    z-index: 2;
  }
  .note-full {
    margin: 0;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  /* A wide note's text is a fixed size on the grid (noteFit.NOTE_BASE_PX × NOTE_TEXT), as every tile's text
     is: the text-size buttons don't change it there, so the height counted for it fits every viewer. On a
     phone it follows the text-size buttons (--tile-text-scale), and the phone counts its rows at that size. */
  .entry.wide-note {
    --nk: var(--tile-text-scale, 1);
    gap: calc(8px * var(--nk));
  }
  .entry.wide-note .note-title {
    font-size: calc(16.8px * var(--nk));
  }
  .entry.wide-note .note-body {
    font-size: calc(14px * var(--nk));
    margin-top: calc(6.4px * var(--nk));
  }
  .entry.wide-note .note-head {
    gap: calc(8px * var(--nk));
  }
  .entry.wide-note .note-icon {
    flex-basis: calc(28px * var(--nk));
    width: calc(28px * var(--nk));
    height: calc(28px * var(--nk));
  }
  /* A wide note: the heading (after its icon) and the body across its width, from the top. */
  .entry.wide-note {
    justify-content: flex-start;
  }
  .note-head {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    width: 100%;
    min-width: 0;
  }
  .note-icon {
    flex: 0 0 1.75rem;
    width: 1.75rem;
    height: 1.75rem;
    display: flex;
  }
  .entry.wide-note .note-title,
  .entry.wide-note .note-body {
    min-width: 0;
    max-width: 100%;
    overflow-wrap: anywhere;
  }
  /* A note with an icon lays out like a link tile (TileContent positions everything). */
  .entry-note.note-with-icon {
    align-items: center;
    justify-content: center;
    text-align: center;
    padding: 0;
  }
  .entry.fill.entry-note.note-with-icon {
    padding: 0;
  }

  .note-title {
    font-weight: 700;
    font-size: 1.05rem;
    color: var(--text-primary);
    line-height: 1.3;
  }

  .note-body {
    margin-top: 0.4rem;
    font-size: var(--font-small);
    color: var(--text-secondary);
    line-height: 1.45;
    white-space: pre-wrap;
    word-break: break-word;
  }

  /* What's inside a link tile is TileContent's (one rule at every size; the dashboard's Tile content
     size scales it). These style only the icon in its square: it fills the square, a badge included. */
  /* A square as tall as the icon's box (at Small the box is the full width; the icon stays square). */
  .icon {
    height: 100%;
    aspect-ratio: 1;
    max-width: 100%;
    display: flex;
    align-items: center;
    justify-content: center;
    color: var(--accent-text);
  }

  /* Wrapper around the icon graphic. Invisible by default — only takes on
     padding + rounded corners + a background when the user has set
     iconBgColor (giving a "logo badge" look that rescues dark logos on
     dark tiles). The badge is the icon's square, so it never needs more room. */
  .icon-backing {
    width: 100%;
    height: 100%;
    box-sizing: border-box;
    display: flex;
    align-items: center;
    justify-content: center;
  }

  .icon-backing.has-bg {
    padding: 8%;
    border-radius: 12%;
  }

  .icon img,
  .icon :global(svg) {
    width: 100%;
    height: 100%;
    object-fit: contain;
  }

  /* A tile no layout cell sizes (no `fit`; phones draw cells too since 3.2) keeps the v2 outer sizes as its
     minimum. A link tile's content is positioned in it, so the tile needs no padding of its own. */
  .small {
    min-height: 100px;
  }
  .smallplus {
    min-height: 110px;
  }
  .medium {
    min-height: 120px;
  }
  .mediumplus {
    min-height: 140px;
  }
  .large {
    min-height: 160px;
  }
  .entry:not(.entry-note) {
    padding: 0;
  }
  /* A link tile with No icon: its name and description centred, with room around them. */
  .entry.text-only {
    flex-direction: column;
    align-items: center;
    justify-content: center;
    text-align: center;
    padding: 0.75rem 1rem;
  }
  .entry.fill.text-only {
    padding: max(3px, 5cqmin);
  }

  /* Layout renderer fit: the cell sets the tile's size (inline height and min-height). A note's
     text scales with the tile (a size container: 1cqmin is 1% of its shorter side). */
  .entry-container.sized {
    container: tile / size;
  }
  /* The badge geometry of both corner dots (StatusIndicator, ScriptComputerDot) and the room the name
     leaves them (TileContent): from the tile's size. Small and Small+ get the smaller badge. */
  .entry {
    --dot-inset: 0.375rem;
    --dot-box: 20px;
  }
  /* Small and Small+ by size class, not by pixels: a cell scales with the window. */
  .entry.small,
  .entry.smallplus {
    --dot-inset: 2px;
    --dot-box: 14px;
  }
  .entry.fill.entry-note {
    padding: max(3px, 5cqmin);
  }
  /* A note has no icon, so its title has the whole Small (or Small+) tile: three lines at the name's size.
     A wide note's text is its own (noteFit counts it at its fixed size). */
  .entry.fill.small:not(.wide-note) .note-title,
  .entry.fill.smallplus:not(.wide-note) .note-title {
    font-size: max(12px, 9cqmin);
    line-height: 1.1;
    overflow: hidden;
    overflow-wrap: anywhere;
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 3;
    line-clamp: 3;
  }

  .entry.selected {
    border-color: var(--accent-solid); /* never --accent: a gradient preset is not a colour */
    box-shadow: 0 0 0 2px color-mix(in srgb, var(--accent-solid) 30%, transparent);
  }

  /* A coloured tile: its text (and an icon drawn in the text colour) is --tile-text, set from the
     one text-colour rule (textColourOn): white or black, never a fixed white. */
  .entry.custom-color {
    color: var(--tile-text);
    border-color: rgba(255, 255, 255, 0.2);
  }

  .entry.custom-color :global(.title),
  .entry.custom-color :global(.subtitle),
  .entry.custom-color .note-title,
  .entry.custom-color .note-body {
    color: var(--tile-text);
  }

  .entry.custom-color .icon {
    color: var(--tile-text);
  }

  /* The running marker of a remote script tile: a small spinning badge in the status dot's corner. */
  .run-badge {
    position: absolute;
    top: 0.375rem;
    right: 0.375rem;
    width: 1.25rem;
    height: 1.25rem;
    padding: 2px;
    border-radius: 50%;
    background: rgba(0, 0, 0, 0.45);
    color: #fff;
    display: flex;
    z-index: 2;
    animation: run-badge-spin 1s linear infinite;
  }
  /* The run on the tile (flourish 12): a ring over the icon, a little larger than it, drawn only while
     motion is allowed. Running: it spins. Finished: it closes and fades with a tick over the icon (the end
     flourish, Web Animations). Failed: it flashes red and the tile shakes. */
  .icon {
    position: relative;
  }
  /* Over the icon, a little larger than it. */
  .run-marks {
    position: absolute;
    inset: -14%;
    pointer-events: none;
    z-index: 2;
    display: flex;
    align-items: center;
    justify-content: center;
  }
  .run-centre {
    position: absolute;
    top: 50%;
    left: 50%;
    width: 4.5rem;
    height: 4.5rem;
    margin: -2.25rem 0 0 -2.25rem;
    pointer-events: none;
    z-index: 2;
  }
  .run-ring {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    overflow: visible;
  }
  .run-ring circle {
    fill: none;
    stroke: var(--accent-solid);
    stroke-width: 6;
    stroke-linecap: round;
    stroke-dasharray: 30 70;
  }
  .run-ring.running {
    animation: run-ring-spin 1.2s linear infinite;
  }
  .run-ring.failed circle {
    stroke: var(--color-error);
    stroke-dasharray: 100 0;
    opacity: 0;
  }
  @keyframes run-ring-spin {
    to {
      transform: rotate(360deg);
    }
  }
  /* A failed last run: a still red edge (state, not motion), until the next run starts. */
  .run-failed-edge {
    position: absolute;
    inset: 0;
    border-radius: inherit;
    border: 2px solid var(--color-error);
    pointer-events: none;
    z-index: 1;
  }
  /* The finished tick, over the icon at the ring's size; hidden but for its flourish. */
  .run-tick {
    position: absolute;
    inset: 12%;
    padding: 10%;
    box-sizing: border-box;
    border-radius: 50%;
    border: 2px solid var(--color-success);
    background: var(--bg-secondary);
    color: var(--color-success-text);
    display: flex;
    opacity: 0;
    pointer-events: none;
    z-index: 2;
  }
  /* The quiet "couldn't check" marker: same corner, no motion. */
  .check-badge {
    position: absolute;
    top: 0.375rem;
    right: 0.375rem;
    width: 1.25rem;
    height: 1.25rem;
    padding: 2px;
    border-radius: 50%;
    background: rgba(0, 0, 0, 0.45);
    color: #fde68a;
    display: flex;
    z-index: 2;
  }
  @keyframes run-badge-spin {
    to {
      transform: rotate(360deg);
    }
  }

  .entry.custom-color:hover {
    filter: brightness(1.1);
    border-color: rgba(255, 255, 255, 0.4);
  }

</style>
