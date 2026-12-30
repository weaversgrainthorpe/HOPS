import type { BackupRetention } from './api';
import { formatCount } from './formatCount';
import type { BackupReason } from '#lib/generated/lists.ts';
import type { BackupNotDeleted, BackupNamed } from '#lib/generated/wire.ts';
import { backupTime, type DateStyle } from './dateTime';
import { LOGS_HAVE_REASON } from '#lib/utils/reportWhere.ts';

/**
 * THE name of the Restore button on a backup's row on Settings › Backups in an instruction. The button shows only
 * its icon (a circular arrow; "Restore" is its tooltip), so it is named the way HOPS names the pencil: by its look,
 * with its name in brackets (review 3.6c list r7, R7-7). The server's words use the same phrase
 * (backend dbcheck.RestoreButton).
 */
export const RESTORE_BUTTON = 'the circular-arrow button (Restore)';

/**
 * THE name of the Delete button on a row of Settings › Backups in an instruction. It shows only its icon (a bin;
 * "Delete" is its tooltip), so it is named as RESTORE_BUTTON is: by its look, with its name in brackets (review 3.6c
 * list r9, R9-8; owner, 2026-12-07: the row's buttons stay icon-only). The server's words use the same phrase
 * (backend dbcheck.DeleteButton).
 */
export const DELETE_BUTTON = 'the bin button (Delete)';

/**
 * THE name of the Download button on a row of Settings › Backups in an instruction. It shows only its icon (a down
 * arrow onto a line; "Download" is its tooltip), so it is named as RESTORE_BUTTON and DELETE_BUTTON are: by its look,
 * with its name in brackets (review 3.6c list r10, R10-3; owner O2 applied to its sibling). The server's words use the
 * same phrase (backend dbcheck.DownloadButton).
 */
export const DOWNLOAD_BUTTON = 'the down-arrow button (Download)';

/**
 * Which backups HOPS keeps, as one plain sentence built from the one number (Task 187, owner 2026-11-27:
 * "HOPS keeps every backup you pin, plus your newest N others."). A number HOPS can't use is said first, in the
 * server's words, never used silently; the day's wait after the 3.2 upgrade is said too. THE one wording: the
 * Backups page uses it (the link to change N follows it).
 */
export function retentionSentence(r: BackupRetention, when: (iso: string) => string): string {
	let kept = `HOPS keeps every backup you pin, plus your newest ${formatCount(r.count)} others.`;
	// The day's wait after the upgrade (Task 172 review #7): said, so more backups than the number isn't a mystery.
	// A wait HOPS couldn't read is a day's wait to be safe: said as such, never as the upgrade's (review S5, B14).
	if (r.cleanupWaitUntil && r.cleanupWaitUnread) {
		kept += " HOPS couldn't read whether an upgrade's one-day wait before the first automatic clean-up applies, so its " +
			`automatic clean-ups wait until ${when(r.cleanupWaitUntil)} to be safe; ${LOGS_HAVE_REASON}.`;
	} else if (r.cleanupWaitUntil) kept += ` The first clean-up after the upgrade waits until ${when(r.cleanupWaitUntil)}.`;
	// A number HOPS can't use: said first, in the start-up notice's own sentence, which the server sends with the
	// retention whenever the number can't be used (backend backupCountUnusableWords; one wording, one source, tenet 12).
	if (r.unusable) return `${r.unusable} ${kept}`;
	return kept;
}

/**
 * The words after "Add a backup from a file" (Task 187): an added backup starts pinned, so it is kept until
 * you delete it and doesn't count towards the number.
 */
export function addedBackupMessage(fileName: string): string {
	return `Added "${fileName}". It's pinned, so HOPS keeps it until you delete it.`;
}

/**
 * What made a backup, in plain words (Task 187, the owner-approved page): one for every reason HOPS stores and
 * sends (generated: #lib/generated/lists.ts BACKUP_REASONS), with the release a safety backup before an upgrade
 * was for when HOPS knows it, the change an automatic backup came before when it has one, and "Other" for a reason this page doesn't know (never the raw word).
 */
