import { isKept, keptTime, dropKeptConfigReads } from '#lib/utils/swCache.ts';
import { notePortAtLoad } from '#lib/settings/restartHops.ts';
import { untrack } from 'svelte';
import { writable, derived, get, toStore, type Readable } from 'svelte/store';
import type { Config } from '#lib/types/index.ts';
import type { ConfigDashboard, TreeConfig, TreeDashboard } from '#lib/types/layout.ts';
import type { FreshLayout } from '#lib/utils/api.ts';
import {
  getConfig,
  getConfigFor,
  getDashboard,
  dismissNotice,
  updateSetting,
  updateSettingList,
  resetSetting,
  type SettingSaved,
  saveDashboard,
  deleteDashboard as apiDeleteDashboard,
  deleteDashboards as apiDeleteDashboards,
  createDashboard as apiCreateDashboard,
  reorderDashboards as apiReorderDashboards,
  duplicateDashboard as apiDuplicateDashboard,
  ConflictError,
  EditLeaseError,
  MigrationFailedError,
  httpStatusOf,
  outcomeUnknown,
  PAGE_OUT_OF_DATE,
} from '#lib/utils/api.ts';
import { SIGNED_OUT_TEXT } from '#lib/utils/answerText.ts';
import { page } from '$app/state';
import { toast } from './toast';
import { dropStoredLeftovers } from './folderView';
import { isBackendOffline } from './backendStatus';
import { isOffline } from './network';
import { logError, errorReason, errorReasonShort, writeFailed } from '#lib/utils/errors.ts';
import { refreshStatusBase, refreshAllStatusBases } from './statusCheckBase';
import { refreshAllStatuses } from './status';
import { READ_FORMAT } from '#lib/generated/wire.ts';
import { withLook, sameSettings, type DashboardLook } from '#lib/editor/dashboardLook.ts';
import { dateStyle, dateStyleValue, setHopsTimeZone, zoneProblem } from '#lib/utils/dateTime.ts';
import { countWords, formatCount } from '#lib/utils/formatCount.ts';
import { named } from '#lib/utils/untitled.ts';
import { onePathForm } from '#lib/utils/dashboardPath.ts';

/**
 * The refusal of a write from the signed-out view of the dashboards (loaded with no full sign-in):
 * it leaves out a signed-in-only remote script tile's computer, script and time limit and every status
 * check's rules, so a save from it would erase them.
 */
export const SIGNED_OUT_VIEW =
  "Not saved: this page holds the signed-out view of your dashboards, which leaves out some tile settings; reload the page while signed in, then make your change again.";

/** Why ensureFullConfig could not get past the signed-out view. */
export const STILL_SIGNED_OUT_VIEW =
  'HOPS sent the signed-out view of your dashboards, which leaves out some tile settings. Sign in again, then try again.';

/**
 * Why nothing may be saved into `doc`, or null: it is the signed-out view, or it is not in this build's wire
 * form. This build reads and writes the wire form of READ_FORMAT, so it never saves into an answer marked with
 * another `format` (or none: one served by another HOPS): the write is refused with PAGE_OUT_OF_DATE, said on
 * screen, instead of mixing forms. Every write that sends dashboards from the store asks this first.
 */
export function layoutFormProblem(doc: TreeConfig | null | undefined): string | null {
  if (doc?.signedOutView) return SIGNED_OUT_VIEW;
  return doc?.format === READ_FORMAT ? null : PAGE_OUT_OF_DATE;
}

/** The wire-form check for a write: toast and throw when nothing may be saved into the held document. */
export function assertLayoutForm(): void {
  const why = layoutFormProblem(get(config));
  if (why) {
    toast.error(why);
    throw new Error(why);
  }
}

// GET /api/config's answer, as the server sends it (WireConfig: its format marker, dashboards and the read's
// facts), with an admin's notices beside it. null until it has loaded (or when it failed).
export const config = writable<Config | null>(null);

// The "Date and time style" setting reaches every page (public dashboards too) with each config read,
// the way signedOutButtons does: lib/utils/dateTime.ts formats by it.
// Only a change in what HOPS sent is applied: an unrelated config update carrying an older copy never
// puts back a style Global settings has just saved.
let servedDateStyle: unknown;
config.subscribe((c) => {
  if (!c || c.dateStyle === servedDateStyle) return;
  servedDateStyle = c.dateStyle;
  const style = dateStyleValue(c.dateStyle);
  if (style) dateStyle.set(style);
});

// The HOPS time zone (tenet 13) reaches every page the same way, public dashboards too: every time
// shown follows it (lib/utils/dateTime.ts), and a running page follows a change on its next read.
let servedTimeZone: unknown;
config.subscribe((c) => {
  if (!c || c.timeZone === undefined || c.timeZone === servedTimeZone) return;
  servedTimeZone = c.timeZone;
  setHopsTimeZone(c.timeZone);
});

// A zone this browser can't show: the times are in UTC, said once per page (never silently).
let saidZoneProblem: string | null = null;
zoneProblem.subscribe((why) => {
  if (!why || why === saidZoneProblem) return;
  saidZoneProblem = why;
  toast.warning(why, 0);
});

/**
 * Dashboards in display order: by `position` (PUT /api/dashboards/order rewrites
 * it), document order for ties and for one without a readable position.
 */
export function sortedDashboards<T extends ConfigDashboard>(list: readonly T[] | undefined): T[] {
  const all = Array.isArray(list) ? list : [];
  const key = (d: T): number => (typeof d.position === 'number' && Number.isFinite(d.position) ? d.position : Infinity);
  return all
    .map((d, i) => ({ d, i, k: key(d) }))
    .sort((a, b) => (a.k === b.k ? a.i - b.i : a.k - b.k))
    .map((x) => x.d);
}

// Every dashboard, in display order.
export const dashboards = derived(config, ($config) => sortedDashboards($config?.dashboards));

// HOPS's answer about the dashboards (the config itself, in the wire form), for the renderer and editor.
export const layoutDoc = derived(config, ($config): TreeConfig | null => $config ?? null);

// The page's address as a store, for the store below: read afresh at each subscribe, and sent on at each
// navigation. Only read while a page is drawn (SvelteKit refuses it anywhere else on a server).
const pageAddress: Readable<{ url: typeof page.url; params: typeof page.params }> = {
  subscribe: (run, invalidate) => untrack(() => toStore(() => ({ url: page.url, params: page.params })).subscribe(run, invalidate))
};

// The current page's dashboard, resolved exactly as the [dashboard] route
// resolves it (path first, then id). Uses the route's DECODED param (as the
// route does), never the encoded pathname, so "/my%20dash" resolves the
// dashboard at "/my dash".
export const currentRoute = derived([config, pageAddress], ([$config, $page]) => {
  const seg = $page.params?.dashboard;
  return $config && seg ? resolveDashboardRoute(seg, $config) : undefined;
});

/** The whole dashboard `id` of `doc` (an index entry, whose content has not arrived, is not one). */
export function findLayoutDashboard(id: string, doc: TreeConfig | null): TreeDashboard | undefined {
  const d = doc?.dashboards.find((x) => x.id === id);
  return d && d.partial !== true ? d : undefined;
}

