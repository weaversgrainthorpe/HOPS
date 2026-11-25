/**
 * Settings › Logs: reading GET /api/logs and saying, in words, what the lines are and what is
 * missing from them (lines from before this start, lines dropped when the buffer filled, levels
 * the configured log level never records, lines the filter or the line count hides).
 */
import { formatDate, formatTimeOrDateTime, isoStamp, hopsNow, type DateStyle } from '$lib/utils/dateTime';
import { downloadName } from '$lib/utils/download';
import { formatCount } from '$lib/utils/formatCount';
import { NO_REASON_SHORT } from '$lib/utils/errors';

export type LogLevel = 'error' | 'warn' | 'info' | 'debug';
export type LineLimit = 100 | 500 | 1000 | 'all';

export const LEVEL_OPTIONS: ReadonlyArray<{ value: LogLevel; label: string }> = [
	{ value: 'debug', label: 'Everything (debug)' },
	{ value: 'info', label: 'Normal and above' },
	{ value: 'warn', label: 'Warnings and errors' },
	{ value: 'error', label: 'Errors only' }
];
export const LIMIT_OPTIONS: ReadonlyArray<{ value: LineLimit; label: string }> = [
	{ value: 100, label: 'Last 100' },
	{ value: 500, label: 'Last 500' },
	{ value: 1000, label: 'Last 1000' },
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

const cap = (l: LogLevel) => l.charAt(0).toUpperCase() + l.slice(1);
const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;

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
		out.push({ text: `${plural(r.dropped, 'older line was', 'older lines were')} dropped to stay within the last ${r.capacity}.` });
	}
	const below = ORDER.slice(0, ORDER.indexOf(r.level)).reverse();
	if (below.length) {
		out.push({
			text: `Log level is ${cap(r.level)}, so ${below.join('/')} lines aren't recorded — change it in`,
			link: LEVEL_SETTING_LINK
		});
	}
	const hiddenByFilter = r.buffered - r.matching;
	if (filter !== 'debug' && hiddenByFilter > 0) {
		const which = LEVEL_OPTIONS.find((o) => o.value === filter)?.label ?? filter;
		out.push({ text: `The level filter (${which}) hides ${plural(hiddenByFilter, 'lower-level line', 'lower-level lines')}.` });
	}
	if (r.matching > r.records.length && r.records.length > 0) {
		out.push({ text: `Showing the newest ${r.records.length} of ${r.matching} matching lines.` });
	}
	return out;
}

/** Why nothing is listed (null when lines are listed). */
export function emptyMessage(r: LogsResponse, filter: LogLevel, when: When = formatWhen): string | null {
	if (r.records.length > 0) return null;
	if (r.buffered === 0) return `No log lines recorded yet since ${when(r.startedAt)}.`;
	const which = LEVEL_OPTIONS.find((o) => o.value === filter)?.label ?? filter;
	return `No lines since ${when(r.startedAt)} — the level filter (${which}) hides ${plural(r.buffered, 'line', 'lines')}.`;
}

/**
 * The text for Copy and Download: a header saying what the lines are, then one line per record. Every
 * moment is a full instant (isoStamp, to the millisecond with the zone's offset), whatever the Date and
 * time style, so the file reads, sorts and searches the same for everyone.
 */
export function logText(r: LogsResponse, filter: LogLevel): string {
	const notices = logNotices(r, filter).map((n) => `# ${n.text}${n.link ? ` ${n.link.label}` : ''}${n.link ? '.' : ''}`);
	const head = [`# HOPS log — ${sinceLine(r, isoStamp)} Fetched at ${isoStamp(r.fetchedAt)}.`, ...notices];
	const empty = emptyMessage(r, filter, isoStamp);
	const body = empty ? [`# ${empty}`] : r.records.map(formatLine);
	return [...head, ...body].join('\n') + '\n';
}

/** hops-log-<date>-<time>.txt: the one download name rule, with the time (several a day are likely). */
export function downloadFilename(now: Date = new Date()): string {
	return downloadName('log', 'txt', { time: true, now });
}

// ---- JSON Lines (Download JSON Lines) ----

/** The fields every JSON Lines object has; an attribute with one of these names is written as attr.<name>. */
const JSONL_FIELDS = new Set(['time', 'level', 'message', 'hops_note']);

/** One record as a JSON object: time (RFC 3339, the full instant), level, message, then each attribute as a field. */
export function jsonLine(r: LogRecord): string {
	// A null-prototype object: an attribute named "constructor" or "toString" is just a name.
	const o: Record<string, string> = Object.assign(Object.create(null) as Record<string, string>, { time: isoStamp(r.time), level: r.level, message: r.message });
	for (const a of r.attrs) {
		let key = JSONL_FIELDS.has(a.key) ? `attr.${a.key}` : a.key;
		// The same name twice keeps both: the second is name#2, and so on.
		if (Object.hasOwn(o, key)) {
			let n = 2;
			while (Object.hasOwn(o, `${key}#${n}`)) n++;
			key = `${key}#${n}`;
		}
		o[key] = a.value;
	}
	return JSON.stringify(o);
}

/**
 * The JSON Lines file: one JSON object per line, the same lines as the page (its Lines and Level
 * choices). What the text file says in its # header (when the lines begin, what is missing) comes
 * first, as objects marked "hops_note": true, timed when the lines were fetched, so nothing is left
 * out silently.
 */
export function logJsonLines(r: LogsResponse, filter: LogLevel): string {
	const note = (message: string) => JSON.stringify({ time: isoStamp(r.fetchedAt), level: 'info', message, hops_note: true });
	const notes = [
		`HOPS log: ${sinceLine(r, isoStamp)} Fetched at ${isoStamp(r.fetchedAt)}.`,
		...logNotices(r, filter).map((n) => `${n.text}${n.link ? ` ${n.link.label}.` : ''}`)
	];
	const empty = emptyMessage(r, filter, isoStamp);
	if (empty) notes.push(empty);
	return [...notes.map(note), ...r.records.map(jsonLine)].join('\n') + '\n';
}

/** hops-log-<date>-<time>.jsonl: the one download name rule, with the time. */
export function jsonlFilename(now: Date = new Date()): string {
	return downloadName('log', 'jsonl', { time: true, now });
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
const linesWord = (n: number) => `${formatCount(n)} ${n === 1 ? 'line' : 'lines'}`;

/**
 * The sender's state on Settings › Logs: "Sending to 192.168.1.5:514 (TLS). Last sent 05:52:24." or
 * "Can't reach 192.168.1.5:514 since 05:40 (connection refused). 120 lines waiting, 35 dropped."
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
