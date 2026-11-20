import { derived } from 'svelte/store';
import { phoneScreen, touchPhone } from './phoneScreen';
import { isAuthenticated, signOutPhone } from './auth';
import { editMode, disableEditMode } from './editMode';

// A narrow screen (480 px and narrower) shows dashboards only (Task 92, owner ruling 2026-11-20):
//  - a touch phone with a session is signed out (signOutPhone: the logout call, then one message; a draft
//    being edited is parked, as when a session ends);
//  - a narrow window on a computer keeps its session, but edit mode ends the way Stop editing ends it (with
//    unsaved changes, its Save / Discard / Keep editing question). Asked once each time the screen turns
//    narrow: Keep editing leaves the draft as it is, and widening the window shows the editor again.
// Editing can't start on a narrow screen (enableEditMode), and the edit toolbar never shows there.
// Its own file, like editModeIdleWatcher, so auth and editMode don't import each other through it.

let started = false;
let signingOut = false;
let leaving = false;
let askedWhileNarrow = false;

export function initNarrowScreenWatcher(): () => void {
  if (started) return () => {};
  started = true;
  const stop = derived([phoneScreen, touchPhone, isAuthenticated, editMode], (v) => v).subscribe(
    ([narrow, touch, signedIn, editing]) => {
      if (!narrow) {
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
