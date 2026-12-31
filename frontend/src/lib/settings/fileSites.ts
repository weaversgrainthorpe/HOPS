// Settings › Discovery › Sites from a file (Task 142: only this file): the words for what HOPS found in
// a file, and where every address of it went. Every number says what it counts; nothing is left out
// because it is 0 when 0 is itself the news (an upload that found nothing).
import { formatCount } from '#lib/utils/formatCount.ts';
import type { FileCheckAnswer, LatestScan, ShownResult, FileEntry } from '#lib/utils/api.ts';
import type { FileFacts } from '#lib/generated/wire.ts';
import type { DiscoveryFileGroup } from '#lib/generated/lists.ts';

/** "1 address" / "12 addresses". */
export function addresses(n: number): string {
	return `${formatCount(n)} ${n === 1 ? 'address' : 'addresses'}`;
}

/** Settings › Discovery, which shows the latest scan (HOPS keeps one): where Start scan and Check file go once it has started. */
export const LATEST_SCAN_PAGE = '/settings/discovery';

/** How much of a chosen file is read to show its start (owner 2026-12-12, phase 3.7c c8): a file may be 50 to 200 MB,
 *  and only this much of it is ever read for the box, never the whole file. */
export const PREVIEW_BYTES = 8192;
/** The most lines of that start the box shows. */
export const PREVIEW_LINES = 20;

/** The start of a chosen file as the paste box shows it: its first PREVIEW_LINES lines from its first PREVIEW_BYTES,
 *  with a "…" line when the file holds more; null when that start doesn't look like text (it holds a NUL byte).
 *  Reads only the first PREVIEW_BYTES. Throws when the browser can't read the file. */
export async function fileStart(f: Blob): Promise<string | null> {
	const head = new Uint8Array(await f.slice(0, PREVIEW_BYTES).arrayBuffer());
	if (head.includes(0)) return null;
	// A letter cut at the end of the bytes read decodes as U+FFFD: drop it (the "…" line says there is more).
	let text = new TextDecoder('utf-8').decode(head);
	if (f.size > PREVIEW_BYTES) text = text.replace(/\uFFFD+$/, '');
	const lines = text.split(/\r?\n/);
	const more = f.size > PREVIEW_BYTES || lines.length > PREVIEW_LINES + (lines[lines.length - 1] === '' ? 1 : 0);
	const shown = lines.slice(0, PREVIEW_LINES).join('\n');
	return more ? shown + '\n…' : text.replace(/\r\n/g, '\n');
}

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

/** A "From your file" scan: a check of the addresses in one file, not a network scan (the latest scan's `source`). */
export const isFileScan = (s: { source?: string } | null | undefined): boolean => s?.source === 'file';

/** A file check's row: the address as your file wrote it (with its path), else the link HOPS found. */
export function fileRowAddress(r: Pick<ShownResult, 'fileAddress' | 'url'>): string {
	return r.fileAddress || r.url;
}

/** The job's noun: a "From your file" scan is a **check** (of the addresses in a file), anything
 *  else a **scan** (of a network range). One word for one thing on every screen (consistency audit 3
 *  CA3-01). */
export function jobNoun(s: { source?: string } | null | undefined): 'check' | 'scan' {
	return isFileScan(s) ? 'check' : 'scan';
}

/** A network scan's kind in words, as New scan names it (never the raw passive / light / full). */
export const SCAN_KIND: Record<string, string> = {
	passive: 'Listen only scan',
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
	s: { source?: string; ranges?: string; progressDone: number; progressTotal: number },
	phase = '',
	progressOf = ''
): string {
	if (isFileScan(s)) {
		if (progressOf === 'names' && s.progressTotal > 0)
			return `Looking up the names in your file: ${formatCount(s.progressDone)} of ${formatCount(s.progressTotal)}.`;
		if (progressOf === 'addresses' && s.progressTotal > 0)
			return `Checked ${formatCount(s.progressDone)} of ${addresses(s.progressTotal)}.`;
		return phase || 'Starting the check…';
	}
	const count =
		s.progressTotal <= 0 ? 'Starting the scan…' : `Scanned ${formatCount(s.progressDone)} of ${addresses(s.progressTotal)} in ${s.ranges ?? ''}.`;
	return phase ? `${count} ${phase}` : count;
}

/** Why Clear is off on Settings › Discovery; '' when it is on. While a scan or a check runs HOPS refuses to clear it
 *  (Task 119: it is still writing its results; the server's refusal says the same words). With no scan it is off too:
 *  `read` says whether HOPS read the latest scan and found none, couldn't read it, or is still reading it. */
