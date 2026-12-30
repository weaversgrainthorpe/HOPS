import { wireFixture } from '../../test/wireShape';
import { describe, it, expect } from 'vitest';
import { copyBase, copyName, copyNameFitting, copyNames } from './copyName';
import { MAX_DASHBOARD_NAME } from '../generated/limits';
import { copyNodes, duplicateNode, duplicateTab, moveNodes, pasteSnapshot } from './treeOps';
import type { TreeDashboard, TreeItem } from '../types/layout';
import copyNameCases from '../../../../backend/internal/api/testdata/copy_name_cases.json';

// Task 31: one naming rule for every copy. Duplicate always says "(Copy)"; Paste and Copy only when
// the name is taken there; Cut and Move never rename.

describe('copyName', () => {
  it('Duplicate: "<name> (Copy)", then (Copy 2), (Copy 3)… when taken', () => {
    expect(copyName('Router', ['Router'], true)).toBe('Router (Copy)');
    expect(copyName('Router', ['Router', 'Router (Copy)'], true)).toBe('Router (Copy 2)');
    expect(copyName('Router', ['Router', 'Router (Copy)', 'Router (Copy 2)'], true)).toBe('Router (Copy 3)');
  });

  it('a copy of a copy is numbered, never "(Copy) (Copy)"', () => {
    expect(copyName('Router (Copy)', ['Router', 'Router (Copy)'], true)).toBe('Router (Copy 2)');
    expect(copyName('Router (Copy 2)', ['Router', 'Router (Copy)', 'Router (Copy 2)'], true)).toBe('Router (Copy 3)');
    expect(copyBase('Router (copy 7)')).toBe('Router');
  });

  it('a free number is reused: (Copy) taken, (Copy 2) free', () => {
    expect(copyName('Router', ['Router', 'Router (Copy)', 'Router (Copy 3)'], true)).toBe('Router (Copy 2)');
  });

  it('Paste with no clash keeps the name; with a clash it is numbered as Duplicate', () => {
    expect(copyName('Router', ['NAS'], false)).toBe('Router');
    expect(copyName('Router', ['Router'], false)).toBe('Router (Copy)');
    expect(copyName('Router', ['Router', 'Router (Copy)'], false)).toBe('Router (Copy 2)');
  });

  it('a blank name stays blank', () => {
    expect(copyName('', [''], true)).toBe('');
  });

  it('several copies into one place never share a name', () => {
    expect(copyNames(['A', 'A'], [], false)).toEqual(['A', 'A (Copy)']);
    expect(copyNames(['A', 'B'], ['A', 'B'], true)).toEqual(['A (Copy)', 'B (Copy)']);
  });
});

const tile = (id: string, name: string, x = 0, y = 0): TreeItem =>
  { const it = ({ kind: 'link', id, name, link: { url: 'http://x.invalid', statusCheck: false }, placement: { x, y } }) as unknown as TreeItem; return wireFixture(it, 'item', 'placement' in (it as object)); };
const inner = (id: string, name: string): TreeItem => { const it = ({ kind: 'link', id, name, link: { url: 'http://x.invalid', statusCheck: false } }) as unknown as TreeItem; return wireFixture(it, 'item', 'placement' in (it as object)); };

