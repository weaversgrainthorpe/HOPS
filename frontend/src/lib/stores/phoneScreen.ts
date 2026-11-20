import { readable, type Readable } from 'svelte/store';

/**
 * The phone width: 480 px and narrower (the top bar's phone width). A narrow screen shows dashboards only
 * (Task 92): the bar's ☰ menu, no Settings, no editing and no signing in. Read from matchMedia each time the
 * store is first subscribed, and kept up to date while it is.
 */
export const PHONE_QUERY = '(max-width: 480px)';

/**
 * A touch phone: a narrow screen with a coarse (finger) pointer. A session there is signed out (Task 92);
 * a narrow window on a computer (a fine pointer) only gets the narrow view.
 */
export const TOUCH_PHONE_QUERY = `${PHONE_QUERY} and (pointer: coarse)`;

function mediaStore(query: string): Readable<boolean> {
  return readable(false, (set) => {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return;
    const q = window.matchMedia(query);
    const on = () => set(q.matches);
    on();
    q.addEventListener?.('change', on);
    return () => q.removeEventListener?.('change', on);
  });
}

export const phoneScreen = mediaStore(PHONE_QUERY);
export const touchPhone = mediaStore(TOUCH_PHONE_QUERY);
