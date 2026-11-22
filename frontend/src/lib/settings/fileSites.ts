// Settings › Discovery › Sites from a file: the words for what HOPS found in a file and what each
// remembered address answered. Every number says what it counts; nothing is left out because it is 0
// when 0 is itself the news (an upload that found nothing).
import { formatCount } from '$lib/utils/formatCount';
import type { FileCheckNotes, FileCheckSummary, FileSite, FileSitesUpload } from '$lib/utils/api';

/** "1 address" / "12 addresses". */
export function addresses(n: number): string {
	return `${formatCount(n)} ${n === 1 ? 'address' : 'addresses'}`;
}

/** The lines said after an upload, in order: what was found, then anything not read or not added. */
export function uploadLines(u: FileSitesUpload): string[] {
	const out: string[] = [];
	if (u.found > 0) {
		out.push(`Found ${addresses(u.found)} in the file (${formatCount(u.newCount)} new to HOPS).`);
	}
	if (u.notRead > 0) {
		out.push(`${formatCount(u.notRead)} more ${u.notRead === 1 ? "address in the file wasn't" : "addresses in the file weren't"} read: HOPS reads at most 10,000 from one file.`);
	}
	if (u.nmapUnreadable) {
		out.push("This nmap file couldn't be read as nmap results; only the addresses in its text were used.");
	}
	if (u.nmapOther > 0) {
		out.push(`${formatCount(u.nmapOther)} other ${u.nmapOther === 1 ? "service that isn't a web page" : "services that aren't web pages"} (not checked).`);
	}
	if (u.nmapSkipped > 0) {
		out.push(`${formatCount(u.nmapSkipped)} ${u.nmapSkipped === 1 ? 'machine in the nmap file has' : 'machines in the nmap file have'} no address HOPS can use (not checked).`);
	}
	// The server's own sentences: nothing found, not added (the limit), a scan running, paths not tried.
	out.push(...u.messages);
	return out;
}

/** True when an upload's answer is news to be careful about (nothing found, not all read or added). */
export function uploadNeedsCare(u: FileSitesUpload): boolean {
	return u.found === 0 || u.scanBusy || u.notRead > 0 || u.notSaved > 0 || u.nmapUnreadable;
}

/** Why an address was ignored, in words. */
export const IGNORED_WHY: Record<string, string> = {
	public: 'Not on your home network or home domain',
	'lookup-failed': "Couldn't look up its name",
	'no-address': "Its name doesn't lead to any address",
	'not-looked-up': 'Not looked up (HOPS looks up at most 10,000 names in one check, or the check stopped)'
};

/** One summary line: a count and what it counts. */
export interface CountLine {
	n: number;
	what: string;
}

/** What the checked ones answered (they add up to the kept count; a 0 is left out). */
export function answerLines(s: FileCheckSummary): CountLine[] {
	return [
		{ n: s.answered, what: 'answered' },
		{ n: s.errors, what: 'answered with an error' },
		{ n: s.noAnswer, what: "didn't answer" },
		{ n: s.outside, what: s.outside === 1 ? 'sends visitors outside your home network (not followed)' : 'send visitors outside your home network (not followed)' },
		{ n: s.notChecked, what: 'not checked (the check stopped)' }
	].filter((l) => l.n > 0);
}

/** Ignored addresses that are still remembered (by name): every reason but "not on your home network",
 *  whose addresses are forgotten once a check has classified them. */
export function rememberedIgnored(ignored: Record<string, number>): number {
	return (ignored['lookup-failed'] ?? 0) + (ignored['no-address'] ?? 0) + (ignored['not-looked-up'] ?? 0);
}

/** Said when a check checked nothing because none of the addresses is on your home network. */
export const NOTHING_CHECKED = 'None of the addresses from your file is on your home network, so nothing was checked.';

