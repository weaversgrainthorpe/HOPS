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

/** A moment as a Date, or null when it can't be read. */
function toDate(when: string | number | Date): Date | null {
	const d = when instanceof Date ? when : new Date(when);
	return Number.isNaN(d.getTime()) ? null : d;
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
 * browser's time zone. Something that can't be read as a date is shown as it came (a string), or
 * as '' (nothing given).
 */
export function formatDate(when: string | number | Date | null | undefined, shape: DateShape, style: DateStyle = get(dateStyle)): string {
	if (when === null || when === undefined || when === '') return '';
	const d = toDate(when);
	if (!d) return typeof when === 'string' ? when : '';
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
	if (typeof at !== 'string' || typeof atText !== 'string' || !atText || !toDate(at)) return text;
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

/** THE length of something that ran: "2.3 s", "1 min 5 s", "1 h 2 min". */
export function formatDuration(ms: number): string {
	const s = Math.max(0, ms) / 1000;
	if (s < 60) return `${s.toFixed(1)} s`;
	const whole = Math.floor(s);
	if (whole < 3600) return `${Math.floor(whole / 60)} min ${whole % 60} s`;
	return `${Math.floor(whole / 3600)} h ${Math.floor((whole % 3600) / 60)} min`;
}

/** A running timer (time so far, not a clock time): 0:07, 12:03, 1:02:03. */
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
