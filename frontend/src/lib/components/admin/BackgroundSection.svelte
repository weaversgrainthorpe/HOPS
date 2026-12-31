<script lang="ts" module>
  import { BACKGROUND_FITS, type BackgroundFit } from '#lib/generated/lists.ts';
  /** Each picture fit's button, in the server's order (store.BackgroundFits). */
  const FIT_LOOKS: Record<BackgroundFit, { icon: string; label: string }> = {
    cover: { icon: 'mdi:arrow-expand-all', label: 'Cover' },
    contain: { icon: 'mdi:fit-to-screen', label: 'Contain' },
    fill: { icon: 'mdi:arrow-expand', label: 'Fill' }
  };
  /** Per-level wording. The dialog title lives here; the on/off wording is in the markup. */
  export const LEVEL_TEXT = {
    dashboard: { title: 'Dashboard background' },
    tab: { title: 'Tab background' },
    folder: { title: 'Folder background' }
  } as const;
</script>

<script lang="ts">
  import { countWords, formatCount } from '#lib/utils/formatCount.ts';
  /**
   * The background picker's form: own or not, type, fit, opacity, overlay, slideshow and
   * the image gallery. It holds the background as the server sends it (phase 3.2b step 13): absent = use what's
   * behind; a picture is a pointer (backgroundPointer.ts), drawn from its address. Hosted by BackgroundConfigModal (tab and folder levels) and by the dashboard
   * dialog's Background section; the host reads the result with `build()`.
   */
  import type { Background } from '#lib/types/index.ts';
  import ManageLink from '#lib/components/shared/ManageLink.svelte';
  import { presetUrl } from '#lib/utils/presetUrl.ts';
  import PictureList from './PictureList.svelte';
  import type { PictureEntry, PictureRow } from '#lib/generated/wire.ts';
  import Button from '#lib/components/shared/Button.svelte';
  import EmptyState from '#lib/components/shared/EmptyState.svelte';
  import Icon from '@iconify/svelte';
  import { BACKGROUND_PRESETS } from '#lib/generated/backgrounds.ts';
  import ColorPicker from './ColorPicker.svelte';
  import OpacitySlider from './OpacitySlider.svelte';
  import { BACKGROUND_HINTS } from '#lib/components/background/backgroundCapabilities.ts';
  import AmountField from '#lib/components/shared/AmountField.svelte';
  import { amountProblem, unitText } from '#lib/settings/units.ts';
  import { flushSync, untrack } from 'svelte';
  import { isSafeBackgroundUrl, cssUrl } from '#lib/components/background/backgroundUrl.ts';
  import { isKnownTransition, isTransitionAlias, randomTransition, slideshowTransition, type TransitionName } from '#lib/components/background/backgroundTransitions.ts';
  import { config } from '#lib/stores/config.ts';
  import { backgroundEntriesGetter, pictureAddress, pictureEntryLists } from '#lib/backgrounds/backgroundPointer.ts';
  import {
    slideshowInterval as clampInterval,
    slideshowTransitionDuration as clampDuration,
    INTERVAL_MIN,
    INTERVAL_MAX,
    DURATION_MIN,
    DURATION_MAX,
    DURATION_DEFAULT
  } from '#lib/components/background/backgroundTiming.ts';
  import {
    backgroundCapabilities,
    type BackgroundContext,
    type PictureType
  } from '#lib/components/background/backgroundCapabilities.ts';

  interface Props {
    background?: Background;
    /** Which level this picker edits. What it offers there comes from backgroundCapabilities. */
    level: 'dashboard' | 'tab' | 'folder';
    /**
     * Runtime conditions the capability table reads, from the host: the dashboard's
     * "Animated folder backgrounds" and this device's reduced-motion preference.
     */
    runtime: BackgroundContext;
    /** Opens the dashboard's settings (the folder-animations note's link). Without it the link is not offered. */
    onOpenDashboardSettings?: () => void;
    /** The picture list's "Manage your backgrounds…" link (default on). Off where the host shows its own. */
    manageLink?: boolean;
    /** Out: whether the picture list (and its Category drop-down) is shown, so a host showing its own
     *  manage line shows it only where there are categories (Task 5.A8c, S7). */
    listShown?: boolean;
  }

  let { background, level, runtime, onOpenDashboardSettings, manageLink = true, listShown = $bindable(false) }: Props = $props();

  /** The slideshow limit the server's document rules enforce. */
  const MAX_IMAGES = 200;
  /*
   * Everything this dialog shows comes from the one capability table: no level checks
   * below. `caps` (after the form state it reads) follows the context and the form live; `openCaps`
   * is the table at open, for the level-only rows the form's initial state is built from.
   */
  // svelte-ignore state_referenced_locally
  const openCaps = backgroundCapabilities(level, runtime);
  const TYPE_BUTTONS: Record<PictureType, { icon: string; label: string }> = {
    none: { icon: 'mdi:close-circle-outline', label: 'None' },
    color: { icon: 'mdi:palette', label: 'Colour' },
    image: { icon: 'mdi:image', label: 'Image' },
    slideshow: { icon: 'mdi:view-carousel', label: 'Slideshow' }
  };
  /** The level picks a picture or shows what's behind (folders); its picture controls follow that choice. */
  // svelte-ignore state_referenced_locally
  const pictureOrBehind = openCaps.inherit.kind === 'picture-or-behind';
  /** Folder level: no picture of its own (what's behind shows), or its own picture. */
  // svelte-ignore state_referenced_locally
  let folderChoice = $state<'behind' | 'picture'>(
    background?.kind === 'picture' || background?.kind === 'slideshow' ? 'picture' : 'behind'
  );

  function chooseFolder(c: 'behind' | 'picture') {
    folderChoice = c;
    if (c === 'behind') {
      inheritOn = true;
    } else {
      inheritOn = false;
      if (!keptPicture) backgroundType = 'image';
    }
  }

  const clamp01 = (n: unknown, d: number) =>
    typeof n === 'number' && Number.isFinite(n) ? Math.min(1, Math.max(0, n)) : d;

  // No background of its own: what's behind shows (absent; phase 3.2b step 13: nothing is kept while it is so).
  // svelte-ignore state_referenced_locally
  let inheritOn = $state(!background?.kind);
  /** It had a background of its own when the dialog opened: choosing what's behind removes it (said before Save). */
  // svelte-ignore state_referenced_locally
  const hadOwn = !!background?.kind;
  // One show-through opacity per level (call 2), 0–1, default 1.
  // svelte-ignore state_referenced_locally
  // Absent (undefined) = the default, 1: Reset sets it absent (decision 5, phase 3.2b step 14).
  let surfaceOpacity = $state<number | undefined>(background?.opacity === undefined ? undefined : clamp01(background.opacity, 1));
  /** The table, live: the runtime context and the form's own state (see-through as the slider moves). */
  const caps = $derived(
    backgroundCapabilities(level, runtime, { seeThrough: clamp01(Number(surfaceOpacity), 1) < 1 })
  );

  // Form state initialized from props (intentionally captures initial values)
  // svelte-ignore state_referenced_locally
  let backgroundType = $state<'none' | 'color' | 'image' | 'slideshow'>(
    background?.kind === 'colour' ? 'color' : background?.kind === 'picture' ? 'image' : background?.kind === 'slideshow' ? 'slideshow' : 'none'
  );
  /** The picture controls: only while the level has a background of its own (nothing is kept otherwise). */
  const showPictureControls = $derived(pictureOrBehind ? folderChoice === 'picture' : !inheritOn);
  $effect(() => {
    listShown = showPictureControls && (backgroundType === 'image' || backgroundType === 'slideshow');
  });
  const keptPicture = $derived(backgroundType === 'image' || backgroundType === 'slideshow');
  // svelte-ignore state_referenced_locally
  let backgroundFit = $state<BackgroundFit>(
    (background?.fit as BackgroundFit | undefined) || 'cover'
  );
  // svelte-ignore state_referenced_locally
  let colorValue = $state(background?.kind === 'colour' ? background.color || '#1e293b' : '#1e293b');
  /** The colour stored before the dialog opened (null when the background wasn't a colour). */
  // svelte-ignore state_referenced_locally
  const storedColour: string | null = background?.kind === 'colour' && background.color ? background.color : null;
  // The pictures, as pointers (a built-in's key, "preset:<file>", or "yours:<id>").
  // svelte-ignore state_referenced_locally
  let singleImageUrl = $state(background?.kind === 'picture' ? background.picture || '' : '');
  // svelte-ignore state_referenced_locally
  let slideshowImages = $state<string[]>(
    background?.kind === 'slideshow' && background.images ? [...background.images] : []
  );
  /** Where each picture is drawn from: a built-in by its key, one of yours from the dashboard's entries. */
  const ownEntries = backgroundEntriesGetter();
  // The rows picked here (their entries, as the server sent them), drawn before the draft's and the stored ones.
  let pickedEntries = $state<PictureEntry[]>([]);
  const pictureLists = $derived([pickedEntries, ...pictureEntryLists(ownEntries(), $config)]);
  const addr = (p: string) => pictureAddress(p, pictureLists);
  // svelte-ignore state_referenced_locally
  let intervalText = $state(String(clampInterval(background?.interval)));
  // Typed as text (AmountField): an amount outside INTERVAL_MIN–INTERVAL_MAX is refused, never clamped.
  const slideshowInterval = $derived(Number(intervalText));
  const intervalProblem = $derived(amountProblem(intervalText, { min: INTERVAL_MIN, max: INTERVAL_MAX, unit: 'seconds' }));
  // svelte-ignore state_referenced_locally
  let transitionEffect = $state<TransitionName>(slideshowTransition(background?.transition));
  // A stored name HOPS can't draw is shown as Crossfade and saved that way — and the picker says so.
  // svelte-ignore state_referenced_locally
  const transitionNormalised =
    background?.kind === 'slideshow' && !isKnownTransition(background.transition) ? String(background.transition) : null;
  // An old name HOPS itself stored (3.0.0's Sample stored "fade") is shown as the effect it stands for
  // and saved under its current name, with no note: it isn't unknown.
  // svelte-ignore state_referenced_locally
  const transitionRenamed = background?.kind === 'slideshow' && isTransitionAlias(background.transition);

  let currentRandomTransition = $state(randomTransition());
  // Resolves 'random' to a concrete transition for the preview render.
  // Without this the preview was applying class transition-random, which
  // has no CSS rule, so nothing animated.
  let effectiveTransition = $derived(transitionEffect === 'random' ? currentRandomTransition : transitionEffect);
  // svelte-ignore state_referenced_locally
  // Absent = the default (DURATION_DEFAULT): its Reset sets it absent (decision 5).
  let transitionDuration = $state<number | undefined>(
    background?.transitionDuration === undefined ? undefined : clampDuration(background.transitionDuration)
  );
  // A stored timing outside the bounds is shown clamped and saved clamped — and the
  // picker says so (never a silent change).
  // A stored timing HOPS can't read as a number (text, 0, missing) is not "too fast" or "too slow":
  // it is said as unusable (Task 106 fix round 1, M1).
  const usableTiming = (v: unknown) => typeof v === 'number' && Number.isFinite(v) && v !== 0;
  // svelte-ignore state_referenced_locally
  const intervalUsable = usableTiming(background?.interval);
  // svelte-ignore state_referenced_locally
  const durationUsable = usableTiming(background?.transitionDuration);
  // svelte-ignore state_referenced_locally
  const intervalNormalised =
    background?.kind === 'slideshow' && background.interval !== undefined && background.interval !== clampInterval(background.interval)
      ? String(background.interval) : null;
  // svelte-ignore state_referenced_locally
  const durationNormalised =
    background?.kind === 'slideshow' && background.transitionDuration !== undefined && background.transitionDuration !== transitionDuration
      ? String(background.transitionDuration) : null;
  // svelte-ignore state_referenced_locally
  // Absent = the defaults (0.7 and 10); Reset sets them absent (decision 5).
  let overlayOpacity = $state<number | undefined>(background?.overlayOpacity);
  // svelte-ignore state_referenced_locally
  let overlayBlur = $state<number | undefined>(background?.overlayBlur);

  // Exact round trip: Save starts from the stored background (unknown keys and
  // fields the current type doesn't use are kept) and writes only what the form
  // changed — so opening and saving without a change gives back an equal object.
  // svelte-ignore state_referenced_locally
  const stored: Readonly<Background> = background ? JSON.parse(JSON.stringify(background)) : { kind: '' };
  // Read once, on open (untrack: a snapshot, not a dependency).
  const initial = untrack(() => ({
    type: backgroundType,
    fit: backgroundFit,
    opacity: surfaceOpacity,
    color: colorValue,
    image: singleImageUrl,
    images: [...slideshowImages],
    interval: slideshowInterval,
    transition: transitionEffect,
    transitionDuration,
    overlayOpacity,
    overlayBlur
  }));
  /** Saved slides this HOPS can't draw (a picture whose file is gone): shown, never re-saved silently. */
  const unsafeImages = $derived(slideshowImages.filter((p) => !isSafeBackgroundUrl(addr(p))));
  // Visible problems (no silent failures): a stored picture that can't be used. (A refused Save is the
  // host's to show: build() returns it.)
  // Any background below can be chosen instead: a built-in one, one of yours, an upload or From address.
  const URL_RULE = 'This background is no longer in HOPS. Choose another below.';
  const singleUrlBad = $derived(singleImageUrl.trim() !== '' && !isSafeBackgroundUrl(addr(singleImageUrl.trim())));

  // Animation preview state
  let previewIndex = $state(0);
  let previewLayer1Visible = $state(true);
  let previewLayer1Image = $state('');
  let previewLayer2Image = $state('');
  let previewIntervalId: ReturnType<typeof setInterval> | undefined;
  let previewLayer1KenBurns = $state(0);
  let previewLayer2KenBurns = $state(1);
  // For curtain effect - track the previous image for the splitting overlay
  let curtainPreviousImage = $state('');
  /** Curtain's halves, or Fade black's black, are over the preview for the time of a change (as in BackgroundLayer). */
  let coverShown = $state(false);
  /** Random's new effect is being laid out at rest (BackgroundLayer's swapTo). */
  let settling = $state(false);
  let previewEl = $state<HTMLElement | null>(null);

  // The picture list (Settings › Backgrounds' own, in choose mode).
  let pictureList = $state<PictureList | null>(null);
  /** A picture's name, when HOPS knows one (the list, a built-in, its entry): '' otherwise, never its pointer. */
  function knownName(pointer: string): string {
    const n = pictureName(pointer);
    return n === MISSING_NAME ? '' : n;
  }
  const MISSING_NAME = 'a background that is no longer in HOPS';
  /** A picture's name for the Chosen line: yours or a built-in one, else its entry's; never its pointer. */
  let pickedNames = $state<Record<string, string>>({});
  function pictureName(pointer: string): string {
    const url = addr(pointer);
    return pickedNames[pointer] ?? BACKGROUND_PRESETS.find((p) => p.url === url)?.name
      ?? pictureLists.flatMap((l) => l ?? []).find((e) => e.ref === pointer)?.name ?? MISSING_NAME;
  }

  /** After the shared delete: drop it from this background's choices. */
  function imageDeleted({ entry: { ref } }: PictureRow) {
    slideshowImages = slideshowImages.filter((p) => p !== ref);
    if (singleImageUrl === ref) {
      singleImageUrl = '';
    }
  }

  /**
   * The list's choice: its row's pointer, and its entry (as the server sent it) so this section draws it at once.
   * The draft gets the entry only when the dialog that holds this section applies it (build's `entries`): a
   * Cancel leaves the draft as it was (tenet 5).
   */
  function handleToggleImage(row: PictureRow) {
    const pointer = row.entry.ref;
    pickedEntries = [...pickedEntries.filter((e) => e.ref !== pointer), row.entry];
    pickedNames = { ...pickedNames, [pointer]: row.name };
    if (backgroundType === 'slideshow') {
      // Toggle: add if not present, remove if present
      if (slideshowImages.includes(pointer)) {
        slideshowImages = slideshowImages.filter((p) => p !== pointer);
      } else {
        slideshowImages = [...slideshowImages, pointer];
      }
    } else if (backgroundType === 'image') {
      singleImageUrl = pointer;
    }
  }

  function handleRemoveFromSlideshow(index: number) {
    slideshowImages = slideshowImages.filter((_, i) => i !== index);
  }

  /** The picture the form describes (undefined for None), or a reason it can't be saved. */
  function buildPicture(): { bg?: Background; problem?: string } {
    if (backgroundType === 'none') return {};
    const out: Background = { ...stored };
    const typeChanged = backgroundType !== initial.type;
    // The form owns a field when the user changed it, or when the type changed (then every
    // field the new type uses comes from the form). Fields the type doesn't use are kept.
    const owns = (changed: boolean) => typeChanged || changed;
    out.kind = backgroundType === 'color' ? 'colour' : backgroundType === 'image' ? 'picture' : 'slideshow';
    // A colour has no fit (review 3 #2); Cover is the default, so it is written absent (decision 5).
    if (backgroundType !== 'color' && owns(backgroundFit !== initial.fit)) {
      if (backgroundFit === 'cover') delete out.fit;
      else out.fit = backgroundFit;
    }
    // Reset (absent) removes it; otherwise it is written when the user moved it, or when the stored value needed
    // clamping.
    if (surfaceOpacity === undefined) delete out.opacity;
    else if (surfaceOpacity !== initial.opacity || stored.opacity !== surfaceOpacity) out.opacity = surfaceOpacity;

    if (backgroundType === 'color') {
      if (owns(colorValue !== initial.color)) out.color = colorValue;
    } else if (backgroundType === 'image') {
      const url = singleImageUrl.trim();
      if (!url) return { problem: 'Choose a background: click Choose on one below.' };
      if (!isSafeBackgroundUrl(addr(url))) return { problem: URL_RULE };
      if (owns(singleImageUrl !== initial.image)) out.picture = url;
    } else if (backgroundType === 'slideshow') {
      // The save's own words (store check.go); a slideshow's pictures are backgrounds (owner, 2026-11-21, Task 112).
      if (slideshowImages.length === 0) return { problem: `A slideshow needs at least ${countWords(1, 'background')}: add one, or choose another kind.` };
      if (slideshowImages.length > MAX_IMAGES) return { problem: `A slideshow can have at most ${countWords(MAX_IMAGES, 'background')}.` };
      if (unsafeImages.length > 0) {
        return { problem: `${countWords(unsafeImages.length, 'background')} in this slideshow ${unsafeImages.length === 1 ? 'is' : 'are'} no longer in HOPS (marked below): remove ${unsafeImages.length === 1 ? 'it' : 'them'} to save.` };
      }
      const imagesChanged =
        slideshowImages.length !== initial.images.length || slideshowImages.some((u, i) => u !== initial.images[i]);
      if (owns(imagesChanged)) out.images = [...slideshowImages];
      // A typed interval outside its range is refused (never clamped). A stored one that needed clamping is
      // shown clamped with a note and written clamped. A control that isn't shown never writes.
      if (caps.interval && intervalProblem) return { problem: `Rotation interval: ${intervalProblem}` };
      if (transitionDuration !== undefined) transitionDuration = clampDuration(Number(transitionDuration));
      if (caps.interval && (owns(slideshowInterval !== initial.interval) || intervalNormalised !== null)) {
        out.interval = slideshowInterval;
      }
      if (caps.transitionPicker && (owns(transitionEffect !== initial.transition) || transitionNormalised !== null || transitionRenamed)) {
        out.transition = transitionEffect;
      }
      if (caps.duration && (owns(transitionDuration !== initial.transitionDuration) || durationNormalised !== null)) {
        if (transitionDuration === undefined) delete out.transitionDuration;
        else out.transitionDuration = transitionDuration;
      }
    }
    // No overlay or blur of its own here (folders, call 1): the picker never writes them. A colour has them too
    // (B1, owner 2026-11-30: "Allow it, with sliders").
    if (caps.overlay) {
      if (owns(overlayOpacity !== initial.overlayOpacity)) {
        if (overlayOpacity === undefined) delete out.overlayOpacity;
        else out.overlayOpacity = overlayOpacity;
      }
      if (owns(overlayBlur !== initial.overlayBlur)) {
        if (overlayBlur === undefined) delete out.overlayBlur;
        else out.overlayBlur = overlayBlur;
      }
    }
    return { bg: out };
  }

  /**
   * What Save stores: the background the form describes (undefined = none of this level's own: what's behind
   * shows), or the reason it can't be saved.
   */
  export function build(): { ok: true; value: Background | undefined; entries: PictureEntry[] } | { ok: false; problem: string } {
    const r = buildValue();
    return r.ok ? { ...r, entries: pickedEntries } : r;
  }

  function buildValue(): { ok: true; value: Background | undefined } | { ok: false; problem: string } {
    if (pictureOrBehind) {
      if (folderChoice === 'behind') return { ok: true, value: undefined };
    }
    // What's behind (absent): nothing of its own is kept (said before Save).
    if (inheritOn) return { ok: true, value: undefined };
    const { bg, problem } = buildPicture();
    if (problem) return { ok: false, problem };
    // None = no background of this level's own.
    return { ok: true, value: backgroundType === 'none' ? undefined : bg };
  }

  // Slideshow preview animation
  $effect(() => {
    if (previewIntervalId) {
      clearInterval(previewIntervalId);
      previewIntervalId = undefined;
    }

    if (backgroundType === 'slideshow' && slideshowImages.length > 1 && caps.transitionPicker) {
      previewIndex = 0;
      previewLayer1Image = addr(slideshowImages[0]);
      previewLayer1Visible = true;
      curtainPreviousImage = addr(slideshowImages[0]);

      const previewInterval = 5000;
      previewIntervalId = setInterval(() => {
        // For curtain effect, capture the current image before switching
        const currentImage = previewLayer1Visible ? previewLayer1Image : previewLayer2Image;

        // If 'random' is selected, pick a new concrete transition for this cycle.
        // Must do this BEFORE checking effectiveTransition below so the curtain
        // detection picks up the freshly-rolled value.
        if (transitionEffect === 'random') {
          currentRandomTransition = randomTransition(currentRandomTransition);
          // Laid out at rest in the new effect first, or the change would start from the old one's look.
          settling = true;
          flushSync();
          void previewEl?.offsetWidth;
          settling = false;
        }

        previewIndex = (previewIndex + 1) % slideshowImages.length;
        const nextImage = addr(slideshowImages[previewIndex]);

        if (previewLayer1Visible) {
          previewLayer2Image = nextImage;
          previewLayer2KenBurns = (previewLayer2KenBurns + 2) % 4;
        } else {
          previewLayer1Image = nextImage;
          previewLayer1KenBurns = (previewLayer1KenBurns + 2) % 4;
        }

        // Trigger the cover if curtain or fade black is currently in use
        // (configured directly OR rolled by random this cycle).
        if (effectiveTransition === 'curtain' || effectiveTransition === 'fade-black') {
          curtainPreviousImage = currentImage;
          coverShown = true;
          setTimeout(() => {
            coverShown = false;
          }, clampDuration(transitionDuration) * 1000);
        }

        previewLayer1Visible = !previewLayer1Visible;
      }, previewInterval);
    } else if (backgroundType === 'slideshow' && slideshowImages.length === 1) {
      previewLayer1Image = addr(slideshowImages[0]);
      previewLayer1Visible = true;
    }

    return () => {
      if (previewIntervalId) {
        clearInterval(previewIntervalId);
      }
    };
  });
