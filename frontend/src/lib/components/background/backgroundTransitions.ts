// Slideshow transition names. HOPS stores only the ones it knows (the upgrade and every import turn an old
// or unknown one into crossfade); none stored is crossfade. Anything else is drawn as crossfade too: the layers
// would get class transition-<unknown>, which has no .visible rule, and both would stay at opacity 0.

import { BACKGROUND_TRANSITIONS, type TransitionName } from '#lib/generated/lists.ts';

/** Every name, generated from the server's list (store.BackgroundTransitions). */
export type { TransitionName };

export const TRANSITION_DEFAULT = 'crossfade';

/**
 * The effects 'random' picks from: every name the server knows (store.BackgroundTransitions, generated) but
 * 'random' itself (it would pick itself) and 'none' (no effect is not an effect to pick). A new transition in
 * Go is picked by Random with no change here.
 */
export const RANDOM_POOL: readonly TransitionName[] = BACKGROUND_TRANSITIONS.filter((t) => t !== 'random' && t !== 'none');
const KNOWN = new Set<string>(BACKGROUND_TRANSITIONS);

/** The stored name if HOPS knows it, else crossfade. */
export function slideshowTransition(v: unknown): TransitionName {
  if (typeof v === 'string' && KNOWN.has(v)) return v as TransitionName;
  return TRANSITION_DEFAULT;
}

/** A random concrete effect for 'random', never the one it used last. */
export function randomTransition(last?: TransitionName): TransitionName {
  const pool = RANDOM_POOL.filter((t) => t !== last);
  return pool[Math.floor(Math.random() * pool.length)];
}
