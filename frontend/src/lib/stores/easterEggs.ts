import { writable } from 'svelte/store';
import { editMode } from './editMode';
import { config } from './config';
import { PARTY_THEMES, type PartyTheme } from '#lib/components/partyThemes.ts';

/**
 * The party (PartyTime.svelte): triple-click the HOPS logo while editing. It runs until it is
 * ended: Escape, a click or tap on it, leaving edit mode, or leaving the dashboard.
 */
export const partyActive = writable(false);

/** The theme of the party that is on (or was last on). Picked as each party starts. */
export const partyTheme = writable<PartyTheme>(PARTY_THEMES[0]);

/**
 * Whether this HOPS shows the themes in order: only the owner's internal builds say so
 * (GET /api/config `partyCycle: true`, backend partycycle_on.go). A release build never sends it,
 * so there each party is a random theme. Once said, it stays: a build does not change while open.
 */
let cycle = false;
config.subscribe((c) => {
  if (c?.partyCycle === true) cycle = true;
});

/** Per browser tab: the place in the order of the last party shown (dev builds only). */
export const PARTY_CYCLE_KEY = 'hops.partyCycle';
let cycleFallback = -1; // where sessionStorage can't be used

function nextInOrder(): number {
  let last = cycleFallback;
  try {
    const raw = sessionStorage.getItem(PARTY_CYCLE_KEY);
    if (raw !== null && /^\d+$/.test(raw)) last = Number(raw);
  } catch {
    /* nsf: allow With no sessionStorage (a private window, or blocked), the in-memory place serves. */
  }
  const next = (last + 1) % PARTY_THEMES.length;
  cycleFallback = next;
  try {
    sessionStorage.setItem(PARTY_CYCLE_KEY, String(next));
  } catch {
    /* nsf: allow With no sessionStorage (a private window, or blocked), the in-memory place serves. */
  }
  return next;
}

/** The theme for a new party: the next in order on an internal build, otherwise any at random. */
export function pickPartyTheme(): PartyTheme {
  const i = cycle ? nextInOrder() : Math.min(PARTY_THEMES.length - 1, Math.floor(Math.random() * PARTY_THEMES.length));
  return PARTY_THEMES[i];
}

export function startParty() {
  partyTheme.set(pickPartyTheme());
  partyActive.set(true);
}

export function endParty() {
  partyActive.set(false);
}

// Leaving edit mode ends the party.
editMode.subscribe((enabled) => {
  if (!enabled) partyActive.set(false);
});

/** Tests only: forget a served partyCycle flag and the place in the order. */
export function resetPartyCycleForTests() {
  cycle = false;
  cycleFallback = -1;
  try {
    sessionStorage.removeItem(PARTY_CYCLE_KEY);
  } catch {
    /* nsf: allow With no sessionStorage (a private window, or blocked), the in-memory place serves. */
  }
}
