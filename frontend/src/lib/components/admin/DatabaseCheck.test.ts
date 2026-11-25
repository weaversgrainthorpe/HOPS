import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';

vi.mock('$lib/utils/api', async (orig) => ({
  ...(await orig<typeof import('$lib/utils/api')>()),
  getDatabaseCheck: vi.fn(),
  startDatabaseCheck: vi.fn()
}));
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}) }));
import { render, screen, fireEvent } from '@testing-library/svelte';
import DatabaseCheck from './DatabaseCheck.svelte';
import { getDatabaseCheck, startDatabaseCheck } from '$lib/utils/api';
import type { CheckResult, CheckStatus } from '$lib/utils/databaseCheck';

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
    expect(list.textContent).toContain('HOPS found 2 problems in its saved data');
    expect(list.textContent).toContain('backups are still made');
    expect(list.textContent).toContain('gone.png');
    expect(screen.getByRole('button', { name: 'Locate Home' })).toBeTruthy();
    expect(screen.queryByTestId('database-check-ok')).toBeNull();
  });

  it('damaged: the shared error look, plain words first, SQLite report under Details', async () => {
    vi.mocked(getDatabaseCheck).mockResolvedValue(
      idle(
        result({
          outcome: 'damaged',
          physical: 'damaged',
          damagedReason: "part of the database file can't be read correctly",
          count: 1,
          findings: [{ kind: 'damaged', text: "Part of the database file can't be read correctly.", detail: 'Tree 5 page 5: btreeInitPage() returns error code 11' }]
        })
      )
    );
    render(DatabaseCheck);
    const box = await screen.findByTestId('database-check-damaged');
    expect(box.classList.contains('alert-error')).toBe(true);
    expect(box.textContent).toMatch(/^\s*HOPS's database is damaged/);
    expect(box.querySelector('details summary')?.textContent).toBe('Details');
    expect(box.querySelector('details pre')?.textContent).toContain('btreeInitPage');
  });

  it('damage on record shows as damaged even when the latest (quick) check passed (review I3)', async () => {
    vi.mocked(getDatabaseCheck).mockResolvedValue({
      running: false,
      last: result({ trigger: 'backup', full: false }),
      damaged: { reason: "part of the database file can't be read correctly", since: '2026-11-24T08:00:00Z', byFull: true }
    });
    render(DatabaseCheck);
    const box = await screen.findByTestId('database-check-damaged');
    expect(box.textContent).toMatch(/pick one made before .*2026/);
    expect(box.textContent).toContain('only Check database (the full check) can clear it');
    expect(screen.queryByTestId('database-check-ok')).toBeNull();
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
});
