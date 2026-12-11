// The data rework's read adapter (phase 3.1; removed in 3.2): the wire answer as today's document.
import {
  READ_FORMAT, WIRE_DASHBOARD_ANSWER_ONLY, type Dashboard, type DashSettings, type PictureList, type PictureUsage, type PictureAdded,
  type EntryEdit, type UsePlace, type PictureDeleted, type CategoryList, type CategoryChange, type CategoryAddedAnswer, type CategoryDeleted,
  type PictureChanged, type DetectorsAnswer, type DetectorSave, type DetectorSaved, type DetectorChanged, type DetectorDeleted,
  type DetectorsReset, type DiscoveryCategoriesAnswer, type ScanAnswer, type ScanStartAnswer, type ScanCancelAnswer,
  type ScanCleared, type ResultAnswer, type Edits, type DiagnosticsAnswer, type FileCheckAnswer
} from '$lib/generated/wire';
import { statusFallbackText, failedAnswerText, SIGNED_OUT_TEXT, REFUSED_AS_INVALID, DEVELOPER_REFUSAL_CODE, developerRefusalText } from './answerText';
import type { Config, DashboardSettings } from '$lib/types';
import type { TreeConfig, TreeDashboard } from '$lib/types/layout';
import type { ImportResult, ImportPreview, ImportChoice } from './importResult';
import type { BackupReason } from '$lib/generated/lists';
import { LINE_GROUPS, type LineGroup } from '$lib/generated/lists';
import { FILE_SITES_MAX_BYTES, STATUS_BATCH_MAX } from '$lib/generated/limits';
import { checkUploadSize, uploadErrorMessage, sendUpload } from './uploadLimits';
import { toast } from '$lib/stores/toast';
import { parseLogsResponse, type LogsResponse, type LogLevel, type LineLimit } from '$lib/logs/logView';
import { isIconUse, ICON_UPLOAD_TYPES, type IconUse } from '$lib/icons/iconManage';
import type { BackgroundUse } from '$lib/backgrounds/backgroundManage';
import { parseCheckStatus, type CheckStatus } from './databaseCheck';
import type { DomainCheck } from '$lib/settings/domainLinks';
import { parseComputers, parseInstallInfo, type Computer, type InstallInfo, type ActionsView } from '$lib/helper/computers';
import { KEPT_HEADER, isKept, noteKept } from './swCache';
import { isBackendDownStatus } from './errors';
import { missingAssetsFromHeader, MISSING_ASSETS_HEADER, importWarningFromHeader, IMPORT_WARNING_HEADER, type MissingAsset } from './exportResult';
import { leaseRefusalText } from './editLeaseText';
import { IF_IT_KEEPS_HAPPENING_WITH_LOG_FILE } from './reportWhere';
import { dateStyleValue, formatDuration, formatTimeOrDateTime, isKnownTime, noteServerDateHeader } from './dateTime';
import { formatCount } from '$lib/utils/formatCount';
import { downloadName } from './download';
import { notDeletedWords, alreadyHadWords, BackupAlreadyHadError } from './backupRetention';

const API_BASE = '/api';

// Methods that require a CSRF token (state-changing operations)
const MUTATION_METHODS = new Set(['POST', 'PUT', 'PATCH', 'DELETE']);

/**
 * Reads the CSRF token from the hops_csrf cookie. The backend sets this
 * cookie on login and on /api/auth/check; the frontend echoes it back in
 * the X-CSRF-Token header for mutation requests (double-submit pattern).
 */
export function getCSRFToken(): string {
  if (typeof document === 'undefined') return '';
  const match = document.cookie.match(/(?:^|;\s*)hops_csrf=([^;]+)/);
  return match ? decodeURIComponent(match[1]) : '';
}

/**
 * Adds the X-CSRF-Token header to a header object if the request method
 * is a mutation (POST/PUT/PATCH/DELETE) and a token is available.
 */
export function withCSRFHeader(headers: Record<string, string>, method?: string): Record<string, string> {
  if (method && MUTATION_METHODS.has(method.toUpperCase())) {
    const token = getCSRFToken();
    if (token) {
      return { ...headers, 'X-CSRF-Token': token };
    }
  }
  return headers;
}

// Session-expired callback. fetchAPI fires this BEFORE throwing
// SESSION_EXPIRED so the app can react globally (clear auth state,
// toast, redirect to login) without every per-page try/catch having
// to remember to special-case the magic error string. Registered
// once in the auth store at module load.
let sessionExpiredHandler: (() => void) | null = null;
let sessionExpiredFiring = false; // re-entrancy guard

export function setSessionExpiredHandler(fn: () => void) {
  sessionExpiredHandler = fn;
}

/**
 * Fire the registered handler (clears auth state, toasts, redirects to login) at most once per
 * cascade: many in-flight fetches can all 401 at once when a session expires, and one toast + one
 * navigation is what's wanted.
 */
export function noteSessionExpired() {
  if (sessionExpiredHandler && !sessionExpiredFiring) {
    sessionExpiredFiring = true;
    try {
      sessionExpiredHandler();
    } finally {
      // Reset on next tick so a future fresh-session 401 still fires.
      setTimeout(() => { sessionExpiredFiring = false; }, 1000);
    }
  }
}

/** 409 from a revision-checked save: the dashboard changed elsewhere. */
export class ConflictError extends Error {
  dashboardId: string;
  currentRevision: number;
  /** The changed dashboard's name, when the server said it (a transfer undo does): '' otherwise. */
  dashboardName: string;
  constructor(dashboardId: string, currentRevision: number, message?: string, dashboardName = '') {
    super(message || 'This dashboard was changed somewhere else, so your last change was not saved.');
    this.name = 'ConflictError';
    this.dashboardId = dashboardId;
    this.currentRevision = currentRevision;
    this.dashboardName = dashboardName;
  }
}

/**
 * 409 from a write to a dashboard that is being edited in another browser (HOPS's edit lease). The
 * message is the server's sentence (""Lab" is being edited in another browser (Chrome on Windows,
 * since 10:42). Save or discard there first."), with the time in this browser's clock.
 */
export class EditLeaseError extends Error {
  dashboardId: string;
  dashboardName: string;
  holderLabel: string;
  /** Since when that browser has edited it, HH:MM in this browser's clock ('' when unknown). */
  since: string;
  /** This browser's own edit was taken over by another browser (the words say so). */
  takenOver: boolean;
  constructor(message: string, dashboardId = '', dashboardName = '', holderLabel = '', since = '', takenOver = false) {
    super(message);
    this.name = 'EditLeaseError';
    this.dashboardId = dashboardId;
    this.dashboardName = dashboardName;
    this.holderLabel = holderLabel;
    this.since = since;
    this.takenOver = takenOver;
  }
}

/** An EditLeaseError from a refusal body (`editLease: true`). */
function editLeaseErrorOf(body: Record<string, unknown>, fallback = ''): EditLeaseError {
  return new EditLeaseError(
    leaseRefusalText(body) || fallback || 'This dashboard is being edited in another browser. Save or discard there first.',
    String(body.dashboardId ?? ''),
    String(body.dashboardName ?? ''),
    String(body.holderLabel ?? ''),
    localClock(body.since),
    body.takenOver === true
  );
}

/** The moment in this browser's clock: the time today, else the date and time ('' when unreadable). */
function localClock(v: unknown): string {
  return typeof v === 'string' && isKnownTime(v) ? formatTimeOrDateTime(v) : '';
}

/**
 * Called with every write refused because another browser is editing the dashboard (not this
 * browser's own edit session: its refusals are its banner's). editLease.ts registers it: it offers
 * Take over editing. Nothing registered (unit tests of other things): nothing extra is shown.
 */
let editLeaseRefused: ((e: EditLeaseError) => void) | null = null;
export function setEditLeaseRefusedHandler(fn: ((e: EditLeaseError) => void) | null): void {
  editLeaseRefused = fn;
}

/**
 * Show a lease refusal with Take over editing (the registered handler), for a write made from an
 * edit session that was refused by ANOTHER dashboard's lease (a move or copy to it). False when no
 * handler is registered: the caller then says it itself.
 */
export function offerEditLeaseTakeOver(e: EditLeaseError): boolean {
  if (!editLeaseRefused) return false;
  editLeaseRefused(e);
  return true;
}

/** The header an edit session sends its lease token in, so its own lease never refuses it. */
export const EDIT_LEASE_HEADER = 'X-HOPS-Edit-Lease';

/** The lease header for `token` (none without one). */
function leaseHeaders(token?: string): Record<string, string> {
  return token ? { [EDIT_LEASE_HEADER]: token } : {};
}

/** What anyone but the signed-in admin is told while HOPS is unavailable (owner, 2026-11-30, R2 "Who is told why"). */
export const UNAVAILABLE_TEXT = "HOPS isn't available right now.";

/**
 * 503 migration_failed: the stored config could not be migrated to v3 (or the start-up upgrade failed). Anyone but
 * the signed-in admin gets 503 unavailable instead, with no words, kind or hint: kind 'unavailable' here. No technical
 * words are sent (owner, 2026-12-08: "failure technical details should go"; they are in HOPS's log).
 */
export class MigrationFailedError extends Error {
  /**
   * Why: 'convert' (v2 data untouched, pre-v3 backup saved), 'backup' (no backup, nothing converted), 'layout'
   * (pre-release v3 data), 'upgrade' (the start-up upgrade to the new tables, said in `hint`); '' if not said.
   */
  kind: string;
  /** What will help, in the server's words (its backupHint): for 'upgrade', the upgrade's own words. */
  hint: string;
  /** The upgrade's words ask for a report: the page gives where. */
  report: boolean;
  constructor(kind = '', hint = '', report = false) {
    super(kind === 'unavailable' ? UNAVAILABLE_TEXT : "HOPS couldn't update your saved dashboards to this version");
    this.name = 'MigrationFailedError';
    this.kind = kind;
    this.hint = hint;
    this.report = report;
  }
}

/**
 * 409 from DELETE /api/icon-categories/{id} or /api/backgrounds/categories/{id} (the old code's): it still holds icons (pictures, uses); choose where they go. `count` is how many; `iconCount` is the same number.
 */
export class CategoryNotEmptyError extends Error {
  count: number;
  iconCount: number;
  constructor(message: string, count: number) {
    super(message);
    this.name = 'CategoryNotEmptyError';
    this.count = count;
    this.iconCount = count;
  }
}

const STATUS = Symbol('httpStatus');

/** Mark `err` as thrown for an HTTP answer with this status (kept if it already has one). */
export function withHttpStatus<E extends Error>(err: E, status: number): E {
  if (!(STATUS in err)) Object.defineProperty(err, STATUS, { value: status });
  return err;
}

/**
 * The HTTP status of a failure thrown by an API call, or undefined when there was no HTTP answer
 * (the request never got one: a network failure, a dropped connection), so whether the server
 * acted is unknown.
 */
export function httpStatusOf(e: unknown): number | undefined {
  return e instanceof Error && STATUS in e ? ((e as unknown as Record<symbol, number>)[STATUS]) : undefined;
}

const HOPS_ANSWER = Symbol('hopsAnswer');

/** Mark `err` as thrown for an answer HOPS itself wrote (its JSON error body), not a proxy's page. */
export function withHopsAnswer<E extends Error>(err: E): E {
  if (!(HOPS_ANSWER in err)) Object.defineProperty(err, HOPS_ANSWER, { value: true });
  return err;
}

/**
 * True when a failed write may still have been done, so its result is UNKNOWN: there was no HTTP
 * answer (a network failure, a dropped connection, an unreadable answer), a gateway or proxy error
 * (502, 503, 504) that HOPS did not write itself, or a 500 without HOPS's own error body. HOPS
 * sits behind a reverse proxy on many installs, and the proxy can give up after HOPS has written.
 * Only HOPS's own refusals (any 4xx, and a 5xx carrying HOPS's error body) mean nothing was written.
 */
export function outcomeUnknown(e: unknown): boolean {
  const status = httpStatusOf(e);
  if (status === undefined) return true;
  if (status < 500) return false;
  // HOPS never answers 502 or 504 itself; its own 503s (migration_failed, a sign-in it couldn't check,
  // dashboards it can't read) carry its body, so they are refusals: nothing was written.
  if (status === 502 || status === 504) return true;
  return !(e instanceof Error && HOPS_ANSWER in e);
}

/** Fallback text for a 409 layout_version_mismatch whose body has no detail. */
const LAYOUT_VERSION_REFUSED = 'HOPS was updated since this page was loaded, so this change was not saved; reload the page, then make the change again.';

// Helper to make API requests. Session auth is handled via HttpOnly cookies,
// CSRF protection via the double-submit cookie pattern.
export { statusFallbackText, failedAnswerText, SIGNED_OUT_TEXT, REFUSED_AS_INVALID, DEVELOPER_REFUSAL_CODE };

/** The dashboard routes' developer refusals (request shape, not the user's input): see fetchAPI. */
const DEVELOPER_REFUSAL = /^Invalid JSON|^HOPS couldn't read that request \(it isn't valid JSON\)|query parameter required|\b(sourceId|targetId|nodeIds|tabIds|target\.tabId|source\.id|target\.id|source\.dashboard|target\.dashboard)\b|^Send either|must be empty for tabs|does not match its id/;