/** A remembered address's last answer, in words. `running`: a check is under way. */
export function answerWords(a: FileSite, running: boolean): string {
	// A name not yet looked up is never shown as checked (Task 113): HOPS doesn't know yet whether it's yours.
	if (a.state === 'pending') return 'Not checked yet';
	switch (a.lastState) {
		case 'answered':
			return 'Answered';
		case 'error':
			return a.lastStatus ? `Answered with an error (${a.lastStatus})` : 'Answered with an error';
		case 'no-answer':
			return "Didn't answer";
		case 'outside':
			return 'Sends visitors outside your home network';
		case 'not-checked':
			return 'Not checked (the check stopped)';
	}
	return running ? 'Being checked…' : 'Not checked yet';
}

/** The badge tone for a remembered address's last answer (the scan list's badge taxonomy). */
export function answerTone(a: FileSite): string {
	switch (a.lastState) {
		case 'answered':
			return 'badge--success';
		case 'error':
		case 'outside':
			return 'badge--warning';
		case 'no-answer':
			return 'badge--danger';
	}
	return 'badge--neutral';
}

/** The detail under an answer (the server's reason), when it adds something the words don't say. */
export function answerDetail(a: FileSite): string {
	if (a.lastState === 'not-checked') return '';
	return a.lastError ?? '';
}

/** A "From your file" scan (a check of the remembered addresses, not a network scan). */
export const isFileScan = (s: { intensity?: string } | null | undefined): boolean => s?.intensity === 'file';

/** What a scan's Addresses show: "From your file" for a file check, else its range. */
export function scanAddresses(s: { intensity?: string; cidr: string }): string {
	return isFileScan(s) ? 'From your file' : s.cidr;
}

/** A scan row checked from a remembered address (its raw fingerprint says source "file"). */
export function isFileRow(r: { detectorId: string; rawFingerprint?: Record<string, unknown> }): boolean {
	return r.detectorId === 'file/site' || r.rawFingerprint?.source === 'file';
}

/** The full remembered address a file row was checked from (with its path), else its tile address. */
export function fileRowAddress(r: { suggestedUrl: string; rawFingerprint?: Record<string, unknown> }): string {
	const a = r.rawFingerprint?.address;
	return typeof a === 'string' && a ? a : r.suggestedUrl;
}

/** The job's noun: a "From your file" scan is a **check** (of the remembered addresses), anything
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
 *  `when`: its start, as the page shows times. A check's remembered addresses stay: said. */
export function deleteScanQuestion(s: { intensity?: string; cidr: string; label?: string }, when: string) {
	const file = isFileScan(s);
	const label = s.label?.trim();
	return {
		title: file ? `Delete the check from ${when}?` : label ? `Delete "${label}"?` : `Delete the scan of ${s.cidr}?`,
		message: file
			? "Its results go with it. Your remembered addresses stay (Settings › Discovery › Sites from a file). This can't be undone."
			: "Its results go with it. This can't be undone.",
		confirmText: 'Delete',
		confirmStyle: 'danger' as const
	};
}

// ---- A file check's results page (Task 126): what Sites from a file's own "Last check" summary
// used to say, said where a scan says it. Every count has a place: the info note (what the file held,
// what was checked), the skipped note (with Diagnostics), the warnings, or the rows themselves.

