// The data rework's read adapter (phase 3.1; removed in 3.2): the wire answer as today's document.
import { configFromWire, dashboardAnswerFromWire, dashboardToWire } from '$lib/rework/fromWire';
import { READ_FORMAT } from '$lib/generated/wire';
import { statusFallbackText, failedAnswerText, SIGNED_OUT_TEXT, REFUSED_AS_INVALID, DEVELOPER_REFUSAL_CODE, developerRefusalText } from './answerText';
import type { Config, DashboardSettings } from '$lib/types';
import type { LayoutDoc, LayoutDashboard } from '$lib/types/layout';
import type { ImportResult, ImportPreview, ImportChoice } from './importResult';
import { LAYOUT_VERSION } from '$lib/layout/geometry';
import { BACKUP_PROBLEMS, BACKUP_REASONS } from '$lib/generated/lists';
import { FILE_SITES_MAX_BYTES, STATUS_BATCH_MAX } from '$lib/generated/limits';
import { checkUploadSize, uploadErrorMessage, sendUpload } from './uploadLimits';
import { parseLogsResponse, type LogsResponse, type LogLevel, type LineLimit } from '$lib/logs/logView';
import { parseUsageResponse, type IconUsage, type IconUse } from '$lib/icons/iconManage';
import { isUse, parseBackgroundUsage, type BackgroundUsage, type BackgroundUse } from '$lib/backgrounds/backgroundManage';
import { parsePackagedResponse, type PackagedInfo } from '$lib/icons/packagedIcons';
import { parseCheckStatus, type CheckStatus } from './databaseCheck';
import type { DomainCheck } from '$lib/settings/domainLinks';
import { parseComputers, parseInstallInfo, type Computer, type InstallInfo, type ActionsView } from '$lib/helper/computers';
import { KEPT_HEADER, isKept, noteKept } from './swCache';
import { isBackendDownStatus } from './errors';
import { missingAssetsFromHeader, MISSING_ASSETS_HEADER, importWarningFromHeader, IMPORT_WARNING_HEADER, type MissingAsset } from './exportResult';
import { leaseRefusalText } from './editLeaseText';
import { dateStyleValue, formatDuration, formatTimeOrDateTime, isKnownTime, noteServerDateHeader } from './dateTime';
import { formatCount } from '$lib/utils/formatCount';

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
 * the signed-in admin gets 503 unavailable instead, with no words, kind or hint: kind 'unavailable' here.
 */
export class MigrationFailedError extends Error {
  detail: string;
  /**
   * Why: 'convert' (v2 data untouched, pre-v3 backup saved), 'backup' (no backup, nothing converted), 'layout'
   * (pre-release v3 data), 'upgrade' (the start-up upgrade to the new tables, said in `hint`); '' if not said.
   */
  kind: string;
  /** What will help, in the server's words (its backupHint): for 'upgrade', the upgrade's own words. */
  hint: string;
  /** The upgrade's words ask for a report: the page gives where. */
  report: boolean;
  constructor(detail: string, kind = '', hint = '', report = false) {
    super(detail || (kind === 'unavailable' ? UNAVAILABLE_TEXT : "HOPS couldn't update your saved dashboards. See Settings › Logs."));
    this.name = 'MigrationFailedError';
    this.detail = detail;
    this.kind = kind;
    this.hint = hint;
    this.report = report;
  }
}

/** 409 from DELETE /api/icons/{id}: the icon is in use; `usage` lists the places. */
export class IconInUseError extends Error {
  usage: IconUse[];
  constructor(message: string, usage: IconUse[]) {
    super(message);
    this.name = 'IconInUseError';
    this.usage = usage;
  }
}

/** 409 from DELETE /api/backgrounds/{id}: the picture is in use; `usage` lists the places. */
export class BackgroundInUseError extends Error {
  usage: BackgroundUse[];
  constructor(message: string, usage: BackgroundUse[]) {
    super(message);
    this.name = 'BackgroundInUseError';
    this.usage = usage;
  }
}

/**
 * 409 from DELETE /api/icon-categories/{id}, /api/backgrounds/categories/{id} or
 * /api/discovery/categories/{slug}: it still holds icons (pictures, uses); choose where they go. `count` is how many; `iconCount` is the same number.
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
const LAYOUT_VERSION_REFUSED = 'HOPS was updated since this page was loaded, so this change was not saved. Reload the page, then make the change again.';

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
      if (response.status === 409 && Array.isArray(parsedBody?.usage)) {
        throw new IconInUseError(serverMsg || 'This icon is in use.', parsedBody.usage as IconUse[]);
      }
      if (response.status === 409 && typeof parsedBody?.iconCount === 'number') {
        throw new CategoryNotEmptyError(serverMsg || 'This category still has icons.', parsedBody.iconCount);
      }
      if (response.status === 409 && typeof parsedBody?.useCount === 'number') {
        throw new CategoryNotEmptyError(serverMsg || 'This category is in use.', parsedBody.useCount);
      }
      if (response.status === 409 && typeof parsedBody?.pictureCount === 'number') {
        throw new CategoryNotEmptyError(serverMsg || 'This category still has backgrounds.', parsedBody.pictureCount);
      }
      if (response.status === 503 && parsedBody?.error === 'migration_failed') {
        throw new MigrationFailedError(typeof parsedBody.detail === 'string' ? parsedBody.detail : '', typeof parsedBody.kind === 'string' ? parsedBody.kind : '',
          typeof parsedBody.backupHint === 'string' ? parsedBody.backupHint : '', parsedBody.report === true);
      }
      if (response.status === 503 && parsedBody?.error === 'unavailable') {
        throw new MigrationFailedError('', 'unavailable');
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
  const resp = fromWireKeepingMark(opts.timeoutMs ? await fetchWithin('/config', opts.timeoutMs) : await fetchAPI('/config'), configFromWire);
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
  const resp = fromWireKeepingMark(await fetchWithin(`/config?dashboard=${encodeURIComponent(dashboard)}`, LIGHT_READ_TIMEOUT_MS), configFromWire);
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
): Promise<{ dashboard: LayoutDashboard; revision: number; configRevision: string; signedOutView?: true }> {
  const resp = fromWireKeepingMark(await fetchWithin(`/config/dashboard/${encodeURIComponent(id)}`, LIGHT_READ_TIMEOUT_MS), dashboardAnswerFromWire);
  const d = resp?.dashboard;
  if (!d || typeof d !== 'object' || d.id !== id || !Array.isArray(d.tabs) || d.partial === true ||
      typeof resp.revision !== 'number' || typeof resp.configRevision !== 'string' || !resp.configRevision) {
    throw new Error("HOPS sent dashboards this page can't read. Reload the page; if it keeps happening, HOPS may be mid-update — wait a minute and reload.");
  }
  const answer = {
    dashboard: d as LayoutDashboard,
    revision: resp.revision,
    configRevision: resp.configRevision,
    // The signed-out view of this dashboard: the store marks itself so, and is reloaded before editing.
    ...(resp.signedOutView === true ? { signedOutView: true as const } : {})
  };
  return isKept(resp) ? noteKept(answer) : answer;
}

/**
 * The wire answer as today's (the data rework's read adapter, removed in 3.2), keeping its mark when it came
 * from a kept copy: the mark is beside the answer, so the new object must carry it, or a kept copy would show
 * as fresh (R3).
 */
