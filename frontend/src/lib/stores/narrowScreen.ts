import { derived } from 'svelte/store';
import { phoneScreen, touchPhone, editTooNarrow, TOUCH_PHONE_QUERY } from './phoneScreen';
import { isAuthenticated, signOutPhone } from './auth';
import { editMode, disableEditMode } from './editMode';

// Two widths (owner rulings 2026-11-20, Task 92, and 2026-11-21, Task 109):
//  - a phone (480 px and narrower) shows dashboards only: a touch phone with a session is signed out
//    (signOutPhone: the logout call, then one message; a draft being edited is parked, as when a session
//    ends). Only there: a touch screen wider than that keeps its session;
//  - editing needs a window at least 720 px wide: any narrower window (a phone, or 481–719 px, touch or
//    not) keeps its session, but edit mode ends the way Stop editing ends it (with unsaved changes, its
//    Save / Discard / Keep editing question). Asked once each time the window turns too narrow to edit:
//    Keep editing leaves the draft as it is, and widening the window shows the editor again.
// Editing can't start below 720 px (enableEditMode), and the edit toolbar never shows there.
// Its own file, like editModeIdleWatcher, so auth and editMode don't import each other through it.

/** Touch, read live: turning a phone upright changes the narrow and the touch query one after the other, and
 *  the store that hasn't caught up yet must never make a phone look like a computer window for a moment. */
function touchNow(): boolean {
  try {
    return typeof window !== 'undefined' && typeof window.matchMedia === 'function' && window.matchMedia(TOUCH_PHONE_QUERY).matches;
  } catch {
    return false;
  }
}

let started = false;
let signingOut = false;
let leaving = false;
let askedWhileNarrow = false;

export function initNarrowScreenWatcher(): () => void {
  if (started) return () => {};
  started = true;
  const stop = derived([phoneScreen, touchPhone, editTooNarrow, isAuthenticated, editMode], (v) => v).subscribe(
    ([phone, , tooNarrow, signedIn, editing]) => {
      const touch = phone && touchNow();
      if (!tooNarrow) {
        askedWhileNarrow = false;
        return;
      }
      if (touch && signedIn) {
        if (signingOut) return;
        signingOut = true;
        void signOutPhone().finally(() => (signingOut = false));
        return;
      }
      if (!editing || leaving || askedWhileNarrow || signingOut) return;
      askedWhileNarrow = true;
      leaving = true;
      void disableEditMode().finally(() => (leaving = false));
    }
  );
  return () => {
    stop();
    started = false;
    signingOut = false;
    leaving = false;
    askedWhileNarrow = false;
  };
}