/**
 * The dashboard's effective "animated folder backgrounds" setting, as the
 * server computed it into GET /api/config's read-only `display` block
 * — readable by every viewer. Until it is known it is false: a
 * folder shows its first image still, never a guessed animation.
 */
const animatedSettingCache = new Map<string, Readable<boolean>>();
export function animatedFolderBackgroundsFor(dashboardId: string): Readable<boolean> {
  let r = animatedSettingCache.get(dashboardId);
  if (!r) {
    r = derived(config, ($config) => {
      const d = $config?.dashboards.find((x) => x.id === dashboardId);
      return d?.display?.animatedFolderBackgrounds === true;
    });
    animatedSettingCache.set(dashboardId, r);
  }
  return r;
}

/**
 * The global "Keep the tabs and Recently used at the top while scrolling" setting, as the server
 * computed it into the dashboard's read-only `display` block (every viewer can read it). Until it is
 * known it is false: the bars scroll as they always have, never a guessed stick.
 */
const stickyBarsCache = new Map<string, Readable<boolean>>();
export function stickyBarsFor(dashboardId: string): Readable<boolean> {
  let r = stickyBarsCache.get(dashboardId);
  if (!r) {
    r = derived(config, ($config) => $config?.dashboards.find((x) => x.id === dashboardId)?.display?.stickyBars === true);
    stickyBarsCache.set(dashboardId, r);
  }
  return r;
}

// True while the held document is known to be older than a write that just
// succeeded (its response carried no fresh document) and a reload is in
// flight or failed. The renderer shows a refreshing state instead of the old
// tree; loadConfig clears it once a fresh config has landed.
export const layoutStale = writable(false);

// True while the held document came from the service worker's kept copy, of any age, not from the
// server. Stays on until a read from the server lands; the page says so meanwhile (OfflineBanner).
export const showingKept = writable(false);
/** Why the saved copy on show could not be updated. Null: no read has failed over it yet. */
export const keptFailure = writable<string | null>(null);

const KEPT_READ_FAILED = 'the server did not answer with your dashboards';

/**
 * When the saved copy on show was taken (UTC with a Z, R3): the banner says it. Null when that isn't known (a copy
 * whose answer had no time) or the page holds HOPS's own answer.
 */
export const keptAt = writable<string | null>(null);

/**
 * The page now shows `answer`, a kept copy: all of it (`joining` false), or joining what the page holds (one
 * dashboard, or a refresh's settings). A page made of two kept copies is as old as the older; when either's time
 * isn't known, the page's isn't.
 */
function showKept(answer: object, joining: boolean): void {
  const at = keptTime(answer);
  const held = joining && get(showingKept) ? get(keptAt) : at;
  keptAt.set(at && held ? (Date.parse(held) <= Date.parse(at) ? held : at) : null);
  showingKept.set(true);
  keptFailure.set(KEPT_READ_FAILED);
}

/** The page holds HOPS's own answer, or nothing: no saved copy on show. */
function showFresh(): void {
  showingKept.set(false);
  keptAt.set(null);
}

// Loading state
export const configLoading = writable(true);
/** Resolves once a first load of the dashboards has ended, well or not (at once when none runs). */
export async function waitForFirstLoad(): Promise<void> {
  await new Promise<void>((resolve) => {
    const unsubscribe = configLoading.subscribe((loading) => {
      if (loading) return;
      setTimeout(() => unsubscribe(), 0); // never inside the subscribe call itself
      resolve();
    });
  });
}

// Error state
export const configError = writable<string | null>(null);

// Set when a write was rejected because the dashboard changed elsewhere
// (HTTP 409). Persistent: only loadConfig() (Reload) clears it, so a change
// that was NOT saved can never look saved.
export const saveConflict = writable<{ dashboardId: string } | null>(null);

// Set (to the failure's plain message, never technical words) while the stored config failed to
// migrate to v3 and the server refuses config-touching requests (HTTP 503).
export const migrationFailure = writable<string | null>(null);
/** Why the migration failed (MigrationFailedError.kind), so the page gives advice that helps. */
export const migrationFailureKind = writable<string>('');
/** What will help, in the server's words (for the start-up upgrade: its own words). */
export const migrationFailureHint = writable<string>('');
/** The start-up upgrade's words ask for a report: the page gives where. */
export const migrationFailureReport = writable<boolean>(false);

/** Show the migration-failed page for `error`. */
export function noteMigrationFailure(error: MigrationFailedError) {
  migrationFailureKind.set(error.kind);
  migrationFailureHint.set(error.hint ?? '');
  migrationFailureReport.set(error.report === true);
  migrationFailure.set(error.message);
}

/**
 * Set (to the reason) when the last re-read of the server notices failed: the held notices may
 * no longer match the document, and the banner says so instead of presenting them as fresh.
 */
export const noticesStale = writable<string | null>(null);

// "Show the edit and Settings buttons when signed out", off. This is what the navbar hides by, and
// it is a tidy-up only: /settings still asks for the password and the server's auth never reads it.
// It comes from HOPS's answer only: the config held, a fresh read or, when HOPS can't be reached,
// the kept copy (marked, showingKept), which carries it as it carries everything else. A later read
// that fails leaves the last answer standing. With nothing held (the first answer on its way, or a
// first read that failed) the buttons show (owner, 2026-12-15: "show"), so no visitor waits with no
// visible way in; they hide only once a held answer says off.
export const signedOutButtonsHidden = derived(config, ($config) => $config !== null && $config.signedOutButtons === false);

// An older build kept this answer in the browser too (hops_signed_out_buttons_hidden). It is no
// longer read: removed quietly, once, at start, the folder views' way (dropStoredLeftovers).
dropStoredLeftovers((k) => k === 'hops_signed_out_buttons_hidden');

// Server notices dismissed in this page session. A re-read that began before the dismissal
// succeeded must not bring one back.
const dismissedNotices = new Set<string>();

function withoutDismissed(c: Config): Config {
  if (!c.notices || dismissedNotices.size === 0) return c;
  return { ...c, notices: c.notices.filter((n) => !dismissedNotices.has(n.id)) };
}

/** Dismiss a server notice (stored on the server). Hidden only once the server agreed; rethrows on failure. */
export async function dismissServerNotice(id: string): Promise<void> {
  await dismissNotice(id);
  dismissedNotices.add(id);
  config.update((c) => (c?.notices ? { ...c, notices: c.notices.filter((n) => n.id !== id) } : c));
}

/**
 * True when the layout should replace the page with the migration-failed
 * notice. Exempt: "/" (shows the notice itself) and every Settings page, the
 * admin home (sign-in + Backups, the remedy), which shows it on top.
 */
export function showMigrationFailedPage(pathname: string, failure: string | null): boolean {
  return failure !== null && pathname !== '/' && pathname !== '/settings' && !pathname.startsWith('/settings/');
}

// Record a failed write where the user can see it. Conflicts raise the
// persistent banner; a migration failure swaps in the migration-failed page.
function noteSaveFailure(error: unknown) {
  if (error instanceof ConflictError) {
    saveConflict.set({ dashboardId: error.dashboardId });
  } else if (error instanceof MigrationFailedError) {
    noteMigrationFailure(error);
  }
}

