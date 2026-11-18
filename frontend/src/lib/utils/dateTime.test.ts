import { describe, it, expect, beforeAll, afterAll, afterEach } from 'vitest';
import { get } from 'svelte/store';
import {
	formatDate,
	dateStyle,
	dateStyleValue,
	DATE_STYLES,
	DEFAULT_DATE_STYLE,
	withLocalTime,
	agoText,
	formatDuration,
	formatElapsed,
	fileDateStamp,
	sameDay,
	daysBetween,
	type DateShape,
	type DateStyle
} from './dateTime';

// A fixed clock in a fixed time zone: 18 Nov 2026, 14:02:33 in London (GMT in November).
const ZONE = 'Europe/London';
let oldTZ: string | undefined;
beforeAll(() => {
	oldTZ = process.env.TZ;
	process.env.TZ = ZONE;
});
afterAll(() => {
	if (oldTZ === undefined) delete process.env.TZ;
	else process.env.TZ = oldTZ;
});
afterEach(() => dateStyle.set(DEFAULT_DATE_STYLE));

const AT = '2026-11-18T14:02:33Z';
const EARLY = '2026-03-05T00:07:09Z'; // a one-digit day and month, just after midnight (GMT)

// Every shape in every style: the owner's exact examples (Task 71 brief).
const TABLE: Record<DateStyle, Record<DateShape, string>> = {
	named: {
		date: '18 Nov 2026',
		dateTime: '18 Nov 2026, 14:02',
		time: '14:02',
		timeSeconds: '14:02:33',
		dateTimeSeconds: '18 Nov 2026, 14:02:33'
	},
	numeric: {
		date: '18/11/2026',
		dateTime: '18/11/2026 14:02',
		time: '14:02',
		timeSeconds: '14:02:33',
		dateTimeSeconds: '18/11/2026 14:02:33'
	},
	iso: {
		date: '2026-11-18',
		dateTime: '2026-11-18 14:02',
		time: '14:02',
		timeSeconds: '14:02:33',
		dateTimeSeconds: '2026-11-18 14:02:33'
	},
	us: {
		date: 'Nov 18, 2026',
		dateTime: 'Nov 18, 2026, 2:02 PM',
		time: '2:02 PM',
		timeSeconds: '2:02:33 PM',
		dateTimeSeconds: 'Nov 18, 2026, 2:02:33 PM'
	}
};

const EARLY_TABLE: Record<DateStyle, Record<DateShape, string>> = {
	named: { date: '5 Mar 2026', dateTime: '5 Mar 2026, 00:07', time: '00:07', timeSeconds: '00:07:09', dateTimeSeconds: '5 Mar 2026, 00:07:09' },
	numeric: { date: '05/03/2026', dateTime: '05/03/2026 00:07', time: '00:07', timeSeconds: '00:07:09', dateTimeSeconds: '05/03/2026 00:07:09' },
	iso: { date: '2026-03-05', dateTime: '2026-03-05 00:07', time: '00:07', timeSeconds: '00:07:09', dateTimeSeconds: '2026-03-05 00:07:09' },
	us: { date: 'Mar 5, 2026', dateTime: 'Mar 5, 2026, 12:07 AM', time: '12:07 AM', timeSeconds: '12:07:09 AM', dateTimeSeconds: 'Mar 5, 2026, 12:07:09 AM' }
};

