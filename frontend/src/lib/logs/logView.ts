/**
 * Settings › Logs: reading GET /api/logs and saying, in words, what the lines are and what is
 * missing from them (lines from before this start, lines dropped when the buffer filled, levels
 * the configured log level never records, lines the filter or the line count hides).
 */
import { formatDate, formatTimeOrDateTime, isoStamp, hopsNow, type DateStyle } from '#lib/utils/dateTime.ts';
import { downloadName } from '#lib/utils/download.ts';
import { formatCount, countWords } from '#lib/utils/formatCount.ts';
import { NO_REASON_SHORT } from '#lib/utils/errors.ts';
import { SETTING_CHOICE_WORDS, SETTING_LABELS } from '#lib/generated/settings.ts';

export type LogLevel = 'error' | 'warn' | 'info' | 'debug';
export type LineLimit = 100 | 500 | 1000 | 'all';

/** The setting that says what HOPS records, in its own words (Settings › Global settings), and its choices. */
const LEVEL_SETTING = SETTING_LABELS['log.level'];
const LEVEL_WORDS = SETTING_CHOICE_WORDS['log.level'] as Record<LogLevel, string>;

/** What to show: the setting's own choices, so one thing has one name on both pages (tenet 12). */
export const LEVEL_OPTIONS: ReadonlyArray<{ value: LogLevel; label: string }> = (['debug', 'info', 'warn', 'error'] as const).map(
	(value) => ({ value, label: LEVEL_WORDS[value] })
);
export const LIMIT_OPTIONS: ReadonlyArray<{ value: LineLimit; label: string }> = [
	{ value: 100, label: 'Last 100' },
	{ value: 500, label: 'Last 500' },
	{ value: 1000, label: `Last ${formatCount(1000)}` },
	{ value: 'all', label: 'All kept lines' }
];

/** Low to high. */
const ORDER: LogLevel[] = ['debug', 'info', 'warn', 'error'];

export interface LogAttr {
	key: string;
	value: string;
}
export interface LogRecord {
	time: string;
	level: LogLevel;
	message: string;
	attrs: LogAttr[];
}
/** Sending to the admin's syslog server, when it is on (absent when off). */
export interface SyslogStatus {
	target: string;
	protocol: string;
	waiting: number;
	dropped: number;
	/** UDP lines written while the server was refusing: most likely went nowhere. */
	maybeLost?: number;
	/** Start-up lines the log no longer held when sending started, so not sent. */
	notBackfilled?: number;
	lastSentAt?: string;
	failingSince?: string;
	reason?: string;
	detail?: string;
}
export interface LogsResponse {
	startedAt: string;
	fetchedAt: string;
	capacity: number;
	dropped: number;
	buffered: number;
	matching: number;
	level: LogLevel;
	records: LogRecord[];
	syslog?: SyslogStatus;
}

const UNREADABLE = "HOPS sent log lines this page can't read. Reload the page.";
const isStr = (v: unknown): v is string => typeof v === 'string';
const isNum = (v: unknown): v is number => typeof v === 'number' && Number.isFinite(v);
const isLevel = (v: unknown): v is LogLevel => isStr(v) && (ORDER as string[]).includes(v);

/** Checks the answer's shape; anything unreadable throws (shown as an error, never as no lines). */
export function parseLogsResponse(raw: unknown): LogsResponse {
	const r = raw as Record<string, unknown> | null;
	if (!r || typeof r !== 'object' || !Array.isArray(r.records)) throw new Error(UNREADABLE);
	if (!isStr(r.startedAt) || !isStr(r.fetchedAt) || !isLevel(r.level)) throw new Error(UNREADABLE);
	if (!isNum(r.capacity) || !isNum(r.dropped) || !isNum(r.buffered) || !isNum(r.matching)) throw new Error(UNREADABLE);
	const records = r.records.map((x) => {
		const rec = x as Record<string, unknown> | null;
		if (!rec || !isStr(rec.time) || !isLevel(rec.level) || !isStr(rec.message)) throw new Error(UNREADABLE);
		const attrs = Array.isArray(rec.attrs)
			? rec.attrs.map((a) => {
					const at = a as Record<string, unknown> | null;
					if (!at || !isStr(at.key) || !isStr(at.value)) throw new Error(UNREADABLE);
					return { key: at.key, value: at.value };
				})
			: [];
		return { time: rec.time, level: rec.level, message: rec.message, attrs };
	});
	const out: LogsResponse = {
		startedAt: r.startedAt,
		fetchedAt: r.fetchedAt,
		capacity: r.capacity,
		dropped: r.dropped,
		buffered: r.buffered,
		matching: r.matching,
		level: r.level,
		records
	};
	if (r.syslog !== undefined && r.syslog !== null) out.syslog = parseSyslog(r.syslog);
	return out;
}