/** Toast a failed dashboard write: `what` is e.g. "Not saved" / "Not deleted". */
function toastWriteFailure(what: string, error: unknown, note = '') {
  const tail = note ? ` ${note}` : '';
  if (error instanceof Error && error.message === 'SESSION_EXPIRED') {
    toast.error(`${SIGNED_OUT_TEXT}${tail}`);
  } else if (error instanceof ConflictError) {
    toast.error(`${what} — changed somewhere else${tail ? `.${tail}` : ''}`);
  } else if (error instanceof EditLeaseError) {
    // Being edited in another browser: already said, in the server's words, with Take over editing
    // (editLease.ts, through api.ts), in a message that stays.
  } else {
    const msg = error instanceof Error && error.message ? writeFailed(what, error.message) : `${what}.`;
    toast.error(tail ? `${msg.replace(/\.*$/, '')}.${tail}` : msg);
  }
}

// ---------------------------------------------------------------------------
// Partial loading (viewer pages). The first load of "/" or a dashboard page fetches the index of
// every dashboard plus the open one in full (GET /api/config?dashboard=); the other dashboards
// then arrive in the background (GET /api/config). Until they have, the store holds index entries
// (`partial: true`): consumers that need every dashboard check hasPartialDashboards() and show
// `otherDashboards` (loading / failed, with Retry) instead of a partial set. Settings, the editor,
// reports, export and anything that writes call ensureFullConfig() first.
// ---------------------------------------------------------------------------

/** Whether the background load of the other dashboards is in flight, done, or failed (and why). */
export type OtherDashboardsState = 'loading' | 'ready' | { error: string };
export const otherDashboards = writable<OtherDashboardsState>('loading');

/** True while `c` holds index entries (dashboards whose content has not arrived). */
export function hasPartialDashboards(c: TreeConfig | null | undefined): boolean {
  return !!c && (c.dashboards ?? []).some((d) => d?.partial === true);
}

/**
 * True while `c` is not the whole config a signed-in admin works on: it holds index entries, or it
 * is the signed-out view. Settings and Add to HOPS wait (ensureFullConfig) until it is false.
 */
export function needsWholeConfig(c: TreeConfig | null | undefined): boolean {
  return hasPartialDashboards(c) || c?.signedOutView === true;
}

/** Per dashboard id: the one-dashboard read the route started for an index entry, while it runs or after it failed. */
export const dashboardFetches = writable<Record<string, 'loading' | { error: string }>>({});

interface LoadOptions {
  background?: boolean;
  dashboard?: string;
  afterMismatch?: boolean;
  quiet?: boolean;
}

// Every loadConfig takes a new number; an answer that comes back after a newer load started is
// dropped (the newer one owns the store), so answers from two loads are never mixed.
let loadSeq = 0;
let inFlight: { seq: number; light: boolean; promise: Promise<void> } | null = null;
// Once something needs every dashboard (Settings, the editor, a write), every later load is a
// whole-config load.
let fullWanted = false;
/** How long waiting for every dashboard may take before it is a visible failure, with Retry. */
export const WHOLE_LOAD_TIMEOUT_MS = 60_000;
// configRevision of the held index (null when the store holds the whole document).
let heldConfigRevision: string | null = null;
let rest: { seq: number; promise: Promise<void> } | null = null;
// Dashboards whose one-dashboard read disagreed with the index and already had their one reload.
// A load that does not come from a mismatch (a Retry, say) forgets them, and so does the dashboard
// arriving whole: that read worked, so a later change gets its own reload.
const mismatchReloaded = new Set<string>();

/** The failure when a dashboard's own read still disagrees with the index after one reload. */
export const DASHBOARD_MISMATCH =
  "This dashboard doesn't match the dashboard list, even after reloading. Check the connection and try again.";

/** An edit session holds a draft of the whole document: from now on nothing may load less. */
export function noteWholeConfigNeeded(): void {
  fullWanted = true;
}

/** Test hook: forget the partial-loading state between tests. */
export function resetPartialLoadingForTests(): void {
  loadSeq++;
  inFlight = null;
  fullWanted = false;
  heldConfigRevision = null;
  rest = null;
  mismatchReloaded.clear();
  otherDashboards.set('loading');
  dashboardFetches.set({});
  keptFailure.set(null);
}

/** The route's dashboard segment ("" on "/"): what a reload of the index asks for. */
function viewerKey(): string {
  return untrack(() => page.params?.dashboard) ?? '';
}

// Load configuration from API. A reload of a held-but-stale layout runs in the
// background: the dashboard stays mounted, and the canvas (TabCanvas) shows
// "Refreshing layout" instead of the old tree. The active tab id and this
// visit's folder views and pages survive and are re-resolved against the fresh layout
// when it lands (Dashboard follows the tab by id; TabCanvas closes any folder
// open in place that is no longer there). Only a first load (or a reload
// with no held config) shows the global loading screen. A failure is surfaced
// either way (configError).
//
// `dashboard` (a viewer page's route segment, "" for "/") loads only that dashboard in full plus
// the index of the rest, then the rest in the background (see above). Without it, or once the
// whole config is wanted, the whole document is loaded.
//
// `quiet` is a retry nobody asked for: what the page shows (an error card and its Retry included)
// stays exactly as it is until an answer lands. A failed one changes nothing a viewer can see.
export function loadConfig(opts: LoadOptions = {}): Promise<void> {
  const seq = ++loadSeq;
  // The light read only ever replaces nothing or another index: once the store holds every
  // dashboard (or something needs them, an edit session included) it is never downgraded.
  const held = get(config);
  const light = opts.dashboard !== undefined && !fullWanted && (held === null || hasPartialDashboards(held));
  const promise = runLoad(seq, light, opts);
  const load = { seq, light, promise };
  inFlight = load;
  const clear = () => {
    if (inFlight === load) inFlight = null;
  };
  promise.then(clear, clear);
  return promise;
}