describe('the one date module: every shape in every style', () => {
	for (const style of DATE_STYLES) {
		for (const shape of Object.keys(TABLE[style]) as DateShape[]) {
			it(`${style} ${shape}`, () => {
				expect(formatDate(AT, shape, style)).toBe(TABLE[style][shape]);
				expect(formatDate(EARLY, shape, style)).toBe(EARLY_TABLE[style][shape]);
			});
		}
	}

	it('takes a Date, a number or an RFC 3339 string alike', () => {
		const d = new Date(AT);
		expect(formatDate(d, 'dateTime', 'named')).toBe('18 Nov 2026, 14:02');
		expect(formatDate(d.getTime(), 'dateTime', 'named')).toBe('18 Nov 2026, 14:02');
	});

	it("shows the moment in the viewer's own time zone", () => {
		// 14:02 UTC is 15:02 in Paris (CET in November); the same instant with an offset reads the same.
		expect(formatDate('2026-11-18T15:02:33+01:00', 'time', 'named')).toBe('14:02');
		expect(formatDate('2026-07-18T14:02:33Z', 'time', 'named')).toBe('15:02'); // London in summer (BST)
	});

	it('noon and midnight in the 12-hour clock', () => {
		expect(formatDate('2026-11-18T12:00:00Z', 'time', 'us')).toBe('12:00 PM');
		expect(formatDate('2026-11-18T00:00:00Z', 'time', 'us')).toBe('12:00 AM');
	});

	it('follows the setting when no style is given', () => {
		expect(get(dateStyle)).toBe('named');
		expect(formatDate(AT, 'dateTime')).toBe('18 Nov 2026, 14:02');
		dateStyle.set('us');
		expect(formatDate(AT, 'dateTime')).toBe('Nov 18, 2026, 2:02 PM');
		dateStyle.set('iso');
		expect(formatDate(AT, 'date')).toBe('2026-11-18');
	});

	it('something that is not a date is shown as it came; nothing is nothing', () => {
		expect(formatDate('soon', 'date')).toBe('soon');
		expect(formatDate('', 'date')).toBe('');
		expect(formatDate(undefined, 'dateTime')).toBe('');
		expect(formatDate(null, 'time')).toBe('');
		expect(formatDate(NaN, 'time')).toBe('');
	});
});

describe('the Date and time style setting', () => {
	it('has four choices, the named style by default', () => {
		expect(DATE_STYLES).toEqual(['named', 'numeric', 'iso', 'us']);
		expect(DEFAULT_DATE_STYLE).toBe('named');
	});
	it('reads only a known stored value', () => {
		for (const s of DATE_STYLES) expect(dateStyleValue(s)).toBe(s);
		for (const bad of ['', 'US', 'dd/mm/yyyy', 3, null, undefined]) expect(dateStyleValue(bad)).toBeNull();
	});
});

describe('server text with a moment in it', () => {
	it("puts the moment in the viewer's time and style in place of the server's words", () => {
		const text = "HOPS couldn't save status check results (since 09:02: database is locked).";
		expect(withLocalTime(text, AT, '09:02', 'dateTime', 'named')).toBe(
			"HOPS couldn't save status check results (since 18 Nov 2026, 14:02: database is locked)."
		);
		expect(withLocalTime(text, AT, '09:02', 'time', 'us')).toBe("HOPS couldn't save status check results (since 2:02 PM: database is locked).");
	});
	it('leaves the text as it came when the parts are missing or unreadable', () => {
		const text = 'A backup failed at 18 Nov 2026 14:02:33 UTC: disk full.';
		expect(withLocalTime(text, undefined, '18 Nov 2026 14:02:33 UTC')).toBe(text);
		expect(withLocalTime(text, 'soon', '18 Nov 2026 14:02:33 UTC')).toBe(text);
		expect(withLocalTime(text, AT, '')).toBe(text);
	});
});

describe('relative times, durations and file names', () => {
	it('THE "ago" words', () => {
		expect(agoText(30000)).toBe('just now');
		expect(agoText(-5000)).toBe('just now');
		expect(agoText(60000)).toBe('1 minute ago');
		expect(agoText(12 * 60000)).toBe('12 minutes ago');
		expect(agoText(2 * 3600000)).toBe('2 hours ago');
		expect(agoText(49 * 3600000)).toBe('2 days ago');
	});
	it('how long something ran, and a running timer', () => {
		expect(formatDuration(2300)).toBe('2.3 s');
		expect(formatDuration(65_000)).toBe('1 min 5 s');
		expect(formatDuration(3_725_000)).toBe('1 h 2 min');
		expect(formatElapsed(7000)).toBe('0:07');
		expect(formatElapsed(723_000)).toBe('12:03');
		expect(formatElapsed(3_723_000)).toBe('1:02:03');
	});
	it('a downloaded file name has a fixed, sortable date whatever the setting', () => {
		dateStyle.set('us');
		const d = new Date(2026, 2, 5, 9, 4, 7);
		expect(fileDateStamp(d)).toBe('2026-03-05');
		expect(fileDateStamp(d, true)).toBe('2026-03-05-090407');
	});
	it('same day and days between, by the local calendar', () => {
		const a = new Date(2026, 10, 18, 0, 5);
		const b = new Date(2026, 10, 18, 23, 55);
		expect(sameDay(a, b)).toBe(true);
		expect(daysBetween(a, b)).toBe(0);
		expect(daysBetween(new Date(2026, 10, 17, 23, 59), a)).toBe(1);
	});
});
