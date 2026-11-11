import { describe, it, expect } from 'vitest';
import { summaryText, notCheckedText, watchTiles } from './linkCheck';
import type { LinkCheck } from './api';
import type { LayoutDashboard } from '$lib/types/layout';

const none = { sshScripts: 0, notes: 0, noAddress: 0, notWeb: 0, blocked: 0 };
const fail = (id: string) => ({
  id, name: id, url: `http://${id}.example.lan`, dashboardId: 'd', dashboardPath: '/d', dashboardName: 'D',
  tabId: 't', folderIds: [], path: ['D', 'Main'], reason: 'connection refused', ssh: false, watched: false
});
const check = (over: Partial<LinkCheck>): LinkCheck => ({
  id: 'x', state: 'done', total: 0, checked: 0, sshTotal: 0, answered: 0, failed: [], notChecked: none,
  startedAt: '2026-11-11T00:00:00Z', ...over
});

describe('summaryText', () => {
  it('says what was checked and how many did not answer, plural-correct', () => {
    expect(summaryText(check({ total: 118, checked: 118, failed: Array.from({ length: 6 }, (_, i) => fail(`f${i}`)) })))
      .toBe("Checked 118 tiles: 6 didn't answer.");
    expect(summaryText(check({ total: 1, checked: 1, failed: [fail('a')] }))).toBe("Checked 1 tile: 1 didn't answer.");
    expect(summaryText(check({ total: 2, checked: 2 }))).toBe('Checked 2 tiles: both answered.');
    expect(summaryText(check({ total: 5, checked: 5 }))).toBe('Checked 5 tiles: all 5 answered.');
  });

  it('a check stopped before anything was checked never says all answered (M1)', () => {
    for (const state of ['cancelled', 'abandoned', 'stopped'] as const) {
      const s = summaryText(check({ state, total: 120, checked: 0 }));
      expect(s).toMatch(/: nothing was checked before it stopped\.$/);
      expect(s).not.toMatch(/every one|all .*answered/);
    }
    expect(summaryText(check({ state: 'cancelled', total: 120, checked: 7 })))
      .toBe('Cancelled after checking 7 of 120 tiles: all 7 checked answered.');
    expect(summaryText(check({ state: 'cancelled', total: 120, checked: 1 })))
      .toBe('Cancelled after checking 1 of 120 tiles: the 1 checked answered.');
  });

  it('zero probe-able tiles with addresses HOPS cannot test points at the counts (L4)', () => {
    expect(summaryText(check({ total: 0, notChecked: { ...none, notWeb: 2, blocked: 1 } })))
      .toBe('Nothing was checked: no link tile has an address HOPS can test (see below).');
  });

  it('zero link tiles is said plainly, never "all fine"', () => {
    const s = summaryText(check({ total: 0, notChecked: { ...none, notes: 2 } }));
    expect(s).toBe('Nothing was checked: there are no link tiles with an address to check.');
  });

  it('SSH tiles count as checked, and say how', () => {
    expect(summaryText(check({ total: 10, checked: 10, sshTotal: 4 })))
      .toBe('Checked 10 tiles (4 of them SSH, tested by connecting to their port): all 10 answered.');
    expect(summaryText(check({ total: 1, checked: 1, sshTotal: 1, failed: [fail('a')] })))
      .toBe("Checked 1 tile (an SSH tile, tested by connecting to its port): 1 didn't answer.");
  });

  it('progress, cancelled and stopped', () => {
    expect(summaryText(check({ state: 'running', total: 120, checked: 40 }))).toBe('Checked 40 of 120 tiles…');
    expect(summaryText(check({ state: 'cancelled', total: 120, checked: 40, failed: [fail('a')] })))
      .toBe("Cancelled after checking 40 of 120 tiles: 1 didn't answer so far.");
    expect(summaryText(check({ state: 'abandoned', total: 3, checked: 1, stopReason: 'the page stopped asking for progress' })))
      .toMatch(/^Stopped after checking 1 of 3 tiles \(the page stopped asking/);
  });
});

describe('notCheckedText', () => {
  it('lists every reason, plural-correct', () => {
    expect(notCheckedText(check({ notChecked: { sshScripts: 3, notes: 2, noAddress: 1, notWeb: 1, blocked: 2 } })))
      .toBe("Not checked: 3 SSH script tiles, 2 notes, 1 tile with no address, 1 tile whose address isn't http(s) or ssh, 2 blocked.");
    expect(notCheckedText(check({ notChecked: { ...none, sshScripts: 1, notes: 1 } }))).toBe('Not checked: 1 SSH script tile, 1 note.');
    expect(notCheckedText(check({}))).toBe('');
  });

  it('a stopped check says how many were not reached', () => {
    expect(notCheckedText(check({ state: 'cancelled', total: 10, checked: 4, notChecked: { ...none, notes: 1 } })))
      .toBe('Not checked: 6 link tiles not reached before it stopped, 1 note.');
  });
});

describe('watchTiles', () => {
  const dash = {
    id: 'd', name: 'D', path: '/d', revision: 3,
    tabs: [{ id: 't', name: 'Main', root: { columns: 48, children: [
      { kind: 'tile', id: 'a', name: 'A', url: 'http://a.example.lan' },
      { kind: 'tile', id: 'b', name: 'B', url: 'http://b.example.lan', statusCheck: { type: 'http', enabled: false, interval: 5, upCodes: '200-299' } },
      { kind: 'folder', id: 'f', name: 'F', display: 'expanded', content: { children: [
        { kind: 'tile', id: 'c', name: 'C', url: 'http://c.example.lan' }
      ] } }
    ] } }]
  } as unknown as LayoutDashboard;

  it('turns On the ticked tiles at any depth, keeps their rules, leaves others alone', () => {
    const { dashboard, found } = watchTiles(dash, new Set(['b', 'c', 'gone']));
    expect([...found].sort()).toEqual(['b', 'c']);
    const kids = dashboard.tabs[0].root.children as unknown as Array<Record<string, unknown>>;
    expect(kids[0].statusCheck).toBeUndefined();
    expect(kids[1].statusCheck).toEqual({ type: 'http', enabled: true, interval: 5, upCodes: '200-299' });
    const inner = (kids[2].content as { children: Array<Record<string, unknown>> }).children[0];
    expect(inner.statusCheck).toEqual({ type: 'http', enabled: true, interval: 60 });
    // The original is untouched.
    expect((dash.tabs[0].root.children[1] as unknown as { statusCheck: { enabled: boolean } }).statusCheck.enabled).toBe(false);
  });
});