async function runLoad(seq: number, light: boolean, opts: LoadOptions) {
  const quiet = opts.quiet === true;
  rest = null;
  if (!quiet) dashboardFetches.set({});
  if (!opts.afterMismatch) mismatchReloaded.clear();
  const background = (opts.background === true || get(layoutStale)) && get(config) !== null;
  if (!background && !quiet) configLoading.set(true);
  if (!quiet) configError.set(null);
  // Held index entries: the other dashboards are on their way again (this load brings them, or
  // starts their background load). Waiting on them is bounded, so it always ends visibly.
  const partialHeld = hasPartialDashboards(get(config));
  if (partialHeld && !quiet) otherDashboards.set('loading');

  try {
    if (light) {
      const answer = await getConfigFor(opts.dashboard as string);
      if (seq !== loadSeq) return; // superseded: a newer load owns the store
      const held = get(config);
      if (held !== null && !hasPartialDashboards(held)) {
        // A write's whole document landed meanwhile: never replaced by an index.
        otherDashboards.set('ready');
        return;
      }
      adoptLoaded(answer.config);
      heldConfigRevision = answer.configRevision;
      if (hasPartialDashboards(answer.config)) void startRest(seq, opts.afterMismatch === true).catch(() => undefined); // nsf: allow The outcome shows through otherDashboards ({error}), which loadRest sets.
      else otherDashboards.set('ready');
    } else {
      // Bounded even with nothing partial held: retries wait for a running load, so a stuck one
      // would stop them all.
      const data = await getConfig({ timeoutMs: WHOLE_LOAD_TIMEOUT_MS });
      if (seq !== loadSeq) return;
      adoptLoaded(data);
      heldConfigRevision = null;
      otherDashboards.set('ready');
    }
  } catch (error) {
    if (seq !== loadSeq) return;
    if (error instanceof MigrationFailedError) {
      // Never keep showing an old config as if it were current.
      config.set(null);
      showFresh();
      noteMigrationFailure(error);
    }
    logError('Config load', error);
    // A quiet retry that fails over held data leaves it on show: it never swaps a page for a card.
    if (!quiet || get(config) === null) configError.set(errorReason(error));
    // A held index whose reload failed: the other dashboards are not coming either.
    // A quiet retry replaces a background load that was on its way, so waiting on it ends here too.
    if (hasPartialDashboards(get(config)) && (!quiet || get(otherDashboards) === 'loading')) {
      otherDashboards.set({ error: errorReason(error) });
    }
    if (quiet && get(showingKept)) keptFailure.set(errorReasonShort(error));
  } finally {
    if (seq === loadSeq) configLoading.set(false);
  }
}

/**
 * Read again, quietly, what this page needs: a viewer page its dashboard (plus the rest in the
 * background), any other page the whole config.
 */
export function retryLoadForPage(): Promise<void> {
  const id = untrack(() => page.route?.id);
  const viewer = id === '/' || id === '/[dashboard]';
  return loadConfig(viewer ? { quiet: true, background: true, dashboard: viewerKey() } : { quiet: true, background: true });
}

/** Whether a config read is running: a load, the background one for the other dashboards, or one dashboard's. */
export function configReadRunning(): boolean {
  return inFlight !== null || rest !== null || Object.values(get(dashboardFetches)).includes('loading');
}

function adoptLoaded(data: Config): void {
  for (const d of data.dashboards ?? []) if (d.partial !== true) mismatchReloaded.delete(d.id);
  config.set(withoutDismissed(data));
  // The app's page loaded with this port waiting (the first fresh admin read notes it; later ones don't).
  if (!isKept(data) && typeof data.restartPortWaiting === 'number') notePortAtLoad(data.restartPortWaiting > 0 ? data.restartPortWaiting : null);
  if (isKept(data)) showKept(data, false);
  else {
    showFresh();
    keptFailure.set(null);
  }
  configError.set(null);
  noticesStale.set(null);
  // A fresh whole read brings the settings too (N1); a kept copy is not fresh, so the line stays.
  if (!isKept(data)) settingsStale.set(null);
  layoutStale.set(false);
  migrationFailure.set(null);
  saveConflict.set(null);
}

/** The background load of the other dashboards for load `seq` (one at a time; joined if running). */
function startRest(seq: number, afterMismatch = false): Promise<void> {
  if (rest && rest.seq === seq) return rest.promise;
  otherDashboards.set('loading');
  const promise = loadRest(seq, afterMismatch);
  rest = { seq, promise };
  const clear = () => {
    if (rest?.promise === promise) rest = null;
  };
  promise.then(clear, clear);
  return promise;
}

/**
 * Whether a dashboard the page holds in full (one it shows) is at another revision in `full`, or
 * gone from it. Index entries do not count: nothing of theirs but index fields was shown.
 */
function shownDashboardChanged(held: Config, full: Config): boolean {
  const byId = new Map(full.dashboards.map((d) => [d.id, d] as const));
  return held.dashboards.some((d) => d.partial !== true && byId.get(d.id)?.revision !== d.revision);
}

async function loadRest(seq: number, afterMismatch: boolean): Promise<void> {
  let full: Config;
  try {
    full = await getConfig({ timeoutMs: WHOLE_LOAD_TIMEOUT_MS });
  } catch (error) {
    if (seq !== loadSeq) return; // superseded: the newer load reports its own outcome
    logError('Other dashboards load', error);
    otherDashboards.set({ error: errorReason(error) });
    throw error;
  }
  if (seq !== loadSeq) return; // superseded: the newer load fetches its own
  const held = get(config);
  if (!held) {
    otherDashboards.set('ready'); // nothing left to complete: never a "Loading" line with no end
    return;
  }
  if (!afterMismatch && shownDashboardChanged(held, full)) {
    // The dashboard on screen changed since the index was read: never show it next to the newer
    // others. Reload index + open + rest at the new state, through the stale-layout path.
    layoutStale.set(true);
    await loadConfig({ background: true, dashboard: viewerKey(), afterMismatch: true });
    return;
  }
  // Index and contents at one state (or, after one reload, the whole document as it now is: still
  // a single state, never mixed). The index view is replaced in one step.
  adoptLoaded(full);
  configError.set(null);
  heldConfigRevision = null;
  otherDashboards.set('ready');
}

/** Retry the background load of the other dashboards (its outcome shows in `otherDashboards`). */
export async function retryOtherDashboards(): Promise<void> {
  if (!hasPartialDashboards(get(config))) return;
  try {
    await startRest(loadSeq);
  } catch {
    // nsf: allow The outcome is shown through otherDashboards ({error}), which loadRest sets.
  }
}

/**
 * Resolve once the store holds every dashboard in full (Settings, the editor, reports, export,
 * writes). Rejects, with the reason, when they could not be loaded; the failure is also visible
 * through `otherDashboards` / `configError`. From now on every reload loads the whole config.
 */
export async function ensureFullConfig(): Promise<void> {
  fullWanted = true;
  // The signed-out view (loaded before signing in) lacks what signed-in-only remote script tiles and status
  // checks hold: never edited or saved from. Read the whole config again, as the signed-in admin.
  // A failure is shown through otherDashboards (with Retry) as well as thrown.
  if (get(config)?.signedOutView) {
    otherDashboards.set('loading');
    await loadConfig({ background: true });
    // A newer read took this one over (signing in starts one of its own): this one's answer was dropped, so
    // the store still holds the signed-out view. Wait for the newer read: its answer is the one that counts.
    for (let i = 0; i < 3 && inFlight; i++) await inFlight.promise;
    const err = get(configError);
    if (err) {
      otherDashboards.set({ error: err });
      throw new Error(err);
    }
    stillSignedOutView();
  }
  for (let attempt = 0; attempt < 3; attempt++) {
    const held = get(config);
    // (A signed-out read that landed meanwhile is refused below, never taken as whole.)
    if (held && !hasPartialDashboards(held)) return stillSignedOutView();
    if (inFlight && !inFlight.light) {
      await inFlight.promise; // a whole-config load already running: join it
    } else if (!held || inFlight) {
      // Nothing held, or a light load in flight: load the whole config now (it supersedes that).
      await loadConfig({ background: true });
    } else {
      await startRest(loadSeq);
      continue;
    }
    const err = get(configError);
    if (err) throw new Error(err);
  }
  const held = get(config);
  if (held && !hasPartialDashboards(held)) return stillSignedOutView();
  const why = 'The dashboards kept changing while loading. Try again.';
  otherDashboards.set({ error: why });
  throw new Error(why);
}

