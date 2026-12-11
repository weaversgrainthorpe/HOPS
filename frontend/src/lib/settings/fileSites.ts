// Settings › Discovery › Sites from a file (Task 142: only this file): the words for what HOPS found in
// a file, and where every address of it went. Every number says what it counts; nothing is left out
// because it is 0 when 0 is itself the news (an upload that found nothing).
import { formatCount } from '$lib/utils/formatCount';
import type { FileCheckNotes, FileGroup, FileGroupList, FileCheckAnswer } from '$lib/utils/api';
import { LOGS_HAVE_REASON } from '$lib/utils/reportWhere';

/** "1 address" / "12 addresses". */
export function addresses(n: number): string {
	return `${formatCount(n)} ${n === 1 ? 'address' : 'addresses'}`;
}

/** The latest scan's page (HOPS keeps one scan, the latest): where Start scan and Find sites go once it has started. */
export const LATEST_SCAN_PAGE = '/settings/discovery/latest';

/** The lines said after an upload that started no check (or one HOPS couldn't show), in order: what was found, then why. */
export function uploadLines(u: FileCheckAnswer): string[] {
	const out: string[] = [];
	const f = u.upload;
	if (f.found > 0) out.push(`Found ${addresses(f.found)} in the file.`);
	// The server's own sentences: nothing found, or a check that started but couldn't be shown here.
	out.push(...(u.messages ?? []));
	// With no check shown, what the file's proxy settings held that HOPS couldn't use, and what an nmap file held
	// besides web addresses (Task 161), are said here, in the results page's words (a check shown says them there).
	if (!u.scan) out.push(...proxyCountLines(f), ...nmapUploadLines(f));
	return out;
}

/** True when an upload's answer is news to be careful about: nothing found or shown, or a file HOPS couldn't read whole. */
export function uploadNeedsCare(u: FileCheckAnswer): boolean {
	const f = u.upload;
	return f.found === 0 || !u.scan || f.nmapUnreadable || !!f.caddyUnreadable || !!f.jsonUnreadable || !!f.npmUnreadable || !!f.caddyNoSites;
}

/** A "From your file" scan (a check of the addresses in one file, not a network scan): the latest scan says so by its
 *  `source`; the scan page's older answer (read until it moves to the latest scan) by its `intensity`. */
export const isFileScan = (s: { intensity?: string; source?: string } | null | undefined): boolean =>
	s?.source === 'file' || s?.intensity === 'file';

