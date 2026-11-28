import { describe, it, expect } from 'vitest';
import { retentionSentence, addedBackupMessage, backupKindWords } from './backupRetention';

const when = (iso: string) => `<${iso}>`;

// Task 187 (owner, 2026-11-27): "HOPS keeps every backup you pin, plus your newest N others."
describe('retentionSentence', () => {
	it('says the rule in the owner\'s words, with the number', () => {
		expect(retentionSentence({ count: 100 }, when)).toBe('HOPS keeps every backup you pin, plus your newest 100 others.');
		expect(retentionSentence({ count: 1000 }, when)).toBe('HOPS keeps every backup you pin, plus your newest 1,000 others.');
	});
	it('a number that couldn\'t be read is said, never used silently', () => {
		expect(retentionSentence({ count: 100, unreadable: true }, when)).toBe(
			"Couldn't read Number of backups kept, so HOPS uses 100. HOPS keeps every backup you pin, plus your newest 100 others."
		);
	});
	it('during the day after the upgrade, says the clean-ups wait, and until when', () => {
		expect(retentionSentence({ count: 20, cleanupWaitUntil: '2026-11-26T09:00:00Z' }, when)).toBe(
			'HOPS keeps every backup you pin, plus your newest 20 others. The first clean-up after the upgrade waits until <2026-11-26T09:00:00Z>.'
		);
	});
	it('never says "kept until you delete it" as a label, nor the old settings', () => {
		for (const r of [{ count: 3 }, { count: 1000, unreadable: true }]) {
			expect(retentionSentence(r, when)).not.toMatch(/kept until you delete it|all kinds together|Never keep more than|ceiling/);
		}
	});
});

describe('addedBackupMessage', () => {
	it('an added backup starts pinned', () => {
		expect(addedBackupMessage('my-backup.zip')).toBe('Added "my-backup.zip". It\'s pinned, so HOPS keeps it until you delete it.');
	});
});

describe('backupKindWords', () => {
	it('words every kind, and never shows a raw reason', () => {
		expect(
			['startup', 'pre-config-update', 'manual', 'uploaded', 'pre-restore', 'pre-factory-reset', 'pre-v3-migration', 'pre-3.2-upgrade', 'my-typed-reason', '', undefined].map(backupKindWords)
		).toEqual([
			'When HOPS started', 'Before a change', 'You made it', 'Added from a file', 'Before a restore', 'Before a factory reset',
			// One name (owner, 2026-11-28): the older names on disk read as the upgrade they came before.
			'Before the upgrade to HOPS 3', 'Before the upgrade to 3.2', 'You made it', 'Other', 'Other'
		]);
	});
	// Task 199: the safety backup at every upgrade names the version it came before.
	it('names the upgrade a safety backup came before', () => {
		expect(backupKindWords('pre-upgrade-to-3.2.1')).toBe('Before the upgrade to 3.2.1');
		expect(backupKindWords('pre-upgrade-to-3.2.0-dev.12.0a1b2c3d')).toBe('Before the upgrade to 3.2.0-dev.12.0a1b2c3d');
		expect(backupKindWords('pre-upgrade-to-')).toBe('Other');
	});
});