async function fetchAPI(endpoint: string, options: RequestInit = {}) {
  const baseHeaders: Record<string, string> = {
    'Content-Type': 'application/json',
    ...(options.headers as Record<string, string> || {}),
  };
  const headers = withCSRFHeader(baseHeaders, options.method);

  const response = await fetch(`${API_BASE}${endpoint}`, {
    ...options,
    headers,
    credentials: 'same-origin',
  });
  // HOPS's clock, from a live answer (never a kept copy): gaps from its moments use it (tenet 13).
  if (!response.headers?.get?.(KEPT_HEADER)) noteServerDateHeader(response.headers?.get?.('Date'));

  if (!response.ok) {
    // Every failure thrown here came from an HTTP answer: it carries the status (httpStatusOf), so a
    // caller can tell "the server refused" from "no answer" (a network failure throws without one).
    let hopsBody = false;
    try {
      if (response.status === 401) {
        noteSessionExpired();
        throw new Error('SESSION_EXPIRED');
      }
      // Try to surface the server's own error message — HOPS handlers
      // write `{"error": "..."}` JSON on failure. Falls back to a
      // friendly status-class message so users never see raw HTTP
      // text like "API error: 500 Internal Server Error".
      let serverMsg = '';
      let parsedBody: Record<string, unknown> | null = null;
      try {
        const text = await response.text();
        if (text) {
          try {
            const parsed = JSON.parse(text);
            if (parsed && typeof parsed === 'object') parsedBody = parsed;
            if (parsed && typeof parsed.error === 'string') serverMsg = parsed.error;
          } catch { /* nsf: allow An answer that isn't JSON leaves serverMsg empty, and the status's own sentence is shown. */ }
        }
      } catch { /* nsf: allow A body that can't be read leaves serverMsg empty, and the status's own sentence below is shown instead. */ }
      // HOPS writes its failures as {"error": "..."}; a proxy's error page is not that.
      hopsBody = typeof parsedBody?.error === 'string';
      if (response.status === 409 && parsedBody?.error === 'conflict') {
        throw new ConflictError(
          String(parsedBody.dashboardId ?? ''),
          Number(parsedBody.currentRevision ?? 0),
          typeof parsedBody.detail === 'string' ? parsedBody.detail : undefined,
          typeof parsedBody.dashboardName === 'string' ? parsedBody.dashboardName : ''
        );
      }
      // Being edited in another browser (an edit lease): the server's words, its moment in the Date and time style.
      if (response.status === 409 && parsedBody?.editLease === true) {
        const lease = editLeaseErrorOf(parsedBody, serverMsg);
        // A write from outside an edit session (no lease token): offer Take over editing. The
        // edit-lease endpoint itself and an edit session's own writes say it their own way.
        if (!(EDIT_LEASE_HEADER in headers) && !/\/edit-lease$/.test(endpoint) && !lease.takenOver) editLeaseRefused?.(lease);
        throw lease;
      }
      // A placement-carrying write at another layoutVersion (this page predates the server's
      // layout) is refused; never a revision conflict, and always says to reload.
      if (response.status === 409 && parsedBody?.error === 'layout_version_mismatch') {
        throw new Error(typeof parsedBody.detail === 'string' && parsedBody.detail ? parsedBody.detail : LAYOUT_VERSION_REFUSED);
      }
      // path_taken (and other 409s with a sentence): show the server's detail.
      if (response.status === 409 && typeof parsedBody?.detail === 'string' && parsedBody.detail) {
        throw new Error(parsedBody.detail);
      }
      // Discovery: ticked results the scan removed (or replaced) after the page listed them.
      if (parsedBody?.code === 'results_gone') {
        throw new ResultsGoneError(serverMsg || 'Some results are no longer there.');
      }
      if (response.status === 409 && Array.isArray(parsedBody?.places)) {
        // Where it is used, as sent; places HOPS can't read are said as such, never a half-drawn list.
        if (!(parsedBody.places as unknown[]).every(isIconUse)) throw new Error(PLACES_UNREADABLE);
        throw new PictureInUseError(serverMsg || 'It is in use.', parsedBody.places as UsePlace[]);
      }
      if (response.status === 409 && typeof parsedBody?.iconCount === 'number') {
        throw new CategoryNotEmptyError(serverMsg || 'This category still has icons.', parsedBody.iconCount);
      }
      if (response.status === 409 && typeof parsedBody?.pictureCount === 'number') {
        throw new CategoryNotEmptyError(serverMsg || 'This category still has backgrounds.', parsedBody.pictureCount);
      }
      if (response.status === 503 && parsedBody?.error === 'migration_failed') {
        throw new MigrationFailedError(typeof parsedBody.kind === 'string' ? parsedBody.kind : '',
          typeof parsedBody.backupHint === 'string' ? parsedBody.backupHint : '', parsedBody.report === true);
      }
      if (response.status === 503 && parsedBody?.error === 'unavailable') {
        throw new MigrationFailedError('unavailable');
      }
      // HOPS marks a refusal only a bug in this page can cause with code developer_refusal (Invalid
      // JSON, a missing id): the user gets the plain sentence, the server's words go to the console.
      const refused = developerRefusalText(parsedBody, endpoint);
      if (refused) throw new Error(refused);
      if (serverMsg && response.status === 400 && /^\/dashboards(\/|$|\?)/.test(endpoint) && DEVELOPER_REFUSAL.test(serverMsg)) {
        // The dashboard routes' API-shape refusals are for developers: only a bug sends one. The
        // user gets a plain sentence; the server's words go to the console.
        console.warn(`HOPS refused ${endpoint}: ${serverMsg}`);
        throw new Error(REFUSED_AS_INVALID);
      }
      if (serverMsg && response.status === 400 && typeof parsedBody?.field === 'string') {
        throw new FieldError(serverMsg, parsedBody.field as string);
      }
      if (serverMsg) throw new Error(serverMsg);
      throw new Error(statusFallbackText(response.status));
    } catch (err) {
      if (err instanceof Error && hopsBody) withHopsAnswer(err);
      throw err instanceof Error ? withHttpStatus(err, response.status) : err;
    }
  }

  // 204 No Content — no body to parse.
  if (response.status === 204) return null;
  // Read the body as text first, then attempt JSON parse. Content-Type
  // is unreliable in HOPS because some handlers write the status line
  // before writeJSON sets the header, so Content-Type ends up sniffed
  // as text/plain even though the body is JSON. Try-parse is safer.
  const text = await response.text();
  if (!text) return null;
  try {
    const answer = JSON.parse(text);
    return response.headers?.get(KEPT_HEADER) ? noteKept(answer) : answer;
  } catch {
    return null;
  }
}

// Public API calls

/** How long a read of one dashboard (with or without the index) may take before it is a visible failure. */
export const LIGHT_READ_TIMEOUT_MS = 60_000;

/** A GET that gives up after `timeoutMs` with a plain failure, body included. */
async function fetchWithin(endpoint: string, timeoutMs: number) {
  // AbortController and a timer, not AbortSignal.timeout: older iPads and kiosk WebViews lack it.
  const abort = new AbortController();
  let timedOut = false;
  const timer = setTimeout(() => {
    timedOut = true;
    abort.abort();
  }, timeoutMs);
  try {
    return await fetchAPI(endpoint, { signal: abort.signal });
  } catch (e) {
    if (timedOut) throw new Error('Loading took too long. Check the connection and try again.');
    throw e;
  } finally {
    clearTimeout(timer);
  }
}

/** Discovery: a ticked or edited result is no longer in the scan (it was replaced or removed). */
export class ResultsGoneError extends Error {
  constructor(message: string) {
    super(message);
    this.name = 'ResultsGoneError';
  }
}

/** A form's field refused by the server (400 with `field`): the page shows the words under that field. */
export class FieldError extends Error {
  constructor(message: string, public readonly field: string) {
    super(message);
    this.name = 'FieldError';
  }
}

/** An HTTP error answer, carrying its status (the status probe tells a down proxy from a backend error). */
export class HttpStatusError extends Error {
  constructor(message: string, public readonly status: number) {
    super(message);
    this.name = 'HttpStatusError';
  }
}

/** How long the status probe waits for an answer before the server counts as unreachable. */
export const BACKEND_PROBE_TIMEOUT_MS = 15_000;

/**
 * The status probe got no answer within BACKEND_PROBE_TIMEOUT_MS. Its own case: not "can't reach it" (a network
 * failure) and not "reached it, it answered with an error", but "no reply in time" (a slow or busy server).
 */
export class ProbeTimeoutError extends Error {
  constructor() {
    super(`No reply in ${formatDuration(BACKEND_PROBE_TIMEOUT_MS)}`);
    this.name = 'ProbeTimeoutError';
  }
}

/**
 * GET /api/version, the backend status probe. A network failure rejects with fetch's TypeError; an
 * error answer rejects with HttpStatusError (its status says whether a proxy found the backend down).
 */
export async function getBackendVersion(): Promise<{ version?: string; database?: { connected?: boolean; busy?: boolean } }> {
  // A probe that is accepted but never answered must not leave the dot "checking" (hidden, on a header
  // without the logo) for minutes: past this it is a failure to reach the server, offline, which shows.
  const abort = new AbortController();
  let timedOut = false;
  const timer = setTimeout(() => {
    timedOut = true;
    abort.abort();
  }, BACKEND_PROBE_TIMEOUT_MS);
  let response: Response;
  try {
    response = await fetch(`${API_BASE}/version`, { credentials: 'same-origin', signal: abort.signal });
  } catch (e) {
    if (timedOut) throw new ProbeTimeoutError();
    throw e;
  } finally {
    clearTimeout(timer);
  }
  if (!response.ok) throw new HttpStatusError(`HOPS answered with an error (${response.status}).`, response.status);
  const text = await response.text();
  try {
    return text ? JSON.parse(text) : {};
  } catch {
    return {}; // not JSON: no version, shown as degraded
  }
}

/** GET /api/about (signed in only): the server's data folder, for the About window (never asked for signed out). */
export async function getAbout(): Promise<{ dataDir: string }> {
  const resp = await fetchAPI('/about');
  if (!resp || typeof resp.dataDir !== 'string' || !resp.dataDir) {
    throw new Error('The server did not say where its data folder is.');
  }
  return { dataDir: resp.dataDir };
}

/** The states of GET /api/version/latest (backend internal/updatecheck). */
export type LatestVersionState = 'newer' | 'current' | 'ahead' | 'never' | 'failed' | 'checking';
const LATEST_STATES: readonly string[] = ['newer', 'current', 'ahead', 'never', 'failed', 'checking'];

/** The latest HOPS on GitHub, as this HOPS last heard it (About HOPS, the dot on ⓘ). */
export interface LatestVersion {
  state: LatestVersionState;
  current: string;
  latest?: string;
  url?: string;
  checkedAt?: string;
  error?: string;
  failedAt?: string;
  /** The last good answer is older than the most recent failed try. */
  stale: boolean;
}

/** A GET /api/version/latest answer, or a visible error: never read as an answer it isn't. */
function readLatestVersion(resp: any): LatestVersion {
  if (!resp || typeof resp !== 'object' || !LATEST_STATES.includes(resp.state)) {
    throw new Error("HOPS's answer about the latest version couldn't be read.");
  }
  const str = (v: unknown) => (typeof v === 'string' && v ? v : undefined);
  // A release page is only ever on GitHub's HOPS page (the server builds it); anything else is dropped.
  const url = str(resp.url)?.startsWith('https://github.com/weaversgrainthorpe/HOPS/') ? resp.url : undefined;
  return {
    state: resp.state,
    current: str(resp.current) ?? '',
    latest: str(resp.latest),
    url,
    checkedAt: str(resp.checkedAt),
    error: str(resp.error),
    failedAt: str(resp.failedAt),
    stale: resp.stale === true
  };
}

/** GET /api/version/latest: public; what HOPS last found, from its memory (never a request to GitHub). */
export async function getLatestVersion(): Promise<LatestVersion> {
  return readLatestVersion(await fetchAPI('/version/latest'));
}

/** POST /api/version/latest: an admin's Check now, the only thing that asks GitHub (at most once a minute; a refusal throws its words). */
export async function checkLatestVersionNow(): Promise<LatestVersion> {
  return readLatestVersion(await fetchAPI('/version/latest', { method: 'POST' }));
}

/**
 * GET /api/config: the stored v3 document. Anything that is not a schema-3
 * document with a dashboards list is a visible error, never shown as an
 * empty or partial dashboard set.
 */
export async function getConfig(opts: { timeoutMs?: number } = {}): Promise<Config> {
  const resp = opts.timeoutMs ? await fetchWithin('/config', opts.timeoutMs) : await fetchAPI('/config');
  const out = readConfigDocument(resp, 'GET /api/config');
  // The whole document: an index entry here would be a dashboard with no content.
  if (out.dashboards.some((d) => d?.partial === true)) {
    throw new Error("HOPS sent dashboards this page can't read. Reload the page; if it keeps happening, HOPS may be mid-update — wait a minute and reload.");
  }
  return isKept(resp) ? noteKept(out) : out;
}

/** GET /api/config?dashboard=…: the index of every dashboard plus the requested one in full. */
export interface IndexPlusOne {
  config: Config;
  /** Identifies the set of dashboards and their revisions this answer was made from ('' when it holds them all in full). */
  configRevision: string;
  /** Set when no dashboard matches the request (every entry is then an index entry). */
  missing?: string;
}

/**
 * GET /api/config?dashboard=<path-or-id> ("" = the dashboard "/" opens): the same document as
 * GET /api/config, but only that dashboard in full; the others are index entries marked
 * `partial: true`. Every entry must be either an index entry or a whole dashboard, and index
 * entries must come with the revision of the set: anything else is a visible error.
 */
export async function getConfigFor(dashboard: string): Promise<IndexPlusOne> {
  const resp = await fetchWithin(`/config?dashboard=${encodeURIComponent(dashboard)}`, LIGHT_READ_TIMEOUT_MS);
  const config = readConfigDocument(resp, 'GET /api/config?dashboard');
  const bad = config.dashboards.some(
    (d) => !d || typeof d.id !== 'string' || (d.partial !== true && !Array.isArray(d.tabs))
  );
  // The revision says which state index entries belong to, so they need one. Every dashboard in
  // full is a valid answer without it: the whole config the service worker serves offline.
  const revision = typeof resp.configRevision === 'string' ? resp.configRevision : '';
  if (bad || (!revision && config.dashboards.some((d) => d.partial === true))) {
    throw new Error("HOPS sent dashboards this page can't read. Reload the page; if it keeps happening, HOPS may be mid-update — wait a minute and reload.");
  }
  if (isKept(resp)) noteKept(config);
  return {
    config,
    configRevision: revision,
    ...(typeof resp.missing === 'string' ? { missing: resp.missing } : {})
  };
}

/**
 * GET /api/config/dashboard/<id> (by id only, never a path): one dashboard in full, with its
 * revision and the revision of the whole set. A different dashboard, or one without its content,
 * is a visible error.
 */
export async function getDashboard(
  id: string
): Promise<{ dashboard: TreeDashboard; revision: number; configRevision: string; signedOutView?: true }> {
  const resp = await fetchWithin(`/config/dashboard/${encodeURIComponent(id)}`, LIGHT_READ_TIMEOUT_MS);
  const d = resp?.dashboard;
  if (!d || typeof d !== 'object' || d.id !== id || !Array.isArray(d.tabs) || d.partial === true ||
      typeof resp.revision !== 'number' || typeof resp.configRevision !== 'string' || !resp.configRevision) {
    throw new Error("HOPS sent dashboards this page can't read. Reload the page; if it keeps happening, HOPS may be mid-update — wait a minute and reload.");
  }
  const answer = {
    dashboard: d as TreeDashboard,
    revision: resp.revision,
    configRevision: resp.configRevision,
    // The signed-out view of this dashboard: the store marks itself so, and is reloaded before editing.
    ...(resp.signedOutView === true ? { signedOutView: true as const } : {})
  };
  return isKept(resp) ? noteKept(answer) : answer;
}

