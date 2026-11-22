// Settings › Discovery › Sites from a file: the words for what HOPS found in a file and what each
// remembered address answered. Every number says what it counts; nothing is left out because it is 0
// when 0 is itself the news (an upload that found nothing).
import { formatCount } from '$lib/utils/formatCount';
import type { FileCheckSummary, FileSite, FileSitesUpload } from '$lib/utils/api';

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

/** Which addresses are yours: the kept count (left out when 0: the page then says nothing was checked),
 *  then the ignored ones by why (only the reasons that happened). */
export function yoursLines(s: FileCheckSummary): CountLine[] {
	const lines: CountLine[] = [
		{ n: s.kept, what: s.kept === 1 ? 'is yours (on your home network or home domain), so it was checked' : 'are yours (on your home network or home domain), so they were checked' },
		{ n: s.public, what: 'ignored: not on your home network or home domain (forgotten after the check; only their count is kept)' },
		{ n: s.lookupFailed, what: s.lookupFailed === 1 ? "ignored: HOPS couldn't look up its name" : "ignored: HOPS couldn't look up their names" },
		{ n: s.noAddress, what: s.noAddress === 1 ? "ignored: its name doesn't lead to any address" : "ignored: their names don't lead to any address" },
		{ n: s.notLookedUp, what: 'ignored: not looked up (HOPS looks up at most 10,000 names in one check, or the check stopped)' }
	];
	return lines.filter((l) => l.n > 0);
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
