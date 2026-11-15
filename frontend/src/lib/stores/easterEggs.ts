import { writable } from 'svelte/store';
import { editMode } from './editMode';

/**
 * The party (PartyTime.svelte): triple-click the HOPS logo while editing. It runs until it is
 * ended: Escape, a click or tap on it, leaving edit mode, or leaving the dashboard.
 */
export const partyActive = writable(false);

export function startParty() {
  partyActive.set(true);
}

export function endParty() {
  partyActive.set(false);
}

// Leaving edit mode ends the party.
editMode.subscribe((enabled) => {
  if (!enabled) partyActive.set(false);
});