/**
 * Signed out (or the session ended): the held config is the admin's, with what the signed-out view
 * leaves out. It is dropped at once, with any kept copy of a config read in this browser's caches,
 * and the signed-out view is read in its place (a failure shows like any load's). Nothing is done
 * when nothing is held or the signed-out view already is.
 */
export async function forgetSignedInView(): Promise<void> {
  const held = get(config);
  if (!held || held.signedOutView) return;
  // Every read still in flight was asked as the admin: its answer must never land after this.
  loadSeq++;
  inFlight = null;
  rest = null;
  config.set(null);
  showFresh();
  try {
    await dropKeptConfigReads();
  } catch (error) {
    // The admin answers are no longer kept (swMayCache); this clears copies an older HOPS kept.
    logError('Dropping the offline copies of the dashboards', error);
    toast.error(`Couldn't clear this browser's offline copy of the dashboards: ${errorReason(error)}`);
  }
  const id = untrack(() => page.route?.id);
  const viewer = id === '/' || id === '/[dashboard]';
  await loadConfig(viewer ? { dashboard: viewerKey() } : {});
}

/** Throw (and show, through otherDashboards) when the store holds the signed-out view. */
function stillSignedOutView(): void {
  if (!get(config)?.signedOutView) return;
  otherDashboards.set({ error: STILL_SIGNED_OUT_VIEW });
  throw new Error(STILL_SIGNED_OUT_VIEW);
}

/**
 * Fetch one dashboard the store holds only as an index entry (the route opened it before the
 * background load arrived). Taken only when it matches the held index (same configRevision), or
 * is a kept copy at the held dashboard revision (shown marked as a saved copy); otherwise the page reloads index + open dashboard + rest at the new state, once: copies that
 * still disagree (kept copies offline never converge) are a failure. A failure is kept in
 * dashboardFetches for the route to show, with Retry, which starts afresh.
 */
export async function fetchDashboard(id: string): Promise<void> {
  const seq = loadSeq;
  if (get(dashboardFetches)[id] === 'loading') return;
  dashboardFetches.update((m) => ({ ...m, [id]: 'loading' }));
  const settle = (state?: { error: string }) =>
    dashboardFetches.update((m) => {
      const { [id]: _old, ...others } = m;
      return state ? { ...others, [id]: state } : others;
    });
  try {
    const answer = await getDashboard(id);
    if (seq !== loadSeq) {
      // A newer load owns the store. A quiet one left this entry in place: end it, so the route
      // can fetch again if the dashboard is still only an index entry.
      settle();
      return;
    }
    const held = get(config);
    const entry = held?.dashboards.find((d) => d.id === id);
    if (!held || !entry || entry.partial !== true) {
      mismatchReloaded.delete(id);
      settle(); // the background copy arrived meanwhile
      return;
    }
    // A kept copy at the same dashboard revision is taken even at another configRevision (a global
    // display change between the two kept copies): reloading would bring back the same cached
    // copies, and the page is marked as a saved copy below.
    const keptSameDashboard = isKept(answer) && answer.revision === entry.revision;
    if (!keptSameDashboard && (answer.configRevision !== heldConfigRevision || answer.revision !== entry.revision)) {
      if (mismatchReloaded.has(id)) {
        settle({ error: DASHBOARD_MISMATCH });
        return;
      }
      mismatchReloaded.add(id);
      settle();
      void loadConfig({ background: true, dashboard: viewerKey(), afterMismatch: true });
      return;
    }
    mismatchReloaded.delete(id);
    settle();
    config.set({
      ...held,
      dashboards: held.dashboards.map((d) => (d.id === id ? answer.dashboard : d)),
      // A signed-out copy of one dashboard makes the whole store the signed-out view.
      ...(answer.signedOutView ? { signedOutView: true } : {})
    });
    if (isKept(answer)) showKept(answer, true);
  } catch (error) {
    if (seq !== loadSeq) {
      settle();
      return;
    }
    logError('Dashboard load', error);
    settle({ error: errorReason(error) });
  }
}

/**
 * After any successful write: take the response's fresh document into the
 * store (keeping the admin's notices, which only GET carries). A response
 * without one leaves the held document unusable: it is marked stale and
 * reloaded, never presented as current.
 */
export function applySavedLayout(fresh: FreshLayout | undefined): void {
  const layout = fresh?.layout;
  if (layout && Array.isArray(layout.dashboards)) {
    const held = get(config);
    const serverNotices = held?.notices;
    // The write's answer about the dashboards, as sent (its format marker included: a response without it blocks
    // the next save); the admin's notices stay as held.
    config.set({
      ...layout,
      ...(serverNotices ? { notices: serverNotices } : {}),
      ...(held?.noticesUnreadable ? { noticesUnreadable: held.noticesUnreadable } : {})
    });
    showFresh(); // the write's own answer: the server's document
    // Server notices are computed per GET from the document, so any write can
    // change them (a listed dashboard switched on or deleted, or a new one): read them again.
    void refreshNotices();
    // Tile badges follow the saved levels: re-read the mounted tiles' status now, not in 30 s.
    void refreshAllStatuses();
    return;
  }
  layoutStale.set(true);
  void loadConfig();
}

/**
 * Re-read the server-computed parts of the document after a write: the notices, the signed-out
 * buttons and each dashboard's read-only `display` block (computed from the global values when a
 * dashboard has no override -- so a global Settings save changes it). The rest of the document came with
 * the write and is not taken. A failed read is visible: a toast, and the held notices are marked
 * "may be out of date" (noticesStale) until a later read succeeds.
 *
 * Reads can overlap (two quick saves); only the latest one started is applied, so an older
 * response resolving last never overwrites a newer one.
 */
let refreshSeq = 0;

/**
 * Re-read the server notices now (e.g. once the admin has signed in: backup problems are only
 * sent to a signed-in admin, so a page loaded signed-out holds none).
 */
export function refreshServerNotices(): Promise<void> {
  return refreshNotices();
}

/**
 * Show a write's `warning` (the safety backup before it failed, but the change was saved). It
 * stays until closed (never a 4-second flash), and the notices are re-read so the persistent
 * backup notice appears in Settings too.
 */
export function showSaveWarning(warning: string): void {
  toast.warning(warning, 0);
  if (get(config)) void refreshNotices();
}

/** A return counts only after the window was away (blurred, not into an iframe of this page) this long. */
export const RETURN_AWAY_MS = 3_000;
/** At most one return re-read in this long (a tab flicked back and forth reads once). */
export const RETURN_GAP_MS = 30_000;

/**
 * Bumped on each real return that re-reads the settings: pages holding settings of their own (Settings ›
 * Global settings, the Animations choice outside a dashboard) read theirs again then.
 */
