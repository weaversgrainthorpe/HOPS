import { describe, it, expect } from 'vitest';
import { parseCheckStatus, runningPartText, checkedLines, checkedHeadingWords } from './databaseCheck';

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
    expect(lines.map((l) => l.part)).toEqual(['file', 'tables', 'links', 'data']);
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
});
