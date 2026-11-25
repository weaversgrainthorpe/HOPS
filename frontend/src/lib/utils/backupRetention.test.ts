import { describe, it, expect } from 'vitest';
import { retentionSentence } from './backupRetention';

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
