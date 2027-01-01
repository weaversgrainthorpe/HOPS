// Standardized error handling utilities
import { IF_IT_KEEPS_HAPPENING } from '#lib/utils/reportWhere.ts';

/**
 * An answer that means the backend can't be reached, not that it answered: a proxy in front of it
 * says 502/503/504 when it is down.
 */
export function isBackendDownStatus(status: number): boolean {
  return status === 502 || status === 503 || status === 504;
}

/**
 * Logs an error for debugging (only in development)
 */
export function logError(context: string, error: unknown): void {
  if (import.meta.env.DEV) {
    console.error(`[${context}]`, error);
  }
}

/**
 * Logs a warning for debugging (only in development)
 */
export function logWarn(message: string): void {
  if (import.meta.env.DEV) {
    console.warn(message);
  }
}

/**
 * The one sentence for a failure HOPS gave no words for (an empty answer, a dropped connection): every
 * screen uses this, never its own "the request failed" or "HOPS gave no reason".
 */
export const NO_REASON = `HOPS didn't say why. Try again; ${IF_IT_KEEPS_HAPPENING}.`;

/**
 * NO_REASON's first clause alone, for a reason shown in brackets while the page is already trying again
 * (so it never says "Try again" itself).
 */
export const NO_REASON_SHORT = "HOPS didn't say why";

/** HOPS out of reach, as a clause: for a reason in brackets, or one whose own message goes on to say what to do. */
export const UNREACHABLE_SHORT = "HOPS couldn't be reached";
/** The one sentence for a request HOPS never answered (or that a proxy says HOPS is down for): what is wrong, and what to do. */
export const HOPS_UNREACHABLE = `${UNREACHABLE_SHORT}. Check that it's running and your network is up, then try again.`;
/** HOPS answered, but the connection went before all of its answer came. */
export const ANSWER_CUT_OFF = "HOPS's answer was cut off before it all arrived. Try again.";
/** An answer that isn't one this page knows, as a clause (as UNREACHABLE_SHORT is). */
const ANSWER_UNREADABLE_SHORT = "HOPS sent an answer this page can't read";
/** HOPS's answer came whole, but isn't one this page knows (a proxy's page, say). */
export const ANSWER_UNREADABLE = `${ANSWER_UNREADABLE_SHORT}. Reload the page, then try again.`;
/**
 * An upload with no answer. HOPS may refuse a file over the limit before reading it all, and the browser then reports
 * only a dropped connection, so both causes are named.
 */
export const UPLOAD_CUT_OFF = `${UNREACHABLE_SHORT}, or the connection was cut off before the upload finished. Check that HOPS is running and your network is up, then try again. If it stops again, the file may be over the upload limit (Settings › Global settings › Uploads).`;

/** A request HOPS never answered: "can't reach", never "answered, but failed" and never "nothing there". */
export class HopsUnreachableError extends Error {
  constructor() {
    super(HOPS_UNREACHABLE);
    this.name = 'HopsUnreachableError';
  }
}

/**
 * What to throw for a request that got no answer: `say()`, with the browser's own words ("Failed to fetch") in the
 * console only. A request the page itself cancelled (or gave up on, with its own reason) keeps its own error.
 */
export function noAnswer(e: unknown, where: string, signal?: AbortSignal | null, say: () => Error = () => new HopsUnreachableError()): unknown {
  if (signal?.aborted || (e instanceof Error && e.name === 'AbortError')) return e;
  console.warn(`No answer from HOPS (${where}):`, e);
  return say();
}

/** What a page says when a change finds this browser signed out, on its own: the message of the error api.ts throws. */
export const SIGNED_OUT_TEXT = "You've been signed out. Reload the page, then sign in again (the gear, top right).";
/** The same as a reason after a page's own words: the session-ended message beside it (stores/auth.ts) says what to do. */
const SIGNED_OUT_SHORT = 'You were signed out';

/** Whether a failure (the error, or the reason kept from one) is this browser's sign-in having ended: the one check for it. */
export function isSignedOut(e: unknown): boolean {
  const words = e instanceof Error ? e.message : e;
  return words === SIGNED_OUT_TEXT || words === SIGNED_OUT_SHORT || words === `${SIGNED_OUT_SHORT}.`;
}

/** Whether HOPS's reason is a damaged database: reading again doesn't help, and the reason says what does (api's damagedReadText). */
export function isDatabaseDamaged(reason: string | null): boolean {
  return reason?.startsWith("HOPS's database is damaged.") === true;
}

/** Why something failed, from a caught error: its message, or NO_REASON (or `fallback`) when it has none. */
export function errorReason(e: unknown, fallback = NO_REASON): string {
  if (isSignedOut(e)) return `${SIGNED_OUT_SHORT}.`;
  return e instanceof Error && e.message ? e.message : typeof e === 'string' && e ? e : fallback;
}

/** errorReason without its closing full stop, for a reason that more words follow in the same message. */
export function errorReasonInline(e: unknown): string {
  return errorReason(e).trim().replace(/\.+$/, '');
}

/**
 * errorReasonInline for a reason in brackets, or in a message that itself goes on to say what to do: HOPS out of reach,
 * and an answer this page can't read, are then only that clause. Takes a kept reason (configError) as well as the error.
 */
export function errorReasonShort(e: unknown): string {
  if (errorReason(e) === ANSWER_UNREADABLE) return ANSWER_UNREADABLE_SHORT;
  return e instanceof HopsUnreachableError || e === HOPS_UNREACHABLE ? UNREACHABLE_SHORT : errorReasonInline(e);
}

/** The text with a full stop at the end, unless it already ends a sentence. */
export function endSentence(s: string): string {
  const t = s.trim();
  return /[.!?]$/.test(t) ? t : `${t}.`;
}

/** HOPS said yes to a write, but its answer couldn't be read here: it may be done, so it is never called "not saved". */
const maybeDone = (what: string) => `HOPS may have ${what}, but this page couldn't read its answer, so it can't tell.`;
export const MAYBE_SAVED = maybeDone('saved your changes');
export const MAYBE_CREATED = maybeDone('made the dashboard');
export const MAYBE_ADDED = maybeDone('added the tile');

/** The caught error of a dashboard write says HOPS may have done it (MAYBE_SAVED, MAYBE_CREATED). */
export function mayBeDone(e: unknown): boolean {
  return /^HOPS may have /.test(errorReason(e));
}

/** A failed dashboard write, said once: "<what>: <reason>" ("Not deleted: …"), or the reason alone when HOPS may have done it. */
export function writeFailed(what: string, reason: string): string {
  return mayBeDone(reason) ? reason.trim() : `${what}: ${reason.trim()}`;
}

/**
 * A refused or failed save, said once: "Not saved: <reason>", or HOPS's own words alone when they already
 * say it wasn't saved ("Not saved: …", "Couldn't save …"), never "Not saved: Not saved: …".
 */
export function notSaved(reason: string): string {
  const r = reason.trim();
  return /^(not saved\b|couldn't save\b)/i.test(r) ? r : writeFailed('Not saved', r);
}

/**
 * "<lead>: <reason>", or the reason alone when it already says the lead, so a message from HOPS that
 * names what failed isn't said twice ("Couldn't load the icons: Couldn't load the icons").
 */
export function withLead(lead: string, reason: string): string {
  const r = reason.trim();
  return r.toLowerCase().startsWith(lead.toLowerCase()) ? r : `${lead}: ${r}`;
}