export const settingsReturn = writable(0);

/**
 * A return re-read failed (why): the settings on this page may be out of date. Set until a read
 * succeeds; NoticesBanner shows a lasting line while it is set (the toast is shown once per run of
 * failures). It is NOT noticesStale: the signed-out buttons keep the server's last word (C4), since a
 * short blip on a wall dashboard must not bring back buttons the admin hid.
 */
export const settingsStale = writable<string | null>(null);

/**
 * A setting changed in another tab or browser (AU7): when this tab really comes back, the server-computed
 * settings are read once more (the date and time style, the signed-out buttons, each dashboard's display
 * block, the notices) and `settingsReturn` is bumped, so nothing keeps showing the old value until a
 * reload. A real return is the page becoming visible again after it was hidden, or the window getting
 * focus after it was away for RETURN_AWAY_MS or more. Focus moving inside the page (into an iframe tile
 * and back) never counts, and a brief trip to the address bar or devtools is under the limit. Never on
 * a timer, and at most one re-read per RETURN_GAP_MS. A viewer page holding only some dashboards reads
 * the light index (its own dashboard plus the index), as its load did. A failed read keeps the old
 * values and says so (settingsStale). Returns the uninstaller.
 */
export function refreshSettingsOnReturn(win: Window = window, doc: Document = document, now: () => number = Date.now): () => void {
  let hidden = doc.visibilityState === 'hidden';
  let blurredAt: number | null = null;
  let lastRead = -Infinity;
  let blurCheck: ReturnType<typeof setTimeout> | undefined;
  const returned = () => {
    blurredAt = null;
    if (now() - lastRead < RETURN_GAP_MS) return;
    // Nothing held yet: the first load brings everything.
    if (get(config) === null) return;
    lastRead = now();
    settingsReturn.update((n) => n + 1);
    // A config read already on its way brings the fresh values itself.
    if (configReadRunning()) return;
    void refreshNotices({ light: hasPartialDashboards(get(config)), fromReturn: true });
  };
  const onVisibility = () => {
    if (doc.visibilityState === 'hidden') {
      hidden = true;
      return;
    }
    if (!hidden) return;
    hidden = false;
    returned();
  };
  const inFrame = () => typeof HTMLIFrameElement !== 'undefined' && doc.activeElement instanceof HTMLIFrameElement;
  const onBlur = () => {
    // Focus went into an iframe on this page (a tile opened inside HOPS): still here.
    if (inFrame()) return;
    blurredAt = now();
    // The iframe takes focus just after the window's blur in some browsers.
    clearTimeout(blurCheck);
    blurCheck = setTimeout(() => {
      if (inFrame()) blurredAt = null;
    }, 0);
  };
  const onFocus = () => {
    if (blurredAt === null || hidden) return;
    if (now() - blurredAt < RETURN_AWAY_MS) {
      blurredAt = null;
      return;
    }
    returned();
  };
  doc.addEventListener('visibilitychange', onVisibility);
  win.addEventListener('blur', onBlur);
  win.addEventListener('focus', onFocus);
  return () => {
    clearTimeout(blurCheck);
    doc.removeEventListener('visibilitychange', onVisibility);
    win.removeEventListener('blur', onBlur);
    win.removeEventListener('focus', onFocus);
  };
}

/**
 * A return re-read failed (it threw, or only the kept copy answered): settingsStale says so lastingly;
 * the toast is said once per run of failures, and not at all while the outage notice already says HOPS
 * can't be reached.
 */
/** The toast when the notices and the dashboards' display settings couldn't be read again after a change. */
export const REFRESH_FAILED_TEXT =
  "Couldn't refresh the notices and dashboard display settings, so they may be out of date. Reload the page to update them.";

function returnReadFailed(why: string): void {
  const first = get(settingsStale) === null;
  settingsStale.set(why);
  if (first && !get(isBackendOffline) && !get(isOffline)) {
    // Why is the admin's only (R2, who is told why): a visitor's page holds the signed-out view.
    const reason = get(config)?.signedOutView ? '' : `: ${why}`;
    toast.error(`Couldn't refresh the settings on this page${reason}. They may be out of date; reload the page to update them.`);
  }
}

async function refreshNotices(opts: { light?: boolean; fromReturn?: boolean } = {}): Promise<void> {
  const light = opts.light === true;
  const mine = ++refreshSeq;
  try {
    // A viewer page holding an index reads the index again (its own dashboard plus the rest's entries).
    const fresh = light ? (await getConfigFor(viewerKey())).config : await getConfig();
    if (mine !== refreshSeq) return; // superseded: a newer read owns the result
    // A return read answered by the kept (cached) copy is a failed read (N2): nothing in it is taken
    // as fresh, and it is said as a throw is.
    if (opts.fromReturn && isKept(fresh)) {
      returnReadFailed(KEPT_READ_FAILED);
      return;
    }
    if (isKept(fresh)) {
      showKept(fresh, true);
    } else {
      // A viewer's page holds a dashboard HOPS no longer sends (deleted, or now Admin only: Task 93): read
      // the dashboards again, as a load does, so it leaves the switcher and, if it is the one on screen,
      // the page says there's no dashboard at this address. Only the signed-out view: an admin's page
      // follows deletions through its own checks (the edit session, the save conflict).
      const held = get(config);
      const freshIds = new Set((fresh.dashboards ?? []).map((d) => d.id));
      if (held?.signedOutView && fresh.signedOutView && held.dashboards.some((d) => !freshIds.has(d.id))) {
        const id = untrack(() => page.route?.id);
        const viewer = id === '/' || id === '/[dashboard]';
        noticesStale.set(null);
        settingsStale.set(null);
        await loadConfig(viewer ? { background: true, dashboard: viewerKey() } : { background: true });
        return;
      }
    }
    // Only dashboards the answer carries a display block for (an index entry has none: the held one stays).
    const freshDisplay = new Map((fresh.dashboards ?? []).filter((d) => !light || d.display !== undefined).map((d) => [d.id, d.display] as const));
    config.update((c) => {
      if (!c) return c;
      const { notices: _old, noticesUnreadable: _u, signedOutButtons: _b, dateStyle: _ds, timeZone: _tz, ...rest } = c;
      const kept = (fresh.notices ?? []).filter((n) => !dismissedNotices.has(n.id));
      const dashboards = c.dashboards.map((d) => {
        if (!freshDisplay.has(d.id)) return d;
        // Every dashboard of the answer carries its display block (WireDashboard, WireIndexEntry).
        const display = freshDisplay.get(d.id);
        return display ? { ...d, display } : d;
      });
      return {
        ...rest,
        dashboards,
        signedOutButtons: fresh.signedOutButtons,
        dateStyle: fresh.dateStyle,
        timeZone: fresh.timeZone,
        ...(kept.length > 0 ? { notices: kept } : {}),
        ...(fresh.noticesUnreadable ? { noticesUnreadable: fresh.noticesUnreadable } : {})
      };
    });
    noticesStale.set(null);
    settingsStale.set(null);
  } catch (error) {
    if (mine !== refreshSeq) return; // superseded: the newer read reports its own outcome
    logError('Notices refresh', error);
    if (error instanceof MigrationFailedError) {
      // HOPS failed to start (an upgrade, say): the failed page says what failed and what to do. A refresh can't help
      // until HOPS is started again, so it toasts nothing (review R26-2); the page shows the failed state.
      noteMigrationFailure(error);
      return;
    }
    const why = errorReasonShort(error);
    if (opts.fromReturn) {
      returnReadFailed(why);
      return;
    }
    noticesStale.set(why);
    // Plain words only (3.6e; owner 2026-12-08, "failure technical details should go"): what failed, what it means and
    // what to do. Why is on the notice itself ("may be out of date … (why)"), never a long raw error in a toast.
    toast.error(REFRESH_FAILED_TEXT);
  }
}

