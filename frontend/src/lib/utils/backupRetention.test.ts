import { describe, it, expect } from 'vitest';
import { retentionSentence, addedBackupMessage } from './backupRetention';

const when = (iso: string) => `<${iso}>`;

// Task 172: one number, said in one plain sentence.
describe('retentionSentence', () => {
	it('says the number, that every kind counts, and that kept-until-deleted ones never go', () => {
		expect(retentionSentence({ count: 100 }, when)).toBe(
			'HOPS keeps your newest 100 backups (all kinds together). When a new one is made, the oldest goes, but never one marked "kept until you delete it".'
		);
	});
	it('a number that couldn\'t be read is said, never used silently', () => {
		expect(retentionSentence({ count: 100, unreadable: true }, when)).toBe(
			'Couldn\'t read Number of backups kept, so HOPS uses 100. HOPS keeps your newest 100 backups (all kinds together). When a new one is made, the oldest goes, but never one marked "kept until you delete it".'
		);
	});
	it('during the day after the upgrade, says the clean-ups wait, and until when (review #7)', () => {
		expect(retentionSentence({ count: 20, cleanupWaitUntil: '2026-11-26T09:00:00Z' }, when)).toBe(
			'HOPS keeps your newest 20 backups (all kinds together). When a new one is made, the oldest goes, but never one marked "kept until you delete it". The first clean-up after the upgrade waits until <2026-11-26T09:00:00Z>.'
		);
	});
	it('never names the old settings', () => {
		for (const r of [{ count: 3 }, { count: 1000, unreadable: true }]) {
			expect(retentionSentence(r, when)).not.toMatch(/Never keep more than|Always keep the newest|newer than|ceiling|automatic backups/);
		}
	});
});

// Task 174 (owner, NF8): after "Add a backup from a file", what it means for Number of backups kept,
// from HOPS's own count after the add.
// HOPS's sentence as the server sends it (AloneFillSentence in Go); the page never builds it.
const ALONE = (k: number, n: number) => `Your kept-until-deleted backups alone fill Number of backups kept (${k} of them, and the number is ${n}), so HOPS can't make room. Delete some on Settings › Backups.`;

describe('addedBackupMessage', () => {
	const name = 'hops-backup-2026-11-25_10-00-00Z_uploaded.db';
	const base = { total: 42, number: 100, keptUntilDeleted: 3, nextCleanupDeletes: 0 };

	it('within the number: kept until you delete it, and how many of the number you now have', () => {
		expect(addedBackupMessage(name, base, when)).toEqual({
			text: `Added "${name}". It's kept until you delete it, and counts towards Number of backups kept (you now have 42 of 100).`,
			warn: false
		});
	});

	it("over the number with automatic backups that can go: the owner's sentence", () => {
		expect(addedBackupMessage(name, { ...base, total: 102, nextCleanupDeletes: 2 }, when)).toEqual({
			text: `Added "${name}". It's kept until you delete it, and counts towards Number of backups kept: you now have 102 of 100, so the next clean-up deletes the 2 oldest automatic backups.`,
			warn: true
		});
		expect(addedBackupMessage(name, { ...base, total: 101, nextCleanupDeletes: 1 }, when).text).toContain(
			'you now have 101 of 100, so the next clean-up deletes the oldest automatic backup.'
		);
	});

	it('while the first clean-up after the upgrade waits: "the first clean-up (from …)", the time through the shared formatter', () => {
		expect(addedBackupMessage(name, { ...base, total: 102, nextCleanupDeletes: 2, firstCleanupFrom: '2026-11-26T09:00:00Z' }, when).text).toBe(
			`Added "${name}". It's kept until you delete it, and counts towards Number of backups kept: you now have 102 of 100, so the first clean-up (from <2026-11-26T09:00:00Z>) deletes the 2 oldest automatic backups.`
		);
	});

	it('over the number with only kept-until-deleted backups left: the alone-fill wording (Task 172)', () => {
		expect(addedBackupMessage(name, { total: 102, number: 100, keptUntilDeleted: 101, nextCleanupDeletes: 0, aloneFill: ALONE(101, 100) }, when)).toEqual({
			text: `Added "${name}". It's kept until you delete it, and counts towards Number of backups kept: you now have 102 of 100. Your kept-until-deleted backups alone fill Number of backups kept (101 of them, and the number is 100), so HOPS can't make room. Delete some on Settings › Backups.`,
			warn: true
		});
	});

	it('over the number, some automatic ones go, but the kept ones alone still fill it: both are said', () => {
		const t = addedBackupMessage(name, { total: 6, number: 3, keptUntilDeleted: 4, nextCleanupDeletes: 1, aloneFill: ALONE(4, 3) }, when).text;
		expect(t).toBe(
			`Added "${name}". It's kept until you delete it, and counts towards Number of backups kept: you now have 6 of 3, so the next clean-up deletes the oldest automatic backup. Your kept-until-deleted backups alone fill Number of backups kept (4 of them, and the number is 3), so HOPS can't make room. Delete some on Settings › Backups.`
		);
	});

	it("while HOPS's database is damaged, never promises a clean-up that won't happen", () => {
		const t = addedBackupMessage(name, { ...base, total: 102, nextCleanupDeletes: 2, held: true }, when);
		expect(t.text).toBe(
			`Added "${name}". It's kept until you delete it, and counts towards Number of backups kept: you now have 102 of 100, but no clean-up deletes a backup while HOPS's database is damaged.`
		);
		expect(t.warn).toBe(true);
	});

	it("the count unavailable: says so, never guesses", () => {
		expect(addedBackupMessage(name, null, when)).toEqual({
			text: `Added "${name}". HOPS couldn't count your backups just now, so it can't say what the next clean-up will do. See the list below.`,
			warn: true
		});
	});

	it("the alone-fill sentence is HOPS's, shown exactly as sent (review finding 2: one source)", () => {
		const sent = 'Your kept-until-deleted backups alone fill Number of backups kept (1,001 of them, and the number is 1,000), so HOPS can\'t make room. Delete some on Settings › Backups.';
		const t = addedBackupMessage(name, { total: 1002, number: 1000, keptUntilDeleted: 1001, nextCleanupDeletes: 0, aloneFill: sent }, when).text;
		expect(t.endsWith(` ${sent}`)).toBe(true);
		// Never written by the page itself: no sentence when HOPS didn't send one.
		expect(addedBackupMessage(name, { total: 1002, number: 1000, keptUntilDeleted: 1001, nextCleanupDeletes: 0 }, when).text).not.toContain('alone fill');
	});

	it('counts use the one number style', () => {
		expect(addedBackupMessage(name, { total: 1001, number: 1000, keptUntilDeleted: 1, nextCleanupDeletes: 1 }, when).text).toContain('you now have 1,001 of 1,000');
	});
});
