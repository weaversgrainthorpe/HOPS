import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';

vi.mock('#lib/utils/api.ts', async (orig) => ({
  ...(await orig<typeof import('#lib/utils/api.ts')>()),
  getDatabaseCheck: vi.fn(),
  startDatabaseCheck: vi.fn()
}));
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}) }));
import { render, screen, fireEvent } from '@testing-library/svelte';
import DatabaseCheck from './DatabaseCheck.svelte';
import { getDatabaseCheck, startDatabaseCheck } from '#lib/utils/api.ts';
import { HopsUnreachableError } from '#lib/utils/errors.ts';
import type { CheckPart, CheckResult, CheckStatus } from '#lib/utils/databaseCheck.ts';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { FINDING_KINDS } from '#lib/generated/lists.ts';

// Task 169: Check database (on Settings › Database since Task 172). Each state is said in plain words; "couldn't check"
// is never shown as "No problems found"; one check at a time.

const result = (over: Partial<CheckResult> = {}): CheckResult => ({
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
const idle = (last: CheckResult | null): CheckStatus => ({ running: false, last });

describe('DatabaseCheck', () => {
  beforeEach(() => {
    vi.mocked(getDatabaseCheck).mockReset();
    vi.mocked(startDatabaseCheck).mockReset();
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  // HOPS's tables can't hold a picture at another site's address, so Check database has no part looking for one: What
  // was checked has five lines, Backups the fifth, and the page offers no Remove them (its route is gone).
  it('What was checked: five lines, Backups the fifth, no Outside pictures line and never a Remove them', async () => {
    vi.mocked(getDatabaseCheck).mockResolvedValue(idle(result()));
    render(DatabaseCheck);
    const lines = [...(await screen.findByTestId('database-check-checked')).querySelectorAll('[data-part]')];
    expect(lines.map((l) => l.getAttribute('data-part'))).toEqual(['file', 'tables', 'links', 'data', 'backups']);
    expect(screen.getByTestId('database-check-checked').textContent).not.toMatch(/outside pictures/i);
    expect(screen.queryByRole('button', { name: 'Remove them' })).toBeNull();
  });

  // Fix round 23 (C4, the owner's preview: "6 problems" over 5 bullets, the 5th's Details and place out of sight): the
  // list sat in a box of its own that scrolled, so a problem below its edge showed no sign of being there. Every
  // problem counted is in the page, each with its words and its place, and no Details (fix round 25); the page
  // scrolls, never the list.
  it('lists every problem it counts, of every kind, each with its words and place and no Details, in the page itself', async () => {
    const place = (n: number) => ({ kind: 'dashboard', id: `d${n}`, name: `Dash ${n}`, dashboard: `Dash ${n}`, dashboardId: `d${n}`, dashboardPath: `/d${n}` });
    const findings = FINDING_KINDS.filter((k) => k !== 'damaged').flatMap((kind, k) =>
      Array.from({ length: 6 }, (_, i) => ({ kind, text: `Problem ${k}-${i}.`, place: place(k * 10 + i), ...({ detail: `detail ${k}-${i}` } as object) })));
    vi.mocked(getDatabaseCheck).mockResolvedValue(idle(result({ outcome: 'problems', count: findings.length, findings })));
    render(DatabaseCheck);
    const box = await screen.findByTestId('database-check-problems');
    const said = Number(/HOPS found (\d+) problems/.exec(box.textContent ?? '')?.[1]);
    const items = box.querySelectorAll('ul.findings > li');
    expect(said).toBe(findings.length);
    expect(items).toHaveLength(said);
    items.forEach((li, i) => {
      expect(li.textContent).toContain(findings[i].text);
      expect(li.querySelector('details')).toBeNull();
      expect(li.textContent).not.toMatch(/detail \d+-\d+/);
      expect(li.textContent).toContain(findings[i].place.name);
    });
    expect(box.textContent).not.toMatch(/more problems? (isn't|aren't) listed/);
    // The list is never a box that scrolls inside the page (it would hide the problems below its edge).
    const css = readFileSync(resolve(process.cwd(), 'src/lib/components/admin/DatabaseCheck.svelte'), 'utf8').split('<style')[1] ?? '';
    const rule = /\.findings\s*\{([^}]*)\}/.exec(css)?.[1];
    expect(rule).toBeDefined();
    expect(rule).not.toMatch(/max-height|overflow-y|overflow:\s*(auto|scroll|hidden)/);
  });

  it('no problems: says so, with when it was checked and how', async () => {
    vi.mocked(getDatabaseCheck).mockResolvedValue(idle(result()));
    render(DatabaseCheck);
    const ok = await screen.findByTestId('database-check-ok');
    expect(ok.textContent).toMatch(/No problems found \(.*2026.*\)/);
    expect(screen.getByTestId('database-check-last').textContent).toMatch(/Last checked .*2026.* \(Check database, the full check\)/);
  });

  it('says which kind of check ran last and when, and the last full check too', async () => {
    vi.mocked(getDatabaseCheck).mockResolvedValue({ running: false, lastFullAt: '2026-11-24T09:00:00Z', last: result({ trigger: 'backup', full: false }) });
    render(DatabaseCheck);
    const line = await screen.findByTestId('database-check-last');
    expect(line.textContent).toMatch(/Last checked .*2026.* \(before a backup\)/);
    expect(screen.getByTestId('database-check-last-full').textContent).toMatch(/Last full check: .*2026/);
  });

  it('problems: each one in plain words, with where it is (Locate)', async () => {
    vi.mocked(getDatabaseCheck).mockResolvedValue(
      idle(
        result({
          outcome: 'problems',
          count: 2,
          findings: [
            {
              kind: 'data',
              text: 'Its background is an uploaded picture (gone.png) that is no longer in HOPS.',
              place: { kind: 'dashboard', id: 'd1', name: 'Home', dashboard: 'Home', dashboardId: 'd1', dashboardPath: '/home' }
            },
            { kind: 'link', text: '1 icon in Settings › Icons is in a category that no longer exists. Nothing was changed.' }
          ]
        })
      )
    );
    render(DatabaseCheck);
    const list = await screen.findByTestId('database-check-problems');
    expect(list.textContent).toContain('HOPS found 2 problems in your saved data.');
    expect(list.textContent).toContain('HOPS changed nothing and keeps making backups.');
    expect(list.textContent).not.toContain('slightly wrong data');
    expect(list.textContent).toContain('gone.png');
    expect(screen.getByRole('button', { name: 'Locate Home' })).toBeTruthy();
    expect(screen.queryByTestId('database-check-ok')).toBeNull();
  });

  // The full check goes on after finding damage, so problems can be listed under the red damage; while
  // the database is damaged HOPS makes no backups, so the problems' heading never says it keeps making them.
  it('problems under damage: never "keeps making backups"; without damage it says so', async () => {
    const damagedWithProblem = result({
      outcome: 'damaged',
      physical: 'damaged',
      count: 2,
      findings: [
        { kind: 'damaged', text: "Part of the database file can't be read correctly." },
        { kind: 'data', text: 'A link tile has no address.' }
      ]
    });
    vi.mocked(getDatabaseCheck).mockResolvedValue(idle(damagedWithProblem));
    const first = render(DatabaseCheck);
    let list = await screen.findByTestId('database-check-problems');
    expect(list.textContent).toContain('HOPS found 1 problem in your saved data.');
    expect(list.textContent).toContain('HOPS changed nothing.');
    expect(list.textContent).not.toContain('keeps making backups');
    first.unmount();

    // Damage on record (an earlier check found it), the latest a quick one that can't see it: still no "keeps making".
    vi.mocked(getDatabaseCheck).mockResolvedValue({
      running: false,
      damaged: { since: '2026-11-24T09:00:00Z', byFull: true },
      last: result({ outcome: 'problems', full: false, count: 1, findings: [{ kind: 'data', text: 'A link tile has no address.' }] })
    } as CheckStatus);
    const second = render(DatabaseCheck);
    list = await screen.findByTestId('database-check-problems');
    expect(list.textContent).not.toContain('keeps making backups');
    second.unmount();

    vi.mocked(getDatabaseCheck).mockResolvedValue(
      idle(result({ outcome: 'problems', count: 1, findings: [{ kind: 'data', text: 'A link tile has no address.' }] }))
    );
    render(DatabaseCheck);
    list = await screen.findByTestId('database-check-problems');
    expect(list.textContent).toContain('HOPS changed nothing and keeps making backups.');
  });

  // What a check couldn't record is said on this page, in the server's words, never only logged.
  it("what a check couldn't record is said, as a warning", async () => {
    const words = 'HOPS couldn\'t record when the latest Check database ran, so the "Last full check" time shown is an earlier one.';
    vi.mocked(getDatabaseCheck).mockResolvedValue({ running: false, last: result(), notRecorded: words } as CheckStatus);
    render(DatabaseCheck);
    const note = await screen.findByTestId('database-check-not-recorded');
    expect(note.textContent?.replace(/\s+/g, ' ').trim()).toBe(words);
    expect(note.getAttribute('role')).toBe('alert');
  });

  // Review 3.6c list r5, R5-5b: a link between two of HOPS's own lists is said in the admin's words; HOPS's names for
  // those lists are only in HOPS's log (fix round 25: no Details).
  it('a link problem in lists the admin never sees by name: plain words, no Details', async () => {
    vi.mocked(getDatabaseCheck).mockResolvedValue(
      idle(
        result({
          outcome: 'problems',
          count: 1,
          findings: [
            {
              kind: 'link',
              text: "1 record HOPS keeps is linked to one that isn't there, so it may be missing from what HOPS shows. Nothing was changed. If something you made is missing or wrong, restore a backup made before this check: on Settings › Backups, click the circular-arrow button (Restore) on its row. Otherwise there is nothing to do.",
              ...({ detail: 'HOPS\'s "edit_leases" list, linked to its "dashboards" list' } as object)
            }
          ]
        })
      )
    );
    render(DatabaseCheck);
    const list = await screen.findByTestId('database-check-problems');
    expect(list.querySelector('.finding-text')!.textContent).toBe("1 record HOPS keeps is linked to one that isn't there, so it may be missing from what HOPS shows. Nothing was changed. If something you made is missing or wrong, restore a backup made before this check: on Settings › Backups, click the circular-arrow button (Restore) on its row. Otherwise there is nothing to do.");
    expect(list.querySelector('details')).toBeNull();
    expect(list.querySelector('pre')).toBeNull();
    expect(list.textContent).not.toContain('edit_leases');
  });

  it('damaged: the shared error look, plain words, no Details (SQLite\'s report is in HOPS\'s log)', async () => {
    vi.mocked(getDatabaseCheck).mockResolvedValue(
      idle(
        result({
          outcome: 'damaged',
          physical: 'damaged',
          count: 1,
          findings: [{ kind: 'damaged', text: "Part of the database file can't be read correctly.", ...({ detail: 'Tree 5 page 5: btreeInitPage() returns error code 11' } as object) }]
        })
      )
    );
    render(DatabaseCheck);
    const box = await screen.findByTestId('database-check-damaged');
    expect(box.classList.contains('alert-error')).toBe(true);
    expect(box.textContent).toMatch(/^\s*HOPS's database is damaged/);
    expect(box.querySelector('details')).toBeNull();
    expect(box.querySelector('pre')).toBeNull();
    expect(box.textContent).not.toContain('Details');
    expect(box.textContent).not.toContain('btreeInitPage');
  });

  it('damage on record shows as damaged even when the latest (quick) check passed (review I3)', async () => {
    vi.mocked(getDatabaseCheck).mockResolvedValue({
      running: false,
      last: result({ trigger: 'backup', full: false }),
      damaged: { since: '2026-11-24T08:00:00Z', byFull: true }
    });
    render(DatabaseCheck);
    const box = await screen.findByTestId('database-check-damaged');
    expect(box.textContent).toMatch(/click the circular-arrow button \(Restore\) on the row of one made before .*2026/);
    expect(box.textContent).toContain('only Check database (the full check) can clear it');
    expect(screen.queryByTestId('database-check-ok')).toBeNull();
  });

  // Review R27-4 (owner, 2026-12-08: "failure technical details should go"): "HOPS's database is damaged" reads the same
  // on every row and page, with no bracket of what the check found (HOPS's log has it; the findings list says it plainly).
  it('damaged: no bracket of the check\'s words, from the record or the last check (review R27-4)', async () => {
    vi.mocked(getDatabaseCheck).mockResolvedValue({
      running: false,
      last: result({ outcome: 'damaged', physical: 'damaged', count: 0, ...({ damagedReason: 'row 7 missing from index idx_items' } as object) }),
      damaged: { since: '2026-11-24T08:00:00Z', byFull: true, ...({ reason: 'row 9 missing from index idx_tabs' } as object) }
    });
    render(DatabaseCheck);
    const box = await screen.findByTestId('database-check-damaged');
    expect(box.textContent).toMatch(/^\s*HOPS's database is damaged\.\s+Restore a recent/);
    expect(box.textContent).not.toContain('missing from index');
  });

  it("a check that didn't reach HOPS's own data is never No problems found (review N2)", async () => {
    vi.mocked(getDatabaseCheck).mockResolvedValue(idle(result({ trigger: 'backup', full: false, dataChecked: false })));
    render(DatabaseCheck);
    expect((await screen.findByTestId('database-check-couldnt')).textContent).toContain("HOPS's own data wasn't checked");
    expect(screen.queryByTestId('database-check-ok')).toBeNull();
  });

  it("couldn't check: said as such, never as No problems found", async () => {
    vi.mocked(getDatabaseCheck).mockResolvedValue(
      idle(result({ outcome: 'busy', physical: 'unchecked', unchecked: ["the database file: HOPS's database was busy"] }))
    );
    render(DatabaseCheck);
    const box = await screen.findByTestId('database-check-couldnt');
    expect(box.textContent).toContain('not "no problems"');
    expect(box.textContent).toContain("HOPS's database was busy");
    // Task 172: a check that couldn't run holds no clean-up; backups are still made, and marked.
    expect(box.textContent).toContain('HOPS still makes its backups, and marks each one on Settings › Backups');
    expect(box.textContent).not.toMatch(/deletes no older backup|clean-up/);
    expect(screen.queryByTestId('database-check-ok')).toBeNull();
  });

  // Task 187: Check database also checks every backup file; a damaged one or one it couldn't check is never
  // under a "No problems found".
  it('a damaged backup is said above What was checked, never as No problems found', async () => {
    vi.mocked(getDatabaseCheck).mockResolvedValue(
      idle(result({ parts: [{ part: 'backups', state: 'problems', problems: 2, backupsChecked: 23 }] as CheckPart[] }))
    );
    render(DatabaseCheck);
    const box = await screen.findByTestId('database-check-backups-damaged');
    expect(box.textContent).toMatch(/HOPS's database is sound, but 2 backups are damaged and can't be restored/);
    expect(box.textContent).toContain('Settings › Backups');
    expect(box.textContent).toContain('HOPS never deletes a damaged backup by itself');
    expect(screen.queryByTestId('database-check-ok')).toBeNull();
  });

  // Task 4.1: what else Settings › Backups lists to look at is worth knowing, not a problem with the database: an
  // information card, never "No problems found" alone, never the damaged card.
  it('what Settings › Backups lists to look at is an information card naming each, with where', async () => {
    vi.mocked(getDatabaseCheck).mockResolvedValue(
      idle(result({ parts: [{ part: 'backups', state: 'problems', problems: 0, backupsChecked: 3, files: { noFile: 0, notListed: 1, setAside: 0, oldFiles: 2, onlyCopies: 0 } }] as CheckPart[] }))
    );
    render(DatabaseCheck);
    const box = await screen.findByTestId('database-check-backups-files');
    expect(box.getAttribute('role')).toBe('status');
    expect(box.textContent?.replace(/\s+/g, ' ')).toContain(
      "HOPS's database is sound (" 
    );
    expect(box.textContent?.replace(/\s+/g, ' ')).toContain(
      "Settings › Backups lists things for you to look at: 1 file in the backups folder that isn't in the list; 2 old files HOPS no longer uses. Each is listed there with what to do; HOPS never deletes them by itself."
    );
    expect(box.querySelector('a')?.getAttribute('href')).toBe('/settings/backups');
    expect(screen.queryByTestId('database-check-backups-damaged')).toBeNull();
    expect(screen.queryByTestId('database-check-ok')).toBeNull();
  });

  it("backups it couldn't check are couldn't check, with why, never No problems found", async () => {
    vi.mocked(getDatabaseCheck).mockResolvedValue(
      idle(result({ parts: [{ part: 'backups', state: 'couldnt', problems: 0, reason: "HOPS couldn't list its backups: the folder can't be read" }] as CheckPart[] }))
    );
    render(DatabaseCheck);
    const box = await screen.findByTestId('database-check-couldnt');
    expect(box.textContent).toContain("HOPS couldn't list its backups: the folder can't be read");
    expect(screen.queryByTestId('database-check-ok')).toBeNull();
  });

  it('the status can\'t be read: says so with Retry, never "No problems found"', async () => {
    vi.mocked(getDatabaseCheck).mockRejectedValue(new Error('HOPS is not answering'));
    render(DatabaseCheck);
    expect(await screen.findByText(/HOPS is not answering/)).toBeTruthy();
    expect(screen.queryByTestId('database-check-ok')).toBeNull();
  });

  it('a click starts the check: the button is busy until it finishes, then the result shows', async () => {
    vi.mocked(getDatabaseCheck)
      .mockResolvedValueOnce(idle(result({ trigger: 'start', full: false })))
      .mockResolvedValue(idle(result({ checkedAt: '2026-11-25T11:00:00Z' })));
    vi.mocked(startDatabaseCheck).mockResolvedValue({
      started: true,
      status: { running: true, runningSince: '2026-11-25T10:59:59Z', runningTrigger: 'button', runningFull: true, last: null }
    });
    const onfinished = vi.fn();
    render(DatabaseCheck, { onfinished });
    const button = await screen.findByRole('button', { name: /Check database/ });
    await fireEvent.click(button);
    expect(screen.getByTestId('database-check-last').textContent).toContain('Checking the database');
    expect(button.getAttribute('aria-busy') === 'true' || (button as HTMLButtonElement).disabled).toBe(true);
    expect(screen.queryByTestId('database-check-ok')).toBeNull();
    // The page asks again until the check is done.
    expect(await screen.findByTestId('database-check-ok', {}, { timeout: 3000 })).toBeTruthy();
    expect(onfinished).toHaveBeenCalled();
  });

  it('one missed answer while a check runs: the page says so, stops saying the check is running, and goes on asking until the result shows', async () => {
    const running = { running: true, runningSince: '2026-11-25T10:59:59Z', runningTrigger: 'button', runningFull: true, runningPart: 1, runningParts: 5, runningPartName: 'file', last: null } as CheckStatus;
    vi.mocked(getDatabaseCheck)
      .mockResolvedValueOnce(running)
      .mockRejectedValueOnce(new HopsUnreachableError())
      .mockResolvedValue(idle(result()));
    const onfinished = vi.fn();
    render(DatabaseCheck, { onfinished });
    expect(await screen.findByRole('progressbar')).toBeTruthy();
    const said = await screen.findByText(/Couldn't load the database check/, {}, { timeout: 3000 });
    const shown = { words: said.textContent?.replace(/\s+/g, ' ').trim(), bar: screen.queryByRole('progressbar'), row: screen.getByTestId('database-check-last').textContent };
    // Nobody clicks Retry: the page asks again by itself.
    expect(await screen.findByTestId('database-check-ok', {}, { timeout: 3000 })).toBeTruthy();
    expect(shown.words).toBe(
      "Couldn't load the database check: HOPS couldn't be reached. Check that it's running and your network is up, then try again. This page keeps trying by itself, and shows the result here when the check is done."
    );
    expect(shown.bar).toBeNull();
    expect(shown.row).not.toContain('Checking the database');
    expect(screen.queryByText(/Couldn't load the database check/)).toBeNull();
    expect(onfinished).toHaveBeenCalledTimes(1);
  }, 10000);

  it('a check already running: no second one is started, and the page says so', async () => {
    vi.mocked(getDatabaseCheck)
      .mockResolvedValueOnce(idle(result()))
      .mockResolvedValue({ running: true, runningSince: '2026-11-25T10:59:59Z', runningTrigger: 'start', last: null });
    vi.mocked(startDatabaseCheck).mockResolvedValue({
      started: false,
      status: { running: true, runningSince: '2026-11-25T10:59:59Z', runningTrigger: 'start', last: null }
    });
    render(DatabaseCheck);
    await fireEvent.click(await screen.findByRole('button', { name: /Check database/ }));
    expect((await screen.findByTestId('database-check-already')).textContent).toContain('no second one was started');
    expect(screen.getByTestId('database-check-last').textContent).toContain('as it does at every start');
    expect(startDatabaseCheck).toHaveBeenCalledTimes(1);
  });

  // Task 178: "What was checked", under the result, always: one line per part with its own result.
  describe('What was checked', () => {
    const MB = Math.round(4.8 * 1024 * 1024);
    const parts = (over: Partial<Record<string, Partial<CheckPart>>> = {}): CheckPart[] => [
      { part: 'file', state: 'ok', problems: 0, sizeBytes: MB, ...over.file },
      { part: 'tables', state: 'ok', problems: 0, required: 3, requiredFound: 3, inFile: 21, ...over.tables },
      { part: 'links', state: 'ok', problems: 0, linkKinds: 9, ...over.links },
      {
        part: 'data',
        state: 'ok',
        problems: 0,
        counts: { dashboardsTotal: 3, dashboards: 3, tabs: 14, folders: 38, tiles: 412, notes: 6, pictures: 240 },
        ...over.data
      }
    ];
    const line = (part: string) => screen.getByTestId('database-check-checked').querySelector(`[data-part="${part}"]`) as HTMLElement;

    it('no problems: the heading says which check, when and how long, and each part is fine with its counts', async () => {
      vi.mocked(getDatabaseCheck).mockResolvedValue(idle(result({ tookMs: 1400, parts: parts() })));
      render(DatabaseCheck);
      const box = await screen.findByTestId('database-check-checked');
      expect(screen.getByTestId('database-check-ok')).toBeTruthy();
      expect(box.querySelector('p')?.textContent).toMatch(/^What was checked \(full check, .*2026.*, took 1 second\)$/);
      expect(box.getAttribute('data-checked-at')).toBe('2026-11-25T10:00:01Z');
      expect(line('file').textContent).toContain('The database file: the whole file read (4.8 MB), no damage');
      // Owner, 2026-11-26: "i would just say \"HOPS's tables: 33 tables in all\"".
      expect(line('tables').textContent?.trim()).toBe("HOPS's tables: 21 tables in all");
      expect(line('links').textContent).toContain('Links between records: 9 kinds of link, none broken');
      expect(line('data').textContent).toContain('Your saved data: 3 dashboards, 14 tabs, 38 folders, 412 tiles, 6 of them notes, 240 icons and pictures in use, no problems');
      for (const p of ['file', 'tables', 'links', 'data']) expect(line(p).dataset.tone).toBe('ok');
      // Problems box comes after it, and there is none here.
      expect(screen.queryByTestId('database-check-problems')).toBeNull();
    });

    it('the quick check says so; one of a kind is singular; a quick check says less than a second', async () => {
      const one = parts({
        links: { linkKinds: 1 },
        data: { counts: { dashboardsTotal: 1, dashboards: 1, tabs: 1, folders: 1, tiles: 1, notes: 1, pictures: 1 } }
      });
      vi.mocked(getDatabaseCheck).mockResolvedValue(idle(result({ trigger: 'start', full: false, tookMs: 12, parts: one })));
      render(DatabaseCheck);
      const box = await screen.findByTestId('database-check-checked');
      expect(box.querySelector('p')?.textContent).toMatch(/\(quick check, .*, took less than a second\)/);
      expect(line('file').textContent).toContain('a quick check of the file (4.8 MB), no damage');
      expect(line('links').textContent).toContain('1 kind of link, none broken');
      expect(line('data').textContent).toContain('1 dashboard, 1 tab, 1 folder, 1 tile, 1 of them a note, 1 icon or picture in use, no problems');
    });

    it('a part with problems says how many, listed below, with the problems list after it', async () => {
      vi.mocked(getDatabaseCheck).mockResolvedValue(
        idle(
          result({
            outcome: 'problems',
            count: 2,
            findings: [
              { kind: 'link', text: '1 icon in Settings › Icons is in a category that no longer exists. Nothing was changed.' },
              { kind: 'link', text: '2 sign-ins belong to a user that no longer exists. Nothing was changed.' }
            ],
            parts: parts({ links: { state: 'problems', problems: 2 } })
          })
        )
      );
      render(DatabaseCheck);
      await screen.findByTestId('database-check-checked');
      expect(line('links').textContent).toContain('9 kinds of link, 2 problems (listed below)');
      expect(line('links').dataset.tone).toBe('warning');
      const checked = screen.getByTestId('database-check-checked');
      const problems = screen.getByTestId('database-check-problems');
      expect(checked.compareDocumentPosition(problems) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    });

    it("a part that couldn't run says why, never fine; the others are as they were", async () => {
      vi.mocked(getDatabaseCheck).mockResolvedValue(
        idle(
          result({
            outcome: 'busy',
            dataChecked: false,
            unchecked: ["HOPS's own data: HOPS's database was busy"],
            parts: parts({ data: { state: 'couldnt', reason: "HOPS's database was busy", counts: undefined } })
          })
        )
      );
      render(DatabaseCheck);
      await screen.findByTestId('database-check-couldnt');
      expect(line('data').textContent).toContain("Your saved data: couldn't check: HOPS's database was busy");
      expect(line('data').dataset.tone).toBe('warning');
      expect(line('file').dataset.tone).toBe('ok');
    });

    it('partly worked: says how far the saved-data part got', async () => {
      vi.mocked(getDatabaseCheck).mockResolvedValue(
        idle(
          result({
            outcome: 'busy',
            dataChecked: false,
            parts: parts({
              data: {
                state: 'couldnt',
                reason: "it didn't finish within 10 minutes (HOPS's database may be busy, or very large)",
                counts: { dashboardsTotal: 3, dashboards: 2, tabs: 9, folders: 4, tiles: 50, notes: 1, pictures: 20 }
              }
            })
          })
        )
      );
      render(DatabaseCheck);
      await screen.findByTestId('database-check-checked');
      expect(line('data').textContent).toContain("couldn't check: it didn't finish within 10 minutes");
      expect(line('data').textContent).toContain('(checked 2 of 3 dashboards)');
    });

    it('a damaged file: its line says damaged, and the parts not run say why', async () => {
      vi.mocked(getDatabaseCheck).mockResolvedValue(
        idle(
          result({
            outcome: 'damaged',
            physical: 'damaged',
            full: false,
            count: 1,
            findings: [{ kind: 'damaged', text: "Part of the database file can't be read correctly." }],
            parts: parts({
              file: { state: 'problems', problems: 1, damaged: true },
              tables: { state: 'skipped', required: undefined, requiredFound: undefined, inFile: undefined },
              links: { state: 'skipped', linkKinds: undefined },
              data: { state: 'skipped', counts: undefined }
            })
          })
        )
      );
      render(DatabaseCheck);
      await screen.findByTestId('database-check-damaged');
      expect(line('file').textContent).toContain('a quick check of the file (4.8 MB), damaged, as said above');
      expect(line('file').dataset.tone).toBe('damaged');
      for (const p of ['tables', 'links', 'data']) {
        expect(line(p).textContent).toContain('not checked, because the file is damaged');
        expect(line(p).dataset.tone).not.toBe('ok');
      }
    });

    it('zero dashboards is said as unusual, never a plain "no problems"', async () => {
      vi.mocked(getDatabaseCheck).mockResolvedValue(
        idle(result({ parts: parts({ data: { counts: { dashboardsTotal: 0, dashboards: 0, tabs: 0, folders: 0, tiles: 0, notes: 0, pictures: 0 } } }) }))
      );
      render(DatabaseCheck);
      await screen.findByTestId('database-check-checked');
      expect(line('data').textContent).toContain(
        '0 dashboards. HOPS always has at least one, so this is unusual: if your dashboards are missing, restore a recent backup on Settings › Backups.'
      );
      expect(line('data').textContent).not.toContain('no problems');
      expect(line('data').dataset.tone).toBe('warning');
    });

    it('a part this page can\'t read, or one missing, is said as such, never fine', async () => {
      const list = parts({ links: { state: 'mystery' } }).filter((p) => p.part !== 'tables');
      vi.mocked(getDatabaseCheck).mockResolvedValue(idle(result({ parts: list })));
      render(DatabaseCheck);
      await screen.findByTestId('database-check-checked');
      for (const p of ['tables', 'links']) {
        expect(line(p).textContent).toContain("couldn't read this part's result");
        expect(line(p).dataset.tone).not.toBe('ok');
      }
    });

    it('a result without its parts: each line says it couldn\'t be read, never fine (review 1, finding 5)', async () => {
      vi.mocked(getDatabaseCheck).mockResolvedValue(idle(result()));
      render(DatabaseCheck);
      await screen.findByTestId('database-check-checked');
      for (const p of ['file', 'tables', 'links', 'data']) {
        expect(line(p).textContent).toContain("couldn't read this part's result");
        expect(line(p).dataset.tone).toBe('warning');
      }
    });

    it('damage that stopped a read: no missing count made up, and the file not called read in full (review 1, findings 1 and 2)', async () => {
      vi.mocked(getDatabaseCheck).mockResolvedValue(
        idle(
          result({
            outcome: 'damaged',
            physical: 'damaged',
            count: 1,
            findings: [{ kind: 'damaged', text: "Part of the database file can't be read." }],
            parts: parts({
              file: { state: 'problems', problems: 1, damaged: true, stopped: true, sizeBytes: undefined },
              tables: { state: 'problems', problems: 0, damaged: true, stopped: true, requiredFound: undefined, inFile: undefined }
            })
          })
        )
      );
      render(DatabaseCheck);
      await screen.findByTestId('database-check-damaged');
      expect(line('file').textContent?.trim()).toBe('The database file: reading the file stopped where it is damaged, as said above');
      expect(line('tables').textContent?.trim()).toBe("HOPS's tables: the database is damaged, as said above");
      expect(line('tables').textContent).not.toMatch(/missing/);
    });

    it('the fine tables line counts the tables, one as "1 table"; a missing required table never reads as fine', async () => {
      vi.mocked(getDatabaseCheck).mockResolvedValue(idle(result({ parts: parts({ tables: { inFile: 1 } }) })));
      const one = render(DatabaseCheck);
      await screen.findByTestId('database-check-checked');
      expect(line('tables').textContent?.trim()).toBe("HOPS's tables: 1 table in all");
      one.unmount();
      vi.mocked(getDatabaseCheck).mockResolvedValue(
        idle(result({ parts: parts({ tables: { state: 'problems', problems: 1, requiredFound: 2, inFile: 33 } }) }))
      );
      render(DatabaseCheck);
      await screen.findByTestId('database-check-checked');
      expect(line('tables').textContent).toContain("1 of the 3 HOPS can't work without is missing");
      expect(line('tables').textContent).not.toMatch(/in all/);
      expect(line('tables').dataset.tone).not.toBe('ok');
    });

    it('counts not taken are said, never dropped quietly (review 1, finding 3)', async () => {
      vi.mocked(getDatabaseCheck).mockResolvedValue(
        idle(result({ parts: parts({ tables: { inFile: undefined }, data: { counts: undefined } }) }))
      );
      render(DatabaseCheck);
      await screen.findByTestId('database-check-checked');
      expect(line('tables').textContent?.trim()).toBe("HOPS's tables: the 3 HOPS can't work without are there (the other tables couldn't be counted)");
      expect(line('data').textContent?.trim()).toBe("Your saved data: no problems (its counts couldn't be read)");
    });

    it('while a check runs: the bar says which part, and the last result is not shown as the current one', async () => {
      vi.mocked(getDatabaseCheck).mockResolvedValue({
        running: true,
        runningSince: '2026-11-25T10:59:59Z',
        runningTrigger: 'button',
        runningFull: true,
        runningPart: 4,
        runningParts: 4,
        runningPartName: 'data',
        last: result({ parts: parts() })
      });
      render(DatabaseCheck);
      const bar = (await screen.findByText('Checking your saved data (part 4 of 4)…')).closest('[data-progress-bar]');
      expect(bar?.querySelector('progress')?.getAttribute('aria-label')).toBe('Progress of the database check');
      expect(screen.queryByTestId('database-check-checked')).toBeNull();
      expect(screen.queryByTestId('database-check-ok')).toBeNull();
    });
  });
});
