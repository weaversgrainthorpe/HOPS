/**
 * THE one way HOPS shows a date or a time (UI rulebook 54, TENETS.md tenets 12 "Dates, times and
 * numbers" and 13 "One time zone"). No other file formats a date by hand: dateTimeGuard.test.ts fails
 * if one does, and the one-time-zone guard fails if this module reads the browser's own zone.
 *
 * Shapes (what is shown):
 *   date             18 Nov 2026
 *   dateTime         18 Nov 2026, 14:02
 *   time             14:02
 *   timeSeconds      14:02:33              the log viewer only (a line of today)
 *   dateTimeSeconds  18 Nov 2026, 14:02:33 the log viewer and a backup's time (backupTime)
 *
 * Seconds are shown in the log viewer and for backups, always, and nowhere else (owner, 2026-12-05: "Minutes;
 * seconds in logs and backups"; TENETS.md tenet 12): every other moment is to the minute.
 *
 * Styles (how it looks): the one "Date and time style" setting (display.date_style, Settings ›
 * Global settings › Look & motion). Each fixes the date order, the month's look and the 12/24-hour
 * clock together:
 *   named    18 Nov 2026, 14:02  (the default)
 *   numeric  18/11/2026 14:02
 *   iso      2026-11-18 14:02
 *   us       Nov 18, 2026, 2:02 PM
 *
 * Every time is shown in the HOPS time zone (Settings › Global settings › Time zone), for every viewer,
 * never the browser's own: the server sends instants (RFC 3339, UTC with a Z) and the zone with every
 * config read, and this module turns an instant into that zone's clock with the browser's own zone
 * data (Intl, which works offline). Month names are written here (not by the browser's language), so
 * the same HOPS never shows 18/11 to one viewer and 11/18 to another.
 */
import { writable, readable, get } from 'svelte/store';
import { createSubscriber } from 'svelte/reactivity';
import { formatCount } from './formatCount';

export type DateStyle = 'named' | 'numeric' | 'iso' | 'us';
export type DateShape = 'date' | 'dateTime' | 'time' | 'timeSeconds' | 'dateTimeSeconds';

/** The setting's choices, in the order Settings lists them. */
export const DATE_STYLES: readonly DateStyle[] = ['named', 'numeric', 'iso', 'us'];
export const DEFAULT_DATE_STYLE: DateStyle = 'named';

/** A stored value, or null when it isn't one of the four. */
export function dateStyleValue(v: unknown): DateStyle | null {
	return typeof v === 'string' && (DATE_STYLES as readonly string[]).includes(v) ? (v as DateStyle) : null;
}

/**
 * The style in use: the server's setting, from every config read (public dashboards too) and from
 * Global settings as it loads and saves. Until HOPS has sent it: the default.
 */
export const dateStyle = writable<DateStyle>(DEFAULT_DATE_STYLE);

/**
 * The HOPS time zone (an IANA name, "Europe/London"): from every config read (public dashboards too)
 * and from Global settings as it loads and saves (setHopsTimeZone). Until HOPS has sent it: UTC.
 */
export const hopsTimeZone = writable<string>('UTC');

/**
 * Set when this browser has no data for the HOPS time zone (a very old browser): times are then shown
 * in UTC, and this says so (the page shows it once, never silently). null when the zone is in use.
 */
export const zoneProblem = writable<string | null>(null);

// One formatter per zone, made once (a Pi Zero's browser never builds one per date shown). null: this
// browser doesn't know the zone.
const formatters = new Map<string, Intl.DateTimeFormat | null>();
function formatterFor(zone: string): Intl.DateTimeFormat | null {
	if (!formatters.has(zone)) {
		let f: Intl.DateTimeFormat | null = null;
		try {
			f = new Intl.DateTimeFormat('en-GB', {
				timeZone: zone,
				numberingSystem: 'latn',
				hourCycle: 'h23',
				year: 'numeric',
				month: 'numeric',
				day: 'numeric',
				hour: 'numeric',
				minute: 'numeric',
				second: 'numeric'
			});
		} catch {
			f = null;
		}
		formatters.set(zone, f);
	}
	return formatters.get(zone) ?? null;
}

