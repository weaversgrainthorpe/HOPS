import { describe, it, expect } from 'vitest';
import {
	LEVEL_OPTIONS,
	LIMIT_OPTIONS,
	parseLogsResponse,
	formatLine,
	formatValue,
	logNotices,
	emptyMessage,
	sinceLine,
	logText,
	logNotes,
	downloadFilename,
	formatTime,
	logObject,
	logJson,
	jsonFilename,
	syslogLine,
	type LogsResponse
} from './logView';
import { isoStamp } from '#lib/utils/dateTime.ts';
import { SETTING_CHOICE_WORDS } from '#lib/generated/settings.ts';

const START = '2026-10-25T09:00:00Z';
function resp(over: Partial<LogsResponse> = {}): LogsResponse {
	return {
		startedAt: START,
		fetchedAt: '2026-10-25T10:00:00Z',
		capacity: 2000,
		dropped: 0,
		buffered: 2,
		matching: 2,
		level: 'debug',
		records: [
			{ time: '2026-10-25T09:00:01Z', level: 'info', message: 'HOPS started', attrs: [{ key: 'port', value: '8080' }] },
			{ time: '2026-10-25T09:00:02Z', level: 'error', message: 'boom', attrs: [{ key: 'error', value: 'disk full now' }] }
		],
		...over
	};
}

describe('parseLogsResponse', () => {
	it('accepts a well-formed answer', () => {
		const r = parseLogsResponse(JSON.parse(JSON.stringify(resp())));
		expect(r.records).toHaveLength(2);
		expect(r.capacity).toBe(2000);
	});
	it.each([
		['null', null],
		['no records', { ...resp(), records: undefined }],
		['records not an array', { ...resp(), records: {} }],
		['no startedAt', { ...resp(), startedAt: undefined }],
		['bad dropped', { ...resp(), dropped: 'x' }],
		['bad record', { ...resp(), records: [{ level: 'info' }] }]
	])('refuses %s (never shown as an empty log)', (_n, raw) => {
		expect(() => parseLogsResponse(raw)).toThrow(/can't read/);
	});
	it('a record without attrs gets an empty list', () => {
		const r = parseLogsResponse({ ...resp(), records: [{ time: START, level: 'warn', message: 'x' }] });
		expect(r.records[0].attrs).toEqual([]);
	});
});

describe('a log line\'s time on screen', () => {
	it('is the time with seconds today, with the date another day', () => {
		// In the HOPS time zone (UTC until HOPS sends another), whatever this browser's own (tenet 13).
		const now = new Date('2026-11-18T20:00:00Z');
		expect(formatTime('2026-11-18T14:02:33Z', 'named', now)).toBe('14:02:33');
		expect(formatTime('2026-11-17T14:02:33Z', 'named', now)).toBe('17 Nov 2026, 14:02:33');
		expect(formatTime('2026-11-17T14:02:33Z', 'us', now)).toBe('Nov 17, 2026, 2:02:33 PM');
	});
});

describe('formatLine / formatValue', () => {
	it('time, padded level, message, then key=value with quoting where needed', () => {
		const line = formatLine(resp().records[1]);
		// The copied/downloaded line: the full instant (milliseconds, offset), whatever the Date and time style.
		expect(line).toMatch(/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}[+-]\d{2}:\d{2} ERROR boom error="disk full now"$/);
		expect(formatLine(resp().records[0])).toMatch(/ INFO  HOPS started port=8080$/);
	});
	it('quotes empty values, spaces, quotes and equals signs', () => {
		expect(formatValue('')).toBe('""');
		expect(formatValue('a b')).toBe('"a b"');
		expect(formatValue('say "hi"')).toBe('"say \\"hi\\""');
		expect(formatValue('a=b')).toBe('"a=b"');
		expect(formatValue('plain')).toBe('plain');
		expect(formatValue('line1\nline2')).toBe('"line1\\nline2"');
	});
});

