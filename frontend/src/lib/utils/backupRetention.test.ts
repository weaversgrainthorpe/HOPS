import { describe, it, expect } from 'vitest';
import { retentionSentence, addedBackupMessage, backupKindWords, backupFromWords, notDeletedWords, alreadyHadWords, sameSecondWords, RESTORE_BUTTON, DELETE_BUTTON, DOWNLOAD_BUTTON } from './backupRetention';
import { backupTime } from './dateTime';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import type { BackupReason } from '#lib/generated/lists.ts';

const when = (iso: string) => `<${iso}>`;

// Task 187 (owner, 2026-11-27): "HOPS keeps every backup you pin, plus your newest N others."
describe('retentionSentence', () => {
	it('says the rule in the owner\'s words, with the number', () => {
		expect(retentionSentence({ count: 100 }, when)).toBe('HOPS keeps every backup you pin, plus your newest 100 others.');
		expect(retentionSentence({ count: 1000 }, when)).toBe('HOPS keeps every backup you pin, plus your newest 1,000 others.');
	});
	it('a number that couldn\'t be read is said, never used silently, in the server\'s own words (round 9, item 1)', () => {
		// The start-up notice's sentence, sent with the retention (backend backupCountUnusableWords): one wording, one
		// source (tenet 12); the page has no copy of its own.
		const unusable = 'HOPS can\'t use the saved value of "Number of backups kept", so it uses its default, 100.';
		expect(retentionSentence({ count: 100, unusable }, when)).toBe(
			unusable + ' HOPS keeps every backup you pin, plus your newest 100 others.'
		);
		const file = './backupRetention.ts';
		const src = readFileSync(fileURLToPath(new URL(file, import.meta.url)), 'utf8');
		expect(src).not.toMatch(/Couldn't read|can't use the saved value/);
	});
	it('during the day after the upgrade, says the clean-ups wait, and until when', () => {
		expect(retentionSentence({ count: 20, cleanupWaitUntil: '2026-11-26T09:00:00Z' }, when)).toBe(
			'HOPS keeps every backup you pin, plus your newest 20 others. The first clean-up after the upgrade waits until <2026-11-26T09:00:00Z>.'
		);
		// HOPS couldn't read whether the upgrade's wait applies: said as such, never the upgrade's words (review S5, B14).
		expect(retentionSentence({ count: 20, cleanupWaitUntil: '2026-11-26T09:00:00Z', cleanupWaitUnread: true }, when)).toBe(
			"HOPS keeps every backup you pin, plus your newest 20 others. HOPS couldn't read whether an upgrade's one-day wait " +
				'before the first automatic clean-up applies, so its automatic clean-ups wait until <2026-11-26T09:00:00Z> to be ' +
				'safe; Settings › Logs has the technical reason, until HOPS next restarts.'
		);
	});
	it('never says "kept until you delete it" as a label, nor the old settings', () => {
		for (const r of [{ count: 3 }, { count: 1000, unusable: 'HOPS can\'t use the saved value of "Number of backups kept", so it uses its default, 1,000.' }]) {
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
	it('words every reason HOPS stores, and never shows a raw word', () => {
		const reasons: (BackupReason | undefined)[] = ['startup', 'before-save', 'by-you', 'added', 'before-restore', 'before-factory-reset', 'before-upgrade', undefined];
		expect(reasons.map((r) => backupKindWords(r))).toEqual([
			'When HOPS started', 'Before a change', 'You made it', 'Added from a file', 'Before a restore', 'Before a factory reset',
			'Before an upgrade', 'Other'
		]);
		// A reason a newer HOPS might send: "Other", never the word itself.
		expect(backupKindWords('later-reason' as BackupReason)).toBe('Other');
	});
	// Task 5.A8b, U2 (owner 2026-12-22: "yes to backup labels"): an automatic backup says which change it came before.
	it('says which change an automatic backup came before, and an added one keeps it', () => {
		expect(backupKindWords('before-save', undefined, 'saving "My Lab"')).toBe('Before saving "My Lab"');
		expect(backupKindWords('added', undefined, 'deleting the icon "router"')).toBe('Added from a file, made before deleting the icon "router"');
		// One the upgrade brought in from a released version has none, and shows as before.
		expect(backupKindWords('before-save', undefined, undefined)).toBe('Before a change');
		expect(backupKindWords('startup', undefined, 'saving "x"')).toBe('When HOPS started');
	});
	it('names the release a safety backup before an upgrade came before', () => {
		expect(backupKindWords('before-upgrade', '3.2.1')).toBe('Before the upgrade to 3.2.1');
		expect(backupKindWords('before-upgrade', '3.2.0-dev.12.0a1b2c3d')).toBe('Before the upgrade to 3.2.0-dev.12.0a1b2c3d');
	});
});

// Review 3.6c list r7, R7-7: the Restore button on a backup's row shows only its icon, so every instruction to restore
// names it the way HOPS names the pencil, by its look with its name in brackets, from one constant.
describe('RESTORE_BUTTON', () => {
	it('is the icon-only Restore button named by its look', () => {
		expect(RESTORE_BUTTON).toBe('the circular-arrow button (Restore)');
	});
	it('is what every restore instruction on Settings › Backups and Settings › Database uses', () => {
		for (const file of ['../components/admin/BackupsPanel.svelte', '../components/admin/DatabaseCheck.svelte']) {
			const src = readFileSync(fileURLToPath(new URL(file, import.meta.url)), 'utf8');
			expect(src, file).not.toMatch(/click Restore\b/);
			expect(src, file).toContain('RESTORE_BUTTON');
		}
	});
});

// Review 3.6c list r9, R9-8 (owner O2, 2026-12-07: the row's buttons stay icon-only): the Delete beside the Restore
// button shows only its icon (a bin), so the page names it by its look with its name in brackets, from one constant.
describe('DELETE_BUTTON', () => {
	it('is the icon-only Delete button named by its look', () => {
		expect(DELETE_BUTTON).toBe('the bin button (Delete)');
	});
	it('is what Settings › Backups says wherever it tells the admin to delete a row', () => {
		const file = '../components/admin/BackupsPanel.svelte'; // a variable: a literal here becomes a bundled asset's URL
		const src = readFileSync(fileURLToPath(new URL(file, import.meta.url)), 'utf8');
		expect(src).not.toMatch(/Delete takes it off/);
		expect(src).toContain('{DELETE_BUTTON} on this row takes it off the list');
	});
});

// Review 3.6c list r10, R10-3 (R5; owner O2 applied to its sibling): the Download beside Restore and Delete shows only its
// icon (a down arrow onto a line), so the page names it by its look with its name in brackets, from one constant.
describe('DOWNLOAD_BUTTON', () => {
	it('is the icon-only Download button named by its look', () => {
		expect(DOWNLOAD_BUTTON).toBe('the down-arrow button (Download)');
	});
	it('is what Settings › Backups says wherever it tells the admin to download a row', () => {
		const file = '../components/admin/BackupsPanel.svelte'; // a variable: a literal here becomes a bundled asset's URL
		const src = readFileSync(fileURLToPath(new URL(file, import.meta.url)), 'utf8');
		expect(src).not.toMatch(/click its Download|^\s*Download gives/m);
		expect(src).toContain('To use one, click {DOWNLOAD_BUTTON} on its row, then add the file with Add a backup from a file.');
		expect(src).toContain("Clicking {DOWNLOAD_BUTTON} on a backup's row gives one file with the backup");
	});
});

// Layout review #14 (Task 5.A3b): an added backup whose file didn't say when it was made is named by when it was
// added, saying so; never by that time as if it were made then.
describe('a backup with no known making time', () => {
	const at = '2026-12-04T09:00:00Z';
	const t = backupTime(at);
	it('is named as added, never as from that time', () => {
		expect(backupFromWords({ createdAt: at })).toBe(`the backup from ${t}`);
		expect(backupFromWords({ createdAt: at, madeAtUnknown: true })).toBe(`the backup you added on ${t}`);
	});
	it('is named so when a clean-up could not delete it', () => {
		expect(notDeletedWords([{ createdAt: at, reason: 'startup', why: 'the disk said no' }])).toBe(`the backup from ${t} (When HOPS started): the disk said no`);
		expect(notDeletedWords([{ createdAt: at, madeAtUnknown: true, reason: 'added', why: 'the disk said no' }])).toBe(`the backup you added on ${t}: the disk said no`);
	});
	it('is named so when a file holding it is added again', () => {
		const start = 'HOPS already has this backup, so there is nothing to do and nothing was added. In the list of backups on this page it is ';
		expect(alreadyHadWords({ name: 'a', createdAt: at, reason: 'by-you' })).toBe(`${start}the one from ${t} (You made it).`);
		expect(alreadyHadWords({ name: 'a', createdAt: at, reason: 'by-you' }, '1 of 2 made in that second')).toBe(`${start}the one from ${t} (You made it, 1 of 2 made in that second).`);
		expect(alreadyHadWords({ name: 'a', createdAt: at, madeAtUnknown: true, reason: 'added' })).toBe(
			`${start}the one you added on ${t} (HOPS couldn't tell when it was made).`
		);
	});
});

// Task 5.B1b, U2 and S10: 3.1's own backups, all "You made it", 2 of them in one second.
describe('backups whose rows would read the same', () => {
	const at = '2026-12-22T14:00:09Z';
	it('are numbered, the oldest first; any other row says nothing more', () => {
		const words = sameSecondWords([
			{ name: 'newer', createdAt: at, reason: 'by-you' },
			{ name: 'other', createdAt: at, reason: 'startup' },
			{ name: 'older', createdAt: at, reason: 'by-you' },
			{ name: 'alone', createdAt: '2026-12-22T14:00:08Z', reason: 'by-you' }
		]);
		expect([...words]).toEqual([['older', '1 of 2 made in that second'], ['newer', '2 of 2 made in that second']]);
	});
});
