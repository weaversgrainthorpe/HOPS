import { describe, it, expect } from 'vitest';
import { retentionSentence } from '#lib/utils/backupRetention.ts';
import { hiddenTickedMessage } from '#lib/settings/discoverySelection.ts';
import { alsoAffectedText } from '#lib/settings/alsoAffected.ts';
import { importProblems } from '#lib/utils/importResult.ts';
import type { BackupRetention } from '#lib/utils/api.ts';
import type { ImportResult } from '#lib/utils/importResult.ts';
import type { AlsoAffected } from '#lib/utils/api.ts';
import { domainSummary } from '#lib/settings/domainLinks.ts';
import { missingAssetsWarning } from '#lib/utils/exportResult.ts';

// Task 179 review round 3, the sweep: counts in these messages over 999 are in the one number style (formatCount).
describe('more counts over 999', () => {
  it('"plus your newest 1,000 others"', () => {
    expect(retentionSentence({ count: 1000 } as BackupRetention, (s) => s)).toContain('plus your newest 1,000 others');
  });
  it('"1,500 ticked results are hidden"', () => {
    expect(hiddenTickedMessage(1500)).toBe("1,500 ticked results are hidden by the search and won't be added.");
  });
  it('"signed in on 1,200 other browsers"', () => {
    const others = Array.from({ length: 1200 }, () => ({ lastActive: 'x' }));
    expect(alsoAffectedText({ otherSignIns: others, editing: [] } as unknown as AlsoAffected)).toContain('signed in on 1,200 other browsers');
  });
  // Review 3.6c list r10, R10-7 and R10-8: the server counts the pictures that couldn't be added (counted.Words, with
  // its thousands separator) and words each one; the page lists each line as it is, and nothing is "left out".
  it('1,500 pictures that couldn\'t be added are 1,500 lines, as the server words them', () => {
    const r = { success: true, message: '', notCarried: Array.from({ length: 1500 }, (_, i) => `The icon "p${i}.png" couldn't be added.`) } as unknown as ImportResult;
    const out = importProblems(r);
    expect(out.filter((l) => /^The icon "p\d+\.png" couldn't be added\.$/.test(l))).toHaveLength(1500);
    expect(out.some((l) => l.startsWith('Left out'))).toBe(false);
  });
  it('Discovery\'s Your domain line: "1,500 rows have a machine name"', () => {
    const rows = Array.from({ length: 1500 }, () => ({ domain: { outcome: 'zz-unknown' } })) as never;
    expect(domainSummary(rows, 'example.lan', 'complete')).toMatch(/^Your domain: 1,500 rows have a machine name\. HOPS can't say what happened for 1,500\./);
  });
  it('the export warning: "1,500 pictures couldn\'t be read", "and 1,495 more"', () => {
    const w = missingAssetsWarning(Array.from({ length: 1500 }, (_, i) => ({ list: 'icons', name: `P${i}`, reason: 'gone' })) as never)!;
    expect(w).toMatch(/^Exported, but 1,500 pictures couldn't be read/);
    expect(w).toContain('; and 1,495 more.');
  });
});