/**
 * Use `zone` (what HOPS sent) as the HOPS time zone. A zone this browser can't show is never used
 * quietly: times are shown in UTC and zoneProblem says so. Anything that isn't a zone name is
 * ignored (the zone in use stays) and logged: a page from another version.
 */
export function setHopsTimeZone(zone: unknown): void {
	if (typeof zone !== 'string' || zone === '') {
		if (zone !== undefined) console.error('HOPS sent a time zone this page can\'t read', zone);
		return;
	}
	if (formatterFor(zone)) {
		zoneProblem.set(null);
		hopsTimeZone.set(zone);
		return;
	}
	zoneProblem.set(
		`This browser can't show times in HOPS's time zone, ${zone}, so it shows them in UTC. Update the browser to see them in ${zone}.`
	);
	hopsTimeZone.set('UTC');
}

// Every shown date re-renders when the zone changes (a running page's next config read): formatDate
// and its sisters call this, which makes the template or $derived that called them depend on the zone.
const trackZone = createSubscriber((update) => hopsTimeZone.subscribe(() => update()));

/** A moment's calendar and clock in the HOPS time zone. */
interface Parts {
	year: number;
	month: number; // 1–12
	day: number;
	hour: number; // 0–23
	minute: number;
	second: number;
}

function partsOf(d: Date): Parts {
	trackZone();
	return partsWith(formatterFor(get(hopsTimeZone)) ?? formatterFor('UTC')!, d);
}

/** A moment's calendar and clock through one zone's formatter. */
function partsWith(f: Intl.DateTimeFormat, d: Date): Parts {
	const out: Record<string, number> = {};
	for (const p of f.formatToParts(d)) if (p.type !== 'literal') out[p.type] = Number(p.value);
	// An old engine may say 24 for midnight even with h23.
	return { year: out.year, month: out.month, day: out.day, hour: out.hour % 24, minute: out.minute, second: out.second };
}

/** A calendar day as a whole number of days (for counting days between two). */
const dayOf = (p: Parts) => Math.round(Date.UTC(p.year, p.month - 1, p.day) / 86400000);

/** The moment's day in the HOPS time zone as a whole number of days. */
function dayNumber(d: Date): number {
	return dayOf(partsOf(d));
}

// "Today" for a list of values (Settings › Logs asks once per line): worked out once per zone and second.
let todayCache = { zone: '', second: NaN, day: 0 };
function todayNumber(now: Date): number {
	trackZone();
	const zone = get(hopsTimeZone);
	const second = Math.floor(now.getTime() / 1000);
	if (todayCache.zone !== zone || todayCache.second !== second) todayCache = { zone, second, day: dayNumber(now) };
	return todayCache.day;
}

const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
const pad = (n: number, w = 2) => String(n).padStart(w, '0');

/** How a missing, unreadable or zero time reads, everywhere ("Failing since an unknown time"). */
export const UNKNOWN_TIME = 'an unknown time';

/** A date and time with no zone: SQLite's own way of writing UTC. */
const UNMARKED = /^\d{4}-\d{2}-\d{2}[ T]\d{2}:\d{2}(:\d{2}(\.\d+)?)?$/;

/**
 * THE reader of a moment HOPS sent (or the page made): a Date, or null when there is none, it can't be
 * read, or it is a zero value (a Go zero time, 0001-01-01, or the Unix epoch): nothing HOPS shows is
 * from before 2000. Every page reads HOPS's times through it, so an unmarked one is always UTC.
 */
export function toMoment(when: string | number | Date | null | undefined): Date | null {
	if (when === null || when === undefined || when === '') return null;
	// SQLite's own form ("2026-11-25 04:20:57", from a row an older HOPS wrote) has no zone, and a browser
	// would read it as its own local time: it is UTC, so it is read as UTC.
	if (typeof when === 'string' && UNMARKED.test(when)) when = `${when.replace(' ', 'T')}Z`;
	const d = when instanceof Date ? when : new Date(when);
	const t = d.getTime();
	return Number.isNaN(t) || t <= 0 || d.getUTCFullYear() < 2000 ? null : d;
}

/**
 * THE look of a backup's time, wherever one is said (its row, the toasts, the questions, Clean up now's list,
 * Database check's list, a message from HOPS that names a backup): its date and time to the second, always, in the
 * Date and time style and the HOPS time zone (owner, 2026-12-05: "Minutes; seconds in logs and backups"). No
 * screen picks a backup's shape itself.
 */