function parseSyslog(raw: unknown): SyslogStatus {
	const s = raw as Record<string, unknown> | null;
	if (!s || typeof s !== 'object' || !isStr(s.target) || !isStr(s.protocol) || !isNum(s.waiting) || !isNum(s.dropped)) throw new Error(UNREADABLE);
	const out: SyslogStatus = { target: s.target, protocol: s.protocol, waiting: s.waiting, dropped: s.dropped };
	for (const k of ['maybeLost', 'notBackfilled'] as const) {
		const v = s[k];
		if (v === undefined) continue;
		if (!isNum(v)) throw new Error(UNREADABLE);
		out[k] = v;
	}
	for (const k of ['lastSentAt', 'failingSince', 'reason', 'detail'] as const) {
		const v = s[k];
		if (v === undefined) continue;
		if (!isStr(v)) throw new Error(UNREADABLE);
		out[k] = v;
	}
	return out;
}

/**
 * A log line's time on screen (the one date module, in the HOPS time zone and the Date and time
 * style): the time with seconds today ("14:03:05"), with its date another day ("17 Nov 2026, 14:03:05").
 */
export function formatTime(iso: string, style?: DateStyle, now: Date = new Date(hopsNow())): string {
	return formatTimeOrDateTime(iso, now, style, true);
}

/** A moment in a sentence on screen ("since HOPS started at 25 Oct 2026, 14:03:05"). */
export function formatWhen(iso: string, style?: DateStyle): string {
	return formatDate(iso, 'dateTimeSeconds', style);
}

/** How a moment is written: on screen (formatWhen) or in the copied/downloaded text (isoStamp). */
type When = (iso: string) => string;