/** The config answer both config reads share (WireConfig: the dashboards and the read's facts; notices). */
function readConfigDocument(resp: any, what: string): Config {
  // An answer with no format marker is in no form this page reads (a kept copy from before the wire form, say).
  if (!resp || typeof resp !== 'object' || typeof resp.format !== 'number' || !Array.isArray(resp.dashboards)) {
    throw new Error("HOPS sent dashboards this page can't read. Reload the page; if it keeps happening, HOPS may be mid-update — wait a minute and reload.");
  }
  // The format marker is held as sent: the editor refuses to save into an answer in another form, so it must
  // never be dropped (or invented) here.
  const out: Config = {
    format: resp.format, dashboards: resp.dashboards, configRevision: typeof resp.configRevision === 'string' ? resp.configRevision : '',
    signedOutButtons: resp.signedOutButtons, dateStyle: resp.dateStyle, timeZone: resp.timeZone
  };
  // HOPS sends only the choices it offers (a stored value it doesn't offer is replaced by the default
  // and shown on Global settings), so another value means a page from another version: logged.
  if (!dateStyleValue(resp.dateStyle)) console.error(`${what}: unknown dateStyle`, resp.dateStyle);
  // The HOPS time zone, as sent: lib/utils/dateTime.ts checks this browser can show it (setHopsTimeZone).
  if (!(typeof resp.timeZone === 'string' && resp.timeZone)) console.error(`${what}: unknown timeZone`, resp.timeZone);
  if (resp.signedOutView === true) out.signedOutView = true;
  if (resp.allAdminOnly === true) out.allAdminOnly = true;
  // Only the owner's internal builds send it: the party themes then come in order (stores/easterEggs.ts).
  if (resp.partyCycle === true) out.partyCycle = true;
  if (resp.notices !== undefined) {
    // A notice this build cannot read is dropped from the list but counted, so the banner
    // says so; it never fails the whole load (the dashboards still show).
    const list: unknown[] = Array.isArray(resp.notices) ? resp.notices : [resp.notices];
    const good = list.filter(
      (n): n is { id: string; text: string } =>
        !!n && typeof (n as { id?: unknown }).id === 'string' && typeof (n as { text?: unknown }).text === 'string'
    );
    out.notices = good.map((n) => {
      const raw = n as { level?: unknown; sticky?: unknown; at?: unknown; atText?: unknown; backupAt?: unknown; backupAtText?: unknown;
        link?: { href?: unknown; label?: unknown }; links?: unknown; lines?: unknown; report?: unknown };
      // The notice's list (the upgrade's, phase 3.6c): a line this build can't read is counted, never dropped silently.
      const rawLines: unknown[] = Array.isArray(raw.lines) ? raw.lines : raw.lines === undefined ? [] : [raw.lines];
      let linesGroupUnknown = 0;
      const lines = rawLines.filter(
        (l): l is { text: string } => !!l && typeof (l as { text?: unknown }).text === 'string'
      ).map((l) => {
        // A line keeps only the fields this page shows (owner, 2026-12-08: no Details on a list).
        const rl = l as { text: string; at?: unknown; atText?: unknown; backupAt?: unknown; backupAtText?: unknown; group?: unknown };
        // The upgrade's two groups (look at / nothing to do, review 3.6c list): a line whose group this build doesn't
        // know goes under "You may want to look at" (the safe side: it may ask something of the reader), is counted,
        // so the notice says so (review 3.6c list fixes, M8), and is written here for whoever looks into it.
        let group = (LINE_GROUPS as readonly unknown[]).includes(rl.group) ? (rl.group as LineGroup) : undefined;
        if (rl.group !== undefined && group === undefined) {
          console.error(`${what}: unknown notice line group`, rl.group);
          group = 'look-at';
          linesGroupUnknown++;
        }
        return {
          text: rl.text,
          ...(typeof rl.at === 'string' && typeof rl.atText === 'string' ? { at: rl.at, atText: rl.atText } : {}),
          // A line about one backup: when it was made, shown as a backup's time is (with its seconds; review L16).
          ...(typeof rl.backupAt === 'string' && typeof rl.backupAtText === 'string' ? { backupAt: rl.backupAt, backupAtText: rl.backupAtText } : {}),
          ...(group ? { group } : {})
        };
      });
      const linesUnreadable = rawLines.length - lines.length;
      // Said in the notice, and written here for whoever looks into it, as an unreadable notice is (review B5).
      if (linesUnreadable > 0) {
        console.error(`${what}: unreadable notice lines`, rawLines.filter((l) => !(!!l && typeof (l as { text?: unknown }).text === 'string')));
      }
      // Several pages a notice points at (Task 156): each a string href and label; the banner draws only /settings/ ones.
      const links = (Array.isArray(raw.links) ? raw.links : []).filter(
        (l): l is { href: string; label: string } =>
          !!l && typeof (l as { href?: unknown }).href === 'string' && typeof (l as { label?: unknown }).label === 'string'
      ).map((l) => ({ href: l.href, label: l.label }));
      return {
        id: n.id,
        text: n.text,
        // 'error' is a failure shown red (a damaged database, Task 169); any other level is information.
        ...(raw.level === 'warning' || raw.level === 'error' ? { level: raw.level } : {}),
        ...(raw.sticky === true ? { sticky: true } : {}),
        ...(typeof raw.at === 'string' && typeof raw.atText === 'string' ? { at: raw.at, atText: raw.atText } : {}),
        // A restore that failed: when its backup was made, shown as a backup's time is (with its seconds).
        ...(typeof raw.backupAt === 'string' && typeof raw.backupAtText === 'string' ? { backupAt: raw.backupAt, backupAtText: raw.backupAtText } : {}),
        // The settings page the notice can be acted on from (the banner draws only /settings/ links).
        ...(typeof raw.link?.href === 'string' && typeof raw.link?.label === 'string' ? { link: { href: raw.link.href, label: raw.link.label } } : {}),
        ...(links.length > 0 ? { links } : {}),
        ...(lines.length > 0 ? { lines } : {}),
        ...(linesUnreadable > 0 ? { linesUnreadable } : {}),
        ...(linesGroupUnknown > 0 ? { linesGroupUnknown } : {}),
        // An upgrade's or a restore's one report (round 29): Show the report and Download (its file's name is in its words).
        ...(raw.report === true ? { report: true } : {}),
      };
    });
    const bad = list.length - good.length;
    if (!Array.isArray(resp.notices) || bad > 0) {
      out.noticesUnreadable = Array.isArray(resp.notices) ? bad : 1;
      console.error(`${what}: unreadable notices`, resp.notices);
    }
  }
  return out;
}

/** POST /api/notices/{id}/dismiss: the dismissal is stored, so the notice stays gone. */
export async function dismissNotice(id: string): Promise<void> {
  await fetchAPI(`/notices/${encodeURIComponent(id)}/dismiss`, { method: 'POST' });
}

/**
 * GET /api/notices/{id}/report: an upgrade's or a restore's report as plain text (Download), with the name the
 * server gives its file (as the file in the reports folder of HOPS's data folder is named).
 */
export async function downloadNoticeReport(id: string): Promise<{ blob: Blob; name: string }> {
  const response = await fetch(`${API_BASE}/notices/${encodeURIComponent(id)}/report`, { credentials: 'same-origin' });
  if (response.status === 401) {
    noteSessionExpired();
    throw withHttpStatus(new Error(SIGNED_OUT_TEXT), 401);
  }
  if (!response.ok) throw withHttpStatus(new Error(await failedAnswerText(response)), response.status);
  const named = /filename="([^"]+)"/.exec(response.headers.get('Content-Disposition') ?? '');
  return { blob: await response.blob(), name: named ? named[1] : downloadName('report', 'txt', { time: true }) };
}

export async function getStatus(entryId: string) {
  return fetchAPI(`/status/${entryId}`);
}

/** At most this many tiles in one batch status read (the server's api.MaxStatusBatch, generated). */
export { STATUS_BATCH_MAX };

/**
 * Many tiles' status in ONE request (GET /api/status?id=a&id=b): the server reads its config once for all
 * of them. Each answer is exactly getStatus's. At most STATUS_BATCH_MAX ids.
 */
export async function getStatuses(entryIds: string[]): Promise<Record<string, any>> {
  const q = entryIds.map((id) => `id=${encodeURIComponent(id)}`).join('&');
  const r = await fetchAPI(`/status?${q}`);
  return r && typeof r === 'object' && r.statuses && typeof r.statuses === 'object' ? r.statuses : {};
}

// Auth API calls

export interface AuthStatus {
  authenticated: boolean;
  mustChangePassword: boolean;
  /** The server can't be reached (fetch failed, or a proxy says 502/503/504): not the same as signed out. */
  unknown?: boolean;
  /** Something answered, but not with the session's state: what went wrong, in words for the user. */
  failure?: string;
  /** Once, after the 3.2 upgrade signed everyone out: why, for the sign-in dialog (until the first sign-in). */
  signInNotice?: string;
}

const AUTH_CHECK_UNREADABLE =
  "The answer wasn't one HOPS understands. If HOPS is behind a proxy, it may be asking for its own sign-in.";

/** How long the session check may take, answer included. A wedged server counts as out of reach. */
export const AUTH_CHECK_TIMEOUT_MS = 10_000;

/** The four outcomes differ: signed in, signed out (200 or a 401), can't reach it, reached and failed. */
export async function checkAuth(): Promise<AuthStatus> {
  // AbortController and a timer: see fetchWithin. Retry joins a running check, so it must end.
  const abort = new AbortController();
  const timer = setTimeout(() => abort.abort(), AUTH_CHECK_TIMEOUT_MS);
  try {
    return await readAuthCheck(abort.signal);
  } finally {
    clearTimeout(timer);
  }
}

async function readAuthCheck(signal: AbortSignal): Promise<AuthStatus> {
  const none = { authenticated: false, mustChangePassword: false };
  let response: Response;
  try {
    response = await fetch(`${API_BASE}/auth/check`, { credentials: 'same-origin', signal });
  } catch {
    return { ...none, unknown: true };
  }
  if (response.status === 401) {
    noteSessionExpired();
    return none;
  }
  let text = '';
  try {
    text = await response.text();
  } catch {
    return { ...none, unknown: true }; // the connection went while reading: no answer
  }
  let body: unknown = null;
  try {
    body = JSON.parse(text);
  } catch { /* nsf: allow An answer that isn't JSON is a proxy's page, which is handled below. */ }
  const fields = (body && typeof body === 'object' ? body : {}) as { authenticated?: unknown; mustChangePassword?: unknown; error?: unknown; signInNotice?: unknown };
  // A proxy's 502/503/504 page: HOPS can't be reached. HOPS's own 503 (it couldn't read its database
  // to check the sign-in, Task 162 H2) carries its words, and is a failure with them, not "can't reach".
  if (!response.ok && isBackendDownStatus(response.status) && !(typeof fields.error === 'string' && fields.error)) {
    return { ...none, unknown: true };
  }
  if (!response.ok) {
    return { ...none, failure: typeof fields.error === 'string' && fields.error ? fields.error : `HOPS didn't answer the sign-in check properly (error ${response.status}).` };
  }
  // A 200 that isn't the check's answer (a redirect to a proxy's login page, say) says nothing.
  if (typeof fields.authenticated !== 'boolean') return { ...none, failure: AUTH_CHECK_UNREADABLE };
  const status: AuthStatus = { authenticated: fields.authenticated, mustChangePassword: fields.mustChangePassword === true };
  if (typeof fields.signInNotice === 'string' && fields.signInNotice) status.signInNotice = fields.signInNotice;
  return status;
}

export class LoginError extends Error {
  constructor(public reason: 'unauthorized' | 'network' | 'rate-limited' | 'unknown', message: string) {
    super(message);
    this.name = 'LoginError';
  }
}

export async function login(username: string, password: string): Promise<{ mustChangePassword: boolean }> {
  // Don't go through fetchAPI — a 401 here means "wrong password", not
  // "session expired", and we don't want the global session-expired
  // handler to fire on every failed login attempt.
  let response: Response;
  try {
    response = await fetch(`${API_BASE}/auth/login`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ username, password }),
      credentials: 'same-origin',
    });
  } catch {
    throw new LoginError('network', "Couldn't reach the HOPS server. Check that it's running and your network is up.");
  }
  if (response.status === 401) {
    throw new LoginError('unauthorized', 'Sign-in failed — check your username and password.');
  }
  if (response.status === 429) {
    throw new LoginError('rate-limited', 'Too many sign-in attempts. Wait a minute and try again.');
  }
  if (!response.ok) {
    throw new LoginError('unknown', `Sign-in failed: HOPS hit a problem. Try again; ${IF_IT_KEEPS_HAPPENING_WITH_LOG_FILE}.`);
  }
  const resp = await response.json();
  return { mustChangePassword: resp.mustChangePassword === true };
}

export async function logout(): Promise<void> {
  await fetchAPI('/auth/logout', { method: 'POST' });
}

export async function changePassword(oldPassword: string, newPassword: string): Promise<void> {
  await fetchAPI('/auth/change-password', {
    method: 'POST',
    body: JSON.stringify({ oldPassword, newPassword }),
  });
}

// Admin API calls

/**
 * The fresh document every successful dashboard write returns (`layout`, the
 * committed document as GET /api/config serves it). A response without one is
 * passed on without it so the caller marks the held document stale rather
 * than trusting it.
 */
export interface FreshLayout {
  layout?: TreeConfig;
}

function freshOf(resp: { layout?: unknown } | null | undefined): FreshLayout {
  // The dashboards as the server holds them now, in the wire form, held as sent.
  const l = resp?.layout as TreeConfig | undefined;
  return l && typeof l === 'object' && Array.isArray(l.dashboards) ? { layout: l } : {};
}

/** `warning`: the pre-update backup failed but the write went through. */
function warningOf(resp: { warning?: unknown } | null | undefined): { warning?: string } {
  return resp && typeof resp.warning === 'string' && resp.warning ? { warning: resp.warning } : {};
}

/**
 * Duplicate a whole dashboard: POST /api/dashboards/{id}/duplicate. The server copies the SAVED
 * dashboard with fresh ids, names it by the copy rule and gives it a free path, right after the
 * original in the order; the answer says the copy's id, name and path.
 */
export async function duplicateDashboard(
  id: string
): Promise<{ id: string; name: string; path: string; revision: number; warning?: string } & FreshLayout> {
  const resp = await fetchAPI(`/dashboards/${encodeURIComponent(id)}/duplicate`, { method: 'POST' });
  if (!resp || typeof resp.id !== 'string' || !resp.id || typeof resp.name !== 'string' || typeof resp.path !== 'string') {
    throw new Error("HOPS didn't confirm the copy. Reload the page to check it's there.");
  }
  return { id: resp.id, name: resp.name, path: resp.path, revision: resp.revision, ...warningOf(resp), ...freshOf(resp) };
}

/** Create a dashboard: POST /api/dashboards {name, path} (409 path_taken when the path is used). */
export async function createDashboard(
  name: string,
  path: string
): Promise<{ id: string; revision: number; warning?: string } & FreshLayout> {
  const resp = await fetchAPI('/dashboards', { method: 'POST', body: JSON.stringify({ name, path }) });
  if (!resp || typeof resp.id !== 'string' || !resp.id || typeof resp.revision !== 'number') {
    throw new Error("HOPS didn't confirm the save. Reload the page to check your change is there.");
  }
  return { id: resp.id, revision: resp.revision, ...warningOf(resp), ...freshOf(resp) };
}

/** Reorder the dashboards: PUT /api/dashboards/order {order: [every id once]}. */
export async function reorderDashboards(order: string[]): Promise<{ warning?: string } & FreshLayout> {
  const resp = await fetchAPI('/dashboards/order', { method: 'PUT', body: JSON.stringify({ order }) });
  return { ...warningOf(resp), ...freshOf(resp) };
}

/**
 * What a save sends of a dashboard: the draft is the wire Dashboard the server sent (and the editor changed), so the
 * save leaves out exactly the fields only the answer carries (WIRE_DASHBOARD_ANSWER_ONLY, generated from the Go
 * struct: computed per read, never stored). Nothing else is changed.
 */
export function savedDashboard(dashboard: TreeDashboard): Dashboard {
  const sent: Record<string, unknown> = { ...dashboard };
  for (const k of WIRE_DASHBOARD_ANSWER_ONLY) delete sent[k];
  return sent as unknown as Dashboard;
}

/**
 * Revision-checked save of one dashboard (an edit session's draft): PUT /api/dashboards/{id} with
 * `{format, dashboard, revision}`, the dashboard in the new wire form (design §4.1), turned from this page's
 * shape by the data rework's adapter (removed in 3.2b). A 409 surfaces as ConflictError and a 503 as
 * MigrationFailedError (fetchAPI); a 400 carries the server's message. The response's fresh layout is returned
 * when present; a response without one is passed on without it so the caller can mark the held layout stale
 * rather than trust it. `warning` says what the save left out (settings other choices hide) and any backup
 * not taken first.
 * The dashboard's own settings travel inside it (`settings`).
 */
export async function saveDashboardV3(
  id: string,
  dashboard: TreeDashboard,
  revision: number,
  opts: { leaseToken?: string } = {}
): Promise<{ revision: number; warning?: string } & FreshLayout> {
  // Never an index entry or anything else without its content: it would replace the real one.
  if (dashboard?.partial === true || !Array.isArray(dashboard?.tabs)) {
    throw new Error('Not saved: this is not the whole dashboard; reload the page, then make your change again.');
  }
  // Never a dashboard from the signed-out view: it leaves out settings the save would erase.
  if (dashboard?.signedOutView === true) {
    throw new Error(
      'Not saved: this page holds the signed-out view of your dashboards, which leaves out some tile settings; reload the page while signed in, then make your change again.'
    );
  }
  const sent = savedDashboard(dashboard);
  const resp = await fetchAPI(`/dashboards/${encodeURIComponent(id)}`, {
    method: 'PUT',
    // The edit session's own save carries its lease token (the server refuses anyone else's).
    headers: leaseHeaders(opts.leaseToken),
    // format: the wire form this page sends. The server refuses another, so a page loaded before HOPS
    // was updated can never store an old form.
    body: JSON.stringify({ format: READ_FORMAT, dashboard: sent, revision }),
  });
  if (!resp || typeof resp.revision !== 'number') {
    throw new Error("HOPS didn't confirm the save. Reload the page to check your change is there.");
  }
  // What the save left out is HOPS's own words (decision 4).
  const warning = typeof resp.warning === 'string' ? resp.warning : '';
  return { revision: resp.revision, ...(warning ? { warning } : {}), ...freshOf(resp) };
}