/** The info note's sentences: what the file held, and (once the check has ended) what was checked. */
export function fileNoteLines(n: FileCheckNotes | null | undefined): string[] {
	const out: string[] = [];
	const u = n?.upload;
	if (u) {
		const already = u.alreadyRemembered ?? 0;
		out.push(`Your file had ${addresses(u.found)} (${formatCount(u.newCount)} new to HOPS${already > 0 ? `, ${formatCount(already)} already remembered` : ''}).`);
		if (u.nmapOther > 0)
			out.push(`${formatCount(u.nmapOther)} other ${u.nmapOther === 1 ? "service in it isn't a web page" : "services in it aren't web pages"}, so ${u.nmapOther === 1 ? "it wasn't" : "they weren't"} checked.`);
		if (u.nmapSkipped > 0)
			out.push(`${formatCount(u.nmapSkipped)} ${u.nmapSkipped === 1 ? 'machine in the nmap file has' : 'machines in the nmap file have'} no address HOPS can use, so ${u.nmapSkipped === 1 ? "it wasn't" : "they weren't"} checked.`);
	}
	const s = n?.summary;
	if (s && s.kept > 0) {
		const parts = answerLines(s).map((l) => `${formatCount(l.n)} ${l.what}`);
		// Where the checked addresses came from: a check also re-checks what earlier files left.
		// A summary saved before the breakdown existed can't say it: no split, never a false 0.
		const known = !!u && !!s.fileKnown;
		const fromFile = known ? Math.min(s.keptFromFile ?? 0, s.kept) : 0;
		const remembered = s.kept - fromFile;
		let where: string;
		if (u && !known) where = `${s.kept === 1 ? 'address' : 'addresses'} on your home network`;
		else if (!u) where = `${s.kept === 1 ? 'remembered address' : 'remembered addresses'} on your home network`;
		else if (remembered === 0) where = `${s.kept === 1 ? 'address' : 'addresses'} on your home network, all from this file`;
		else where = `${s.kept === 1 ? 'address' : 'addresses'} on your home network: ${formatCount(fromFile)} from this file and ${formatCount(remembered)} HOPS remembered from earlier files`;
		out.push(`HOPS checked ${formatCount(s.kept)} ${where}. ${capitalFirst(joinWords(parts))}.`);
	}
	if (s && s.pathsFound > 0) {
		out.push(`${formatCount(s.pathsFound)} more ${s.pathsFound === 1 ? 'site was' : 'sites were'} found by trying the paths in the file (like /grafana), and ${s.pathsFound === 1 ? 'is' : 'are'} now remembered too.`);
	}
	return out;
}

function capitalFirst(t: string): string {
	return /^\d/.test(t) ? t : t.charAt(0).toUpperCase() + t.slice(1);
}

/** "a", "a and b", "a, b and c". */
function joinWords(parts: string[]): string {
	if (parts.length <= 1) return parts[0] ?? '';
	return `${parts.slice(0, -1).join(', ')} and ${parts[parts.length - 1]}`;
}

/** How many addresses were skipped, and why ('' for none). For a check that started from a file it is
 *  about THIS file's addresses, and adds up: the file's addresses = checked from it + skipped (the
 *  server's File* counts). A check without a file (Check again) says it about the remembered addresses.
 *  A failed name is counted once whatever its ports and paths, the same as the remembered list and
 *  Diagnostics. The page adds where to see them (Diagnostics). */