export function clearWhyNot(
	s: { source?: string; state: string } | null | undefined,
	read: 'read' | 'failed' | 'loading'
): string {
	if (!s) {
		if (read === 'failed') return "HOPS couldn't load the latest scan. Click Retry, then clear it.";
		if (read === 'loading') return 'Wait for the latest scan to load.';
		return 'There is no scan or check to clear.';
	}
	if (s.state !== 'running') return '';
	return `Cancel the ${jobNoun(s)} first, then clear it.`;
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

/** The question before Clear (held decision 2 "a"): the latest scan's or check's results go; nothing else does. */
export function clearScanQuestion(s: { source?: string }) {
	return {
		title: isFileScan(s) ? 'Clear the latest check?' : 'Clear the latest scan?',
		message: "Its results go, and nothing else changes: your tiles stay as they are. This can't be undone.",
		confirmText: 'Clear',
		confirmStyle: 'danger' as const
	};
}


// ---- A file check's results page (Tasks 126 and 142): what the file held, and where every address of
// it went, in groups (the server counts them and words the counts line, LatestScan.file.countsWords).

/**
 * A file check's row found by trying the file's path words offers the other pages it found on that site (each
 * checked) in its Other addresses list.
 */
export function rowPaths(r: Pick<ShownResult, 'paths'>): string[] {
	return r.paths.map((p) => p.url);
}

/** "behind your proxy: 192.0.2.10:8003" for a name whose proxy forwards to an address, else ''. */
export function behindNote(r: Pick<ShownResult, 'behind'>): string {
	return r.behind.length ? `behind your proxy: ${r.behind.join(', ')}` : '';
}

/** For an address checked because the name its proxy answers for gave no site: says so, else ''. */
export function nameNoSiteNote(r: Pick<ShownResult, 'noSiteName'>): string {
	return r.noSiteName ? `its name ${r.noSiteName} gave no site, so this address is used` : '';
}

/**
 * For an internet site whose security certificate isn't valid (owner ruling N1, 2026-12-12): HOPS named it by its
 * address and took nothing from its page; says so, and what to do. Couldn't check isn't "isn't valid": the check's
 * warning certs-not-checked says HOPS's computer can't check any. Else ''.
 */
export function certNote(r: Pick<ShownResult, 'certNotValid'>, warnings: { kind: string }[] = []): string {
	if (!r.certNotValid) return '';
	if (warnings.some((w) => w.kind === 'certs-not-checked'))
		return "HOPS couldn't check its security certificate (the warnings above the results say why), so it didn't use its name or icon. Check the site before adding it.";
	return "Its security certificate isn't valid, so HOPS didn't use its name or icon. Check the site before adding it.";
}

/** Each group's heading and what its "why" column says, in the order the page shows them. */
export const FILE_GROUPS: { id: DiscoveryFileGroup; title: string; why: string }[] = [
	{ id: 'same-page', title: 'Same page as another address in your file', why: 'Why' },
	{ id: 'behind', title: 'Behind your proxy', why: 'The name its row uses' },
	{ id: 'lookup', title: "Names HOPS couldn't open", why: 'Why' },
	{ id: 'no-answer', title: "Didn't answer", why: 'Why' },
	{ id: 'not-page', title: 'Answered, but not with a page you can open', why: 'Why' },
	{ id: 'not-checked', title: 'Not checked', why: 'Why' },
	{ id: 'not-read', title: 'Not read', why: 'Why' }
];

/** One group of a file check's addresses: its count (undefined: not known, never 0) and the addresses listed. */
export interface FileGroupLine {
	id: DiscoveryFileGroup;
	title: string;
	why: string;
	n: number | undefined;
	entries: FileEntry[];
}

/**
 * The groups a file check's addresses went to, in the page's order, each with its count from the server
 * (fileGroupCounts; a group absent there is an unknown number, said by the counts line) and its addresses. A group
 * with none is left out, except "Behind your proxy (0)" for a proxy's settings (Task 161: no name was matched to the
 * address it forwards to, which is itself the news).
 */
export function fileGroupLines(s: Pick<LatestScan, 'file' | 'fileEntries' | 'fileGroupCounts'>): FileGroupLine[] {
	const proxyFile = (s.file?.proxySites ?? 0) > 0;
	const out: FileGroupLine[] = [];
	for (const g of FILE_GROUPS) {
		const n = g.id in s.fileGroupCounts ? s.fileGroupCounts[g.id] : undefined;
		const entries = s.fileEntries.filter((e) => e.group === g.id);
		if ((n ?? 0) > 0 || entries.length > 0 || (g.id === 'behind' && proxyFile && n === 0)) out.push({ ...g, n, entries });
	}
	return out;
}

/**
 * How a group is listed ('' when one line stands for each address). The addresses not read are listed once per name,
 * and those left out beside a user name or password as one line, so one line can stand for several addresses: that says
 * both counts, "2 lines stand for 3 addresses."
 */
export function groupListedText(n: number | undefined, listed: number): string {
	if (n === undefined || listed === n) return '';
	return `${formatCount(listed)} ${listed === 1 ? 'line stands' : 'lines stand'} for ${addresses(n)}.`;
}

/** The info lines about what a file held besides web addresses (not checked, so not in the count). */
export function nmapLines(f: FileFacts | null | undefined): string[] {
	return nmapCountLines(f ?? undefined);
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
		// The advice says where to check one (an nmap file's own list can't be written in), with a port it works for, and
		// that it can't work for a port HOPS never opens (Task 7.26; the server's TestNonWebPortNoteExamplesAreTrue).
		out.push((u.nmapOther === 1
			? "1 address in your file is for something other than a web page (such as a database on port 3306), so HOPS didn't check it. If it is a web page"
			: `${formatCount(u.nmapOther)} addresses in your file are for something other than a web page (such as a database on port 3306), so HOPS didn't check them. If one is a web page`) +
			", paste its address with http:// in front, such as http://nas.lan:3306, into the box on Settings › Discovery › Sites from a file, and click Check file. That doesn't work for a port browsers refuse to open, such as 22 (SSH).");
	if (u?.nmapSkipped)
		out.push(`${formatCount(u.nmapSkipped)} ${u.nmapSkipped === 1 ? 'machine in the nmap file has' : 'machines in the nmap file have'} no address HOPS can use, so ${u.nmapSkipped === 1 ? "it wasn't" : "they weren't"} checked.`);
	return out;
}

/** Sites found by trying the paths the file names (`k` of the results): not addresses of the file, so said apart. */
export function pathsFoundText(k: number): string {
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
	proxyNotPaired?: number;
	proxyNoAddress?: number;
	proxyTooDeep?: number;
	proxyPatterns?: number;
}

export function proxyCountLines(u: ProxyCounts): string[] {
	const out: string[] = [];
	if (u.proxyNoAddress)
		out.push(u.proxyNoAddress === 1
			? "1 site in your proxy settings forwards somewhere HOPS can't open from here (a container name, the proxy's own computer, or a setting HOPS can't read), so HOPS checked it by its name only. Nothing to do."
			: `${formatCount(u.proxyNoAddress)} sites in your proxy settings forward somewhere HOPS can't open from here (a container name, the proxy's own computer, or a setting HOPS can't read), so HOPS checked them by their names only. Nothing to do.`);
	if (u.proxyPatterns)
		out.push(u.proxyPatterns === 1
			? "1 site name in your proxy settings (such as sonarr.* or *.example.com) stands for many names, so HOPS can't check it by name. Where it forwards to an address HOPS can open, that address is checked instead. For a tile for one of its sites, add it while editing a dashboard."
			: `${formatCount(u.proxyPatterns)} site names in your proxy settings (such as sonarr.* or *.example.com) stand for many names, so HOPS can't check them by name. Where one forwards to an address HOPS can open, that address is checked instead. For a tile for one of their sites, add it while editing a dashboard.`);
	if (u.proxyNotPaired)
		out.push(`${formatCount(u.proxyNotPaired)} ${u.proxyNotPaired === 1 ? 'name or address' : 'names or addresses'} in your proxy settings ${u.proxyNotPaired === 1 ? 'was' : 'were'} past the most HOPS matches (1,000 for one site, 10,000 in all), so a site may be listed twice: once by name and once by address.`);
	if (u.proxyTooDeep)
		out.push(`${formatCount(u.proxyTooDeep)} ${u.proxyTooDeep === 1 ? 'part' : 'parts'} of your proxy settings ${u.proxyTooDeep === 1 ? 'is' : 'are'} nested more than 32 deep, so HOPS didn't read ${u.proxyTooDeep === 1 ? 'it' : 'them'}.`);
	return out;
}

/** The warnings a file check adds to its results page's warnings box: what its file held that HOPS couldn't use. */
export function fileWarningLines(u: FileFacts | null | undefined): string[] {
	const out: string[] = [];
	if (u?.nmapUnreadable) out.push(NMAP_UNREADABLE);
	if (u?.caddyUnreadable) out.push(FILE_CADDY_UNREADABLE);
	if (u?.npmUnreadable) out.push(FILE_NPM_UNREADABLE);
	else if (u?.jsonUnreadable) out.push(FILE_JSON_UNREADABLE);
	if (u?.caddyNoSites) out.push(FILE_CADDY_NO_SITES);
	if (u) out.push(...proxyCountLines(u));
	return out;
}