/**
 * The places in dashboard `id` that hold fields HOPS doesn't recognise (kept from an older
 * import), in words: GET /api/dashboards/{id}/unknown-fields. An empty list means none; a
 * failed request throws, it is never read as none.
 */
export async function getUnknownFields(id: string): Promise<string[]> {
  const resp = await fetchAPI(`/dashboards/${encodeURIComponent(id)}/unknown-fields`);
  if (!resp || !Array.isArray(resp.fields)) {
    throw new Error("HOPS sent an answer this page can't read. Reload the page; if it keeps happening, HOPS may be mid-update — wait a minute and reload.");
  }
  return resp.fields.map((f: { where?: unknown }) => String(f?.where ?? ''));
}

/**
 * Remove every unrecognised field from dashboard `id` in one revision-checked save:
 * POST /api/dashboards/{id}/unknown-fields/remove. A 409 surfaces as ConflictError.
 * `removed` is how many were deleted (0 = nothing was written).
 */
export async function removeUnknownFields(id: string, revision: number, leaseToken?: string): Promise<{ removed: number; revision: number }> {
  const resp = await fetchAPI(`/dashboards/${encodeURIComponent(id)}/unknown-fields/remove`, {
    method: 'POST',
    headers: leaseHeaders(leaseToken),
    body: JSON.stringify({ revision }),
  });
  if (!resp || typeof resp.revision !== 'number') {
    throw new Error("HOPS didn't confirm the delete. Reload the page to check.");
  }
  return { removed: typeof resp.removed === 'number' ? resp.removed : 0, revision: resp.revision };
}

export interface TransferRequest {
  mode: 'move' | 'copy';
  sourceId: string;
  sourceRevision: number;
  nodeIds: string[];
  /**
   * Whole tabs instead of items (Task 18): they go at the end of the target's tab strip, in the
   * source's tab order; `nodeIds` is then empty and `target` is not sent.
   */
  tabIds?: string[];
  targetId: string;
  targetRevision: number;
  /**
   * `atEnd` (onto a tab only): the items go below everything already on it, in the order of
   * `nodeIds`, never into a gap higher up. The server ignores it for a folder.
   */
  target: { tabId: string; folderId?: string; atEnd?: boolean };
}

/**
 * Move or copy tiles/folders from one dashboard to ANOTHER in one server
 * transaction: POST /api/dashboards/transfer. Both revisions are checked (a
 * 409 surfaces as ConflictError); the server places the items at free cells
 * of the target container. Returns both new revisions and, when present, the
 * fresh layout.
 */
export async function transferNodes(
  req: TransferRequest,
  leaseToken?: string
): Promise<{ sourceRevision: number; targetRevision: number; warning?: string; newIds?: string[] } & FreshLayout> {
  let body: Record<string, unknown>;
  if (req.tabIds && req.tabIds.length > 0) {
    // Whole tabs: no items and no target tab or folder (they go at the end of the tab strip).
    const { nodeIds: _n, target: _t, ...rest } = req;
    body = rest;
  } else {
    const { tabIds: _tabs, ...rest } = req;
    const target: TransferRequest['target'] = { tabId: req.target.tabId };
    if (req.target.folderId) target.folderId = req.target.folderId;
    if (req.target.atEnd) target.atEnd = true;
    body = { ...rest, target };
  }
  // format: the wire form this page sends, as saveDashboardV3's; the server refuses another.
  const resp = await fetchAPI('/dashboards/transfer', {
    method: 'POST',
    headers: leaseHeaders(leaseToken),
    body: JSON.stringify({ ...body, format: READ_FORMAT }),
  });
  if (!resp || typeof resp.sourceRevision !== 'number' || typeof resp.targetRevision !== 'number') {
    throw new Error("HOPS didn't confirm the save. Reload the page to check your change is there.");
  }
  // A copy's new ids (items or tabs, in the order sent): what the editor offers to show.
  const newIds = Array.isArray(resp.newIds) && resp.newIds.every((x: unknown) => typeof x === 'string') ? (resp.newIds as string[]) : undefined;
  return {
    sourceRevision: resp.sourceRevision, targetRevision: resp.targetRevision, ...warningOf(resp), ...freshOf(resp),
    ...(newIds ? { newIds } : {})
  };
}

/** One dashboard of a transfer undo: as it was before the move, and the revision the move left it at. */
export interface UndoTransferSide {
  id: string;
  revision: number;
  dashboard: TreeDashboard;
}

/**
 * Undo a cross-dashboard move: POST /api/dashboards/transfer/undo. Both dashboards go back to
 * their pre-move copies in one transaction, only while neither has changed since the move (each
 * `revision` must still be the one the move left). A 409 (ConflictError, with the changed
 * dashboard's name) and a 400 (the server says why, naming the dashboard) change nothing.
 */
export async function undoTransfer(req: {
  source: UndoTransferSide;
  target: UndoTransferSide;
  /** 'tabs': the undo of a move of whole tabs (the tab strips differ by those tabs). Default: items. */
  kind?: 'tabs';
}, leaseToken?: string): Promise<{ sourceRevision: number; targetRevision: number; warning?: string; newIds?: string[] } & FreshLayout> {
  const resp = await fetchAPI('/dashboards/transfer/undo', {
    method: 'POST',
    headers: leaseHeaders(leaseToken),
    // format: as transferNodes's.
    body: JSON.stringify({ source: req.source, target: req.target, ...(req.kind ? { kind: req.kind } : {}), format: READ_FORMAT }),
  });
  if (!resp || typeof resp.sourceRevision !== 'number' || typeof resp.targetRevision !== 'number') {
    throw new Error("HOPS didn't confirm the save. Reload the page to check your change is there.");
  }
  return { sourceRevision: resp.sourceRevision, targetRevision: resp.targetRevision, ...warningOf(resp), ...freshOf(resp) };
}

/**
 * Take or renew the edit lease on dashboard `id`: POST /api/dashboards/{id}/edit-lease. An empty
 * token takes a new lease (the server makes the token); a token renews it, or takes it again when
 * the server lost it (a restart) and nobody else holds it (`retaken`). `active`: the editor changed
 * something since the last renewal (the dashboard's edit idle timeout counts from that). Another
 * browser holding it is an EditLeaseError with the server's words.
 */
export async function takeEditLease(
  id: string,
  token: string,
  active: boolean,
  takeOver = false
): Promise<{ token: string; since: string; holderLabel: string; retaken: boolean; idle: boolean; takenOver: boolean }> {
  const resp = await fetchAPI(`/dashboards/${encodeURIComponent(id)}/edit-lease`, {
    method: 'POST',
    // takeOver: Take over editing (confirmed): ends another browser's lease and takes it.
    body: JSON.stringify(takeOver ? { token, active, takeOver: true } : { token, active }),
  });
  if (!resp || typeof resp.token !== 'string' || !resp.token) {
    throw new Error("HOPS didn't confirm that you're editing this dashboard. Click Edit again.");
  }
  return {
    token: resp.token, since: String(resp.since ?? ''), holderLabel: String(resp.holderLabel ?? ''), retaken: resp.retaken === true,
    // idle: held, but lapsed through idleness; only a renewal after a change takes it again.
    idle: resp.idle === true, takenOver: resp.takenOver === true
  };
}

/**
 * Release the edit lease on `id` held under `token`: DELETE /api/dashboards/{id}/edit-lease. Sent
 * with keepalive, so it still goes when the page is closing. Resolves whether it was released; a
 * failure (signed out, no connection) rejects. A lease not released expires by itself within two
 * minutes; until then another browser is told who holds it.
 */
export async function releaseEditLease(id: string, token: string): Promise<boolean> {
  const response = await fetch(`${API_BASE}/dashboards/${encodeURIComponent(id)}/edit-lease`, {
    method: 'DELETE',
    headers: withCSRFHeader({ 'Content-Type': 'application/json' }, 'DELETE'),
    credentials: 'same-origin',
    keepalive: true,
    body: JSON.stringify({ token }),
  });
  if (!response.ok) throw withHttpStatus(new Error("HOPS couldn't note that you stopped editing; another browser may have to wait a few minutes before it can edit."), response.status);
  const body = await response.json().catch(() => null); // nsf: allow An answer that isn't JSON reads as not released (false), which the caller handles.
  return body?.released === true;
}

/**
 * Revision-checked delete of one dashboard: DELETE
 * /api/dashboards/{id}?revision=n. Returns the fresh document.
 */
export async function deleteDashboard(
  id: string,
  revision: number
): Promise<{ warning?: string } & FreshLayout> {
  const resp = await fetchAPI(
    `/dashboards/${encodeURIComponent(id)}?revision=${encodeURIComponent(String(revision))}`,
    { method: 'DELETE' }
  );
  return { ...warningOf(resp), ...freshOf(resp) };
}

/**
 * Delete several dashboards at once: POST /api/dashboards/delete {dashboards: [{id, revision}]}.
 * All or none: one refusal (changed somewhere else, already gone, being edited) deletes nothing.
 */
export async function deleteDashboards(
  items: { id: string; revision: number }[]
): Promise<{ warning?: string } & FreshLayout> {
  const resp = await fetchAPI('/dashboards/delete', { method: 'POST', body: JSON.stringify({ dashboards: items }) });
  return { ...warningOf(resp), ...freshOf(resp) };
}

/** Resolved per-dashboard settings (what actually applies). */
export interface EffectiveDashboardSettings {
  statusChecksEnabled: boolean;
  statusCheckIntervalMinutes: number;
  statusCheckTimeoutSeconds: number;
  editIdleTimeoutMinutes: number;
  animatedFolderBackgrounds: boolean;
}

export interface DashboardSettingsResponse {
  overrides: DashboardSettings;
  effective: EffectiveDashboardSettings;
  /** Each setting without this dashboard's override (the global values). Absent from an older server. */
  inherited?: EffectiveDashboardSettings;
  revision: number;
}

/** The Edit dashboard dialog's changes to the dashboard's own settings: absent = unchanged, null = back to following the global one. */
export type SettingsChanges = Partial<Record<keyof DashSettings, number | boolean | null>>;

/** GET /api/dashboards/{id}/settings: overrides (null = inherit) + effective values. */
export async function getDashboardSettings(id: string): Promise<DashboardSettingsResponse> {
  const resp = await fetchAPI(`/dashboards/${encodeURIComponent(id)}/settings`);
  if (!resp || typeof resp.overrides !== 'object' || typeof resp.effective !== 'object' || typeof resp.revision !== 'number') {
    throw new Error("HOPS sent settings this page can't read. Reload the page.");
  }
  return resp as DashboardSettingsResponse;
}

/**
 * GET /api/config/export as a file, with the uploaded pictures the server couldn't read and so
 * left out (missingAssetsWarning says so to the user), and why HOPS couldn't import the file back
 * as it is, if it couldn't (too big).
 */
/**
 * Export one dashboard (dashboardId), every dashboard and nothing else
 * ('all-dashboards': Export all), or with neither, the older full export.
 */
export async function exportConfig(
  format: 'json' | 'yaml' = 'json',
  dashboardId?: string | 'all-dashboards'
): Promise<{ blob: Blob; missing: MissingAsset[]; importWarning: string | null }> {
  let url = `${API_BASE}/config/export?format=${format}`;
  if (dashboardId === 'all-dashboards') {
    url += '&scope=dashboards';
  } else if (dashboardId) {
    url += `&dashboardId=${encodeURIComponent(dashboardId)}`;
  }

  const response = await fetch(url, {
    credentials: 'same-origin',
  });

  if (response.status === 401) {
    noteSessionExpired();
    throw withHttpStatus(new Error(SIGNED_OUT_TEXT), 401);
  }
  if (!response.ok) {
    // HOPS's own reason (its JSON `error`), never the bare HTTP status text. The caller leads
    // with "Export failed: ".
    throw withHttpStatus(new Error(await failedAnswerText(response)), response.status);
  }

  const missing = missingAssetsFromHeader(response.headers.get(MISSING_ASSETS_HEADER));
  const importWarning = importWarningFromHeader(response.headers.get(IMPORT_WARNING_HEADER));
  return { blob: await response.blob(), missing, importWarning };
}

/** Check an import file and list its dashboards (with any name clash); nothing is written. */
export async function previewImport(file: File): Promise<ImportPreview> {
  return postImport(file, { preview: 'true' }) as Promise<ImportPreview>;
}

/**
 * Import a file. choices (one per dashboard, in file order, from previewImport)
 * say what to do with each, and targets give the clash ids the preview showed;
 * the server refuses them if the clashes changed since.
 */
export async function importConfig(
  file: File,
  options?: { autoMatchIcons?: boolean; choices?: ImportChoice[]; targets?: string[] }
): Promise<ImportResult> {
  const fields: Record<string, string> = {};
  if (options?.autoMatchIcons) fields.autoMatchIcons = 'true';
  if (options?.choices) fields.choices = JSON.stringify(options.choices);
  // The clash each dashboard had when checked ('' for none): the server refuses the import if
  // that has changed since, so a Replace is always of the dashboard the admin saw.
  if (options?.targets) fields.targets = JSON.stringify(options.targets);
  return postImport(file, fields) as Promise<ImportResult>;
}

async function postImport(file: File, fields: Record<string, string>): Promise<unknown> {
  // A file over the import limit is refused before it is sent, naming the limit and its size.
  // Marked 413, as HOPS would answer: a refusal, not a failure to reach HOPS (the Import dialog's
  // preview tells the two apart).
  const refusal = await checkUploadSize('import', file);
  if (refusal) throw withHttpStatus(new Error(refusal), 413);
  const formData = new FormData();
  formData.append('file', file);
  for (const [k, v] of Object.entries(fields)) formData.append(k, v);

  const response = await sendUpload(`${API_BASE}/config/import`, {
    method: 'POST',
    credentials: 'same-origin',
    headers: withCSRFHeader({}, 'POST'),
    body: formData,
  });

  if (!response.ok) {
    // Being edited in another browser (Replace): the same error, and Take over offered, as fetchAPI.
    if (response.status === 409) {
      const body = await response.clone().json().catch(() => null); // nsf: allow A 409 whose body isn't JSON is the plain refusal, handled below.
      if (body?.editLease === true) {
        const lease = editLeaseErrorOf(body);
        editLeaseRefused?.(lease);
        throw withHttpStatus(withHopsAnswer(lease), 409);
      }
    }
    // The status says HOPS answered (a refusal is certain; a 5xx may not be: see outcomeUnknown).
    throw withHttpStatus(new Error(await uploadErrorMessage(response, 'Not imported')), response.status);
  }

  return response.json();
}

// Pictures: Settings › Icons, Settings › Backgrounds, the icon and background pickers and Manage categories (the
// pictures tables, rework phase 3.4). Every answer is a generated wire type, read as it is sent.

/** Which list: the icons or the backgrounds. */
export type PictureKind = 'icon' | 'background';

const PICTURES: Record<PictureKind, { list: string; upload: string; categories: string }> = {
  icon: { list: '/icons', upload: '/icons/upload', categories: '/icon-categories' },
  background: { list: '/backgrounds', upload: '/backgrounds', categories: '/backgrounds/categories' }
};

/**
 * What the list's toolbar asks for (every part optional: the server's defaults are All, Name, page 1). Sort 'best'
 * (Best match: the exact name first) is asked by the icon editor's type-ahead and by the list while a search is typed.
 */
