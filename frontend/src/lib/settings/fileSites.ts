// Settings › Discovery › Sites from a file (Task 142: only this file): the words for what HOPS found in
// a file, and where every address of it went. Every number says what it counts; nothing is left out
// because it is 0 when 0 is itself the news (an upload that found nothing).
import { formatCount } from '$lib/utils/formatCount';
import type { FileCheckNotes, FileGroup, FileGroupList, FileSitesUpload } from '$lib/utils/api';

/** "1 address" / "12 addresses". */
export function addresses(n: number): string {
	return `${formatCount(n)} ${n === 1 ? 'address' : 'addresses'}`;
}

/** The lines said after an upload that started no check, in order: what was found, then why. */
export function uploadLines(u: FileSitesUpload): string[] {
	const out: string[] = [];
	if (u.found > 0) out.push(`Found ${addresses(u.found)} in the file.`);
	// The server's own sentences: nothing found, a scan running.
	out.push(...u.messages);
	return out;
}

/** True when an upload's answer is news to be careful about (nothing found, nothing checked). */
export function uploadNeedsCare(u: FileSitesUpload): boolean {
	return u.found === 0 || u.scanBusy || u.nmapUnreadable || !!u.caddyUnreadable || !!u.jsonUnreadable;
}

/** A "From your file" scan (a check of the addresses in one file, not a network scan). */
export const isFileScan = (s: { intensity?: string } | null | undefined): boolean => s?.intensity === 'file';

/** What a scan's Addresses show: "From your file" for a file check, else its range. */
export function scanAddresses(s: { intensity?: string; cidr: string }): string {
	return isFileScan(s) ? 'From your file' : s.cidr;
}

/** A row of a file check (its raw fingerprint says source "file"). */
export function isFileRow(r: { detectorId: string; rawFingerprint?: Record<string, unknown> }): boolean {
	return r.detectorId === 'file/site' || r.rawFingerprint?.source === 'file';
}

/** The full address of the file a row was checked from (with its path), else its tile address. */
export function fileRowAddress(r: { suggestedUrl: string; rawFingerprint?: Record<string, unknown> }): string {
	const a = r.rawFingerprint?.address;
	return typeof a === 'string' && a ? a : r.suggestedUrl;
}

/** The job's noun: a "From your file" scan is a **check** (of the addresses in a file), anything
 *  else a **scan** (of a network range). One word for one thing on every screen (consistency audit 3
 *  CA3-01). */
export function jobNoun(s: { intensity?: string } | null | undefined): 'check' | 'scan' {
	return isFileScan(s) ? 'check' : 'scan';
}

/** A network scan's kind in words, as New scan names it (never the raw passive / light / full). */
export const SCAN_KIND: Record<string, string> = {
	passive: 'Listen-only scan',
	light: 'Light scan',
	full: 'Thorough scan'
};

/**
 * The words beside a running job's ProgressBar (rulebook 52). A network scan: the count, then the
 * server's phase. A file check counts one thing at a time, each from 0 (`progressOf`, from the server):
 * the names it looks up, then the addresses it checks. Its count is said on its own, so it is always
 * true ("Checked 3 of 12 addresses", never a sum of two kinds of step).
 */
export function progressText(
	s: { intensity?: string; cidr: string; progressDone: number; progressTotal: number },
	phase = '',
	progressOf = ''
): string {
	if (isFileScan(s)) {
		if (progressOf === 'names' && s.progressTotal > 0)
			return `Looking up names to see which are yours: ${formatCount(s.progressDone)} of ${formatCount(s.progressTotal)}.`;
		if (progressOf === 'addresses' && s.progressTotal > 0)
			return `Checked ${formatCount(s.progressDone)} of ${addresses(s.progressTotal)}.`;
		return phase || 'Starting the check…';
	}
	const count =
		s.progressTotal <= 0 ? 'Starting the scan…' : `Scanned ${formatCount(s.progressDone)} of ${addresses(s.progressTotal)} in ${s.cidr}.`;
	return phase ? `${count} ${phase}` : count;
}

/** Why Delete is off for a scan or a check that hasn't finished (Task 119: HOPS refuses to delete it,
 *  since it is still writing its results); '' once it has finished. The list and the results page say
 *  the same. */
