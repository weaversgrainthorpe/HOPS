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
	formatMinutes,
	durationSince,
	timeLeftText,
	formatTimeOrDateTime,
	isoStamp,
	nowStamp,
	isKnownTime,
	UNKNOWN_TIME,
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

	it('a missing, unreadable or zero time reads "an unknown time", never raw text, Invalid Date or 1970', () => {
		for (const bad of ['garbage', '', undefined, null, NaN, 0, '1970-01-01T00:00:00Z', '0001-01-01T00:00:00Z', new Date(NaN)]) {
			for (const shape of ['date', 'dateTime', 'time', 'timeSeconds', 'dateTimeSeconds'] as DateShape[]) {
				expect(formatDate(bad, shape, 'named'), `${String(bad)} ${shape}`).toBe(UNKNOWN_TIME);
			}
			expect(isKnownTime(bad)).toBe(false);
			expect(formatTimeOrDateTime(bad)).toBe(UNKNOWN_TIME);
			expect(isoStamp(bad)).toBe(UNKNOWN_TIME);
			expect(durationSince(bad)).toBe(UNKNOWN_TIME);
		}
		expect(UNKNOWN_TIME).toBe('an unknown time');
		expect(isKnownTime(AT)).toBe(true);
	});

	it('the time alone today, the date and time another day', () => {
		const now = new Date('2026-11-18T20:00:00Z');
		expect(formatTimeOrDateTime(AT, now, 'named')).toBe('14:02');
		expect(formatTimeOrDateTime('2026-11-17T14:02:33Z', now, 'named')).toBe('17 Nov 2026, 14:02');
		expect(formatTimeOrDateTime('2026-11-17T14:02:33Z', now, 'us')).toBe('Nov 17, 2026, 2:02 PM');
		// With seconds (log lines): the time alone today, the date too another day.
		expect(formatTimeOrDateTime(AT, now, 'named', true)).toBe('14:02:33');
		expect(formatTimeOrDateTime('2026-11-17T14:02:33Z', now, 'named', true)).toBe('17 Nov 2026, 14:02:33');
		expect(formatTimeOrDateTime('2026-11-17T14:02:33Z', now, 'us', true)).toBe('Nov 17, 2026, 2:02:33 PM');
		expect(formatTimeOrDateTime(AT, now, 'us', true)).toBe('2:02:33 PM');
	});

	it('a file gets the full instant with milliseconds and the offset, whatever the style', () => {
		dateStyle.set('us');
		expect(isoStamp('2026-11-18T14:02:33.123Z')).toBe('2026-11-18T14:02:33.123+00:00');
		expect(isoStamp('2026-07-18T14:02:33.004Z')).toBe('2026-07-18T15:02:33.004+01:00');
		expect(nowStamp()).toMatch(/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z$/);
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
	it('leaves the text as it came when no moment was sent; an unreadable one reads as unknown', () => {
		const text = 'A backup failed at 18 Nov 2026 14:02:33 UTC: disk full.';
		expect(withLocalTime(text, undefined, '18 Nov 2026 14:02:33 UTC')).toBe(text);
		expect(withLocalTime(text, AT, '')).toBe(text);
		expect(withLocalTime(text, 'soon', '18 Nov 2026 14:02:33 UTC')).toBe('A backup failed at an unknown time: disk full.');
		expect(withLocalTime(text, '0001-01-01T00:00:00Z', '18 Nov 2026 14:02:33 UTC')).toBe('A backup failed at an unknown time: disk full.');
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
	it('THE length of time: words, two units at most', () => {
		expect(formatDuration(0)).toBe('0 seconds');
		expect(formatDuration(1000)).toBe('1 second');
		expect(formatDuration(2300)).toBe('2 seconds');
		expect(formatDuration(60_000)).toBe('1 minute');
		expect(formatDuration(65_000)).toBe('1 minute 5 seconds');
		expect(formatDuration(22 * 60_000)).toBe('22 minutes');
		expect(formatDuration(3_725_000)).toBe('1 hour 2 minutes');
		expect(formatDuration(3_600_000)).toBe('1 hour');
		expect(formatDuration((9 * 24 + 2) * 3_600_000)).toBe('9 days 2 hours');
		expect(formatDuration(NaN)).toBe('0 seconds');
		expect(formatMinutes(1)).toBe('1 minute');
		expect(formatMinutes(60)).toBe('1 hour');
		expect(formatMinutes(90)).toBe('1 hour 30 minutes');
	});
	it('how long since, and time left', () => {
		const now = new Date('2026-10-26T12:00:00Z');
		expect(durationSince('2026-10-17T12:00:00Z', now)).toBe('9 days');
		expect(durationSince('2026-10-26T07:00:00Z', now)).toBe('5 hours');
		expect(durationSince('2026-10-26T11:30:00Z', now)).toBe('30 minutes');
		expect(timeLeftText('2026-10-26T12:59:59Z', now.getTime())).toBe('about 59 minutes left');
		expect(timeLeftText('2026-10-26T12:00:30Z', now.getTime())).toBe('less than a minute left');
		expect(timeLeftText('garbage', now.getTime())).toBe('less than a minute left');
	});
	it('the ticking timer', () => {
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