export interface PictureListAsk {
  q?: string;
  source?: string;
  category?: string;
  setCategory?: string;
  sort?: string;
  page?: number;
  size?: number;
  /** An entry's ref: answer the page that holds it under the filters (the answer's `at` says where it is). */
  at?: string;
}

/** GET /api/icons or /api/backgrounds: one page of the one list, and the toolbar's counts. A failure throws. */
export async function getPictureList(kind: PictureKind, ask: PictureListAsk = {}): Promise<PictureList> {
  const q = new URLSearchParams();
  for (const [k, v] of Object.entries(ask)) if (v !== undefined && v !== '' && v !== 0) q.set(k, String(v));
  const r = (await fetchAPI(`${PICTURES[kind].list}${q.size ? `?${q}` : ''}`)) as PictureList | null;
  if (!r || !Array.isArray(r.rows) || !Array.isArray(r.sources) || !Array.isArray(r.categories)) throw new Error('HOPS sent a list it could not read');
  return r;
}

/** GET …/usage: every used entry's places (an entry not listed is used nowhere). A failure throws. */
export async function getPictureUsage(kind: PictureKind): Promise<PictureUsage> {
  const r = (await fetchAPI(`${PICTURES[kind].list}/usage`)) as PictureUsage | null;
  if (!r || typeof r.fetchedAt !== 'string' || !Array.isArray(r.uses)) throw new Error('HOPS sent an answer it could not read');
  return r;
}

/**
 * POST /api/icons/upload or /api/backgrounds: an upload into Uploads, through the server's one door. A picture
 * already there is not stored again: the answer says so (`reused`) and `notice` names the one used. Refuses an
 * oversize file before sending it.
 */
export async function uploadPicture(kind: PictureKind, file: File, opts: { name?: string; tileName?: string } = {}): Promise<PictureAdded> {
  const refusal = await checkUploadSize(kind, file);
  if (refusal) throw new Error(refusal);
  const formData = new FormData();
  if (opts.name) formData.append('name', opts.name);
  if (opts.tileName) formData.append('tileName', opts.tileName);
  formData.append('file', file);
  const response = await sendUpload(`${API_BASE}${PICTURES[kind].upload}`, {
    method: 'POST',
    credentials: 'same-origin',
    headers: withCSRFHeader({}, 'POST'),
    body: formData
  });
  if (!response.ok) throw new Error(await uploadErrorMessage(response, "Couldn't upload the file"));
  return sayPictureWarning((await response.json()) as PictureAdded);
}

/**
 * A picture write's warning (that the backup HOPS takes before each change couldn't be made: tenet 9), shown as a
 * dashboards write shows its (showSaveWarning's look: a warning toast that stays). R3.4 review S6.
 */
function sayPictureWarning<T extends { warning?: string } | null | undefined>(r: T): T {
  if (r && typeof r.warning === 'string' && r.warning) toast.warning(r.warning, 0);
  return r;
}

/** POST /api/icons/found: a page's own icon, kept in Discovered (the tile dialog's lookup, Add to HOPS). */
export async function addFoundIcon(dataUrl: string, name: string): Promise<PictureAdded> {
  const r = sayPictureWarning((await fetchAPI('/icons/found', { method: 'POST', body: JSON.stringify({ dataUrl, name }) })) as PictureAdded);
  // The tile holds the answer's pointer: an answer without one is an error, never a tile pointing at nothing.
  if (!r?.entry?.ref) throw new Error("HOPS's answer didn't say which icon it added, so the tile can't use it");
  return r;
}

/** POST …/from-address with a picture already fetched by Preview: kept as one of yours (From an address). */
export async function addPictureFromAddress(kind: PictureKind, dataUrl: string, name: string): Promise<PictureAdded> {
  return sayPictureWarning((await fetchAPI(`${PICTURES[kind].list}/from-address`, { method: 'POST', body: JSON.stringify({ dataUrl, name }) })) as PictureAdded);
}

/** PUT /api/icons/{ref} or /api/backgrounds/{ref}: Edit… (the name and category; a built-in's "" is HOPS's own). */
export async function editPicture(kind: PictureKind, ref: string, edit: EntryEdit): Promise<void> {
  sayPictureWarning((await fetchAPI(`${PICTURES[kind].list}/${encodeURIComponent(ref)}`, { method: 'PUT', body: JSON.stringify(edit) })) as PictureChanged);
}

/** A refused delete whose places couldn't be read: nothing was deleted. */
export const PLACES_UNREADABLE = "HOPS couldn't read where it is used, so it was not deleted.";

/** 409 from a picture's DELETE: it is used; `places` lists where. */
export class PictureInUseError extends Error {
  places: UsePlace[];
  constructor(message: string, places: UsePlace[]) {
    super(message);
    this.name = 'PictureInUseError';
    this.places = places;
  }
}

/**
 * DELETE /api/icons/{ref} or /api/backgrounds/{ref} (yours only). One in use is refused with PictureInUseError
 * unless `clear` is set, only after the admin has seen where it is used ("Delete anyway"); the answer says what
 * it changed.
 */
export async function deletePicture(kind: PictureKind, ref: string, opts: { clear?: boolean } = {}): Promise<PictureDeleted> {
  return sayPictureWarning((await fetchAPI(`${PICTURES[kind].list}/${encodeURIComponent(ref)}${opts.clear ? '?clear=1' : ''}`, { method: 'DELETE' })) as PictureDeleted);
}

/** GET /api/icon-categories or /api/backgrounds/categories: HOPS's built-in categories, then yours. */
export async function getPictureCategories(kind: PictureKind): Promise<CategoryList> {
  const r = (await fetchAPI(PICTURES[kind].categories)) as CategoryList | null;
  if (!r || !Array.isArray(r.categories)) throw new Error('HOPS sent no category list');
  return r;
}

/** POST: Add category (a name; an icon pointer, or none). Answers the new category's ref. */
export async function addPictureCategory(kind: PictureKind, change: CategoryChange): Promise<string> {
  const r = sayPictureWarning((await fetchAPI(PICTURES[kind].categories, { method: 'POST', body: JSON.stringify(change) })) as CategoryAddedAnswer);
  return r.ref;
}

/** PUT: a category's name, its icon pointer ("none" for No icon), or both. */
export async function editPictureCategory(kind: PictureKind, ref: string, change: CategoryChange): Promise<void> {
  sayPictureWarning((await fetchAPI(`${PICTURES[kind].categories}/${encodeURIComponent(ref)}`, { method: 'PUT', body: JSON.stringify(change) })) as PictureChanged);
}

/** DELETE: one of your categories; what is in it moves to `moveTo` (refused, in words, when it holds any and none is given). */
export async function deletePictureCategory(kind: PictureKind, ref: string, moveTo = ''): Promise<CategoryDeleted> {
  const q = moveTo ? `?moveTo=${encodeURIComponent(moveTo)}` : '';
  return sayPictureWarning((await fetchAPI(`${PICTURES[kind].categories}/${encodeURIComponent(ref)}${q}`, { method: 'DELETE' })) as CategoryDeleted);
}

// Config reset

/**
 * Factory reset. `warning`: what the page must say before anything else, e.g. that everyone was
 * signed out because the old database was damaged (Task 169).
 */
export async function resetConfig(): Promise<{ warning?: string }> {
  const resp = await fetchAPI('/config/reset', { method: 'POST' });
  return typeof resp?.resetWarning === 'string' && resp.resetWarning ? { warning: resp.resetWarning } : {};
}

// Backup API calls

/**
 * GET /api/logs (admin): the most recent buffered log lines and what is missing from them. A
 * failure or an unreadable answer throws; it is never returned as an empty list.
 */
export async function getLogs(opts: { limit: LineLimit; level: LogLevel }): Promise<LogsResponse> {
  const q = new URLSearchParams({ limit: String(opts.limit), level: opts.level });
  return parseLogsResponse(await fetchAPI(`/logs?${q}`));
}

// ---- Settings › HOPS helpers ----
// The helpers API answers errors as {"error": code, "message": words}: the words are what the
// page shows. A 401 is the admin's session ending, as everywhere else.
async function fetchHelpersAPI(endpoint: string, options: RequestInit = {}): Promise<unknown> {
  const headers = withCSRFHeader({ 'Content-Type': 'application/json' }, options.method);
  const response = await fetch(`${API_BASE}${endpoint}`, { ...options, headers, credentials: 'same-origin' });
  noteServerDateHeader(response.headers?.get?.('Date')); // HOPS's clock: "last seen" is worked out on it (tenet 13)
  if (response.status === 401) {
    noteSessionExpired();
    throw new Error('SESSION_EXPIRED');
  }
  let text = '';
  try {
    text = await response.text();
  } catch {
    // A body cut off on its way: never a quiet empty answer (R2). On a refusal, the status's own
    // sentence below says what happened instead.
    if (response.ok) throw new Error("HOPS's answer was cut off before it all arrived. Try again.");
  }
  let body: unknown = null;
  try {
    body = text ? JSON.parse(text) : null;
  } catch {
    body = null;
  }
  if (!response.ok) {
    const b = body as { message?: unknown; error?: unknown; tiles?: unknown } | null;
    if (b && b.error === 'in-use' && typeof b.message === 'string') throw new ComputerInUseError(b.message, typeof b.tiles === 'number' ? b.tiles : 0);
    if (b && typeof b.message === 'string' && b.message) throw new Error(b.message);
    if (b && typeof b.error === 'string' && b.error) throw new Error(b.error);
    if (isBackendDownStatus(response.status)) throw new Error("HOPS isn't answering right now.");
    throw new Error(`HOPS isn't answering properly (error ${response.status}). Try again in a moment.`);
  }
  if (response.status !== 204 && body === null) throw new Error("HOPS's answer isn't readable.");
  return body;
}

/** GET /api/helpers: the computers paired with this HOPS. A failure throws; it is never an empty list. */
export async function getHelperComputers(): Promise<Computer[]> {
  return parseComputers(await fetchHelpersAPI('/helpers'));
}

/** GET /api/helpers/install-info: HOPS's version, the address for helpers, the downloads, an update key. */
export async function getHelperInstallInfo(): Promise<InstallInfo> {
  return parseInstallInfo(await fetchHelpersAPI('/helpers/install-info'));
}

/** PUT /api/helpers/address: the HOPS address for helpers (as HOPS saved it). */
export async function setHelperAddress(helperAddress: string): Promise<string> {
  const b = (await fetchHelpersAPI('/helpers/address', { method: 'PUT', body: JSON.stringify({ helperAddress }) })) as { helperAddress?: unknown };
  if (typeof b?.helperAddress !== 'string') throw new Error("HOPS's answer isn't readable.");
  return b.helperAddress;
}

/** POST /api/helpers/codes: a one-time pairing code, good for an hour. */
export async function mintHelperCode(): Promise<{ code: string; expiresAt: string; mintedAt?: string }> {
  const b = (await fetchHelpersAPI('/helpers/codes', { method: 'POST', body: '{}' })) as { code?: unknown; expiresAt?: unknown; mintedAt?: unknown };
  if (typeof b?.code !== 'string' || !b.code || typeof b.expiresAt !== 'string') throw new Error("HOPS's answer isn't readable.");
  return { code: b.code, expiresAt: b.expiresAt, mintedAt: typeof b.mintedAt === 'string' ? b.mintedAt : undefined };
}

