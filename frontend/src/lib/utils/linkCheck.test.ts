import { describe, it, expect } from 'vitest';
import {
  REASON_GROUPS, summaryText, notCheckedText, watchTiles, reasonGroup, filterRows, sortRows, validView, provenanceText,
  folderOptions, viewFrom, hiddenTickedText, DEFAULT_VIEW
} from './linkCheck';
import type { LinkCheck, LinkCheckFailure } from './api';
import type { TreeDashboard } from '#lib/types/layout.ts';

const none = { sshScripts: 0, notes: 0, noAddress: 0, notWeb: 0, blocked: 0 };
const fail = (id: string) => ({
  id, name: id, url: `http://${id}.example.lan`, dashboardId: 'd', dashboardPath: '/d', dashboardName: 'D',
  tabId: 't', folderIds: [], path: ['D', 'Main'], reason: 'connection refused', ssh: false, watched: false
});
const check = (over: Partial<LinkCheck>): LinkCheck => ({
  id: 'x', state: 'done', total: 0, checked: 0, sshTotal: 0, answered: 0, failed: [], notChecked: none,
  insideHops: { checked: 0, refused: [], unknown: [], unanswered: 0 }, startedAt: '2026-11-11T00:00:00Z', ...over
});

describe('summaryText', () => {
  it('every number in a sentence takes the one number style (Task 178 re-review, finding 10)', () => {
    const many = (n: number) => Array.from({ length: n }, (_, i) => fail(`f${i}`));
    expect(summaryText(check({ state: 'running', total: 1500, checked: 1200, failed: many(1100) }))).toBe(
      "Checked 1,200 of 1,500 tiles… 1,100 didn't answer so far."
    );
    expect(summaryText(check({ state: 'cancelled', total: 1500, checked: 1200 }))).toBe(
      'Cancelled after checking 1,200 of 1,500 tiles: all 1,200 checked answered.'
    );
    expect(summaryText(check({ state: 'stopped', total: 1500, checked: 1200, failed: many(1001) }))).toBe(
      "Stopped after checking 1,200 of 1,500 tiles: 1,001 didn't answer so far."
    );
    expect(summaryText(check({ total: 1500, checked: 1500, sshTotal: 1200 }))).toBe(
      'Checked 1,500 tiles (1,200 of them SSH, tested by connecting to their port): all 1,500 answered.'
    );
  });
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
      .toBe("Not checked: 3 remote script tiles, 2 notes, 1 tile with no address, 1 tile whose address isn't a web or SSH address, 2 blocked.");
    expect(notCheckedText(check({ notChecked: { ...none, sshScripts: 1, notes: 1 } }))).toBe('Not checked: 1 remote script tile, 1 note.');
    expect(notCheckedText(check({}))).toBe('');
  });

  it('a stopped check says how many were not reached', () => {
    expect(notCheckedText(check({ state: 'cancelled', total: 10, checked: 4, notChecked: { ...none, notes: 1 } })))
      .toBe('Not checked: 6 link tiles not reached before it stopped, 1 note.');
  });
});

describe('watchTiles', () => {
  const dash = {
    id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 3,
    tabs: [{ id: 't', name: 'Main', stopsStatusChecks: false, items: [
      { kind: 'link', id: 'a', name: 'A', link: { url: 'http://a.example.lan', statusCheck: false } },
      { kind: 'link', id: 'b', name: 'B', link: { url: 'http://b.example.lan', upCodes: [{ from: 200, to: 299 }], statusCheck: false } },
      { kind: 'folder', id: 'f', name: 'F', folder: { open: true, items: [
        { kind: 'link', id: 'c', name: 'C', link: { url: 'http://c.example.lan', statusCheck: false } }
      ], showTitle: true, stopsStatusChecks: false } }
    ] }]
  } as unknown as TreeDashboard;

  it('turns On the ticked tiles at any depth, keeps their rules, leaves others alone', () => {
    const { dashboard, found } = watchTiles(dash, new Set(['b', 'c', 'gone']));
    expect([...found].sort()).toEqual(['b', 'c']);
    const kids = dashboard.tabs[0].items as unknown as Array<Record<string, unknown>>;
    expect(kids[0].link).toEqual({ url: 'http://a.example.lan', statusCheck: false });
    expect(kids[1].link).toEqual({ url: 'http://b.example.lan', upCodes: [{ from: 200, to: 299 }], statusCheck: true });
    const inner = (kids[2].folder as { items: Array<Record<string, unknown>> }).items[0];
    expect(inner.link).toEqual({ url: 'http://c.example.lan', statusCheck: true });
    // The original is untouched.
    expect((dash.tabs[0].items[1] as unknown as { link: { statusCheck: boolean } }).link.statusCheck).toBe(false);
  });
});