/**
 * Save one global setting (the Settings page). Afterwards everything derived from the global
 * values is re-read, so nothing shows the old value as current: the status-check gates the
 * editing dialogs hold (the global one is among them), the notices, each dashboard's computed
 * `display` block (animated folder backgrounds inherit the global value), the signed-out buttons
 * and the mounted tiles' status.
 */
export async function saveGlobalSetting(key: string, value: string | number): Promise<SettingSaved> {
  return afterGlobalSave(await updateSetting(key, value));
}

/** Save a list setting (trusted proxies, Other names for HOPS, syslog certificates): every entry, whole or not at all. */
export async function saveGlobalSettingList(key: string, list: string[]): Promise<SettingSaved> {
  return afterGlobalSave(await updateSettingList(key, list));
}

/** Reset one global setting: nothing is saved for it, so HOPS's default applies. */
export async function resetGlobalSetting(key: string): Promise<SettingSaved> {
  return afterGlobalSave(await resetSetting(key));
}

async function afterGlobalSave(saved: SettingSaved): Promise<SettingSaved> {
  await Promise.all([refreshAllStatusBases(), refreshNotices(), refreshAllStatuses()]);
  return saved;
}

// ---------------------------------------------------------------------------
// Serialized write queue. Dashboard-list writes (create, rename, delete,
// reorder, settings) run one at a time, and each reads the store only after
// the previous one's result has landed, so it always sends the latest
// revision it knows.
// ---------------------------------------------------------------------------
let saveQueue: Promise<unknown> = Promise.resolve();

function enqueueSave<T>(task: () => Promise<T>): Promise<T> {
  const next = saveQueue.then(task, task); // run on success or failure of prev
  // Don't poison the chain: future tasks should run even if this one rejected.
  saveQueue = next.catch(() => undefined); // nsf: allow This keeps the queue running, and the failure itself reaches the caller through next.
  return next;
}

/** The dashboard as the store holds it, or a visible refusal. */
function heldDashboard(id: string, what: string): TreeDashboard {
  const d = findLayoutDashboard(id, get(layoutDoc));
  if (!d) {
    const err = new Error(get(config) ? 'That dashboard is no longer on HOPS. Reload the page.' : "HOPS hasn't loaded your dashboards yet. Reload the page.");
    toast.error(`${what}: ${err.message}`);
    throw err;
  }
  if (typeof d.revision !== 'number') {
    const err = new Error("HOPS can't tell which version of this dashboard this page has. Reload the page and try again.");
    toast.error(`${what}: ${err.message}`);
    throw err;
  }
  return d;
}

/**
 * Create a dashboard (POST /api/dashboards). Resolves to the new id once the
 * store holds the fresh document; on failure the store is untouched, the
 * failure is shown and the error rethrown.
 */
export async function createDashboard(name: string, path: string): Promise<string> {
  return enqueueSave(async () => {
    try {
      const resp = await apiCreateDashboard(name, path);
      applySavedLayout(resp);
      toast.success(`Dashboard "${name}" created`);
      if (resp.warning) showSaveWarning(resp.warning);
      return resp.id;
    } catch (error) {
      logError('Dashboard create', error);
      noteSaveFailure(error);
      toastWriteFailure('Not created', error);
      throw error;
    }
  });
}

/**
 * The Edit dashboard dialog's Save from Settings › Dashboards (no edit session): the stored
 * dashboard with the dialog's name, address, header, background and New item size applied
 * (withLook, as the editor's draft applies them), saved at the revision THIS STORE holds (PUT
 * in the current form), so a change made elsewhere is a visible 409, never overwritten. Resolves true when it
 * saved, false when nothing had changed (nothing is sent). A failure is shown and rethrown.
 */
export async function saveDashboardDetails(id: string, look: DashboardLook): Promise<boolean> {
  return enqueueSave(async () => {
    const d = heldDashboard(id, 'Not saved');
    const next = withLook(d, look);
    if (next === d) return false;
    assertLayoutForm();
    // The dashboard's own settings changed in the dialog are in `next`: the same write (one revision).
    const changed = !sameSettings(d.settings, next.settings);
    try {
      // From the Edit dashboard dialog (its one caller): a refused name points at that dialog's own field.
      const resp = await saveDashboard(id, next, d.revision, { from: 'edit-dashboard-dialog' });
      applySavedLayout(resp);
      // The editing dialogs and the blocked-checks report read this dashboard's status-check gate.
      if (changed) void refreshStatusBase(id);
      toast.success(`Saved "${named(next.name)}"`);
      if (resp.warning) showSaveWarning(resp.warning);
      return true;
    } catch (error) {
      logError('Dashboard save', error);
      noteSaveFailure(error);
      toastWriteFailure('Not saved', error);
      throw error;
    }
  });
}

/**
 * Delete one dashboard, revision-checked against the revision THIS STORE
 * holds. On success the store takes the response's fresh document; on failure
 * the store is untouched, the failure is recorded (conflict banner /
 * migration page) and toasted, and the error is rethrown.
 */
export async function deleteDashboard(id: string): Promise<void> {
  return enqueueSave(async () => {
    const d = heldDashboard(id, 'Not deleted');
    try {
      const resp = await apiDeleteDashboard(id, d.revision);
      applySavedLayout(resp);
      toast.success(`Deleted "${named(d.name)}"`);
      if (resp.warning) showSaveWarning(resp.warning);
    } catch (error) {
      logError('Dashboard delete', error);
      noteSaveFailure(error);
      if (!saidDeleteUnknown(error, `"${named(d.name)}" was`)) toastWriteFailure('Not deleted', error);
      throw error;
    }
  });
}

/**
 * A delete that failed with an UNKNOWN outcome (no answer from HOPS, or an error from a proxy between
 * the browser and HOPS: outcomeUnknown): HOPS may have deleted it all the same. Says so (never "not
 * deleted") and reads the dashboards again so the list shows what is really there. False for a clear
 * refusal (the caller says it). `what` ends with its verb: '"Home" was', 'the 3 dashboards were'.
 */
function saidDeleteUnknown(error: unknown, what: string): boolean {
  if (error instanceof EditLeaseError || error instanceof ConflictError || error instanceof MigrationFailedError) return false;
  if ((error instanceof Error && error.message === 'SESSION_EXPIRED') || !outcomeUnknown(error)) return false;
  const status = httpStatusOf(error);
  const why = status === undefined
    ? 'No clear answer came back from HOPS.'
    : `An error (${status}) came from between this browser and HOPS, not from HOPS itself.`;
  toast.error(`${why} HOPS couldn't tell whether ${what} deleted, so the dashboards are being reloaded to show what is there now.`, 0);
  void loadConfig({ background: true });
  return true;
}

