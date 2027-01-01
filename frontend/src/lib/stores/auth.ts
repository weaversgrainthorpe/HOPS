import { writable, derived, get } from 'svelte/store';
import { login as apiLogin, logout as apiLogout, checkAuth, setSessionExpiredHandler, LoginError } from '#lib/utils/api.ts';
import { toast } from './toast';
import { logError, errorReason, errorReasonShort, UNREACHABLE_SHORT, endSentence, isSignedOut } from '#lib/utils/errors.ts';
import { phoneScreen } from './phoneScreen';
import { end as endEditSession } from './editSession';
import { signedOutButtonsHidden, config, configError, loadConfig, forgetSignedInView } from './config';
import { isInstalledApp } from '#lib/utils/installedApp.ts';

// Auth state
export const isAuthenticated = writable(false);
export const isLoggingIn = writable(false);
// The last sign-in failure, in words for the user ('' when the last attempt
// succeeded or none was made). Lets a form show the reason inline, not only
// in the toast.
export const loginError = writable('');
// True when the current user must change their password before doing anything else
export const mustChangePassword = writable(false);
// True once initAuth() has resolved at least once. Protected pages should
// wait for this before deciding to redirect on !isAuthenticated — otherwise
// they race the initial /api/auth/check call and bounce the user back to / .
export const authChecked = writable(false);
// True while the last check couldn't reach the server. That says nothing about the session, so
// nobody is told they are signed out because of it; see initAuth.
export const authUnknown = writable(false);
// The last check reached something, which answered with an error: what it said. Also says nothing
// about the session. Null when it answered properly.
export const authFailure = writable<string | null>(null);
// Not signed in as far as this page knows, and the last check couldn't say either way. Admin pages
// show SessionCheckNotice instead of asking for the password, with Sign in there as a way through.
export const sessionUnsettled = derived(
  [isAuthenticated, authUnknown, authFailure],
  ([$authenticated, $unknown, $failure]) => !$authenticated && ($unknown || $failure !== null)
);

// This page's sign-in ended by itself: HOPS said so when it was asked for something. Never after Sign out, and over once
// signed in again. Settings' sign-in says then that a change may not be saved.
export const signInEnded = writable(false);

/**
 * Whether this page's reader is told why something of HOPS isn't there or doesn't work (R2, "Who is told why"): the
 * signed-in admin only. A visitor, or an admin who must first choose a new password, reads that it isn't, and what to
 * do. Every such reason a dashboard page can show asks this.
 */
export const toldWhy = derived([isAuthenticated, mustChangePassword], ([$signedIn, $mustChange]) => $signedIn && !$mustChange);

/**
 * Block until initAuth() has resolved. Protected pages call this at the
 * top of their onMount before they read isAuthenticated, so a freshly
 * loaded page doesn't redirect to / while the initial /api/auth/check
 * is still in flight.
 */
export async function waitForAuthChecked(): Promise<void> {
  if (authCheckedValue) return;
  await new Promise<void>((resolve) => {
    const unsubscribe = authChecked.subscribe((v) => {
      if (v) {
        // Defer unsubscribe so we don't tear down inside the subscribe
        // callback itself (Svelte fires it synchronously with the current
        // value when you subscribe).
        setTimeout(() => unsubscribe(), 0);
        resolve();
      }
    });
  });
}

// Mirror the latest value of `authChecked` into a plain variable so the
// fast path in waitForAuthChecked() doesn't have to spin up a subscriber.
let authCheckedValue = false;
authChecked.subscribe((v) => { authCheckedValue = v; });

/** Settings, the admin home: /settings and each of its pages. */
export function isSettingsPath(path: string): boolean {
  return path === '/settings' || path.startsWith('/settings/');
}

/**
 * The page says for itself that the server can't be reached, so the general banner stays away: one
 * notice, not two. Settings when the backend is down or the session unsettled; Add to HOPS only when
 * the session is unsettled (SessionCheckNotice): its form has no notice of its own.
 */
export function pageHasOutageNotice(path: string, backendDown: boolean, unsettled: boolean): boolean {
  if (isSettingsPath(path)) return backendDown || unsettled;
  return path === '/add' && unsettled;
}

// Paths that require an authenticated admin: Settings (the admin home) and the
// tools under /admin.
export function isAdminOnlyPath(path: string): boolean {
  return isSettingsPath(path) || path === '/admin' || path.startsWith('/admin/');
}

