import { describe, it, expect } from 'vitest';
import { notTriedWords } from '$lib/backgrounds/backgroundManage';
import { retentionSentence } from '$lib/utils/backupRetention';
import { hiddenTickedMessage } from '$lib/settings/discoverySelection';
import { alsoAffectedText } from '$lib/settings/alsoAffected';
import { importProblems } from '$lib/utils/importResult';
import type { BackupRetention } from '$lib/utils/api';
import type { ImportResult } from '$lib/utils/importResult';
import type { AlsoAffected } from '$lib/utils/api';
import { domainSummary } from '$lib/settings/domainLinks';
import { missingAssetsWarning } from '$lib/utils/exportResult';

// Task 179 review round 3, the sweep: counts in these messages over 999 are in the one number style (formatCount).
describe('more counts over 999', () => {
  it('"1,500 backgrounds were not tried yet"', () => {
    expect(notTriedWords(1500, 'background', 'Retry all')).toContain('so 1,500 backgrounds were not tried yet');
  });
  it('"HOPS keeps your newest 1,000 backups"', () => {
    expect(retentionSentence({ count: 1000 } as BackupRetention, (s) => s)).toContain('HOPS keeps your newest 1,000 backups (all kinds together)');
  });
  it('"1,500 ticked results are hidden"', () => {
    expect(hiddenTickedMessage(1500)).toBe("1,500 ticked results are hidden by the search or filter and won't be added.");
  });
  it('"signed in on 1,200 other browsers"', () => {
    const others = Array.from({ length: 1200 }, () => ({ lastActive: 'x' }));
    expect(alsoAffectedText({ otherSignIns: others, editing: [] } as unknown as AlsoAffected)).toContain('signed in on 1,200 other browsers');
  });
  it('"1,500 pictures from the file", "Left out 1,200 things"', () => {
    const r = { success: true, message: '', assetsFailed: Array.from({ length: 1500 }, (_, i) => `p${i}`), skipped: Array.from({ length: 1200 }, (_, i) => `s${i}`) } as unknown as ImportResult;
    const out = importProblems(r);
    expect(out.some((l) => l.startsWith('1,500 pictures from the file'))).toBe(true);
    expect(out.some((l) => l.startsWith('Left out 1,200 things from the file'))).toBe(true);
  });
  it('Discovery\'s Your domain line: "1,500 rows have a machine name"', () => {
    const rows = Array.from({ length: 1500 }, () => ({ domainCheck: { outcome: 'zz-unknown' } })) as never;
    expect(domainSummary(rows, 'example.lan', 'complete')).toMatch(/^Your domain: 1,500 rows have a machine name\. HOPS can't say what happened for 1,500\./);
  });
  it('the export warning: "1,500 pictures couldn\'t be read", "and 1,495 more"', () => {
    const w = missingAssetsWarning(Array.from({ length: 1500 }, (_, i) => ({ path: `/icons/p${i}.png`, reason: 'gone' })) as never)!;
    expect(w).toMatch(/^Exported, but 1,500 pictures couldn't be read/);
    expect(w).toContain('; and 1,495 more.');
  });
});
