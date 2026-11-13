// A new dashboard's URL path, suggested from its name ("Media Room" → /media-room). The server
// still checks every path it is given; this only makes the suggestion one it will accept.

/** First path segments HOPS serves itself. Mirrors reservedDashboardSegments in
 * backend/internal/api/dashboard_handlers.go — keep the two in step. */
export const RESERVED = new Set(['add', 'admin', 'settings', 'api', 'icons', 'backgrounds', 'presets', '_app']);

/** "Media Room!" → "media-room"; accents folded, anything else becomes a single hyphen. */
export function slugify(name: string): string {
	return name
		.normalize('NFKD')
		.replace(/[̀-ͯ]/g, '')
		.toLowerCase()
		.replace(/[^a-z0-9]+/g, '-')
		.replace(/^-+|-+$/g, '')
		.slice(0, 60)
		.replace(/-+$/, '');
}

/** The path to suggest for a new dashboard called `name`, avoiding `taken` paths and reserved
 * segments by adding -2, -3, … (as imports do). A name with no usable letters falls back to a
 * timestamped path. */
export function suggestDashboardPath(name: string, taken: Iterable<string>, now = Date.now()): string {
	const base = slugify(name);
	if (!base) return `/dashboard-${now}`;
	const used = new Set([...taken].map((p) => p.toLowerCase()));
	const free = (p: string) => !used.has(p) && !RESERVED.has(p.slice(1));
	if (free(`/${base}`)) return `/${base}`;
	for (let n = 2; ; n++) {
		if (free(`/${base}-${n}`)) return `/${base}-${n}`;
	}
}

/** The longest dashboard name the server keeps. Mirrors maxDashboardNameRunes (backend/internal/api/dashboard_v3.go). */
export const MAX_DASHBOARD_NAME = 200;

const norm = (p: string) => '/' + p.replace(/^\/+/, '');

/**
 * Why `name` can't be kept as a dashboard's new name, or '' when it can. The Edit dashboard dialog
 * checks before anything is written; the server checks again (its wording is the same).
 */
export function dashboardNameProblem(name: string): string {
	if (!name.trim()) return 'A dashboard name is required';
	if ([...name].length > MAX_DASHBOARD_NAME) return `Dashboard name is longer than ${MAX_DASHBOARD_NAME} characters`;
	return '';
}

/**
 * Why `path` can't be kept as the address of dashboard `selfId`, or '' when it can. `others` are
 * the dashboards it must not clash with. The same rules, in the same words, as the server's
 * (dashboardPathProblem and pathClash in backend/internal/api): keep the two in step. The server
 * checks a path only when it changes, so the dialog does the same.
 */
export function dashboardPathProblem(
	path: string,
	selfId: string,
	others: Iterable<{ id: string; name?: string; path?: string }>
): string {
	if (!path.replace(/^\/+/, '')) return 'A dashboard path is required';
	if (path !== path.trim()) return 'The path starts or ends with whitespace';
	const first = path.replace(/^\/+/, '').split('/')[0].toLowerCase();
	if (RESERVED.has(first)) return `The path "/${first}" is reserved by HOPS (its own page or route), so a dashboard there could not be opened`;
	for (const ch of path) {
		const c = ch.codePointAt(0)!;
		if (ch === '\\') return 'The path contains a backslash ("\\")';
		if (c < 0x20 || c === 0x7f) return 'The path contains a control character';
	}
	for (const d of others) {
		if (d.id !== selfId && d.path && norm(d.path) === norm(path)) {
			return `Path ${path} is already used by the dashboard ${d.name || d.id}`;
		}
	}
	return '';
}