export function deleteWhyNot(s: { intensity?: string; state: string } | null | undefined): string {
	if (!s || (s.state !== 'running' && s.state !== 'pending')) return '';
	return `Cancel the ${jobNoun(s)} first, then delete it.`;
}

/** The toast after Cancel (Task 119): "Cancelled" only when a running job was stopped; otherwise the
 *  server's words for what happened (it had already finished, or HOPS had stopped working on it). */
export function cancelToast(
	outcome: { result?: string; message?: string } | null | undefined,
	noun: 'check' | 'scan'
): { kind: 'success' | 'info'; text: string } {
	if (outcome?.result === 'finished' || outcome?.result === 'stopped')
		return { kind: 'info', text: outcome.message || `The ${noun} had already stopped.` };
	return { kind: 'success', text: `Cancelled the ${noun}` };
}

/** The question before deleting a scan or a check (Discovery's list and the results page ask the same).
 *  `when`: its start, as the page shows times. */
export function deleteScanQuestion(s: { intensity?: string; cidr: string; label?: string }, when: string) {
	const file = isFileScan(s);
	const label = s.label?.trim();
	return {
		title: file ? `Delete the check from ${when}?` : label ? `Delete "${label}"?` : `Delete the scan of ${s.cidr}?`,
		message: file
			? "Its results, and the list of where each address of your file went, go with it. This can't be undone."
			: "Its results go with it. This can't be undone.",
		confirmText: 'Delete',
		confirmStyle: 'danger' as const
	};
}


// ---- A file check's results page (Tasks 126 and 142): what the file held, and where every address of
// it went, in groups that add up to the number found.

/** The rows of a file check offer their site's other paths in the address box. */
export function rowPaths(r: { rawFingerprint?: Record<string, unknown> }): string[] {
	const p = r.rawFingerprint?.paths;
	return Array.isArray(p) ? p.filter((x): x is string => typeof x === 'string') : [];
}

/** "behind your proxy: 192.0.2.10:8003" for a name whose proxy forwards to an address, else ''. */
export function behindNote(r: { rawFingerprint?: Record<string, unknown> }): string {
	const b = r.rawFingerprint?.behind;
	const list = Array.isArray(b) ? b.filter((x): x is string => typeof x === 'string') : [];
	return list.length ? `behind your proxy: ${list.join(', ')}` : '';
}

/** "the same site as 192.0.2.10:8006 in your file" for a name whose address showed the same app (Task 160), else ''. */
export function sameSiteNote(r: { rawFingerprint?: Record<string, unknown> }): string {
	const b = r.rawFingerprint?.sameSite;
	const list = Array.isArray(b) ? b.filter((x): x is string => typeof x === 'string') : [];
	return list.length ? `same site as ${list.join(', ')} in your file` : '';
}

/** The links of the names an address row may be the same site as (Task 160: the same app, but not one-to-one). */
export function maybeSameLinks(r: { rawFingerprint?: Record<string, unknown> }): string[] {
	const m = r.rawFingerprint?.maybeSame;
	return Array.isArray(m) ? m.filter((x): x is string => typeof x === 'string' && x !== '') : [];
}

/** A link shown as its name (and port when it has one): "pve.example.com:8006". */
function linkName(link: string): string {
	try {
		return new URL(link).host;
	} catch {
		return link;
	}
}

/** "may be the same site as a.example.com or b.example.com" (and how many more), else ''. */
export function maybeSameNote(r: { rawFingerprint?: Record<string, unknown> }): string {
	const names = maybeSameLinks(r).map(linkName);
	if (!names.length) return '';
	const more = Number(r.rawFingerprint?.maybeSameMore ?? 0);
	const tail = more > 0 ? ` or ${formatCount(more)} more` : '';
	const list = names.length > 1 && !tail ? `${names.slice(0, -1).join(', ')} or ${names[names.length - 1]}` : names.join(', ');
	return `may be the same site as ${list}${tail}`;
}

/**
 * Whether an address row may be the same site as a name whose row is already a tile (Task 160): such a
 * row is left unticked, as a row already a tile is. `isTile` says whether a row of the list is a tile.
 */
