// The words for a failed HTTP answer, for every client call: HOPS's own message when it sent one,
// else a plain sentence by status. Never the HTTP status text ("Internal Server Error").
import { IF_IT_KEEPS_HAPPENING } from '#lib/utils/reportWhere.ts';
import { HOPS_UNREACHABLE, isBackendDownStatus } from './errors';

/** The plain refusal for a request HOPS found malformed (a bug in this page, not the user's doing). */
export const REFUSED_AS_INVALID = `HOPS refused that as not valid. Reload the page and try again; ${IF_IT_KEEPS_HAPPENING}.`;
/** The code HOPS puts on a refusal only a bug in a page can cause (writeDevRefusal on the server). */
export const DEVELOPER_REFUSAL_CODE = 'developer_refusal';

/**
 * The plain sentence for an answer body HOPS marked as a developer refusal (its words go to the console and
 * HOPS's log), else null: the one check every reader of a failed answer uses.
 */
export function developerRefusalText(body: unknown, where = ''): string | null {
  if (!body || typeof body !== 'object' || (body as { code?: unknown }).code !== DEVELOPER_REFUSAL_CODE) return null;
  const words = (body as { error?: unknown }).error;
  console.warn(`HOPS refused ${where || 'a request'}: ${typeof words === 'string' ? words : ''}`);
  return REFUSED_AS_INVALID;
}

/** What a page says when a change finds this browser signed out. */
export const SIGNED_OUT_TEXT = "You've been signed out. Reload the page, then sign in again (the gear, top right).";

/**
 * An answer "too big" (413) with no words of HOPS's own. HOPS always says its own limit in words, so this one came from
 * something in between (nginx refuses anything over 1 MB unless told otherwise; Task 6.1, P-4). An answer that couldn't
 * be read (unread) may be either's, so it names both.
 */
export function tooBigText(what: 'that' | 'that file' = 'that', unread = false): string {
  if (unread) {
    return `HOPS, or a reverse proxy between this browser and HOPS, refused ${what} as too big, and this page couldn't read which. HOPS's own limits are in Settings › Global settings › Uploads; a proxy's is in the proxy's own settings.`;
  }
  return `Something between this browser and HOPS, such as a reverse proxy, refused ${what} as too big. HOPS's own limit isn't the cause: raise the size limit in the proxy's own settings (in nginx, client_max_body_size).`;
}

/**
 * What to say for a failed answer that carries no words of HOPS's own (a proxy's page, an empty
 * body): a plain sentence by status, never the HTTP status text. unread: the body was there but couldn't be read.
 */
export function statusFallbackText(status: number, unread = false): string {
  if (status === 403) return 'HOPS refused that. Reload the page (sign in again if asked), then try again.';
  if (status === 404) return "That's no longer on HOPS. Reload the page.";
  if (status === 409) return 'This was changed somewhere else since the page loaded. Reload the page and try again.';
  if (status === 413) return tooBigText('that', unread);
  if (status === 429) return 'HOPS is getting too many requests from this browser. Wait a minute, then try again.';
  if (isBackendDownStatus(status)) return HOPS_UNREACHABLE; // a proxy's page: HOPS's own 503 carries its words
  if (status >= 500) return `HOPS hit a problem. Try again; ${IF_IT_KEEPS_HAPPENING}.`;
  return 'HOPS refused that change. Reload the page and try again.';
}

/**
 * A failed answer's words for a call that reads the response itself (not through fetchAPI): HOPS's
 * own `error` (or `message`) when the body has one, else statusFallbackText. Never statusText.
 */
export async function failedAnswerText(response: Response): Promise<string> {
  let text = '';
  let unread = false;
  try {
    text = await response.text();
  } catch {
    unread = true; // the status's own sentence below is shown instead
  }
  if (text) {
    try {
      const b = JSON.parse(text) as { error?: unknown; message?: unknown; code?: unknown } | null;
      // A refusal only a bug in this page can cause: the plain sentence, never the developer's words.
      const refused = developerRefusalText(b, response.url);
      if (refused) return refused;
      if (b && typeof b.message === 'string' && b.message) return b.message;
      if (b && typeof b.error === 'string' && b.error) return b.error;
    } catch { /* nsf: allow An answer that isn't JSON is a proxy's page, and the status's own sentence below is shown. */ }
  }
  return statusFallbackText(response.status, unread);
}