/** PATCH /api/helpers/{id}: renames a computer. */
export async function renameHelperComputer(id: string, name: string): Promise<Computer> {
  const b = await fetchHelpersAPI(`/helpers/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify({ name }) });
  const [c] = parseComputers([b]);
  return c;
}

/** Remove from HOPS refused: SSH script tiles run on that computer (the server's sentence, and how many). */
export class ComputerInUseError extends Error {
  constructor(message: string, readonly tiles: number) {
    super(message);
    this.name = 'ComputerInUseError';
  }
}

/**
 * DELETE /api/helpers/{id}: forgets a computer (its credential stops working). As a picture in use,
 * the server checks which tiles run on it first and refuses (ComputerInUseError) while any do, unless `force` (the admin saw them and chose Remove anyway).
 */
export async function removeHelperComputer(id: string, opts: { force?: boolean } = {}): Promise<void> {
  await fetchHelpersAPI(`/helpers/${encodeURIComponent(id)}${opts.force ? '?force=1' : ''}`, { method: 'DELETE' });
}

/** GET /api/helpers/{id}/actions: its actions, live or the last list HOPS saw. */
export async function getHelperActions(id: string): Promise<ActionsView> {
  const b = (await fetchHelpersAPI(`/helpers/${encodeURIComponent(id)}/actions`)) as ActionsView;
  if (!b || typeof b !== 'object' || typeof b.stale !== 'boolean') throw new Error("HOPS's answer isn't readable.");
  return b;
}

// Settings › Backups. The shapes are the server's own (generated), used as they are sent.
import type {
  BackupsAnswer, BackupRow, BackupProblem, BackupRetention, BackupCount, DamagedCopy, BackupMade, BackupPicturesPlan,
  BackupCleanupPlan, BackupLeftover, BackupCleanupDone, LeftoversDeleted, BackupNotDeleted, BackupNamed, BackupAlreadyHad, OldFile
} from '$lib/generated/wire';
import { LEFTOVER_KINDS } from '$lib/generated/wire';
export type {
  BackupsAnswer, BackupRow, BackupProblem, BackupRetention, BackupCount, DamagedCopy, BackupLeftovers, BackupLeftover,
  BackupCleanupPlan, BackupDeletion, BackupCleanupDone, LeftoversDeleted, OldFile
} from '$lib/generated/wire';

/** The count in an add's answer, or null when HOPS couldn't count (or sent one this page can't read). */
function parseBackupCount(c: unknown): BackupCount | null {
  if (!c || typeof c !== 'object') return null;
  const o = c as Record<string, unknown>;
  const n = (v: unknown) => typeof v === 'number' && Number.isInteger(v) && v >= 0;
  if (!n(o.total) || !n(o.number) || !n(o.keptUntilDeleted) || !n(o.nextCleanupDeletes)) return null;
  return {
    total: o.total as number,
    number: o.number as number,
    keptUntilDeleted: o.keptUntilDeleted as number,
    nextCleanupDeletes: o.nextCleanupDeletes as number,
    ...(o.held === true ? { held: true } : {}),
    ...(typeof o.firstCleanupFrom === 'string' && o.firstCleanupFrom ? { firstCleanupFrom: o.firstCleanupFrom } : {})
  };
}

/** The database check (Task 169): the last one, and the one running now (GET /api/backups/check). */
export async function getDatabaseCheck(): Promise<CheckStatus> {
  return parseCheckStatus(await fetchAPI('/backups/check'));
}

/**
 * Check database (the full check). `started` is false when a check is already running: no second one is
 * started, and the status says since when.
 */
export async function startDatabaseCheck(): Promise<{ started: boolean; status: CheckStatus }> {
  const resp = await fetchAPI('/backups/check', { method: 'POST' });
  if (!resp || typeof resp.started !== 'boolean') throw new Error("HOPS didn't say whether the check started. Reload the page.");
  return { started: resp.started, status: parseCheckStatus(resp.status) };
}

/**
 * A damaged copy's download (.zip): scrubbed (no sign-in records or secret keys, as every backup), or
 * `raw` (as it is, after the page's warning). A 409 for the scrubbed one means the damage stops the scrub.
 */
export async function downloadDamagedCopy(name: string, raw: boolean): Promise<Blob> {
  const response = await fetch(`${API_BASE}/backups/damaged-copy?name=${encodeURIComponent(name)}${raw ? '&raw=1' : ''}`, { credentials: 'same-origin' });
  if (response.status === 401) {
    noteSessionExpired();
    throw withHttpStatus(new Error(SIGNED_OUT_TEXT), 401);
  }
  if (!response.ok) throw withHttpStatus(new Error(await failedAnswerText(response)), response.status);
  return response.blob();
}

/** Delete a damaged copy (the page asks first). */
export async function deleteDamagedCopy(name: string): Promise<void> {
  await fetchAPI(`/backups/damaged-copy?name=${encodeURIComponent(name)}`, { method: 'DELETE' });
}

/** The backups, what HOPS couldn't do about them, and the leftover files (GET /api/backups), as HOPS sends them. */
export async function listBackups(): Promise<BackupsAnswer> {
  const resp = await fetchAPI('/backups');
  const left = resp?.leftovers;
  if (!resp || !Array.isArray(resp.backups) || !Array.isArray(resp.problems) || !resp.retention || typeof resp.retention.count !== 'number' ||
      !left || !Array.isArray(left.backupFiles) || !Array.isArray(left.pictureFiles) || !Array.isArray(left.oldFiles) || !resp.runtime) {
    throw new Error("HOPS sent a backup list this page can't read. Reload the page.");
  }
  return resp as BackupsAnswer;
}

/** Delete one leftover file: a backup file HOPS has no details of. */
export async function deleteBackupLeftover(file: BackupLeftover): Promise<void> {
  await fetchAPI('/backups/leftover', { method: 'DELETE', body: JSON.stringify({ kind: LEFTOVER_KINDS.backupFile, name: file.name }) });
}

/** Delete one old file HOPS no longer uses (or an empty old folder), named by its path in the data folder. */
export async function deleteOldFile(file: OldFile): Promise<void> {
  await fetchAPI('/backups/leftover', { method: 'DELETE', body: JSON.stringify({ kind: LEFTOVER_KINDS.oldFile, name: file.path }) });
}

/**
 * Delete leftover pictures: every named picture file nothing uses, in one request (hundreds on a Pi Zero must not
 * take hundreds of requests). HOPS answers how many went, how many were already gone, and each it couldn't delete.
 */
export async function deleteLeftoverPictures(files: BackupLeftover[]): Promise<LeftoversDeleted> {
  const resp = await fetchAPI('/backups/leftover', { method: 'DELETE', body: JSON.stringify({ kind: LEFTOVER_KINDS.pictureFile, names: files.map((f) => f.name) }) });
  if (!resp || typeof resp.deleted !== 'number' || typeof resp.gone !== 'number' || !Array.isArray(resp.failed)) {
    throw new Error("HOPS didn't say which leftover pictures it deleted. Reload the page to check.");
  }
  return resp as LeftoversDeleted;
}

/** The pictures a backup uses whose files can't be found: its download would be without them. */
export async function checkBackupImages(name: string): Promise<BackupPicturesPlan> {
  const resp = await fetchAPI(`/backups/${encodeURIComponent(name)}?images=1`);
  if (!resp || !Array.isArray(resp.missing)) {
    throw new Error("HOPS sent a picture check this page can't read. Reload the page.");
  }
  return resp as BackupPicturesPlan;
}

/** Discard a staged restore that hasn't been applied yet (nothing is restored). */
export async function discardPendingRestore(): Promise<void> {
  await fetchAPI('/backups/pending-restore', { method: 'DELETE' });
}

/** Where a backup downloads from (GET, admin session cookie): one .zip with the database and its images. */
/** A backup file HOPS has no details of, as it is in the backups folder (to add it back with Add a backup from a file). */
export async function downloadBackupLeftover(name: string): Promise<Blob> {
  const response = await fetch(`${API_BASE}/backups/leftover?name=${encodeURIComponent(name)}`, { credentials: 'same-origin' });
  if (response.status === 401) {
    noteSessionExpired();
    throw withHttpStatus(new Error(SIGNED_OUT_TEXT), 401);
  }
  if (!response.ok) throw withHttpStatus(new Error(await failedAnswerText(response)), response.status);
  return response.blob();
}

/**
 * An old picture that may be the only copy, as it is in HOPS's data folder (review 3.6e fixes G9): a file there can't be
 * chosen from the admin's own computer, so it is downloaded, then added again with Upload icons or Upload backgrounds.
 */
export async function downloadOldFile(file: OldFile): Promise<Blob> {
  const response = await fetch(`${API_BASE}/backups/leftover?kind=${LEFTOVER_KINDS.oldFile}&name=${encodeURIComponent(file.path)}`, { credentials: 'same-origin' });
  if (response.status === 401) {
    noteSessionExpired();
    throw withHttpStatus(new Error(SIGNED_OUT_TEXT), 401);
  }
  if (!response.ok) throw withHttpStatus(new Error(await failedAnswerText(response)), response.status);
  return response.blob();
}

export function backupDownloadUrl(name: string): string {
  return `${API_BASE}/backups/${encodeURIComponent(name)}`;
}

/** What "Clean up now" would delete, and the pictures that go with them (nothing is deleted). */
export async function previewBackupCleanup(): Promise<BackupCleanupPlan> {
  const resp = await fetchAPI('/backups/cleanup');
  if (!resp || !Array.isArray(resp.deletions) || typeof resp.pictures !== 'number') {
    throw new Error("HOPS sent a cleanup preview this page can't read. Reload the page.");
  }
  return resp as BackupCleanupPlan;
}

/**
 * Delete the confirmed backups (the server deletes only those its rules still delete). A partial
 * failure is thrown with the server's reason, never reported as done.
 */
export async function confirmBackupCleanup(names: string[]): Promise<BackupCleanupDone> {
  const resp = await fetchAPI('/backups/cleanup', { method: 'POST', body: JSON.stringify({ names }) });
  if (!resp || !Array.isArray(resp.deleted)) throw new Error("HOPS didn't confirm what was deleted. Reload the page to check.");
  if (Array.isArray(resp.failed) && resp.failed.length > 0) {
    // Each backup named as the page names one (its time to the second, what made it), never by its file name.
    const failed = resp.failed as BackupNotDeleted[];
    throw new Error(
      `Some old backups couldn't be deleted: ${notDeletedWords(failed)}. Delete ${failed.length === 1 ? 'it' : 'them'} on Settings › Backups (${formatCount(resp.deleted.length)} deleted)`
    );
  }
  if (typeof resp.error === 'string' && resp.error) {
    throw new Error(`${resp.error} (${formatCount(resp.deleted.length)} deleted)`);
  }
  if (typeof resp.pictures !== 'number') throw new Error("HOPS didn't say how many pictures went with the backups. Reload the page to check.");
  return resp as BackupCleanupDone;
}

/**
 * Add a backup from a file (Settings › Backups): a HOPS backup archive (.zip) or a legacy plain
 * database (.db, with a `warning` that it has no images). Stored as a new "…_uploaded" backup, never
 * restored automatically. Refused before sending when over its size limit. `count` is HOPS's count
 * after the add (null: it couldn't count, Task 174).
 */
export async function uploadBackup(file: File): Promise<{ name: string; message: string; warning?: string; madeAtUnknown?: boolean; count: BackupCount | null }> {
  const refusal = await checkUploadSize('backup', file);
  if (refusal) throw new Error(refusal);
  const formData = new FormData();
  formData.append('file', file);
  const response = await sendUpload(`${API_BASE}/backups/upload`, {
    method: 'POST',
    credentials: 'same-origin',
    headers: withCSRFHeader({}, 'POST'),
    body: formData,
  });
  if (!response.ok) {
    // A backup HOPS already has (409): named as the page names a backup. Any other answer: HOPS's own words.
    if (response.status === 409) {
      const existing = await alreadyHadIn(response.clone());
      if (existing) throw new BackupAlreadyHadError(alreadyHadWords(existing));
    }
    throw new Error(await uploadErrorMessage(response, "Couldn't upload the file"));
  }
  const resp = await response.json();
  if (!resp || typeof resp.name !== 'string') throw new Error("HOPS didn't confirm the upload. Reload the page to check it's there.");
  return {
    name: resp.name,
    message: typeof resp.message === 'string' ? resp.message : 'Backup uploaded',
    ...(typeof resp.warning === 'string' && resp.warning ? { warning: resp.warning } : {}),
    ...(resp.madeAtUnknown === true ? { madeAtUnknown: true } : {}),
    count: parseBackupCount(resp.count)
  };
}

/** The backup a 409 from Add a backup from a file names; null when the answer isn't that refusal (its words are then shown as sent). */
async function alreadyHadIn(response: Response): Promise<BackupNamed | null> {
  let body: unknown;
  try {
    body = await response.json();
  } catch (err) {
    console.error("HOPS refused the backup with an answer this page can't read; its own words are shown", err);
    return null;
  }
  const e = (body as BackupAlreadyHad | null)?.existing;
  return e && typeof e.createdAt === 'string' && typeof e.reason === 'string' ? e : null;
}

/** Create backup: a backup you make (the one reason the page sends, as HOPS stores it). */
export async function createBackup(): Promise<BackupMade> {
  const reason: BackupReason = 'by-you';
  return fetchAPI('/backups', {
    method: 'POST',
    body: JSON.stringify({ reason }),
  });
}

/**
 * Restore a backup: HOPS stages it and restarts to apply it. `bootId` is the start before that restart.
 * `password` is the new admin password (Task 187): a backup never holds one, so the restored HOPS takes it.
 */
export async function restoreBackup(backupName: string, password: string): Promise<{ success: boolean; message: string; restarting?: boolean; bootId?: string; signInAs?: string; olderBackup?: boolean }> {
  return fetchAPI(`/backups/${encodeURIComponent(backupName)}`, {
    method: 'POST',
    body: JSON.stringify({ password }),
  });
}

/** Pin or unpin a backup (Task 187): a pinned one is kept until you delete it and doesn't count towards the number. */
export async function pinBackup(backupName: string, pinned: boolean): Promise<void> {
  await fetchAPI(`/backups/${encodeURIComponent(backupName)}`, {
    method: 'PATCH',
    body: JSON.stringify({ pinned }),
  });
}

/** Delete a backup. `warning`: it was deleted, but HOPS couldn't then delete a picture file only it used. */
export async function deleteBackup(backupName: string): Promise<{ warning?: string }> {
  const resp = await fetchAPI(`/backups/${encodeURIComponent(backupName)}`, {
    method: 'DELETE',
  });
  return typeof resp?.warning === 'string' && resp.warning ? { warning: resp.warning } : {};
}

// The Settings pages. HOPS answers every setting as it is saved now (GET /api/settings); the shapes
// are the server's own (generated), sent and received as they are.

import type { SettingsAnswer, SettingSave, SettingSaved } from '$lib/generated/wire';
export type { SettingRow, SettingListEntry, SettingsAnswer, SettingsRuntime, SettingSaved } from '$lib/generated/wire';

export async function listSettings(): Promise<SettingsAnswer> {
  return fetchAPI('/settings');
}

/** Who else a restart, a restore or a factory reset reaches (GET /api/also-affected, admin). */
export interface AlsoAffected {
  /** The other live sign-ins (this one left out), most recently used first. */
  otherSignIns: { lastActive: string }[];
  /** Dashboards being edited now; `here`: in this browser. `dashboardName` is '' when HOPS couldn't read it. */
  editing: { dashboardId: string; dashboardName: string; here: boolean }[];
}

/** Asked before a question opens its "Also affected" line: a slow server is a plain failure, never a wait. */
export async function getAlsoAffected(): Promise<AlsoAffected> {
  return fetchWithin('/also-affected', 4_000);
}

/** Restart HOPS (Settings › Global settings): it answers first, with the boot id a restart changes. */
export async function restartHops(): Promise<{ restarting: boolean; bootId: string; message: string }> {
  return fetchAPI('/restart', { method: 'POST' });
}

/** Settings › Global settings › Send logs to a syslog server › Send a test line: to the saved server, in words. */
export async function sendSyslogTestLine(): Promise<{ ok: boolean; text: string }> {
  const r = (await fetchAPI('/syslog/test', { method: 'POST' })) as { ok?: unknown; text?: unknown } | null;
  if (!r || typeof r.ok !== 'boolean' || typeof r.text !== 'string') throw new Error("HOPS sent an answer this page can't read. Reload the page.");
  return { ok: r.ok, text: r.text };
}

/**
 * Save one setting (chosen from now on, even when it equals the default). The value goes as text: a
 * number input hands over a number, so it is made text here. The answer's `warning` is said to the
 * admin: the setting was saved, but HOPS couldn't start using it at once.
 */
export async function updateSetting(key: string, value: string | number): Promise<SettingSaved> {
  const body: SettingSave = { value: String(value) };
  return fetchAPI(`/settings/${encodeURIComponent(key)}`, { method: 'PUT', body: JSON.stringify(body) });
}

/** Save a list setting (trusted proxies, syslog certificates): every entry, whole or not at all. */
export async function updateSettingList(key: string, list: string[]): Promise<SettingSaved> {
  const body: SettingSave = { list };
  return fetchAPI(`/settings/${encodeURIComponent(key)}`, { method: 'PUT', body: JSON.stringify(body) });
}

/** Reset one setting: nothing is saved for it, so HOPS's default applies ("Default (N)"). */
export async function resetSetting(key: string): Promise<SettingSaved> {
  return fetchAPI(`/settings/${encodeURIComponent(key)}`, { method: 'DELETE' });
}

// Network discovery — Phase 1.

export type ScanState =
  | 'pending' | 'running' | 'complete'
  | 'cancelled' | 'failed' | 'promoted';
// 'file': a check of the addresses in one file (Sites from a file), not a network scan.
export type ScanIntensity = 'passive' | 'light' | 'full' | 'file';
export type CurateState = 'pending' | 'selected' | 'ignored' | 'promoted';

export interface DiscoveryScan {
  id: string;
  createdAt: string;
  createdBy?: number;
  cidr: string;
  intensity: ScanIntensity;
  state: ScanState;
  progressTotal: number;
  progressDone: number;
  startedAt?: string;
  finishedAt?: string;
  errorMessage?: string;
  label?: string;
  /** Only on scans from before Task 110: the home domain it guessed names under. New scans have none. */
  internalDomain?: string;
  /** The scan's own Your domain (typed on the New scan page, Tasks 138 and 140); absent when it had none. */
  domainLinks?: string;
}

// ---- The Discovery categories (on the tables since phase 3.7b b13) ----
// A category is named by its ref (a built-in's key such as "media", or "yours:<id>"), path-escaped in the address; its
// icon is a pointer, sent with its entry as the Icons and Backgrounds categories' are. Every change takes HOPS's backup
// first; a backup it couldn't make is said as a warning (sayPictureWarning's toast).

export type { ListedDiscoveryCategory, DiscoveryCategoriesAnswer, DiscoveryCategoryUses } from '$lib/generated/wire';

const discoveryCategoryAddress = (ref: string) => `/discovery/categories/${encodeURIComponent(ref)}`;

/**
 * GET /api/discovery/categories (admin): the one list (HOPS's built-in ones, then yours), read from the server
 * everywhere a category is picked or shown; there is no copy of it here. `usesError`: what uses each couldn't be
 * counted (every category's `uses` is then absent: unknown, never 0).
 */
export async function getDiscoveryCategories(): Promise<DiscoveryCategoriesAnswer> {
  const r = (await fetchAPI('/discovery/categories')) as DiscoveryCategoriesAnswer | null;
  if (!r || !Array.isArray(r.categories)) throw new Error('HOPS sent no category list');
  return r;
}

/** POST /api/discovery/categories: Add category (a name; an icon pointer, or none). Answers the new category's ref. */
export async function createDiscoveryCategory(change: CategoryChange): Promise<string> {
  const r = sayPictureWarning((await fetchAPI('/discovery/categories', { method: 'POST', body: JSON.stringify(change) })) as CategoryAddedAnswer);
  return r.ref;
}

/** PATCH …/{ref}: a category of yours' name, its icon pointer ("none" for No icon, "" none chosen), or both. */
export async function updateDiscoveryCategory(ref: string, change: CategoryChange): Promise<void> {
  sayPictureWarning((await fetchAPI(discoveryCategoryAddress(ref), { method: 'PATCH', body: JSON.stringify(change) })) as PictureChanged);
}