/** What the latest scan's Addresses show: "From your file" for a file check, else the ranges it scanned. */
export function scanAddresses(s: { source: string; ranges?: string }): string {
	return isFileScan(s) ? 'From your file' : (s.ranges ?? '');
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
export function jobNoun(s: { intensity?: string; source?: string } | null | undefined): 'check' | 'scan' {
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
export function deleteWhyNot(s: { intensity?: string; source?: string; state: string } | null | undefined): string {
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
 *  `when`: its start, as the page shows times; `range`: the addresses a network scan scanned. */
export function deleteScanQuestion(s: { intensity?: string; source?: string; label?: string }, when: string, range: string) {
	const file = isFileScan(s);
	const label = s.label?.trim();
	return {
		title: file ? `Delete the check from ${when}?` : label ? `Delete "${label}"?` : `Delete the scan of ${range}?`,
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
	// A proxy's settings (Task 161): "Behind your proxy (0)" is itself the news (no name was matched to the
	// address it forwards to), so it is kept.
	const proxyFile = (n?.upload?.proxySites ?? 0) > 0;
	return { found: s.found, lines: lines.filter((l) => l.n > 0 || (l.key === 'behind' && proxyFile)), addsUp: total === s.found };
}

/** Why a scan's warnings may not all be shown (Task 161 fix round, I4 and M-a), as an information note
 *  under the title, with where to click to run it again; '' when they are all here. */
export function warningsNotKeptText(kind: string | undefined, s: { intensity?: string } | null | undefined): string {
	const file = isFileScan(s);
	const again = file
		? 'click Check a file above and give HOPS the file again'
		: 'click Edit & re-scan above to run it again';
	if (kind === 'older')
		return `This ${file ? 'check' : 'scan'} is from an older HOPS, which didn't keep a ${file ? 'check' : 'scan'}'s warnings after a restart, so any it had aren't shown here. If something looks missing, ${again}.`;
	if (kind === 'some-lost')
		return `HOPS couldn't save some of this ${file ? 'check' : 'scan'}'s warnings, so any it had may not all be shown here. If something looks missing, ${again}. ${LOGS_HAVE_REASON}.`;
	return '';
}

/** Said in a group whose list couldn't be saved when the check ran (Task 161): only its count is left. */
export const ENTRIES_UNSAVED = "HOPS couldn't save this list when the check ran, so only the count is left. Give HOPS the file again in Settings › Discovery › Sites from a file to see them.";

/**
 * How much of a group is listed ('' when all of it is, one per address). Public sites and addresses not
 * read are listed by name, and one name can stand for several addresses, so those say both counts
 * (Task 161): "The first 500 of the 1,000 names are listed (5,000 addresses)."
 */
export function groupListedText(n: number, g: FileGroupList): string {
	const shown = g.items.length;
	if (g.total === n) return shown < g.total ? `The first ${formatCount(shown)} of ${formatCount(g.total)} are listed.` : '';
	const listed =
		shown < g.total
			? `The first ${formatCount(shown)} of the ${formatCount(g.total)} names are listed`
			: g.total === 1
				? 'Its 1 name is listed'
				: `All ${formatCount(g.total)} names are listed`;
	return `${listed} (${addresses(n)}).`;
}

/** The note's lead: how many the file held. */
export function fileFoundText(found: number): string {
	return found === 0
		? 'Your file had no addresses HOPS could check.'
		: `Your file had ${addresses(found)}. Each one is in one place below.`;
}

/** The info lines about what an nmap file held besides addresses (not checked, so not in the count). */
export function nmapLines(n: FileCheckNotes | null | undefined): string[] {
	return nmapCountLines(n?.upload);
}

/** Said when a file looked like nmap results (-oX) but couldn't be read as them. */
export const NMAP_UNREADABLE = "This nmap file couldn't be read as nmap results (it may be cut short); only the addresses in its text were used.";

/** An upload that started no check (Task 161): that it couldn't be read as nmap, and the nmap counts. */
export function nmapUploadLines(u: { nmapOther?: number; nmapSkipped?: number; nmapUnreadable?: boolean }): string[] {
	return [...(u.nmapUnreadable ? [NMAP_UNREADABLE] : []), ...nmapCountLines(u)];
}

function nmapCountLines(u: { nmapOther?: number; nmapSkipped?: number } | undefined): string[] {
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
/** Task 161: the server's FileNPMUnreadableText and FileCaddyNoSitesText, word for word. */
export const FILE_NPM_UNREADABLE =
	"This file looks like an Nginx Proxy Manager export, but it isn't valid JSON, so HOPS only picked out the addresses in its text and couldn't match names to the addresses they forward to. Check the file is complete, or export it again.";
export const FILE_CADDY_NO_SITES =
	"HOPS read this file as Caddy's JSON config, but none of its routes names a site by host name or forwards to an address HOPS can read (addresses written as {…} settings or as socket files can't be checked from here).";

/** What the proxy settings in a file held that HOPS couldn't use, counted (Task 159 follow-up; Task 164).
 *  One wording: a check's results page's warnings box (fileWarningLines) and the upload's answer when no
 *  check starts (uploadLines). */
export interface ProxyCounts {
	proxyLocal?: number;
	proxyNotPaired?: number;
	proxyNoAddress?: number;
	proxyTooDeep?: number;
	proxyPatterns?: number;
}

export function proxyCountLines(u: ProxyCounts): string[] {
	const out: string[] = [];
	if (u.proxyNoAddress)
		out.push(`HOPS couldn't match ${formatCount(u.proxyNoAddress)} ${u.proxyNoAddress === 1 ? 'name' : 'names'} in your proxy settings to an address ${u.proxyNoAddress === 1 ? 'it forwards' : 'they forward'} to (a container name, the proxy's own machine, or something HOPS can't read), so HOPS uses ${u.proxyNoAddress === 1 ? 'its name' : 'their names'} only.`);
	if (u.proxyPatterns)
		out.push(`${formatCount(u.proxyPatterns)} ${u.proxyPatterns === 1 ? 'site name in your proxy settings is a pattern' : 'site names in your proxy settings are patterns'} (like sonarr.* or *.example.com), not one site's name, so HOPS lists ${u.proxyPatterns === 1 ? 'that site' : 'those sites'} by the address ${u.proxyPatterns === 1 ? 'it forwards' : 'they forward'} to instead.`);
	if (u.proxyLocal)
		out.push(`${formatCount(u.proxyLocal)} of the addresses your proxy forwards to ${u.proxyLocal === 1 ? 'is a container name' : 'are container names'} or the proxy's own machine (like localhost or 127.0.0.1), which HOPS can't check from here.`);
	if (u.proxyNotPaired)
		out.push(`${formatCount(u.proxyNotPaired)} ${u.proxyNotPaired === 1 ? 'name or address' : 'names or addresses'} in your proxy settings ${u.proxyNotPaired === 1 ? 'was' : 'were'} past the most HOPS matches (1,000 for one site, 10,000 in all), so a site may be listed twice: once by name and once by address.`);
	if (u.proxyTooDeep)
		out.push(`${formatCount(u.proxyTooDeep)} ${u.proxyTooDeep === 1 ? 'part' : 'parts'} of your proxy settings ${u.proxyTooDeep === 1 ? 'is' : 'are'} nested more than 32 deep, so HOPS didn't read ${u.proxyTooDeep === 1 ? 'it' : 'them'}.`);
	return out;
}

/** The warnings a file check adds to its results page's warnings box. */
export function fileWarningLines(n: FileCheckNotes | null | undefined): string[] {
	const out: string[] = [];
	if (n?.upload?.nmapUnreadable) out.push(NMAP_UNREADABLE);
	const u = n?.upload;
	if (u?.caddyUnreadable) out.push(FILE_CADDY_UNREADABLE);
	if (u?.npmUnreadable) out.push(FILE_NPM_UNREADABLE);
	else if (u?.jsonUnreadable) out.push(FILE_JSON_UNREADABLE);
	if (u?.caddyNoSites) out.push(FILE_CADDY_NO_SITES);
	if (u) out.push(...proxyCountLines(u));
	if (n?.summary?.stopped) out.push(`The check stopped before it finished: ${n.summary.stopped.replace(/\.$/, '')}.`);
	return out;
}