export function backupTime(when: string | number | Date | null | undefined, style: DateStyle = get(dateStyle)): string {
	return formatDate(when, 'dateTimeSeconds', style);
}

/** Whether `when` is a real moment formatDate can show (not missing, unreadable or zero). */
export function isKnownTime(when: string | number | Date | null | undefined): boolean {
	return toMoment(when) !== null;
}

function datePart(p: Parts, style: DateStyle): string {
	const { day, month, year } = p;
	switch (style) {
		case 'numeric':
			return `${pad(day)}/${pad(month)}/${year}`;
		case 'iso':
			return `${year}-${pad(month)}-${pad(day)}`;
		case 'us':
			return `${MONTHS[month - 1]} ${day}, ${year}`;
		default:
			return `${day} ${MONTHS[month - 1]} ${year}`;
	}
}

function timePart(p: Parts, style: DateStyle, seconds: boolean): string {
	const s = seconds ? `:${pad(p.second)}` : '';
	if (style === 'us') {
		const h = p.hour;
		return `${h % 12 === 0 ? 12 : h % 12}:${pad(p.minute)}${s} ${h < 12 ? 'AM' : 'PM'}`;
	}
	return `${pad(p.hour)}:${pad(p.minute)}${s}`;
}

/** Between the date and the time: "18 Nov 2026, 14:02", "18/11/2026 14:02". */
const joiner = (style: DateStyle) => (style === 'named' || style === 'us' ? ', ' : ' ');

/**
 * A moment in one of the shapes, in the given style (the setting's when left out), in the HOPS time
 * zone. A missing, unreadable or zero time reads as UNKNOWN_TIME, never as raw text, "Invalid Date" or
 * 1970. Twin of the server's hopstime.FormatMoment (backend/internal/hopstime/format.go), which writes a report's
 * file in the notice's words; shared cases: backend/internal/hopstime/testdata/date_time_cases.json.
 */
export function formatDate(when: string | number | Date | null | undefined, shape: DateShape, style: DateStyle = get(dateStyle)): string {
	const t = toMoment(when);
	return t ? formatParts(partsOf(t), shape, style) : UNKNOWN_TIME;
}

/** Whether this browser can show times in `zone` (a very old browser may not know a newer zone). */
export function browserKnowsZone(zone: string): boolean {
	return formatterFor(zone) !== null;
}

/**
 * How far ahead of UTC `zone` is at a moment, in minutes (-300 for New York in winter), as this browser knows it; null
 * when it doesn't know the zone. Only for the Time zone row's words about a zone the map's own data doesn't list
 * (zoneMap.ts zoneHoursOf): the map's shading and words come from HOPS's data, never from this.
 */
export function zoneOffsetAt(when: number, zone: string): number | null {
	const f = formatterFor(zone);
	if (!f) return null;
	const t = Math.floor(when / 1000) * 1000;
	const p = partsWith(f, new Date(t));
	return Math.round((Date.UTC(p.year, p.month - 1, p.day, p.hour, p.minute, p.second) - t) / 60000);
}

/**
 * Every offset from UTC (minutes, smallest first) `zone` has in the year of `now` (UTC's year), as this browser knows
 * it: read at noon UTC on the 1st and 15th of each month. null when it doesn't know the zone. Same use as zoneOffsetAt.
 */
export function zoneOffsetsInYear(zone: string, now: number): number[] | null {
	const year = new Date(now).getUTCFullYear();
	const seen = new Set<number>();
	for (let m = 0; m < 12; m++) {
		for (const d of [1, 15]) {
			const o = zoneOffsetAt(Date.UTC(year, m, d, 12), zone);
			if (o === null) return null;
			seen.add(o);
		}
	}
	return [...seen].sort((a, b) => a - b);
}

/** A moment's parts (worked out once) in one of the shapes and styles. */
function formatParts(d: Parts, shape: DateShape, style: DateStyle): string {
	switch (shape) {
		case 'date':
			return datePart(d, style);
		case 'time':
			return timePart(d, style, false);
		case 'timeSeconds':
			return timePart(d, style, true);
		case 'dateTimeSeconds':
			return `${datePart(d, style)}${joiner(style)}${timePart(d, style, true)}`;
		default:
			return `${datePart(d, style)}${joiner(style)}${timePart(d, style, false)}`;
	}
}

