/**
 * What the background dialog offers, per level, runtime context and form state: one
 * table, so the one BackgroundSection component shows a control only where it has an effect.
 *
 * Why each row is what it is (the renderers are the source of truth):
 * - Folders are pictures only: Edit folder owns the folder's colour, so no Color / None.
 * - Folders have no overlay darkness or blur of their own: the canvas has one overlay.
 * - Slideshow motion (interval, transition, duration, Ken Burns) only plays when the layer animates:
 *   BackgroundLayer with animate=false shows the current (first) image still, with no timer. That is
 *   the case under prefers-reduced-motion at every level (Dashboard.svelte), and for folders when the
 *   dashboard's "Animated folder backgrounds" is off (FolderSurface / backgroundAnimation).
 *   Then the controls are replaced by a note, and their stored values are kept as they are.
 * - The canvas overlay comes from the topmost FULLY OPAQUE layer (Dashboard.svelte): a see-through
 *   tab (opacity below 1) uses the dashboard's darkness and blur, so its own are replaced by a note.
 */

import { formatCount } from '#lib/utils/formatCount.ts';

export type BackgroundLevel = 'dashboard' | 'tab' | 'folder';
export type PictureType = 'none' | 'color' | 'image' | 'slideshow';

/** Runtime conditions, from the host dialog. */
export interface BackgroundContext {
  /** This device asks for reduced motion (prefers-reduced-motion). Every level. */
  reducedMotion: boolean;
  /**
   * FOLDER LEVEL ONLY: the dashboard's effective "Animated folder backgrounds" setting. The other
   * levels ignore it, and their hosts don't pass it. At folder level, missing means off — a folder
   * slideshow shows its first image still until the setting is known (as the folder surface does).
   */
  folderAnimationsOn?: boolean;
}

/** The form's own state the table reads (it changes as the user edits). */
export interface BackgroundFormState {
  /** This level's opacity is below 1: what is behind shows through. */
  seeThrough?: boolean;
}

/** Why the overlay controls are not shown, where that needs saying. */
export type OverlayNote = 'seeThroughTab';

/** Why the slideshow motion controls are not shown: each one is a visible note. */
export type MotionNote = 'folderAnimationsOff' | 'reducedMotion';

export type InheritWording =
  /** One on/off checkbox: on = this level's own picture. */
  | { kind: 'checkbox'; ownLabel: string; inheritHint: string; ownHint: string; removedHint: string }
  /** Two radios: the parent's background, or its own. */
  | { kind: 'radios'; groupLabel: string; inheritLabel: string; ownLabel: string; removedHint: string }
  /** Two radios: no picture of its own (what's behind shows), or its own picture (controls only then). */
  | { kind: 'picture-or-behind'; groupLabel: string; inheritLabel: string; ownLabel: string; removedHint: string };

export interface BackgroundCapabilities {
  pictureTypes: readonly PictureType[];
  /** The picture-type group's label. */
  typeLabel: string;
  inherit: InheritWording;
  /** Background fit (cover / contain / fill), for an image or a slideshow. */
  fit: boolean;
  /** This level's show-through opacity. */
  opacity: boolean;
  /**
   * Its slider's name. A folder's is "Picture opacity": a folder background is pictures only, and the
   * folder dialog's own "Background opacity" fades the folder colour.
   */
  opacityLabel: string;
  /** "Lower lets what is behind this … show through." */
  opacityNoun: string;
  /** Overlay darkness and blur. */
  overlay: boolean;
  /** Shown in place of the overlay controls (null: none, e.g. folders, which never have them). */
  overlayNote: OverlayNote | null;
  transitionPicker: boolean;
  interval: boolean;
  duration: boolean;
  /** The Ken Burns transition. */
  kenBurns: boolean;
  /** Shown in place of the motion controls, for a slideshow. */
  motionNotes: readonly MotionNote[];
}

export const BACKGROUND_LEVELS: readonly BackgroundLevel[] = Object.freeze(['dashboard', 'tab', 'folder'] as const);

/** One cell of the table, for tests that walk all of it. */
export interface BackgroundCase {
  level: BackgroundLevel;
  runtime: BackgroundContext;
  form: BackgroundFormState;
}

