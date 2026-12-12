import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, waitFor, within } from '@testing-library/svelte';
import { writable } from 'svelte/store';

vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
vi.mock('$lib/stores/auth', () => ({
  isAuthenticated: writable(true),
  waitForAuthChecked: vi.fn(async () => {}),
}));
vi.mock('$lib/stores/confirmModal', () => ({ confirm: vi.fn(async () => true) }));
vi.mock('$lib/utils/api', async () => ({
  ...(await vi.importActual<object>('$lib/utils/api')),
  getLatestScan: vi.fn(),
  cancelLatestScan: vi.fn(),
  clearScan: vi.fn(),
}));

import * as api from '$lib/utils/api';
import type { LatestScan, ScanAnswer } from '$lib/utils/api';
import { goto } from '$app/navigation';
import { confirm } from '$lib/stores/confirmModal';
import Page from './+page.svelte';
import { toast } from '$lib/stores/toast';

const mocked = api as unknown as Record<'getLatestScan' | 'cancelLatestScan' | 'clearScan', ReturnType<typeof vi.fn>>;
const getLatestScan = mocked.getLatestScan;

/** The latest scan as the server sends it (the wire form: lists are [], times UTC with a Z). */
function latest(o: Partial<LatestScan> = {}): LatestScan {
  return {
    source: 'network', ranges: '192.0.2.0/24', intensity: 'light', state: 'complete', startedAt: '2026-11-15T09:00:00Z',
    finishedAt: '2026-11-15T09:05:00Z', progressTotal: 254, progressDone: 254, warningsLost: false, results: [], leftOut: [],
    slowHosts: [], fileEntries: [], fileGroupCounts: {}, warnings: [], icons: [], ...o,
  };
}
const answer = (scan: LatestScan | null, o: Partial<ScanAnswer> = {}) => ({ scan, ...o }) as ScanAnswer;

const headerButtons = () =>
  Array.from(document.querySelectorAll('.section-actions button')).map((b) => b.textContent?.trim());
const diagnostics = () =>
  Array.from(document.querySelectorAll<HTMLButtonElement>('.section-actions button')).find((b) => b.textContent?.trim() === 'Diagnostics')!;
const rows = () => document.querySelectorAll('table.scans tbody tr');
const button = (action: string) => document.querySelector<HTMLButtonElement>(`td.actions button[data-action="${action}"]`);

beforeEach(() => {
  [mocked.getLatestScan, mocked.cancelLatestScan, mocked.clearScan].forEach((f) => f.mockReset());
  vi.mocked(goto).mockClear();
  vi.mocked(confirm).mockClear();
});

describe('Discovery page header', () => {
  it('names the pages under Discovery as the sidebar does, with New scan last on the right (CA3-07)', async () => {
    getLatestScan.mockResolvedValue(answer(null));
    render(Page);
    await waitFor(() => expect(headerButtons()).toEqual(['Sites from a file', 'Detectors', 'Diagnostics', 'New scan']));
  });

  it('with no scan, it says so plainly, and Diagnostics is off and says why', async () => {
    getLatestScan.mockResolvedValue(answer(null));
    render(Page);
    await waitFor(() => expect(screen.getByText(/^No scan yet\./)).toBeTruthy());
    expect(document.body.textContent).toContain("No scan yet. Click New scan to find what's running on your home network.");
    expect(rows()).toHaveLength(0);
    expect(diagnostics().disabled).toBe(true);
    expect(diagnostics().closest('[title]')?.getAttribute('title')).toMatch(/until you have run a scan/);
    expect(diagnostics().parentElement?.textContent).toMatch(/until you have run a scan/);
  });

  it('with a scan, Diagnostics is on', async () => {
    getLatestScan.mockResolvedValue(answer(latest()));
    render(Page);
    await waitFor(() => expect(rows()).toHaveLength(1));
    expect(diagnostics().disabled).toBe(false);
    expect(diagnostics().closest('[title]')).toBeNull();
  });
});