/**
 * The time alone when the moment is today, else the date and time ("14:02" / "17 Nov 2026, 14:02"):
 * for "since …" and "checked …" moments that are usually today but may not be. With `seconds` (log
 * lines): "14:02:33" today, "17 Nov 2026, 14:02:33" another day.
 */
export function formatTimeOrDateTime(
	when: string | number | Date | null | undefined,
	now: Date = new Date(hopsNow()),
	style: DateStyle = get(dateStyle),
	seconds = false
): string {
	const d = toMoment(when);
	if (!d) return UNKNOWN_TIME;
	// The value's parts once, for both "is it today?" and the words.
	const p = partsOf(d);
	const today = dayOf(p) === todayNumber(now);
	return formatParts(p, seconds ? (today ? 'timeSeconds' : 'dateTimeSeconds') : today ? 'time' : 'dateTime', style);
}

/**
 * A full, fixed instant for files (the downloaded log): the date and time in the HOPS time zone to the
 * millisecond, with that zone's offset, "2026-11-18T14:02:33.123+00:00", whatever the Date and time
 * style. Unreadable: UNKNOWN_TIME.
 */
export function isoStamp(when: string | number | Date | null | undefined): string {
	const d = toMoment(when);
	if (!d) return UNKNOWN_TIME;
	const p = partsOf(d);
	const ms = ((d.getTime() % 1000) + 1000) % 1000;
	// The zone's offset at that moment: its clock, read as if it were UTC, less the moment itself.
	const off = Math.round((Date.UTC(p.year, p.month - 1, p.day, p.hour, p.minute, p.second, ms) - d.getTime()) / 60000);
	const sign = off < 0 ? '-' : '+';
	const zone = `${sign}${pad(Math.floor(Math.abs(off) / 60))}:${pad(Math.abs(off) % 60)}`;
	return `${p.year}-${pad(p.month)}-${pad(p.day)}T${pad(p.hour)}:${pad(p.minute)}:${pad(p.second)}.${pad(ms, 3)}${zone}`;
}

// HOPS's own clock, as this page last heard it: how far it is ahead of this browser's (ms). Every
// answer from HOPS says its time (the HTTP Date header, noteServerClock), so a gap between a moment
// HOPS sent and "now" is worked out on HOPS's clock, never this browser's against HOPS's (tenet 13).
let serverAhead = 0;
/** Whether an answer from HOPS has said its time yet (until then hopsNow() is only this browser's clock). */
let serverClockKnown = false;

/** HOPS's clock said `serverMs` when this browser's said `browserMs` (an answer's Date header). */
export function noteServerClock(serverMs: number, browserMs: number = Date.now()): void {
	if (!Number.isFinite(serverMs) || serverMs <= 0) return;
	const ahead = serverMs - browserMs;
	// The minute's turn is HOPS's: a newly heard clock (or one that moved) is said at once, and the turn re-timed.
	const moved = !serverClockKnown || Math.abs(ahead - serverAhead) >= 1000;
	serverAhead = ahead;
	serverClockKnown = true;
	if (moved) turnMinute();
}

/** Whether HOPS has said its time to this page yet: a "now" shown as HOPS's (the Time zone row) needs it. */
export function hopsClockKnown(): boolean {
	return serverClockKnown;
}

/** Test hook: forget HOPS's clock (as a page that has heard nothing from HOPS yet). */
export function forgetServerClock(): void {
	serverAhead = 0;
	serverClockKnown = false;
	turnMinute();
}

/** A Date header's moment, read into noteServerClock; anything else is ignored. */
export function noteServerDateHeader(header: string | null | undefined): void {
	if (header) noteServerClock(Date.parse(header));
}

/**
 * "Now" on HOPS's clock (ms): for any gap from a moment HOPS sent ("checked 3 minutes ago", "failing for
 * 2 days", "last seen", a run's time so far). The browser's own Date.now() is only for moments the page
 * made itself.
 */
export function hopsNow(): number {
	return Date.now() + serverAhead;
}