/**
 * DELETE …/{ref}: one of your categories; what uses it (detectors and the latest scan's results) moves to `moveTo`
 * (refused, in words, when anything uses it and none is given).
 */
export async function deleteDiscoveryCategory(ref: string, opts: { moveTo?: string } = {}): Promise<CategoryDeleted> {
  const q = opts.moveTo ? `?moveTo=${encodeURIComponent(opts.moveTo)}` : '';
  return sayPictureWarning((await fetchAPI(`${discoveryCategoryAddress(ref)}${q}`, { method: 'DELETE' })) as CategoryDeleted);
}

export interface DiscoveryResult {
  id: string;
  scanId: string;
  host: string;
  hostname?: string;
  port: number;
  detectorId: string;
  confidence: 'high' | 'medium' | 'low';
  category: string;
  /** Set when its category no longer exists: it shows as Other with this note. */
  categoryNote?: string;
  /** Set on rows from this computer's gateway: "Your router (this computer's gateway)" (Task 116). */
  gatewayNote?: string;
  /** What the scan found when it tried the row's link on Your domain (Task 138); absent when it tried none. */
  domainCheck?: DomainCheck;
  /** The row's saved changes / what HOPS found for it couldn't be read back (Task 161): each said on the row. */
  overridesUnreadable?: boolean;
  foundUnreadable?: boolean;
  suggestedName: string;
  suggestedIcon?: string;
  suggestedUrl: string;
  suggestedDesc?: string;
  rawFingerprint?: Record<string, unknown>;
  curateState: CurateState;
  curateOverrides?: Record<string, unknown>;
  createdAt: string;
  /**
   * The icon a tile made from this row gets (set by the server, never stored): the rule of the tile
   * dialog's address lookup. The results list shows exactly this icon.
   */
  tileIcon?: string;
  tileIconUrl?: string;
}

/** A row an old scan (before 3.2) replaced: the same service found by its name on its home domain. */
export interface DiscoveryReplacement { name: string; url: string; byId: string; byName: string; byUrl: string; }

export async function createScan(input: {
  cidr: string;
  intensity?: ScanIntensity;
  label?: string;
  /** Your domain for this scan (Task 140): '' for no links by name. A bad one is refused as a FieldError on 'domain'. */
  domain?: string;
}): Promise<DiscoveryScan & { domainNotRemembered?: string }> {
  return fetchAPI('/discovery/scans', {
    method: 'POST',
    body: JSON.stringify(input),
  });
}

export async function getScan(id: string, resultsSince?: string): Promise<{
  scan: DiscoveryScan;
  results: DiscoveryResult[];
  recentHosts?: string[];
  phase?: string;
  /** What the progress counts while a file check runs: "names" (looked up), then "addresses" (checked). */
  progressOf?: string;
  warnings?: string[];
  /** Some machines' names couldn't be looked up (typed, Task 161): Your domain's line says so. */
  namesMissing?: boolean;
  /** Why this scan's warnings may not all be shown (Task 161): 'older' (made before HOPS kept them),
   *  'some-lost' (one couldn't be saved), or '' when they are all here. An information note, not a warning. */
  warningsNotKept?: '' | 'older' | 'some-lost';
  /** The machines the scan ran out of time on, named (Task 119); '' or absent for none. The page adds a link to this scan's Diagnostics. */
  outOfTime?: string;
  /** Old scans only (before 3.2): rows removed because the same service found by its name on the home domain took their place; old id → the replacement. */
  replaced?: Record<string, DiscoveryReplacement>;
  /** How many answers weren't web pages, so aren't listed (Diagnostics › Not listed); absent when unreadable. */
  leftOutCount?: number;
  /** Why leftOutCount couldn't be read (never shown as 0). */
  leftOutError?: string;
  /** A file check only (Task 126): what the upload that started it read, and its own counts once it
   *  has ended. Absent when unreadable: fileNotesError then says why. */
  fileNotes?: FileCheckNotes;
  fileNotesError?: string;
}> {
  // Pass resultsSince as a cursor so the server only returns rows
  // newer than what we've already loaded. The first call passes
  // nothing and gets the full set; subsequent polls during a running
  // scan get only the delta.
  const q = resultsSince ? `?resultsSince=${encodeURIComponent(resultsSince)}` : '';
  return fetchAPI(`/discovery/scans/${encodeURIComponent(id)}${q}`);
}

/** What a Cancel did (Task 119): `cancelling` (the job is stopping), `finished` (it had already ended,
 *  nothing to cancel) or `stopped` (HOPS had stopped working on it: marked as failed, so it can be
 *  deleted). `message` says it in words for the last two. */
export interface CancelScanOutcome {
  result: 'cancelling' | 'finished' | 'stopped';
  message?: string;
}

export async function cancelScan(id: string): Promise<CancelScanOutcome> {
  return fetchAPI(`/discovery/scans/${encodeURIComponent(id)}/cancel`, { method: 'POST' });
}