describe('Discovery lists the latest scan as its one row', () => {
  it('a network scan: its ranges, state and progress; no "Since previous" or Label column; Open goes to the latest scan\'s page', async () => {
    getLatestScan.mockResolvedValue(answer(latest({ ranges: '192.0.2.0/24, 198.51.100.7' })));
    render(Page);
    await waitFor(() => expect(rows()).toHaveLength(1));
    const heads = Array.from(document.querySelectorAll('table.scans thead th')).map((t) => t.textContent?.trim());
    expect(heads).toEqual(['Created', 'Addresses', 'State', 'Progress', 'Actions']);
    expect(document.body.textContent).not.toMatch(/Since previous|Not compared/);
    const cells = rows()[0].querySelectorAll('td');
    expect(cells[1].textContent).toBe('192.0.2.0/24, 198.51.100.7');
    expect(cells[2].textContent?.trim()).toBe('Complete');
    expect(cells[3].textContent?.trim()).toBe('254 of 254');
    expect(button('open')).toHaveAccessibleName(/^Open the results of the scan of 192\.0\.2\.0\/24, 198\.51\.100\.7 from /);
    button('open')!.click();
    expect(goto).toHaveBeenCalledWith('/settings/discovery/latest');
  });

  it("a check's row: \"From your file\" once, progress in words, buttons named for the check (CA3-18, CA3-20)", async () => {
    getLatestScan.mockResolvedValue(answer(latest({ source: 'file', ranges: undefined, intensity: undefined, state: 'running', finishedAt: undefined, progressTotal: 40, progressDone: 12 })));
    render(Page);
    await waitFor(() => expect(screen.getByText('12 of 40')).toBeTruthy());
    expect(screen.getAllByText('From your file')).toHaveLength(1);
    const names = Array.from(document.querySelectorAll('td.actions button')).map((b) => b.getAttribute('aria-label'));
    expect(names).toEqual([
      expect.stringMatching(/^Open the results of the check from /),
      expect.stringMatching(/^Cancel the check from /),
      expect.stringMatching(/^Delete the check from /),
    ]);
  });

  it('counts over 999 use the one number style', async () => {
    getLatestScan.mockResolvedValue(answer(latest({ ranges: '10.0.0.0/16', progressTotal: 65534, progressDone: 1200 })));
    render(Page);
    await waitFor(() => expect(screen.getByText('1,200 of 65,534')).toBeTruthy());
  });

  it('shows why a scan failed under its badge, in the server\'s words', async () => {
    getLatestScan.mockResolvedValue(answer(latest({ state: 'failed', progressTotal: 0, progressDone: 0, failure: 'restarted', failureWords: 'HOPS restarted before this scan finished. To scan again, click New scan on Settings › Discovery.' })));
    render(Page);
    await waitFor(() => expect(screen.getByText('HOPS restarted before this scan finished. To scan again, click New scan on Settings › Discovery.')).toBeTruthy());
    expect(screen.getByText('Failed')).toBeTruthy();
  });

  it('what HOPS could not check while reading the scan is said, over the row', async () => {
    const why = "HOPS couldn't check whether this scan is still running, so it may show as running although it has stopped. Restart HOPS from Settings › Global settings.";
    getLatestScan.mockResolvedValue(answer(latest({ state: 'running' }), { problems: [why] }));
    render(Page);
    await waitFor(() => expect(screen.getByRole('alert').textContent).toBe(why));
    expect(rows()).toHaveLength(1);
  });

  it('what HOPS could not check is said with no scan too, beside "No scan yet."', async () => {
    getLatestScan.mockResolvedValue(answer(null, { problems: ["HOPS couldn't check the scan a restart interrupted."] }));
    render(Page);
    await waitFor(() => expect(screen.getByRole('alert').textContent).toMatch(/couldn't check the scan a restart interrupted/));
    expect(screen.getByText(/^No scan yet\./)).toBeTruthy();
  });

  it('a read that fails is the can\'t-load message with Retry, never "No scan yet"; Retry shows the scan', async () => {
    getLatestScan
      .mockRejectedValueOnce(new Error("Couldn't load the latest scan: HOPS couldn't read its database. Reload the page."))
      .mockResolvedValue(answer(latest()));
    render(Page);
    const alert = await screen.findByRole('alert');
    expect(alert.textContent).toContain("Couldn't load the latest scan: HOPS couldn't read its database. Reload the page.");
    expect(alert.textContent).not.toContain("Couldn't load the latest scan: Couldn't load"); // said once
    expect(document.body.textContent).not.toContain('No scan yet');
    expect(diagnostics().disabled).toBe(false); // a failed read is no reason to say there is no scan
    within(alert).getByRole('button', { name: /Retry/ }).click();
    await waitFor(() => expect(rows()).toHaveLength(1));
    expect(screen.queryByRole('alert')).toBeNull();
  });
});

// Task 119: the row's Delete is off while its scan or check runs, with why on hover and for a screen
// reader; the page reads itself again, so it comes back when the job ends, without a reload.
describe('Discovery list: Delete while a job runs', () => {
  const running = latest({ state: 'running', finishedAt: undefined, progressDone: 10 });

  it('off with its reason while running, on again once the scan has finished', async () => {
    getLatestScan
      .mockResolvedValueOnce(answer(running))
      .mockResolvedValue(answer({ ...running, state: 'complete', progressDone: 254 }));
    render(Page);
    await waitFor(() => expect(button('delete')).toBeTruthy());
    expect(button('delete')!.disabled).toBe(true);
    expect(button('delete')).toHaveAttribute('title', 'Cancel the scan first, then delete it.');
    expect(button('delete')).toHaveAccessibleDescription('Cancel the scan first, then delete it.');
    expect(button('delete')).toHaveAccessibleName(/^Delete the scan of 192\.0\.2\.0\/24 from /);
    await waitFor(() => expect(button('delete')!.disabled).toBe(false), { timeout: 4000 });
    expect(button('delete')).toHaveAttribute('title', 'Delete the scan');
    expect(button('delete')!.hasAttribute('aria-describedby')).toBe(false);
    expect(button('cancel')).toBeNull();
    // Nothing runs any more: the scan isn't read again.
    const calls = getLatestScan.mock.calls.length;
    await new Promise((r) => setTimeout(r, 2500));
    expect(getLatestScan.mock.calls.length).toBe(calls);
  }, 10000);

  it('a running check says "check"', async () => {
    getLatestScan.mockResolvedValue(answer(latest({ source: 'file', ranges: undefined, intensity: undefined, state: 'running', progressTotal: 0, progressDone: 0 })));
    render(Page);
    await waitFor(() => expect(button('delete')).toBeTruthy());
    expect(button('delete')).toHaveAttribute('title', 'Cancel the check first, then delete it.');
  });

  it('a failed re-read keeps the row on show, said as out of date', async () => {
    getLatestScan
      .mockResolvedValueOnce(answer(running))
      .mockRejectedValueOnce(new Error('busy'))
      .mockRejectedValueOnce(new Error('busy'))
      .mockResolvedValue(answer({ ...running, state: 'complete' }));
    render(Page);
    await waitFor(() => expect(screen.getByText(/may be out of date/)).toBeTruthy(), { timeout: 8000 });
    expect(rows()).toHaveLength(1); // the row stays on show
    expect(screen.getByText(/HOPS keeps trying by itself/)).toBeTruthy();
    expect(document.body.textContent).toContain("Couldn't load the latest scan: busy.");
  }, 15000);
});

describe('Discovery list: Delete clears the latest scan', () => {
  it('asks first, clears it, says so, and then says there is no scan', async () => {
    const success = vi.spyOn(toast, 'success');
    getLatestScan.mockResolvedValueOnce(answer(latest())).mockResolvedValue(answer(null));
    mocked.clearScan.mockResolvedValue(undefined);
    render(Page);
    await waitFor(() => expect(button('delete')).toBeTruthy());
    button('delete')!.click();
    await waitFor(() => expect(mocked.clearScan).toHaveBeenCalledTimes(1));
    expect(confirm).toHaveBeenCalledWith(expect.objectContaining({ title: 'Delete the scan of 192.0.2.0/24?', confirmText: 'Delete' }));
    await waitFor(() => expect(success).toHaveBeenCalledWith('Deleted the scan'));
    await waitFor(() => expect(screen.getByText(/^No scan yet\./)).toBeTruthy());
    success.mockRestore();
  });

  it('answered No: nothing is cleared', async () => {
    vi.mocked(confirm).mockResolvedValueOnce(false);
    getLatestScan.mockResolvedValue(answer(latest()));
    render(Page);
    await waitFor(() => expect(button('delete')).toBeTruthy());
    button('delete')!.click();
    await waitFor(() => expect(confirm).toHaveBeenCalled());
    expect(mocked.clearScan).not.toHaveBeenCalled();
  });

  it('a clear HOPS refuses says why, and the row stays', async () => {
    const error = vi.spyOn(toast, 'error');
    getLatestScan.mockResolvedValue(answer(latest({ source: 'file', ranges: undefined, intensity: undefined })));
    mocked.clearScan.mockRejectedValue(new Error('This check is still running. Cancel the check first, then clear it.'));
    render(Page);
    await waitFor(() => expect(button('delete')).toBeTruthy());
    button('delete')!.click();
    await waitFor(() => expect(error).toHaveBeenCalledWith("Couldn't delete the check: This check is still running. Cancel the check first, then clear it."));
    expect(rows()).toHaveLength(1);
    error.mockRestore();
  });
});

// Task 119 fix round 1: Cancel on the row says what really happened.
describe('Discovery list: Cancel says what happened', () => {
  const running = latest({ state: 'running', finishedAt: undefined, progressDone: 10 });

  it('a scan that had already finished: its words, not "Cancelled"', async () => {
    const info = vi.spyOn(toast, 'info');
    const success = vi.spyOn(toast, 'success');
    mocked.cancelLatestScan.mockResolvedValue({ result: 'finished', message: 'This scan had already finished, so there was nothing to cancel.' });
    getLatestScan.mockResolvedValueOnce(answer(running)).mockResolvedValue(answer({ ...running, state: 'complete' }));
    render(Page);
    await waitFor(() => expect(button('cancel')).toBeTruthy());
    button('cancel')!.click();
    await waitFor(() => expect(info).toHaveBeenCalledWith('This scan had already finished, so there was nothing to cancel.'));
    expect(success).not.toHaveBeenCalled();
    info.mockRestore();
    success.mockRestore();
  });

  it('a Cancel HOPS refuses says why', async () => {
    const error = vi.spyOn(toast, 'error');
    mocked.cancelLatestScan.mockRejectedValue(new Error('No scan is running.'));
    getLatestScan.mockResolvedValue(answer(running));
    render(Page);
    await waitFor(() => expect(button('cancel')).toBeTruthy());
    button('cancel')!.click();
    await waitFor(() => expect(error).toHaveBeenCalledWith("Couldn't cancel the scan: No scan is running."));
    error.mockRestore();
  });

  it('an older read that answers late never replaces a newer one', async () => {
    let lateResolve: (v: unknown) => void = () => {};
    getLatestScan
      .mockResolvedValueOnce(answer(running))
      .mockImplementationOnce(() => new Promise((r) => { lateResolve = r; })) // the live read, slow
      .mockResolvedValue(answer({ ...running, state: 'cancelled' }));
    mocked.cancelLatestScan.mockResolvedValue({ result: 'cancelling' });
    render(Page);
    await waitFor(() => expect(button('cancel')).toBeTruthy());
    await waitFor(() => expect(getLatestScan).toHaveBeenCalledTimes(2), { timeout: 4000 }); // the live read is out
    button('cancel')!.click();
    await waitFor(() => expect(screen.getByText('Cancelled')).toBeTruthy());
    lateResolve(answer(running));
    await new Promise((r) => setTimeout(r, 50));
    expect(screen.getByText('Cancelled')).toBeTruthy();
    expect(screen.queryByText('Running')).toBeNull();
  }, 10000);
});
