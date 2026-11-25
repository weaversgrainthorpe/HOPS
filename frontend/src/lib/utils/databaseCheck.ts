/**
 * The database check (Task 169) as Settings › Backups shows it: HOPS checks its database file, the links
 * between its records, and its own saved data at every start, before every backup, and with Check database
 * (the full check). "Couldn't check" is never "no problems": a check that couldn't run says so.
 * Times come from HOPS in UTC (ending Z) and are shown only through the shared dateTime formatter.
 */
import { isIconUse, type IconUse } from '$lib/icons/iconManage';

export interface CheckFinding {
	kind: 'damaged' | 'link' | 'data' | string;
	text: string;
	/** SQLite's own report (damage only), shown under "Details". */
	detail?: string;
	/** Where it is, for Locate and Edit… (a tile, folder, tab or dashboard). */
	place?: IconUse;
}

export interface CheckResult {
	outcome: 'ok' | 'problems' | 'damaged' | 'busy' | 'failed' | string;
	full: boolean;
	trigger: 'start' | 'backup' | 'button' | string;
	startedAt: string;
	checkedAt: string;
	tookMs: number;
	physical: 'sound' | 'damaged' | 'unchecked' | string;
	damagedReason?: string;
	count: number;
	findings: CheckFinding[];
	unchecked?: string[];
	/** Parts not run because the file is damaged: that is "damaged", never "couldn't check". */
	skipped?: string[];
	dataChecked: boolean;
}

/** The damage HOPS has on record, whatever the latest check said (a quick check can't see all of it). */
export interface DamageOnRecord {
	reason: string;
	/** When it was first found (UTC). */
	since: string;
	byFull?: boolean;
}

export interface CheckStatus {
	running: boolean;
	/** When the full check (Check database) last ran, UTC; absent: never. */
	lastFullAt?: string;
	runningSince?: string;
	runningTrigger?: string;
	runningFull?: boolean;
	last: CheckResult | null;
	damaged?: DamageOnRecord;
	/** The database is damaged, so no older backup is deleted (Task 172: the only hold). */
	cleanupHeld?: boolean;
}

const UNREADABLE = "HOPS sent a database check this page can't read. Reload the page.";

function parseFinding(raw: unknown): CheckFinding {
	if (!raw || typeof raw !== 'object') throw new Error(UNREADABLE);
	const o = raw as Record<string, unknown>;
	if (typeof o.kind !== 'string' || typeof o.text !== 'string') throw new Error(UNREADABLE);
	return {
		kind: o.kind,
		text: o.text,
		...(typeof o.detail === 'string' && o.detail ? { detail: o.detail } : {}),
		// A place this page can't read is left out (the text still says what is wrong), never guessed.
		...(isIconUse(o.place) ? { place: o.place } : {})
	};
}

function parseResult(raw: unknown): CheckResult {
	if (!raw || typeof raw !== 'object') throw new Error(UNREADABLE);
	const o = raw as Record<string, unknown>;
	if (
		typeof o.outcome !== 'string' ||
		typeof o.checkedAt !== 'string' ||
		typeof o.trigger !== 'string' ||
		typeof o.count !== 'number' ||
		!Array.isArray(o.findings)
	) {
		throw new Error(UNREADABLE);
	}
	return {
		outcome: o.outcome,
		full: o.full === true,
		trigger: o.trigger,
		startedAt: typeof o.startedAt === 'string' ? o.startedAt : '',
		checkedAt: o.checkedAt,
		tookMs: typeof o.tookMs === 'number' ? o.tookMs : 0,
		physical: typeof o.physical === 'string' ? o.physical : 'unchecked',
		...(typeof o.damagedReason === 'string' && o.damagedReason ? { damagedReason: o.damagedReason } : {}),
		count: o.count,
		findings: o.findings.map(parseFinding),
		...(Array.isArray(o.unchecked) ? { unchecked: o.unchecked.filter((u): u is string => typeof u === 'string') } : {}),
		...(Array.isArray(o.skipped) ? { skipped: o.skipped.filter((u): u is string => typeof u === 'string') } : {}),
		dataChecked: o.dataChecked === true
	};
}

/** Checks the shape of GET /api/backups/check; anything else throws (never read as "no problems"). */
export function parseCheckStatus(raw: unknown): CheckStatus {
	if (!raw || typeof raw !== 'object') throw new Error(UNREADABLE);
	const o = raw as Record<string, unknown>;
	if (typeof o.running !== 'boolean') throw new Error(UNREADABLE);
	return {
		running: o.running,
		...(typeof o.lastFullAt === 'string' && o.lastFullAt ? { lastFullAt: o.lastFullAt } : {}),
		...(typeof o.runningSince === 'string' && o.runningSince ? { runningSince: o.runningSince } : {}),
		...(typeof o.runningTrigger === 'string' && o.runningTrigger ? { runningTrigger: o.runningTrigger } : {}),
		...(o.runningFull === true ? { runningFull: true } : {}),
		last: o.last === null || o.last === undefined ? null : parseResult(o.last),
		...parseDamage(o.damaged),
		...(o.cleanupHeld === true ? { cleanupHeld: true } : {})
	};
}

function parseDamage(raw: unknown): { damaged?: DamageOnRecord } {
	if (raw === undefined || raw === null) return {};
	const d = raw as Record<string, unknown>;
	if (typeof d !== 'object' || typeof d.reason !== 'string' || typeof d.since !== 'string') throw new Error(UNREADABLE);
	return { damaged: { reason: d.reason, since: d.since, ...(d.byFull === true ? { byFull: true } : {}) } };
}

/** When a check ran, in words. */
export function triggerWords(trigger: string): string {
	if (trigger === 'start') return 'when HOPS started';
	if (trigger === 'backup') return 'before a backup';
	if (trigger === 'button') return 'with Check database';
	if (trigger === 'save') return 'after a save';
	return '';
}

/** Which kind of check a result was, in words: "before a backup", "when HOPS started, the full check". */
export function checkKindWords(r: Pick<CheckResult, 'trigger' | 'full'>): string {
	if (r.trigger === 'button') return 'Check database, the full check';
	const when = triggerWords(r.trigger);
	return r.full ? `${when}, the full check` : when;
}

/** How many problems, in words ("1 problem", "3 problems"). */
export function problemsWords(n: number): string {
	return n === 1 ? '1 problem' : `${n} problems`;
}

/**
 * The result's state: what the page shows first. Damage on record wins over any later check (a quick
 * check can pass while damage only the full check sees is on record); "couldn't check" wins over "no
 * problems", always.
 */
export type CheckView = 'damaged' | 'couldnt' | 'problems' | 'ok';

export function checkView(r: CheckResult, damaged?: DamageOnRecord): CheckView {
	if (damaged || r.outcome === 'damaged' || r.physical === 'damaged') return 'damaged';
	if (r.outcome === 'busy' || r.outcome === 'failed' || (r.unchecked?.length ?? 0) > 0 || r.physical !== 'sound' || !r.dataChecked) return 'couldnt';
	if (r.count > 0 || r.findings.length > 0) return 'problems';
	return 'ok';
}