// The minute's turn on HOPS's clock: ONE timer for the whole page, running only while something shows a time that moves
// on each minute (the Time zone row and its map), set for the next turn each time (never an animation loop: Pi Zero).
let minuteSet: ((v: number | null) => void) | null = null;
let minuteTimer: ReturnType<typeof setTimeout> | undefined;
function turnMinute(): void {
	if (minuteTimer !== undefined) clearTimeout(minuteTimer);
	minuteTimer = undefined;
	if (!minuteSet) return;
	const now = hopsNow();
	minuteSet(serverClockKnown ? now : null);
	// A timer that fires a little early finds the old minute and is set again for the few ms left.
	minuteTimer = setTimeout(turnMinute, 60_000 - (((now % 60_000) + 60_000) % 60_000));
}

/**
 * "Now" on HOPS's clock (ms), moving on at each turn of HOPS's minute, for a time shown in hh:mm that stays right while
 * the page is open; null while HOPS hasn't said its time (then no time is shown: never this browser's clock as HOPS's).
 */
export const hopsMinute = readable<number | null>(null, (set) => {
	minuteSet = set;
	turnMinute();
	return () => {
		minuteSet = null;
		turnMinute();
	};
});

/**
 * A moment's time (hh:mm, in the Date and time style) in another zone than the HOPS time zone: only for the screen that
 * compares time zones (tenet 13's one exception: Settings › Global settings › Time zone, choosing the zone). null when
 * this browser can't show times in that zone.
 */
export function formatTimeInZone(when: number, zone: string, style: DateStyle = get(dateStyle)): string | null {
	const f = formatterFor(zone);
	return f ? timePart(partsWith(f, new Date(when)), style, false) : null;
}

/** A moment's time (hh:mm, in the style) at an offset from UTC, in minutes: the same screen's hours on its map. */
export function formatTimeAtOffset(when: number, offset: number, style: DateStyle = get(dateStyle)): string {
	return timePart(partsWith(formatterFor('UTC')!, new Date(when + offset * 60_000)), style, false);
}

/** A moment's day ("MM-DD") at an offset from UTC, in minutes: the form the time zone map's summer-time dates are in. */
export function monthDayAtOffset(when: number, offset: number): string {
	const p = partsWith(formatterFor('UTC')!, new Date(when + offset * 60_000));
	return `${pad(p.month)}-${pad(p.day)}`;
}

/** Now as an RFC 3339 instant, for data kept or sent (never shown): "2026-11-18T14:02:33.123Z". */
export function nowStamp(): string {
	return new Date().toISOString();
}

/**
 * A moment HOPS sent (an answer's HTTP Date header, say) as an RFC 3339 instant in UTC with a Z, for data kept (never
 * shown); null when there is none or it can't be read as a moment (toMoment), never a made-up one.
 */
export function momentStamp(when: string | number | Date | null | undefined): string | null {
	return toMoment(when)?.toISOString() ?? null;
}

/** Whether two moments fall on the same day in the HOPS time zone. */
export function sameDay(a: Date, b: Date): boolean {
	return dayNumber(a) === dayNumber(b);
}

/** Whole days from a's day to b's day (calendar days in the HOPS time zone): 0 today, 1 yesterday. */
export function daysBetween(a: Date, b: Date): number {
	return dayNumber(b) - dayNumber(a);
}

/**
 * A server message that marks where a moment goes (`atText`, the mark HOPS sends in place of a time: it writes
 * none itself) with the moment itself (`at`, RFC 3339): the message with that moment there, in the setting's style.
 * Unreadable or missing parts: the message as it came.
 */
export function withLocalTime(text: string, at: unknown, atText: unknown, shape: DateShape = 'dateTime', style?: DateStyle): string {
	if (typeof atText !== 'string' || !atText) return text;
	// A moment HOPS sent but this page can't read: the words say so, never the server's own clock.
	if (typeof at !== 'string' || !toMoment(at)) return at === undefined ? text : text.split(atText).join(UNKNOWN_TIME);
	return text.split(atText).join(formatDate(at, shape, style));
}

/**
 * withLocalTime for a backup's time a text names (a restore that failed names its backup's): with its seconds, as
 * backupTime shows every backup's time, so no screen picks a backup's shape itself.
 */
export function withBackupTime(text: string, at: unknown, atText: unknown, style?: DateStyle): string {
	return withLocalTime(text, at, atText, 'dateTimeSeconds', style);
}

