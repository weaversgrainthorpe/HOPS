import { describe, it, expect } from 'vitest';
import { progressText, fileAccounting, fileFoundText, behindNote, rowPaths, isPathWordRow, deleteScanQuestion, uploadLines } from './fileSites';
import type { FileCheckNotes, FileCheckSummary } from '$lib/utils/api';

const check = (done: number, total: number) => ({ intensity: 'file', cidr: 'from-file', progressDone: done, progressTotal: total });
const scan = (done: number, total: number) => ({ intensity: 'light', cidr: '10.0.0.0/24', progressDone: done, progressTotal: total });

describe('progressText: every count is true (Task 106 fix round 1, I3)', () => {
  it('a file check says what it counts, one thing at a time', () => {
    expect(progressText(check(8, 20), 'Looking up 20 names…', 'names')).toBe('Looking up names to see which are yours: 8 of 20.');
    expect(progressText(check(3, 12), 'Checking 12 addresses from your file…', 'addresses')).toBe('Checked 3 of 12 addresses.');
    expect(progressText(check(1, 1), '', 'addresses')).toBe('Checked 1 of 1 address.');
  });
  it('before it counts anything, the phase or "Starting the check…"', () => {
    expect(progressText(check(0, 0), 'Looking up 3 names…')).toBe('Looking up 3 names…');
    expect(progressText(check(0, 0))).toBe('Starting the check…');
  });
  it('a network scan: the addresses scanned, then the phase', () => {
    expect(progressText(scan(12, 254), 'Probing')).toBe('Scanned 12 of 254 addresses in 10.0.0.0/24. Probing');
  });
});


const SUMMARY: FileCheckSummary = {
	scanId: 'c1', found: 13, rows: 2, otherPaths: 2, behindProxy: 1, public: 3, lookupFailed: 1,
	noAnswer: 1, notPage: 1, notChecked: 0, notRead: 2, pathsFound: 1
};

describe('a file check: every address of the file is in one place (Task 142)', () => {
	const notes: FileCheckNotes = {
		summary: SUMMARY,
		groups: { public: { total: 2, items: [{ address: 'public.example.com' }, { address: '203.0.113.9' }] } }
	};
	it('the rows (those already on your dashboards among them: Task 146), then each group: they add up to what was found', () => {
		const acc = fileAccounting(notes, 2)!;
		expect(acc.found).toBe(13);
		expect(acc.addsUp).toBe(true);
		expect(acc.lines.map((l) => [l.key, l.n])).toEqual([
			['rows', 2], ['other-path', 2], ['behind', 1], ['public', 3], ['lookup', 1],
			['no-answer', 1], ['not-page', 1], ['not-read', 2]
		]);
		expect(acc.lines.reduce((t, l) => t + l.n, 0)).toBe(13);
		// A group carries its list (public sites by host name only).
		expect(acc.lines.find((l) => l.key === 'public')?.group?.items.map((e) => e.address)).toEqual(['public.example.com', '203.0.113.9']);
		expect(acc.lines.find((l) => l.key === 'rows')?.label).toBe('are sites in the list below');
		expect(fileAccounting(notes, 1)!.lines[0].label).toBe('is a site in the list below');
	});
	it("counts that don't add up are said, never hidden", () => {
		expect(fileAccounting(notes, 1)!.addsUp).toBe(false);
	});
	it('no counts yet (the check is running or never ended): nothing to show', () => {
		expect(fileAccounting({}, 0)).toBeNull();
		expect(fileAccounting(null, 0)).toBeNull();
	});
	it('the lead says how many the file had', () => {
		expect(fileFoundText(13)).toBe('Your file had 13 addresses. Each one is in one place below.');
		expect(fileFoundText(1)).toBe('Your file had 1 address. Each one is in one place below.');
	});
});

describe("a file check's rows", () => {
	const row = (fp: Record<string, unknown>) => ({ rawFingerprint: fp });
	it('a name behind a reverse proxy says the address it forwards to', () => {
		expect(behindNote(row({ behind: ['192.0.2.10:8003'] }))).toBe('behind your proxy: 192.0.2.10:8003');
		expect(behindNote(row({}))).toBe('');
	});
	it("a site's other paths are offered; a path-word find is marked", () => {
		expect(rowPaths(row({ paths: ['https://grafana.lan/d/a', 3] }))).toEqual(['https://grafana.lan/d/a']);
		expect(rowPaths(row({}))).toEqual([]);
		expect(isPathWordRow(row({ pathWord: true }))).toBe(true);
		expect(isPathWordRow(row({}))).toBe(false);
	});
	it('deleting a check says what goes with it, and nothing about remembered addresses', () => {
		const q = deleteScanQuestion({ intensity: 'file', cidr: 'from-file' }, '20 Nov 2026');
		expect(q.message).not.toMatch(/remember/i);
		expect(q.message).toContain("where each address of your file went");
	});
	it('an upload that started no check says what it found, then why', () => {
		expect(uploadLines({ found: 2, nmapOther: 0, notRead: 0, nmapSkipped: 0, nmapUnreadable: false, scanId: null, scanBusy: true, messages: ['A network scan is running.'] }))
			.toEqual(['Found 2 addresses in the file.', 'A network scan is running.']);
	});
});