function fromWireKeepingMark(raw: any, adapt: (resp: any) => any): any {
  const resp = adapt(raw);
  if (resp !== raw && isKept(raw)) noteKept(resp);
  return resp;
}

/** The schema-3 document both config reads share (dashboards, layout version, notices). */
function readConfigDocument(resp: any, what: string): Config {
  if (!resp || typeof resp !== 'object' || resp.schemaVersion !== 3 || !Array.isArray(resp.dashboards)) {
    throw new Error("HOPS sent dashboards this page can't read. Reload the page; if it keeps happening, HOPS may be mid-update — wait a minute and reload.");
  }
  const out: Config = { schemaVersion: 3, dashboards: resp.dashboards };
  // The layout version is passed through as sent: the editor refuses to save into a
  // document at another version, so it must never be dropped (or invented) here.
  if (resp.layoutVersion !== undefined) out.layoutVersion = resp.layoutVersion;
  if (typeof resp.signedOutButtons === 'boolean') out.signedOutButtons = resp.signedOutButtons;
  const style = dateStyleValue(resp.dateStyle);
  if (style) out.dateStyle = style;
  // HOPS sends only the choices it offers (a stored value it doesn't offer is replaced by the default
  // and shown on Global settings), so another value means a page from another version: logged.
  else if (resp.dateStyle !== undefined) console.error(`${what}: unknown dateStyle`, resp.dateStyle);
  // The HOPS time zone, as sent: lib/utils/dateTime.ts checks this browser can show it (setHopsTimeZone).
  if (typeof resp.timeZone === 'string' && resp.timeZone) out.timeZone = resp.timeZone;
  else if (resp.timeZone !== undefined) console.error(`${what}: unknown timeZone`, resp.timeZone);
  if (resp.signedOutView === true) out.signedOutView = true;
  if (resp.allAdminOnly === true) out.allAdminOnly = true;
  // Only the owner's internal builds send it: the party themes then come in order (stores/easterEggs.ts).
  if (resp.partyCycle === true) out.partyCycle = true;
  if (Array.isArray(resp.migrationNotices)) out.migrationNotices = resp.migrationNotices;
  if (resp.notices !== undefined) {
    // A notice this build cannot read is dropped from the list but counted, so the banner
    // says so; it never fails the whole load (the dashboards still show).
    const list: unknown[] = Array.isArray(resp.notices) ? resp.notices : [resp.notices];
    const good = list.filter(
      (n): n is { id: string; text: string } =>
        !!n && typeof (n as { id?: unknown }).id === 'string' && typeof (n as { text?: unknown }).text === 'string'
    );
    out.notices = good.map((n) => {
      const raw = n as { level?: unknown; sticky?: unknown; at?: unknown; atText?: unknown; link?: { href?: unknown; label?: unknown } };
      return {
        id: n.id,
        text: n.text,
        // 'error' is a failure shown red (a damaged database, Task 169); any other level is information.
        ...(raw.level === 'warning' || raw.level === 'error' ? { level: raw.level } : {}),
        ...(raw.sticky === true ? { sticky: true } : {}),
        ...(typeof raw.at === 'string' && typeof raw.atText === 'string' ? { at: raw.at, atText: raw.atText } : {}),
        // The settings page the notice can be acted on from (the banner draws only /settings/ links).
        ...(typeof raw.link?.href === 'string' && typeof raw.link?.label === 'string' ? { link: { href: raw.link.href, label: raw.link.label } } : {})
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
    throw new LoginError('unknown', 'Sign-in failed: HOPS hit a problem. Try again; if it keeps failing, see the log on the computer running HOPS (Linux: journalctl -u hops; Docker: docker logs hops).');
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
  layout?: LayoutDoc;
}

function freshOf(resp: { layout?: unknown } | null | undefined): FreshLayout {
  // The dashboards as the server holds them now, in the wire form, read as today's document (the data rework's
  // adapter, removed in 3.2b).
  const l = configFromWire(resp?.layout) as LayoutDoc | undefined;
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

/** How HOPS's save answer starts its list of what the save left out (decision 4; backend droppedWords). */
const LEFT_OUT_LEAD = 'Saved. HOPS left out settings that other choices hide, so they no longer apply: ';

/**
 * Revision-checked save of one dashboard (an edit session's draft): PUT /api/dashboards/{id} with
 * `{format, dashboard, revision}`, the dashboard in the new wire form (design §4.1), turned from this page's
 * shape by the data rework's adapter (removed in 3.2b). A 409 surfaces as ConflictError and a 503 as
 * MigrationFailedError (fetchAPI); a 400 carries the server's message. The response's fresh layout is returned
 * when present; a response without one is passed on without it so the caller can mark the held layout stale
 * rather than trust it. `warning` says what the save left out (settings other choices hide) and any backup
 * not taken first.
 *
 * `opts.settings`: changes to the dashboard's own settings (absent key = unchanged, null = reset to
 * inherit), saved in the SAME write (the editor's draft holds them), inside the dashboard sent.
 */
export async function saveDashboardV3(
  id: string,
  dashboard: LayoutDashboard,
  revision: number,
  opts: { settings?: SettingsChanges; leaseToken?: string } = {}
): Promise<{ revision: number; warning?: string } & FreshLayout> {
  // Never an index entry or anything else without its content: it would replace the real one.
  if (dashboard?.partial === true || !Array.isArray(dashboard?.tabs)) {
    throw new Error('Not saved: this is not the whole dashboard. Reload the page, then make your change again.');
  }
  // Never a dashboard from the signed-out view: it leaves out settings the save would erase.
  if (dashboard?.signedOutView === true) {
    throw new Error(
      'Not saved: this page holds the signed-out view of your dashboards, which leaves out some tile settings. Reload the page while signed in, then make your change again.'
    );
  }
  // What the wire form can't hold is left out here and said with the server's own words (a WireSaveError,
  // thrown before anything is sent, says which picture this page can't name yet).
  const wire = dashboardToWire(dashboard as unknown as Record<string, unknown>, opts.settings);
  const resp = await fetchAPI(`/dashboards/${encodeURIComponent(id)}`, {
    method: 'PUT',
    // The edit session's own save carries its lease token (the server refuses anyone else's).
    headers: leaseHeaders(opts.leaseToken),
    // format: the wire form this page sends. The server refuses another, so a page loaded before HOPS
    // was updated can never store an old form.
    body: JSON.stringify({ format: READ_FORMAT, dashboard: wire.dashboard, revision }),
  });
  if (!resp || typeof resp.revision !== 'number') {
    throw new Error("HOPS didn't confirm the save. Reload the page to check your change is there.");
  }
  // What this page left out joins HOPS's own list of what the save left out: one sentence, one wording.
  let warning = typeof resp.warning === 'string' ? resp.warning : '';
  if (wire.dropped.length) {
    const mine = wire.dropped.join('; ');
    warning = warning.startsWith(LEFT_OUT_LEAD)
      ? `${LEFT_OUT_LEAD}${mine}; ${warning.slice(LEFT_OUT_LEAD.length)}`
      : `${LEFT_OUT_LEAD}${mine}.${warning ? ` ${warning}` : ''}`;
  }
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
  // layoutVersion: see saveDashboardV3.
  const resp = await fetchAPI('/dashboards/transfer', {
    method: 'POST',
    headers: leaseHeaders(leaseToken),
    body: JSON.stringify({ ...body, layoutVersion: LAYOUT_VERSION }),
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
  dashboard: LayoutDashboard;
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
    // layoutVersion: see saveDashboardV3.
    body: JSON.stringify({ source: req.source, target: req.target, ...(req.kind ? { kind: req.kind } : {}), layoutVersion: LAYOUT_VERSION }),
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

/** Changes to a dashboard's own settings: absent key = unchanged, null = reset to inherit. */
export type SettingsChanges = Partial<Record<keyof DashboardSettings, string | number | boolean | null>>;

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

// Icon API calls

export interface IconCategory {
  id: string;
  name: string;
  icon: string;
  order: number;
  isPreset: boolean;
  createdAt: string;
}

export interface Icon {
  id: string;
  name: string;
  icon: string;
  categoryId: string;
  color?: string;
  imageUrl?: string;
  isPreset: boolean;
  createdAt: string;
}

export async function getIconCategories(): Promise<IconCategory[]> {
  return fetchAPI('/icon-categories');
}

export async function getIcons(categoryId?: string): Promise<Icon[]> {
  const query = categoryId ? `?category=${categoryId}` : '';
  return fetchAPI(`/icons${query}`);
}

export async function updateIcon(id: string, icon: Partial<Omit<Icon, 'id' | 'isPreset' | 'createdAt'>>): Promise<void> {
  await fetchAPI(`/icons/${encodeURIComponent(id)}`, {
    method: 'PUT',
    body: JSON.stringify(icon),
  });
}

/**
 * DELETE /api/icons/{id}. An icon in use is refused with IconInUseError (listing the places)
 * unless `force` is set — only after the user has seen that list and confirmed.
 */
export async function deleteIcon(id: string, opts: { force?: boolean } = {}): Promise<void> {
  await fetchAPI(`/icons/${encodeURIComponent(id)}${opts.force ? '?force=1' : ''}`, {
    method: 'DELETE',
  });
}

/** GET /api/icons/usage (admin): where each uploaded icon is used. A failure throws. */
export async function getIconUsage(): Promise<IconUsage> {
  return parseUsageResponse(await fetchAPI('/icons/usage'));
}

/** What ships with HOPS (admin): the Dashboard Icons files and the preset library's size. */
export async function getPackagedIcons(): Promise<PackagedInfo> {
  return parsePackagedResponse(await fetchAPI('/icons/packaged'));
}

/**
 * Uploads an image and registers it as the user's icon in one step (POST /api/icons/upload with
 * a categoryId): the server never keeps a file it could not register. Refuses an oversize file
 * before sending it.
 */
export async function uploadIcon(file: File, opts: { categoryId: string; name?: string }): Promise<{ id: string; url: string; name: string; categoryId: string }> {
  const refusal = await checkUploadSize('icon', file);
  if (refusal) throw new Error(refusal);
  const formData = new FormData();
  formData.append('categoryId', opts.categoryId);
  if (opts.name) formData.append('name', opts.name);
  formData.append('file', file);
  const response = await sendUpload(`${API_BASE}/icons/upload`, {
    method: 'POST',
    credentials: 'same-origin',
    headers: withCSRFHeader({}, 'POST'),
    body: formData,
  });
  if (!response.ok) {
    throw new Error(await uploadErrorMessage(response, "Couldn't upload the file"));
  }
  return response.json();
}

export async function createIconCategory(category: Omit<IconCategory, 'isPreset' | 'createdAt'>): Promise<void> {
  await fetchAPI('/icon-categories', {
    method: 'POST',
    body: JSON.stringify(category),
  });
}

export async function updateIconCategory(id: string, category: Partial<Omit<IconCategory, 'id' | 'isPreset' | 'createdAt'>>): Promise<void> {
  await fetchAPI(`/icon-categories/${encodeURIComponent(id)}`, {
    method: 'PUT',
    body: JSON.stringify(category),
  });
}

/**
 * DELETE /api/icon-categories/{id}. A category with icons is refused (CategoryNotEmptyError)
 * unless `moveTo` names the category they go to. Icons are never deleted with it.
 */
export async function deleteIconCategory(id: string, opts: { moveTo?: string } = {}): Promise<void> {
  const q = opts.moveTo ? `?moveTo=${encodeURIComponent(opts.moveTo)}` : '';
  await fetchAPI(`/icon-categories/${encodeURIComponent(id)}${q}`, {
    method: 'DELETE',
  });
}

// Background API calls

export interface BackgroundImage {
  id: string;
  name: string;
  url: string;
  category: string;
  source: 'preset' | 'uploaded';
}

export interface BackgroundCategory {
  id: string;
  name: string;
  icon: string;
}

export interface BackgroundsResponse {
  categories: BackgroundCategory[];
  images: BackgroundImage[];
}

export async function getBackgrounds(): Promise<BackgroundsResponse> {
  return fetchAPI('/backgrounds');
}

export async function uploadBackground(file: File, category: string): Promise<BackgroundImage> {
  const refusal = await checkUploadSize('background', file);
  if (refusal) throw new Error(refusal);
  const formData = new FormData();
  formData.append('file', file);
  formData.append('category', category);

  const response = await sendUpload(`${API_BASE}/backgrounds`, {
    method: 'POST',
    credentials: 'same-origin',
    headers: withCSRFHeader({}, 'POST'),
    body: formData,
  });

  if (!response.ok) {
    throw new Error(await uploadErrorMessage(response, "Couldn't upload the file"));
  }

  return response.json();
}

/**
 * DELETE /api/backgrounds/{id}, as deleteIcon: a picture in use is refused with
 * BackgroundInUseError (listing the places) unless `force` is set — only after the user has seen
 * that list and confirmed. When where it is used can't be read, the server refuses (an error).
 */
export async function deleteBackground(id: string, opts: { force?: boolean } = {}): Promise<void> {
  try {
    await fetchAPI(`/backgrounds/${encodeURIComponent(id)}${opts.force ? '?force=1' : ''}`, {
      method: 'DELETE',
    });
  } catch (e) {
    if (e instanceof IconInUseError) {
      // Read as the usage read is: an answer that doesn't name its places is said, never drawn half.
      const uses: unknown[] = e.usage;
      if (!uses.every(isUse)) throw new Error("HOPS couldn't read where this background is used, so it was not deleted.");
      throw new BackgroundInUseError(e.message, uses);
    }
    throw e;
  }
}

/** PUT /api/backgrounds/{id}: a picture's name and category (Settings › Backgrounds' Edit…). */
export async function updateBackground(id: string, change: { name?: string; category?: string }): Promise<void> {
  await fetchAPI(`/backgrounds/${encodeURIComponent(id)}`, {
    method: 'PUT',
    body: JSON.stringify(change),
  });
}

/**
 * GET /api/backgrounds/usage (admin): where each picture is used, and each upload's file size. An
 * unreadable answer throws; it is never read as "not used".
 */
export async function getBackgroundUsage(): Promise<BackgroundUsage> {
  return parseBackgroundUsage(await fetchAPI('/backgrounds/usage'));
}

/**
 * POST /api/backgrounds/categories: the category as stored. Its id may differ from the one sent (the
 * server picks a new one when that is taken), so use the answer's.
 */
export async function createBackgroundCategory(category: Partial<BackgroundCategory> & { name: string }): Promise<BackgroundCategory> {
  return fetchAPI('/backgrounds/categories', {
    method: 'POST',
    body: JSON.stringify(category),
  });
}

/** PUT /api/backgrounds/categories/{id}: rename one of your own background categories. */
export async function updateBackgroundCategory(id: string, change: { name?: string; icon?: string }): Promise<void> {
  await fetchAPI(`/backgrounds/categories/${encodeURIComponent(id)}`, {
    method: 'PUT',
    body: JSON.stringify(change),
  });
}

/**
 * DELETE /api/backgrounds/categories/{id}. A category with pictures is refused (CategoryNotEmptyError)
 * unless `moveTo` names the category they go to. Pictures are never deleted with it.
 */
export async function deleteBackgroundCategory(id: string, opts: { moveTo?: string } = {}): Promise<void> {
  const q = opts.moveTo ? `?moveTo=${encodeURIComponent(opts.moveTo)}` : '';
  await fetchAPI(`/backgrounds/categories/${encodeURIComponent(id)}${q}`, {
    method: 'DELETE',
  });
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

export interface BackupInfo {
  name: string;
  path: string;
  size: number;
  createdAt: string;
  /** What made it: the reason in its name ("startup", "manual", "uploaded"…; "" when HOPS doesn't know). Words: backupKindWords. */
  kind?: string;
  /** Pinned (Task 187): kept until you delete it, and not counted towards Number of backups kept. */
  pinned?: boolean;
  /** Check database (or the check right after it was made) found it damaged: it can't be restored or downloaded. */
  damaged?: boolean;
  /** HOPS couldn't read its pin, so it keeps it as pinned (never deleted by HOPS); the row says so (Task 187 review F10). */
  pinUnreadable?: boolean;
  /** Made while HOPS couldn't check its database file, so it may hold the same damage (Task 169). */
  unchecked?: boolean;
}

/** Number of backups kept (Settings › Global settings › Backups) as the server applies it (Task 172). */
export interface BackupRetention {
  /** How many backups that aren't pinned HOPS keeps (pinned ones don't count, Task 187). */
  count: number;
  /** The saved number couldn't be read, so `count` is the default (said on the page). */
  unreadable?: boolean;
  /** The automatic clean-ups wait until this moment (UTC, the day after the upgrade to one number). */
  cleanupWaitUntil?: string;
}

/**
 * How the backups stand against Number of backups kept after "Add a backup from a file" (Task 174):
 * HOPS's own count after the add, with the planner Clean up now uses.
 */
export interface BackupCount {
  /** Every backup, of every kind. */
  total: number;
  /** Number of backups kept. */
  number: number;
  /** How many of them are pinned (never deleted by HOPS, and not counted). */
  keptUntilDeleted: number;
  /** How many of the oldest automatic backups the next clean-up deletes. */
  nextCleanupDeletes: number;
  /** HOPS's database is damaged, so no clean-up deletes anything. */
  held?: boolean;
  /** The first clean-up after the upgrade waits until this moment (UTC, with a Z). */
  firstCleanupFrom?: string;
}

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

/** One backup "Clean up now" would delete, and why. */
export interface CleanupDeletion {
  name: string;
  createdAt: string;
  size: number;
  reason: string;
}

/** A backup failure the admin must see (GET /api/backups `problems`); stays until fixed. */
export interface BackupProblem {
  kind: (typeof BACKUP_PROBLEMS)[keyof typeof BACKUP_PROBLEMS] | string;
  trigger?: string;
  at: string;
  reason: string;
  /** How many (the database check's problems; the backups there are, for over-number). */
  count?: number;
  /** The database check couldn't check the file itself (not only HOPS's data or the links). */
  fileUnchecked?: boolean;
}

/** Deleted images kept because older backups still refer to them. */
export interface AtticUsage {
  files: number;
  bytes: number;
}

export interface BackupList {
  backups: BackupInfo[];
  problems: BackupProblem[];
  retention?: BackupRetention;
  /** A restore is staged but not yet applied (HOPS hasn't restarted). */
  pendingRestore?: boolean;
  /** The start-up backup is still being made (an empty list is not "no backups"). */
  startupPending?: boolean;
  /** When that backup began (RFC 3339), so one that never finishes is said with its start. */
  startupPendingSince?: string;
  /** It has taken longer than it should (HOPS says so, by its own clock: tenet 13). */
  startupPendingLate?: boolean;
  /** How HOPS runs (container, systemd service), for the ways to restart it by hand. */
  runtime?: { container?: boolean; os?: string; systemdUnit?: string; systemdUser?: boolean };
  attic?: AtticUsage;
  /** The attic couldn't be read (never shown as empty). */
  atticError?: string;
  /** Deleted image versions that couldn't be matched to a name (after the attic index was rebuilt). */
  atticUnknown?: number;
  /** The unknown images couldn't be counted (never shown as none). */
  atticUnknownError?: string;
  /** Copies of a damaged database kept aside before a restore (Task 169): never hidden. */
  damagedCopies?: DamagedCopy[];
  /** They couldn't be looked for (never shown as none). */
  damagedCopiesError?: string;
  /** How many backups Clean up now would delete now (Task 187); absent when HOPS couldn't tell. */
  cleanupDeletes?: number;
}

/** A damaged database kept aside before a restore or a factory reset, in HOPS's data folder. */
export interface DamagedCopy {
  name: string;
  size: number;
  createdAt: string;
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

export async function listBackups(): Promise<BackupList> {
  const resp = await fetchAPI('/backups');
  if (!resp || !Array.isArray(resp.backups)) {
    throw new Error("HOPS sent a backup list this page can't read. Reload the page.");
  }
  return {
    backups: resp.backups,
    problems: Array.isArray(resp.problems) ? resp.problems : [],
    ...(resp.retention && typeof resp.retention.count === 'number'
      ? {
          retention: {
            count: resp.retention.count,
            ...(resp.retention.unreadable === true ? { unreadable: true } : {}),
            ...(typeof resp.retention.cleanupWaitUntil === 'string' && resp.retention.cleanupWaitUntil ? { cleanupWaitUntil: resp.retention.cleanupWaitUntil } : {})
          }
        }
      : {}),
    ...(resp.pendingRestore === true ? { pendingRestore: true } : {}),
    // How many backups Clean up now would delete (Task 187): absent when HOPS couldn't tell (the button then shows).
    ...(typeof resp.cleanupDeletes === 'number' ? { cleanupDeletes: resp.cleanupDeletes } : {}),
    ...(resp.startupPending === true ? { startupPending: true } : {}),
    ...(typeof resp.startupPendingSince === 'string' && resp.startupPendingSince ? { startupPendingSince: resp.startupPendingSince } : {}),
    ...(resp.startupPendingLate === true ? { startupPendingLate: true } : {}),
    ...(resp.runtime && typeof resp.runtime === 'object'
      ? {
          runtime: {
            container: resp.runtime.container === true,
            ...(typeof resp.runtime.os === 'string' && resp.runtime.os ? { os: resp.runtime.os } : {}),
            ...(typeof resp.runtime.systemdUnit === 'string' && resp.runtime.systemdUnit ? { systemdUnit: resp.runtime.systemdUnit } : {}),
            ...(resp.runtime.systemdUser === true ? { systemdUser: true } : {})
          }
        }
      : {}),
    ...(resp.attic && typeof resp.attic.files === 'number' && typeof resp.attic.bytes === 'number' ? { attic: resp.attic } : {}),
    ...(typeof resp.atticError === 'string' && resp.atticError ? { atticError: resp.atticError } : {}),
    ...(typeof resp.atticUnknown === 'number' && resp.atticUnknown > 0 ? { atticUnknown: resp.atticUnknown } : {}),
    ...(typeof resp.atticUnknownError === 'string' && resp.atticUnknownError ? { atticUnknownError: resp.atticUnknownError } : {}),
    ...damagedCopiesOf(resp)
  };
}

/** The damaged copies of a backup list; one this page can't read is said, never dropped. */
function damagedCopiesOf(resp: Record<string, unknown>): { damagedCopies?: DamagedCopy[]; damagedCopiesError?: string } {
  if (typeof resp.damagedCopiesError === 'string' && resp.damagedCopiesError) return { damagedCopiesError: resp.damagedCopiesError };
  if (resp.damagedCopies === undefined) return {};
  const ok = (c: unknown): c is DamagedCopy =>
    !!c && typeof (c as DamagedCopy).name === 'string' && typeof (c as DamagedCopy).createdAt === 'string' && typeof (c as DamagedCopy).size === 'number';
  if (!Array.isArray(resp.damagedCopies) || !resp.damagedCopies.every(ok)) {
    return { damagedCopiesError: "HOPS sent a list of damaged copies this page can't read. Reload the page." };
  }
  return { damagedCopies: resp.damagedCopies };
}

/** One deleted image version that couldn't be matched to a name. */
export interface UnknownImage {
  id: string;
  kind: string;
  size: number;
  modifiedAt: string;
}

/** What "Clean up unknown images" would delete, and why HOPS keeps them by itself (nothing is deleted). */
export async function previewUnknownCleanup(): Promise<{ items: UnknownImage[]; warnings: string[] }> {
  const resp = await fetchAPI('/backups/attic-unknown');
  if (!resp || !Array.isArray(resp.items) || !Array.isArray(resp.warnings)) {
    throw new Error("HOPS sent a preview this page can't read. Reload the page.");
  }
  return { items: resp.items, warnings: resp.warnings };
}

/** Delete the confirmed unknown images; a partial failure is thrown with the server's reason. */
export async function confirmUnknownCleanup(ids: string[]): Promise<string[]> {
  const resp = await fetchAPI('/backups/attic-unknown', { method: 'POST', body: JSON.stringify({ ids }) });
  if (!resp || !Array.isArray(resp.deleted)) throw new Error("HOPS didn't confirm what was deleted. Reload the page to check.");
  if (typeof resp.error === 'string' && resp.error) throw new Error(`${resp.error} (${formatCount(resp.deleted.length)} deleted)`);
  return resp.deleted;
}

/** Which images a backup's download will include, and which it refers to but can't be found. */
export async function checkBackupImages(name: string): Promise<{ included: string[]; missing: string[]; ambiguous: string[] }> {
  const resp = await fetchAPI(`/backups/${encodeURIComponent(name)}?images=1`);
  if (!resp || !Array.isArray(resp.included) || !Array.isArray(resp.missing)) {
    throw new Error("HOPS sent an image check this page can't read. Reload the page.");
  }
  return { included: resp.included, missing: resp.missing, ambiguous: Array.isArray(resp.ambiguous) ? resp.ambiguous : [] };
}

/** Discard a staged restore that hasn't been applied yet (nothing is restored). */
export async function discardPendingRestore(): Promise<void> {
  await fetchAPI('/backups/pending-restore', { method: 'DELETE' });
}

/** Where a backup downloads from (GET, admin session cookie): one .zip with the database and its images. */
export function backupDownloadUrl(name: string): string {
  return `${API_BASE}/backups/${encodeURIComponent(name)}`;
}

/** What "Clean up now" would delete, and why (nothing is deleted). */
/** A picture you deleted that HOPS kept for a backup, and that goes with the backups Clean up now deletes (Task 187). */
export interface FreedPicture {
  kind: 'icons' | 'backgrounds' | string;
  /** The names it had (usually one; none when HOPS can't tell). */
  names: string[];
  size: number;
}

/** What Clean up now would delete: the backups, and the pictures you deleted that go with them. */
export interface CleanupPreview {
  deletions: CleanupDeletion[];
  /** null when HOPS couldn't work them out (picturesError says why): never shown as none. */
  pictures: FreedPicture[] | null;
  picturesError?: string;
}

export async function previewBackupCleanup(): Promise<CleanupPreview> {
  const resp = await fetchAPI('/backups/cleanup');
  if (!resp || !Array.isArray(resp.deletions)) throw new Error("HOPS sent a cleanup preview this page can't read. Reload the page.");
  const pictures = Array.isArray(resp.pictures)
    ? (resp.pictures as unknown[]).filter((p): p is FreedPicture => !!p && typeof p === 'object' && typeof (p as FreedPicture).kind === 'string' && Array.isArray((p as FreedPicture).names) && typeof (p as FreedPicture).size === 'number')
    : null;
  return {
    deletions: resp.deletions,
    pictures,
    ...(pictures === null ? { picturesError: typeof resp.picturesError === 'string' && resp.picturesError ? resp.picturesError : "HOPS didn't say which pictures you deleted go with these backups" } : {})
  };
}

/**
 * Delete the confirmed backups (the server deletes only those its rules still delete). A partial
 * failure is thrown with the server's reason, never reported as done.
 */
export async function confirmBackupCleanup(names: string[]): Promise<string[]> {
  const resp = await fetchAPI('/backups/cleanup', { method: 'POST', body: JSON.stringify({ names }) });
  if (!resp || !Array.isArray(resp.deleted)) throw new Error("HOPS didn't confirm what was deleted. Reload the page to check.");
  if (typeof resp.error === 'string' && resp.error) {
    throw new Error(`${resp.error} (${formatCount(resp.deleted.length)} deleted)`);
  }
  return resp.deleted;
}

/** The archive name a backup downloads as ("…_manual.db" or "…_manual.db.gz" → "…_manual.zip"). */
export function backupArchiveName(name: string): string {
  return name.replace(/\.db(\.gz)?$/, '.zip');
}

/**
 * Add a backup from a file (Settings › Backups): a HOPS backup archive (.zip) or a legacy plain
 * database (.db, with a `warning` that it has no images). Stored as a new "…_uploaded" backup, never
 * restored automatically. Refused before sending when over its size limit. `count` is HOPS's count
 * after the add (null: it couldn't count, Task 174).
 */
export async function uploadBackup(file: File): Promise<{ name: string; message: string; warning?: string; count: BackupCount | null }> {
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
    throw new Error(await uploadErrorMessage(response, "Couldn't upload the file"));
  }
  const resp = await response.json();
  if (!resp || typeof resp.name !== 'string') throw new Error("HOPS didn't confirm the upload. Reload the page to check it's there.");
  return {
    name: resp.name,
    message: typeof resp.message === 'string' ? resp.message : 'Backup uploaded',
    ...(typeof resp.warning === 'string' && resp.warning ? { warning: resp.warning } : {}),
    count: parseBackupCount(resp.count)
  };
}

export async function createBackup(reason?: string): Promise<{ success: boolean; path: string; message: string; unchecked?: boolean }> {
  return fetchAPI('/backups', {
    method: 'POST',
    body: JSON.stringify({ reason: reason || BACKUP_REASONS.manual }),
  });
}

/**
 * Restore a backup: HOPS stages it and restarts to apply it. `bootId` is the start before that restart.
 * `password` is the new admin password (Task 187): a backup never holds one, so the restored HOPS takes it.
 */
export async function restoreBackup(backupName: string, password: string): Promise<{ success: boolean; message: string; restarting?: boolean; bootId?: string }> {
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

export async function deleteBackup(backupName: string): Promise<void> {
  await fetchAPI(`/backups/${encodeURIComponent(backupName)}`, {
    method: 'DELETE',
  });
}

// Admin settings — runtime-configurable values backed by the app_settings
// table. The list is authoritative on the backend: each entry includes its
// type ("int", "bool", "log_level", "cidr_list", "duration_seconds", ...), default,
// min/max/enum bounds, and a restartRequired flag for the UI to display.

export interface SettingDef {
  key: string;
  type: string;
  value: string;
  default: string;
  restartRequired: boolean;
  description: string;
  min?: number;
  max?: number;
  enum?: string[];
  /** 0 means off: shown as a tick box that turns it on (set by the server's registry, never guessed from min). */
  zeroOff?: boolean;
  /** The out-of-range value that was stored, when the server clamped it on load. */
  adjustedFrom?: string;
  /** For a setting that applies after a restart: the value the running server uses (read when it started). */
  inUse?: string;
  /** The saved value differs from the one in use: it applies when HOPS restarts. From the server, so it survives a reload. */
  pendingRestart?: boolean;
  /** The time zone (type time_zone): every zone it may be set to. */
  zones?: string[];
  /** The time zone: nothing is saved, so the zone in use (value) was taken from the computer HOPS runs on. */
  fromComputer?: boolean;
  /** The time zone: the computer's zone couldn't be read (value and default are then UTC). */
  computerUnread?: boolean;
  /** The time zone: HOPS uses UTC without anyone having chosen it; Save confirms it. */
  confirmZone?: boolean;
}

/** What the running server actually uses, beside the settings. */
export interface SettingsRuntime {
  /** HOPS runs in a Docker/Podman container: the port mapping decides its port and where it listens. */
  container?: boolean;
  /** The port and Listen on choice HOPS listens on now. */
  port?: number;
  listen?: string;
  /** HOPS was started with --host: it decides where HOPS listens, whatever Listen on says. */
  hostOverride?: string;
  /** The saved port couldn't be used at start: HOPS went back to the last one that worked (said in fallbackText). */
  fallback?: { wantedPort: number; wantedListen: string; usingPort: number; usingListen: string; reason: string };
  fallbackText?: string;
  /** The systemd service HOPS runs as ("hops-test"): the restart commands name it. Absent when it isn't one. */
  systemdUnit?: string;
  /** systemdUnit is a per-user service (systemctl --user). */
  systemdUser?: boolean;
  /** The server's operating system ("linux", "windows", "darwin"): only its restart commands are shown. */
  os?: string;
}

export async function listSettings(): Promise<{ settings: SettingDef[]; runtime?: SettingsRuntime }> {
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

export async function updateSetting(key: string, value: string | number): Promise<void> {
  // Coerce to string at the boundary. Svelte's `bind:value` on
  // <input type="number"> writes a JS number (or null) into the bound
  // store regardless of TypeScript annotations, so without this guard
  // numeric settings serialise as {"value":28} (JSON number) and the
  // server's `Value string` decoder rejects them with "Invalid JSON body".
  // String(null) becomes "null" which fails server-side validation with
  // a real "not an integer" message instead of the cryptic decode error.
  await fetchAPI(`/settings/${encodeURIComponent(key)}`, {
    method: 'PUT',
    body: JSON.stringify({ value: String(value) }),
  });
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

/**
 * A discovery category, from GET /api/discovery/categories: the one list (built-in ones, locked, then
 * your own), read from the server everywhere a category is picked or shown. There is no copy of it
 * here. `uses` counts what is in it: detectors, scan results in every scan
 * (what a delete moves) and in the latest scan.
 */
export interface DiscoveryCategoryInfo {
  slug: string;
  name: string;
  icon: string;
  builtin: boolean;
  createdAt?: string;
  uses: { detectors: number; results: number; latestResults: number };
}

export interface DiscoveryCategoryList {
  categories: DiscoveryCategoryInfo[];
  /** Set when the uses couldn't be counted: the list is good, the counts are unknown (never 0). */
  usesError?: string;
}

/** GET /api/discovery/categories (admin). */
export async function getDiscoveryCategories(): Promise<DiscoveryCategoryList> {
  const r = (await fetchAPI('/discovery/categories')) as DiscoveryCategoryList | null;
  if (!r || !Array.isArray(r.categories)) throw new Error('HOPS sent no category list');
  return r;
}

/** POST /api/discovery/categories: add one of your own, with a name and an icon. */
export async function createDiscoveryCategory(c: { name: string; icon?: string }): Promise<DiscoveryCategoryInfo> {
  return fetchAPI('/discovery/categories', { method: 'POST', body: JSON.stringify(c) });
}

/** PATCH /api/discovery/categories/{slug}: rename one of your own and/or change its icon. */
export async function updateDiscoveryCategory(slug: string, change: { name?: string; icon?: string }): Promise<DiscoveryCategoryInfo> {
  return fetchAPI(`/discovery/categories/${encodeURIComponent(slug)}`, { method: 'PATCH', body: JSON.stringify(change) });
}

/**
 * DELETE /api/discovery/categories/{slug}. One in use is refused (CategoryNotEmptyError, with how
 * many uses) unless `moveTo` names where its detectors and scan results go.
 */
export async function deleteDiscoveryCategory(slug: string, opts: { moveTo?: string } = {}): Promise<void> {
  const q = opts.moveTo ? `?moveTo=${encodeURIComponent(opts.moveTo)}` : '';
  await fetchAPI(`/discovery/categories/${encodeURIComponent(slug)}${q}`, { method: 'DELETE' });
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

export interface DiscoveryScanChanges { new: number; changed: number; gone: number; baselineId: string; }

export async function listScans(): Promise<{
  scans: DiscoveryScan[];
  changes?: Record<string, DiscoveryScanChanges>;
  changesErrors?: Record<string, string>;
  /** HOPS couldn't mark the scans a restart interrupted (so one may look running when it isn't). */
  startProblem?: string;
}> {
  return fetchAPI('/discovery/scans');
}

export type DiffState = 'new' | 'changed' | 'unchanged';
export interface DiffScanRef { id: string; createdAt: string; cidr: string; state: string; label?: string; }
export interface DiffGone {
  host: string; hostname?: string; port: number; detectorId: string;
  suggestedName: string; suggestedUrl: string; address?: string; wasPromoted: boolean;
}
export interface ScanDiff {
  scanId: string;
  comparable: boolean;
  reason?: 'first' | 'unfinished';
  baseline: DiffScanRef | null;
  ignored: DiffScanRef[];
  states: Record<string, DiffState>;
  previous: Record<string, { detectorId: string; suggestedName: string }>;
  gone: DiffGone[];
  counts: { new: number; changed: number; unchanged: number; gone: number };
}

export async function getScanDiff(id: string): Promise<ScanDiff> {
  return fetchAPI(`/discovery/scans/${encodeURIComponent(id)}/diff`);
}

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

/** POST /api/discovery/file-sites's answer: what the file held, and the check it started (if any). */
export interface FileSitesUpload {
  /** Addresses found in the file (`notRead` of them past a limit). */
  found: number;
  /** nmap open ports that aren't web pages (counted, not checked). */
  nmapOther: number;
  /** Addresses past the most HOPS reads from one file. */
  notRead: number;
  /** nmap hosts with open ports but no usable address. */
  nmapSkipped: number;
  /** The file looked like nmap results but couldn't be read as them. */
  nmapUnreadable: boolean;
  /** The file is shaped like Caddy's JSON config but isn't valid JSON. */
  caddyUnreadable?: boolean;
  /** The file is shaped like JSON (not Caddy's) but isn't valid JSON. */
  jsonUnreadable?: boolean;
  /** What the proxy settings held that HOPS couldn't use (the check's own counts, FileCheckNotes.upload). */
  proxyLocal?: number;
  proxyNotPaired?: number;
  proxyNoAddress?: number;
  proxyTooDeep?: number;
  /** Task 161: an Nginx Proxy Manager export that isn't valid JSON; Caddy's JSON config with no site;
   *  the site names the proxy settings forward. */
  npmUnreadable?: boolean;
  caddyNoSites?: boolean;
  proxySites?: number;
  proxyPatterns?: number;
  /** The check started for them, or null (nothing found, or a scan is running: nothing is kept). */
  scanId: string | null;
  scanBusy: boolean;
  /** Plain sentences to show as they are. */
  messages: string[];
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

/** Sends a file's text (or pasted text): a check of its addresses starts straight away. */
export async function uploadFileSites(text: string): Promise<FileSitesUpload> {
  // The server reads at most 5 MB: a bigger text is refused here, before it is sent.
  if (new Blob([text]).size > FILE_SITES_MAX_BYTES) throw new Error(FILE_SITES_TOO_BIG);
  const r = (await fetchAPI('/discovery/file-sites', {
    method: 'POST',
    headers: { 'Content-Type': 'text/plain; charset=utf-8' },
    body: text,
  })) as FileSitesUpload | null;
  if (!r || typeof r.found !== 'number') throw new Error("HOPS didn't say what it found in the file. Give it the file again.");
  return { ...r, messages: Array.isArray(r.messages) ? r.messages : [] };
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
 * Saves a page's own icon (the lookup's candidate, a data: address) into the icon library when a tile is
 * made with it (Settings › Icons › Discovered; the same picture twice is one icon) and returns
 * its library address.
 */
export async function saveFoundIcon(dataUrl: string, name: string): Promise<{ url: string; created: boolean }> {
  return fetchAPI('/icons/found', { method: 'POST', body: JSON.stringify({ dataUrl, name }) });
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
 * "From address", step 2 (Add): saves the previewed picture into the icon library, in `category`
 * (Uploads when none; HOPS always sends Uploads, Task 95; the same picture twice is one icon,
 * `created` false) and returns the library icon.
 */
export async function addIconFromAddress(dataUrl: string, name: string, category?: string): Promise<{ id: string; url: string; name: string; created: boolean }> {
  return fetchAPI('/icons/from-address', { method: 'POST', body: JSON.stringify({ dataUrl, name, ...(category ? { category } : {}) }) });
}

/**
 * Backgrounds' "From address", step 1 (Preview): the HOPS server fetches the picture once and runs
 * a background upload's checks; nothing is saved.
 */
export async function previewBackgroundFromAddress(url: string): Promise<{ dataUrl: string; contentType: string; bytes: number }> {
  return fetchAPI('/backgrounds/from-address', { method: 'POST', body: JSON.stringify({ url }) });
}

/**
 * Backgrounds' "From address", step 2 (Add): copies the previewed picture into Your backgrounds in
 * `category` (the same picture twice is one background, `created` false).
 */
export async function addBackgroundFromAddress(dataUrl: string, name: string, category: string): Promise<{ id: string; url: string; name: string; category: string; created: boolean }> {
  return fetchAPI('/backgrounds/from-address', { method: 'POST', body: JSON.stringify({ dataUrl, name, category }) });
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
  key?: string;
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

// ---- Phase 4: admin-defined detectors ----

export interface DiscoveryDetector {
  id: string;
  name: string;
  icon: string;
  category: string;
  /** Set when its category no longer exists: it shows as Other with this note. */
  categoryNote?: string;
  description: string;
  ports: number[];
  paths: string[];
  urlPath: string;
  bodyContains: string[];
  titleContains: string[];
  headerKeys: string[];
  /**
   * Server-set: a detector of yours with nothing to match any more (it only had site icons, which are
   * no longer used). Scans skip it; it can be turned off or deleted, and turning it on needs a rule.
   */
  /** The built-in also recognises its app on any other port, by a mark only its own page has; a customised copy keeps it (Task 110). Server-set. */
  anyPort?: boolean;
  nothingToMatch?: boolean;
  // Regexp (RE2, case-insensitive) rules and HTTPS certificate rules.
  bodyPatterns: string[];
  titlePatterns: string[];
  // "name: regexp" entries.
  headerPatterns: string[];
  certNames: string[];
  certPatterns: string[];
  confidence: 'high' | 'medium';
  enabled: boolean;
  source: 'bundled' | 'user';
  // True for bundled rows whose fields reflect a saved override (the
  // admin customized this detector). UI shows a "modified" badge and
  // a Reset button. Always false for `user` rows.
  overridden?: boolean;
  // True when this override was saved against an older built-in that has
  // since changed. Stays set until Keep mine or Reset to built-in.
  updatedSinceCustomised?: boolean;
  // The current built-in definition, sent with overrides for Compare.
  builtin?: DiscoveryDetector;
  createdAt?: string;
  updatedAt?: string;
}

export interface DiscoveryDetectorInput {
  name: string;
  icon?: string;
  category?: string;
  description?: string;
  ports: number[];
  paths?: string[];
  urlPath?: string;
  bodyContains?: string[];
  titleContains?: string[];
  headerKeys?: string[];
  bodyPatterns?: string[];
  titlePatterns?: string[];
  headerPatterns?: string[];
  certNames?: string[];
  certPatterns?: string[];
  confidence?: 'high' | 'medium';
  enabled?: boolean;
}

// A stored detector row the server could not read, listed so it is never
// silently dropped from scans.
export interface DetectorProblem {
  id: string;
  /** Its name, when that much of the row could be read. */
  name?: string;
  reason: string;
}

export async function listDetectors(): Promise<{ detectors: DiscoveryDetector[]; problems?: DetectorProblem[] }> {
  return fetchAPI('/discovery/detectors');
}

export async function createDetector(input: DiscoveryDetectorInput): Promise<DiscoveryDetector> {
  return fetchAPI('/discovery/detectors', {
    method: 'POST',
    body: JSON.stringify(input),
  });
}

export async function updateDetector(
  id: string,
  input: DiscoveryDetectorInput
): Promise<DiscoveryDetector> {
  return fetchAPI(`/discovery/detectors/${encodeURIComponent(id)}`, {
    method: 'PATCH',
    body: JSON.stringify(input),
  });
}

export async function deleteDetector(id: string): Promise<void> {
  await fetchAPI(`/discovery/detectors/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

// keepOverride acknowledges a changed built-in and keeps my customised copy
// (clears the "updated in this version" flag).
export async function keepOverride(id: string): Promise<void> {
  await fetchAPI(`/discovery/detectors/${encodeURIComponent(id)}/keep`, { method: 'POST' });
}

// resetAllOverrides removes every customization of a bundled detector,
// restoring the shipped defaults on the next scan. Returns the number
// of overrides removed. User-defined detectors are untouched.
export async function resetAllOverrides(): Promise<{ resetCount: number }> {
  return fetchAPI('/discovery/detectors/reset-bundled', { method: 'POST' });
}

export interface DetectionSummaryEntry {
  detectorId: string;
  count: number;
  distinctHosts: number;
  lastSeen: string;
}

/**
 * An address a scan or file check found answering but didn't list, because its answer isn't a web
 * page a person can open (backend discovery.LeftOut, Task 114). `reason` is HOPS's plain sentence.
 */
export interface DiscoveryLeftOut {
  id: string;
  scanId: string;
  host: string;
  hostname?: string;
  port: number;
  url?: string;
  reason: string;
  createdAt: string;
  /** Set on rows from this computer's gateway, as on results (Task 116). */
  gatewayNote?: string;
}

/** What a scan did with this computer's gateway, usually the router (Task 116). */
export interface DiscoveryGateway {
  address?: string;
  name?: string;
  kind?: 'router' | 'docker-host';
  state: 'checked' | 'stopped' | 'out-of-time' | 'not-found' | 'excluded' | 'not-checked' | 'skipped';
  inRange: boolean;
  answered: number[];
  /** What Diagnostics says, in plain words. */
  lines: string[];
  note?: string;
}

/** A machine a scan ran out of time on, or whose ports stopped answering (Task 119). */
export interface DiscoverySlowHost {
  host: string;
  hostname?: string;
  outOfTime: boolean;
  beforePorts: boolean;
  stoppedPorts: number[];
  /** What Diagnostics says, in plain words; the first names the machine. */
  lines: string[];
}

// getDiagnostics returns the deduplicated list of HTTP services across
// every past scan that no specific detector matched (promotion
// candidates) plus a summary of how many results each detector has
// produced across all scans (helps the admin see which detectors are
// active even when nothing is unidentified), and the addresses scans left
// out because they answered without a web page (Task 114): those of the
// scan given, else of the newest scan.
export async function getDiagnostics(scanId?: string): Promise<{
  unidentified: DiscoveryResult[];
  /** Absent when it couldn't be read: summaryError then says why (never shown as "no scans"). */
  summary?: DetectionSummaryEntry[];
  summaryError?: string;
  /** One scan's addresses left out, one per address, port and path; absent when unreadable: leftOutError says why. */
  leftOut?: DiscoveryLeftOut[];
  /** The scan they are from (absent when there is no scan yet). */
  leftOutScan?: DiscoveryScan;
  leftOutError?: string;
  /** What that scan did with this computer's gateway; absent for a file check or a scan from before 3.2. */
  gateway?: DiscoveryGateway;
  /** Why the gateway's record couldn't be read. */
  gatewayError?: string;
  /** Why a network scan has no gateway record, in plain words (Task 161): an older scan, not yet, stopped
   *  first, or a save that failed. */
  gatewayMissing?: string;
  /** That scan's machines it ran out of time on, or whose ports stopped answering; absent when unreadable. */
  slowHosts?: DiscoverySlowHost[];
  /** Why they couldn't be read (never shown as "none"). */
  slowHostsError?: string;
}> {
  return fetchAPI(`/discovery/diagnostics${scanId ? `?scan=${encodeURIComponent(scanId)}` : ''}`);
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
  /** The tile badge's words: "Offline: nothing answered at this address (connection refused)"… */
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
}

function linkCheckOf(resp: unknown): LinkCheck {
  const v = resp as LinkCheck | null;
  if (!v || typeof v.id !== 'string' || typeof v.state !== 'string' || !Array.isArray(v.failed) || !v.notChecked) {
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