/**
 * Where a page goes when its session expires: null = stay. A dashboard stays
 * (HOPS dashboards work anonymously; the navbar flips to signed out). Every Settings
 * page stays too: it asks for the password again in place. The other admin pages
 * can't work signed out and have no sign-in of their own, so they go to Settings
 * to sign in there (as a signed-out visit to them does), not to / (which forwards
 * to a dashboard with no sign-in prompt).
 */
export function sessionExpiredRedirect(path: string): string | null {
  if (isSettingsPath(path)) return null;
  return isAdminOnlyPath(path) ? '/settings' : null;
}

/**
 * What the toast says when a session ends: the real way back in. The gear while it shows; with the
 * signed-out buttons hidden (and no installed app, which keeps its gear), the /settings address.
 */
export function signedOutMessage(gearShown: boolean): string {
  return gearShown
    ? "You've been signed out — dashboards are still browseable. Sign in again from the gear to make changes."
    : "You've been signed out — dashboards are still browseable. To make changes, sign in again at /settings on your HOPS address.";
}

/** What a narrow screen says once its session has ended or been signed out (Task 92): its one message. */
export const PHONE_SIGNED_OUT_TEXT =
  "You've been signed out. On a phone, HOPS shows your dashboards. To change things, use a tablet or computer.";
/** It is three sentences: long enough to read (it pauses on hover or focus too). */
const PHONE_SIGNED_OUT_MS = 10000;
/** True while signOutPhone's logout call runs: a 401 from any read meanwhile adds no message of its own. */
let phoneSigningOut = false;

// Register the global session-expired handler with the API layer.
// Fires when any fetchAPI call hits 401 — clears auth state, toasts
// once, and leaves only a page that can't work signed out.
setSessionExpiredHandler(() => {
  const wasSignedIn = get(isAuthenticated);
  // Read before signing out: that drops the admin's config (forgetSignedInView), and with it the
  // answer that says whether the gear is shown.
  const gearShown = !get(signedOutButtonsHidden) || isInstalledApp();
  authUnknown.set(false);
  authFailure.set(null);
  if (wasSignedIn) signInEnded.set(true);
  isAuthenticated.set(false);
  mustChangePassword.set(false);
  const narrow = get(phoneScreen);
  if (!narrow) {
    toast.info(signedOutMessage(gearShown));
  } else if (wasSignedIn && !phoneSigningOut) {
    // A narrow screen (Task 92) says exactly one thing, the phone's words: never the gear or /settings,
    // which aren't there. Said only when a session ended here: while signOutPhone runs it says it itself,
    // and an answer that comes after (a session already ended) adds nothing.
    toast.info(PHONE_SIGNED_OUT_TEXT, PHONE_SIGNED_OUT_MS);
  }
  const found = typeof window !== 'undefined' ? sessionExpiredRedirect(window.location.pathname) : null;
  // Never to Settings on a narrow screen (it is the bigger-screen panel there): to a dashboard.
  const target = found && narrow ? '/' : found;
  if (target) {
    // Defer slightly so any pending per-page error handling can show
    // its own context before we move.
    setTimeout(() => { window.location.href = target; }, 300);
  }
});

let authCheck: Promise<void> | null = null;

// Check if user has a valid session (on app load, and again after a check that got no answer).
// Joins a check already running.
export function initAuth(): Promise<void> {
  authCheck ??= runAuthCheck().finally(() => {
    authCheck = null;
  });
  return authCheck;
}

async function runAuthCheck() {
  try {
    const status = await checkAuth();
    authUnknown.set(status.unknown === true);
    authFailure.set(status.failure ?? null);
    if (status.unknown || status.failure !== undefined) return; // what was known stays; checked again later
    if (get(isAuthenticated) && !status.authenticated) signInEnded.set(true);
    isAuthenticated.set(status.authenticated);
    mustChangePassword.set(status.mustChangePassword);
  } finally {
    // Whether the call succeeded or failed, the check has resolved —
    // protected pages can stop waiting and act on isAuthenticated now.
    authChecked.set(true);
  }
}

/**
 * Run `fn` once the signed-in user may act: right away, or — when a forced password change is
 * pending (its dialog can't be dismissed) — as soon as it is done. Dropped if the session ends
 * first. Returns a function that cancels the wait.
 */
export function whenPasswordSettled(fn: () => void): () => void {
  let done = false;
  let unsubscribe: (() => void) | null = null;
  const stop = () => {
    done = true;
    if (unsubscribe) { const u = unsubscribe; unsubscribe = null; u(); }
  };
  const check = () => {
    if (done) return;
    if (!authenticatedValue) { stop(); return; }
    if (!mustChangeValue) { stop(); fn(); }
  };
  const unA = isAuthenticated.subscribe(() => check());
  const unM = mustChangePassword.subscribe(() => check());
  unsubscribe = () => { unA(); unM(); };
  if (done) stop();
  return stop;
}