/** A counted unit in the one number style (Ruling R30): "1 day", "1,825 days". */
const plural = (n: number, w: string) => `${formatCount(n)} ${w}${n === 1 ? '' : 's'}`;

/**
 * THE relative time: "just now", "1 minute ago", "12 minutes ago", "3 hours ago", "2 days ago".
 * The one named exception to the shared wording for lengths of time (formatDuration, hopstime.DurationWords):
 * an age keeps ONE rough unit, rounded down, so it reads at a glance (owner, 2026-11-28: "Keep one rough unit
 * (Recommended)"). Don't make it say two units: a length of time that isn't an age uses formatDuration.
 */
export function agoText(ms: number): string {
	const min = Math.floor(Math.max(0, ms) / 60000);
	if (min < 1) return 'just now';
	if (min < 60) return `${plural(min, 'minute')} ago`;
	const h = Math.floor(min / 60);
	if (h < 24) return `${plural(h, 'hour')} ago`;
	return `${plural(Math.floor(h / 24), 'day')} ago`;
}

/**
 * THE length of time, in words, two units at most, largest first (owner, 2026-11-28: "One shared wording"):
 * "40 seconds", "1 minute 5 seconds", "22 minutes", "1 hour 5 minutes", "9 days 2 hours". The server's
 * messages say lengths with the same words. Twin of the server's hopstime.DurationWords; shared cases:
 * backend/internal/hopstime/testdata/duration_cases.json.
 */
export function formatDuration(ms: number): string {
	const s = Math.max(0, Math.floor((Number.isFinite(ms) ? ms : 0) / 1000));
	const two = (a: number, aw: string, b: number, bw: string) => (b ? `${plural(a, aw)} ${plural(b, bw)}` : plural(a, aw));
	if (s < 60) return plural(s, 'second');
	if (s < 3600) return two(Math.floor(s / 60), 'minute', s % 60, 'second');
	if (s < 86400) return two(Math.floor(s / 3600), 'hour', Math.floor((s % 3600) / 60), 'minute');
	return two(Math.floor(s / 86400), 'day', Math.floor((s % 86400) / 3600), 'hour');
}

/** A length set in minutes ("Stop after"): the duration shape, "1 hour 30 minutes". */
export function formatMinutes(minutes: number): string {
	return formatDuration(minutes * 60000);
}

/** How long since `since` ("for 9 days 2 hours"); UNKNOWN_TIME when it can't be read. */
export function durationSince(since: string | number | Date | null | undefined, now: Date = new Date(hopsNow())): string {
	const d = toMoment(since);
	return d ? formatDuration(now.getTime() - d.getTime()) : UNKNOWN_TIME;
}

/** Time left until `until`, rounded down to whole minutes: "about 42 minutes left", "less than a minute left". */
export function timeLeftText(until: string | number | Date | null | undefined, now: number): string {
	const d = toMoment(until);
	const m = d ? Math.floor((d.getTime() - now) / 60000) : NaN;
	if (Number.isNaN(m) || m < 1) return 'less than a minute left';
	return `about ${formatMinutes(m)} left`;
}

/** THE ticking timer while something runs (time so far, never a finished length): 0:07, 12:03, 1:02:03. */
export function formatElapsed(ms: number): string {
	const t = Math.max(0, Math.floor(ms / 1000));
	const h = Math.floor(t / 3600);
	const m = Math.floor((t % 3600) / 60);
	return h > 0 ? `${h}:${pad(m)}:${pad(t % 60)}` : `${m}:${pad(t % 60)}`;
}

/**
 * The date in a downloaded file's name: a fixed, sortable form whatever the setting ("2026-11-18", the day in the
 * HOPS time zone). With `time` (several a day: a log, a backup) the name carries the time too ("2026-11-18-140305"),
 * also in the HOPS time zone, as the screen shows it, with no zone letter (owner, 2026-12-05: "HOPS's time zone, as on
 * screen"; tenet 13). Part of downloadName (download.ts), whose shared cases its Go twin runs too.
 */
export function fileDateStamp(now: Date, time = false): string {
	const p = partsOf(now);
	const day = `${p.year}-${pad(p.month)}-${pad(p.day)}`;
	return time ? `${day}-${pad(p.hour)}${pad(p.minute)}${pad(p.second)}` : day;
}
