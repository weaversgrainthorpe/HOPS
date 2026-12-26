// Upload limits. The limits are stored in bytes but shown and typed in MB, and
// an upload over a limit is refused with a message that names the limit and the file's size.
// The server enforces the limits too (and words its refusal the same way); checking here first
// means a big file is refused at once instead of being sent and cut off mid-transfer.

import { leaseRefusalText } from './editLeaseText';
import { statusFallbackText, developerRefusalText, tooBigText } from './answerText';
import { formatCount } from './formatCount';

const API_BASE = '/api';

/** One megabyte as HOPS shows it: 1,048,576 bytes (the server's settings.MB, generated). */
export { MB } from '$lib/generated/settings';
import { MB } from '$lib/generated/settings';

export type UploadKind = 'import' | 'background' | 'icon' | 'backup' | 'fileSites';

const LARGEST: Record<UploadKind, string> = {
	import: 'file you can import',
	background: 'background image allowed',
	icon: 'icon file allowed',
	backup: 'backup you can upload',
	fileSites: 'file HOPS reads'
};

/** The setting each kind's limit is (GET /api/upload-limits' field): Sites from a file reads up to Largest import
 *  file (owner 2026-12-12, phase 3.7c c2b). */
const LIMIT_OF: Record<UploadKind, 'import' | 'background' | 'icon' | 'backup'> = {
	import: 'import',
	background: 'background',
	icon: 'icon',
	backup: 'backup',
	fileSites: 'import'
};

/** What to do about a file over its limit, as the server says it (api/upload_limits.go). */
const NEXT_DEFAULT = 'Choose a smaller file, or raise the limit in Settings › Global settings › Uploads.';
const NEXT: Partial<Record<UploadKind, string>> = {
	fileSites: 'Choose a smaller file, paste only the part with the addresses, or raise Largest import file on Settings › Global settings › Uploads.'
};

/** Bytes (as stored) → the MB text shown in the input: up to 2 decimals, no trailing zeros. */
export function bytesToMBText(bytes: string | number): string {
	const n = Number(bytes);
	if (!Number.isFinite(n)) return String(bytes);
	return String(Math.round((n / MB) * 100) / 100);
}

/** Bytes → "1.5 MB", "1,024 MB" for messages (one decimal, whole numbers plain, the one number style), as the server words it. */
export function formatMB(bytes: number): string {
	return `${formatCount(Math.round((bytes / MB) * 10) / 10)} MB`;
}

export type MBParse = { ok: true; bytes: number } | { ok: false; error: string };

/** Parses what the admin typed (MB) into bytes, refusing empty, invalid or out-of-range values. */
export function parseMBInput(text: string | number | null | undefined, bounds: { min?: number; max?: number }): MBParse {
	const min = bounds.min || MB;
	const raw = String(text ?? '').trim();
	const tooSmall: MBParse = { ok: false, error: `Must be at least ${formatMB(min)}` };
	if (!/^\d+(\.\d+)?$|^\.\d+$/.test(raw)) return tooSmall;
	const bytes = Math.round(Number(raw) * MB);
	if (!Number.isFinite(bytes) || bytes < min) return tooSmall;
	if (bounds.max && bytes > bounds.max) return { ok: false, error: `Can be at most ${formatMB(bounds.max)}` };
	return { ok: true, bytes };
}

/** The refusal for a file over its limit; it names both the size and the limit. */
export function uploadTooLargeMessage(kind: UploadKind, size: number, limit: number): string {
	let sizeText = formatMB(size);
	if (sizeText === formatMB(limit)) sizeText = `just over ${formatMB(limit)}`;
	return `This file is ${sizeText}, but the largest ${LARGEST[kind]} is ${formatMB(limit)}. ${NEXT[kind] ?? NEXT_DEFAULT}`;
}

/** The current limit of kind in bytes (GET /api/upload-limits), or undefined when it can't be read: the server,
 *  which enforces the same limits and says so in the same words, then decides. */
export async function uploadLimitOf(kind: UploadKind): Promise<number | undefined> {
	let limit: number | undefined;
	try {
		const res = await fetch(`${API_BASE}/upload-limits`, { credentials: 'same-origin' });
		if (res.ok) {
			const body = (await res.json()) as Partial<Record<string, number>>;
			const value = body[LIMIT_OF[kind]];
			limit = typeof value === 'number' ? value : undefined;
		}
	} catch {
		limit = undefined;
	}
	return limit;
}

/**
 * Checks a file against the current limit before it is sent. Returns the refusal message, or
 * null when the file may be sent. If the limits can't be read, it returns null and the server,
 * which enforces the same limits and says so in the same words, decides.
 */
export async function checkUploadSize(kind: UploadKind, file: Pick<File, 'size'>): Promise<string | null> {
	const limit = await uploadLimitOf(kind);
	if (limit === undefined) return null;
	return file.size > limit ? uploadTooLargeMessage(kind, file.size, limit) : null;
}

/** Reads a failed upload response into a sentence: the server's `error`, never raw JSON. */
export async function uploadErrorMessage(response: Response, fallback: string): Promise<string> {
	let text = '';
	let unread = false;
	try {
		text = await response.text();
	} catch {
		unread = true;
	}
	if (text) {
		try {
			const parsed = JSON.parse(text);
			// Being edited in another browser: the server's words, its moment in the Date and time style.
			const lease = leaseRefusalText(parsed);
			if (lease) return lease;
			const refused = developerRefusalText(parsed, response.url);
			if (refused) return refused;
			if (parsed && typeof parsed.error === 'string' && parsed.error) return parsed.error;
		} catch {
			/* nsf: allow An answer that isn't JSON falls through to the status's own sentence. */
		}
	}
	// HOPS always says its own limit in words, above.
	if (response.status === 413) return tooBigText('that file', unread);
	// Not HOPS's words (a proxy's page, an empty body): a plain sentence, never raw HTML or statusText.
	return `${fallback}: ${statusFallbackText(response.status)}`;
}

/**
 * Sends an upload. The server may refuse an oversize body before reading it (a limit changed since
 * the pre-check, or the limits could not be read), and the browser then reports only a dropped
 * connection; that is named here rather than surfacing a bare "Failed to fetch".
 */
export async function sendUpload(url: string, init: RequestInit): Promise<Response> {
	try {
		return await fetch(url, init);
	} catch (e) {
		const why = e instanceof Error && e.message ? ` (${e.message})` : '';
		throw new Error(
			`The upload was cut off before the server answered${why}. The file may be over the upload limit, or the connection dropped.`
		);
	}
}
