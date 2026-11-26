import type { BackupCount, BackupRetention } from './api';
import { formatCount } from './formatCount';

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

/** How many of the oldest automatic backups go ("the oldest automatic backup", "the 2 oldest …"). */
function oldestAutomatic(n: number): string {
	return n === 1 ? 'the oldest automatic backup' : `the ${formatCount(n)} oldest automatic backups`;
}

/**
 * The words after "Add a backup from a file" (Task 174, owner-approved NF8): the added backup is kept
 * until it is deleted and counts towards the number, and what that means for the next clean-up. Built
 * from HOPS's own count after the add (`count`, the planner Clean up now uses); null when HOPS
 * couldn't count, which is said, never guessed. `warn`: anything past "within the number" is shown
 * as a lasting warning, not only a toast. The alone-fill sentence is the notice's (Task 172 Q3).
 */
export function addedBackupMessage(name: string, count: BackupCount | null, when: (iso: string) => string): { text: string; warn: boolean } {
	const added = `Added "${name}".`;
	if (!count) {
		return { text: `${added} HOPS couldn't count your backups just now, so it can't say what the next clean-up will do. See the list below.`, warn: true };
	}
	const counts = `It's kept until you delete it, and counts towards ${BACKUP_COUNT_LABEL}`;
	const have = `you now have ${formatCount(count.total)} of ${formatCount(count.number)}`;
	if (count.total <= count.number) return { text: `${added} ${counts} (${have}).`, warn: false };
	let text = `${added} ${counts}: ${have}`;
	if (count.held) {
		text += ", but no clean-up deletes a backup while HOPS's database is damaged.";
	} else if (count.nextCleanupDeletes > 0) {
		// While the first clean-up after the upgrade waits (Task 172), it is that one, from when it may run.
		const which = count.firstCleanupFrom ? `the first clean-up (from ${when(count.firstCleanupFrom)})` : 'the next clean-up';
		text += `, so ${which} deletes ${oldestAutomatic(count.nextCleanupDeletes)}.`;
	} else {
		text += '.';
	}
	if (count.keptUntilDeleted >= count.number) {
		text += ` Your kept-until-deleted backups alone fill ${BACKUP_COUNT_LABEL} (${formatCount(count.keptUntilDeleted)} of them, and the number is ${formatCount(count.number)}), so HOPS can't make room. Delete some on Settings › Backups.`;
	}
	return { text, warn: true };
}
