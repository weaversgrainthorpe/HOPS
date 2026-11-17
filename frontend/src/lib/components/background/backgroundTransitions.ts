// Slideshow transition names. A stored name is never rejected (an odd value must not block an
// import or a migration); an unknown one is used as crossfade here, where it is rendered and
// picked. Without that, the layers get class transition-<unknown>, which has no .visible rule, and
// both stay at opacity 0: an invisible slideshow.
//
// An old name HOPS itself once stored is an alias, not an unknown name: it is drawn as the name it
// stands for and saved as that, with no warning. HOPS 3.0.0's own Sample stored "fade" (crossfade);
// it is the only one: the effect names have not changed since 1.5.

export type TransitionName =
  | 'crossfade' | 'slide' | 'slide-up' | 'slide-down' | 'zoom' | 'zoom-out' | 'fade-black' | 'blur'
  | 'flip' | 'swirl' | 'wipe' | 'curtain' | 'circle' | 'diamond' | 'dissolve' | 'flash' | 'glitch'
  | 'kenburns' | 'none' | 'random';

export const TRANSITION_DEFAULT = 'crossfade';

/** The concrete effects 'random' picks from (every name except 'random' and 'none'). */
export const RANDOM_POOL: readonly TransitionName[] = [
  'crossfade', 'slide', 'slide-up', 'slide-down', 'zoom', 'zoom-out',
  'fade-black', 'blur', 'flip', 'kenburns', 'wipe', 'swirl',
  'dissolve', 'flash', 'glitch', 'curtain', 'circle', 'diamond'
];

const KNOWN = new Set<string>([...RANDOM_POOL, 'none', 'random']);

/** Old names HOPS once stored -> the name each stands for (exact, case-sensitive matches only). */
export const TRANSITION_ALIASES: Readonly<Record<string, TransitionName>> = Object.freeze({ fade: 'crossfade' });

const aliasOf = (v: unknown): TransitionName | undefined =>
  typeof v === 'string' && Object.prototype.hasOwnProperty.call(TRANSITION_ALIASES, v) ? TRANSITION_ALIASES[v] : undefined;

/** True for an old name HOPS once stored (drawn and saved as its current name, without a warning). */
export function isTransitionAlias(v: unknown): boolean {
  return aliasOf(v) !== undefined;
}

/** True for a name HOPS can draw, an old alias included; absent counts as known (it means the default). */
export function isKnownTransition(v: unknown): boolean {
  return v === undefined || v === null || v === '' || (typeof v === 'string' && KNOWN.has(v)) || isTransitionAlias(v);
}

/** The stored name if HOPS knows it, the current name for an old alias, else crossfade. */
export function slideshowTransition(v: unknown): TransitionName {
  if (typeof v === 'string' && KNOWN.has(v)) return v as TransitionName;
  return aliasOf(v) ?? TRANSITION_DEFAULT;
}

/** A random concrete effect for 'random'. */
export function randomTransition(): TransitionName {
  return RANDOM_POOL[Math.floor(Math.random() * RANDOM_POOL.length)];
}