function dash(): TreeDashboard {
  return wireFixture({
    id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 1,
    tabs: [
      {
        id: 't1', name: 'One', stopsStatusChecks: false,
        items: [
            tile('a', 'Router'), tile('b', 'NAS', 4),
            {
              kind: 'folder', id: 'f', name: 'Router', folder: { open: false, contentSize: 'medium', items: [inner('in', 'Printer')], showTitle: true, stopsStatusChecks: false }, size: 'medium',
              placement: { x: 0, y: 8, w: 12, h: 8 }
            } as unknown as TreeItem
          ]
      },
      { id: 't2', name: 'Two', stopsStatusChecks: false, items: [tile('z', 'Printer', 0, 0)] }
    ]
  } as unknown as TreeDashboard) as TreeDashboard;
}
const ids = (d: TreeDashboard) => new Set(JSON.stringify(d).match(/"id":"[^"]+"/g)!.map((s) => s.slice(6, -1)));
const nameOf = (d: TreeDashboard, id: string): string => {
  let out = '';
  const walk = (ns: TreeItem[]) => ns.forEach((n) => { if (n.id === id) out = n.name; if (n.kind === 'folder') walk(n.folder.items); });
  d.tabs.forEach((t) => walk(t.items));
  return out;
};

describe('the naming rule in the editor', () => {
  it('Duplicate of a tile and of a folder: (Copy), then (Copy 2)', () => {
    const d = dash();
    const r1 = duplicateNode(d, 'a', ids(d));
    expect(nameOf(r1.dashboard, r1.newId)).toBe('Router (Copy)');
    const r2 = duplicateNode(r1.dashboard, 'a', ids(r1.dashboard));
    expect(nameOf(r2.dashboard, r2.newId)).toBe('Router (Copy 2)');
    const r3 = duplicateNode(r2.dashboard, r1.newId, ids(r2.dashboard)); // a copy of the copy
    expect(nameOf(r3.dashboard, r3.newId)).toBe('Router (Copy 3)');
    // The folder named "Router" is another kind: its copy is "Router (Copy)" too.
    const rf = duplicateNode(r3.dashboard, 'f', ids(r3.dashboard));
    expect(nameOf(rf.dashboard, rf.newId)).toBe('Router (Copy)');
    // Inside the copied folder, names are kept.
    expect(JSON.stringify(rf.dashboard)).toContain('"Printer"');
  });

  it('Duplicate inside a folder', () => {
    const d = dash();
    const r = duplicateNode(d, 'in', ids(d));
    expect(nameOf(r.dashboard, r.newId)).toBe('Printer (Copy)');
  });

  it('Paste: no clash keeps the name, a clash adds (Copy)', () => {
    const d = dash();
    const snap = [structuredClone(tile('a', 'Router'))];
    const away = pasteSnapshot(d, snap, { tabId: 't2' }, [{ x: 20, y: 0, w: 4, h: 4 }], ids(d));
    expect(nameOf(away.dashboard, away.newIds[0])).toBe('Router');
    const here = pasteSnapshot(d, snap, { tabId: 't1' }, [{ x: 20, y: 0, w: 4, h: 4 }], ids(d));
    expect(nameOf(here.dashboard, here.newIds[0])).toBe('Router (Copy)');
    const intoFolder = pasteSnapshot(d, [inner('p', 'Printer')], { tabId: 't1', folderId: 'f' }, 9, ids(d));
    expect(nameOf(intoFolder.dashboard, intoFolder.newIds[0])).toBe('Printer (Copy)');
  });

  it('Copy (Move or copy to…) follows the paste rule', () => {
    const d = dash();
    const r = copyNodes(d, ['b'], { tabId: 't2' }, [{ x: 20, y: 0, w: 4, h: 4 }], ids(d));
    expect(nameOf(r.dashboard, r.newIds[0])).toBe('NAS');
    const r2 = copyNodes(d, ['in'], { tabId: 't2' }, [{ x: 20, y: 0, w: 4, h: 4 }], ids(d));
    expect(nameOf(r2.dashboard, r2.newIds[0])).toBe('Printer (Copy)');
  });

  it('Move (and so Cut + Paste) never renames, even onto a clash', () => {
    const d = dash();
    const r = moveNodes(d, ['in'], { tabId: 't2' }, [{ x: 20, y: 0, w: 4, h: 4 }]);
    expect(nameOf(r, 'in')).toBe('Printer');
  });

  it('tab Duplicate: (Copy), then (Copy 2), and a copy of a copy', () => {
    const d = dash();
    const r1 = duplicateTab(d, 't1', ids(d));
    expect(r1.dashboard.tabs.map((t) => t.name)).toEqual(['One', 'Two', 'One (Copy)']);
    const r2 = duplicateTab(r1.dashboard, 't1', ids(r1.dashboard));
    expect(r2.dashboard.tabs.at(-1)!.name).toBe('One (Copy 2)');
    const r3 = duplicateTab(r2.dashboard, r1.tabId, ids(r2.dashboard));
    expect(r3.dashboard.tabs.at(-1)!.name).toBe('One (Copy 3)');
  });

  // Task 7.27: a dashboard's copy name was shortened to fit, a tab's wasn't, so Save refused the copy.
  it('tab Duplicate of a long name: shortened so the ending fits, as a dashboard\'s is', () => {
    const d = dash();
    d.tabs[0].name = 'n'.repeat(MAX_DASHBOARD_NAME);
    const r1 = duplicateTab(d, 't1', ids(d));
    expect(r1.dashboard.tabs.at(-1)!.name).toBe(`${'n'.repeat(MAX_DASHBOARD_NAME - 7)} (Copy)`);
    const r2 = duplicateTab(r1.dashboard, 't1', ids(r1.dashboard));
    // A second copy: still within the limit, and not the first one's name.
    expect(r2.dashboard.tabs.at(-1)!.name).toBe(`${'n'.repeat(MAX_DASHBOARD_NAME - 9)} (Copy)`);
    expect(r2.dashboard.tabs[0].name).toHaveLength(MAX_DASHBOARD_NAME); // the original keeps its name
  });
});

describe('showSafely (Task 31 fix round 1)', () => {
  it('a failure to show a copy is said in its own words every time, never as an animation notice', async () => {
    const { showSafely } = await import('./showCopies');
    const { toast } = await import('#lib/stores/toast.ts');
    const { get } = await import('svelte/store');
    toast.clear();
    for (let i = 0; i < 2; i++) expect(showSafely(() => { throw new Error('boom'); })).toBeNull();
    const msgs = get(toast).map((t) => t.message);
    expect(msgs).toHaveLength(2);
    expect(msgs[0]).toMatch(/copy was made, but HOPS couldn't take you to it/);
    expect(msgs.some((m) => /Animations/.test(m))).toBe(false);
  });
});

// THE copy-naming rule's shared cases, run by the server's tests too (decision 16):
// backend/internal/api/testdata/copy_name_cases.json.
describe('copyName: the shared cases (copy_name_cases.json)', () => {
  it("gives the server's name for every case", () => {
    expect(copyNameCases.cases.length).toBeGreaterThan(0);
    for (const c of copyNameCases.cases) {
      expect(copyName(c.name, c.taken, c.always), `${JSON.stringify(c.name)} in ${JSON.stringify(c.taken)}`).toBe(c.want);
    }
  });

  it("keeps a dashboard's or a tab's copy name within the limit as the server does, for every case", () => {
    expect(copyNameCases.fitting.length).toBeGreaterThan(0);
    for (const c of copyNameCases.fitting) {
      expect(copyNameFitting(c.name, c.taken, c.always), `${JSON.stringify(c.name)} in ${JSON.stringify(c.taken)}`).toBe(c.want);
    }
  });
});
