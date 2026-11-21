import { derived, readable, type Readable } from 'svelte/store';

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

/**
 * The editing width (owner ruling 2026-11-21, Task 109): editing and Settings need a window at least 720 px
 * wide. Narrower than that (719 px and narrower) you can view every dashboard, and stay signed in from 481 px
 * up, but the pencil and Settings are hidden and the top bar says why (EDIT_TOO_NARROW_TEXT). 720 rather than
 * 768, so an iPad mini held upright (744 px) can still edit. The phone width above sits inside it.
 */
export const EDIT_QUERY = '(max-width: 719px)';

/** What a window too narrow to edit says (the top bar, Settings, "Add to HOPS"): one sentence, the same words. */
export const EDIT_TOO_NARROW_TEXT = 'To edit or open Settings, make this window at least 720 px wide.';

/** Too narrow to edit: EDIT_QUERY, or a phone (the phone width sits inside it; read both, so a phone is
 *  never taken for a window wide enough to edit while one query's answer hasn't caught up). */
export const editTooNarrow: Readable<boolean> = derived([mediaStore(EDIT_QUERY), phoneScreen], ([$e, $p]) => $e || $p);