export async function deleteScan(id: string): Promise<void> {
  await fetchAPI(`/discovery/scans/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

export async function updateScanResult(
  scanId: string,
  resultId: string,
  patch: {
    curateState?: CurateState;
    overrides?: Record<string, unknown>;
    category?: string;
  }
): Promise<void> {
  await fetchAPI(
    `/discovery/scans/${encodeURIComponent(scanId)}/results/${encodeURIComponent(resultId)}`,
    { method: 'PATCH', body: JSON.stringify(patch) }
  );
}

// PromoteTarget describes where promoted tiles should land: a dashboard and
// tab (existing or new; a new dashboard implies a new tab) and optionally an
// existing folder (any depth) of an existing tab that takes every tile.
// Without a folder the server puts the tiles in one folder per category at
// the tab's root (reusing a root folder with that category's name).
export interface PromoteTarget {
  dashboardId?: string;
  newDashboard?: { name: string; path?: string };
  tabId?: string;
  newTab?: { name: string };
  folderId?: string;
}

export async function promoteScan(
  scanId: string,
  target: PromoteTarget,
  resultIds: string[]
): Promise<{ promoted: number; dashboardPath?: string; warning?: string } & FreshLayout> {
  const resp = await fetchAPI(`/discovery/scans/${encodeURIComponent(scanId)}/promote`, {
    method: 'POST',
    body: JSON.stringify({ target, resultIds }),
  });
  if (!resp || typeof resp.promoted !== 'number') {
    throw new Error("HOPS didn't confirm that the tiles were added. Reload the page to check.");
  }
  return {
    promoted: resp.promoted,
    ...(typeof resp.dashboardPath === 'string' ? { dashboardPath: resp.dashboardPath } : {}),
    ...warningOf(resp),
    ...freshOf(resp)
  };
}

// ---- The latest scan (phase 3.7b): HOPS keeps one scan, the latest, at /api/discovery/scan ----
// Every answer is the wire form (generated from the server's types, $lib/generated/wire): times are UTC with a Z, and
// every sentence the page shows comes from the server. An answer HOPS can't read is said as a failure, never shown as
// "no scan" or an empty list.

export type {
  ScanAnswer, LatestScan, ShownResult, Edits, ScanStartAnswer, ScanCancelAnswer, DiagnosticsAnswer, FileCheckAnswer,
  LeftOut, SlowHostLines, DetectorCount
} from '$lib/generated/wire';

/** Said when an answer about the latest scan isn't one HOPS sends (cut short, or from something else). */
export const SCAN_ANSWER_UNREADABLE = "HOPS sent an answer this page can't read. Reload the page; if it keeps happening, HOPS may be mid-update — wait a minute and reload.";

/**
 * GET /api/discovery/scan: the latest scan, whole (`scan` is null when no scan has been run, or it was cleared), what
 * this HOPS is doing on it now (`live`), its warnings HOPS couldn't save (`unsavedWarnings`) and what HOPS couldn't
 * check about it (`problems`). A read that fails throws, with the server's words.
 */
export async function getLatestScan(): Promise<ScanAnswer> {
  const r = (await fetchAPI('/discovery/scan')) as ScanAnswer | null;
  if (!r || typeof r !== 'object' || !('scan' in r)) throw new Error(SCAN_ANSWER_UNREADABLE);
  return r;
}

/**
 * POST /api/discovery/scan: New scan's Start scan. The previous scan is gone before the answer (a new scan replaces it
 * at once). `ranges`: the addresses as typed, comma-separated; `domain`: Your domain ('' for none; a bad one is
 * refused as a FieldError on 'domain').
 */
export async function startScan(input: { ranges: string; intensity: 'passive' | 'light' | 'full'; domain: string }): Promise<ScanStartAnswer> {
  const r = (await fetchAPI('/discovery/scan', { method: 'POST', body: JSON.stringify(input) })) as ScanStartAnswer | null;
  if (!r || typeof r !== 'object') throw new Error(SCAN_ANSWER_UNREADABLE);
  return r;
}

/** POST /api/discovery/scan/cancel: Cancel the running scan or check; `result` says what happened, `message` in words. */
export async function cancelLatestScan(): Promise<ScanCancelAnswer> {
  const r = (await fetchAPI('/discovery/scan/cancel', { method: 'POST' })) as ScanCancelAnswer | null;
  if (!r || typeof r.result !== 'string') throw new Error(SCAN_ANSWER_UNREADABLE);
  return r;
}

/** DELETE /api/discovery/scan: Clear the latest scan (refused while one runs, in the server's words). */
export async function clearScan(): Promise<void> {
  const r = (await fetchAPI('/discovery/scan', { method: 'DELETE' })) as ScanCleared | null;
  if (r?.cleared !== true) throw new Error(SCAN_ANSWER_UNREADABLE);
}

/**
 * PATCH /api/discovery/scan/results/{id}: tick or ignore a result (`choice`), file it under a category (its ref), or
 * save its Edit… (`edits`, whole). Answers the result as it is now.
 */
export async function setResult(
  id: number,
  change: { choice?: 'none' | 'ticked' | 'ignored'; category?: string; edits?: Edits }
): Promise<ResultAnswer> {
  const r = (await fetchAPI(`/discovery/scan/results/${encodeURIComponent(String(id))}`, {
    method: 'PATCH',
    body: JSON.stringify(change)
  })) as ResultAnswer | null;
  if (!r?.result || typeof r.result.id !== 'number') throw new Error(SCAN_ANSWER_UNREADABLE);
  return r;
}

/** POST /api/discovery/scan/add: Add the ticked results (their ids) as tiles where `target` says. */
export async function addResults(
  target: PromoteTarget,
  ids: number[]
): Promise<{ promoted: number; dashboardPath?: string; warning?: string } & FreshLayout> {
  const resp = await fetchAPI('/discovery/scan/add', { method: 'POST', body: JSON.stringify({ target, ids }) });
  if (!resp || typeof resp.promoted !== 'number') {
    throw new Error("HOPS didn't confirm that the tiles were added. Reload the page to check.");
  }
  return {
    promoted: resp.promoted,
    ...(typeof resp.dashboardPath === 'string' ? { dashboardPath: resp.dashboardPath } : {}),
    ...warningOf(resp),
    ...freshOf(resp)
  };
}

/**
 * GET /api/discovery/scan/diagnostics: Diagnostics, worked out from the latest scan in one read (`scan` null when no
 * scan has been run). A read that fails throws, with the server's words, never an empty list.
 */
export async function getDiagnostics(): Promise<DiagnosticsAnswer> {
  const r = (await fetchAPI('/discovery/scan/diagnostics')) as DiagnosticsAnswer | null;
  if (
    !r || !('scan' in r) || !Array.isArray(r.summary) || !Array.isArray(r.unidentified) ||
    !Array.isArray(r.gatewayLines) || !Array.isArray(r.slowHostLines)
  ) throw new Error(SCAN_ANSWER_UNREADABLE);
  return r;
}

/**
 * Where HOPS sends the picture of a latest scan's row's page icon that it holds from the scan (the row's
 * pageIconHeld): from HOPS itself, never the site's own address (pageIconUrl), which is outside HOPS.
 */
export function heldPageIconAddress(id: number): string {
  return `${API_BASE}/discovery/scan/results/${id}/page-icon`;
}

/**
 * The kinds of picture HOPS sends a held page icon as (the server tells them from the bytes): an icon's upload types,
 * and ICO, which a site's own icon may be (Add and Create detector's Save turn it into one of your icons).
 */
const HELD_PAGE_ICON_KINDS: readonly string[] = [...ICON_UPLOAD_TYPES, 'image/x-icon'];

/**
 * GET /api/discovery/scan/results/{id}/page-icon as a data: address, so Create detector can offer the site's own icon
 * and its Save keep it as one of your icons (addFoundIcon). One HOPS no longer holds is thrown in the server's words.
 */
export async function getHeldPageIcon(id: number): Promise<string> {
  const response = await fetch(heldPageIconAddress(id), { credentials: 'same-origin' });
  if (response.status === 401) {
    noteSessionExpired();
    throw withHttpStatus(new Error(SIGNED_OUT_TEXT), 401);
  }
  if (!response.ok) throw withHttpStatus(new Error(await failedAnswerText(response)), response.status);
  const kind = (response.headers.get('Content-Type') ?? '').split(';')[0].trim().toLowerCase();
  const bytes = new Uint8Array(await response.arrayBuffer());
  if (!HELD_PAGE_ICON_KINDS.includes(kind) || bytes.length === 0) {
    throw new Error("HOPS sent something that isn't a picture for this site's icon. Reload the page and try again.");
  }
  let text = '';
  for (const b of bytes) text += String.fromCharCode(b);
  return `data:${kind};base64,${btoa(text)}`;
}

/**
 * POST /api/discovery/scan/file: Sites from a file's Find sites. A file with addresses starts a check of them (it
 * replaces the latest scan; `scan` is the check, absent only when it couldn't be read back, which `messages` says);
 * a file with none starts nothing (`messages` says why). Refused while a scan or check runs, in the server's words.
 */
export async function uploadFileCheck(text: string): Promise<FileCheckAnswer> {
  // The server reads at most 5 MB: a bigger text is refused here, before it is sent.
  if (new Blob([text]).size > FILE_SITES_MAX_BYTES) throw new Error(FILE_SITES_TOO_BIG);
  const r = (await fetchAPI('/discovery/scan/file', {
    method: 'POST',
    headers: { 'Content-Type': 'text/plain; charset=utf-8' },
    body: text,
  })) as FileCheckAnswer | null;
  if (!r?.upload || typeof r.upload.found !== 'number') throw new Error("HOPS didn't say what it found in the file. Give it the file again.");
  return { ...r, messages: Array.isArray(r.messages) ? r.messages : [] };
}

// ---- Sites from a file (Settings › Discovery › Sites from a file) ----
// Each check looks only at the file given, as a scan of its own kind ("From your file", intensity
// 'file'). No list of addresses is kept between checks, and the file itself is never kept.

/** The most a file (or pasted text) may be: a fixed limit, the server's (api.FileSitesMaxBytes, generated). */
export { FILE_SITES_MAX_BYTES };
/** FILE_SITES_MAX_BYTES in words ("5 MB"): every sentence that names the limit says this. */
export const FILE_SITES_MAX_WORDS = `${FILE_SITES_MAX_BYTES / (1024 * 1024)} MB`;
/** Said when a file is over FILE_SITES_MAX_BYTES (the server's own words). */
export const FILE_SITES_TOO_BIG = `That file is bigger than ${FILE_SITES_MAX_WORDS}, the most HOPS reads. Use a smaller file, or paste only the part with the addresses.`;

/** What one file check said, kept with it (Tasks 126 and 142): what the file held, its counts (absent
 *  until it has ended) and, on a full read, every group's addresses. */
export interface FileCheckNotes {
  upload?: {
    /** Addresses in the file (the ones read and the `notRead` ones). */
    found: number;
    notRead: number;
    nmapOther: number;
    nmapSkipped: number;
    nmapUnreadable: boolean;
    /** The file is shaped like Caddy's JSON config but isn't valid JSON (absent on older checks). */
    caddyUnreadable?: boolean;
    /** The file is shaped like JSON (not Caddy's) but isn't valid JSON (absent on older checks). */
    jsonUnreadable?: boolean;
    /** Addresses a proxy forwards to that are container names or the proxy's own machine (localhost, 127.x, ::1): HOPS can't check them from here. */
    proxyLocal?: number;
    /** Names and forwarded-to addresses past the most HOPS matches in one site, so not matched. */
    proxyNotPaired?: number;
    /** Names in proxy settings forwarded only to addresses HOPS can't use, so not matched (Task 164). */
    proxyNoAddress?: number;
    /** Caddy JSON routes and Traefik settings nested deeper than HOPS reads. */
    proxyTooDeep?: number;
    /** Shaped like an Nginx Proxy Manager export, but not valid JSON (Task 161). */
    npmUnreadable?: boolean;
    /** Caddy's JSON config with no site HOPS can read (Task 161). */
    caddyNoSites?: boolean;
    /** Site names the file's proxy settings forward somewhere (Task 161): above 0, a proxy's settings. */
    proxySites?: number;
    /** Site names that are patterns (sonarr.*, *.example.com), not one site's name (Task 161 fix round). */
    proxyPatterns?: number;
  };
  summary?: FileCheckSummary;
  groups?: Partial<Record<FileGroup, FileGroupList>>;
}

/** The groups an address of the file is in when it isn't a row's own link (the server's FileGroup*). */
export type FileGroup = 'other-path' | 'behind' | 'public' | 'lookup' | 'no-answer' | 'not-page' | 'not-checked' | 'not-read';

/** One group: its count, and at most 500 of its addresses with why. */
export interface FileGroupList {
  total: number;
  items: { address: string; reason?: string }[];
}

/** One check's counts. Every address of the file is counted once:
 *  found == rows + otherPaths + behindProxy + public + lookupFailed + noAnswer + notPage + notChecked + notRead. */
export interface FileCheckSummary {
  scanId: string;
  found: number;
  /** The file's addresses that are a row's own link. */
  rows: number;
  otherPaths: number;
  behindProxy: number;
  public: number;
  lookupFailed: number;
  noAnswer: number;
  notPage: number;
  notChecked: number;
  notRead: number;
  /** Sites found by trying the file's path words (like /grafana): not addresses of the file. */
  pathsFound: number;
  /** Why the check ended early ('' or absent when it finished). */
  stopped?: string;
  /** The groups' addresses couldn't be saved when the check ran: only their counts are left (Task 161). */
  entriesUnsaved?: boolean;
}

/**
 * gateway: the gateway a Light or Thorough scan also checks (Task 116), when one is found, and
 * gatewayKind what it is; gatewayUnknown: this computer's routes couldn't be read.
 */
export async function suggestDiscoveryCIDR(): Promise<{
  /** '' when HOPS found no home network on this computer; cidrProblem then says why (Task 161). */
  cidr: string;
  cidrProblem?: string;
  gateway?: string;
  gatewayKind?: 'router' | 'docker-host';
  gatewayUnknown?: boolean;
}> {
  return fetchAPI('/discovery/suggest-cidr');
}

/**
 * The tile dialog's address lookup (batch T): the server fetches the address once and suggests a
 * name and icon. A failure to reach the address is in the answer (reached: false); a failure of the
 * request itself throws, with the server's reason.
 */
export async function lookupAddress(url: string, iconUrl?: string): Promise<import('./addressLookup').LookupResult> {
  return fetchAPI('/lookup', { method: 'POST', body: JSON.stringify(iconUrl ? { url, iconUrl } : { url }) });
}

/**
 * The icon picker's "From address", step 1: the server fetches the picture at a pasted web address once
 * (the address lookup's fetcher, with its safety rules) and runs an upload's checks on it. Nothing is
 * saved. A refusal throws, saying what happened and what to do next.
 */
export async function previewIconFromAddress(url: string): Promise<{ dataUrl: string; contentType: string; bytes: number }> {
  return fetchAPI('/icons/from-address', { method: 'POST', body: JSON.stringify({ url }) });
}

/**
 * Backgrounds' "From address", step 1 (Preview): the HOPS server fetches the picture once and runs
 * a background upload's checks; nothing is saved.
 */
export async function previewBackgroundFromAddress(url: string): Promise<{ dataUrl: string; contentType: string; bytes: number }> {
  return fetchAPI('/backgrounds/from-address', { method: 'POST', body: JSON.stringify({ url }) });
}

/**
 * One picture HOPS removed because it couldn't copy it in (Task 195), or (Check database) one found at an
 * outside address. `address` never holds a password or key; `key` (Check database only) names it for
 * Remove them.
 */
export interface RemovedPicture {
  address: string;
  /** Why it was removed, in plain words (absent for one Check database found). */
  why?: string;
  /** The kind of why: missing, site-error, not-picture, too-big, unreached, timeout, save, by-check, other. */
  reason?: string;
  picture: 'icon' | 'background';
  iconUses?: IconUse[];
  backgroundUses?: BackgroundUse[];
  /** Where it was used (the new tables' lists): named as it was then, and today's place while it is still there. */
  uses?: RemovedUse[];
  key?: string;
}

/**
 * Where a removed picture was used, named as it was then: the dashboard, and the place on it; `now` is that place
 * today (today's names, the ids Locate and Edit… need), absent once it is deleted.
 */
export interface RemovedUse {
  dashboard?: string;
  place: string;
  now?: UsePlace;
}

/** One pass's record: when, what brought it (upgrade, restore, import of `file`, check), what it did. */
export interface RemovedRecord {
  id: number;
  /** UTC with a Z. */
  at: string;
  event: 'upgrade' | 'restore' | 'import' | 'check';
  file?: string;
  copiedIcons: number;
  copiedBackgrounds: number;
  /** Every one removed: `rows` may hold fewer (the list keeps at most 2,000 a pass). */
  removed: number;
  rows: RemovedPicture[];
  /** What the pass couldn't finish after its write, in plain words (entries of Your backgrounds left). */
  notes?: string[];
  /** Its stored rows can't be read: shown as damaged, still deletable (the others are read as usual). */
  damaged?: boolean;
}

/** GET /api/pictures/removed: every record, newest first. */
export async function getRemovedPictures(): Promise<{ records: RemovedRecord[]; fetchedAt: string }> {
  return fetchAPI('/pictures/removed');
}

/** DELETE /api/pictures/removed/{id}: delete one record (the admin's choice). */
export async function deleteRemovedPictures(id: number): Promise<void> {
  await fetchAPI(`/pictures/removed/${id}`, { method: 'DELETE' });
}

/** POST /api/pictures/outside/remove: Check database's Remove them, for the pictures it listed (by key). */
export async function removeOutsidePictures(keys: string[]): Promise<{ removed: number; builtIn: number; gone: number; recordId: number }> {
  return fetchAPI('/pictures/outside/remove', { method: 'POST', body: JSON.stringify({ keys }) });
}

// ---- Settings › Discovery › Detectors (on the tables since phase 3.7b b12) ----
// A detector is named by its ref ("yours:<id>", or a built-in's key such as "core/plex"), path-escaped in the address.
// Every change takes HOPS's backup first; a backup it couldn't make is said as a warning (sayPictureWarning's toast).

const detectorAddress = (ref: string, sub = '') => `/discovery/detectors/${encodeURIComponent(ref)}${sub ? `/${sub}` : ''}`;

/** GET /api/discovery/detectors: every detector (HOPS's built-ins, your copies of them, yours) and their icons' entries. */
export async function listDetectors(): Promise<DetectorsAnswer> {
  return fetchAPI('/discovery/detectors');
}

/** POST /api/discovery/detectors: Add detector (a detector of yours). */
export async function createDetector(input: DetectorSave): Promise<DetectorSaved> {
  return sayPictureWarning((await fetchAPI('/discovery/detectors', { method: 'POST', body: JSON.stringify(input) })) as DetectorSaved);
}

/** PUT …/{ref}: a detector's Edit… (yours; or a built-in, kept as your copy of it). The save replaces it whole. */
export async function saveDetector(ref: string, input: DetectorSave): Promise<DetectorSaved> {
  return sayPictureWarning((await fetchAPI(detectorAddress(ref), { method: 'PUT', body: JSON.stringify(input) })) as DetectorSaved);
}

/** PATCH …/{ref}: a detector of yours switched on or off. */
export async function switchDetector(ref: string, enabled: boolean): Promise<DetectorChanged> {
  return sayPictureWarning((await fetchAPI(detectorAddress(ref), { method: 'PATCH', body: JSON.stringify({ enabled }) })) as DetectorChanged);
}

/** DELETE …/{ref} of one of yours: deleted, with the results it found in the latest scan. */
export async function deleteDetector(ref: string): Promise<DetectorDeleted> {
  return sayPictureWarning((await fetchAPI(`${detectorAddress(ref)}?withResults=1`, { method: 'DELETE' })) as DetectorDeleted);
}

/** DELETE …/{ref} of a built-in: Reset to built-in (your copy of it is thrown away). */
export async function resetDetector(ref: string): Promise<DetectorChanged> {
  return sayPictureWarning((await fetchAPI(detectorAddress(ref), { method: 'DELETE' })) as DetectorChanged);
}

/** POST …/{ref}/keep: Keep mine, for your copy of a built-in that changed since you changed it. */
export async function keepChangedDetector(ref: string): Promise<DetectorChanged> {
  return sayPictureWarning((await fetchAPI(detectorAddress(ref, 'keep'), { method: 'POST' })) as DetectorChanged);
}

/** POST …/reset-bundled: Reset all to built-in (your detectors are untouched). */
export async function resetAllDetectors(): Promise<DetectorsReset> {
  return sayPictureWarning((await fetchAPI('/discovery/detectors/reset-bundled', { method: 'POST' })) as DetectorsReset);
}

/** One tile whose status check has failed without a break for longer than the set time. */
export interface DeadLink {
  id: string;
  name: string;
  url: string;
  dashboardId: string;
  dashboardPath: string;
  dashboardName: string;
  tabId: string;
  folderIds: string[];
  /** Names from the dashboard down to the tile's folder: dashboard, tab, folders. */
  path: string[];
  failingSince: string;
  lastChecked: string;
  lastError: string;
}

export interface DeadLinksReport {
  checksEnabled: boolean;
  thresholdHours: number;
  /** When failure tracking began ('' if unknown): older failures may be longer than shown. */
  historyStartedAt: string;
  /** Tiles whose status check is on. */
  checkedTiles: number;
  links: DeadLink[];
}

export async function getDeadLinks(): Promise<DeadLinksReport> {
  return fetchAPI('/dead-links');
}

/** One tile the "Check all links now" scan found not answering. */
export interface LinkCheckFailure {
  id: string;
  name: string;
  url: string;
  dashboardId: string;
  dashboardPath: string;
  dashboardName: string;
  tabId: string;
  folderIds: string[];
  /** Names from the dashboard down to the tile's folder: dashboard, tab, folders. */
  path: string[];
  /** The tile badge's words: "Offline: the site didn't answer, as nothing is listening at that address"… */
  reason: string;
  /** Only in an older kept check: the full error. Never shown. */
  detail?: string;
  /** The Reason filter's group, from HOPS: timeout, connect, http4, http5 or other. */
  kind?: 'timeout' | 'connect' | 'http4' | 'http5' | 'other';
  /** An ssh:// address, tested by connecting to its port. */
  ssh: boolean;
  /** Its status check is in effect: it already feeds the dead links history. */
  watched: boolean;
  /** The Disabled level that stops its status checks, if any (turning the tile On alone wouldn't watch it). */
  stoppedBy?: 'global' | 'dashboard' | 'tab' | 'folder' | 'invalid';
  /** Its place in reading order (dashboard, tab, folders), as it is now. */
  order?: number;
  /** A kept check compared with the dashboards now: no tile has this id any more. */
  gone?: boolean;
  /** …the tile is somewhere else now (the location fields say where). */
  moved?: boolean;
  /** …the tile's address now, when it isn't the one tested. */
  nowUrl?: string;
  /** (An Inside HOPS row) the tile no longer opens Inside HOPS. */
  notInside?: boolean;
}

/**
 * The tiles set to open Inside HOPS, from a check: those whose site doesn't let other pages show it, those whose
 * answer couldn't be read (`reason` says why), and how many didn't answer at all (listed with `failed`).
 */
export interface LinkCheckInside {
  checked: number;
  refused: LinkCheckFailure[];
  unknown: LinkCheckFailure[];
  unanswered: number;
}

/** The tiles a scan did not probe, by why. */
export interface LinkCheckNotChecked {
  sshScripts: number;
  notes: number;
  noAddress: number;
  notWeb: number;
  /** Addresses HOPS never contacts (a fixed safety rule: link-local, cloud metadata…). */
  blocked: number;
}

/** A "Check all links now" scan: GET/POST/DELETE /api/dead-links/check-all. */
export interface LinkCheck {
  id: string;
  state: 'running' | 'done' | 'cancelled' | 'abandoned' | 'stopped';
  stopReason?: string;
  /** Link tiles to probe. */
  total: number;
  /** Of total, the ssh:// tiles (tested by connecting to their port). */
  sshTotal: number;
  checked: number;
  answered: number;
  failed: LinkCheckFailure[];
  notChecked: LinkCheckNotChecked;
  startedAt: string;
  finishedAt?: string;
  /** A kept check couldn't be compared with the dashboards now (gone/moved/watched are as of the check). */
  compareError?: string;
  /** The tiles set to open Inside HOPS. */
  insideHops: LinkCheckInside;
}

function linkCheckOf(resp: unknown): LinkCheck {
  const v = resp as LinkCheck | null;
  if (!v || typeof v.id !== 'string' || typeof v.state !== 'string' || !Array.isArray(v.failed) || !v.notChecked ||
    !v.insideHops || !Array.isArray(v.insideHops.refused) || !Array.isArray(v.insideHops.unknown)) {
    throw new Error('the server sent an unreadable answer');
  }
  return v;
}

export async function startLinkCheck(): Promise<LinkCheck> {
  return linkCheckOf(await fetchAPI('/dead-links/check-all', { method: 'POST' }));
}

/** The server's latest check (kept until a new one or a restart), or null: no check since HOPS started. */
export async function getLastLinkCheck(): Promise<LinkCheck | null> {
  const resp = (await fetchAPI('/dead-links/check-all')) as { last?: unknown } | null;
  if (!resp || typeof resp !== 'object' || !('last' in resp)) throw new Error('the server sent an unreadable answer');
  return resp.last === null ? null : linkCheckOf(resp.last);
}

export async function getLinkCheck(id: string): Promise<LinkCheck> {
  return linkCheckOf(await fetchAPI(`/dead-links/check-all?id=${encodeURIComponent(id)}`));
}

export async function cancelLinkCheck(id: string): Promise<LinkCheck> {
  return linkCheckOf(await fetchAPI(`/dead-links/check-all?id=${encodeURIComponent(id)}`, { method: 'DELETE' }));
}

/**
 * Whether a site lets HOPS show it Inside HOPS: opens (as far as HOPS can tell), refuses, or HOPS couldn't check
 * (`reason`, a lower-case clause in plain words).
 */
export interface FrameVerdict {
  state: 'opens' | 'refuses' | 'unknown';
  reason?: string;
}

/** The tile dialog's check (POST /api/frame-check): HOPS asks the site once and reads its answer's headers. */
export async function checkFrame(url: string): Promise<FrameVerdict> {
  const v = (await fetchAPI('/frame-check', { method: 'POST', body: JSON.stringify({ url }) })) as FrameVerdict | null;
  if (!v || (v.state !== 'opens' && v.state !== 'refuses' && v.state !== 'unknown')) throw new Error('the server sent an unreadable answer');
  return v;
}
