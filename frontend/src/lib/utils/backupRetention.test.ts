import { describe, it, expect } from 'vitest';
import { retentionSentence } from './backupRetention';

describe('retentionSentence', () => {
	it('without days: the newest N', () => {
		expect(retentionSentence({ keepCount: 10, keepDays: 0, maxCount: 100 })).toBe(
			"HOPS keeps the newest 10 automatic backups; older ones are deleted at its next clean-up. If HOPS can't check its database file, it deletes none until a check runs cleanly, and makes no new automatic backup once there are 100 (Never keep more than). Backups you make or upload yourself, the safety backup taken when you click Restore or Factory reset, and the one made before an upgrade, are kept until you delete them."
		);
	});
	it('with days: the newest N, plus every one newer than D days, never more than the ceiling', () => {
		expect(retentionSentence({ keepCount: 3, keepDays: 1, maxCount: 50 })).toBe(
			"HOPS keeps the newest 3 automatic backups, plus every one newer than 1 day, but never more than 50 in all; older ones are deleted at its next clean-up. If HOPS can't check its database file, it deletes none until a check runs cleanly, and makes no new automatic backup once there are 50 (Never keep more than). Backups you make or upload yourself, the safety backup taken when you click Restore or Factory reset, and the one made before an upgrade, are kept until you delete them."
		);
		expect(retentionSentence({ keepCount: 1, keepDays: 30, maxCount: 1 })).toContain('the newest 1 automatic backup, plus every one newer than 30 days, but never more than 1 in all');
	});
});
