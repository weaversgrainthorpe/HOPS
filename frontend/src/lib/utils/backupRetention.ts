import type { BackupRetention } from './api';

/** The words for Number of backups kept, as Settings › Global settings › Backups names it. */
export const BACKUP_COUNT_LABEL = 'Number of backups kept';

/**
 * Which backups HOPS keeps, as one plain sentence built from the one number (Task 172, owner
 * 2026-11-25): every backup counts; when a new one is made the oldest automatic one goes, never one
 * marked "kept until you delete it" (the label those rows carry). A number that couldn't be read is
 * said first, never used silently. THE one wording: the Backups page uses it.
 */
export function retentionSentence(r: BackupRetention, when: (iso: string) => string): string {
	let kept = `HOPS keeps your newest ${r.count} backup${r.count === 1 ? '' : 's'} (all kinds together). When a new one is made, the oldest goes, but never one marked "kept until you delete it".`;
	// The day's wait after the upgrade (Task 172 review #7): said, so more backups than the number isn't a mystery.
	if (r.cleanupWaitUntil) kept += ` The first clean-up after the upgrade waits until ${when(r.cleanupWaitUntil)}.`;
	if (r.unreadable) return `Couldn't read ${BACKUP_COUNT_LABEL}, so HOPS uses ${r.count}. ${kept}`;
	return kept;
}