export function skippedText(n: FileCheckNotes | null | undefined): { count: number; text: string } {
	const s = n?.summary;
	const u = n?.upload;
	const own = !!u && !!s && !!s.fileKnown;
	const internet = own ? (u?.public ?? 0) + (s?.filePublic ?? 0) : (u?.public ?? 0) + (s?.public ?? 0);
	const failed = own ? (s?.fileLookupFailed ?? 0) : (s?.lookupFailed ?? 0);
	const sameName = own ? (s?.fileSameName ?? 0) : 0;
	const noAddress = own ? (s?.fileNoAddress ?? 0) : (s?.noAddress ?? 0);
	const notLookedUp = own ? (s?.fileNotLookedUp ?? 0) : (s?.notLookedUp ?? 0);
	const notSaved = u?.notSaved ?? 0;
	const failedWords = (k: number) => {
		let t = `HOPS couldn't look up ${k === 1 ? '1 name' : `${formatCount(k)} names`}`;
		if (sameName > 0) t += ` (${formatCount(k + sameName)} addresses use ${k === 1 ? 'it' : 'them'})`;
		return t;
	};
	const why = [
		{ k: internet, one: "it's an internet site, not on your home network", all: "they're internet sites, not on your home network",
			some: (k: number) => `${formatCount(k)} ${k === 1 ? 'is an internet site' : 'are internet sites'}, not on your home network` },
		{ k: failed + sameName, one: "HOPS couldn't look up its name", all: "HOPS couldn't look up their names", some: () => failedWords(failed) },
		{ k: noAddress, one: 'its name leads to no address', all: 'their names lead to no address',
			some: (k: number) => `${k === 1 ? '1 name leads' : `${formatCount(k)} names lead`} to no address` },
		{ k: notLookedUp, one: "its name wasn't looked up", all: "their names weren't looked up",
			some: (k: number) => `${k === 1 ? '1 name wasn\'t' : `${formatCount(k)} names weren't`} looked up` },
		{ k: notSaved, one: "it wasn't remembered (HOPS remembers at most 10,000)", all: "they weren't remembered (HOPS remembers at most 10,000)",
			some: (k: number) => `${formatCount(k)} ${k === 1 ? "wasn't" : "weren't"} remembered (HOPS remembers at most 10,000)` }
	].filter((w) => w.k > 0);
	const count = why.reduce((t, w) => t + w.k, 0);
	if (count === 0) return { count: 0, text: '' };
	const single = why.length === 1 && sameName === 0;
	const reasons = single ? (count === 1 ? why[0].one : why[0].all) : why.map((w) => w.some(w.k)).join('; ');
	// Names not looked up: say why once (the cap, or the check stopped).
	// The list and Diagnostics count every remembered name, so say when that is more than this file's.
	const earlier = own ? (s?.lookupFailed ?? 0) - failed : 0;
	const earlierNote = earlier > 0 ? ` Earlier files have ${formatCount(earlier)} more ${earlier === 1 ? 'name' : 'names'} HOPS couldn't look up.` : '';
	const capNote = notLookedUp > 0 ? ' (HOPS looks up at most 10,000 names in one check, or the check stopped)' : '';
	const lead = own ? `${formatCount(count)} of this file's addresses ${count === 1 ? 'was' : 'were'} skipped` : u ? `${formatCount(count)} ${count === 1 ? 'address was' : 'addresses were'} skipped` : `${formatCount(count)} of the remembered addresses ${count === 1 ? 'was' : 'were'} skipped`;
	return { count, text: `${lead}: ${reasons}${capNote}.${earlierNote}` };
}

/** The warnings a file check adds to its results page's warnings box: what the upload couldn't read or
 *  remember, and why the check stopped early. */
export function fileWarningLines(n: FileCheckNotes | null | undefined, max = 10000): string[] {
	const out: string[] = [];
	const u = n?.upload;
	if (u?.notRead)
		out.push(`${formatCount(u.notRead)} more ${u.notRead === 1 ? "address in the file wasn't" : "addresses in the file weren't"} read: HOPS reads at most 10,000 from one file.`);
	if (u?.nmapUnreadable) out.push("This nmap file couldn't be read as nmap results; only the addresses in its text were used.");
	if (u?.notSaved)
		out.push(`${formatCount(u.notSaved)} new ${u.notSaved === 1 ? "address wasn't" : "addresses weren't"} remembered: HOPS remembers at most ${formatCount(max)}. To start again, click Forget these on Settings › Discovery › Sites from a file.`);
	const paths = n?.summary?.pathsNotKept ?? 0;
	if (paths > 0)
		out.push(`${formatCount(paths)} ${paths === 1 ? "site found on a path wasn't" : "sites found on a path weren't"} remembered: HOPS remembers at most ${formatCount(max)} addresses. To start again, click Forget these on Settings › Discovery › Sites from a file.`);
	if (n?.summary?.stopped) out.push(`The check stopped before it finished: ${n.summary.stopped.replace(/\.$/, '')}.`);
	return out;
}
