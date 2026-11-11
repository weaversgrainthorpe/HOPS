import { describe, it, expect } from 'vitest';
import { summaryText, notCheckedText, watchTiles } from './linkCheck';
import type { LinkCheck } from './api';
import type { LayoutDashboard } from '$lib/types/layout';

const none = { ssh: 0, sshScripts: 0, notes: 0, noAddress: 0, notWeb: 0, blocked: 0, refused: 0 };
const fail = (id: string) => ({
  id, name: id, url: `http://${id}.example.lan`, dashboardId: 'd', dashboardPath: '/d', dashboardName: 'D',
  tabId: 't', folderIds: [], path: ['D', 'Main'], reason: 'connection refused', watched: false
});
const check = (over: Partial<LinkCheck>): LinkCheck => ({
  id: 'x', state: 'done', total: 0, checked: 0, answered: 0, failed: [], notChecked: none, globalOff: false,
  startedAt: '2026-11-11T00:00:00Z', ...over
});

describe('summaryText', () => {
  it('says what was checked and how many did not answer, plural-correct', () => {
    expect(summaryText(check({ total: 118, checked: 118, failed: Array.from({ length: 6 }, (_, i) => fail(`f${i}`)) })))
      .toBe("Checked 118 tiles: 6 didn't answer.");
    expect(summaryText(check({ total: 1, checked: 1, failed: [fail('a')] }))).toBe("Checked 1 tile: 1 didn't answer.");
    expect(summaryText(check({ total: 2, checked: 2 }))).toBe('Checked 2 tiles: every one answered.');
  });

  it('zero link tiles is said plainly, never "all fine"', () => {
    const s = summaryText(check({ total: 0, notChecked: { ...none, notes: 2 } }));
    expect(s).toBe('Nothing was checked: there are no link tiles with a web address to check.');
  });

  it('global Off says nothing was contacted and why', () => {
    expect(summaryText(check({ globalOff: true, notChecked: { ...none, blocked: 4 } }))).toMatch(/turned off in Global settings/);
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
    expect(notCheckedText(check({ notChecked: { ssh: 4, sshScripts: 3, notes: 2, noAddress: 0, notWeb: 1, blocked: 1, refused: 1 } })))
      .toBe("Not checked: 4 SSH tiles, 3 SSH script tiles, 2 notes, 1 tile whose address isn't http(s), 1 blocked, 1 address HOPS never contacts.");
    expect(notCheckedText(check({ notChecked: { ...none, ssh: 1, notes: 1 } }))).toBe('Not checked: 1 SSH tile, 1 note.');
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
