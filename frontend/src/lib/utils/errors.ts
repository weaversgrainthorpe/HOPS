// Standardized error handling utilities
import { IF_IT_KEEPS_HAPPENING } from '$lib/utils/reportWhere';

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

/** Why something failed, from a caught error: its message, or NO_REASON (or `fallback`) when it has none. */
export function errorReason(e: unknown, fallback = NO_REASON): string {
  return e instanceof Error && e.message ? e.message : typeof e === 'string' && e ? e : fallback;
}

/** errorReason without its closing full stop, for a reason that more words follow in the same message. */
export function errorReasonInline(e: unknown): string {
  return errorReason(e).trim().replace(/\.+$/, '');
}

/** The text with a full stop at the end, unless it already ends a sentence. */
export function endSentence(s: string): string {
  const t = s.trim();
  return /[.!?]$/.test(t) ? t : `${t}.`;
}

/**
 * A refused or failed save, said once: "Not saved: <reason>", or HOPS's own words alone when they already
 * say it wasn't saved ("Not saved: …", "Couldn't save …"), never "Not saved: Not saved: …".
 */
export function notSaved(reason: string): string {
  const r = reason.trim();
  return /^(not saved\b|couldn't save\b)/i.test(r) ? r : `Not saved: ${r}`;
}

/**
 * "<lead>: <reason>", or the reason alone when it already says the lead, so a message from HOPS that
 * names what failed isn't said twice ("Couldn't load the icons: Couldn't load the icons").
 */
export function withLead(lead: string, reason: string): string {
  const r = reason.trim();
  return r.toLowerCase().startsWith(lead.toLowerCase()) ? r : `${lead}: ${r}`;
}