describe('honesty notices', () => {
	it('always says when the lines start', () => {
		expect(sinceLine(resp())).toMatch(/^Showing lines since HOPS started at .+\.$/);
	});
	it('nothing extra when nothing is missing', () => {
		expect(logNotices(resp(), 'debug')).toEqual([]);
	});
	it('dropped lines', () => {
		const n = logNotices(resp({ dropped: 37 }), 'debug');
		expect(n.map((x) => x.text)).toContain('37 older lines were dropped to stay within the last 2,000.');
		expect(logNotices(resp({ dropped: 1 }), 'debug')[0].text).toBe('1 older line was dropped to stay within the last 2,000.');
	});
	it('counts over 999 are grouped, as every count in HOPS (formatCount)', () => {
		expect(logNotices(resp({ dropped: 12345 }), 'debug')[0].text).toBe('12,345 older lines were dropped to stay within the last 2,000.');
	});
	it('the configured log level, with a link to change it', () => {
		const warn = logNotices(resp({ level: 'warn' }), 'debug');
		expect(warn).toHaveLength(1);
		expect(warn[0].text).toBe('"How much HOPS writes to its log" is set to "Warnings and errors", so lines marked INFO and DEBUG aren\'t recorded. Change it in');
		expect(warn[0].link).toEqual({ href: '/settings/global#server', label: 'Settings › Global settings › Server' });
		expect(logNotices(resp({ level: 'info' }), 'debug')[0].text).toMatch(/^"How much HOPS writes to its log" is set to "Normal", so lines marked DEBUG aren't recorded\./);
		expect(logNotices(resp({ level: 'error' }), 'debug')[0].text).toMatch(/ is set to "Errors only", so lines marked WARN, INFO and DEBUG aren't recorded\./);
	});
	it('the level filter hides lines', () => {
		const n = logNotices(resp({ buffered: 10, matching: 4 }), 'warn');
		expect(n.map((x) => x.text)).toContain('The level filter (Warnings and errors) hides 6 lower-level lines.');
	});
	it('the line limit hides older matching lines', () => {
		const n = logNotices(resp({ buffered: 900, matching: 900, records: resp().records }), 'debug');
		expect(n.map((x) => x.text)).toContain('Showing the newest 2 of 900 matching lines.');
	});
});

describe('one name for one thing (tenet 12)', () => {
	it('the Level choices are the choices of the setting that says what HOPS records', () => {
		expect(Object.fromEntries(LEVEL_OPTIONS.map((o) => [o.value, o.label]))).toEqual(SETTING_CHOICE_WORDS['log.level']);
	});
});

describe('empty states', () => {
	it('an empty buffer says nothing has been recorded since the start', () => {
		expect(emptyMessage(resp({ buffered: 0, matching: 0, records: [] }), 'debug')).toMatch(/^No log lines recorded yet since .+\.$/);
	});
	it('a filter that matches nothing says so', () => {
		expect(emptyMessage(resp({ buffered: 5, matching: 0, records: [] }), 'error')).toMatch(/^No lines since .+ — the level filter \(Errors only\) hides 5 lines\.$/);
	});
	it('not empty: no message', () => {
		expect(emptyMessage(resp(), 'debug')).toBeNull();
	});
});

describe('logText (Copy / Download)', () => {
	it('starts with a header saying what the lines are and what is missing', () => {
		const t = logText(resp({ dropped: 3, level: 'warn' }), 'debug');
		const lines = t.split('\n');
		expect(lines[0]).toMatch(/^# HOPS log — Showing lines since HOPS started at /);
		expect(t).toContain('# 3 older lines were dropped to stay within the last 2,000.');
		expect(t).toContain('# "How much HOPS writes to its log" is set to "Warnings and errors", so lines marked INFO and DEBUG aren\'t recorded.');
		expect(lines.filter((l) => !l.startsWith('#') && l)).toHaveLength(2);
		expect(t.endsWith('\n')).toBe(true);
	});
	it('the filename is dated', () => {
		expect(downloadFilename(new Date('2026-10-25T14:03:05Z'))).toBe('hops-log-2026-10-25-140305.txt'); // the HOPS time zone (UTC here), as on screen, no zone letter
	});
});

describe('JSON (Download JSON)', () => {
	// Owner, 2026-12-08: the log's JSON export must be a valid JSON file ("json"): one document, opened by any JSON viewer.
	it('one valid JSON document: the notes, then the lines, each with time (RFC 3339), level, message and its attributes', () => {
		const doc = JSON.parse(logJson(resp(), 'debug'));
		expect(Object.keys(doc)).toEqual(['notes', 'lines']);
		expect(doc.notes[0]).toMatch(/^HOPS log — Showing lines since HOPS started at /);
		expect(doc.lines).toEqual([
			{ time: isoStamp('2026-10-25T09:00:01Z'), level: 'info', message: 'HOPS started', port: '8080' },
			{ time: isoStamp('2026-10-25T09:00:02Z'), level: 'error', message: 'boom', error: 'disk full now' }
		]);
		expect(doc.lines[0].time).toMatch(/^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}[+-]\d\d:\d\d$/);
	});
	it('its notes are the text file\'s header: the filter the lines were fetched with, and what is missing', () => {
		const r = resp({ dropped: 3, level: 'warn', buffered: 5, matching: 2 });
		const { notes } = JSON.parse(logJson(r, 'warn'));
		const header = logText(r, 'warn').split('\n').filter((l) => l.startsWith('# ')).map((l) => l.slice(2));
		expect(notes).toEqual(header);
		expect(notes).toEqual(
			expect.arrayContaining([
				'3 older lines were dropped to stay within the last 2,000.',
				expect.stringMatching(/ is set to "Warnings and errors", so lines marked INFO and DEBUG aren't recorded\. Change it in Settings › Global settings › Server\.$/),
				'The level filter (Warnings and errors) hides 3 lower-level lines.'
			])
		);
	});
	it('an empty log is still a valid document, its note saying there are no lines', () => {
		const doc = JSON.parse(logJson(resp({ records: [], buffered: 0, matching: 0 }), 'debug'));
		expect(doc.lines).toEqual([]);
		expect(doc.notes.some((n: string) => /^No log lines recorded yet since /.test(n))).toBe(true);
		expect(doc.notes).toEqual(logText(resp({ records: [], buffered: 0, matching: 0 }), 'debug').split('\n').filter((l) => l.startsWith('# ')).map((l) => l.slice(2)));
	});
	// Review r22, R22-8 (tenet 12: shared, not copied): the header is made once, by logNotes, for both files.
	it('both files\' notes come from the one logNotes: the text file\'s "# " lines, the JSON file\'s notes', () => {
		for (const [r, f] of [[resp({ dropped: 3, level: 'warn', buffered: 5, matching: 2 }), 'warn'], [resp({ records: [], buffered: 0, matching: 0 }), 'debug']] as const) {
			const notes = logNotes(r, f);
			expect(notes.length).toBeGreaterThan(0);
			expect(JSON.parse(logJson(r, f)).notes).toEqual(notes);
			expect(logText(r, f).split('\n').filter((l) => l.startsWith('# '))).toEqual(notes.map((n) => `# ${n}`));
		}
	});
	it('an attribute named like a field, or twice, is kept under its own name', () => {
		const o = logObject({ time: '2026-10-25T09:00:01Z', level: 'warn', message: 'm', attrs: [
			{ key: 'constructor', value: 'c' }, { key: 'toString', value: 's' }, { key: '__proto__', value: 'p' },
			{ key: 'message', value: 'inner' }, { key: 'time', value: 't' }, { key: 'k', value: '1' }, { key: 'k', value: '2' }, { key: 'k', value: '3' }
		] });
		expect(JSON.parse(JSON.stringify(o))).toEqual({ time: isoStamp('2026-10-25T09:00:01Z'), level: 'warn', message: 'm', constructor: 'c', toString: 's', ['__proto__']: 'p', 'attr.message': 'inner', 'attr.time': 't', k: '1', 'k#2': '2', 'k#3': '3' });
	});
	it('the file name says what it is', () => {
		expect(jsonFilename(new Date('2026-11-22T05:44:00Z'))).toBe('hops-log-2026-11-22-054400.json');
	});
});

describe('syslogLine (Settings › Logs, sending to a syslog server)', () => {
	const when = (iso: string) => `@${iso.slice(11, 19)}`;
	it('sending: where, how and when last sent', () => {
		expect(syslogLine({ target: '192.168.1.5:514', protocol: 'tls', waiting: 0, dropped: 0, lastSentAt: '2026-11-22T05:52:24Z' }, when)).toEqual({
			failing: false,
			text: 'Sending to 192.168.1.5:514 (TLS). Last sent @05:52:24.'
		});
	});
	it('UDP says it cannot confirm; nothing sent yet says so; earlier drops are said', () => {
		const l = syslogLine({ target: '192.168.1.5:514', protocol: 'udp', waiting: 0, dropped: 1 }, when);
		expect(l.text).toBe("Sending to 192.168.1.5:514 (UDP). Nothing sent yet. 1 line was dropped while HOPS couldn't send. UDP can't tell whether lines arrived.");
	});
	it('failing: since when, why, how many wait and were dropped', () => {
		const l = syslogLine(
			{ target: '192.168.1.5:514', protocol: 'tcp', waiting: 120, dropped: 35, failingSince: '2026-11-22T05:40:00Z', reason: 'connection refused', detail: "Couldn't connect to 192.168.1.5:514: connection refused." },
			when
		);
		expect(l).toEqual({ failing: true, text: "Can't reach 192.168.1.5:514 since @05:40:00 (connection refused). 120 lines waiting, 35 dropped. HOPS keeps trying." });
	});
	it('lines that may not have arrived, and start-up lines not kept, are said', () => {
		const l = syslogLine(
			{ target: '192.168.1.5:514', protocol: 'udp', waiting: 2, dropped: 0, maybeLost: 12, notBackfilled: 1, failingSince: '2026-11-22T05:40:00Z', reason: 'connection refused' },
			when
		);
		expect(l.text).toBe(
			"Can't reach 192.168.1.5:514 since @05:40:00 (connection refused). 2 lines waiting. 12 lines sent while the server refused may not have arrived. 1 line from when HOPS started was no longer kept, so it wasn't sent. HOPS keeps trying."
		);
		expect(() => parseLogsResponse({ ...resp(), syslog: { target: 'a:514', protocol: 'udp', waiting: 0, dropped: 0, maybeLost: 'x' } })).toThrow();
	});
	it('a failure with more to say (what to do) keeps its sentence', () => {
		const detail = 'Connected to 192.168.1.5:6514, but HOPS doesn\'t trust its certificate: it isn\'t signed by anyone this computer trusts. Paste the server\'s certificate in Server certificate to trust it.';
		const l = syslogLine({ target: '192.168.1.5:6514', protocol: 'tls', waiting: 1, dropped: 0, failingSince: '2026-11-22T05:40:00Z', reason: "its certificate isn't trusted", detail }, when);
		expect(l.text).toBe("Can't reach 192.168.1.5:6514 since @05:40:00 (its certificate isn't trusted). 1 line waiting. HOPS keeps trying.");
		expect(l.detail).toBe(detail);
	});
	it('the answer is checked: an unreadable syslog block is an error, never ignored', () => {
		expect(() => parseLogsResponse({ ...resp(), syslog: { target: 1 } })).toThrow();
		expect(parseLogsResponse({ ...resp(), syslog: { target: 'a:514', protocol: 'udp', waiting: 0, dropped: 0 } }).syslog?.target).toBe('a:514');
		expect(parseLogsResponse(resp()).syslog).toBeUndefined();
	});
});

// Ruling R30 (owner "ok", 2026-12-09): a count of 1,000 or more has its comma, here as everywhere.
describe('how many lines to show', () => {
	it('says "Last 1,000", in the one number style', () => {
		expect(LIMIT_OPTIONS.map((o) => o.label)).toEqual(['Last 100', 'Last 500', 'Last 1,000', 'All kept lines']);
	});
});