/**
 * Deletes several dashboards in ONE request (Settings › Dashboards, the ticked rows' Delete), each
 * at the revision this page holds: all or none, so a refusal never leaves some deleted. One id is
 * the single delete's request and words. Afterwards "Deleted N dashboards". A refusal from HOPS is
 * shown here (saying none were deleted); a failure whose outcome is unknown (no answer, or a proxy's
 * error) says so and reloads the list instead. Either is rethrown.
 */
export async function deleteDashboards(ids: string[]): Promise<void> {
  if (ids.length === 1) return deleteDashboard(ids[0]);
  return enqueueSave(async () => {
    const held = ids.map((id) => heldDashboard(id, 'Not deleted'));
    try {
      const resp = await apiDeleteDashboards(held.map((d) => ({ id: d.id, revision: d.revision })));
      applySavedLayout(resp);
      toast.success(`Deleted ${countWords(held.length, 'dashboard')}`);
      if (resp.warning) showSaveWarning(resp.warning);
    } catch (error) {
      logError('Dashboards delete', error);
      noteSaveFailure(error);
      if (saidDeleteUnknown(error, `the ${formatCount(held.length)} dashboards were`)) {
        // Said, and the list is being read again: never "none were deleted" when that isn't known.
      } else if (error instanceof Error && !(error instanceof EditLeaseError) && /^Nothing was deleted/.test(error.message)) {
        // The server's own refusals already say "Nothing was deleted".
        toast.error(error.message, 0);
      } else toastWriteFailure('Not deleted', error, 'None of them were deleted.');
      throw error;
    }
  });
}

/**
 * Duplicates a whole dashboard (its SAVED version) on the server; the copy goes right after the
 * original. Resolves the copy's id, name and path (the caller says them). A failure is shown here
 * and rethrown.
 */
export async function duplicateDashboard(id: string): Promise<{ id: string; name: string; path: string }> {
  return enqueueSave(async () => {
    try {
      const resp = await apiDuplicateDashboard(id);
      applySavedLayout(resp);
      if (resp.warning) showSaveWarning(resp.warning);
      return { id: resp.id, name: resp.name, path: resp.path };
    } catch (error) {
      logError('Dashboard duplicate', error);
      noteSaveFailure(error);
      // The server's own refusals already say "Couldn't duplicate …" with what to do; any other failure says the same
      // first words (R7: one pattern for every refused Duplicate, b4w B4).
      if (error instanceof Error && /^Couldn't duplicate/.test(error.message)) toast.error(error.message, 0);
      else toastWriteFailure("Couldn't duplicate the dashboard", error);
      throw error;
    }
  });
}

/**
 * Saves the dashboards' display order (every id exactly once): PUT /api/dashboards/order. A failure is thrown to the caller, the
 * Settings › Dashboards list, which shows the reason under its list (as Tab order does) and keeps the order.
 */
export async function reorderDashboards(ids: string[]): Promise<void> {
  return enqueueSave(async () => {
    try {
      const resp = await apiReorderDashboards(ids);
      applySavedLayout(resp);
      if (resp.warning) showSaveWarning(resp.warning);
    } catch (error) {
      logError('Dashboard reorder', error);
      noteSaveFailure(error);
      throw error;
    }
  });
}

/**
 * Same-origin href for a dashboard path. Built from the path's segments, each
 * percent-encoded, so no stored character (backslash, tab, newline, "//",
 * a scheme) can make a browser resolve it off-origin; the route receives the
 * decoded segment back and resolves the same dashboard. If the result would
 * still leave this origin, falls back to the whole path as ONE encoded segment.
 */
export function dashboardHref(path: string): string {
  const bare = String(path ?? '').replace(/^\/+/, '');
  const href = '/' + bare.split('/').map(encodeURIComponent).join('/');
  const origin = typeof location !== 'undefined' && location.origin && location.origin !== 'null'
    ? location.origin
    : 'http://localhost';
  try {
    if (new URL(href, origin).origin === origin) return href;
  } catch {
    // nsf: allow An address that isn't a URL falls through to the single-segment form.
  }
  return '/' + encodeURIComponent(bare);
}

/**
 * Resolve a route segment ("home", "/home" or an id) to a dashboard: by path
 * FIRST, and only when no path matches, by id. A path match always wins over
 * an id match.
 */
export function resolveDashboardRoute(pathOrId: string, cfg: Config): ConfigDashboard | undefined {
  const all = Array.isArray(cfg.dashboards) ? cfg.dashboards : [];
  const path = onePathForm(pathOrId);
  const byPath = all.find((d) => onePathForm(d.path) === path);
  if (byPath) return byPath;
  const id = String(pathOrId ?? '').replace(/^\/+/, '');
  const byId = all.find((d) => d.id === id);
  if (byId) return byId;
  // An address this page saw a dashboard move away from: still that dashboard, so the page (and an
  // edit session on it) stays put until movedDashboardHref takes the browser to the new address.
  const moved = movedPaths.get(path);
  return moved ? all.find((d) => d.id === moved) : undefined;
}

/**
 * The new address to go to when the route segment `seg` reached dashboard `d` only because `d`'s
 * address changed (saved in the Edit dashboard dialog, here or elsewhere): dashboardHref of its
 * path. null when `seg` is its address or its id (nothing to do).
 */
export function movedDashboardHref(seg: string, d: TreeDashboard): string | null {
  if (onePathForm(seg) === onePathForm(d.path) || String(seg ?? '').replace(/^\/+/, '') === d.id) return null;
  return movedPaths.get(onePathForm(seg)) === d.id ? dashboardHref(d.path) : null;
}

/**
 * The page has moved on from the old address `seg` (the redirect landed): forget it, so the memory
 * is only a bridge across the move, never a lasting alias. Opened again later, the old address is
 * "not found", as it is in any other browser tab.
 */
export function forgetMovedAddress(seg: string): void {
  movedPaths.delete(onePathForm(seg));
}

// Every address a dashboard has moved away from while this page is open (normalised old path → its
// id), learnt from each new document the store takes. A path now in use again resolves to its new
// owner first (path before id before this). Forgotten when the store is emptied.
const movedPaths = new Map<string, string>();
let heldPaths = new Map<string, string>();
config.subscribe(($config) => {
  if (!$config) {
    movedPaths.clear();
    heldPaths = new Map();
    return;
  }
  const now = new Map<string, string>();
  for (const d of Array.isArray($config.dashboards) ? $config.dashboards : []) {
    if (d && typeof d.id === 'string' && typeof d.path === 'string') now.set(d.id, d.path);
  }
  for (const [id, was] of heldPaths) {
    const is = now.get(id);
    if (is !== undefined && onePathForm(is) !== onePathForm(was)) movedPaths.set(onePathForm(was), id);
  }
  heldPaths = now;
});
