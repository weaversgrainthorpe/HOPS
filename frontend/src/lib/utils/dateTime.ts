/**
 * THE one way HOPS shows a date or a time (UI rulebook 54, TENETS.md tenet 12 "Dates, times and
 * numbers"). No other file formats a date by hand: dateTimeGuard.test.ts fails if one does.
 *
 * Shapes (what is shown):
 *   date             18 Nov 2026
 *   dateTime         18 Nov 2026, 14:02
 *   time             14:02
 *   timeSeconds      14:02:33              only where seconds matter (log lines, run output)
 *   dateTimeSeconds  18 Nov 2026, 14:02:33 a log line: its date with the time-with-seconds
 *
 * Styles (how it looks): the one "Date and time style" setting (display.date_style, Settings ›
 * Global settings › Look & motion). Each fixes the date order, the month's look and the 12/24-hour
 * clock together:
 *   named    18 Nov 2026, 14:02  (the default)
 *   numeric  18/11/2026 14:02
 *   iso      2026-11-18 14:02
 *   us       Nov 18, 2026, 2:02 PM
 *
 * Every time is shown in the viewer's own time zone: the server sends instants (RFC 3339) and this
 * module turns them into the browser's local clock. Month names are written here (not by the
 * browser's language), so the same HOPS never shows 18/11 to one viewer and 11/18 to another.
 */
import { writable, get } from 'svelte/store';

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

const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
const pad = (n: number, w = 2) => String(n).padStart(w, '0');

/** How a missing, unreadable or zero time reads, everywhere ("Failing since an unknown time"). */
export const UNKNOWN_TIME = 'an unknown time';

/**
 * A moment as a Date, or null when there is none, it can't be read, or it is a zero value (a Go zero
 * time, 0001-01-01, or the Unix epoch): nothing HOPS shows is from before 2000.
 */
function toDate(when: string | number | Date | null | undefined): Date | null {
	if (when === null || when === undefined || when === '') return null;
	const d = when instanceof Date ? when : new Date(when);
	const t = d.getTime();
	return Number.isNaN(t) || t <= 0 || d.getUTCFullYear() < 2000 ? null : d;
}

/** Whether `when` is a real moment formatDate can show (not missing, unreadable or zero). */
export function isKnownTime(when: string | number | Date | null | undefined): boolean {
	return toDate(when) !== null;
}

function datePart(d: Date, style: DateStyle): string {
	const day = d.getDate();
	const month = d.getMonth();
	const year = d.getFullYear();
	switch (style) {
		case 'numeric':
			return `${pad(day)}/${pad(month + 1)}/${year}`;
		case 'iso':
			return `${year}-${pad(month + 1)}-${pad(day)}`;
		case 'us':
			return `${MONTHS[month]} ${day}, ${year}`;
		default:
			return `${day} ${MONTHS[month]} ${year}`;
	}
}

function timePart(d: Date, style: DateStyle, seconds: boolean): string {
	const s = seconds ? `:${pad(d.getSeconds())}` : '';
	if (style === 'us') {
		const h = d.getHours();
		return `${h % 12 === 0 ? 12 : h % 12}:${pad(d.getMinutes())}${s} ${h < 12 ? 'AM' : 'PM'}`;
	}
	return `${pad(d.getHours())}:${pad(d.getMinutes())}${s}`;
}

/** Between the date and the time: "18 Nov 2026, 14:02", "18/11/2026 14:02". */
const joiner = (style: DateStyle) => (style === 'named' || style === 'us' ? ', ' : ' ');

/**
 * A moment in one of the shapes, in the given style (the setting's when left out), in this
 * browser's time zone. A missing, unreadable or zero time reads as UNKNOWN_TIME, never as raw text,
 * "Invalid Date" or 1970.
 */
export function formatDate(when: string | number | Date | null | undefined, shape: DateShape, style: DateStyle = get(dateStyle)): string {
	const d = toDate(when);
	if (!d) return UNKNOWN_TIME;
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
	now: Date = new Date(),
	style: DateStyle = get(dateStyle),
	seconds = false
): string {
	const d = toDate(when);
	if (!d) return UNKNOWN_TIME;
	const today = sameDay(d, now);
	return formatDate(d, seconds ? (today ? 'timeSeconds' : 'dateTimeSeconds') : today ? 'time' : 'dateTime', style);
}

