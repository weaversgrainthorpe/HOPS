import { formatDuration } from '$lib/utils/dateTime';
import { formatCount } from '$lib/utils/formatCount';

/**
 * Fixed units of the global settings: the unit is shown as static text after the box (like the byte
 * settings' "MB"), not in the label. A setting with a changeable unit (hours or days) keeps its
 * selector and is not here. Counts have a unit too ("backups", "devices", "sign-ins").
 */
export type UnitWord = 'second' | 'minute' | 'hour' | 'day' | 'backup' | 'device' | 'sign-in';

export const SETTING_UNITS: Readonly<Record<string, UnitWord>> = {
	'http.read_header_timeout_seconds': 'second',
	'http.read_timeout_seconds': 'second',
	'http.write_timeout_seconds': 'second',
	'http.idle_timeout_seconds': 'second',
	'backup.count': 'backup',
	'auth.login_rate_limit_per_min': 'sign-in',
	'editmode.idle_timeout_minutes': 'minute',
	'status.check_interval_minutes': 'minute',
	'status.check_timeout_seconds': 'second',
	'discovery.max_parallel_probes': 'device',
	'discovery.per_host_timeout_seconds': 'second',
	'discovery.max_scan_minutes': 'minute'
};

/** The unit word for a value: "hour" for 1, "hours" for 24 (and for anything that is not exactly 1). */
export function unitText(unit: UnitWord, value: unknown): string {
	const n = typeof value === 'string' && value.trim() === '' ? NaN : Number(value);
	return n === 1 ? unit : `${unit}s`;
}

/** "24 hours", "1 hour", "1,000 backups": a number with its unit, in the one number style. */
export function withUnit(unit: UnitWord, n: number): string {
	return `${formatCount(n)} ${unitText(unit, n)}`;
}

/** Each time unit and how many of it make the next one up. */
const BIGGER: Partial<Record<UnitWord, [UnitWord, number]>> = { second: ['minute', 60], minute: ['hour', 60], hour: ['day', 24] };

/** Each time unit's length in milliseconds. */
const UNIT_MS: Partial<Record<UnitWord, number>> = { second: 1000, minute: 60_000, hour: 3_600_000, day: 86_400_000 };

/** Whether a unit counts things ("backups", "devices", "sign-ins") rather than measuring a length of time. */
export function isCountUnit(unit: UnitWord): boolean {
	return UNIT_MS[unit] === undefined;
}

/**
 * A number with its unit. A length of time is said in THE words for lengths (formatDuration, the same as
 * the server's): 3600 seconds → "1 hour", 1440 minutes → "1 day", 90 seconds → "1 minute 30 seconds".
 * Zero or less is said in its own unit ("0 minutes"); counts stay as they are ("100 backups").
 */
export function bigAmount(unit: UnitWord, n: number): string {
	const ms = UNIT_MS[unit];
	if (ms !== undefined && Number.isFinite(n) && n > 0) return formatDuration(n * ms);
	let u = unit;
	let v = n;
	for (let up = BIGGER[u]; up && v > 0 && v % up[1] === 0; up = BIGGER[u]) {
		v /= up[1];
		u = up[0];
	}
	return withUnit(u, v);
}

export type AmountParse = { ok: true; value: number } | { ok: false; error: string };

/** The amount of a tick-box setting, typed while ticked: a whole number of at least 1 and at most max. */
export function parseAmount(text: unknown, bounds: { max?: number }): AmountParse {
	const raw = text === null || text === undefined ? '' : String(text).trim();
	if (!/^\d+$/.test(raw)) return { ok: false, error: 'Enter a whole number' };
	const n = Number(raw);
	if (n < 1) return { ok: false, error: 'Must be at least 1 (untick it to turn it off)' };
	if (bounds.max && n > bounds.max) return { ok: false, error: `Can be at most ${formatCount(bounds.max)}` };
	return { ok: true, value: n };
}

/** Settings whose tick-on amount is ruled, in stored units (idle sign-out: 24 hours, shown as 1 day). */
const TICK_ON_AMOUNT: Readonly<Record<string, number>> = { 'auth.session_idle_hours': 24 };

/**
 * The amount to offer when a tick-box ("0 means off") setting is ticked on: what it was (`current`) if that is a
 * real amount, else the setting's ruled amount (idle sign-out: 1 day), else its own default if that is not 0
 * (edit mode: 15), else 1, the smallest amount it can have. One rule for the global page and a dashboard's own override.
 */
export function zeroOffOnAmount(def: { default: string; key?: string }, current?: unknown): number {
	const cur = current === null || current === undefined || String(current).trim() === '' ? NaN : Number(current);
	if (cur > 0) return cur;
	const ruled = def.key ? TICK_ON_AMOUNT[def.key] : undefined;
	if (ruled) return ruled;
	const d = Number(def.default);
	return d > 0 ? d : 1;
}

/**
 * Why an amount typed into an AmountField can't be used, or null when it can (UI rulebook 21, audit D16).
 * The sentence always states the range, and the value is never clamped: an out-of-range amount is refused.
 * `optional`: an empty box is fine (it means "use the setting above this one").
 */
export function amountProblem(
	text: unknown,
	bounds: { min: number; max?: number; decimal?: boolean; optional?: boolean; unit?: string; plain?: boolean }
): string | null {
	const raw = text === null || text === undefined ? '' : String(text).trim();
	if (raw === '' && bounds.optional) return null;
	const kind = (bounds.decimal ? 'a number' : 'a whole number') + (bounds.unit ? ` of ${bounds.unit}` : '');
	// The one number style (Ruling R30: "5 to 3,600"); `plain` for a number that isn't a count (a port: 65535).
	const num = (n: number) => (bounds.plain ? String(n) : formatCount(n));
	const range = bounds.max !== undefined ? ` from ${num(bounds.min)} to ${num(bounds.max)}` : `, ${num(bounds.min)} or more`;
	const ok = bounds.decimal ? /^\d+(\.\d+)?$/.test(raw) : /^\d+$/.test(raw);
	const n = Number(raw);
	if (!ok || n < bounds.min || (bounds.max !== undefined && n > bounds.max)) return `Enter ${kind}${range}.`;
	return null;
}

/**
 * An amount box's width for a setting: sized to its largest value (its max, min or default), so the boxes of
 * Settings › Global settings and Edit dashboard › Settings are the same width for the same setting. With no
 * largest value to go by, room for six digits.
 */
export function numberWidth(s?: { max?: number; min?: number; default?: string }): string {
	const floor = s?.max ? 3 : 6;
	const digits = Math.max(String(s?.max ?? '').length, String(s?.min ?? '').length, String(s?.default ?? '').length, floor);
	return `calc(${digits}ch + 3.5rem)`;
}
