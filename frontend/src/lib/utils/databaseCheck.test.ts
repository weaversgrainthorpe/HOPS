import { describe, it, expect } from 'vitest';
import { parseCheckStatus, runningPartText, checkedLines, checkedHeadingWords, checkView, outsideFound, uncheckedList } from './databaseCheck';
import { formatDate, backupTime } from './dateTime';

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

  // Review 3.6d D10: what the checks couldn't record is read as HOPS sent it; none is absent.
  it("reads what the checks couldn't record", () => {
    expect(parseCheckStatus({ running: false, last: null, notRecorded: 'HOPS couldn\'t record it.' }).notRecorded).toBe("HOPS couldn't record it.");
    expect('notRecorded' in parseCheckStatus({ running: false, last: null })).toBe(false);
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
    expect(lines.map((l) => l.part)).toEqual(['file', 'tables', 'links', 'data', 'outside', 'backups']);
    expect(lines.find((l) => l.part === 'tables')?.tone).toBe('warning');
    expect(lines.find((l) => l.part === 'data')?.text).toBe("no problems (its counts couldn't be read)");
  });

  // Task 195: Check database's outside-pictures part: "none found", what it found (listed below), or
  // "couldn't check" (never "none found"); one this page can't read is left out, never guessed.
  it('the outside pictures part: none found, found, couldn\'t check', () => {
    const ok = parseCheckStatus({ running: false, last: last({ parts: [{ part: 'outside', state: 'ok', problems: 0, outside: [] }] }) });
    expect(checkedLines(ok.last!).find((l) => l.part === 'outside')).toMatchObject({ name: 'Outside pictures', text: 'none found', tone: 'ok' });
    const found = parseCheckStatus({
      running: false,
      last: last({
        parts: [
          {
            part: 'outside', state: 'problems', problems: 2,
            outside: [{ address: 'https://192.0.2.10/a.png', picture: 'icon', key: 'k1', iconUses: [] }, { address: 7, picture: 'icon', key: 'k2' }]
          }
        ]
      })
    });
    const part = found.last!.parts!.find((p) => p.part === 'outside')!;
    expect(part.outside).toEqual([{ address: 'https://192.0.2.10/a.png', picture: 'icon', key: 'k1', iconUses: [] }]);
    expect(outsideFound(found.last!)).toBe(2);
    expect(checkedLines(found.last!).find((l) => l.part === 'outside')).toMatchObject({ text: '2 pictures at a web address on another site (listed below)', tone: 'warning' });
    const couldnt = parseCheckStatus({ running: false, last: last({ parts: [{ part: 'outside', state: 'couldnt', problems: 0, reason: 'HOPS couldn\'t look for them: the disk' }] }) });
    expect(checkedLines(couldnt.last!).find((l) => l.part === 'outside')?.text).toBe("couldn't check: HOPS couldn't look for them: the disk");
    expect(uncheckedList(couldnt.last!)).toContain("the pictures at other sites' addresses: HOPS couldn't look for them: the disk");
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

  it('backups HOPS couldn\'t all check are named by THE backup time (seconds, always), in the Date and time style, and keep the damaged count (review F11, R2-1; owner 2026-12-05)', () => {
    const at = (parts: unknown[], style: 'named' | 'iso' = 'named') =>
      checkedLines(parseCheckStatus({ running: false, last: last({ trigger: 'button', parts }) }).last!, style).find((x) => x.part === 'backups');
    const one = { createdAt: '2026-11-01T08:37:48Z', kind: 'by-you', why: 'the disk is full' };
    const l = at([{ part: 'backups', state: 'couldnt', problems: 2, backupsChecked: 5, reason: "HOPS couldn't check 1 of the backups", uncheckedBackups: [one] }]);
    expect(l?.text).toBe(
      `couldn't check: HOPS couldn't check 1 of the backups: the backup from ${backupTime(one.createdAt, 'named')} (the disk is full). Of the 5 checked, 2 are damaged: they are marked in the list on Settings › Backups`
    );
    expect(l?.text).toContain('08:37:48');
    expect(l?.text).not.toMatch(/GMT/);
    // The style is the page's one Date and time style.
    expect(at([{ part: 'backups', state: 'couldnt', problems: 0, backupsChecked: 5, reason: 'r', uncheckedBackups: [one] }], 'iso')?.text).toContain(
      `the backup from ${backupTime(one.createdAt, 'iso')} (the disk is full)`
    );
    // Each has its seconds; two in the same second add what made them.
    const two = at([
      {
        part: 'backups',
        state: 'couldnt',
        problems: 0,
        backupsChecked: 5,
        reason: "HOPS couldn't check 4 of the backups",
        uncheckedBackups: [
          { createdAt: '2026-11-01T08:37:48Z', kind: 'by-you', why: 'a' },
          { createdAt: '2026-11-01T08:37:10Z', kind: 'startup', why: 'b' },
          { createdAt: '2026-11-01T08:37:10Z', kind: 'before-save', why: 'c' },
          { createdAt: '2026-11-01T08:36:00Z', kind: 'before-upgrade', upgradeTo: '3.2.1', why: 'd' },
          { createdAt: '2026-11-01T08:36:00Z', kind: 'something-new', why: 'e' },
          { why: "its details couldn't be read" },
          { rest: true, why: 'the check was stopped' }
        ]
      }
    ])?.text;
    expect(two).toContain(`the backup from ${backupTime('2026-11-01T08:37:48Z', 'named')} (a)`);
    expect(two).toContain(`the backup from ${backupTime('2026-11-01T08:37:10Z', 'named')} (When HOPS started) (b)`);
    expect(two).toContain(`the backup from ${backupTime('2026-11-01T08:37:10Z', 'named')} (Before a change) (c)`);
    // What made it: its stored reason, in Settings › Backups' words (one list of words; never a raw word).
    expect(two).toContain(`the backup from ${backupTime('2026-11-01T08:36:00Z', 'named')} (Before the upgrade to 3.2.1) (d)`);
    expect(two).toContain(`the backup from ${backupTime('2026-11-01T08:36:00Z', 'named')} (Other) (e)`);
    expect(two).toContain("a backup file (its details couldn't be read) and the rest (the check was stopped)");
    // Sent without the list (or an older HOPS): the reason alone.
    expect(at([{ part: 'backups', state: 'couldnt', problems: 0, backupsChecked: 5, reason: 'x' }])?.text).toBe("couldn't check: x");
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

// Round 29 (r28 leftover, no dead fields): the server no longer sends the damage's reason (nothing shows it), so a
// record of damage with only its time is read, never "couldn't be read".
describe('the damage on record without a reason (round 29)', () => {
	it('is read from its time alone', () => {
		const s = parseCheckStatus({ running: false, last: null, damaged: { since: '2026-12-08T10:00:00Z' } });
		expect(s.damaged).toEqual({ since: '2026-12-08T10:00:00Z' });
	});
});
