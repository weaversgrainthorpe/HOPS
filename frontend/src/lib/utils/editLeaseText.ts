import type { EditLeaseError } from './api';
import { formatTimeOrDateTime, isKnownTime } from './dateTime';

/**
 * The server's refusal for a write to a dashboard being edited in another browser (an edit lease,
 * HTTP 409 with `editLease: true`), in its own words, with "since HH:MM" in the Date and time style (the one date module's time shape):
 * the server says it in the HOPS time zone (`sinceText`) and also sends the moment (`since`). A
 * taken-over message's "at HH:MM" is the same moment and is rewritten the same way.
 * Any other body gives ''.
 */
export function leaseRefusalText(body: Record<string, unknown> | null | undefined): string {
	if (!body || body.editLease !== true) return '';
	const text = typeof body.detail === 'string' && body.detail ? body.detail : typeof body.error === 'string' ? body.error : '';
	if (!text) return '';
	const since = typeof body.since === 'string' ? body.since : '';
	const server = typeof body.sinceText === 'string' ? body.sinceText : '';
	if (!isKnownTime(since) || !server) return text;
	// The time when it is today, else the date too (a lease kept since yesterday).
	const local = formatTimeOrDateTime(since);
	// "since HH:MM)" in a refusal, "at HH:MM)" when this browser's edit was taken over.
	return text.replace(`since ${server})`, `since ${local})`).replace(`at ${server})`, `at ${local})`);
}

/** The question before Take over editing, from the refusal's own facts. */
export function takeOverQuestion(e: Pick<EditLeaseError, 'dashboardName' | 'holderLabel' | 'since'> & { sameBrowser?: boolean }): string {
	const name = e.dashboardName || 'This dashboard';
	// Held under this browser's own sign-in (Task 5.A8b, U7): another tab or window of it, or one closed while editing.
	if (e.sameBrowser) {
		const since = e.since ? ` (since ${e.since})` : '';
		return `"${name}" is being edited in another tab or window of this browser${since}. Take over? Changes not saved there stay there: when that tab saves, it is told the dashboard changed and can keep its changes as a new dashboard.`;
	}
	const where = e.holderLabel ? ` (${e.holderLabel}${e.since ? `, since ${e.since}` : ''})` : '';
	return `"${name}" is being edited in another browser${where}. Take over? Changes not saved there stay there: when that browser saves, it is told the dashboard changed and can keep its changes as a new dashboard.`;
}
