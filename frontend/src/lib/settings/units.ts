/**
 * Fixed units of the global settings: the unit is shown as static text after the box (like the byte
 * settings' "MB"), not in the label. A setting with a changeable unit (hours or days) keeps its
 * selector and is not here. "Failed sign-ins allowed per minute" is a plain count and is not here.
 */
export type UnitWord = 'second' | 'minute' | 'hour' | 'day';

export const SETTING_UNITS: Readonly<Record<string, UnitWord>> = {
	'http.read_header_timeout_seconds': 'second',
	'http.read_timeout_seconds': 'second',
	'http.write_timeout_seconds': 'second',
	'http.idle_timeout_seconds': 'second',
	'backup.keep_days': 'day',
	'auth.session_lifetime_hours': 'hour',
	'editmode.idle_timeout_minutes': 'minute',
	'status.check_interval_minutes': 'minute',
	'status.check_timeout_seconds': 'second',
	'discovery.per_host_timeout_seconds': 'second',
	'discovery.max_scan_minutes': 'minute'
};

/** The unit word for a value: "hour" for 1, "hours" for 24 (and for anything that is not exactly 1). */
export function unitText(unit: UnitWord, value: unknown): string {
	const n = typeof value === 'string' && value.trim() === '' ? NaN : Number(value);
	return n === 1 ? unit : `${unit}s`;
}

/** "24 hours", "1 hour": a number with its unit. */
export function withUnit(unit: UnitWord, n: number): string {
	return `${n} ${unitText(unit, n)}`;
}

export type AmountParse = { ok: true; value: number } | { ok: false; error: string };

/** The amount of a tick-box setting, typed while ticked: a whole number of at least 1 and at most max. */
export function parseAmount(text: unknown, bounds: { max?: number }): AmountParse {
	const raw = text === null || text === undefined ? '' : String(text).trim();
	if (!/^\d+$/.test(raw)) return { ok: false, error: 'Enter a whole number' };
	const n = Number(raw);
	if (n < 1) return { ok: false, error: 'Must be at least 1 (untick it to turn it off)' };
	if (bounds.max && n > bounds.max) return { ok: false, error: `Can be at most ${bounds.max}` };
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
