import type { BackupRetention } from './api';
import { formatCount } from './formatCount';
import { BACKUP_REASONS } from '$lib/generated/lists';

/** The words for Number of backups kept, as Settings › Global settings › Backups names it. */
export const BACKUP_COUNT_LABEL = 'Number of backups kept';

/**
 * Which backups HOPS keeps, as one plain sentence built from the one number (Task 187, owner 2026-11-27:
 * "HOPS keeps every backup you pin, plus your newest N others."). A number that couldn't be read is said
 * first, never used silently; the day's wait after the 3.2 upgrade is said too. THE one wording: the
 * Backups page uses it (the link to change N follows it).
 */
export function retentionSentence(r: BackupRetention, when: (iso: string) => string): string {
	let kept = `HOPS keeps every backup you pin, plus your newest ${formatCount(r.count)} others.`;
	// The day's wait after the upgrade (Task 172 review #7): said, so more backups than the number isn't a mystery.
	if (r.cleanupWaitUntil) kept += ` The first clean-up after the upgrade waits until ${when(r.cleanupWaitUntil)}.`;
	if (r.unreadable) return `Couldn't read ${BACKUP_COUNT_LABEL}, so HOPS uses ${formatCount(r.count)}. ${kept}`;
	return kept;
}

/**
 * The words after "Add a backup from a file" (Task 187): an added backup starts pinned, so it is kept until
 * you delete it and doesn't count towards the number.
 */
export function addedBackupMessage(fileName: string): string {
	return `Added "${fileName}". It's pinned, so HOPS keeps it until you delete it.`;
}

/** What starts the kind of the safety backup taken before an upgrade (the server's UpgradeReasonPrefix). */
export const UPGRADE_KIND_PREFIX = BACKUP_REASONS.upgradePrefix;

/**
 * What made a backup, in plain words (Task 187, the owner-approved page): one for every kind HOPS makes
 * (the server's names, generated: $lib/generated/lists.ts BACKUP_REASONS),
 * and "Other" for a name HOPS doesn't recognise (never the raw reason).
 */
export function backupKindWords(kind: string | undefined): string {
	switch (kind) {
		case BACKUP_REASONS.startup:
			return 'When HOPS started';
		case BACKUP_REASONS.beforeChange:
			return 'Before a change';
		case BACKUP_REASONS.uploaded:
			return 'Added from a file';
		case BACKUP_REASONS.beforeRestore:
			return 'Before a restore';
		case BACKUP_REASONS.beforeReset:
			return 'Before a factory reset';
		// Every upgrade backup has one name (owner, 2026-11-28: "One name"); these older names, still on
		// disk, read as the upgrade they came before.
		case BACKUP_REASONS.beforeV3:
			return 'Before the upgrade to HOPS 3';
		case BACKUP_REASONS.before32:
			return 'Before the upgrade to 3.2';
		case '':
		case undefined:
			return 'Other';
		default:
			// The safety backup at the first start of a newer HOPS (Task 199): "pre-upgrade-to-3.2.1".
			if (kind.startsWith(UPGRADE_KIND_PREFIX)) {
				const version = kind.slice(UPGRADE_KIND_PREFIX.length);
				return version ? `Before the upgrade to ${version}` : 'Other';
			}
			// "manual", or a reason typed when the backup was asked for: either way, you made it.
			return 'You made it';
	}
}
