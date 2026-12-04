/**
 * The database check (Task 169) as Settings › Backups shows it: HOPS checks its database file, the links
 * between its records, and its own saved data at every start, before every backup, and with Check database
 * (the full check). "Couldn't check" is never "no problems": a check that couldn't run says so.
 * Times come from HOPS in UTC (ending Z) and are shown only through the shared dateTime formatter.
 */
import { isIconUse, type IconUse } from '$lib/icons/iconManage';
import { sizeText, isUse, type BackgroundUse } from '$lib/backgrounds/backgroundManage';
import { formatCount, countWords } from './formatCount';
import { NO_REASON_SHORT } from './errors';
import { tilesWords } from './importResult';
import { formatDate, type DateStyle } from './dateTime';
import { BACKUP_FILE_WORDS } from '$lib/generated/lists';
import {
	BACKUPS_PART, CHECK_OUTCOME, CHECK_PARTS, CHECK_TRIGGERS, OUTSIDE_PART, PART_STATE, PART_STATES,
	PHYSICAL_STATE, type CheckOutcome, type CheckPartName, type FindingKind, type PhysicalState
} from '$lib/generated/lists';

export interface CheckFinding {
	kind: FindingKind | string;
	text: string;
	/** SQLite's own report (damage only), shown under "Details". */
	detail?: string;
	/** Where it is, for Locate and Edit… (a tile, folder, tab or dashboard). */
	place?: IconUse;
}

export interface CheckResult {
	outcome: CheckOutcome | string;
	full: boolean;
	trigger: (typeof CHECK_TRIGGERS)[keyof typeof CHECK_TRIGGERS] | string;
	startedAt: string;
	checkedAt: string;
	tookMs: number;
	physical: PhysicalState | string;
	damagedReason?: string;
	count: number;
	findings: CheckFinding[];
	unchecked?: string[];
	/** Parts not run because the file is damaged: that is "damaged", never "couldn't check". */
	skipped?: string[];
	dataChecked: boolean;
	/** What was checked, part by part (Task 178), as HOPS sent it. A part missing is said as unreadable. */
	parts?: CheckPart[];
}

/**
 * The four parts every check runs, in the order they run; Check database runs every backup file too
 * (BACKUPS_PART, Task 187) and, before it, the pictures at outside addresses (OUTSIDE_PART, Task 195).
 * All generated from the server's names (database.CheckParts, PartOutside, PartBackups).
 */
export const PART_NAMES = CHECK_PARTS;
export { BACKUPS_PART, OUTSIDE_PART };
export type PartName = CheckPartName | typeof OUTSIDE_PART | typeof BACKUPS_PART;

/** One picture Check database found at an outside address: as the removed list shows it, with its key. */
export interface OutsidePicture {
	address: string;
	picture: 'icon' | 'background';
	key: string;
	iconUses?: IconUse[];
	backgroundUses?: BackgroundUse[];
}

/** What the saved-data part walked: filled in as it goes, so a check stopped partway says how far it got. */
export interface DataCounts {
	dashboardsTotal: number;
	dashboards: number;
	tabs: number;
	folders: number;
	/** Every tile, notes included (as Import counts them). */
	tiles: number;
	notes: number;
	/** The different icons and background pictures the dashboards, tabs, folders and tiles show. */
	pictures: number;
}

/** One part of a check. A count that wasn't taken is absent, never 0. */
export interface CheckPart {
	part: string;
	/** ok, problems, couldnt, skipped; anything else this page can't read (said, never ✓). */
	state: string;
	reason?: string;
	problems: number;
	/** What it found is damage to the file. */
	damaged?: boolean;
	/** The damage came as an error that stopped the part's read (it didn't read to the end). */
	stopped?: boolean;
	sizeBytes?: number;
	required?: number;
	requiredFound?: number;
	inFile?: number;
	linkKinds?: number;
	counts?: DataCounts;
	/** How many backup files were checked (the backups part, Task 187); `problems` is how many are damaged. */
	backupsChecked?: number;
	/** The backup files the backups part couldn't check, each with why (Task 187 review 2): named here by their date. */
	uncheckedBackups?: UncheckedBackup[];
	/** The outside pictures found (the outside part, Task 195), at most 200; `problems` counts every one. */
	outside?: OutsidePicture[];
}

