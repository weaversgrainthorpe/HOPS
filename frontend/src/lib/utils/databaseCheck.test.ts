import { describe, it, expect } from 'vitest';
import { parseCheckStatus, runningPartText, checkedLines, checkedHeadingWords, checkView } from './databaseCheck';

// Task 178: what HOPS sends about each part of the database check, read strictly: anything this page
// can't read is said as such, never shown as fine.

const last = (over: Record<string, unknown> = {}) => ({
  outcome: 'ok',
  full: true,
  trigger: 'button',
  startedAt: '2026-11-25T10:00:00Z',
  checkedAt: '2026-11-25T10:00:01Z',
  tookMs: 8,
  physical: 'sound',
  count: 0,
  findings: [],
  dataChecked: true,
  ...over
});

describe('databaseCheck parts', () => {
  it('reads the parts and the running part', () => {
    const s = parseCheckStatus({
      running: true,
      runningPart: 2,
      runningParts: 4,
      runningPartName: 'tables',
      last: last({
        parts: [
          { part: 'file', state: 'ok', problems: 0, sizeBytes: 2048 },
          { part: 'data', state: 'ok', problems: 0, counts: { dashboardsTotal: 1, dashboards: 1, tabs: 2, folders: 0, tiles: 5, notes: 0, pictures: 3 } }
        ]
      })
    });
    expect(runningPartText(s)).toBe("Checking HOPS's tables (part 2 of 4)…");
    expect(s.last?.parts?.[0].sizeBytes).toBe(2048);
    expect(s.last?.parts?.[1].counts?.tiles).toBe(5);
    expect(s.last?.parts?.[1].counts?.pictures).toBe(3);
  });

  it('a running check without a part it knows has no progress words', () => {
    expect(runningPartText({ runningPart: 1, runningParts: 4, runningPartName: 'mystery' })).toBeNull();
    expect(runningPartText({})).toBeNull();
  });

  it('counts it can\'t read are left out, never guessed; the line then says no counts', () => {
    const s = parseCheckStatus({
      running: false,
      last: last({ parts: [{ part: 'data', state: 'ok', problems: 0, counts: { dashboards: 'three' } }, { part: 'file', state: 'ok', problems: 0, sizeBytes: -1 }] })
    });
    const lines = checkedLines(s.last!);
    expect(s.last?.parts?.find((p) => p.part === 'data')?.counts).toBeUndefined();
    expect(lines.find((l) => l.part === 'file')?.text).toBe("the whole file read (size unknown), no damage");
    expect(lines.map((l) => l.part)).toEqual(['file', 'tables', 'links', 'data', 'backups']);
    expect(lines.find((l) => l.part === 'tables')?.tone).toBe('warning');
    expect(lines.find((l) => l.part === 'data')?.text).toBe("no problems (its counts couldn't be read)");
  });

  it('counts use the one number style', () => {
    const s = parseCheckStatus({
      running: false,
      last: last({ parts: [{ part: 'data', state: 'ok', problems: 0, counts: { dashboardsTotal: 2, dashboards: 2, tabs: 3, folders: 1200, tiles: 12345, notes: 0, pictures: 1500 } }] })
    });
    expect(checkedLines(s.last!).find((l) => l.part === 'data')?.text).toBe('2 dashboards, 3 tabs, 1,200 folders, 12,345 tiles, 1,500 icons and pictures in use, no problems');
  });

  it('took: from the server, in the one duration shape', () => {
    expect(checkedHeadingWords({ full: true, tookMs: 65_000 }, 'WHEN', () => '1 minute 5 seconds')).toBe('full check, WHEN, took 1 minute 5 seconds');
  });

  it('tiles and notes are said the same way as Import says them, through the same helper', async () => {
    const { tilesWords } = await import('./importResult');
    const s = parseCheckStatus({
      running: false,
      last: last({ parts: [{ part: 'data', state: 'ok', problems: 0, counts: { dashboardsTotal: 3, dashboards: 3, tabs: 7, folders: 33, tiles: 139, notes: 11, pictures: 240 } }] })
    });
    expect(tilesWords(139, 11)).toBe('139 tiles, 11 of them notes');
    expect(checkedLines(s.last!).find((l) => l.part === 'data')?.text).toBe(
      '3 dashboards, 7 tabs, 33 folders, 139 tiles, 11 of them notes, 240 icons and pictures in use, no problems'
    );
  });

  it('Check database says the backups as a fifth part (Task 187); other checks have four', () => {
    const at = (parts: unknown[], trigger = 'button') => checkedLines(parseCheckStatus({ running: false, last: last({ trigger, parts }) }).last!);
    expect(at([{ part: 'backups', state: 'ok', problems: 0, backupsChecked: 1234 }]).find((l) => l.part === 'backups')).toMatchObject({ name: 'Backups', tone: 'ok', text: '1,234 checked, none damaged' });
    expect(at([{ part: 'backups', state: 'problems', problems: 1, backupsChecked: 23 }]).find((l) => l.part === 'backups')).toMatchObject({ tone: 'warning', text: '23 checked, 1 damaged: it is marked in the list on Settings › Backups' });
    expect(at([{ part: 'backups', state: 'ok', problems: 0, backupsChecked: 0 }]).find((l) => l.part === 'backups')?.tone).toBe('warning');
    expect(at([{ part: 'backups', state: 'couldnt', problems: 0, reason: 'HOPS couldn\'t list its backups' }]).find((l) => l.part === 'backups')?.text).toBe("couldn't check: HOPS couldn't list its backups");
    // Sent without its count: said as unreadable, never as fine.
    expect(at([{ part: 'backups', state: 'ok', problems: 0 }]).find((l) => l.part === 'backups')?.tone).toBe('warning');
    // Missing from a Check database result: said as unreadable.
    expect(at([]).find((l) => l.part === 'backups')?.state).toBe('unknown');
    expect(at([], 'start').map((l) => l.part)).toEqual(['file', 'tables', 'links', 'data']);
    expect(runningPartText({ runningPart: 5, runningParts: 5, runningPartName: 'backups' })).toBe('Checking the backups (part 5 of 5)…');
  });

  it('backups HOPS couldn\'t all check keep the damaged count found among the others (review F11)', () => {
    const at = (parts: unknown[]) => checkedLines(parseCheckStatus({ running: false, last: last({ trigger: 'button', parts }) }).last!);
    const l = at([{ part: 'backups', state: 'couldnt', problems: 2, backupsChecked: 5, reason: "HOPS couldn't check 1 of the backups: the backup from 1 Nov 2026 (the disk is full)" }]).find((x) => x.part === 'backups');
    expect(l?.text).toBe("couldn't check: HOPS couldn't check 1 of the backups: the backup from 1 Nov 2026 (the disk is full). Of the 5 checked, 2 are damaged: they are marked in the list on Settings › Backups");
    const none = at([{ part: 'backups', state: 'couldnt', problems: 0, backupsChecked: 5, reason: 'x' }]).find((x) => x.part === 'backups');
    expect(none?.text).toBe("couldn't check: x");
  });

  it('a damaged backup or one HOPS couldn\'t check is never "ok" (Task 187); data problems still come first', () => {
    const view = (parts: unknown[], over: Record<string, unknown> = {}) => checkView(parseCheckStatus({ running: false, last: last({ parts, ...over }) }).last!);
    expect(view([{ part: 'backups', state: 'ok', problems: 0, backupsChecked: 3 }])).toBe('ok');
    expect(view([{ part: 'backups', state: 'problems', problems: 1, backupsChecked: 3 }])).toBe('backups');
    expect(view([{ part: 'backups', state: 'couldnt', problems: 0, reason: 'x' }])).toBe('couldnt');
    expect(
      view([{ part: 'backups', state: 'problems', problems: 1, backupsChecked: 3 }], {
        outcome: 'problems',
        count: 1,
        findings: [{ kind: 'data', text: 'A tile has no name.' }]
      })
    ).toBe('problems');
  });
});
