import { readable } from 'svelte/store';

/**
 * The phone width: 480 px and narrower (the top bar's phone width). One source for the bar's ☰ menu
 * and the editing canvas's ⋯ buttons (Task 91), both phones only. Read from matchMedia each time the
 * store is first subscribed, and kept up to date while it is.
 */
export const PHONE_QUERY = '(max-width: 480px)';

export const phoneScreen = readable(false, (set) => {
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return;
  const q = window.matchMedia(PHONE_QUERY);
  const on = () => set(q.matches);
  on();
  q.addEventListener?.('change', on);
  return () => q.removeEventListener?.('change', on);
});