/**
 * A full, fixed instant for files (the downloaded log): local date and time to the millisecond with
 * the zone's offset, "2026-11-18T14:02:33.123+00:00", whatever the Date and time style. Unreadable:
 * UNKNOWN_TIME.
 */
export function isoStamp(when: string | number | Date | null | undefined): string {
	const d = toDate(when);
	if (!d) return UNKNOWN_TIME;
	const off = -d.getTimezoneOffset();
	const sign = off < 0 ? '-' : '+';
	const zone = `${sign}${pad(Math.floor(Math.abs(off) / 60))}:${pad(Math.abs(off) % 60)}`;
	return `${fileDateStamp(d).slice(0, 10)}T${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}.${pad(d.getMilliseconds(), 3)}${zone}`;
}

/** Now as an RFC 3339 instant, for data kept or sent (never shown): "2026-11-18T14:02:33.123Z". */
export function nowStamp(): string {
	return new Date().toISOString();
}

/** Whether two moments fall on the same day in this browser's time zone. */
export function sameDay(a: Date, b: Date): boolean {
	return a.getFullYear() === b.getFullYear() && a.getMonth() === b.getMonth() && a.getDate() === b.getDate();
}

/** Whole days from a's day to b's day (local calendar days): 0 today, 1 yesterday. */
export function daysBetween(a: Date, b: Date): number {
	const day = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
	return Math.round((day(b) - day(a)) / 86400000);
}

/**
 * A server message that names a moment in the server's own clock (`atText`, e.g. "14:02") with the
 * moment itself (`at`, RFC 3339): the message with that moment in this browser's time and the
 * setting's style instead. Unreadable or missing parts: the message as it came.
 */
export function withLocalTime(text: string, at: unknown, atText: unknown, shape: DateShape = 'dateTime', style?: DateStyle): string {
	if (typeof atText !== 'string' || !atText) return text;
	// A moment HOPS sent but this page can't read: the words say so, never the server's own clock.
	if (typeof at !== 'string' || !toDate(at)) return at === undefined ? text : text.split(atText).join(UNKNOWN_TIME);
	return text.split(atText).join(formatDate(at, shape, style));
}

const plural = (n: number, w: string) => `${n} ${w}${n === 1 ? '' : 's'}`;

/** THE relative time: "just now", "1 minute ago", "12 minutes ago", "3 hours ago", "2 days ago". */
export function agoText(ms: number): string {
	const min = Math.floor(Math.max(0, ms) / 60000);
	if (min < 1) return 'just now';
	if (min < 60) return `${plural(min, 'minute')} ago`;
	const h = Math.floor(min / 60);
	if (h < 24) return `${plural(h, 'hour')} ago`;
	return `${plural(Math.floor(h / 24), 'day')} ago`;
}

/**
 * THE length of time, in words, two units at most (the server's notices say lengths the same way):
 * "40 seconds", "1 minute 5 seconds", "22 minutes", "1 hour 5 minutes", "9 days 2 hours".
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
export function durationSince(since: string | number | Date | null | undefined, now: Date = new Date()): string {
	const d = toDate(since);
	return d ? formatDuration(now.getTime() - d.getTime()) : UNKNOWN_TIME;
}

/** Time left until `until`, rounded down to whole minutes: "about 42 minutes left", "less than a minute left". */
export function timeLeftText(until: string | number | Date | null | undefined, now: number): string {
	const d = toDate(until);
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
 * The date in a downloaded file's name: a fixed, sortable form whatever the setting
 * ("2026-11-18", with "-140305" after it when `time`), in this browser's time.
 */
export function fileDateStamp(now: Date, time = false): string {
	const day = `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`;
	return time ? `${day}-${pad(now.getHours())}${pad(now.getMinutes())}${pad(now.getSeconds())}` : day;
}