</script>

<!-- On/off, in plain words per level. Off: no background of its own (absent), what's behind shows; nothing is kept
     (phase 3.2b step 13), so a background it had is said to go when saved. -->
<div class="form-group toggle-group">
  {#if caps.inherit.kind === 'checkbox'}
    <!-- On/off as everywhere else (Global settings): a checkbox with the On/Off word beside it. -->
    <div class="onoff-row">
      <span class="toggle-text field-label" id="bg-inherit-label">{caps.inherit.ownLabel}</span>
      <label class="onoff">
        <input
          type="checkbox"
          aria-labelledby="bg-inherit-label"
          aria-describedby="bg-inherit-hint"
          checked={!inheritOn}
          onchange={(e) => (inheritOn = !e.currentTarget.checked)}
        />
        {inheritOn ? 'Off' : 'On'}
      </label>
    </div>
    <p class="toggle-hint" id="bg-inherit-hint">
      {inheritOn ? caps.inherit.inheritHint : caps.inherit.ownHint}
    </p>
    {#if inheritOn && hadOwn}
      <p class="toggle-hint" role="status" data-bg-removed>{caps.inherit.removedHint}</p>
    {/if}
  {:else if caps.inherit.kind === 'picture-or-behind'}
    <!-- Pictures only. The folder's colour and opacity are set in Edit folder. -->
    <div class="inherit-radios" role="radiogroup" aria-label={caps.inherit.groupLabel}>
      <label class="inherit-radio">
        <input type="radio" name="bg-source" checked={folderChoice === 'behind'} onchange={() => chooseFolder('behind')} />
        <span>{caps.inherit.inheritLabel}</span>
      </label>
      <label class="inherit-radio">
        <input type="radio" name="bg-source" checked={folderChoice === 'picture'} onchange={() => chooseFolder('picture')} />
        <span>{caps.inherit.ownLabel}</span>
      </label>
    </div>
    {#if folderChoice === 'behind' && hadOwn}
      <p class="toggle-hint radio-hint" id="bg-inherit-hint" role="status" data-bg-removed>{caps.inherit.removedHint}</p>
    {/if}
  {:else}
    <div class="inherit-radios" role="radiogroup" aria-label={caps.inherit.groupLabel} aria-describedby={inheritOn && hadOwn ? 'bg-inherit-hint' : undefined}>
      <label class="inherit-radio">
        <input type="radio" name="bg-source" checked={inheritOn} onchange={() => (inheritOn = true)} />
        <span>{caps.inherit.inheritLabel}</span>
      </label>
      <label class="inherit-radio">
        <input type="radio" name="bg-source" checked={!inheritOn} onchange={() => (inheritOn = false)} />
        <span>{caps.inherit.ownLabel}</span>
      </label>
    </div>
    {#if inheritOn && hadOwn}
      <p class="toggle-hint radio-hint" id="bg-inherit-hint" role="status" data-bg-removed>{caps.inherit.removedHint}</p>
    {/if}
  {/if}
</div>

{#if showPictureControls}
<!-- Background type Selection -->
<div class="form-group">
  <!-- svelte-ignore a11y_label_has_associated_control -->
  <label id="bg-type-label">{caps.typeLabel}</label>
  <div class="type-buttons" role="group" aria-labelledby="bg-type-label">
    {#each caps.pictureTypes as t (t)}
      <button type="button" class="type-btn" class:active={backgroundType === t} aria-pressed={backgroundType === t} onclick={() => (backgroundType = t)}>
        <Icon icon={TYPE_BUTTONS[t].icon} width="24" />
        <span>{TYPE_BUTTONS[t].label}</span>
      </button>
    {/each}
  </div>
</div>

<!-- Color Picker -->
{#if backgroundType === 'color'}
  <!-- The shared swatch picker, as tile, folder, tab and icon colours have. A stored colour that
       isn't a swatch keeps a swatch of its own: shown, and never changed unless the user picks. -->
  <div class="form-group">
    <ColorPicker
      label="Colour"
      allowNone={false}
      savedColor={storedColour}
      selectedColor={colorValue}
      onSelect={(c) => { if (c) colorValue = c; }}
    />
  </div>
{/if}

<!-- Background fit -->
{#if caps.fit && (backgroundType === 'image' || backgroundType === 'slideshow')}
  <div class="form-group">
    <!-- svelte-ignore a11y_label_has_associated_control -->
    <label id="image-fit-label">Background fit</label>
    <div class="fit-buttons" role="group" aria-labelledby="image-fit-label" aria-describedby="image-fit-hint">
      {#each BACKGROUND_FITS as fit (fit)}
        <button type="button" class="fit-btn" class:active={backgroundFit === fit} aria-pressed={backgroundFit === fit} onclick={() => backgroundFit = fit}>
          <Icon icon={FIT_LOOKS[fit].icon} width="20" />
          <span>{FIT_LOOKS[fit].label}</span>
        </button>
      {/each}
    </div>
    <p class="hint" id="image-fit-hint">{BACKGROUND_HINTS.fit[backgroundFit]}</p>
  </div>
{/if}

<!-- One show-through opacity for this level's surface (call 2). -->
{#if caps.opacity && backgroundType !== 'none'}
  <OpacitySlider
    id="bg-opacity"
    label={caps.opacityLabel}
    opacity={surfaceOpacity}
    defaultValue={1}
    hint={BACKGROUND_HINTS.opacity(caps.opacityNoun)}
    onSelect={(v) => (surfaceOpacity = v)}
  />
{/if}

<!-- Overlay darkness and blur, where the level has its own (not folders: one overlay, at canvas level — call 1;
     not a see-through tab: the canvas overlay then comes from the dashboard). -->
{#if caps.overlayNote === 'seeThroughTab' && backgroundType !== 'none'}
  <div class="info-box bg-note" role="note" data-overlay-note>
    <Icon icon="mdi:information-outline" width="18" />
    <div>
      <p>A see-through tab uses the dashboard's darkness and blur.</p>
      <p>This tab's own darkness and blur are kept for when it is solid again.</p>
    </div>
  </div>
{/if}
{#if caps.overlay && backgroundType !== 'none'}
  <!-- A colour has them too (B1, owner 2026-11-30: "Allow it, with sliders"). -->
  <OpacitySlider
    id="bg-overlay-darkness"
    label="Overlay darkness"
    opacity={overlayOpacity}
    defaultValue={0.7}
    minLabel="Clear"
    maxLabel="Dark"
    hint={BACKGROUND_HINTS.overlayDarkness}
    onSelect={(v) => (overlayOpacity = v)}
  />
  <OpacitySlider
    id="bg-overlay-blur"
    label="Overlay blur"
    opacity={overlayBlur}
    defaultValue={10}
    amount
    min={0}
    max={20}
    minLabel="None"
    maxLabel="Heavy"
    hint={BACKGROUND_HINTS.overlayBlur}
    onSelect={(v) => (overlayBlur = v)}
  />
{/if}

<!-- The chosen picture (one picture): what it is, and whether it is kept in HOPS. -->
{#if backgroundType === 'image'}
  <div class="form-group" data-chosen-picture>
    <span class="label-text">Chosen background</span>
    {#if !singleImageUrl.trim()}
      <p class="muted chosen-none">No background chosen yet. Click Choose on one below.</p>
    {:else if singleUrlBad}
      <p class="field-error" role="alert">{URL_RULE}</p>
    {:else}
      <div class="chosen">
        <img class="chosen-preview" src={presetUrl(addr(singleImageUrl))} alt={`Preview of ${pictureName(singleImageUrl)}`} />
        <div class="chosen-meta">
          <span class="chosen-name">{pictureName(singleImageUrl)}</span>
        </div>
      </div>
    {/if}
  </div>
{/if}

<!-- Slideshow Configuration -->
{#if backgroundType === 'slideshow'}
  {#if caps.motionNotes.length > 0}
    <!-- The motion controls would have no effect here; say why, and keep their stored values. -->
    <div class="info-box bg-note" data-motion-notes>
      <Icon icon="mdi:information-outline" width="18" />
      <div>
      {#each caps.motionNotes as note (note)}
        <p class="motion-note" role="note">
          {#if note === 'folderAnimationsOff'}
            Backgrounds show as the first background, still, on this dashboard. Turn on Moving folder backgrounds in this dashboard's settings (Edit dashboard › Settings) to play them.
          {:else}
            Backgrounds show as the first background, still, on this device, because it asks for reduced motion. Turn off reduced motion in the device's settings to play them.
          {/if}
        </p>
        {#if note === 'folderAnimationsOff' && onOpenDashboardSettings}
          <div><Button variant="secondary" size="small" icon="mdi:cog-outline" onclick={() => onOpenDashboardSettings?.()}>Open dashboard settings</Button></div>
        {/if}
      {/each}
      <p>The slideshow's interval and transition are kept as they are.</p>
      </div>
    </div>
  {/if}
  {#if caps.interval}
  <div class="form-group">
    <label for="interval">Rotation interval</label>
    <span class="bg-field">
      <AmountField
        id="interval"
        bind:value={intervalText}
        unit={unitText('second', intervalText)}
        error={intervalProblem}
        describedby="interval-hint"
      />
    </span>
    <p class="hint" id="interval-hint">{BACKGROUND_HINTS.interval(INTERVAL_MIN, INTERVAL_MAX)}</p>
    {#if intervalNormalised !== null}
      <p class="alert-warning field-note" role="status">
        {#if !intervalUsable}This slideshow's saved interval isn't a number HOPS can use, so it now changes every {clampInterval(background?.interval)} seconds. Save to keep that.{:else}This slideshow was set to change every {formatCount(Number(intervalNormalised))} {Number(intervalNormalised) === 1 ? 'second' : 'seconds'}, {Number(intervalNormalised) < INTERVAL_MIN ? 'faster' : 'slower'} than HOPS allows, so it now changes every {clampInterval(background?.interval)} seconds. Save to keep that.{/if}
      </p>
    {/if}
  </div>
  {/if}

  {#if caps.transitionPicker}
  <div class="form-group">
    <!-- svelte-ignore a11y_label_has_associated_control -->
    <label id="transition-effect-label">Transition effect</label>
    <div class="transition-buttons" role="group" aria-labelledby="transition-effect-label" aria-describedby="transition-effect-hint">
      <button type="button" class="transition-btn" class:active={transitionEffect === 'crossfade'} aria-pressed={transitionEffect === 'crossfade'} onclick={() => transitionEffect = 'crossfade'}>
        <Icon icon="mdi:blur" width="20" />
        <span>Crossfade</span>
      </button>
      <button type="button" class="transition-btn" class:active={transitionEffect === 'slide'} aria-pressed={transitionEffect === 'slide'} onclick={() => transitionEffect = 'slide'}>
        <Icon icon="mdi:arrow-right-bold" width="20" />
        <span>Slide</span>
      </button>
      <button type="button" class="transition-btn" class:active={transitionEffect === 'slide-up'} aria-pressed={transitionEffect === 'slide-up'} onclick={() => transitionEffect = 'slide-up'}>
        <Icon icon="mdi:arrow-up-bold" width="20" />
        <span>Slide up</span>
      </button>
      <button type="button" class="transition-btn" class:active={transitionEffect === 'slide-down'} aria-pressed={transitionEffect === 'slide-down'} onclick={() => transitionEffect = 'slide-down'}>
        <Icon icon="mdi:arrow-down-bold" width="20" />
        <span>Slide down</span>
      </button>
      <button type="button" class="transition-btn" class:active={transitionEffect === 'zoom'} aria-pressed={transitionEffect === 'zoom'} onclick={() => transitionEffect = 'zoom'}>
        <Icon icon="mdi:magnify-plus" width="20" />
        <span>Zoom in</span>
      </button>
      <button type="button" class="transition-btn" class:active={transitionEffect === 'zoom-out'} aria-pressed={transitionEffect === 'zoom-out'} onclick={() => transitionEffect = 'zoom-out'}>
        <Icon icon="mdi:magnify-minus" width="20" />
        <span>Zoom out</span>
      </button>
      <button type="button" class="transition-btn" class:active={transitionEffect === 'fade-black'} aria-pressed={transitionEffect === 'fade-black'} onclick={() => transitionEffect = 'fade-black'}>
        <Icon icon="mdi:circle" width="20" />
        <span>Fade black</span>
      </button>
      <button type="button" class="transition-btn" class:active={transitionEffect === 'blur'} aria-pressed={transitionEffect === 'blur'} onclick={() => transitionEffect = 'blur'}>
        <Icon icon="mdi:blur-radial" width="20" />
        <span>Blur</span>
      </button>
      <button type="button" class="transition-btn" class:active={transitionEffect === 'flip'} aria-pressed={transitionEffect === 'flip'} onclick={() => transitionEffect = 'flip'}>
        <Icon icon="mdi:rotate-3d-variant" width="20" />
        <span>Flip</span>
      </button>
      <button type="button" class="transition-btn" class:active={transitionEffect === 'swirl'} aria-pressed={transitionEffect === 'swirl'} onclick={() => transitionEffect = 'swirl'}>
        <Icon icon="mdi:rotate-right" width="20" />
        <span>Swirl</span>
      </button>
      <button type="button" class="transition-btn" class:active={transitionEffect === 'wipe'} aria-pressed={transitionEffect === 'wipe'} onclick={() => transitionEffect = 'wipe'}>
        <Icon icon="mdi:chevron-double-right" width="20" />
        <span>Wipe</span>
      </button>
      <button type="button" class="transition-btn" class:active={transitionEffect === 'curtain'} aria-pressed={transitionEffect === 'curtain'} onclick={() => transitionEffect = 'curtain'}>
        <Icon icon="mdi:curtains" width="20" />
        <span>Curtain</span>
      </button>
      <button type="button" class="transition-btn" class:active={transitionEffect === 'circle'} aria-pressed={transitionEffect === 'circle'} onclick={() => transitionEffect = 'circle'}>
        <Icon icon="mdi:circle-outline" width="20" />
        <span>Circle</span>
      </button>
      <button type="button" class="transition-btn" class:active={transitionEffect === 'diamond'} aria-pressed={transitionEffect === 'diamond'} onclick={() => transitionEffect = 'diamond'}>
        <Icon icon="mdi:rhombus-outline" width="20" />
        <span>Diamond</span>
      </button>
      <button type="button" class="transition-btn" class:active={transitionEffect === 'dissolve'} aria-pressed={transitionEffect === 'dissolve'} onclick={() => transitionEffect = 'dissolve'}>
        <Icon icon="mdi:grain" width="20" />
        <span>Dissolve</span>
      </button>
      <button type="button" class="transition-btn" class:active={transitionEffect === 'flash'} aria-pressed={transitionEffect === 'flash'} onclick={() => transitionEffect = 'flash'}>
        <Icon icon="mdi:white-balance-sunny" width="20" />
        <span>Flash</span>
      </button>
      <button type="button" class="transition-btn" class:active={transitionEffect === 'glitch'} aria-pressed={transitionEffect === 'glitch'} onclick={() => transitionEffect = 'glitch'}>
        <Icon icon="mdi:television-classic" width="20" />
        <span>Glitch</span>
      </button>
      {#if caps.kenBurns}
      <button type="button" class="transition-btn" class:active={transitionEffect === 'kenburns'} aria-pressed={transitionEffect === 'kenburns'} onclick={() => transitionEffect = 'kenburns'}>
        <Icon icon="mdi:movie" width="20" />
        <span>Ken Burns</span>
      </button>
      {/if}
      <button type="button" class="transition-btn" class:active={transitionEffect === 'none'} aria-pressed={transitionEffect === 'none'} onclick={() => transitionEffect = 'none'}>
        <Icon icon="mdi:flash-off" width="20" />
        <span>Instant</span>
      </button>
      <button type="button" class="transition-btn special" class:active={transitionEffect === 'random'} aria-pressed={transitionEffect === 'random'} onclick={() => transitionEffect = 'random'}>
        <Icon icon="mdi:shuffle-variant" width="20" />
        <span>Random</span>
      </button>
    </div>
    <p class="hint" id="transition-effect-hint">{BACKGROUND_HINTS.transition}</p>
    {#if transitionNormalised !== null}
      <p class="alert-warning field-note" role="status">
        This slideshow's saved transition ("{transitionNormalised}") isn't one HOPS knows, so it now uses Crossfade. Save to keep that.
      </p>
    {/if}
  </div>
  {/if}

  {#if caps.duration}
  <div class="form-group">
    <OpacitySlider
      id="transitionDuration"
      label="Transition duration"
      opacity={transitionDuration}
      defaultValue={DURATION_DEFAULT}
      amount
      unit="s"
      min={DURATION_MIN}
      max={DURATION_MAX}
      step={0.5}
      minLabel="Quick"
      maxLabel="Slow"
      hint={BACKGROUND_HINTS.duration}
      disabled={transitionEffect === 'none'}
      onSelect={(v) => (transitionDuration = v)}
    />
    {#if durationNormalised !== null}
      <p class="alert-warning field-note" role="status">
        {#if !durationUsable}This slideshow's saved transition time isn't a number HOPS can use, so it now takes {clampDuration(background?.transitionDuration)} seconds. Save to keep that.{:else}This slideshow's transition was set to take {formatCount(Number(durationNormalised))} {Number(durationNormalised) === 1 ? 'second' : 'seconds'}, {Number(durationNormalised) < DURATION_MIN ? 'shorter' : 'longer'} than HOPS allows, so it now takes {clampDuration(background?.transitionDuration)} seconds. Save to keep that.{/if}
      </p>
    {/if}
  </div>
  {/if}

  <!-- Transition preview - positioned right after effect selection -->
  {#if caps.transitionPicker && slideshowImages.length > 1}
    <div class="transition-preview">
      <label><Icon icon="mdi:eye" width="16" /> Transition preview ({transitionEffect}{transitionEffect === 'random' ? ` → ${effectiveTransition}` : ''})</label>
      <div class="preview-container">
        <div
          class="preview-layer layer-1 transition-{effectiveTransition}"
          class:visible={previewLayer1Visible}
          class:settling
          bind:this={previewEl}
          class:kenburns-0={effectiveTransition === 'kenburns' && previewLayer1KenBurns === 0}
          class:kenburns-1={effectiveTransition === 'kenburns' && previewLayer1KenBurns === 1}
          class:kenburns-2={effectiveTransition === 'kenburns' && previewLayer1KenBurns === 2}
          class:kenburns-3={effectiveTransition === 'kenburns' && previewLayer1KenBurns === 3}
          style:background-image={previewLayer1Image ? cssUrl(previewLayer1Image) : 'none'}
          style:--transition-duration="{transitionDuration ?? DURATION_DEFAULT}s"
        ></div>
        <div
          class="preview-layer layer-2 transition-{effectiveTransition}"
          class:visible={!previewLayer1Visible}
          class:settling
          class:kenburns-0={effectiveTransition === 'kenburns' && previewLayer2KenBurns === 0}
          class:kenburns-1={effectiveTransition === 'kenburns' && previewLayer2KenBurns === 1}
          class:kenburns-2={effectiveTransition === 'kenburns' && previewLayer2KenBurns === 2}
          class:kenburns-3={effectiveTransition === 'kenburns' && previewLayer2KenBurns === 3}
          style:background-image={previewLayer2Image ? cssUrl(previewLayer2Image) : 'none'}
          style:--transition-duration="{transitionDuration ?? DURATION_DEFAULT}s"
        ></div>
        <!-- Curtain overlay: shows the previous image splitting apart -->
        {#if effectiveTransition === 'curtain' && coverShown}
          <div
            class="curtain-overlay"
            style:--transition-duration="{transitionDuration ?? DURATION_DEFAULT}s"
          >
            <div
              class="curtain-half curtain-left"
              style:background-image={curtainPreviousImage ? cssUrl(curtainPreviousImage) : 'none'}
            ></div>
            <div
              class="curtain-half curtain-right"
              style:background-image={curtainPreviousImage ? cssUrl(curtainPreviousImage) : 'none'}
            ></div>
          </div>
        {/if}
        <!-- Fade black: black over both layers, made anew for each change -->
        {#if effectiveTransition === 'fade-black' && coverShown}
          {#key previewLayer1Visible}
            <div class="black-overlay" style:--transition-duration="{transitionDuration ?? DURATION_DEFAULT}s"></div>
          {/key}
        {/if}
      </div>
    </div>
  {/if}

  <div class="form-group">
    <!-- svelte-ignore a11y_label_has_associated_control -->
    <label id="selected-images-label">Selected backgrounds ({formatCount(slideshowImages.length)})</label>
    {#if slideshowImages.length > 0}
      <div class="selected-images" aria-labelledby="selected-images-label">
        {#each slideshowImages as imageUrl, index}
          <div class="selected-image" class:unsafe={!isSafeBackgroundUrl(addr(imageUrl))}>
            {#if isSafeBackgroundUrl(addr(imageUrl))}
              <img src={presetUrl(addr(imageUrl))} alt="Slide {index + 1}" />
            {:else}
              <span class="unsafe-note" title={imageUrl}>Can't be used</span>
            {/if}
            <button type="button" class="remove-btn" onclick={() => handleRemoveFromSlideshow(index)} title="Remove background {index + 1}" aria-label="Remove background {index + 1}">
              <Icon icon="mdi:close" width="16" />
            </button>
            <span class="image-index">{index + 1}</span>
          </div>
        {/each}
      </div>
    {:else}
      <EmptyState text="No backgrounds chosen yet. Click Add to slideshow on built-in ones below." />
    {/if}
    {#if unsafeImages.length > 0}
      {@const named = unsafeImages.map(knownName).filter((n) => n !== '')}
      <p class="field-error" role="alert">
        {countWords(unsafeImages.length, 'background')} in this slideshow {unsafeImages.length === 1 ? 'is' : 'are'} no longer in HOPS{named.length ? ` (${named.slice(0, 3).join(', ')}${named.length > 3 ? ', …' : ''})` : ''}. Remove {unsafeImages.length === 1 ? 'it' : 'them'} with × to save.
      </p>
    {/if}
  </div>
{/if}

<!-- The pictures to choose from: Settings › Backgrounds' own list (PictureList) in choose mode. -->
{#if backgroundType === 'image' || backgroundType === 'slideshow'}
  <div class="gallery-section" data-picture-list>
    <PictureList
      kind="background"
      bind:this={pictureList}
      mode="choose"
      chosen={backgroundType === 'slideshow' ? slideshowImages : singleImageUrl ? [singleImageUrl] : []}
      multiple={backgroundType === 'slideshow'}
      onchoose={handleToggleImage}
      ondeleted={imageDeleted}
      dialogZ="var(--z-modal-critical)"
    >
      {#snippet belowToolbar()}
        <!-- Categories are renamed and deleted on Settings › Backgrounds (the one rule for pickers): a new
             browser tab, so this dialog and its unsaved changes stay as they are. -->
        {#if manageLink}<ManageLink to="backgrounds" />{/if}
      {/snippet}
    </PictureList>
  </div>
{/if}
{/if}

<style>

  .form-group {
    margin-bottom: 1.5rem;
  }

  .selected-image.unsafe {
    outline: 2px solid var(--color-error);
  }
  .unsafe-note {
    display: flex;
    align-items: center;
    justify-content: center;
    height: 100%;
    font-size: var(--font-tiny);
    color: var(--color-error-text);
    text-align: center;
  }

  /* A warning about a stored value: app.css .alert-warning; this only spaces it (CA3-12). */
  .field-note {
    margin: 0.35rem 0 0;
  }
  /* Information in the dialog: app.css .info-box; this only spaces it (CA3-12). */
  .bg-note {
    margin: 0 0 1rem;
  }

  .form-group label {
    display: block;
    margin-bottom: 0.5rem;
  }

  /* The on/off row: the setting's name, then a checkbox with the On/Off word (as Global settings). */
  .toggle-group {
    padding: 1rem 1.25rem;
    background: var(--bg-tertiary);
    border-radius: 0.5rem;
    border: 1px solid var(--border);
  }

  .onoff-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem 1rem;
  }

  .onoff {
    /* A choice beside its tick box: normal weight (rulebook 19). */
    display: inline-flex !important;
    align-items: center;
    gap: 0.5rem;
    font-weight: 400;
    cursor: pointer;
    margin-bottom: 0;
  }

  .onoff input {
    width: 1.1rem;
    height: 1.1rem;
    margin: 0;
  }

  .toggle-text {
    line-height: 1.4;
  }

  .inherit-radios {
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
  }
  .inherit-radio {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    cursor: pointer;
    color: var(--text-primary, inherit);
  }
  .toggle-hint {
    margin: 0.75rem 0 0 0;
    font-size: var(--font-small);
    color: var(--text-secondary);
  }

  .toggle-hint.radio-hint {
    padding-left: 0;
  }

  .motion-note + .motion-note,
  .bg-note :global(.btn-sm) {
    margin-top: 0.5rem;
  }

  .label-hint {
    font-weight: 400;
    color: var(--text-secondary);
    font-size: var(--font-small);
  }

  /*
   * The section's own fields (URL, colour, interval, category) have the global field look (app.css:
   * background, size, border), like every other dialog. Their text and placeholder colours are the
   * section's own tokens, resolved once on :root from the theme (below), so a host that re-scopes
   * theme tokens around the section can't change them. Readable on every preset, light and dark
   * (checked in background-url-contrast.spec.ts).
   */
  :global(:root) {
    --bgsec-field-text: var(--text-primary);
    --bgsec-field-placeholder: var(--text-secondary); /* as in Edit folder: >= 4.5:1 */
  }

  /* The fields sit in a .bg-field wrapper (AmountField draws its own input). */
  .bg-field :global(input) {
    color: var(--bgsec-field-text);
    opacity: 1;
  }

  .bg-field :global(input::placeholder) {
    color: var(--bgsec-field-placeholder);
    opacity: 1;
  }

  .type-buttons, .fit-buttons, .transition-buttons {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(100px, 1fr));
    gap: 0.5rem;
  }

  .type-btn, .fit-btn, .transition-btn {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.5rem;
    padding: 1rem;
    background: var(--bg-tertiary);
    border: 2px solid var(--border);
    border-radius: 0.5rem;
    color: var(--text-secondary);
    cursor: pointer;
    transition: all 0.2s;
  }

  .type-btn:hover, .fit-btn:hover, .transition-btn:hover {
    background: var(--bg-primary);
    border-color: var(--accent);
    color: var(--text-primary);
  }

  .type-btn.active, .fit-btn.active, .transition-btn.active {
    background: var(--accent-solid);
    border-color: var(--accent-solid);
    color: var(--on-accent);
  }

  /* Special styling for Random transition button */
  .transition-btn.special {
    background: linear-gradient(135deg, var(--bg-tertiary) 0%, rgba(139, 92, 246, 0.1) 100%);
    border-style: dashed;
  }

  .transition-btn.special:hover {
    background: linear-gradient(135deg, var(--bg-primary) 0%, rgba(139, 92, 246, 0.2) 100%);
    border-color: var(--color-accent-violet);
    border-style: solid;
  }

  .transition-btn.special.active {
    background: linear-gradient(135deg, var(--color-accent-violet) 0%, var(--color-accent-indigo) 100%);
    border-color: var(--color-accent-violet);
    border-style: solid;
  }

  .selected-images {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(120px, 1fr));
    gap: 0.75rem;
  }

  .selected-image {
    position: relative;
    aspect-ratio: 16/9;
    border-radius: 0.375rem;
    overflow: hidden;
    border: 2px solid var(--border);
  }

  .selected-image img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }

  /* A picture HOPS couldn't copy: its place, never the picture from the other site (Task 166). */
  .not-copied-preview {
    display: flex;
    align-items: center;
    justify-content: center;
    width: 100%;
    height: 100%;
    background: var(--bg-secondary);
    color: var(--text-secondary);
  }

  .image-index {
    position: absolute;
    bottom: 0.25rem;
    left: 0.25rem;
    background: rgba(0, 0, 0, 0.7);
    color: white;
    padding: 0.125rem 0.375rem;
    border-radius: 0.25rem;
    font-size: var(--font-tiny);
    font-weight: 500;
  }

  .remove-btn {
    position: absolute;
    top: 0.25rem;
    right: 0.25rem;
    background: var(--danger-solid);
    color: white;
    border: none;
    border-radius: 0.25rem;
    padding: 0.25rem;
    cursor: pointer;
    opacity: 0;
    transition: opacity 0.2s;
  }

  .selected-image:hover .remove-btn {
    opacity: 1;
  }

  .gallery-section {
    margin-top: 2rem;
    padding-top: 2rem;
    border-top: 1px solid var(--border);
  }

  /* The chosen picture (one picture): its preview, its name, and a note when it is at a web address on another site (Task 195). */
  .label-text {
    display: block;
    margin-bottom: 0.5rem;
  }

  .chosen {
    display: flex;
    flex-wrap: wrap;
    gap: 0.75rem 1rem;
    align-items: flex-start;
  }

  .chosen-preview {
    width: 12rem;
    max-width: 100%;
    aspect-ratio: 16 / 9;
    object-fit: cover;
    border-radius: var(--radius-md);
    border: 1px solid var(--border);
  }

  .chosen-meta {
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
    flex: 1 1 12rem;
    min-width: 0;
  }

  .chosen-name {
    color: var(--text-primary);
    overflow-wrap: anywhere;
  }

  .chosen-none {
    margin: 0;
  }

  .muted {
    color: var(--text-secondary);
  }

  .small {
    font-size: var(--font-small);
  }

  /* .btn-primary, .btn-secondary and .spin styles are defined globally in app.css */

  /* Transition preview styles */
  .transition-preview {
    margin-top: 1.5rem;
    padding: 1rem;
    background: var(--bg-primary);
    border-radius: 0.5rem;
    border: 1px solid var(--border);
  }

  .transition-preview label {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    margin-bottom: 0.75rem;
  }

  .preview-container {
    position: relative;
    width: 100%;
    height: 180px;
    border-radius: 0.375rem;
    overflow: hidden;
    border: 2px solid var(--border);
  }

  .preview-layer {
    position: absolute;
    inset: 0;
    background-position: center;
    background-repeat: no-repeat;
    background-size: cover;
    opacity: 0;
  }

  /* Random's new effect at rest: laid out once like this, so the change starts from it (BackgroundLayer). */
  .preview-layer.settling {
    transition: none !important;
    animation: none !important;
  }

  .preview-layer.transition-crossfade {
    transition: opacity var(--transition-duration, 1.5s) cubic-bezier(0.4, 0, 0.2, 1);
  }

  .preview-layer.transition-crossfade.visible {
    opacity: 1;
  }

  .preview-layer.transition-slide {
    transition: opacity var(--transition-duration, 1.5s) ease-in-out, transform var(--transition-duration, 1.5s) ease-in-out;
    transform: translateX(100%);
  }

  .preview-layer.transition-slide.visible {
    opacity: 1;
    transform: translateX(0);
  }

  .preview-layer.transition-slide-up {
    transition: opacity var(--transition-duration, 1.5s) ease-in-out, transform var(--transition-duration, 1.5s) ease-in-out;
    transform: translateY(100%);
  }

  .preview-layer.transition-slide-up.visible {
    opacity: 1;
    transform: translateY(0);
  }

  .preview-layer.transition-slide-down {
    transition: opacity var(--transition-duration, 1.5s) ease-in-out, transform var(--transition-duration, 1.5s) ease-in-out;
    transform: translateY(-100%);
  }

  .preview-layer.transition-slide-down.visible {
    opacity: 1;
    transform: translateY(0);
  }

  .preview-layer.transition-zoom {
    transition: opacity var(--transition-duration, 1.5s) ease-in-out, transform var(--transition-duration, 1.5s) ease-in-out;
    transform: scale(1.2);
  }

  .preview-layer.transition-zoom.visible {
    opacity: 1;
    transform: scale(1);
  }

  .preview-layer.transition-zoom-out {
    transition: opacity var(--transition-duration, 1.5s) ease-in-out, transform var(--transition-duration, 1.5s) ease-in-out;
    transform: scale(0.8);
  }

  .preview-layer.transition-zoom-out.visible {
    opacity: 1;
    transform: scale(1);
  }

  .preview-layer.transition-fade-black {
    transition: opacity 0s linear calc(var(--transition-duration, 1.5s) / 2);
  }

  .preview-layer.transition-fade-black.visible {
    opacity: 1;
  }

  .black-overlay {
    position: absolute;
    inset: 0;
    z-index: 100;
    background: #000;
    opacity: 0;
    animation: throughBlack var(--transition-duration, 1.5s) ease-in-out;
  }

  @keyframes throughBlack {
    0% { opacity: 0; }
    50% { opacity: 1; }
    100% { opacity: 0; }
  }

  .preview-layer.transition-blur {
    transition: opacity var(--transition-duration, 1.5s) ease-in-out, filter var(--transition-duration, 1.5s) ease-in-out;
    filter: blur(20px);
  }

  .preview-layer.transition-blur.visible {
    opacity: 1;
    filter: blur(0px);
  }

  .preview-layer.transition-flip {
    transition: opacity var(--transition-duration, 1.5s) ease-in-out, transform var(--transition-duration, 1.5s) ease-in-out;
    transform: perspective(1000px) rotateY(90deg);
    backface-visibility: hidden;
  }

  .preview-layer.transition-flip.visible {
    opacity: 1;
    transform: perspective(1000px) rotateY(0deg);
  }

  .preview-layer.transition-swirl {
    transition: opacity var(--transition-duration, 1.5s) ease-in-out, transform var(--transition-duration, 1.5s) ease-in-out;
    transform: rotate(180deg) scale(0);
  }

  .preview-layer.transition-swirl.visible {
    opacity: 1;
    transform: rotate(0deg) scale(1);
  }

  /* The old background stays whole underneath, and goes when the wipe is over */
  .preview-layer.transition-wipe {
    z-index: 1;
    transition: opacity 0s linear var(--transition-duration, 1.5s);
  }

  .preview-layer.transition-wipe.visible {
    z-index: 2;
    opacity: 1;
    transition: none;
    animation: wipe var(--transition-duration, 1.5s) ease-in-out forwards;
  }

  @keyframes wipe {
    0% { clip-path: inset(0 100% 0 0); }
    100% { clip-path: inset(0 0 0 0); }
  }

  /* Curtain: The actual transition is handled by the curtain overlay */
  /* Both layers just show fully - the overlay does the split animation */
  .preview-layer.transition-curtain {
    opacity: 1;
    transition: none;
  }

  .preview-layer.transition-curtain.visible {
    z-index: 2 !important;
  }

  .preview-layer.transition-curtain:not(.visible) {
    z-index: 1 !important;
  }

  /* Curtain overlay - two halves that slide apart */
  .curtain-overlay {
    position: absolute;
    inset: 0;
    z-index: 100;
    overflow: hidden;
    pointer-events: none;
  }

  .curtain-half {
    position: absolute;
    top: 0;
    height: 100%;
    background-size: cover;
    background-position: center;
    background-repeat: no-repeat;
  }

  .curtain-left {
    left: 0;
    width: 100%;
    clip-path: inset(0 50% 0 0);
    animation: curtainSlideLeft var(--transition-duration, 1.5s) ease-in-out forwards;
  }

  .curtain-right {
    left: 0;
    width: 100%;
    clip-path: inset(0 0 0 50%);
    animation: curtainSlideRight var(--transition-duration, 1.5s) ease-in-out forwards;
  }

  @keyframes curtainSlideLeft {
    0% { transform: translateX(0); }
    100% { transform: translateX(-50%); }
  }

  @keyframes curtainSlideRight {
    0% { transform: translateX(0); }
    100% { transform: translateX(50%); }
  }

  .preview-layer.transition-circle {
    opacity: 1;
    clip-path: circle(0% at 50% 50%);
    transition: clip-path var(--transition-duration, 1.5s) ease-in-out;
  }

  .preview-layer.transition-circle.visible {
    clip-path: circle(150% at 50% 50%);
  }

  .preview-layer.transition-diamond {
    opacity: 1;
    clip-path: polygon(50% 50%, 50% 50%, 50% 50%, 50% 50%);
    transition: clip-path var(--transition-duration, 1.5s) ease-in-out;
  }

  .preview-layer.transition-diamond.visible {
    /* Extend far beyond viewport to ensure full coverage on any aspect ratio */
    clip-path: polygon(50% -100%, 200% 50%, 50% 200%, -100% 50%);
  }

  .preview-layer.transition-dissolve {
    transition: opacity var(--transition-duration, 1.5s) ease-in-out, filter var(--transition-duration, 1.5s) ease-in-out;
    filter: grayscale(100%) contrast(200%);
  }

  .preview-layer.transition-dissolve.visible {
    opacity: 1;
    filter: grayscale(0%) contrast(100%);
  }

  .preview-layer.transition-flash {
    transition: opacity calc(var(--transition-duration, 1.5s) / 2) ease-in-out;
  }

  .preview-layer.transition-flash.visible {
    opacity: 1;
    animation: flashPreview var(--transition-duration, 1.5s) ease-in-out;
  }

  @keyframes flashPreview {
    0% { opacity: 0; filter: brightness(1); }
    30% { opacity: 1; filter: brightness(3); }
    100% { opacity: 1; filter: brightness(1); }
  }

  .preview-layer.transition-glitch {
    transition: opacity var(--transition-duration, 1.5s) ease-in-out;
  }

  .preview-layer.transition-glitch.visible {
    opacity: 1;
    animation: glitchPreview var(--transition-duration, 1.5s) ease-in-out;
  }

  @keyframes glitchPreview {
    0% { opacity: 0; transform: translate(0); filter: hue-rotate(0deg); }
    20% { opacity: 0.5; transform: translate(-5px, 3px); filter: hue-rotate(90deg); }
    40% { opacity: 0.7; transform: translate(5px, -3px); filter: hue-rotate(180deg); }
    60% { opacity: 0.9; transform: translate(-3px, 5px); filter: hue-rotate(270deg); }
    80% { opacity: 1; transform: translate(3px, -5px); filter: hue-rotate(360deg); }
    100% { opacity: 1; transform: translate(0); filter: hue-rotate(0deg); }
  }

  .preview-layer.transition-random {
    transition: opacity var(--transition-duration, 1.5s) ease-in-out;
  }

  .preview-layer.transition-random.visible {
    opacity: 1;
  }

  .preview-layer.transition-kenburns {
    transition: opacity var(--transition-duration, 1.5s) ease-in-out;
  }

  .preview-layer.transition-kenburns.visible {
    opacity: 1;
  }

  .preview-layer.transition-kenburns.kenburns-0 {
    animation: kenburns-preview-0 10s ease-in-out forwards;
  }

  @keyframes kenburns-preview-0 {
    0% { transform: scale(1.0) translate(0, 0); }
    100% { transform: scale(1.15) translate(-3%, -2%); }
  }

  .preview-layer.transition-kenburns.kenburns-1 {
    animation: kenburns-preview-1 10s ease-in-out forwards;
  }

  @keyframes kenburns-preview-1 {
    0% { transform: scale(1.0) translate(0, 0); }
    100% { transform: scale(1.15) translate(3%, 2%); }
  }

  .preview-layer.transition-kenburns.kenburns-2 {
    animation: kenburns-preview-2 10s ease-in-out forwards;
  }

  @keyframes kenburns-preview-2 {
    0% { transform: scale(1.15) translate(2%, -2%); }
    100% { transform: scale(1.0) translate(-2%, 2%); }
  }

  .preview-layer.transition-kenburns.kenburns-3 {
    animation: kenburns-preview-3 10s ease-in-out forwards;
  }

  @keyframes kenburns-preview-3 {
    0% { transform: scale(1.15) translate(-2%, 2%); }
    100% { transform: scale(1.0) translate(2%, -2%); }
  }

  .preview-layer.transition-none {
    transition: none;
  }

  .preview-layer.transition-none.visible {
    opacity: 1;
  }

  .preview-layer.layer-1 {
    z-index: 1;
  }

  .preview-layer.layer-2 {
    z-index: 2;
  }

</style>
