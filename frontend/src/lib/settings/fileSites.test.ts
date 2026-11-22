import { describe, it, expect } from 'vitest';
import { progressText, answerWords, fileNoteLines, skippedText } from './fileSites';
import type { FileCheckNotes } from '$lib/utils/api';
import type { FileSite } from '$lib/utils/api';

const check = (done: number, total: number) => ({ intensity: 'file', cidr: 'from-file', progressDone: done, progressTotal: total });
const scan = (done: number, total: number) => ({ intensity: 'light', cidr: '10.0.0.0/24', progressDone: done, progressTotal: total });

describe('progressText: every count is true (Task 106 fix round 1, I3)', () => {
  it('a file check says what it counts, one thing at a time', () => {
    expect(progressText(check(8, 20), 'Looking up 20 names…', 'names')).toBe('Looking up names to see which are yours: 8 of 20.');
    expect(progressText(check(3, 12), 'Checking 12 addresses from your file…', 'addresses')).toBe('Checked 3 of 12 addresses.');
    expect(progressText(check(1, 1), '', 'addresses')).toBe('Checked 1 of 1 address.');
  });
  it('before it counts anything, the phase or "Starting the check…"', () => {
    expect(progressText(check(0, 0), 'Reading the remembered addresses…')).toBe('Reading the remembered addresses…');
    expect(progressText(check(0, 0))).toBe('Starting the check…');
  });
  it('a network scan: the addresses scanned, then the phase', () => {
    expect(progressText(scan(12, 254), 'Probing')).toBe('Scanned 12 of 254 addresses in 10.0.0.0/24. Probing');
  });
});

describe('answerWords: a name not yet looked up is never shown as checked (Task 113 fix round 1)', () => {
  const site = (over: Partial<FileSite>): FileSite => ({ url: 'https://bank.example.com/x', state: 'pending', addedAt: '', ...over }) as FileSite;
  it('pending is Not checked yet, also while a check runs and whatever an old answer said', () => {
    expect(answerWords(site({}), false)).toBe('Not checked yet');
    expect(answerWords(site({}), true)).toBe('Not checked yet');
    expect(answerWords(site({ lastState: 'answered' }), false)).toBe('Not checked yet');
  });
  it('a kept address still says its answer', () => {
    expect(answerWords(site({ state: 'kept', lastState: 'answered' }), false)).toBe('Answered');
  });
});

// Task 136: the numbers add up, and each says what it counts.
describe('a file check says where its numbers come from (Task 136)', () => {
	const sum = (o: object) => ({ scanId: 's', kept: 0, public: 0, lookupFailed: 0, noAddress: 0, notLookedUp: 0, answered: 0, errors: 0, outside: 0, noAnswer: 0, notChecked: 0, pathsFound: 0, ...o });
	const up = (o: object) => ({ found: 0, newCount: 0, nmapOther: 0, notRead: 0, nmapSkipped: 0, nmapUnreadable: false, public: 0, notSaved: 0, ...o });
	const words = (n: FileCheckNotes) => fileNoteLines(n).join(' ');

	it('a fresh file: all of it from this file, and what was skipped adds up to the file', () => {
		// 10 in the file: 6 checked, 3 internet (1 at upload, 2 at the check), 1 name that couldn't be looked up.
		const n: FileCheckNotes = {
			upload: up({ found: 10, newCount: 10, public: 1 }),
			summary: sum({ kept: 6, fileKnown: true, keptFromFile: 6, public: 2, filePublic: 2, lookupFailed: 1, fileLookupFailed: 1, answered: 4, noAnswer: 2 })
		};
		expect(words(n)).toBe('Your file had 10 addresses (10 new to HOPS). HOPS checked 6 addresses on your home network, all from this file. 4 answered and 2 didn\'t answer.');
		const k = skippedText(n);
		expect(k.count).toBe(4);
		expect(6 + k.count).toBe(10);
		expect(k.text).toBe("4 of this file's addresses were skipped: 3 are internet sites, not on your home network; HOPS couldn't look up 1 name.");
	});

	it('a file plus remembered addresses: says how many of each were checked', () => {
		const n: FileCheckNotes = {
			upload: up({ found: 62, newCount: 62, public: 31 }),
			summary: sum({ kept: 77, fileKnown: true, keptFromFile: 20, public: 6, filePublic: 6, lookupFailed: 5, fileLookupFailed: 5, answered: 64, noAnswer: 13 })
		};
		expect(words(n)).toContain('HOPS checked 77 addresses on your home network: 20 from this file and 57 HOPS remembered from earlier files. 64 answered and 13 didn\'t answer.');
		const k = skippedText(n);
		expect(20 + k.count).toBe(62);
	});

	it('addresses already remembered are said, and a name shared by two addresses counts once, with the addresses said', () => {
		const n: FileCheckNotes = {
			upload: up({ found: 5, newCount: 3, alreadyRemembered: 2 }),
			summary: sum({ kept: 3, fileKnown: true, keptFromFile: 3, lookupFailed: 1, fileLookupFailed: 1, fileSameName: 1, answered: 3 })
		};
		expect(words(n)).toContain('Your file had 5 addresses (3 new to HOPS, 2 already remembered).');
		const k = skippedText(n);
		expect(k.count).toBe(2);
		expect(3 + k.count).toBe(5);
		expect(k.text).toBe("2 of this file's addresses were skipped: HOPS couldn't look up 1 name (2 addresses use it).");
	});

	it("names that couldn't be looked up in earlier files are said apart from this file's", () => {
		const n: FileCheckNotes = {
			upload: up({ found: 3, newCount: 3 }),
			summary: sum({ kept: 4, fileKnown: true, keptFromFile: 2, lookupFailed: 5, fileLookupFailed: 1, answered: 4 })
		};
		const k = skippedText(n);
		expect(2 + k.count).toBe(3);
		expect(k.text).toContain("HOPS couldn't look up its name");
		expect(k.text).toContain("Earlier files have 4 more names HOPS couldn't look up");
	});

	it("addresses that weren't remembered (the limit) are in the skipped count", () => {
		const n: FileCheckNotes = { upload: up({ found: 4, newCount: 2, notSaved: 1 }), summary: sum({ kept: 3, fileKnown: true, keptFromFile: 3, answered: 3 }) };
		expect(skippedText(n).count + 3).toBe(4);
	});

	it('Check again: no file, so it says "remembered addresses"', () => {
		const n: FileCheckNotes = { summary: sum({ kept: 5, public: 1, lookupFailed: 2, answered: 5 }) };
		expect(words(n)).toBe('HOPS checked 5 remembered addresses on your home network. 5 answered.');
		expect(skippedText(n).text).toBe("3 of the remembered addresses were skipped: 1 is an internet site, not on your home network; HOPS couldn't look up 2 names.");
	});

	it('nothing skipped says nothing', () => {
		expect(skippedText({ upload: up({ found: 2, newCount: 2 }), summary: sum({ kept: 2, fileKnown: true, keptFromFile: 2, answered: 2 }) })).toEqual({ count: 0, text: '' });
	});

	it('an old summary (saved before the breakdown) shows no split and the plain totals', () => {
		const n: FileCheckNotes = {
			upload: up({ found: 10, newCount: 10, public: 1 }),
			summary: sum({ kept: 6, public: 2, lookupFailed: 1, answered: 6 })
		};
		expect(words(n)).toBe('Your file had 10 addresses (10 new to HOPS). HOPS checked 6 addresses on your home network. 6 answered.');
		expect(skippedText(n).text).toBe("4 addresses were skipped: 3 are internet sites, not on your home network; HOPS couldn't look up 1 name.");
	});
});