/** One backup file Check database couldn't check, as HOPS sent it. */
export interface UncheckedBackup {
	/** When it was made, UTC with a Z; absent when its details couldn't be read. */
	createdAt?: string;
	kind?: string;
	/** Stands for the backups the check didn't reach (it was stopped). */
	rest?: boolean;
	why: string;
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
	/** The part the running check is on (1-based), of how many, and its name (Task 178). */
	runningPart?: number;
	runningParts?: number;
	runningPartName?: string;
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

const num = (v: unknown): number | undefined => (typeof v === 'number' && Number.isFinite(v) && v >= 0 ? v : undefined);

function parseCounts(raw: unknown): DataCounts | undefined {
	if (!raw || typeof raw !== 'object') return undefined;
	const o = raw as Record<string, unknown>;
	const keys = ['dashboardsTotal', 'dashboards', 'tabs', 'folders', 'tiles', 'notes', 'pictures'] as const;
	if (keys.some((k) => num(o[k]) === undefined)) return undefined; // counts it can't read are left out, never guessed
	return Object.fromEntries(keys.map((k) => [k, o[k]])) as unknown as DataCounts;
}

/** One part; a part this page can't read keeps an unreadable state, so it is said as such, never as fine. */
function parsePart(raw: unknown): CheckPart | null {
	if (!raw || typeof raw !== 'object') return null;
	const o = raw as Record<string, unknown>;
	if (typeof o.part !== 'string') return null;
	const p: CheckPart = { part: o.part, state: typeof o.state === 'string' ? o.state : '', problems: num(o.problems) ?? 0 };
	if (typeof o.reason === 'string' && o.reason) p.reason = o.reason;
	if (o.damaged === true) p.damaged = true;
	if (o.stopped === true) p.stopped = true;
	for (const k of ['sizeBytes', 'required', 'requiredFound', 'inFile', 'linkKinds', 'backupsChecked'] as const) {
		const v = num(o[k]);
		if (v !== undefined) p[k] = v;
	}
	const counts = parseCounts(o.counts);
	if (counts) p.counts = counts;
	if (Array.isArray(o.uncheckedBackups)) {
		// One this page can't read is left out of the names (the reason's count still says how many).
		p.uncheckedBackups = o.uncheckedBackups.flatMap((u): UncheckedBackup[] => {
			if (!u || typeof u !== 'object') return [];
			const x = u as Record<string, unknown>;
			if (typeof x.why !== 'string') return [];
			return [{ why: x.why, ...(typeof x.createdAt === 'string' && x.createdAt ? { createdAt: x.createdAt } : {}), ...(typeof x.kind === 'string' ? { kind: x.kind } : {}), ...(x.rest === true ? { rest: true } : {}) }];
		});
	}
	if (Array.isArray(o.outside)) {
		// One this page can't read is left out (the count still says how many there are).
		p.outside = o.outside.flatMap((u): OutsidePicture[] => {
			if (!u || typeof u !== 'object') return [];
			const x = u as Record<string, unknown>;
			if (typeof x.address !== 'string' || typeof x.key !== 'string' || (x.picture !== 'icon' && x.picture !== 'background')) return [];
			return [{
				address: x.address,
				picture: x.picture,
				key: x.key,
				...(Array.isArray(x.iconUses) ? { iconUses: x.iconUses.filter(isIconUse) } : {}),
				...(Array.isArray(x.backgroundUses) ? { backgroundUses: x.backgroundUses.filter(isUse) } : {})
			}];
		});
	}
	return p;
}

/**
 * What made a backup Check database names, from the word in its file's name (Check database lists the backups
 * folder, not HOPS's list of backups): the same words as the backup rows on Settings › Backups, and "Other" for a
 * word HOPS doesn't recognise (never the raw word).
 */
export function backupFileWords(word: string | undefined): string {
	switch (word) {
		case BACKUP_FILE_WORDS.startup:
			return 'When HOPS started';
		case BACKUP_FILE_WORDS.beforeChange:
			return 'Before a change';
		case BACKUP_FILE_WORDS.uploaded:
			return 'Added from a file';
		case BACKUP_FILE_WORDS.beforeRestore:
			return 'Before a restore';
		case BACKUP_FILE_WORDS.beforeReset:
			return 'Before a factory reset';
		case BACKUP_FILE_WORDS.beforeV3:
			return 'Before the upgrade to HOPS 3';
		case BACKUP_FILE_WORDS.before32:
			return 'Before the upgrade to 3.2';
		case '':
		case undefined:
			return 'Other';
		default: {
			if (word.startsWith(BACKUP_FILE_WORDS.upgradePrefix)) {
				const version = word.slice(BACKUP_FILE_WORDS.upgradePrefix.length);
				return version ? `Before the upgrade to ${version}` : 'Other';
			}
			// "manual", or a reason typed when the backup was asked for: either way, you made it.
			return 'You made it';
		}
	}
}

/**
 * The backups Check database couldn't check, in words (review 2, R2-1): "the backup from <date>" with THE date
 * formatter in the page's Date and time style, as the backup rows name them; two in one minute add what made them,
 * and the same kind too adds the seconds.
 */
function uncheckedWords(list: UncheckedBackup[], style?: DateStyle): string {
	const minute = (u: UncheckedBackup) => (u.createdAt ? formatDate(u.createdAt, 'dateTime', style) : '');
	const words = list.map((u) => {
		if (u.rest) return `the rest (${u.why})`;
		if (!u.createdAt) return `a backup file (${u.why})`;
		const at = minute(u);
		const same = list.filter((o) => o.createdAt && minute(o) === at);
		const sameKind = same.filter((o) => (o.kind ?? '') === (u.kind ?? '')).length;
		const when = sameKind > 1 ? formatDate(u.createdAt, 'dateTimeSeconds', style) : at;
		return `the backup from ${when}${same.length > 1 ? ` (${backupFileWords(u.kind)})` : ''} (${u.why})`;
	});
	if (words.length <= 1) return words.join('');
	return `${words.slice(0, -1).join(', ')} and ${words[words.length - 1]}`;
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
		physical: typeof o.physical === 'string' ? o.physical : PHYSICAL_STATE.unchecked,
		...(typeof o.damagedReason === 'string' && o.damagedReason ? { damagedReason: o.damagedReason } : {}),
		count: o.count,
		findings: o.findings.map(parseFinding),
		...(Array.isArray(o.unchecked) ? { unchecked: o.unchecked.filter((u): u is string => typeof u === 'string') } : {}),
		...(Array.isArray(o.skipped) ? { skipped: o.skipped.filter((u): u is string => typeof u === 'string') } : {}),
		dataChecked: o.dataChecked === true,
		...(Array.isArray(o.parts) ? { parts: o.parts.map(parsePart).filter((p): p is CheckPart => p !== null) } : {})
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
		...(num(o.runningPart) && num(o.runningParts) ? { runningPart: o.runningPart as number, runningParts: o.runningParts as number } : {}),
		...(typeof o.runningPartName === 'string' && o.runningPartName ? { runningPartName: o.runningPartName } : {}),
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
	if (trigger === CHECK_TRIGGERS.atStart) return 'when HOPS started';
	if (trigger === CHECK_TRIGGERS.beforeBackup) return 'before a backup';
	if (trigger === CHECK_TRIGGERS.byButton) return 'with Check database';
	if (trigger === CHECK_TRIGGERS.afterSave) return 'after a save';
	return '';
}

/** Which kind of check a result was, in words: "before a backup", "when HOPS started, the full check". */
export function checkKindWords(r: Pick<CheckResult, 'trigger' | 'full'>): string {
	if (r.trigger === CHECK_TRIGGERS.byButton) return 'Check database, the full check';
	const when = triggerWords(r.trigger);
	return r.full ? `${when}, the full check` : when;
}

/** How many problems, in words ("1 problem", "3 problems"). */
export function problemsWords(n: number): string {
	return n === 1 ? '1 problem' : `${formatCount(n)} problems`;
}

/**
 * The result's state: what the page shows first. Damage on record wins over any later check (a quick
 * check can pass while damage only the full check sees is on record); "couldn't check" wins over "no
 * problems", always.
 */
export type CheckView = 'damaged' | 'couldnt' | 'problems' | 'outside' | 'backups' | 'ok';

/** Check database's outside-pictures part (Task 195), when HOPS sent one. */
export function outsidePart(r: CheckResult): CheckPart | undefined {
	return r.parts?.find((p) => p.part === OUTSIDE_PART);
}

/** How many pictures at outside addresses Check database found (Task 195); 0 when none or not checked. */
export function outsideFound(r: CheckResult): number {
	const o = outsidePart(r);
	return o && o.state === PART_STATE.problems ? o.problems : 0;
}

/** Check database's backups part (Task 187), when HOPS sent one. */
export function backupsPart(r: CheckResult): CheckPart | undefined {
	return r.parts?.find((p) => p.part === BACKUPS_PART);
}

/**
 * What the check couldn't check, in words: HOPS's own list, plus the backups part when it couldn't check some
 * backups (Task 187), so that is "couldn't check", never "No problems found".
 */
export function uncheckedList(r: CheckResult, style?: DateStyle): string[] {
	const out = [...(r.unchecked ?? [])];
	const b = backupsPart(r);
	if (b && b.state === PART_STATE.couldnt) {
		const names = b.uncheckedBackups?.length ? `: ${uncheckedWords(b.uncheckedBackups, style)}` : '';
		out.push((b.reason || "HOPS couldn't check the backups") + names);
	}
	const o = outsidePart(r);
	if (o && o.state === PART_STATE.couldnt) out.push(`the pictures at other sites' addresses: ${o.reason || NO_REASON_SHORT}`);
	return out;
}

/** How many backup files Check database found damaged (Task 187); 0 when none or not checked. */
export function damagedBackups(r: CheckResult): number {
	const b = backupsPart(r);
	return b && b.state === PART_STATE.problems ? b.problems : 0;
}

export function checkView(r: CheckResult, damaged?: DamageOnRecord): CheckView {
	if (damaged || r.outcome === CHECK_OUTCOME.damaged || r.physical === PHYSICAL_STATE.damaged) return 'damaged';
	if (r.outcome === CHECK_OUTCOME.busy || r.outcome === CHECK_OUTCOME.failed || uncheckedList(r).length > 0 || r.physical !== PHYSICAL_STATE.sound || !r.dataChecked) return 'couldnt';
	if (r.count > 0 || r.findings.length > 0) return 'problems';
	if (outsideFound(r) > 0) return 'outside';
	if (damagedBackups(r) > 0) return 'backups';
	return 'ok';
}

const count = countWords;

/** What each part is called while it runs: "Checking the database file (part 1 of 4)…". */
const RUNNING_WORDS: Record<PartName, string> = {
	file: 'the database file',
	tables: "HOPS's tables",
	links: 'the links between records',
	data: 'your saved data',
	outside: "pictures at other sites' addresses",
	backups: 'the backups'
};

/** The running check's progress in words, or null when HOPS didn't say which part it is on. */
export function runningPartText(s: Pick<CheckStatus, 'runningPart' | 'runningParts' | 'runningPartName'>): string | null {
	const name = s.runningPartName as PartName | undefined;
	if (!s.runningPart || !s.runningParts || !name || !(name in RUNNING_WORDS)) return null;
	return `Checking ${RUNNING_WORDS[name]} (part ${s.runningPart} of ${s.runningParts})…`;
}

/** The "What was checked" heading's brackets: "full check, 26 Nov 2026, 06:52, took 1 second". */
export function checkedHeadingWords(r: Pick<CheckResult, 'full' | 'tookMs'>, when: string, took: (ms: number) => string): string {
	const length = r.tookMs < 1000 ? 'less than a second' : took(r.tookMs);
	return `${r.full ? 'full check' : 'quick check'}, ${when}, took ${length}`;
}

/** How a line looks: fine, a warning (problems, couldn't check, not checked) or damage. */
export type LineTone = 'ok' | 'warning' | 'damaged';

export interface CheckedLine {
	part: PartName;
	/** The part's state as sent ('' or 'unknown' when it can't be read). */
	state: string;
	tone: LineTone;
	/** "The database file". */
	name: string;
	/** "the whole file read (4.8 MB), no damage". */
	text: string;
}

const LINE_NAMES: Record<PartName, string> = {
	file: 'The database file',
	tables: "HOPS's tables",
	links: 'Links between records',
	data: 'Your saved data',
	outside: 'Outside pictures',
	backups: 'Backups'
};

const UNREADABLE_PART = "couldn't read this part's result";
const ZERO_DASHBOARDS =
	'HOPS always has at least one, so this is unusual: if your dashboards are missing, restore a recent backup on Settings › Backups.';

const problemsBelow = (n: number) => `${problemsWords(n)} (listed below)`;

function dataCountsText(c: DataCounts): string {
	return [
		count(c.dashboards, 'dashboard'),
		count(c.tabs, 'tab'),
		count(c.folders, 'folder'),
		tilesWords(c.tiles, c.notes),
		`${count(c.pictures, 'icon or picture', 'icons and pictures')} in use`
	].join(', ');
}

function couldntText(p: CheckPart): string {
	return `couldn't check: ${p.reason || NO_REASON_SHORT}`;
}

/** One part's line from what HOPS sent. */
function partLine(name: PartName, p: CheckPart | undefined, full: boolean, style?: DateStyle): CheckedLine {
	const line = (state: string, tone: LineTone, text: string): CheckedLine => ({ part: name, state, tone, name: LINE_NAMES[name], text });
	if (!p) return line('unknown', 'warning', UNREADABLE_PART);
	if (!(PART_STATES as readonly string[]).includes(p.state)) return line('unknown', 'warning', UNREADABLE_PART);
	if (p.state === PART_STATE.couldnt) {
		let text = couldntText(p);
		if (name === BACKUPS_PART && p.uncheckedBackups?.length) text += `: ${uncheckedWords(p.uncheckedBackups, style)}`;
		// Backups HOPS couldn't all check: the damaged ones it found among the others are still said (review F11).
		if (name === BACKUPS_PART && p.problems > 0 && p.backupsChecked !== undefined) {
			text += `. Of the ${formatCount(p.backupsChecked)} checked, ${formatCount(p.problems)} ${p.problems === 1 ? 'is damaged: it is' : 'are damaged: they are'} marked in the list on Settings › Backups`;
		}
		if (name === 'data' && p.counts && p.counts.dashboards < p.counts.dashboardsTotal) {
			text += ` (checked ${formatCount(p.counts.dashboards)} of ${count(p.counts.dashboardsTotal, 'dashboard')})`;
		}
		return line(p.state, 'warning', text);
	}
	if (p.state === PART_STATE.skipped) return line(p.state, 'warning', 'not checked, because the file is damaged');
	const damagedAbove = 'the database is damaged, as said above';
	if (p.damaged && p.state === PART_STATE.problems && name !== 'file' && name !== 'tables') return line(p.state, 'damaged', damagedAbove);
	switch (name) {
		case 'file': {
			// Damage that stopped the read: the file wasn't read to the end, so it is never "the whole file read".
			if (p.state === PART_STATE.problems && p.stopped) return line(p.state, 'damaged', 'reading the file stopped where it is damaged, as said above');
			const how = full ? 'the whole file read' : 'a quick check of the file';
			const size = p.sizeBytes !== undefined ? ` (${sizeText(p.sizeBytes)})` : ' (size unknown)';
			return p.state === PART_STATE.ok ? line(p.state, 'ok', `${how}${size}, no damage`) : line(p.state, 'damaged', `${how}${size}, damaged, as said above`);
		}
		case 'tables': {
			const req = p.required;
			if (p.state === PART_STATE.problems && (p.stopped || p.requiredFound === undefined)) {
				// Damage found by an error reading the table list: no table is known to be missing.
				return line(p.state, 'damaged', damagedAbove);
			}
			if (p.state === PART_STATE.problems) {
				const missing = req !== undefined && p.requiredFound !== undefined ? req - p.requiredFound : p.problems;
				return line(p.state, 'damaged', `${formatCount(missing)} of the ${formatCount(req ?? missing)} HOPS can't work without ${missing === 1 ? 'is' : 'are'} missing, so ${damagedAbove}`);
			}
			if (req === undefined) return line(p.state, 'ok', "the ones HOPS can't work without are there (the other tables couldn't be counted)");
			if (p.inFile === undefined) return line(p.state, 'ok', `the ${formatCount(req)} HOPS can't work without are there (the other tables couldn't be counted)`);
			return line(p.state, 'ok', `${count(p.inFile, 'table')} in all`);
		}
		case 'links': {
			const kinds = p.linkKinds !== undefined ? `${count(p.linkKinds, 'kind')} of link, ` : '';
			const notCounted = p.linkKinds === undefined ? " (the kinds of link couldn't be counted)" : '';
			return p.state === PART_STATE.ok ? line(p.state, 'ok', `${kinds}none broken${notCounted}`) : line(p.state, 'warning', `${kinds}${problemsBelow(p.problems)}${notCounted}`);
		}
		case 'data': {
			const c = p.counts;
			const found = p.state === PART_STATE.ok ? 'no problems' : problemsBelow(p.problems);
			if (!c) return line(p.state, p.state === PART_STATE.ok ? 'ok' : 'warning', `${found} (its counts couldn't be read)`);
			if (c.dashboardsTotal === 0) {
				// Normally never empty: said, never a plain "no problems".
				const extra = p.state === PART_STATE.ok ? '' : `, ${found}`;
				return line(p.state, 'warning', `0 dashboards${extra}. ${ZERO_DASHBOARDS}`);
			}
			return line(p.state, p.state === PART_STATE.ok ? 'ok' : 'warning', `${dataCountsText(c)}, ${found}`);
		}
		case 'outside':
			return p.state === PART_STATE.ok
				? line(p.state, 'ok', 'none found')
				: line(p.state, 'warning', `${count(p.problems, 'picture')} at a web address on another site (listed below)`);
		case 'backups': {
			const n = p.backupsChecked;
			if (n === undefined) return line('unknown', 'warning', UNREADABLE_PART);
			if (p.state === PART_STATE.problems) {
				return line(p.state, 'warning', `${formatCount(n)} checked, ${formatCount(p.problems)} damaged: ${p.problems === 1 ? 'it is' : 'they are'} marked in the list on Settings › Backups`);
			}
			// Normally never empty (HOPS takes one every time it starts): said, never a plain "none damaged".
			if (n === 0) return line(p.state, 'warning', '0 checked. HOPS takes a backup every time it starts, so this is unusual: see Settings › Backups.');
			return line(p.state, 'ok', `${formatCount(n)} checked, none damaged`);
		}
	}
}

/**
 * The "What was checked" lines, one per part, always all four: a part that didn't run says why. Check
 * database adds a fifth, the backups (Task 187).
 */
export function checkedLines(r: CheckResult, style?: DateStyle): CheckedLine[] {
	const names: PartName[] = r.trigger === CHECK_TRIGGERS.byButton ? [...PART_NAMES, OUTSIDE_PART, BACKUPS_PART] : [...PART_NAMES];
	return names.map((name) => partLine(name, r.parts?.find((p) => p.part === name), r.full, style));
}
