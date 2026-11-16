// The words for a failed HTTP answer, for every client call: HOPS's own message when it sent one,
// else a plain sentence by status. Never the HTTP status text ("Internal Server Error").

/** What a page says when a change finds this browser signed out. */
export const SIGNED_OUT_TEXT = "You've been signed out. Reload the page, then sign in again (the gear, top right).";

/**
 * What to say for a failed answer that carries no words of HOPS's own (a proxy's page, an empty
 * body): a plain sentence by status, never the HTTP status text.
 */
export function statusFallbackText(status: number): string {
  if (status === 403) return "You don't have permission to do that.";
  if (status === 404) return "That's no longer on HOPS. Reload the page.";
  if (status === 409) return 'This was changed somewhere else since the page loaded. Reload the page and try again.';
  if (status === 413) return 'That upload is too big.';
  if (status === 429) return 'HOPS is getting too many requests from this browser. Wait a minute, then try again.';
  if (status >= 500) return 'HOPS hit a problem. See Settings › Logs for what happened.';
  return 'Something went wrong with that request. Try again.';
}

/**
 * A failed answer's words for a call that reads the response itself (not through fetchAPI): HOPS's
 * own `error` (or `message`) when the body has one, else statusFallbackText. Never statusText.
 */
export async function failedAnswerText(response: Response): Promise<string> {
  let text = '';
  try {
    text = await response.text();
  } catch { /* body unreadable */ }
  if (text) {
    try {
      const b = JSON.parse(text) as { error?: unknown; message?: unknown } | null;
      if (b && typeof b.message === 'string' && b.message) return b.message;
      if (b && typeof b.error === 'string' && b.error) return b.error;
    } catch { /* not JSON: a proxy's page */ }
  }
  return statusFallbackText(response.status);
}
