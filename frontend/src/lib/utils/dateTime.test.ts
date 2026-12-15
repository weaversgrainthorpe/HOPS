import { describe, it, expect, beforeAll, afterAll, beforeEach, afterEach, vi } from 'vitest';
import { get } from 'svelte/store';
import durationCases from '../../../../backend/internal/hopstime/testdata/duration_cases.json';
import dateTimeCases from '../../../../backend/internal/hopstime/testdata/date_time_cases.json';
import { formatDuration as formatDurationShared } from './dateTime';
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
	momentStamp,
	isKnownTime,
	UNKNOWN_TIME,
	formatElapsed,
	fileDateStamp,
	backupTime,
	sameDay,
	daysBetween,
	hopsTimeZone,
	setHopsTimeZone,
	zoneProblem,
	toMoment,
	zoneOffsetAt,
	zoneOffsetsInYear,
	browserKnowsZone,
	formatTimeInZone,
	formatTimeAtOffset,
	monthDayAtOffset,
	hopsClockKnown,
	hopsMinute,
	noteServerClock,
	forgetServerClock,
	type DateShape,
	type DateStyle
} from './dateTime';

// Tenet 13: every time is shown in the HOPS time zone, never the browser's. The browser here is in
// Sydney (the process's zone); the HOPS zone is London (GMT in November), so a time shown in the
// browser's zone, or in UTC in summer, fails. 18 Nov 2026, 14:02:33 in London.
const BROWSER_ZONE = 'Australia/Sydney';
const HOPS_ZONE = 'Europe/London';
let oldTZ: string | undefined;
beforeAll(() => {
	oldTZ = process.env.TZ;
	process.env.TZ = BROWSER_ZONE;
});
afterAll(() => {
	if (oldTZ === undefined) delete process.env.TZ;
	else process.env.TZ = oldTZ;
	setHopsTimeZone('UTC');
});
beforeEach(() => setHopsTimeZone(HOPS_ZONE));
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

	it("shows the moment in the HOPS time zone, never the browser's", () => {
		// 14:02 UTC is 15:02 in Paris (CET in November); the same instant with an offset reads the same.
		expect(formatDate('2026-11-18T15:02:33+01:00', 'time', 'named')).toBe('14:02');
		expect(formatDate('2026-07-18T14:02:33Z', 'time', 'named')).toBe('15:02'); // London in summer (BST)
		// The browser is in Sydney (01:02 on the 19th there); New York as the HOPS zone wins over both.
		setHopsTimeZone('America/New_York');
		expect(get(hopsTimeZone)).toBe('America/New_York');
		expect(formatDate(AT, 'dateTime', 'named')).toBe('18 Nov 2026, 09:02');
		expect(formatDate('2026-11-19T03:30:00Z', 'dateTime', 'named')).toBe('18 Nov 2026, 22:30');
	});

	it('toMoment is the one reader: an unmarked time is UTC, a marked one its own moment, junk null', () => {
		expect(toMoment('2026-11-18 14:02:33')?.toISOString()).toBe('2026-11-18T14:02:33.000Z');
		expect(toMoment('2026-11-18T14:02:33')?.toISOString()).toBe('2026-11-18T14:02:33.000Z');
		expect(toMoment('2026-11-19T01:02:33+11:00')?.toISOString()).toBe('2026-11-18T14:02:33.000Z');
		for (const bad of ['garbage', '', undefined, null, '0001-01-01T00:00:00Z']) expect(toMoment(bad)).toBeNull();
	});

	it("reads SQLite's unmarked form (an older HOPS's rows) as UTC, never as the browser's time", () => {
		expect(formatDate('2026-11-18 14:02:33', 'timeSeconds', 'named')).toBe('14:02:33');
		expect(formatDate('2026-11-18T14:02:33', 'time', 'named')).toBe('14:02');
		setHopsTimeZone('America/New_York');
		expect(formatDate('2026-11-18 14:02:33', 'time', 'named')).toBe('09:02');
	});

	it("a zone this browser can't show: UTC, and it says so", () => {
		setHopsTimeZone('Mars/Olympus_Mons');
		expect(get(hopsTimeZone)).toBe('UTC');
		expect(get(zoneProblem)).toBe(
			"This browser can't show times in HOPS's time zone, Mars/Olympus_Mons, so it shows them in UTC. Update the browser to see them in Mars/Olympus_Mons."
		);
		expect(formatDate('2026-07-18T14:02:33Z', 'time', 'named')).toBe('14:02');
		setHopsTimeZone(HOPS_ZONE);
		expect(get(zoneProblem)).toBeNull();
		// Not a zone at all (a page from another version): the zone in use stays.
		setHopsTimeZone(42);
		expect(get(hopsTimeZone)).toBe(HOPS_ZONE);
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
		// "Today" is the HOPS zone's day: at 22:00 in New York (03:00 the next day in UTC and Sydney).
		setHopsTimeZone('America/New_York');
		expect(formatTimeOrDateTime(AT, new Date('2026-11-19T03:00:00Z'), 'named')).toBe('09:02');
		expect(formatTimeOrDateTime(AT, new Date('2026-11-19T06:00:00Z'), 'named')).toBe('18 Nov 2026, 09:02');
	});

	it('a file gets the full instant with milliseconds and the offset, whatever the style', () => {
		dateStyle.set('us');
		expect(isoStamp('2026-11-18T14:02:33.123Z')).toBe('2026-11-18T14:02:33.123+00:00');
		expect(isoStamp('2026-07-18T14:02:33.004Z')).toBe('2026-07-18T15:02:33.004+01:00');
		setHopsTimeZone('America/New_York');
		expect(isoStamp('2026-11-18T14:02:33.123Z')).toBe('2026-11-18T09:02:33.123-05:00');
		setHopsTimeZone('Asia/Kolkata');
		expect(isoStamp('2026-11-18T14:02:33.999Z')).toBe('2026-11-18T19:32:33.999+05:30');
		expect(nowStamp()).toMatch(/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z$/);
	});
	it('a moment HOPS sent (an HTTP Date header) is kept as UTC with a Z; none or unreadable is null, never made up', () => {
		setHopsTimeZone('Asia/Tokyo');
		expect(momentStamp('Tue, 15 Dec 2026 04:20:57 GMT')).toBe('2026-12-15T04:20:57.000Z');
		expect(momentStamp(null)).toBeNull();
		expect(momentStamp('')).toBeNull();
		expect(momentStamp('not a date')).toBeNull();
		expect(momentStamp('Thu, 01 Jan 1970 00:00:00 GMT')).toBeNull(); // a zero moment
	});
});