/**
 * Every case: each level x reduced motion x see-through, and for folders also x "Animated folder
 * backgrounds" (the other levels' runtime never carries it).
 */
export const BACKGROUND_CASES: readonly BackgroundCase[] = Object.freeze(
  BACKGROUND_LEVELS.flatMap((level) =>
    (level === 'folder' ? [true, false] : [undefined]).flatMap((folderAnimationsOn) =>
      [false, true].flatMap((reducedMotion) =>
        [false, true].map((seeThrough) =>
          Object.freeze({
            level,
            runtime: Object.freeze(folderAnimationsOn === undefined ? { reducedMotion } : { reducedMotion, folderAnimationsOn }),
            form: Object.freeze({ seeThrough })
          })
        )
      )
    )
  )
);

const ALL_TYPES: readonly PictureType[] = Object.freeze(['none', 'color', 'image', 'slideshow'] as const);
const PICTURES_ONLY: readonly PictureType[] = Object.freeze(['image', 'slideshow'] as const);

const INHERIT: Record<BackgroundLevel, InheritWording> = {
  dashboard: {
    kind: 'checkbox',
    ownLabel: 'Show background',
    inheritHint: 'No background.',
    ownHint: 'Shown behind the whole dashboard.',
    // Phase 3.2b step 13: no inherit form, so nothing is kept while it is off (said before Save).
    removedHint: "The dashboard's background is removed when you save."
  },
  tab: {
    kind: 'radios',
    groupLabel: 'Tab background',
    inheritLabel: 'Same as the dashboard',
    ownLabel: 'Its own background',
    removedHint: "This tab's own background is removed when you save."
  },
  folder: {
    kind: 'picture-or-behind',
    groupLabel: 'Folder background',
    inheritLabel: "No background of its own — show what's behind",
    ownLabel: 'Its own background',
    removedHint: "This folder's own background is removed when you save."
  }
};

/**
 * The words under each option (one `.hint` each, UI rulebook 4). Each says what the renderers
 * (BackgroundLayer, Dashboard's canvas panel) really do: Fill is `background-size: 100% 100%`, the
 * overlay is a dark layer plus a blur of the picture behind the tiles' panel.
 */
export const BACKGROUND_HINTS = {
  fit: {
    cover: 'Fills the whole area. The background keeps its shape, so its edges may be cut off.',
    contain: 'Shows the whole background, keeping its shape. There may be empty space at the sides or top.',
    fill: 'Stretches the background to fill the area exactly. It may look squashed or stretched.'
  },
  opacity: (noun: string) => `Lower lets what is behind this ${noun} show through.`,
  overlayDarkness: 'A dark layer over the background, so tiles and text stay easy to read. Higher is darker.',
  overlayBlur: "Blurs the background behind the tiles, so a busy background doesn't distract. None keeps it sharp.",
  interval: (min: number, max: number) => `How long each background shows, from ${formatCount(min)} to ${formatCount(max)} seconds.`,
  transition: 'How one background changes to the next. Instant switches with no effect. Random uses a different effect each time.',
  duration: 'How long the change from one background to the next takes. It does not apply when the effect is Instant.'
} as const;

export function backgroundCapabilities(
  level: BackgroundLevel,
  context: BackgroundContext,
  form: BackgroundFormState = {}
): BackgroundCapabilities {
  const isFolder = level === 'folder';
  const notes: MotionNote[] = [];
  if (isFolder && context.folderAnimationsOn !== true) notes.push('folderAnimationsOff');
  if (context.reducedMotion) notes.push('reducedMotion');
  const seeThroughTab = level === 'tab' && form.seeThrough === true;
  const motion = notes.length === 0;
  return Object.freeze({
    pictureTypes: isFolder ? PICTURES_ONLY : ALL_TYPES,
    typeLabel: 'Background type',
    inherit: INHERIT[level],
    fit: true,
    opacity: true,
    opacityLabel: 'Background opacity',
    opacityNoun: level,
    overlay: !isFolder && !seeThroughTab,
    overlayNote: seeThroughTab ? 'seeThroughTab' : null,
    transitionPicker: motion,
    interval: motion,
    duration: motion,
    kenBurns: motion,
    motionNotes: Object.freeze(notes)
  });
}