describe('the results list', () => {
  const row = (over: Partial<LinkCheckFailure>): LinkCheckFailure => ({ ...fail('x'), ...over });

  it('groups reasons, keeping the exact text on the row', () => {
    expect(reasonGroup({ reason: 'timed out after 10 s' })).toBe('timeout');
    expect(reasonGroup({ reason: 'connection refused' })).toBe('connect');
    expect(reasonGroup({ reason: 'name not found (DNS)' })).toBe('connect');
    expect(reasonGroup({ reason: 'host unreachable' })).toBe('connect');
    expect(reasonGroup({ reason: 'HTTP 404' })).toBe('http4');
    expect(reasonGroup({ reason: 'HTTP 503' })).toBe('http5');
    expect(reasonGroup({ reason: 'text not found in the first 256 KB' })).toBe('other');
    expect(reasonGroup({ reason: 'tls: bad certificate' })).toBe('other');
  });

  it('filters by place (a folder counts its sub-folders), reason, watchable and text', () => {
    const rows = [
      row({ id: 'a', name: 'NAS', folderIds: ['f1'], path: ['D', 'Main', 'Servers'] }),
      row({ id: 'b', name: 'Cam', folderIds: ['f1', 'f2'], path: ['D', 'Main', 'Servers', 'Cams'], reason: 'HTTP 503' }),
      row({ id: 'c', name: 'Plug', tabId: 't2', watched: true }),
      row({ id: 'd', name: 'Gone', gone: true, url: 'http://printer.lan' })
    ];
    const v = (o: Partial<typeof DEFAULT_VIEW>) => ({ ...DEFAULT_VIEW, ...o });
    const ids = (o: Partial<typeof DEFAULT_VIEW>) => filterRows(rows, v(o)).map((f) => f.id);
    expect(ids({ dashboard: 'd', tab: 't', folder: 'f1' })).toEqual(['a', 'b']);
    expect(ids({ dashboard: 'd', tab: 't', folder: 'f2' })).toEqual(['b']);
    expect(ids({ reason: 'http5' })).toEqual(['b']);
    expect(ids({ watchableOnly: true })).toEqual(['a', 'b']);
    expect(ids({ text: 'PRINTER' })).toEqual(['d']);
    expect(folderOptions(rows, 'd', 't').map((o) => [o.label, o.count])).toEqual([['Servers', 2], ['Servers › Cams', 1]]);
  });

  it('sorts; ties keep reading order', () => {
    const rows = [row({ id: 'b', name: 'b', order: 2 }), row({ id: 'a', name: 'B', order: 1 }), row({ id: 'c', name: 'a', order: 3, reason: 'HTTP 404' })];
    expect(sortRows(rows, 'where').map((f) => f.id)).toEqual(['a', 'b', 'c']);
    expect(sortRows(rows, 'name').map((f) => f.id)).toEqual(['c', 'a', 'b']);
    expect(sortRows(rows, 'reason').map((f) => f.id)).toEqual(['a', 'b', 'c']);
  });

  it('drops a remembered place no row is in, and reads a bad remembered view as the default', () => {
    const rows = [row({ id: 'a' })];
    expect(validView({ ...DEFAULT_VIEW, dashboard: 'gone', tab: 't', folder: 'f' }, rows)).toEqual(DEFAULT_VIEW);
    expect(validView({ ...DEFAULT_VIEW, dashboard: 'd', tab: 't' }, rows).tab).toBe('t');
    expect(viewFrom('nonsense')).toEqual(DEFAULT_VIEW);
    expect(viewFrom({ sort: 'bogus', reason: 'bogus', watchableOnly: 'yes' })).toEqual(DEFAULT_VIEW);
  });

  it('wording is plural-correct', () => {
    expect(hiddenTickedText(0)).toBe('');
    expect(hiddenTickedText(3)).toBe('3 ticked rows are hidden by the filters; Turn on status checks and Delete include them.');
  });

  it('says when the results are from, and that a stopped check is partial', () => {
    // In the HOPS time zone (UTC until HOPS sends another), whatever this browser's own (tenet 13).
    const now = new Date('2026-11-11T10:54:00Z');
    const at = '2026-11-11T10:42:00Z';
    expect(provenanceText(check({ finishedAt: at }), now)).toBe('Results of the check at 10:42 today (12 minutes ago).');
    expect(provenanceText(check({ state: 'stopped', finishedAt: at }), now)).toBe(
      'Results of the check at 10:42 today (12 minutes ago). It stopped before it finished, so these results are partial.'
    );
    expect(provenanceText(check({ finishedAt: '2026-11-09T08:05:00Z' }), now)).toBe(
      'Results of the check on 9 Nov 2026 at 08:05 (2 days ago).'
    );
    expect(provenanceText(check({ state: 'running' }), now)).toBe('');
    // A zero or unreadable time gives no provenance line, never "on an unknown time at an unknown time".
    expect(provenanceText(check({ finishedAt: '0001-01-01T00:00:00Z', startedAt: '0001-01-01T00:00:00Z' }), now)).toBe('');
    expect(provenanceText(check({ finishedAt: 'garbage', startedAt: '' }), now)).toBe('');
  });

  it("Task 170 (F5): an unmarked time is read by the one reader, as UTC, never this browser's local time", () => {
    const tz = process.env.TZ;
    process.env.TZ = 'Australia/Sydney'; // the browser's own zone, 11 hours ahead
    try {
      const now = new Date('2026-11-11T10:54:00Z');
      expect(provenanceText(check({ finishedAt: '2026-11-11 10:42:00' }), now)).toBe('Results of the check at 10:42 today (12 minutes ago).');
    } finally {
      if (tz === undefined) delete process.env.TZ;
      else process.env.TZ = tz;
    }
  });
});

describe('reasonGroup (Task 72, plain words 3.2)', () => {
  it("uses HOPS's group when it sends one, so a custom answer code groups by its code", () => {
    expect(reasonGroup({ reason: `Answering with an error: it answered 404, which isn't in this tile's "Only these answer codes" list`, kind: 'http4' })).toBe('http4');
    expect(reasonGroup({ reason: 'Offline: no answer within 10 seconds', kind: 'timeout' })).toBe('timeout');
  });
  it('the Reason filter names the groups in plain words, never HTTP 4xx', () => {
    expect(REASON_GROUPS.map(([, l]) => l).join(' ')).not.toMatch(/HTTP [45]xx/);
  });
});
