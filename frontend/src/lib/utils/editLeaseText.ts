import type { EditLeaseError } from './api';

/**
 * The server's refusal for a write to a dashboard being edited in another browser (an edit lease,
 * HTTP 409 with `editLease: true`), in its own words, with "since HH:MM" in this browser's time:
 * the server says it in ITS local time (`sinceText`) and also sends the moment (`since`). A
 * taken-over message's "at HH:MM" is the same moment and is rewritten the same way.
 * Any other body gives ''.
 */
export function leaseRefusalText(body: Record<string, unknown> | null | undefined): string {
	if (!body || body.editLease !== true) return '';
	const text = typeof body.detail === 'string' && body.detail ? body.detail : typeof body.error === 'string' ? body.error : '';
	if (!text) return '';
	const at = typeof body.since === 'string' ? new Date(body.since) : null;
	const server = typeof body.sinceText === 'string' ? body.sinceText : '';
	if (!at || Number.isNaN(at.getTime()) || !server) return text;
	const local = `${String(at.getHours()).padStart(2, '0')}:${String(at.getMinutes()).padStart(2, '0')}`;
	// "since HH:MM)" in a refusal, "at HH:MM)" when this browser's edit was taken over.
	return text.replace(`since ${server})`, `since ${local})`).replace(`at ${server})`, `at ${local})`);
}

/** The question before Take over editing, from the refusal's own facts. */
export function takeOverQuestion(e: Pick<EditLeaseError, 'dashboardName' | 'holderLabel' | 'since'>): string {
	const name = e.dashboardName || 'This dashboard';
	const where = e.holderLabel ? ` (${e.holderLabel}${e.since ? `, since ${e.since}` : ''})` : '';
	return `"${name}" is being edited in another browser${where}. Take over? Changes not saved there stay there: when that browser saves, it is told the dashboard changed and can keep its changes as a new dashboard.`;
}