export function maybeSameIsTile<R extends { suggestedUrl: string; rawFingerprint?: Record<string, unknown> }>(
	r: R,
	rows: R[],
	isTile: (row: R) => boolean
): boolean {
	const links = maybeSameLinks(r);
	if (!links.length) return false;
	return rows.some((o) => o !== r && links.includes(o.suggestedUrl) && isTile(o));
}

/** The other paths of a row that were checked (found by trying the file's path words); the rest weren't. */
export function rowPathsChecked(r: { rawFingerprint?: Record<string, unknown> }): Set<string> {
	const p = r.rawFingerprint?.pathsChecked;
	return new Set(Array.isArray(p) ? p.filter((x): x is string => typeof x === 'string') : []);
}

/** For an address checked because the name its proxy answers for gave no site: says so, else ''. */
export function nameNoSiteNote(r: { rawFingerprint?: Record<string, unknown> }): string {
	const n = r.rawFingerprint?.nameNoSite;
	return typeof n === 'string' && n ? `its name ${n} gave no site, so this address is used` : '';
}

/** A row found by trying a path named in the file (like /grafana), not an address of the file itself. */
export function isPathWordRow(r: { rawFingerprint?: Record<string, unknown> }): boolean {
	return r.rawFingerprint?.pathWord === true;
}

/** Each group's heading and what its "why" column says, in the order the page shows them. */
export const FILE_GROUPS: { id: FileGroup; title: string; why: string }[] = [
	{ id: 'other-path', title: 'Other paths of a site in the list', why: 'Why' },
	{ id: 'behind', title: 'Behind your proxy', why: 'The name its row uses' },
	{ id: 'same-site', title: 'Same site as a name in your file', why: 'The name its row uses' },
	{ id: 'public', title: 'Public sites, not checked', why: '' },
	{ id: 'lookup', title: "Name couldn't be looked up", why: 'Why' },
	{ id: 'no-answer', title: "Didn't answer", why: 'Why' },
	{ id: 'not-page', title: 'Answered, but not with a page you can open', why: 'Why' },
	{ id: 'not-checked', title: "Not checked: the check stopped", why: 'Why' },
	{ id: 'not-read', title: 'Not read', why: 'Why' }
];

/** One line of the accounting: a count, and its group (absent for the rows, which are the list itself). */
export interface FileCountLine {
	key: 'rows' | FileGroup;
	n: number;
	label: string;
	group?: FileGroupList;
}

/** What the check's counts are for each group (the server's summary fields). */
const SUMMARY_FIELD: Record<FileGroup, keyof NonNullable<FileCheckNotes['summary']>> = {
	'other-path': 'otherPaths',
	behind: 'behindProxy',
	'same-site': 'sameSite',
	public: 'public',
	lookup: 'lookupFailed',
	'no-answer': 'noAnswer',
	'not-page': 'notPage',
	'not-checked': 'notChecked',
	'not-read': 'notRead'
};

/**
 * Where every address of the file went: the rows (the file's own rows in the list, `rows`, those already
 * on your dashboards among them: Task 146 keeps them in the list, so they are no group of their own) and
 * each group. The lines add up to `found`; `addsUp` is false when they don't (said, never hidden). Lines
 * with 0 are left out.
 */
export function fileAccounting(
	n: FileCheckNotes | null | undefined,
	rows: number
): { found: number; lines: FileCountLine[]; addsUp: boolean } | null {
	const s = n?.summary;
	if (!s) return null;
	const lines: FileCountLine[] = [
		{ key: 'rows', n: rows, label: rows === 1 ? 'is a site in the list below' : 'are sites in the list below' }
	];
	for (const g of FILE_GROUPS) {
		const count = Number(s[SUMMARY_FIELD[g.id]] ?? 0);
		lines.push({ key: g.id, n: count, label: g.title, group: n?.groups?.[g.id] });
	}
	const total = lines.reduce((t, l) => t + l.n, 0);
	return { found: s.found, lines: lines.filter((l) => l.n > 0), addsUp: total === s.found };
}

