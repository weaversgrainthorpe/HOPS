import { describe, it, expect } from 'vitest';
import { allTabsReason, deleteTabsLabel, describeTabDelete, theseTabs } from './tabActions';
import type { TreeDashboard, TreeTab } from '#lib/types/layout.ts';

// Review 1 of Task 179, finding 2: every count in a tab message is in the one number style (formatCount),
// so a message never mixes "1,500" and "1500".
const MANY = 1500;
const tabs: TreeTab[] = Array.from({ length: MANY }, (_, i) => ({ id: `t${i}`, name: `T${i}`, stopsStatusChecks: false, items: [] }));
const d = { id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 1, tabs } as unknown as TreeDashboard;

describe('tab messages over 999 tabs', () => {
  it('the delete question: its title, its "and N more" and its button', () => {
    const r = describeTabDelete(d, tabs.map((t) => t.id));
    expect(r.title).toBe('Delete these 1,500 tabs?');
    expect(r.message).toContain('and 1,495 more: 1,500 tabs, all empty');
    expect(r.confirmText).toBe('Delete 1,500 tabs');
  });
  it('the Delete label, the words for what moved and the keep-one-tab rule', () => {
    expect(deleteTabsLabel(MANY)).toBe('Delete 1,500 tabs');
    expect(theseTabs(tabs)).toBe('the 1,500 tabs');
    expect(allTabsReason(MANY)).toBe('A dashboard needs at least one tab: these are all 1,500 of its tabs. Untick one to keep it.');
  });
});