let authenticatedValue = false;
isAuthenticated.subscribe((v) => {
  authenticatedValue = v;
  if (v) signInEnded.set(false);
});
let mustChangeValue = false;
mustChangePassword.subscribe((v) => { mustChangeValue = v; });

// Signing in (or finishing a forced password change) on a page that holds the signed-out view of
// the dashboards: read them again in the background, as the admin, so the page shows the whole
// config (and the admin notices). A failure shows like any background load's. The same where the
// dashboards couldn't be read: the words held are a visitor's, and only the admin is told why (R2).
// Signing out, or the session ending (or a forced password change being set): the admin's config
// is dropped and the signed-out view read in its place (forgetSignedInView).
let fullySignedIn = false;
derived([isAuthenticated, mustChangePassword], ([$a, $m]) => $a && !$m).subscribe((now) => {
  const was = fullySignedIn;
  fullySignedIn = now;
  if (now && !was && (get(config)?.signedOutView || (get(config) === null && get(configError) !== null))) void loadConfig({ background: true });
  if (!now && was) void forgetSignedInView();
});

// Login. `quietErrors`: the caller shows the failure itself (the sign-in dialog shows
// $loginError inline), so no second copy goes to a toast.
export async function login(password: string, opts: { quietErrors?: boolean } = {}) {
  isLoggingIn.set(true);
  loginError.set('');

  try {
    const result = await apiLogin(password);
    authUnknown.set(false);
    authFailure.set(null);
    isAuthenticated.set(true);
    mustChangePassword.set(result.mustChangePassword);
    // A starting password to change: the Set a new password dialog opens at once and says so; no toast beside it
    // (Task 5.A8c, U10).
    if (!result.mustChangePassword) toast.success('Signed in');
    return true;
  } catch (error) {
    logError('Login', error);
    const message = error instanceof LoginError && error.message ? error.message : 'Sign-in failed. Try again.';
    loginError.set(message);
    if (!opts.quietErrors) toast.error(message);
    return false;
  } finally {
    isLoggingIn.set(false);
  }
}


/**
 * Sign a touch phone out (Task 92: a phone shows dashboards only), through the same logout call as Sign out.
 * Nothing is asked: an edit in progress is parked (kept in memory, ParkedDraftBanner) as when a session ends.
 * The phone's controls are hidden whatever the answer; a failure says so plainly, never silently.
 */
export async function signOutPhone(): Promise<void> {
  phoneSigningOut = true;
  try {
    await apiLogout();
    toast.info(PHONE_SIGNED_OUT_TEXT, PHONE_SIGNED_OUT_MS);
  } catch (error) {
    if (isSignedOut(error)) {
      // HOPS says this session had already ended: signed out, as asked. The one message (the session-ended
      // handler said nothing meanwhile).
      toast.info(PHONE_SIGNED_OUT_TEXT, PHONE_SIGNED_OUT_MS);
    } else {
      logError('Logout', error);
      toast.error(`Couldn't sign this phone out: ${endSentence(errorReason(error))}`);
    }
  } finally {
    signInEnded.set(false);
    isAuthenticated.set(false);
    mustChangePassword.set(false);
    phoneSigningOut = false;
  }
}

// Called by ChangePasswordForm after a successful password change to clear the flag
export function clearMustChangePassword() {
  mustChangePassword.set(false);
}

// Logout. With unsaved edit-session changes the user is asked first (Save /
// Discard / Keep editing); Keep editing, or a save that fails, cancels the
// logout and returns false.
export async function logout(): Promise<boolean> {
  if (!(await endEditSession({ message: 'Save your changes to this dashboard before signing out?' }))) {
    return false;
  }
  try {
    await apiLogout();
    toast.info('Signed out');
  } catch (error) {
    // isSignedOut: HOPS says this sign-in had already ended, so it is signed out, as asked; the session-ended
    // handler has said so. Anything else is never a silent "logged out": the server may still hold the session.
    if (!isSignedOut(error)) {
      logError('Logout', error);
      const detail = error instanceof Error && error.message ? errorReasonShort(error) : UNREACHABLE_SHORT;
      toast.error(`Signed out in this browser, but HOPS didn't confirm it (${detail}), so your sign-in may still work elsewhere until it runs out. To be sure, change the password (Settings › Password).`);
    }
  } finally {
    signInEnded.set(false);
    isAuthenticated.set(false);
    mustChangePassword.set(false);
    // Edit mode will automatically disable via its subscription to isAuthenticated
  }
  return true;
}