/** The note's lead: how many the file held. */
export function fileFoundText(found: number): string {
	return found === 0
		? 'Your file had no addresses HOPS could check.'
		: `Your file had ${addresses(found)}. Each one is in one place below.`;
}

/** The info lines about what an nmap file held besides addresses (not checked, so not in the count). */
export function nmapLines(n: FileCheckNotes | null | undefined): string[] {
	const u = n?.upload;
	const out: string[] = [];
	if (u?.nmapOther)
		out.push(`${formatCount(u.nmapOther)} other ${u.nmapOther === 1 ? "service in it isn't a web page" : "services in it aren't web pages"}, so ${u.nmapOther === 1 ? "it wasn't" : "they weren't"} checked.`);
	if (u?.nmapSkipped)
		out.push(`${formatCount(u.nmapSkipped)} ${u.nmapSkipped === 1 ? 'machine in the nmap file has' : 'machines in the nmap file have'} no address HOPS can use, so ${u.nmapSkipped === 1 ? "it wasn't" : "they weren't"} checked.`);
	return out;
}

/** Sites found by trying the paths the file names: not addresses of the file, so said apart. */
export function pathsFoundText(n: FileCheckNotes | null | undefined): string {
	const k = n?.summary?.pathsFound ?? 0;
	if (k === 0) return '';
	return `HOPS also found ${k === 1 ? '1 site' : `${formatCount(k)} sites`} by trying the paths your file names (like /grafana).`;
}

/** Said when a file shaped like JSON isn't valid JSON: the server's FileCaddyUnreadableText and
 *  FileJSONUnreadableText, word for word (the upload's answer says the same, tenet 12). */
export const FILE_CADDY_UNREADABLE =
	"This file looks like Caddy's JSON config, but it isn't valid JSON, so HOPS only picked out the addresses in its text and couldn't match names to the addresses they forward to. Check the file is complete, or save it from Caddy again.";
export const FILE_JSON_UNREADABLE =
	"This file looks like JSON, but it isn't valid JSON, so HOPS only picked out the addresses in its text. Check the file is complete.";

/** The warnings a file check adds to its results page's warnings box. */
export function fileWarningLines(n: FileCheckNotes | null | undefined): string[] {
	const out: string[] = [];
	if (n?.upload?.nmapUnreadable) out.push("This nmap file couldn't be read as nmap results; only the addresses in its text were used.");
	const u = n?.upload;
	if (u?.caddyUnreadable) out.push(FILE_CADDY_UNREADABLE);
	if (u?.jsonUnreadable) out.push(FILE_JSON_UNREADABLE);
	if (u?.proxyLocal)
		out.push(`${formatCount(u.proxyLocal)} of the addresses your proxy forwards to ${u.proxyLocal === 1 ? 'is a container name' : 'are container names'} or this machine (localhost), which HOPS can't check from here.`);
	if (u?.proxyNotPaired)
		out.push(`${formatCount(u.proxyNotPaired)} ${u.proxyNotPaired === 1 ? 'name or address' : 'names or addresses'} in your proxy settings ${u.proxyNotPaired === 1 ? 'was' : 'were'} past the most HOPS matches (1,000 for one site, 10,000 in all), so a site may be listed twice: once by name and once by address.`);
	if (u?.caddyTooDeep)
		out.push(`${formatCount(u.caddyTooDeep)} ${u.caddyTooDeep === 1 ? 'route' : 'routes'} in your Caddy config ${u.caddyTooDeep === 1 ? 'is' : 'are'} nested more than 32 deep, so HOPS didn't read ${u.caddyTooDeep === 1 ? 'it' : 'them'}.`);
	if (n?.summary?.noLink)
		out.push("HOPS couldn't tell which name goes to which address in this file, so a site may be listed twice: once by name and once by address.");
	else if (n?.summary?.unlinked)
		out.push(`HOPS couldn't tell which name goes to which address for ${formatCount(n.summary.unlinked)} of the sites in this file, so some may be listed twice: once by name and once by address.`);
	if (n?.summary?.stopped) out.push(`The check stopped before it finished: ${n.summary.stopped.replace(/\.$/, '')}.`);
	return out;
}
