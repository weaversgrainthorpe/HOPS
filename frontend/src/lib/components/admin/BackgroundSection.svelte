<script lang="ts" module>
  /** Per-level wording. The dialog title lives here; the on/off wording is in the markup. */
  export const LEVEL_TEXT = {
    dashboard: { title: 'Dashboard background' },
    tab: { title: 'Tab background' },
    folder: { title: 'Folder background' }
  } as const;
</script>

<script lang="ts">
  import { maskUrlSecrets } from '$lib/utils/urlSecrets';
  import { countWords, formatCount } from '$lib/utils/formatCount';
  /**
   * The background picker's form: inherit, type, fit, opacity, overlay, slideshow and
   * the image gallery. Hosted by BackgroundConfigModal (tab and folder levels) and by the dashboard
   * dialog's Background section; the host reads the result with `build()`.
   */
  import type { Background } from '$lib/types';
  import ManageLink from '$lib/components/shared/ManageLink.svelte';
  import LoadError from '$lib/components/shared/LoadError.svelte';
  import { presetUrl } from '$lib/utils/presetUrl';
  import BackgroundList, { type Picture } from './BackgroundList.svelte';
  import Button from '$lib/components/shared/Button.svelte';
  import EmptyState from '$lib/components/shared/EmptyState.svelte';
  import SourceTag from '$lib/components/shared/SourceTag.svelte';
  import { isOutsideBackground, NOT_COPIED, notCopiedText, notTriedWords } from '$lib/backgrounds/backgroundManage';
  import Icon from '@iconify/svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import { ACTIONS } from '../shared/actions';
  import { BACKGROUND_PRESETS } from '$lib/constants/backgrounds';
  import { copyBackgroundsIntoHops, getBackgroundWebAddresses } from '$lib/utils/api';
  import ColorPicker from './ColorPicker.svelte';
  import OpacitySlider from './OpacitySlider.svelte';
  import { BACKGROUND_HINTS } from '$lib/components/background/backgroundCapabilities';
  import AmountField from '$lib/components/shared/AmountField.svelte';
  import { amountProblem, unitText } from '$lib/settings/units';
  import { untrack } from 'svelte';
  import { errorReason } from '$lib/utils/errors';
  import { isSafeBackgroundUrl, cssUrl } from '$lib/components/background/backgroundUrl';
  import { isKnownTransition, isTransitionAlias, randomTransition, slideshowTransition, type TransitionName } from '$lib/components/background/backgroundTransitions';
  import { folderColourFromBackground } from '$lib/components/background/legacyFolderColour';
  import {
    slideshowInterval as clampInterval,
    slideshowTransitionDuration as clampDuration,
    INTERVAL_MIN,
    INTERVAL_MAX,
    DURATION_MIN,
    DURATION_MAX,
    DURATION_DEFAULT
  } from '$lib/components/background/backgroundTiming';
  import {
    backgroundCapabilities,
    type BackgroundContext,
    type PictureType
  } from '$lib/components/background/backgroundCapabilities';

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
    /**
     * Folder level, a stored colour background: "Use as folder colour" hands it to the folder
     * dialog, which owns the folder's colour. Without it the button is not offered.
     */
    onUseAsFolderColour?: () => void;
    /** The picture list's "Manage your backgrounds…" link (default on). Off where the host shows its own. */
    manageLink?: boolean;
  }

  let { background, level, runtime, onUseAsFolderColour, onOpenDashboardSettings, manageLink = true }: Props = $props();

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
  // A stored type this level no longer offers (a folder's colour background) keeps
  // rendering and is shown as its own choice — never dropped silently.
  // svelte-ignore state_referenced_locally
  const legacyColour = pictureOrBehind && background?.type === 'color' && !openCaps.pictureTypes.includes('color');
  // svelte-ignore state_referenced_locally
  const legacyColourUse = legacyColour ? folderColourFromBackground(background) : null;
  /** Folder level: no picture of its own (what's behind shows), its own picture, or the stored colour. */
  // svelte-ignore state_referenced_locally
  let folderChoice = $state<'behind' | 'picture' | 'colour'>(
    legacyColour ? 'colour'
    : background?.inherit === true || !(background?.type === 'image' || background?.type === 'slideshow') ? 'behind'
    : 'picture'
  );

  function chooseFolder(c: 'behind' | 'picture' | 'colour') {
    folderChoice = c;
    if (c === 'behind') {
      inheritOn = true;
      // A colour is not a picture to keep: choosing "No picture" removes it (said before Save).
      if (backgroundType === 'color') backgroundType = 'none';
    } else if (c === 'picture') {
      inheritOn = false;
      if (!keptPicture) backgroundType = 'image';
    } else {
      inheritOn = stored.inherit === true;
      backgroundType = 'color';
    }
  }

  const clamp01 = (n: unknown, d: number) =>
    typeof n === 'number' && Number.isFinite(n) ? Math.min(1, Math.max(0, n)) : d;

  // Inherit keeps the stored picture (call 5): the form below still holds it.
  // svelte-ignore state_referenced_locally
  let inheritOn = $state(background?.inherit === true);
  // One show-through opacity per level (call 2), 0–1, default 1.
  // svelte-ignore state_referenced_locally
  let surfaceOpacity = $state(clamp01(background?.opacity, 1));
  /** The table, live: the runtime context and the form's own state (see-through as the slider moves). */
  const caps = $derived(
    backgroundCapabilities(level, runtime, { seeThrough: clamp01(Number(surfaceOpacity), 1) < 1 })
  );

  // Form state initialized from props (intentionally captures initial values)
  // svelte-ignore state_referenced_locally
  let backgroundType = $state<'none' | 'color' | 'image' | 'slideshow'>(
    background?.type || 'none'
  );
  /** The picture controls: always, except where the level is showing what's behind (folders). */
  const showPictureControls = $derived(!pictureOrBehind || folderChoice === 'picture');
  const keptPicture = $derived(backgroundType === 'image' || backgroundType === 'slideshow');
  // svelte-ignore state_referenced_locally
  let backgroundFit = $state<'cover' | 'contain' | 'fill'>(
    background?.fit || 'cover'
  );
  // svelte-ignore state_referenced_locally
  let colorValue = $state(background?.type === 'color' ? background.value || '#1e293b' : '#1e293b');
  /** The colour stored before the dialog opened (null when the background wasn't a colour). */
  // svelte-ignore state_referenced_locally
  const storedColour: string | null = background?.type === 'color' && background.value ? background.value : null;
  // svelte-ignore state_referenced_locally
  let singleImageUrl = $state(background?.type === 'image' ? background.value || '' : '');
  // svelte-ignore state_referenced_locally
  let slideshowImages = $state<string[]>(
    background?.type === 'slideshow' && background.images ? [...background.images] : []
  );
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
    background?.type === 'slideshow' && !isKnownTransition(background.transition) ? String(background.transition) : null;
  // An old name HOPS itself stored (3.0.0's Sample stored "fade") is shown as the effect it stands for
  // and saved under its current name, with no note: it isn't unknown.
  // svelte-ignore state_referenced_locally
  const transitionRenamed = background?.type === 'slideshow' && isTransitionAlias(background.transition);

  let currentRandomTransition = $state(randomTransition());
  // Resolves 'random' to a concrete transition for the preview render.
  // Without this the preview was applying class transition-random, which
  // has no CSS rule, so nothing animated.
  let effectiveTransition = $derived(transitionEffect === 'random' ? currentRandomTransition : transitionEffect);
  // svelte-ignore state_referenced_locally
  let transitionDuration = $state(clampDuration(background?.transitionDuration));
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
    background?.type === 'slideshow' && background.interval !== undefined && background.interval !== clampInterval(background.interval)
      ? String(background.interval) : null;
  // svelte-ignore state_referenced_locally
  const durationNormalised =
    background?.type === 'slideshow' && background.transitionDuration !== undefined && background.transitionDuration !== transitionDuration
      ? String(background.transitionDuration) : null;
  // svelte-ignore state_referenced_locally
  let overlayOpacity = $state(background?.overlayOpacity ?? 0.7);
  // svelte-ignore state_referenced_locally
  let overlayBlur = $state(background?.overlayBlur ?? 10);

  // Exact round trip: Save starts from the stored background (unknown keys and
  // fields the current type doesn't use are kept) and writes only what the form
  // changed — so opening and saving without a change gives back an equal object.
  // svelte-ignore state_referenced_locally
  const stored: Readonly<Background> = background ? JSON.parse(JSON.stringify(background)) : {};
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
  /** Saved slideshow entries the renderer would refuse (legacy data): shown, never re-saved silently. */
  const unsafeImages = $derived(slideshowImages.filter((u) => !isSafeBackgroundUrl(u)));
  // Visible problems (no silent failures): a stored picture that can't be used. (A refused Save is the
  // host's to show: build() returns it.)
  const URL_RULE = "That can't be used as a background. Choose another below, or add one From address.";
  const singleUrlBad = $derived(singleImageUrl.trim() !== '' && !isSafeBackgroundUrl(singleImageUrl.trim()));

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
  let curtainAnimating = $state(false);

  // The picture list (Settings › Backgrounds' own, in choose mode).
  let pictureList = $state<BackgroundList | null>(null);
  /** A picture's name for the Chosen line: yours or a built-in one, else its address. */
  let listMine = $state<Picture[]>([]);
  function pictureName(url: string): string {
    return listMine.find((p) => p.url === url)?.name ?? BACKGROUND_PRESETS.find((p) => p.url === url)?.name ?? url;
  }

  /** After the shared delete: drop it from this background's choices. */
  function imageDeleted(image: { id: string; url: string }) {
    slideshowImages = slideshowImages.filter(url => url !== image.url);
    if (singleImageUrl === image.url) {
      singleImageUrl = '';
    }
  }

  // ── Not copied into HOPS yet (Task 155): HOPS copies every background that arrives as a web
  // address into HOPS by itself (on import, and once when it was updated). One it couldn't copy is
  // still a web address here: it keeps the mark, with why (GET /api/backgrounds/web-addresses), and
  // Retry copies it now (the From address fetcher) and uses the copy.
  const outsideSlides = $derived(slideshowImages.filter((u) => isOutsideBackground(u)));
  const outsideNow = $derived(
    backgroundType === 'image' ? (isOutsideBackground(singleImageUrl) ? [singleImageUrl.trim()] : []) : backgroundType === 'slideshow' ? outsideSlides : []
  );
  let copying = $state(false);
  let copyProblems = $state<string[]>([]);
  /** Why each address couldn't be copied, as HOPS last tried (absent: not known). */
  let notCopiedWhy = $state<Record<string, string>>({});
  let whyLoaded = false;

  $effect(() => {
    if (outsideNow.length === 0 || whyLoaded) return;
    whyLoaded = true;
    untrack(() => {
      getBackgroundWebAddresses()
        .then((r) => {
          const why: Record<string, string> = {};
          for (const a of r.addresses) if (a.reason) why[a.url] = a.reason;
          notCopiedWhy = why;
        })
        .catch((e) => {
          copyProblems = [`Couldn't read why ${outsideNow.length === 1 ? 'this background is' : 'these backgrounds are'} not copied into HOPS yet: ${errorReason(e).replace(/[.\s]*$/, '.')} Retry still works.`];
        });
    });
  });

  /** The mark's words for one address. */
  function markText(url: string): string {
    return `${notCopiedText(notCopiedWhy[url.trim()])} Until a copy works, only the colour behind it shows. Click Retry to copy it into HOPS now.`;
  }

  /** Retry: copy every web address this background uses into HOPS now, and use the copies. */
  async function tryAgainCopy() {
    const urls = [...outsideNow];
    if (urls.length === 0) return;
    copying = true;
    copyProblems = [];
    let last = '';
    try {
      const res = await copyBackgroundsIntoHops(urls);
      if (backgroundType === 'image') {
        const got = res.copied[singleImageUrl.trim()];
        if (got) singleImageUrl = last = got;
      } else {
        slideshowImages = slideshowImages.map((u) => {
          const got = res.copied[u];
          if (got) last = got;
          return got ?? u;
        });
      }
      notCopiedWhy = { ...notCopiedWhy, ...res.failed };
      copyProblems = Object.entries(res.failed).map(([url, why]) => `Couldn't copy "${maskUrlSecrets(url)}" into HOPS: ${why.replace(/[.\s]*$/, '.')} Check that the address opens in your browser, then click Retry.`);
      if (res.notTried?.length) copyProblems = [...copyProblems, notTriedWords(res.notTried.length, 'background', 'Retry')];
    } catch (e) {
      copyProblems = [`Couldn't copy into HOPS: ${errorReason(e).replace(/[.\s]*$/, '.')} Click Retry.`];
    } finally {
      copying = false;
    }
    if (last) await pictureList?.added(last);
  }

  function handleToggleImage(image: Picture) {
    if (backgroundType === 'slideshow') {
      // Toggle: add if not present, remove if present
      if (slideshowImages.includes(image.url)) {
        slideshowImages = slideshowImages.filter(url => url !== image.url);
      } else {
        slideshowImages = [...slideshowImages, image.url];
      }
    } else if (backgroundType === 'image') {
      singleImageUrl = image.url;
    }
  }

  function handleRemoveFromSlideshow(index: number) {
    slideshowImages = slideshowImages.filter((_, i) => i !== index);
  }

  /** The picture the form describes (undefined for None), or a reason it can't be saved. */
  function buildPicture(): { bg?: Background; problem?: string } {
    // None, untouched, on a stored form with no type (e.g. the bare inherit form): keep it as is.
    const base: Background = { ...stored };
    delete base.inherit;
    if (backgroundType === 'none') {
      return initial.type === 'none' && Object.keys(base).length > 0 ? { bg: base } : {};
    }

    const out: Background = base;
    const typeChanged = backgroundType !== initial.type;
    // The form owns a field when the user changed it, or when the type changed (then every
    // field the new type uses comes from the form). Fields the type doesn't use are kept.
    const owns = (changed: boolean) => typeChanged || changed;
    out.type = backgroundType as 'color' | 'image' | 'slideshow';
    if (owns(backgroundFit !== initial.fit)) out.fit = backgroundFit;
    const op = clamp01(Number(surfaceOpacity), 1);
    // Write the opacity when the user moved it, or when the stored value needed clamping.
    if (op !== initial.opacity || (stored.opacity !== undefined && stored.opacity !== op)) out.opacity = op;

    if (backgroundType === 'color') {
      if (owns(colorValue !== initial.color)) out.value = colorValue;
    } else if (backgroundType === 'image') {
      const url = singleImageUrl.trim();
      if (!url) return { problem: 'Choose a background: Choose on a background below, or upload one, or add one From address.' };
      if (!isSafeBackgroundUrl(url)) return { problem: URL_RULE };
      if (owns(singleImageUrl !== initial.image)) out.value = url;
    } else if (backgroundType === 'slideshow') {
      if (slideshowImages.length === 0) return { problem: 'A slideshow needs at least one image.' };
      if (slideshowImages.length > MAX_IMAGES) return { problem: `A slideshow can have at most ${MAX_IMAGES} images.` };
      if (unsafeImages.length > 0) {
        return { problem: `${countWords(unsafeImages.length, 'saved slideshow image')} can't be used (marked below); remove ${unsafeImages.length === 1 ? 'it' : 'them'} to save.` };
      }
      const imagesChanged =
        slideshowImages.length !== initial.images.length || slideshowImages.some((u, i) => u !== initial.images[i]);
      if (owns(imagesChanged)) out.images = [...slideshowImages];
      // A typed interval outside its range is refused (never clamped). A stored one that needed clamping is
      // shown clamped with a note and written clamped. A control that isn't shown never writes.
      if (caps.interval && intervalProblem) return { problem: `Rotation interval: ${intervalProblem}` };
      transitionDuration = clampDuration(Number(transitionDuration));
      if (caps.interval && (owns(slideshowInterval !== initial.interval) || intervalNormalised !== null)) {
        out.interval = slideshowInterval;
      }
      if (caps.transitionPicker && (owns(transitionEffect !== initial.transition) || transitionNormalised !== null || transitionRenamed)) {
        out.transition = transitionEffect;
      }
      if (caps.duration && (owns(transitionDuration !== initial.transitionDuration) || durationNormalised !== null)) {
        out.transitionDuration = transitionDuration;
      }
    }
    // No overlay or blur of its own here (folders, call 1): the picker never writes them.
    if (caps.overlay && (backgroundType === 'image' || backgroundType === 'slideshow')) {
      if (owns(overlayOpacity !== initial.overlayOpacity)) out.overlayOpacity = overlayOpacity;
      if (owns(overlayBlur !== initial.overlayBlur)) out.overlayBlur = overlayBlur;
    }
    return { bg: out };
  }

  /**
   * What Save stores: the background the form describes (undefined = none of this level's own), or
   * the reason it can't be saved. The kept picture is checked even while Inherit is on, so turning
   * Inherit off later never brings back something unusable (and nothing is dropped silently).
   */
  export function build(): { ok: true; value: Background | undefined } | { ok: false; problem: string } {
    if (pictureOrBehind) {
      // The stored colour background, untouched: kept exactly (switched on or off).
      if (folderChoice === 'colour') return { ok: true, value: background ? { ...stored } : undefined };
      // No picture of its own and none kept: the bare inherit form round-trips; otherwise nothing.
      if (folderChoice === 'behind' && !keptPicture) {
        const bare = stored.inherit === true && !stored.type;
        return { ok: true, value: bare ? { ...stored } : undefined };
      }
    }
    const { bg, problem } = buildPicture();
    if (problem) return { ok: false, problem: inheritOn ? `The kept background can't be saved: ${problem}` : problem };
    // Off but kept (call 5): { inherit: true, …picture }; None + Inherit = the bare inherit form.
    if (inheritOn) return { ok: true, value: bg ? { ...bg, inherit: true } : { inherit: true } };
    // None without Inherit = no background of this level's own.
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
      previewLayer1Image = slideshowImages[0];
      previewLayer1Visible = true;
      curtainPreviousImage = slideshowImages[0];

      const previewInterval = 5000;
      previewIntervalId = setInterval(() => {
        // For curtain effect, capture the current image before switching
        const currentImage = previewLayer1Visible ? previewLayer1Image : previewLayer2Image;

        // If 'random' is selected, pick a new concrete transition for this cycle.
        // Must do this BEFORE checking effectiveTransition below so the curtain
        // detection picks up the freshly-rolled value.
        if (transitionEffect === 'random') {
          currentRandomTransition = randomTransition();
        }

        previewIndex = (previewIndex + 1) % slideshowImages.length;
        const nextImage = slideshowImages[previewIndex];

        if (previewLayer1Visible) {
          previewLayer2Image = nextImage;
          previewLayer2KenBurns = (previewLayer2KenBurns + 2) % 4;
        } else {
          previewLayer1Image = nextImage;
          previewLayer1KenBurns = (previewLayer1KenBurns + 2) % 4;
        }

        // Trigger curtain animation if curtain effect is currently in use
        // (configured directly OR rolled by random this cycle).
        if (effectiveTransition === 'curtain') {
          curtainPreviousImage = currentImage;
          curtainAnimating = true;
          setTimeout(() => {
            curtainAnimating = false;
          }, clampDuration(transitionDuration) * 1000);
        }

        previewLayer1Visible = !previewLayer1Visible;
      }, previewInterval);
    } else if (backgroundType === 'slideshow' && slideshowImages.length === 1) {
      previewLayer1Image = slideshowImages[0];
      previewLayer1Visible = true;
    }

    return () => {
      if (previewIntervalId) {
        clearInterval(previewIntervalId);
      }
    };
  });
