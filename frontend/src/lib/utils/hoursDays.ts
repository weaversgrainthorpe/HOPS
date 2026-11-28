import { formatDuration } from './dateTime';
// A setting stored in hours but set in hours or days (status.dead_after_hours,
// auth.session_idle_hours). How long a link has been failing is durationSince (lib/utils/dateTime.ts).
// A setting where 0 means off is not handled here: the settings page shows it as a tick box and only
// asks for an amount (and this unit) when ticked, so what is parsed here is always a real, positive amount.

export type HourUnit = 'hours' | 'days';

/** Stored hours → what the input shows: whole days as days, anything else as hours. */
export function splitHours(hours: string | number): { amount: number; unit: HourUnit } {
  const h = Number(hours);
  if (Number.isFinite(h) && h > 0 && h % 24 === 0) return { amount: h / 24, unit: 'days' };
  return { amount: h, unit: 'hours' };
}

export function toHours(amount: number, unit: HourUnit): number {
  return unit === 'days' ? amount * 24 : amount;
}

export type HoursParse = { ok: true; hours: number } | { ok: false; error: string };

/** What the admin typed, in the chosen unit → whole hours, refusing empty or out-of-range values. */
export function parseHoursDays(text: string | number | null | undefined, unit: HourUnit, bounds: { min?: number; max?: number }): HoursParse {
  const raw = String(text ?? '').trim();
  if (!/^\d+(\.\d+)?$/.test(raw)) return { ok: false, error: 'Enter a number' };
  const hours = toHours(Number(raw), unit);
  if (!Number.isInteger(hours)) return { ok: false, error: 'Must be a whole number of hours' };
  const min = bounds.min ?? 1;
  if (hours < min) return { ok: false, error: `Must be at least ${formatHours(min)}` };
  if (bounds.max && hours > bounds.max) return { ok: false, error: `Can be at most ${formatHours(bounds.max)}` };
  return { ok: true, hours };
}

const plural = (n: number, word: string) => `${n} ${word}${n === 1 ? '' : 's'}`;

/**
 * 168 → "7 days", 30 → "1 day 6 hours" (THE words for lengths of time, formatDuration); 0 → "Off" (a setting
 * that is switched off, as in "Default Off"). Less than nothing is said as stored, in hours.
 */
export function formatHours(hours: number): string {
  if (hours === 0) return 'Off';
  if (!Number.isFinite(hours) || hours < 0) return plural(hours, 'hour');
  return formatDuration(hours * 3_600_000);
}
