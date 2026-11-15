import { writable, get } from 'svelte/store';
import { editMode } from './editMode';

// Easter egg state: the hop animation (triple-click the HOPS logo while editing).
export const hopAnimationActive = writable(false);

// Trigger Hop Animation (called from hidden interaction)
export function triggerHopAnimation() {
  if (get(hopAnimationActive)) return;

  hopAnimationActive.set(true);

  // Auto-disable after animation completes (~3 seconds)
  setTimeout(() => {
    hopAnimationActive.set(false);
  }, 3000);
}

// Disable edit mode also disables easter eggs
editMode.subscribe(enabled => {
  if (!enabled) {
    hopAnimationActive.set(false);
  }
});