</script>

<!-- On/off, in plain words per level. Off but kept (call 5): the picture below stays stored
     while the parent's shows. Data: { inherit: true, …picture }. -->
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
  {:else if caps.inherit.kind === 'picture-or-behind'}
    <!-- Pictures only. The folder's colour and opacity are set in Edit folder. -->
    <div class="inherit-radios" role="radiogroup" aria-label={caps.inherit.groupLabel}>
      {#if legacyColour}
        <label class="inherit-radio">
          <input type="radio" name="bg-source" checked={folderChoice === 'colour'} onchange={() => chooseFolder('colour')} />
          <span>Colour background (set the folder colour instead)</span>
        </label>
      {/if}
      <label class="inherit-radio">
        <input type="radio" name="bg-source" checked={folderChoice === 'behind'} onchange={() => chooseFolder('behind')} />
        <span>{caps.inherit.inheritLabel}</span>
      </label>
      <label class="inherit-radio">
        <input type="radio" name="bg-source" checked={folderChoice === 'picture'} onchange={() => chooseFolder('picture')} />
        <span>{caps.inherit.ownLabel}</span>
      </label>
    </div>
    {#if folderChoice === 'colour'}
      <div class="legacy-colour" data-legacy-colour>
        <span class="legacy-swatch" style:background-color={legacyColourUse?.ok ? legacyColourUse.color : undefined} aria-hidden="true"></span>
        <p class="radio-hint-text">
          This folder still has an old-style colour background.
          Folder colours are now set under Colour in Edit folder{#if onUseAsFolderColour && !(legacyColourUse && !legacyColourUse.ok)}: click Use as folder colour to move it there{/if}.
        </p>
        {#if legacyColourUse && !legacyColourUse.ok}
          <p class="radio-hint-text">{legacyColourUse.problem}</p>
        {:else if onUseAsFolderColour}
          <div><Button variant="secondary" size="small" onclick={() => onUseAsFolderColour?.()}>Use as folder colour</Button></div>
        {/if}
      </div>
    {:else if folderChoice === 'behind' && legacyColour}
      <p class="toggle-hint radio-hint" role="status">The colour background is removed when you save.</p>
    {:else if folderChoice === 'behind' && keptPicture}
      <p class="toggle-hint radio-hint" id="bg-inherit-hint">{caps.inherit.keptHint}</p>
      <div class="kept-actions"><Button variant="secondary" size="small" onclick={() => (backgroundType = 'none')}>Remove it</Button></div>
    {/if}
  {:else}
    <div class="inherit-radios" role="radiogroup" aria-label={caps.inherit.groupLabel} aria-describedby={inheritOn ? 'bg-inherit-hint' : undefined}>
      <label class="inherit-radio">
        <input type="radio" name="bg-source" checked={inheritOn} onchange={() => (inheritOn = true)} />
        <span>{caps.inherit.inheritLabel}</span>
      </label>
      <label class="inherit-radio">
        <input type="radio" name="bg-source" checked={!inheritOn} onchange={() => (inheritOn = false)} />
        <span>{caps.inherit.ownLabel}</span>
      </label>
    </div>
    {#if inheritOn}
      <p class="toggle-hint radio-hint" id="bg-inherit-hint">{caps.inherit.keptHint}</p>
    {/if}
  {/if}
</div>

{#if showPictureControls}
<!-- Background type Selection -->
<div class="form-group">
  <!-- svelte-ignore a11y_label_has_associated_control -->
  <label id="bg-type-label">{caps.typeLabel} {#if inheritOn}<span class="label-hint">(kept, not shown while inheriting)</span>{/if}</label>
  <div class="type-buttons" role="group" aria-labelledby="bg-type-label">
    {#each caps.pictureTypes as t (t)}
      <button class="type-btn" class:active={backgroundType === t} onclick={() => (backgroundType = t)}>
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

<!-- Image fit Option -->
{#if caps.fit && (backgroundType === 'image' || backgroundType === 'slideshow')}
  <div class="form-group">
    <!-- svelte-ignore a11y_label_has_associated_control -->
    <label id="image-fit-label">Image fit</label>
    <div class="fit-buttons" role="group" aria-labelledby="image-fit-label" aria-describedby="image-fit-hint">
      <button class="fit-btn" class:active={backgroundFit === 'cover'} onclick={() => backgroundFit = 'cover'}>
        <Icon icon="mdi:arrow-expand-all" width="20" />
        <span>Cover</span>
      </button>
      <button class="fit-btn" class:active={backgroundFit === 'contain'} onclick={() => backgroundFit = 'contain'}>
        <Icon icon="mdi:fit-to-screen" width="20" />
        <span>Contain</span>
      </button>
      <button class="fit-btn" class:active={backgroundFit === 'fill'} onclick={() => backgroundFit = 'fill'}>
        <Icon icon="mdi:arrow-expand" width="20" />
        <span>Fill</span>
      </button>
    </div>
    <p class="hint" id="image-fit-hint">{BACKGROUND_HINTS.fit[backgroundFit]}</p>
  </div>
{/if}

<!-- One show-through opacity for this level's surface (call 2). -->
{#if caps.opacity && backgroundType !== 'none'}
  <OpacitySlider
    id="bg-opacity"
    label={caps.opacityLabel}
    opacity={Number(surfaceOpacity)}
    defaultValue={1}
    resetValue={1}
    hint={BACKGROUND_HINTS.opacity(caps.opacityNoun)}
    onSelect={(v) => (surfaceOpacity = v ?? 1)}
  />
{/if}

<!-- Overlay darkness and blur, where the level has its own (not folders: one overlay, at canvas level — call 1;
     not a see-through tab: the canvas overlay then comes from the dashboard). -->
{#if caps.overlayNote === 'seeThroughTab' && (backgroundType === 'image' || backgroundType === 'slideshow')}
  <div class="info-box bg-note" role="note" data-overlay-note>
    <Icon icon="mdi:information-outline" width="18" />
    <div>
      <p>A see-through tab uses the dashboard's darkness and blur.</p>
      <p>This tab's own darkness and blur are kept for when it is solid again.</p>
    </div>
  </div>
{/if}
{#if caps.overlay && (backgroundType === 'image' || backgroundType === 'slideshow')}
  <OpacitySlider
    id="bg-overlay-darkness"
    label="Overlay darkness"
    opacity={overlayOpacity}
    defaultValue={0.7}
    resetValue={0.7}
    minLabel="Clear"
    maxLabel="Dark"
    hint={BACKGROUND_HINTS.overlayDarkness}
    onSelect={(v) => (overlayOpacity = v ?? 0.7)}
  />
  <OpacitySlider
    id="bg-overlay-blur"
    label="Overlay blur"
    opacity={overlayBlur}
    defaultValue={10}
    resetValue={10}
    amount
    min={0}
    max={20}
    minLabel="None"
    maxLabel="Heavy"
    hint={BACKGROUND_HINTS.overlayBlur}
    onSelect={(v) => (overlayBlur = v ?? 10)}
  />
{/if}

<!-- The chosen picture (one picture): what it is, and whether it is kept in HOPS. -->
{#if backgroundType === 'image'}
  <div class="form-group" data-chosen-picture>
    <span class="label-text">Chosen background</span>
    {#if !singleImageUrl.trim()}
      <p class="muted chosen-none">No background chosen yet. Click Choose on a background below, upload one, or add one From address.</p>
    {:else if singleUrlBad}
      <p class="field-error" role="alert">{URL_RULE}</p>
    {:else}
      <div class="chosen">
        {#if isOutsideBackground(singleImageUrl)}
          <!-- Never loaded from the other site (Task 166): the picture's place, with the mark beside it. -->
          <span class="chosen-preview not-copied-preview" role="img" aria-label="Not copied into HOPS yet, so it isn't shown" title="Not copied into HOPS yet, so it isn't shown"><Icon icon="mdi:image-off-outline" width="32" /></span>
        {:else}
          <img class="chosen-preview" src={presetUrl(singleImageUrl)} alt={`Preview of ${pictureName(singleImageUrl)}`} />
        {/if}
        <div class="chosen-meta">
          <span class="chosen-name">{pictureName(singleImageUrl)}</span>
          {#if isOutsideBackground(singleImageUrl)}
            <span><SourceTag text={NOT_COPIED} /></span>
            <p class="muted small online-tip" data-not-copied>{markText(singleImageUrl)}</p>
            <div><ActionButton action="retry" small busy={copying} onclick={() => void tryAgainCopy()} /></div>
          {/if}
        </div>
      </div>
    {/if}
    {#each copyProblems as p (p)}<p class="field-error" role="alert">{p}</p>{/each}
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
        {#if !intervalUsable}This slideshow's saved interval isn't a number HOPS can use, so it now changes every {clampInterval(background?.interval)} seconds. Save to keep that.{:else}This slideshow was set to change every {intervalNormalised} {Number(intervalNormalised) === 1 ? 'second' : 'seconds'}, {Number(intervalNormalised) < INTERVAL_MIN ? 'faster' : 'slower'} than HOPS allows, so it now changes every {clampInterval(background?.interval)} seconds. Save to keep that.{/if}
      </p>
    {/if}
  </div>
  {/if}

  {#if caps.transitionPicker}
  <div class="form-group">
    <!-- svelte-ignore a11y_label_has_associated_control -->
    <label id="transition-effect-label">Transition effect</label>
    <div class="transition-buttons" role="group" aria-labelledby="transition-effect-label" aria-describedby="transition-effect-hint">
      <button class="transition-btn" class:active={transitionEffect === 'crossfade'} onclick={() => transitionEffect = 'crossfade'}>
        <Icon icon="mdi:blur" width="20" />
        <span>Crossfade</span>
      </button>
      <button class="transition-btn" class:active={transitionEffect === 'slide'} onclick={() => transitionEffect = 'slide'}>
        <Icon icon="mdi:arrow-right-bold" width="20" />
        <span>Slide</span>
      </button>
      <button class="transition-btn" class:active={transitionEffect === 'slide-up'} onclick={() => transitionEffect = 'slide-up'}>
        <Icon icon="mdi:arrow-up-bold" width="20" />
        <span>Slide up</span>
      </button>
      <button class="transition-btn" class:active={transitionEffect === 'slide-down'} onclick={() => transitionEffect = 'slide-down'}>
        <Icon icon="mdi:arrow-down-bold" width="20" />
        <span>Slide down</span>
      </button>
      <button class="transition-btn" class:active={transitionEffect === 'zoom'} onclick={() => transitionEffect = 'zoom'}>
        <Icon icon="mdi:magnify-plus" width="20" />
        <span>Zoom in</span>
      </button>
      <button class="transition-btn" class:active={transitionEffect === 'zoom-out'} onclick={() => transitionEffect = 'zoom-out'}>
        <Icon icon="mdi:magnify-minus" width="20" />
        <span>Zoom out</span>
      </button>
      <button class="transition-btn" class:active={transitionEffect === 'fade-black'} onclick={() => transitionEffect = 'fade-black'}>
        <Icon icon="mdi:circle" width="20" />
        <span>Fade black</span>
      </button>
      <button class="transition-btn" class:active={transitionEffect === 'blur'} onclick={() => transitionEffect = 'blur'}>
        <Icon icon="mdi:blur-radial" width="20" />
        <span>Blur</span>
      </button>
      <button class="transition-btn" class:active={transitionEffect === 'flip'} onclick={() => transitionEffect = 'flip'}>
        <Icon icon="mdi:rotate-3d-variant" width="20" />
        <span>Flip</span>
      </button>
      <button class="transition-btn" class:active={transitionEffect === 'swirl'} onclick={() => transitionEffect = 'swirl'}>
        <Icon icon="mdi:rotate-right" width="20" />
        <span>Swirl</span>
      </button>
      <button class="transition-btn" class:active={transitionEffect === 'wipe'} onclick={() => transitionEffect = 'wipe'}>
        <Icon icon="mdi:chevron-double-right" width="20" />
        <span>Wipe</span>
      </button>
      <button class="transition-btn" class:active={transitionEffect === 'curtain'} onclick={() => transitionEffect = 'curtain'}>
        <Icon icon="mdi:curtains" width="20" />
        <span>Curtain</span>
      </button>
      <button class="transition-btn" class:active={transitionEffect === 'circle'} onclick={() => transitionEffect = 'circle'}>
        <Icon icon="mdi:circle-outline" width="20" />
        <span>Circle</span>
      </button>
      <button class="transition-btn" class:active={transitionEffect === 'diamond'} onclick={() => transitionEffect = 'diamond'}>
        <Icon icon="mdi:rhombus-outline" width="20" />
        <span>Diamond</span>
      </button>
      <button class="transition-btn" class:active={transitionEffect === 'dissolve'} onclick={() => transitionEffect = 'dissolve'}>
        <Icon icon="mdi:grain" width="20" />
        <span>Dissolve</span>
      </button>
      <button class="transition-btn" class:active={transitionEffect === 'flash'} onclick={() => transitionEffect = 'flash'}>
        <Icon icon="mdi:white-balance-sunny" width="20" />
        <span>Flash</span>
      </button>
      <button class="transition-btn" class:active={transitionEffect === 'glitch'} onclick={() => transitionEffect = 'glitch'}>
        <Icon icon="mdi:television-classic" width="20" />
        <span>Glitch</span>
      </button>
      {#if caps.kenBurns}
      <button class="transition-btn" class:active={transitionEffect === 'kenburns'} onclick={() => transitionEffect = 'kenburns'}>
        <Icon icon="mdi:movie" width="20" />
        <span>Ken Burns</span>
      </button>
      {/if}
      <button class="transition-btn" class:active={transitionEffect === 'none'} onclick={() => transitionEffect = 'none'}>
        <Icon icon="mdi:flash-off" width="20" />
        <span>Instant</span>
      </button>
      <button class="transition-btn special" class:active={transitionEffect === 'random'} onclick={() => transitionEffect = 'random'}>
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
      resetValue={DURATION_DEFAULT}
      amount
      unit="s"
      min={DURATION_MIN}
      max={DURATION_MAX}
      step={0.5}
      minLabel="Quick"
      maxLabel="Slow"
      hint={BACKGROUND_HINTS.duration}
      disabled={transitionEffect === 'none'}
      onSelect={(v) => (transitionDuration = v ?? DURATION_DEFAULT)}
    />
    {#if durationNormalised !== null}
      <p class="alert-warning field-note" role="status">
        {#if !durationUsable}This slideshow's saved transition time isn't a number HOPS can use, so it now takes {clampDuration(background?.transitionDuration)} seconds. Save to keep that.{:else}This slideshow's transition was set to take {durationNormalised} {Number(durationNormalised) === 1 ? 'second' : 'seconds'}, {Number(durationNormalised) < DURATION_MIN ? 'shorter' : 'longer'} than HOPS allows, so it now takes {clampDuration(background?.transitionDuration)} seconds. Save to keep that.{/if}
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
          class:kenburns-0={effectiveTransition === 'kenburns' && previewLayer1KenBurns === 0}
          class:kenburns-1={effectiveTransition === 'kenburns' && previewLayer1KenBurns === 1}
          class:kenburns-2={effectiveTransition === 'kenburns' && previewLayer1KenBurns === 2}
          class:kenburns-3={effectiveTransition === 'kenburns' && previewLayer1KenBurns === 3}
          style:background-image={previewLayer1Image ? cssUrl(previewLayer1Image) : 'none'}
          style:--transition-duration="{transitionDuration}s"
        ></div>
        <div
          class="preview-layer layer-2 transition-{effectiveTransition}"
          class:visible={!previewLayer1Visible}
          class:kenburns-0={effectiveTransition === 'kenburns' && previewLayer2KenBurns === 0}
          class:kenburns-1={effectiveTransition === 'kenburns' && previewLayer2KenBurns === 1}
          class:kenburns-2={effectiveTransition === 'kenburns' && previewLayer2KenBurns === 2}
          class:kenburns-3={effectiveTransition === 'kenburns' && previewLayer2KenBurns === 3}
          style:background-image={previewLayer2Image ? cssUrl(previewLayer2Image) : 'none'}
          style:--transition-duration="{transitionDuration}s"
        ></div>
        <!-- Curtain overlay: shows the previous image splitting apart -->
        {#if effectiveTransition === 'curtain' && curtainAnimating}
          <div
            class="curtain-overlay"
            style:--transition-duration="{transitionDuration}s"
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
      </div>
    </div>
  {/if}

  <div class="form-group">
    <!-- svelte-ignore a11y_label_has_associated_control -->
    <label id="selected-images-label">Selected images ({formatCount(slideshowImages.length)})</label>
    {#if slideshowImages.length > 0}
      <div class="selected-images" aria-labelledby="selected-images-label">
        {#each slideshowImages as imageUrl, index}
          <div class="selected-image" class:unsafe={!isSafeBackgroundUrl(imageUrl)}>
            {#if isSafeBackgroundUrl(imageUrl)}
              {#if isOutsideBackground(imageUrl)}
                <!-- Never loaded from the other site (Task 166). -->
                <span class="not-copied-preview" role="img" aria-label="Slide {index + 1}: not copied into HOPS yet, so it isn't shown"><Icon icon="mdi:image-off-outline" width="28" /></span>
                <span class="slide-online" title={markText(imageUrl)}><SourceTag text={NOT_COPIED} /></span>
              {:else}
                <img src={presetUrl(imageUrl)} alt="Slide {index + 1}" />
              {/if}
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
      <EmptyState text="No backgrounds chosen yet. Click Add to slideshow on backgrounds below, upload your own, or add one From address." />
    {/if}
    {#if unsafeImages.length > 0}
      <p class="field-error" role="alert">
        {unsafeImages.length === 1 ? 'This saved image' : `${formatCount(unsafeImages.length)} saved images`} can't be used as a background
        (not http(s), /backgrounds/… or /presets/…): {unsafeImages.slice(0, 3).join(', ')}{unsafeImages.length > 3 ? ', …' : ''}. Remove {unsafeImages.length === 1 ? 'it' : 'them'} to save.
      </p>
    {/if}
    {#if outsideSlides.length > 0}
      <div class="muted small online-tip" data-not-copied>
        <p>HOPS couldn't copy {outsideSlides.length === 1 ? 'one background' : `${formatCount(outsideSlides.length)} backgrounds`} in this slideshow into HOPS yet, so the slideshow skips {outsideSlides.length === 1 ? 'it' : 'them'} until a copy works (HOPS never loads a background from another site). Click Retry to try again:</p>
        <ul>
          {#each outsideSlides as u (u)}<li>{maskUrlSecrets(u)}: {notCopiedWhy[u] ? notCopiedWhy[u].replace(/[.\s]*$/, '.') : "HOPS hasn't tried to copy it yet."}</li>{/each}
        </ul>
      </div>
      <div><ActionButton action="retry" small busy={copying} onclick={() => void tryAgainCopy()} /></div>
    {/if}
    {#each copyProblems as p (p)}<p class="field-error" role="alert">{p}</p>{/each}
  </div>
{/if}

<!-- The pictures to choose from: Settings › Backgrounds' own list (BackgroundList) in choose mode. -->
{#if backgroundType === 'image' || backgroundType === 'slideshow'}
  <div class="gallery-section" data-picture-list>
    <BackgroundList
      bind:this={pictureList}
      mode="choose"
      selected={backgroundType === 'slideshow' ? slideshowImages : singleImageUrl ? [singleImageUrl] : []}
      multiple={backgroundType === 'slideshow'}
      onchoose={handleToggleImage}
      ondeleted={imageDeleted}
      bind:mine={listMine}
      dialogZ="var(--z-modal-critical)"
    >
      {#snippet belowToolbar()}
        <!-- Categories are renamed and deleted on Settings › Backgrounds (the one rule for pickers): a new
             browser tab, so this dialog and its unsaved changes stay as they are. -->
        {#if manageLink}<ManageLink to="backgrounds" />{/if}
      {/snippet}
    </BackgroundList>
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
  .kept-actions {
    margin-top: 0.35rem;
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

  .legacy-colour {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem 0.75rem;
    margin-top: 0.75rem;
  }
  .legacy-swatch {
    width: 1.5rem;
    height: 1.5rem;
    border-radius: 0.25rem;
    border: 1px solid var(--text-secondary);
    flex-shrink: 0;
  }
  .radio-hint-text {
    margin: 0;
    flex: 1 1 16rem;
    font-size: var(--font-small);
    color: var(--text-secondary);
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
    --bgsec-error-text: var(--color-error-text);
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

  /* The chosen picture (one picture): its preview, its name, and the Not copied into HOPS yet mark when it is still a web address. */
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

  .chosen-none,
  .online-tip {
    margin: 0;
  }

  .muted {
    color: var(--text-secondary);
  }

  .small {
    font-size: var(--font-small);
  }

  .slide-online {
    position: absolute;
    left: 0.25rem;
    bottom: 0.25rem;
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
    transition: opacity calc(var(--transition-duration, 1.5s) / 2) ease-in-out;
  }

  .preview-layer.transition-fade-black.visible {
    opacity: 1;
    animation: fadeBlackPreview var(--transition-duration, 1.5s) ease-in-out;
  }

  @keyframes fadeBlackPreview {
    0% { opacity: 0; }
    40% { opacity: 0; }
    100% { opacity: 1; }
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

  .preview-layer.transition-wipe {
    opacity: 1;
    clip-path: inset(0 100% 0 0);
    transition: clip-path var(--transition-duration, 1.5s) ease-in-out;
  }

  .preview-layer.transition-wipe.visible {
    opacity: 1;
    clip-path: inset(0 0 0 0);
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
    transition: opacity 1.5s ease-in-out;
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
