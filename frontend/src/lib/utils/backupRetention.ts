import type { BackupRetention } from './api';

const backups = (n: number) => `${n} automatic backup${n === 1 ? '' : 's'}`;
const days = (n: number) => `${n} day${n === 1 ? '' : 's'}`;

/**
 * Which backups HOPS keeps, as one plain sentence that is true for every combination of the three
 * Backups settings (Settings › Global settings › Backups): the newest N are always kept; with a
 * number of days, every one newer than that is kept too, but never more than the ceiling in all.
 * THE one wording: the Backups page and the report pages' "there is no Undo" text both use it.
 */
export function retentionSentence(r: BackupRetention): string {
	const own = 'Backups you make or upload yourself, the safety backup taken when you click Restore or Factory reset, and the one made before an upgrade, are kept until you delete them.';
	// Owner (Task 169): the clean-up hold never lets the automatic backups pass the ceiling.
	// The ceiling is named with the case it matters for (re-review T5), so the sentence never reads as a contradiction.
	const held = `If HOPS can't check its database file, it deletes none until a check runs cleanly, and makes no new automatic backup once there are ${r.maxCount} (Never keep more than).`;
	if (r.keepDays > 0) {
		return `HOPS keeps the newest ${backups(r.keepCount)}, plus every one newer than ${days(r.keepDays)}, but never more than ${r.maxCount} in all; older ones are deleted at its next clean-up. ${held} ${own}`;
	}
	return `HOPS keeps the newest ${backups(r.keepCount)}; older ones are deleted at its next clean-up. ${held} ${own}`;
}
