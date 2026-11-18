<script lang="ts" module>
  /** Per-level wording. The dialog title lives here; the on/off wording is in the markup. */
  export const LEVEL_TEXT = {
    dashboard: { title: 'Dashboard background' },
    tab: { title: 'Tab background' },
    folder: { title: 'Folder background' }
  } as const;
</script>

<script lang="ts">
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
  import CategoryAddForm from './CategoryAddForm.svelte';
  import Button from '$lib/components/shared/Button.svelte';
  import SourceTag from '$lib/components/shared/SourceTag.svelte';
  import { BACKGROUND_ONLINE_ONLY_TIP, isOutsideBackground, UPLOADED_BACKGROUND_CATEGORY } from '$lib/backgrounds/backgroundManage';
  import { addBackgroundCategory } from '$lib/backgrounds/backgroundCategories';
  import { ONLINE_ONLY } from '$lib/icons/packagedIcons';
  import { nameFromAddress } from '$lib/icons/iconManage';
  import Icon from '@iconify/svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import { ACTIONS } from '../shared/actions';
  import { BACKGROUND_PRESETS } from '$lib/constants/backgrounds';
  import { addBackgroundFromAddress, previewBackgroundFromAddress, type BackgroundCategory } from '$lib/utils/api';
  import ColorPicker from './ColorPicker.svelte';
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
    DURATION_MAX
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
  let slideshowInterval = $state(clampInterval(background?.interval));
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
  // svelte-ignore state_referenced_locally
  const intervalNormalised =
    background?.type === 'slideshow' && background.interval !== undefined && background.interval !== slideshowInterval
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
  const URL_RULE = "That picture can't be used as a background. Choose another below, or add one From address.";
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

  // The picture list (Settings › Backgrounds' own, in choose mode): its categories, for the add form.
  let pictureList = $state<BackgroundList | null>(null);
  let listCategories = $state<BackgroundCategory[]>([]);
  let uploadCategory = $state(UPLOADED_BACKGROUND_CATEGORY);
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

  // ── Online only: a picture that points at another site (an older background, or a stored address).
  // Copy into HOPS fetches it once into Your backgrounds (the From address route) and uses that copy.
  const outsideSlides = $derived(slideshowImages.filter((u) => isOutsideBackground(u)));
  let copying = $state(false);
  let copyProblems = $state<string[]>([]);

  async function copyOne(url: string): Promise<string> {
    const prev = await previewBackgroundFromAddress(url);
    const saved = await addBackgroundFromAddress(prev.dataUrl, nameFromAddress(url) || 'Background', UPLOADED_BACKGROUND_CATEGORY);
    return saved.url;
  }

  /** Copy into HOPS: every online-only picture this background uses (the one, or the slideshow's). */
  async function copyIntoHops() {
    copying = true;
    copyProblems = [];
    const problems: string[] = [];
    let last = '';
    try {
      if (backgroundType === 'image') {
        const url = singleImageUrl.trim();
        try {
          last = await copyOne(url);
          singleImageUrl = last;
        } catch (e) {
          problems.push(`Couldn't copy "${url}" into HOPS: ${errorReason(e).replace(/[.\s]*$/, ".")} Check that the address opens in your browser, then click Copy into HOPS again.`);
        }
      } else {
        for (const url of outsideSlides) {
          try {
            const copied = await copyOne(url);
            slideshowImages = slideshowImages.map((u) => (u === url ? copied : u));
            last = copied;
          } catch (e) {
            problems.push(`Couldn't copy "${url}" into HOPS: ${errorReason(e).replace(/[.\s]*$/, ".")} Check that the address opens in your browser, then click Copy into HOPS again.`);
          }
        }
      }
    } finally {
      copying = false;
      copyProblems = problems;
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
      if (!url) return { problem: 'Choose a picture: Choose on a picture below, or upload one, or add one From address.' };
      if (!isSafeBackgroundUrl(url)) return { problem: URL_RULE };
      if (owns(singleImageUrl !== initial.image)) out.value = url;
    } else if (backgroundType === 'slideshow') {
      if (slideshowImages.length === 0) return { problem: 'A slideshow needs at least one image.' };
      if (slideshowImages.length > MAX_IMAGES) return { problem: `A slideshow can have at most ${MAX_IMAGES} images.` };
      if (unsafeImages.length > 0) {
        return { problem: `${unsafeImages.length} saved slideshow ${unsafeImages.length === 1 ? 'image' : 'images'} can't be used (marked below); remove ${unsafeImages.length === 1 ? 'it' : 'them'} to save.` };
      }
      const imagesChanged =
        slideshowImages.length !== initial.images.length || slideshowImages.some((u, i) => u !== initial.images[i]);
      if (owns(imagesChanged)) out.images = [...slideshowImages];
      // Clamped; written when changed, or when the stored value needed clamping.
      // A control that isn't shown never writes: its stored value is kept exactly.
      slideshowInterval = clampInterval(Number(slideshowInterval));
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
    if (problem) return { ok: false, problem: inheritOn ? `The kept picture can't be saved: ${problem}` : problem };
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
      <span class="toggle-text" id="bg-inherit-label">{caps.inherit.ownLabel}</span>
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
          <button type="button" class="use-colour-btn" onclick={() => onUseAsFolderColour?.()}>Use as folder colour</button>
        {/if}
      </div>
    {:else if folderChoice === 'behind' && legacyColour}
      <p class="toggle-hint radio-hint" role="status">The colour background is removed when you save.</p>
    {:else if folderChoice === 'behind' && keptPicture}
      <p class="toggle-hint radio-hint" id="bg-inherit-hint">{caps.inherit.keptHint}</p>
      <button type="button" class="remove-kept-btn" onclick={() => (backgroundType = 'none')}>Remove it</button>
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
    <div class="fit-buttons" role="group" aria-labelledby="image-fit-label">
      <button class="fit-btn" class:active={backgroundFit === 'cover'} onclick={() => backgroundFit = 'cover'} title="Cover - Image covers entire area (may crop)">
        <Icon icon="mdi:arrow-expand-all" width="20" />
        <span>Cover</span>
      </button>
      <button class="fit-btn" class:active={backgroundFit === 'contain'} onclick={() => backgroundFit = 'contain'} title="Contain - Entire image visible (may have bars)">
        <Icon icon="mdi:fit-to-screen" width="20" />
        <span>Contain</span>
      </button>
      <button class="fit-btn" class:active={backgroundFit === 'fill'} onclick={() => backgroundFit = 'fill'} title="Fill - Stretch to fill (may distort)">
        <Icon icon="mdi:arrow-expand" width="20" />
        <span>Fill</span>
      </button>
    </div>
  </div>
{/if}

<!-- One show-through opacity for this level's surface (call 2). -->
{#if caps.opacity && backgroundType !== 'none'}
  <div class="form-group">
    <div class="slider-header">
      <label for="bg-opacity">{caps.opacityLabel}: {Math.round(Number(surfaceOpacity) * 100)}%</label>
      <button type="button" class="reset-link" onclick={() => surfaceOpacity = 1}><Icon icon={ACTIONS.reset.icon} width="14" />{ACTIONS.reset.label}</button>
    </div>
    <input id="bg-opacity" type="range" min="0" max="1" step="0.05" bind:value={surfaceOpacity} aria-describedby="bg-opacity-hint" />
    <div class="slider-labels">
      <span>See-through</span>
      <span>Solid</span>
    </div>
    <p class="slider-hint" id="bg-opacity-hint">Lower lets what is behind this {caps.opacityNoun} show through.</p>
  </div>
{/if}

<!-- Overlay darkness and blur, where the level has its own (not folders: one overlay, at canvas level — call 1;
     not a see-through tab: the canvas overlay then comes from the dashboard). -->
{#if caps.overlayNote === 'seeThroughTab' && (backgroundType === 'image' || backgroundType === 'slideshow')}
  <p class="overlay-note" role="note" data-overlay-note>
    <Icon icon="mdi:information-outline" width="18" />
    <span>A see-through tab uses the dashboard's darkness and blur.</span>
    <span class="overlay-note-kept">This tab's own darkness and blur are kept for when it is solid again.</span>
  </p>
{/if}
{#if caps.overlay && (backgroundType === 'image' || backgroundType === 'slideshow')}
  <div class="form-group">
    <div class="slider-header">
      <!-- svelte-ignore a11y_label_has_associated_control -->
      <label>Overlay darkness: {Math.round(overlayOpacity * 100)}%</label>
      <button type="button" class="reset-link" onclick={() => overlayOpacity = 0.7}><Icon icon={ACTIONS.reset.icon} width="14" />{ACTIONS.reset.label}</button>
    </div>
    <input type="range" min="0" max="1" step="0.05" bind:value={overlayOpacity} />
    <div class="slider-labels">
      <span>Clear</span>
      <span>Dark</span>
    </div>
  </div>

  <div class="form-group">
    <div class="slider-header">
      <!-- svelte-ignore a11y_label_has_associated_control -->
      <label>Overlay blur: {overlayBlur}px</label>
      <button type="button" class="reset-link" onclick={() => overlayBlur = 10}><Icon icon={ACTIONS.reset.icon} width="14" />{ACTIONS.reset.label}</button>
    </div>
    <input type="range" min="0" max="20" step="1" bind:value={overlayBlur} />
    <div class="slider-labels">
      <span>None</span>
      <span>Heavy</span>
    </div>
  </div>
{/if}

<!-- The chosen picture (one picture): what it is, and whether it is kept in HOPS. -->
{#if backgroundType === 'image'}
  <div class="form-group" data-chosen-picture>
    <span class="label-text">Chosen picture</span>
    {#if !singleImageUrl.trim()}
      <p class="muted chosen-none">No picture chosen yet. Click Choose on a picture below, upload one, or add one From address.</p>
    {:else if singleUrlBad}
      <p class="field-error" role="alert">{URL_RULE}</p>
    {:else}
      <div class="chosen">
        <img class="chosen-preview" src={presetUrl(singleImageUrl)} alt={`Preview of ${pictureName(singleImageUrl)}`} />
        <div class="chosen-meta">
          <span class="chosen-name">{pictureName(singleImageUrl)}</span>
          {#if isOutsideBackground(singleImageUrl)}
            <span><SourceTag text={ONLINE_ONLY} /></span>
            <p class="muted small online-tip">{ONLINE_ONLY}: {BACKGROUND_ONLINE_ONLY_TIP}</p>
            <div><Button variant="secondary" size="small" icon="mdi:download" loading={copying} onclick={() => void copyIntoHops()}>Copy into HOPS</Button></div>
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
    <div class="motion-notes" data-motion-notes>
      {#each caps.motionNotes as note (note)}
        <p class="motion-note" role="note">
          <Icon icon="mdi:pause-circle-outline" width="18" />
          {#if note === 'folderAnimationsOff'}
            <span>Pictures show as the first image, still, on this dashboard. Turn on Moving folder backgrounds in this dashboard's settings (Edit dashboard › Settings) to play them.</span>
          {:else}
            <span>Pictures show as the first image, still, on this device, because it asks for reduced motion. Turn off reduced motion in the device's settings to play them.</span>
          {/if}
        </p>
        {#if note === 'folderAnimationsOff' && onOpenDashboardSettings}
          <button type="button" class="open-settings-btn" onclick={() => onOpenDashboardSettings?.()}>
            <Icon icon="mdi:cog-outline" width="16" />
            Open dashboard settings
          </button>
        {/if}
      {/each}
      <p class="motion-note-kept">The slideshow's interval and transition are kept as they are.</p>
    </div>
  {/if}
  {#if caps.interval}
  <div class="form-group">
    <label for="interval">Rotation interval (seconds, {INTERVAL_MIN}–{INTERVAL_MAX})</label>
    <input
      id="interval"
      class="bg-field"
      type="number"
      bind:value={slideshowInterval}
      min={INTERVAL_MIN}
      max={INTERVAL_MAX}
      step="5"
      onchange={() => (slideshowInterval = clampInterval(Number(slideshowInterval)))}
    />
    {#if intervalNormalised !== null}
      <p class="field-note" role="status">
        The stored interval ({intervalNormalised}) is outside {INTERVAL_MIN}–{INTERVAL_MAX} s; it is used as {clampInterval(background?.interval)} s and saved that way.
      </p>
    {/if}
  </div>
  {/if}

  {#if caps.transitionPicker}
  <div class="form-group">
    <!-- svelte-ignore a11y_label_has_associated_control -->
    <label id="transition-effect-label">Transition effect</label>
    <div class="transition-buttons" role="group" aria-labelledby="transition-effect-label">
      <button class="transition-btn" class:active={transitionEffect === 'crossfade'} onclick={() => transitionEffect = 'crossfade'} title="Crossfade">
        <Icon icon="mdi:blur" width="20" />
        <span>Crossfade</span>
      </button>
      <button class="transition-btn" class:active={transitionEffect === 'slide'} onclick={() => transitionEffect = 'slide'} title="Slide right">
        <Icon icon="mdi:arrow-right-bold" width="20" />
        <span>Slide</span>
      </button>
      <button class="transition-btn" class:active={transitionEffect === 'slide-up'} onclick={() => transitionEffect = 'slide-up'} title="Slide up">
        <Icon icon="mdi:arrow-up-bold" width="20" />
        <span>Slide up</span>
      </button>
      <button class="transition-btn" class:active={transitionEffect === 'slide-down'} onclick={() => transitionEffect = 'slide-down'} title="Slide down">
        <Icon icon="mdi:arrow-down-bold" width="20" />
        <span>Slide down</span>
      </button>
      <button class="transition-btn" class:active={transitionEffect === 'zoom'} onclick={() => transitionEffect = 'zoom'} title="Zoom in">
        <Icon icon="mdi:magnify-plus" width="20" />
        <span>Zoom in</span>
      </button>
      <button class="transition-btn" class:active={transitionEffect === 'zoom-out'} onclick={() => transitionEffect = 'zoom-out'} title="Zoom out">
        <Icon icon="mdi:magnify-minus" width="20" />
        <span>Zoom out</span>
      </button>
      <button class="transition-btn" class:active={transitionEffect === 'fade-black'} onclick={() => transitionEffect = 'fade-black'} title="Fade to black">
        <Icon icon="mdi:circle" width="20" />
        <span>Fade black</span>
      </button>
      <button class="transition-btn" class:active={transitionEffect === 'blur'} onclick={() => transitionEffect = 'blur'} title="Blur">
        <Icon icon="mdi:blur-radial" width="20" />
        <span>Blur</span>
      </button>
      <button class="transition-btn" class:active={transitionEffect === 'flip'} onclick={() => transitionEffect = 'flip'} title="Flip">
        <Icon icon="mdi:rotate-3d-variant" width="20" />
        <span>Flip</span>
      </button>
      <button class="transition-btn" class:active={transitionEffect === 'swirl'} onclick={() => transitionEffect = 'swirl'} title="Swirl">
        <Icon icon="mdi:rotate-right" width="20" />
        <span>Swirl</span>
      </button>
      <button class="transition-btn" class:active={transitionEffect === 'wipe'} onclick={() => transitionEffect = 'wipe'} title="Wipe">
        <Icon icon="mdi:chevron-double-right" width="20" />
        <span>Wipe</span>
      </button>
      <button class="transition-btn" class:active={transitionEffect === 'curtain'} onclick={() => transitionEffect = 'curtain'} title="Curtain">
        <Icon icon="mdi:curtains" width="20" />
        <span>Curtain</span>
      </button>
      <button class="transition-btn" class:active={transitionEffect === 'circle'} onclick={() => transitionEffect = 'circle'} title="Circle reveal">
        <Icon icon="mdi:circle-outline" width="20" />
        <span>Circle</span>
      </button>
      <button class="transition-btn" class:active={transitionEffect === 'diamond'} onclick={() => transitionEffect = 'diamond'} title="Diamond reveal">
        <Icon icon="mdi:rhombus-outline" width="20" />
        <span>Diamond</span>
      </button>
      <button class="transition-btn" class:active={transitionEffect === 'dissolve'} onclick={() => transitionEffect = 'dissolve'} title="Dissolve">
        <Icon icon="mdi:grain" width="20" />
        <span>Dissolve</span>
      </button>
      <button class="transition-btn" class:active={transitionEffect === 'flash'} onclick={() => transitionEffect = 'flash'} title="Flash">
        <Icon icon="mdi:white-balance-sunny" width="20" />
        <span>Flash</span>
      </button>
      <button class="transition-btn" class:active={transitionEffect === 'glitch'} onclick={() => transitionEffect = 'glitch'} title="Glitch">
        <Icon icon="mdi:television-classic" width="20" />
        <span>Glitch</span>
      </button>
      {#if caps.kenBurns}
      <button class="transition-btn" class:active={transitionEffect === 'kenburns'} onclick={() => transitionEffect = 'kenburns'} title="Ken Burns">
        <Icon icon="mdi:movie" width="20" />
        <span>Ken Burns</span>
      </button>
      {/if}
      <button class="transition-btn" class:active={transitionEffect === 'none'} onclick={() => transitionEffect = 'none'} title="Instant">
        <Icon icon="mdi:flash-off" width="20" />
        <span>Instant</span>
      </button>
      <button class="transition-btn special" class:active={transitionEffect === 'random'} onclick={() => transitionEffect = 'random'} title="Random - picks a different transition each time">
        <Icon icon="mdi:shuffle-variant" width="20" />
        <span>Random</span>
      </button>
    </div>
    {#if transitionNormalised !== null}
      <p class="field-note" role="status">
        The stored transition ("{transitionNormalised}") isn't one HOPS knows; it is used as Crossfade and saved that way.
      </p>
    {/if}
  </div>
  {/if}

  {#if caps.duration}
  <div class="form-group">
    <label for="transitionDuration">Transition duration ({transitionDuration}s)</label>
    <input id="transitionDuration" type="range" bind:value={transitionDuration} min={DURATION_MIN} max={DURATION_MAX} step="0.5" class="range-input" disabled={transitionEffect === 'none'} />
    <div class="range-labels">
      <span>{DURATION_MIN}s</span>
      <span>{DURATION_MAX}s</span>
    </div>
    {#if durationNormalised !== null}
      <p class="field-note" role="status">
        The stored transition duration ({durationNormalised}) is outside {DURATION_MIN}–{DURATION_MAX} s; it is used as {clampDuration(background?.transitionDuration)} s and saved that way.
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
    <label id="selected-images-label">Selected images ({slideshowImages.length})</label>
    {#if slideshowImages.length > 0}
      <div class="selected-images" aria-labelledby="selected-images-label">
        {#each slideshowImages as imageUrl, index}
          <div class="selected-image" class:unsafe={!isSafeBackgroundUrl(imageUrl)}>
            {#if isSafeBackgroundUrl(imageUrl)}
              <img src={presetUrl(imageUrl)} alt="Slide {index + 1}" />
              {#if isOutsideBackground(imageUrl)}<span class="slide-online"><SourceTag text={ONLINE_ONLY} /></span>{/if}
            {:else}
              <span class="unsafe-note" title={imageUrl}>Can't be used</span>
            {/if}
            <button class="remove-btn" onclick={() => handleRemoveFromSlideshow(index)} title="Remove">
              <Icon icon="mdi:close" width="16" />
            </button>
            <span class="image-index">{index + 1}</span>
          </div>
        {/each}
      </div>
    {:else}
      <div class="empty-state"><p>No pictures chosen yet. Click Add to slideshow on pictures below, upload your own, or add one From address.</p></div>
    {/if}
    {#if unsafeImages.length > 0}
      <p class="field-error" role="alert">
        {unsafeImages.length === 1 ? 'This saved image' : `${unsafeImages.length} saved images`} can't be used as a background
        (not http(s), /backgrounds/… or /presets/…): {unsafeImages.slice(0, 3).join(', ')}{unsafeImages.length > 3 ? ', …' : ''}. Remove {unsafeImages.length === 1 ? 'it' : 'them'} to save.
      </p>
    {/if}
    {#if outsideSlides.length > 0}
      <p class="muted small online-tip" data-online-slides>
        {outsideSlides.length === 1 ? 'One picture' : `${outsideSlides.length} pictures`} in this slideshow {outsideSlides.length === 1 ? 'is' : 'are'} {ONLINE_ONLY.toLowerCase()}: {BACKGROUND_ONLINE_ONLY_TIP}
      </p>
      <div><Button variant="secondary" size="small" icon="mdi:download" loading={copying} onclick={() => void copyIntoHops()}>Copy into HOPS</Button></div>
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
      bind:uploadCategory
      bind:categories={listCategories}
      bind:mine={listMine}
      dialogZ="var(--z-modal-critical)"
    >
      {#snippet belowToolbar()}
        <!-- Categories are renamed and deleted on Settings › Backgrounds (the one rule for pickers): a new
             browser tab, so this dialog and its unsaved changes stay as they are. -->
        {#if manageLink}<ManageLink to="backgrounds" />{/if}
      {/snippet}
      {#snippet belowUpload()}
        <!-- The one add-a-category form (Settings › Backgrounds' own): a new category is chosen in Upload into at once. -->
        <CategoryAddForm
          takenNames={listCategories.map((c) => c.name)}
          create={async (name) => {
            const id = await addBackgroundCategory(name);
            await pictureList?.loadList();
            return id;
          }}
          onadded={(c) => {
            if (c.id) uploadCategory = c.id;
          }}
        />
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
    font-size: 0.7rem;
    color: var(--color-error-text);
    text-align: center;
  }

  .field-note {
    margin: 0.35rem 0 0;
    font-size: 0.8rem;
    color: var(--color-warning);
  }

  .form-group label {
    display: block;
    margin-bottom: 0.5rem;
    font-weight: 500;
    color: var(--text-primary);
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
    display: inline-flex !important;
    align-items: center;
    gap: 0.5rem;
    font-weight: 600;
    cursor: pointer;
    margin-bottom: 0;
  }

  .onoff input {
    width: 1.1rem;
    height: 1.1rem;
    margin: 0;
  }

  .slider-hint {
    margin: 0.4rem 0 0;
    font-size: 0.8rem;
    color: var(--text-secondary);
  }

  .toggle-text {
    font-weight: 500;
    color: var(--text-primary);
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
    font-size: 0.875rem;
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
    font-size: 0.875rem;
    color: var(--text-secondary);
  }
  .use-colour-btn,
  .remove-kept-btn {
    background: var(--bg-tertiary);
    border: 1px solid var(--border);
    color: var(--text-primary);
    border-radius: 0.375rem;
    padding: 0.4rem 0.8rem;
    font-size: 0.875rem;
    cursor: pointer;
  }
  .remove-kept-btn {
    margin-top: 0.5rem;
  }
  .use-colour-btn:hover,
  .remove-kept-btn:hover {
    border-color: var(--accent);
  }

  /* In place of the slideshow motion controls where they would have no effect. */
  .motion-notes {
    margin: 0 0 1.25rem;
    padding: 0.75rem 1rem;
    border: 1px solid var(--border);
    border-left: 3px solid var(--accent);
    border-radius: 0.5rem;
    background: var(--bg-tertiary);
  }
  .motion-note {
    display: flex;
    align-items: flex-start;
    gap: 0.5rem;
    margin: 0 0 0.5rem;
    color: var(--text-primary);
    font-size: 0.9rem;
    line-height: 1.45;
  }
  .motion-note :global(svg) {
    flex-shrink: 0;
    margin-top: 0.1rem;
    color: var(--accent-text);
  }
  .motion-note-kept {
    margin: 0.5rem 0 0;
    color: var(--text-secondary);
    font-size: 0.85rem;
  }
  .open-settings-btn {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    margin: 0 0 0.5rem 1.6rem;
    background: var(--bg-secondary);
    border: 1px solid var(--border);
    color: var(--text-primary);
    border-radius: 0.375rem;
    padding: 0.4rem 0.8rem;
    font-size: 0.875rem;
    cursor: pointer;
  }
  .open-settings-btn:hover {
    border-color: var(--accent);
  }

  .overlay-note {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-start;
    gap: 0.25rem 0.5rem;
    margin: 0 0 1.25rem;
    padding: 0.6rem 0.9rem;
    border: 1px solid var(--border);
    border-left: 3px solid var(--accent);
    border-radius: 0.5rem;
    background: var(--bg-tertiary);
    color: var(--text-primary);
    font-size: 0.9rem;
  }
  .overlay-note :global(svg) {
    flex-shrink: 0;
    margin-top: 0.1rem;
    color: var(--accent-text);
  }
  .overlay-note-kept {
    flex-basis: 100%;
    padding-left: 1.6rem;
    color: var(--text-secondary);
    font-size: 0.85rem;
  }

  .label-hint {
    font-weight: 400;
    color: var(--text-secondary);
    font-size: 0.85rem;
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

  .form-group input[type="number"] {
    width: 100%;
  }

  .bg-field,
  .form-group .bg-field {
    color: var(--bgsec-field-text);
    opacity: 1;
  }

  .bg-field::placeholder {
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

  .range-input {
    width: 100%;
    height: 8px;
    -webkit-appearance: none;
    appearance: none;
    background: var(--bg-tertiary);
    border-radius: 4px;
    outline: none;
  }

  .range-input::-webkit-slider-thumb {
    -webkit-appearance: none;
    width: 20px;
    height: 20px;
    border-radius: 50%;
    background: var(--accent);
    cursor: pointer;
  }

  .range-input:disabled {
    opacity: var(--disabled-opacity);
    cursor: not-allowed;
  }

  .range-labels {
    display: flex;
    justify-content: space-between;
    font-size: 0.75rem;
    color: var(--text-secondary);
    margin-top: 0.25rem;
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

  .image-index {
    position: absolute;
    bottom: 0.25rem;
    left: 0.25rem;
    background: rgba(0, 0, 0, 0.7);
    color: white;
    padding: 0.125rem 0.375rem;
    border-radius: 0.25rem;
    font-size: 0.75rem;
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

  /* The chosen picture (one picture): its preview, its name, and the Online only mark when it isn't kept in HOPS. */
  .label-text {
    display: block;
    font-weight: 600;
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
    font-size: 0.875rem;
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
    font-size: 0.875rem;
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

  .slider-header {
    display: flex;
    justify-content: space-between;
    align-items: center;
  }

  .slider-header label {
    font-weight: 500;
    font-size: 0.875rem;
    color: var(--text-primary);
  }

  .reset-link {
    display: inline-flex;
    align-items: center;
    gap: 0.25rem;
    background: none;
    border: none;
    color: var(--accent-text);
    cursor: pointer;
    font-size: 0.8rem;
    padding: 0;
  }

  .reset-link:hover {
    text-decoration: underline;
  }

  input[type="range"] {
    width: 100%;
    height: 8px;
    -webkit-appearance: none;
    appearance: none;
    background: var(--bg-tertiary);
    border-radius: 4px;
    outline: none;
  }

  input[type="range"]::-webkit-slider-thumb {
    -webkit-appearance: none;
    width: 20px;
    height: 20px;
    border-radius: 50%;
    background: var(--accent);
    cursor: pointer;
  }

  .slider-labels {
    display: flex;
    justify-content: space-between;
    font-size: 0.75rem;
    color: var(--text-secondary);
    margin-top: 0.25rem;
  }
</style>
