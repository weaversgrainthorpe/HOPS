import { describe, it, expect } from 'vitest';
import { parseCheckStatus, runningPartText, checkedLines, checkedHeadingWords, checkView, backupsToLookAt } from './databaseCheck';
import { backupTime } from './dateTime';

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

  // What the checks couldn't record is read as HOPS sent it; none is absent.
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
    expect(lines.map((l) => l.part)).toEqual(['file', 'tables', 'links', 'data', 'backups']);
    expect(lines.find((l) => l.part === 'tables')?.tone).toBe('warning');
    expect(lines.find((l) => l.part === 'data')?.text).toBe("no problems (its counts couldn't be read)");
  });

  // Check database's lines are five, Backups the fifth: HOPS's tables can't hold a picture at another site's address,
  // so no part looks for one and no line says "none found" for a look that never happens.
  it('Check database says five parts, Backups the fifth, and no Outside pictures line', () => {
    const s = parseCheckStatus({ running: false, last: last() });
    const lines = checkedLines(s.last!);
    expect(lines.map((l) => l.name)).toEqual(['The database file', "HOPS's tables", 'Links between records', 'Your saved data', 'Backups']);
    expect(lines.some((l) => /outside/i.test(l.name))).toBe(false);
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

  // Task 4.1 (batch-2 review C8): files in the pictures folder HOPS didn't make are named and said to be left where they
  // are: never a problem, never HOPS's leftover, never offered for Delete.
  it("names the files in the pictures folder HOPS didn't make, and says HOPS leaves them", () => {
    const data = (over: Record<string, unknown>) =>
      checkedLines(
        parseCheckStatus({
          running: false,
          last: last({ parts: [{ part: 'data', state: 'ok', problems: 0, counts: { dashboardsTotal: 1, dashboards: 1, tabs: 2, folders: 1, tiles: 3, notes: 1, pictures: 1, ...over } }] })
        }).last!
      ).find((l) => l.part === 'data');
    const one = data({ notHopsFiles: 1, notHopsNames: ['holiday.jpg'] });
    expect(one?.tone).toBe('ok');
    expect(one?.text).toBe(
      '1 dashboard, 2 tabs, 1 folder, 3 tiles, 1 of them a note, 1 icon or picture in use, no problems. HOPS\'s pictures folder also holds 1 file HOPS didn\'t make ("holiday.jpg"); HOPS doesn\'t use it and leaves it where it is. Nothing to do'
    );
    expect(data({ notHopsFiles: 12, notHopsNames: ['a.jpg', 'b.jpg'] })?.text).toContain(
      'also holds 12 files HOPS didn\'t make ("a.jpg", "b.jpg" and 10 more); HOPS doesn\'t use them and leaves them where they are. Nothing to do'
    );
    expect(data({})?.text).not.toContain('pictures folder');
    expect(data({ notHopsFiles: 'x' })?.text).not.toContain('pictures folder');
  });

  // Task 4.1b (owner, 2026-12-18, option b): a detector kept for a built-in this release of HOPS doesn't have is worth
  // knowing, never a problem: your copy that still applies to scans is named, with Delete on the Detectors page if you
  // no longer want it; one switched off does nothing, and there is nothing to do.
  it("says the detectors of built-ins this HOPS doesn't have as worth knowing", () => {
    const data = (over: Record<string, unknown>) =>
      checkedLines(
        parseCheckStatus({
          running: false,
          last: last({ parts: [{ part: 'data', state: 'ok', problems: 0, counts: { dashboardsTotal: 1, dashboards: 1, tabs: 2, folders: 1, tiles: 3, notes: 1, pictures: 1, ...over } }] })
        }).last!
      ).find((l) => l.part === 'data');
    const on = data({ oldDetectorsOn: 1, oldDetectorsOnNames: ['Old App'] });
    expect(on?.tone).toBe('ok');
    expect(on?.text).toBe(
      '1 dashboard, 2 tabs, 1 folder, 3 tiles, 1 of them a note, 1 icon or picture in use, no problems. Your copy of 1 built-in detector this release of HOPS doesn\'t have ("Old App") still applies to scans: nothing to do if you still want it; if not, click Delete on its row on Settings › Discovery › Detectors'
    );
    expect(data({ oldDetectorsOn: 3, oldDetectorsOnNames: ['A', 'B', 'C'] })?.text).toContain(
      'Your copies of 3 built-in detectors this release of HOPS doesn\'t have ("A", "B" and "C") still apply to scans: nothing to do if you still want them; if not, click Delete on their rows on Settings › Discovery › Detectors'
    );
    const off = data({ oldDetectorsOff: 2, oldDetectorsOffNames: ['Old Two'] });
    expect(off?.tone).toBe('ok');
    expect(off?.text).toContain(
      'no problems. 2 built-in detectors you switched off ("Old Two" and 1 more) aren\'t in this release of HOPS, so they do nothing. Nothing to do'
    );
    expect(data({ oldDetectorsOff: 1 })?.text).toContain(
      'no problems. 1 built-in detector you switched off isn\'t in this release of HOPS, so it does nothing. Nothing to do'
    );
    const both = data({ notHopsFiles: 1, notHopsNames: ['holiday.jpg'], oldDetectorsOn: 1, oldDetectorsOnNames: ['Old App'], oldDetectorsOff: 1 })?.text ?? '';
    expect(both).toContain('leaves it where it is. Nothing to do. Your copy of 1 built-in detector');
    expect(both).toContain('Settings › Discovery › Detectors. 1 built-in detector you switched off');
    expect(data({})?.text).not.toContain('detector');
    expect(data({ oldDetectorsOn: 'x', oldDetectorsOff: -1 })?.text).not.toContain('detector');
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

  // Task 4.1: the backups part also counts what Settings › Backups lists for the admin to look at, besides damaged
  // backups; it is said on the part's line and in the card above, never as a problem with the database.
  it('the backups part says what Settings › Backups lists to look at, and the card says it too', () => {
    const files = { noFile: 1, notListed: 2, setAside: 1, oldFiles: 3, onlyCopies: 1 };
    const result = (part: Record<string, unknown>) => parseCheckStatus({ running: false, last: last({ trigger: 'button', parts: [
      { part: 'file', state: 'ok', problems: 0, sizeBytes: 1 }, { part: 'tables', state: 'ok', problems: 0 }, { part: 'links', state: 'ok', problems: 0 },
      { part: 'data', state: 'ok', problems: 0, counts: { dashboardsTotal: 1, dashboards: 1, tabs: 1, folders: 0, tiles: 1, notes: 0, pictures: 0 } },
      { part: 'backups', ...part }] }) }).last!;
    const items =
      "1 backup that has no file, so it can't be restored; 2 files in the backups folder that aren't in the list; " +
      '1 copy of the database HOPS set aside; 3 old files HOPS no longer uses (1 of them may be the only copy of one of your pictures)';
    const listed = `Settings › Backups also lists: ${items}`;
    const r = result({ state: 'problems', problems: 0, backupsChecked: 4, files });
    expect(checkedLines(r).find((l) => l.part === 'backups')).toMatchObject({ tone: 'warning', text: `4 checked, none damaged. ${listed}` });
    expect(checkView(r)).toBe('backups');
    expect(backupsToLookAt(r)).toBe(items);
    const both = result({ state: 'problems', problems: 1, backupsChecked: 4, files: { ...files, notListed: 0, setAside: 0, oldFiles: 0, onlyCopies: 0 } });
    expect(checkedLines(both).find((l) => l.part === 'backups')?.text).toBe(
      "4 checked, 1 damaged: it is marked in the list on Settings › Backups. Settings › Backups also lists: 1 backup that has no file, so it can't be restored"
    );
    // None of them: as before.
    const none = result({ state: 'ok', problems: 0, backupsChecked: 4, files: { noFile: 0, notListed: 0, setAside: 0, oldFiles: 0, onlyCopies: 0 } });
    expect(checkedLines(none).find((l) => l.part === 'backups')?.text).toBe('4 checked, none damaged');
    expect(checkView(none)).toBe('ok');
    expect(backupsToLookAt(none)).toBe('');
    // Couldn't look: said as couldn't check, with what it did find.
    const part = result({ state: 'couldnt', problems: 0, backupsChecked: 4, reason: "HOPS couldn't look for the old files HOPS no longer uses", files: { ...files, unchecked: 'x' } });
    expect(checkedLines(part).find((l) => l.part === 'backups')?.text).toBe(`couldn't check: HOPS couldn't look for the old files HOPS no longer uses. ${listed}`);
    expect(checkView(part)).toBe('couldnt');
  });

  it('two backups made in the same second before a change are told apart by what each was made before, as the backup list names them', () => {
    const at = '2026-11-01T08:37:10Z';
    const text = checkedLines(parseCheckStatus({ running: false, last: last({ trigger: 'button', parts: [
      { part: 'backups', state: 'couldnt', problems: 0, backupsChecked: 5, reason: "HOPS couldn't check 2 of the backups", uncheckedBackups: [
        { createdAt: at, kind: 'before-save', beforeChange: 'saving "Home"', why: 'a' },
        { createdAt: at, kind: 'before-save', beforeChange: 'deleting "Lab"', why: 'b' }
      ] }] }) }).last!, 'named').find((l) => l.part === 'backups')?.text;
    expect(text).toContain(`the backup from ${backupTime(at, 'named')} (Before saving "Home") (a)`);
    expect(text).toContain(`the backup from ${backupTime(at, 'named')} (Before deleting "Lab") (b)`);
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
