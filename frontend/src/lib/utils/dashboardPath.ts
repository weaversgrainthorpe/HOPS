// A new dashboard's address, suggested from its name ("Media Room" → /media-room) by the same rule the server uses
// when it makes one. The server still checks every address it is given.
import { ADDRESS_LETTER_FOLDS, ADDRESS_FROM_NAME_MAX_CHARS } from '$lib/generated/addresses';

/** First path segments HOPS serves itself. Mirrors reservedDashboardSegments in
 * backend/internal/configdoc/rename.go (ReservedDashboardSegments) — keep the two in step. */
export const RESERVED = new Set(['add', 'admin', 'settings', 'api', 'icons', 'backgrounds', 'presets', '_app']);

/** Each accented letter of the one table (generated from configdoc.AddressLetterFolds), by letter. */
const FOLDS = new Map<string, string>(
	Object.entries(ADDRESS_LETTER_FOLDS).flatMap(([to, letters]) => [...letters].map((ch) => [ch, to] as [string, string]))
);

/**
 * The address HOPS makes from a new dashboard's name ("Media Room!" → "/media-room", "Café" → "/cafe"): plain
 * letters in lower case and digits; an accented Latin letter as the generated table spells it; an accent typed apart
 * from its letter left out; every run of anything else one "-", none at either end; at most
 * ADDRESS_FROM_NAME_MAX_CHARS characters, a "-" the cut leaves at the end dropped; "/dashboard" when nothing is left.
 * It doesn't move one of HOPS's own pages: suggestDashboardPath numbers those, as the server's clash rule does.
 * Twin of the server's configdoc.AddressFromName; shared cases:
 * backend/internal/configdoc/testdata/address_from_name_cases.json.
 */
export function addressFromName(name: string): string {
	let out = '';
	let dash = false; // a "-" is owed before the next letter (never at the start)
	for (const ch of name) {
		const c = ch.codePointAt(0)!;
		let s: string;
		if ((ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9')) s = ch;
		else if (ch >= 'A' && ch <= 'Z') s = ch.toLowerCase();
		else if (c >= 0x300 && c <= 0x36f) continue; // an accent typed apart from its letter: the letter is kept as it is
		else s = FOLDS.get(ch) ?? '';
		if (!s) {
			dash = out.length > 0;
			continue;
		}
		if (dash) {
			out += '-';
			dash = false;
		}
		out += s;
	}
	if (out.length > ADDRESS_FROM_NAME_MAX_CHARS) out = out.slice(0, ADDRESS_FROM_NAME_MAX_CHARS).replace(/-+$/, '');
	return '/' + (out || 'dashboard');
}

/** The path to suggest for a new dashboard called `name` (addressFromName), avoiding `taken` paths and HOPS's own
 * pages by adding -2, -3, … A taken address is compared case-exact, in its one form, as released 3.1.0 and the save
 * compare it (owner, 2026-12-17: beside /Lab a new /lab is free; beside /lab the next is /lab-2).
 * Twin of the server's clash rule (sampleplace's FreeAddress); shared cases:
 * backend/internal/configdoc/testdata/address_from_name_cases.json. */
export function suggestDashboardPath(name: string, taken: Iterable<string>): string {
	const base = addressFromName(name);
	const used = new Set([...taken].map((p) => onePathForm(p.trim())));
	const free = (p: string) => !used.has(p) && !RESERVED.has(p.slice(1));
	if (free(base)) return base;
	for (let n = 2; ; n++) {
		if (free(`${base}-${n}`)) return `${base}-${n}`;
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
