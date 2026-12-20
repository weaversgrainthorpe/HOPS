// A new dashboard's URL path, suggested from its name ("Media Room" → /media-room). The server
// still checks every path it is given; this only makes the suggestion one it will accept.

/** First path segments HOPS serves itself. Mirrors reservedDashboardSegments in
 * backend/internal/configdoc/rename.go (ReservedDashboardSegments) — keep the two in step. */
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

/** The longest dashboard name the server keeps (generated from api.MaxDashboardNameRunes). */
import { MAX_DASHBOARD_NAME } from '$lib/generated/limits';
export { MAX_DASHBOARD_NAME };

/**
 * A dashboard's address in its one form: "/" and the address without the slashes at its start or end
 * ("x", "/x", "//x" and "/x/" reach the same dashboard; letter case counts).
 * Twin of the server's configdoc.OneAddressForm; shared cases: backend/internal/api/testdata/dashboard_name_path_rules.json.
 */
export const onePathForm = (p: string) => '/' + String(p ?? '').replace(/^\/+|\/+$/g, '');

/**
 * `p` as an address of one part, each "/" inside it made "-" ("/home/media" → "/home-media"), or `p` itself when it
 * has one part already. Twin of the server's configdoc.OnePartAddress; shared cases:
 * backend/internal/api/testdata/dashboard_name_path_rules.json.
 */
export function onePartPath(p: string): string {
	const inner = p.replace(/^\/+|\/+$/g, '');
	if (!inner.includes('/')) return p;
	return '/' + inner.split('/').filter(Boolean).join('-');
}

/**
 * Why `name` can't be kept as a dashboard's new name, or '' when it can. The Edit dashboard dialog
 * checks before anything is written; the server checks again (its wording contains this one).
 */
export function dashboardNameProblem(name: string): string {
	if (!name.trim()) return 'A dashboard name is required';
	// The part of the server's refusal every path says (store.NameTooLongCore): the dialog is the dashboard's own.
	if ([...name].length > MAX_DASHBOARD_NAME)
		return `Its name is longer than ${MAX_DASHBOARD_NAME} characters, the most HOPS allows; shorten it to ${MAX_DASHBOARD_NAME} characters or fewer`;
	return '';
}

/**
 * Why `path` can't be kept as the address of dashboard `selfId`, or '' when it can. `others` are
 * the dashboards it must not clash with. The same rules, in the same words, as the server's
 * (DashboardAddressProblem in backend/internal/store, pathClash in backend/internal/api). The server
 * checks a path only when it changes, so the dialog does the same. Twin of the server's
 * DashboardAddressProblem and pathClash;
 * shared cases: backend/internal/api/testdata/dashboard_name_path_rules.json.
 */
export function dashboardPathProblem(
	path: string,
	selfId: string,
	others: Iterable<{ id: string; name?: string; path?: string }>
): string {
	if (!path.replace(/^\/+/, '')) return 'Give the dashboard an address, e.g. /home';
	if (path !== path.trim()) return 'Remove the spaces at the start or end of the address';
	const first = path.replace(/^\/+/, '').split('/')[0].toLowerCase();
	if (RESERVED.has(first)) return `/${first} is one of HOPS's own pages, so a dashboard can't use it. Choose another address`;
	for (const ch of path) {
		const c = ch.codePointAt(0)!;
		if (ch === '\\') return 'The address has a backslash ("\\") in it';
		if (c < 0x20 || c === 0x7f) return "The address has a character that can't be used";
	}
	// The dashboard route opens an address of one part only (Task 5.A3c, owner 2026-12-20).
	const one = onePartPath(path);
	if (one !== path) return `The address has a "/" in the middle, so it can't be opened. Use one word, such as ${one}`;
	for (const d of others) {
		if (d.id !== selfId && d.path && onePathForm(d.path) === onePathForm(path)) {
			// Named by its name, never its id; the address in its one form, as the server says it.
			const at = onePathForm(path);
			return d.name?.trim() ? `${at} is already the address of "${d.name}"; choose another` : `${at} is already the address of another dashboard; choose another`;
		}
	}
	return '';
}
