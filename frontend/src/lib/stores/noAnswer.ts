/**
 * What the page says while HOPS gives it no answer: THE one decision for the top bar's banner and every tile's dot, so
 * no two of them disagree. It goes by the top bar's dot (backendStatus, 15 seconds). This page's own check (network.ts)
 * gives up after 5, so what it couldn't reach may only be slow. An answer that is an error is an answer: null, and the
 * dot in the top bar and each tile's own words say what is wrong.
 */
import { derived } from 'svelte/store';
import { backendStatus } from './backendStatus';
import { isOffline } from './network';

export type NoAnswer = 'cant-reach' | 'slow';

export const noAnswer = derived([backendStatus, isOffline], ([$dot, $isOffline]): NoAnswer | null =>
  $dot.status === 'offline' ? 'cant-reach' : $dot.status === 'slow' && $isOffline ? 'slow' : null
);

/** A tile's dot meanwhile: what a screen reader says, and how its hover text starts (each kind of tile ends it). */
export const NO_ANSWER_DOT: Record<NoAnswer, { label: string; lead: string }> = {
  'cant-reach': { label: "Not known: the HOPS server can't be reached", lead: "We can't reach the HOPS server right now" },
  slow: { label: 'Not known: HOPS is slow to answer', lead: 'HOPS is slow to answer right now' }
};