describe("a backup's time (owner 2026-12-05: \"Minutes; seconds in logs and backups\")", () => {
	it('is THE date and time with seconds, in every style, in the HOPS time zone', () => {
		const at = '2026-12-05T06:23:11Z';
		for (const style of DATE_STYLES) expect(backupTime(at, style)).toBe(formatDate(at, 'dateTimeSeconds', style));
		expect(backupTime(at, 'named')).toMatch(/06:23:11$/);
		expect(backupTime(null)).toBe(UNKNOWN_TIME);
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
	it("puts the moment in the HOPS time zone and style in place of the server's words", () => {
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
	it('a downloaded file name has a fixed, sortable date whatever the setting; a time in it is the HOPS time zone\'s, as on screen (owner 2026-12-05)', () => {
		dateStyle.set('us');
		const d = new Date('2026-03-05T09:04:07Z');
		expect(fileDateStamp(d)).toBe('2026-03-05');
		expect(fileDateStamp(d, true)).toBe('2026-03-05-090407');
		// The HOPS zone's day and clock: 04:30 UTC on the 6th is 23:30 on the 5th in New York.
		setHopsTimeZone('America/New_York');
		expect(fileDateStamp(new Date('2026-03-06T04:30:00Z'))).toBe('2026-03-05');
		expect(fileDateStamp(new Date('2026-03-06T04:30:00Z'), true)).toBe('2026-03-05-233000');
	});
	it('same day and days between, by the HOPS time zone\'s calendar', () => {
		const a = new Date('2026-11-18T00:05:00Z');
		const b = new Date('2026-11-18T23:55:00Z');
		expect(sameDay(a, b)).toBe(true);
		expect(daysBetween(a, b)).toBe(0);
		expect(daysBetween(new Date('2026-11-17T23:59:00Z'), a)).toBe(1);
		// In New York, 00:05 UTC is still the 17th: one day before 23:55 UTC on the 18th.
		setHopsTimeZone('America/New_York');
		expect(sameDay(a, b)).toBe(false);
		expect(daysBetween(a, b)).toBe(1);
	});
});

// Task 185: the Time zone map's offsets, as this browser knows a zone (the row's words before the map's data has
// loaded), and whether it can show times there at all.
describe("a zone's offsets (the Time zone map)", () => {
	it('the offset at a moment, and every offset in the year, as this browser knows the zone', () => {
		expect(zoneOffsetAt(Date.parse('2026-01-15T12:00:00Z'), 'Europe/London')).toBe(0);
		expect(zoneOffsetAt(Date.parse('2026-07-15T12:00:00Z'), 'Europe/London')).toBe(60);
		expect(zoneOffsetsInYear('Asia/Kolkata', Date.parse(AT))).toEqual([330]);
		expect(zoneOffsetsInYear('Australia/Sydney', Date.parse(AT))).toEqual([600, 660]);
	});
	it('a zone this browser does not know gives null, never an offset of another zone', () => {
		expect(zoneOffsetAt(Date.parse(AT), 'Mars/Olympus_Mons')).toBeNull();
		expect(zoneOffsetsInYear('Mars/Olympus_Mons', Date.parse(AT))).toBeNull();
		expect(browserKnowsZone('Mars/Olympus_Mons')).toBe(false);
		expect(browserKnowsZone('Europe/London')).toBe(true);
	});
});

// Task 191 (owner, 2026-11-27): the Time zone row says HOPS's time now in the chosen zone, and pointing at an hour on
// the map says the time there. That screen compares time zones (tenet 13's one exception), so these two show a time in
// a zone or at an offset other than the HOPS time zone; both use HOPS's clock and the Date and time style.
describe("another zone's time (the Time zone row and its map)", () => {
	afterEach(() => forgetServerClock());
	it("a moment's time in a given zone, in the style; null where this browser can't show times", () => {
		const at = Date.parse(AT);
		expect(formatTimeInZone(at, 'Europe/Paris')).toBe('15:02');
		expect(formatTimeInZone(at, 'Asia/Kolkata')).toBe('19:32');
		expect(formatTimeInZone(at, 'America/New_York', 'us')).toBe('9:02 AM');
		expect(formatTimeInZone(at, 'Mars/Olympus_Mons')).toBeNull();
		// Never the HOPS time zone's (London) nor the browser's (Sydney).
		expect(formatTimeInZone(Date.parse('2026-07-15T12:00:00Z'), 'Europe/Paris')).toBe('14:00');
	});
	it("a moment's time at an offset from UTC, in the style", () => {
		const at = Date.parse(AT);
		expect(formatTimeAtOffset(at, 60)).toBe('15:02');
		expect(formatTimeAtOffset(at, 120)).toBe('16:02');
		expect(formatTimeAtOffset(at, -210)).toBe('10:32');
		expect(formatTimeAtOffset(at, 60, 'us')).toBe('3:02 PM');
	});
	it("a moment's day (MM-DD) at an offset from UTC: the map's summer-time dates' form", () => {
		expect(monthDayAtOffset(Date.parse('2026-03-04T23:30:00Z'), 60)).toBe('03-05');
		expect(monthDayAtOffset(Date.parse('2026-03-04T23:30:00Z'), -60)).toBe('03-04');
	});
	it("HOPS's clock is unknown until an answer from HOPS has said its time", () => {
		forgetServerClock();
		expect(hopsClockKnown()).toBe(false);
		noteServerClock(Date.parse(AT), Date.parse(AT) - 5000);
		expect(hopsClockKnown()).toBe(true);
	});
	describe("the minute's turn, by HOPS's clock", () => {
		beforeEach(() => vi.useFakeTimers());
		afterEach(() => vi.useRealTimers());
		it('null while HOPS has not said its time; then its time, moving on at each turn of its minute, with one timer that stops when unused', () => {
			// The browser's clock is 20 s behind HOPS's, at 14:02:33 on HOPS's clock.
			vi.setSystemTime(Date.parse(AT) - 20_000);
			forgetServerClock();
			const seen: (number | null)[] = [];
			const stop = hopsMinute.subscribe((v) => seen.push(v));
			expect(seen).toEqual([null]);
			noteServerClock(Date.parse(AT));
			expect(seen.at(-1)).toBe(Date.parse(AT));
			// 27 s later on HOPS's clock it is 14:03:00: the turn (the browser's own clock says 14:02:40 then).
			vi.advanceTimersByTime(26_999);
			expect(seen).toHaveLength(2);
			vi.advanceTimersByTime(1);
			expect(seen).toHaveLength(3);
			expect(formatTimeAtOffset(seen.at(-1)!, 0)).toBe('14:03');
			vi.advanceTimersByTime(60_000);
			expect(formatTimeAtOffset(seen.at(-1)!, 0)).toBe('14:04');
			expect(vi.getTimerCount()).toBe(1);
			stop();
			expect(vi.getTimerCount()).toBe(0);
		});
	});
});

// THE words for a length of time, run by the server's tests too (decision 16):
// backend/internal/hopstime/testdata/duration_cases.json.
describe('formatDuration: the shared cases (duration_cases.json)', () => {
	it("gives the server's words for every case", () => {
		expect(durationCases.cases.length).toBeGreaterThan(0);
		for (const c of durationCases.cases) expect(formatDurationShared(c.ms), String(c.ms)).toBe(c.words);
	});
});

// THE look of a moment, run by the server's tests too (hopstime.FormatMoment writes a report's file in the notice's
// words: review r28-29, R29-3): backend/internal/hopstime/testdata/date_time_cases.json.
describe('formatDate: the shared cases (date_time_cases.json)', () => {
	afterEach(() => setHopsTimeZone('UTC'));
	it("gives the server's words for every case", () => {
		expect(dateTimeCases.cases.length).toBeGreaterThan(0);
		for (const c of dateTimeCases.cases) {
			setHopsTimeZone(c.zone);
			expect(formatDate(c.at, c.shape as DateShape, c.style as DateStyle), `${c.at} ${c.zone} ${c.shape} ${c.style}`).toBe(c.text);
		}
	});
});