/** A value as in the server's text log: quoted when empty or holding spaces, quotes, = or control characters. */
export function formatValue(v: string): string {
	if (v !== '' && !/[\s"=\\]/.test(v)) return v;
	return JSON.stringify(v);
}

export function formatAttrs(attrs: LogAttr[]): string {
	return attrs.map((a) => `${a.key}=${formatValue(a.value)}`).join(' ');
}

/** A line of the copied or downloaded log: the full instant (isoStamp), level, message and attributes. */
export function formatLine(r: LogRecord): string {
	const attrs = formatAttrs(r.attrs);
	return `${isoStamp(r.time)} ${r.level.toUpperCase().padEnd(5)} ${r.message}${attrs ? ` ${attrs}` : ''}`;
}

/** Levels as the log's lines show them: "WARN, INFO and DEBUG". */
const marks = (levels: LogLevel[]) => levels.map((l) => l.toUpperCase()).join(', ').replace(/, ([^,]*)$/, ' and $1');

export function sinceLine(r: LogsResponse, when: When = formatWhen): string {
	return `Showing lines since HOPS started at ${when(r.startedAt)}.`;
}

export interface LogNotice {
	text: string;
	link?: { href: string; label: string };
}

export const LEVEL_SETTING_LINK = { href: '/settings/global#server', label: 'Settings › Global settings › Server' };

/** What is missing from the lines shown, one sentence each. */
export function logNotices(r: LogsResponse, filter: LogLevel): LogNotice[] {
	const out: LogNotice[] = [];
	if (r.dropped > 0) {
		out.push({ text: `${countWords(r.dropped, 'older line was', 'older lines were')} dropped to stay within the last ${formatCount(r.capacity)}.` });
	}
	const below = ORDER.slice(0, ORDER.indexOf(r.level)).reverse();
	if (below.length) {
		out.push({
			text: `"${LEVEL_SETTING}" is set to "${LEVEL_WORDS[r.level]}", so lines marked ${marks(below)} aren't recorded. Change it in`,
			link: LEVEL_SETTING_LINK
		});
	}
	const hiddenByFilter = r.buffered - r.matching;
	if (filter !== 'debug' && hiddenByFilter > 0) {
		const which = LEVEL_OPTIONS.find((o) => o.value === filter)?.label ?? filter;
		out.push({ text: `The level filter (${which}) hides ${countWords(hiddenByFilter, 'lower-level line', 'lower-level lines')}.` });
	}
	if (r.matching > r.records.length && r.records.length > 0) {
		out.push({ text: `Showing the newest ${formatCount(r.records.length)} of ${formatCount(r.matching)} matching lines.` });
	}
	return out;
}

/** Why nothing is listed (null when lines are listed). */
export function emptyMessage(r: LogsResponse, filter: LogLevel, when: When = formatWhen): string | null {
	if (r.records.length > 0) return null;
	if (r.buffered === 0) return `No log lines recorded yet since ${when(r.startedAt)}.`;
	const which = LEVEL_OPTIONS.find((o) => o.value === filter)?.label ?? filter;
	return `No lines since ${when(r.startedAt)} — the level filter (${which}) hides ${countWords(r.buffered, 'line', 'lines')}.`;
}

/**
 * What a downloaded or copied log says about its lines, made once for every file (review r22, R22-8: tenet 12):
 * when they begin and when they were fetched, each honesty notice (with its link's label), and, when there are no
 * lines, why. Every moment is a full instant (isoStamp, to the millisecond with the zone's offset), whatever the Date
 * and time style, so the file reads, sorts and searches the same for everyone.
 */
export function logNotes(r: LogsResponse, filter: LogLevel): string[] {
	const notes = [
		`HOPS log — ${sinceLine(r, isoStamp)} Fetched at ${isoStamp(r.fetchedAt)}.`,
		...logNotices(r, filter).map((n) => `${n.text}${n.link ? ` ${n.link.label}.` : ''}`)
	];
	const empty = emptyMessage(r, filter, isoStamp);
	if (empty) notes.push(empty);
	return notes;
}

/** The text for Copy and Download: the notes (logNotes), each after "# ", then one line per record. */
export function logText(r: LogsResponse, filter: LogLevel): string {
	return [...logNotes(r, filter).map((n) => `# ${n}`), ...r.records.map(formatLine)].join('\n') + '\n';
}

/** hops-log-<date>-<time>.txt: the one download name rule, with the time (several a day are likely). */
export function downloadFilename(now: Date = new Date()): string {
	return downloadName('log', 'txt', { time: true, now });
}

// ---- JSON (Download JSON) ----

/** The fields every line's object has; an attribute with one of these names is written as attr.<name>. */
const RECORD_FIELDS = new Set(['time', 'level', 'message']);

/** One record as an object: time (RFC 3339, the full instant), level, message, then each attribute as a field. */
export function logObject(r: LogRecord): Record<string, string> {
	// A null-prototype object: an attribute named "constructor", "toString" or "__proto__" is just a name.
	const o: Record<string, string> = Object.assign(Object.create(null) as Record<string, string>, { time: isoStamp(r.time), level: r.level, message: r.message });
	for (const a of r.attrs) {
		let key = RECORD_FIELDS.has(a.key) ? `attr.${a.key}` : a.key;
		// The same name twice keeps both: the second is name#2, and so on.
		if (Object.hasOwn(o, key)) {
			let n = 2;
			while (Object.hasOwn(o, `${key}#${n}`)) n++;
			key = `${key}#${n}`;
		}
		o[key] = a.value;
	}
	return o;
}

/**
 * The JSON file (owner, 2026-12-08: a valid JSON file, "json"): one document, { notes, lines }, of the same lines as
 * the page (its Lines and Level choices). notes are what the text file says in its # header (when the lines begin,
 * what is missing, or that there are none), so nothing is left out silently; lines are one object per record.
 */
export function logJson(r: LogsResponse, filter: LogLevel): string {
	return JSON.stringify({ notes: logNotes(r, filter), lines: r.records.map(logObject) }, null, 2) + '\n';
}

/** hops-log-<date>-<time>.json: the one download name rule, with the time. */
export function jsonFilename(now: Date = new Date()): string {
	return downloadName('log', 'json', { time: true, now });
}

// ---- Sending to a syslog server ----

export const SYSLOG_SETTINGS_LINK = { href: '/settings/global#syslog', label: 'Settings › Global settings › Send logs to a syslog server' };

export interface SyslogLine {
	failing: boolean;
	/** The state in a sentence or two. */
	text: string;
	/** The failure in a sentence with what to do, when it says more than text. */
	detail?: string;
}

const protoName = (p: string) => p.toUpperCase();
const linesWord = (n: number) => countWords(n, 'line');

/**
 * The sender's state on Settings › Logs: "Sending to 192.168.1.5:514 (TLS). Last sent 05:52:24." or
 * "Can't reach 192.168.1.5:514 since 05:40 (nothing is listening at that address). 120 lines waiting, 35 dropped."
 */
export function syslogLine(st: SyslogStatus, when: When): SyslogLine {
	if (st.failingSince) {
		const reason = st.reason || NO_REASON_SHORT;
		let text = `Can't reach ${st.target} since ${when(st.failingSince)} (${reason}). ${linesWord(st.waiting)} waiting`;
		text += st.dropped > 0 ? `, ${formatCount(st.dropped)} dropped.` : '.';
		text += lossText(st);
		text += ' HOPS keeps trying.';
		const plain = `Couldn't connect to ${st.target}: ${reason}.`;
		return { failing: true, text, ...(st.detail && st.detail !== plain ? { detail: st.detail } : {}) };
	}
	let text = `Sending to ${st.target} (${protoName(st.protocol)}). `;
	text += st.lastSentAt ? `Last sent ${when(st.lastSentAt)}.` : 'Nothing sent yet.';
	if (st.dropped > 0) text += ` ${linesWord(st.dropped)} ${st.dropped === 1 ? 'was' : 'were'} dropped while HOPS couldn't send.`;
	text += lossText(st);
	if (st.protocol === 'udp') text += " UDP can't tell whether lines arrived.";
	return { failing: false, text };
}

/** What else didn't (or may not have) reached the server, in sentences; '' when nothing. */
function lossText(st: SyslogStatus): string {
	let t = '';
	const maybe = st.maybeLost ?? 0;
	if (maybe > 0) t += ` ${linesWord(maybe)} sent while the server refused may not have arrived.`;
	const early = st.notBackfilled ?? 0;
	if (early > 0) t += ` ${linesWord(early)} from when HOPS started ${early === 1 ? 'was' : 'were'} no longer kept, so ${early === 1 ? "it wasn't" : "they weren't"} sent.`;
	return t;
}