export function backupKindWords(reason: BackupReason | undefined, upgradeTo?: string, beforeChange?: string): string {
	switch (reason) {
		case 'startup':
			return 'When HOPS started';
		case 'before-save':
			// The change it came before, in the server's words (Task 5.A8b, owner 2026-12-22: "yes to backup labels"):
			// Before saving "My Lab". A backup the upgrade brought in from a released version has none.
			return beforeChange ? `Before ${beforeChange}` : 'Before a change';
		case 'by-you':
			return 'You made it';
		case 'added':
			return beforeChange ? `Added from a file, made before ${beforeChange}` : 'Added from a file';
		case 'before-restore':
			return 'Before a restore';
		case 'before-factory-reset':
			return 'Before a factory reset';
		case 'before-upgrade':
			return upgradeTo ? `Before the upgrade to ${upgradeTo}` : 'Before an upgrade';
		default:
			return 'Other';
	}
}

/**
 * The backups HOPS couldn't delete, each named as the page names a backup (THE backup time, seconds always; what made
 * it) with why: "the backup from 5 Dec 2026, 06:23:11 (When HOPS started): HOPS isn't allowed to change its backups
 * folder". Never by its file name (owner, 2026-12-05).
 */
export function notDeletedWords(list: BackupNotDeleted[], style?: DateStyle): string {
	return list.map((b) => `${backupFromWords(b, style)}${b.madeAtUnknown ? '' : ` (${backupKindWords(b.reason, b.upgradeTo, b.beforeChange)})`}: ${b.why}`).join('; ');
}

/**
 * THE name of a backup by its time, to the second (owner 2026-12-05): "the backup from 26 Nov 2026, 18:40:05", or, for
 * an added backup whose file didn't say when it was made (its time is then when it was added), "the backup you added
 * on 4 Dec 2026, 09:00:00": never that time passed off as when it was made (layout review #14).
 */
export function backupFromWords(b: { createdAt: string; madeAtUnknown?: boolean }, style?: DateStyle): string {
	return `the backup ${b.madeAtUnknown ? 'you added on' : 'from'} ${backupTime(b.createdAt, style)}`;
}

/**
 * What tells apart backups whose rows would read the same, made in one second by the same thing (Task 5.B1b, U2 and
 * S10): "1 of 2 made in that second", the oldest first; '' (not in the map) for every other. `list` is the
 * page's, newest first; keyed by the backup's own name in HOPS, which is never shown.
 */
export function sameSecondWords(list: BackupNamed[]): Map<string, string> {
	const alike = new Map<string, string[]>();
	for (const b of list) {
		const row = `${backupTime(b.createdAt)}|${b.madeAtUnknown ? '' : backupKindWords(b.reason, b.upgradeTo, b.beforeChange)}`;
		alike.set(row, [b.name, ...(alike.get(row) ?? [])]);
	}
	const words = new Map<string, string>();
	for (const [, names] of alike) {
		if (names.length > 1) names.forEach((n, i) => words.set(n, `${formatCount(i + 1)} of ${formatCount(names.length)} made in that second`));
	}
	return words;
}

/**
 * Add a backup from a file was given a backup HOPS already has (owner, 2026-12-05: "Refuse, name the existing one").
 * Nothing is wrong, so it is said as information: nothing to do, and which row it is (Task 5.B1b, U2). `which`: its
 * sameSecondWords.
 */
export function alreadyHadWords(b: BackupNamed, which = '', style?: DateStyle): string {
	const at = backupTime(b.createdAt, style);
	const said = (words: string) => `(${words}${which ? `, ${which}` : ''})`;
	const row = b.madeAtUnknown
		? `the one you added on ${at} ${said("HOPS couldn't tell when it was made")}`
		: `the one from ${at} ${said(backupKindWords(b.reason, b.upgradeTo, b.beforeChange))}`;
	return `HOPS already has this backup, so there is nothing to do and nothing was added. In the list of backups on this page it is ${row}.`;
}

/** Add a backup from a file's refusal of a backup HOPS already has: which one. The page says it (alreadyHadWords). */
export class BackupAlreadyHadError extends Error {
	constructor(readonly existing: BackupNamed) {
		super('HOPS already has this backup');
	}
}
