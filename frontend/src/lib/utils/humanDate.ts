// One human date style (in this browser's language), e.g. "13 Nov 2026" and "13 Nov 2026, 06:08":
// day, short month name and year; the time in hours and minutes only (no seconds), and only where it
// matters. Something that isn't a date is shown as it came.

/** "13 Nov 2026". */
export function humanDay(iso: string): string {
  const t = Date.parse(iso);
  return Number.isNaN(t) ? iso : new Date(t).toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: 'numeric' });
}

/** "13 Nov 2026, 06:08". */
export function humanDayTime(iso: string): string {
  const t = Date.parse(iso);
  if (Number.isNaN(t)) return iso;
  const time = new Date(t).toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' });
  return `${humanDay(iso)}, ${time}`;
}
