import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, waitFor } from '@testing-library/svelte';
import { writable } from 'svelte/store';

vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
vi.mock('$lib/stores/auth', () => ({
  isAuthenticated: writable(true),
  waitForAuthChecked: vi.fn(async () => {}),
}));
vi.mock('$lib/stores/confirmModal', () => ({ confirm: vi.fn(async () => true) }));
vi.mock('$lib/utils/api', async () => ({
  ...(await vi.importActual<object>('$lib/utils/api')),
  listScans: vi.fn(),
  cancelScan: vi.fn(),
  // Your domain's row (Task 138) reads the settings; its own tests are in DomainSetting.test.ts.
  listSettings: vi.fn(async () => ({ settings: [{ key: 'discovery.domain', type: 'domain', value: '', default: '', restartRequired: false, description: 'x' }] })),
}));

import * as api from '$lib/utils/api';
import Page from './+page.svelte';
import { toast } from '$lib/stores/toast';

const listScans = (api as unknown as { listScans: ReturnType<typeof vi.fn> }).listScans;
const headerButtons = () =>
  Array.from(document.querySelectorAll('.section-actions button')).map((b) => b.textContent?.trim());
const diagnostics = () =>
  Array.from(document.querySelectorAll<HTMLButtonElement>('.section-actions button')).find((b) => b.textContent?.trim() === 'Diagnostics')!;

beforeEach(() => listScans.mockReset());

describe('Discovery page header', () => {
  it('names the pages under Discovery as the sidebar does, with New scan last on the right (CA3-07)', async () => {
    listScans.mockResolvedValue({ scans: [], changes: {}, changesErrors: {} });
    render(Page);
    await waitFor(() => expect(headerButtons()).toEqual(['Sites from a file', 'Detectors', 'Diagnostics', 'New scan']));
  });

  it("a check's row: no second \"From your file\", progress in words, buttons named per row (CA3-18, CA3-20)", async () => {
    listScans.mockResolvedValue({
      scans: [
        { id: 'f1', state: 'running', cidr: 'file', intensity: 'file', createdAt: '2026-11-15T10:00:00Z', progressTotal: 40, progressDone: 12, label: 'From your file' },
        { id: 's1', state: 'complete', cidr: '10.0.0.0/24', intensity: 'light', createdAt: '2026-11-15T09:00:00Z', progressTotal: 254, progressDone: 254, label: '' }
      ],
      changes: {}, changesErrors: {},
    });
    render(Page);
    await waitFor(() => expect(screen.getByText('12 of 40')).toBeTruthy());
    expect(screen.getAllByText('From your file')).toHaveLength(1);
    const names = Array.from(document.querySelectorAll('td.actions button')).map((b) => b.getAttribute('aria-label'));
    expect(names).toEqual([
      expect.stringMatching(/^Open the results of the check from /),
      expect.stringMatching(/^Cancel the check from /),
      expect.stringMatching(/^Delete the check from /),
      expect.stringMatching(/^Open the results of the scan of 10\.0\.0\.0\/24 from /),
      expect.stringMatching(/^Delete the scan of 10\.0\.0\.0\/24 from /)
    ]);
  });

  it('with no scans yet, Diagnostics is off and says why', async () => {
    listScans.mockResolvedValue({ scans: [], changes: {}, changesErrors: {} });
    render(Page);
    await waitFor(() => expect(diagnostics().disabled).toBe(true));
    expect(diagnostics().closest('[title]')?.getAttribute('title')).toMatch(/until you have run a scan/);
    expect(diagnostics().parentElement?.textContent).toMatch(/until you have run a scan/);
  });

  it('with a scan, Diagnostics is on', async () => {
    listScans.mockResolvedValue({
      scans: [{ id: 's1', state: 'complete', cidr: '10.0.0.0/24', intensity: 'light', createdAt: '2026-11-15T00:00:00Z', progressTotal: 1, progressDone: 1, label: '' }],
      changes: {}, changesErrors: {},
    });
    render(Page);
    await waitFor(() => expect(screen.getByText('10.0.0.0/24', { exact: false })).toBeTruthy());
    expect(diagnostics().disabled).toBe(false);
    expect(diagnostics().closest('[title]')).toBeNull();
  });
});

describe('Discovery scan list after a restart (Task 32)', () => {
  it('shows why a scan failed under its badge', async () => {
    listScans.mockResolvedValue({
      scans: [{ id: 's1', state: 'failed', cidr: '192.0.2.0/24', intensity: 'light', createdAt: '2026-11-15T00:00:00Z', progressTotal: 0, progressDone: 0, label: '',
        errorMessage: 'HOPS restarted before this scan finished. Start it again.' }],
      changes: {}, changesErrors: {}
    });
    render(Page);
    await waitFor(() => expect(screen.getByText('HOPS restarted before this scan finished. Start it again.')).toBeTruthy());
    expect(screen.getByText('Failed')).toBeTruthy();
  });

  it('says so when HOPS could not check for interrupted scans', async () => {
    listScans.mockResolvedValue({
      scans: [{ id: 's1', state: 'running', cidr: '192.0.2.0/24', intensity: 'light', createdAt: '2026-11-15T00:00:00Z', progressTotal: 0, progressDone: 0, label: '' }],
      changes: {}, changesErrors: {},
      startProblem: "HOPS couldn't check for scans that a restart interrupted, so a scan below may show as running or pending although it has stopped."
    });
    render(Page);
    await waitFor(() => expect(screen.getByRole('alert').textContent).toMatch(/couldn't check for scans that a restart interrupted/));
  });
});

describe('Discovery scan list: a check of the addresses from your file', () => {
  it('says "From your file" instead of its internal range', async () => {
    listScans.mockResolvedValue({
      scans: [{ id: 'f1', state: 'complete', cidr: 'from-file', intensity: 'file', createdAt: '2026-11-20T00:00:00Z', progressTotal: 3, progressDone: 3, label: 'From your file' }],
      changes: {}, changesErrors: {},
    });
    render(Page);
    await waitFor(() => expect(document.querySelector('table.scans tbody tr td:nth-child(2)')?.textContent).toBe('From your file'));
    expect(document.body.textContent).not.toContain('from-file');
  });
});

// Task 119: a row's Delete is off while its scan or check runs, with why on hover and for a screen
// reader; the list reads itself again, so it comes back when the job ends, without a reload.
describe('Discovery list: Delete while a job runs', () => {
  const running = { id: 's1', state: 'running', cidr: '192.0.2.0/24', intensity: 'light', createdAt: '2026-11-15T09:00:00Z', progressTotal: 254, progressDone: 10, label: '' };
  const check = { id: 'f1', state: 'pending', cidr: 'file', intensity: 'file', createdAt: '2026-11-15T10:00:00Z', progressTotal: 0, progressDone: 0, label: 'From your file' };
  const delOf = (id: string) => document.querySelector<HTMLButtonElement>(`button[aria-describedby="delete-why-${id}"]`);
  const delButtons = () => Array.from(document.querySelectorAll<HTMLButtonElement>('td.actions button[data-action="delete"]'));

  it('off with its reason while running, on again once the scan has finished', async () => {
    listScans
      .mockResolvedValueOnce({ scans: [check, running], changes: {}, changesErrors: {} })
      .mockResolvedValue({ scans: [{ ...check, state: 'cancelled' }, { ...running, state: 'complete', progressDone: 254 }], changes: {}, changesErrors: {} });
    render(Page);
    await waitFor(() => expect(delButtons()).toHaveLength(2));
    expect(delButtons().every((b) => b.disabled)).toBe(true);
    expect(delOf('s1')).toHaveAttribute('title', 'Cancel the scan first, then delete it.');
    expect(delOf('s1')).toHaveAccessibleDescription('Cancel the scan first, then delete it.');
    expect(delOf('s1')).toHaveAccessibleName(/^Delete the scan of 192\.0\.2\.0\/24 from /);
    expect(delOf('f1')).toHaveAttribute('title', 'Cancel the check first, then delete it.');
    expect(delOf('f1')).toHaveAccessibleDescription('Cancel the check first, then delete it.');
    await waitFor(() => expect(delButtons().every((b) => !b.disabled)).toBe(true), { timeout: 4000 });
    expect(delButtons().map((b) => b.getAttribute('title'))).toEqual(['Delete the check', 'Delete the scan']);
    expect(delButtons().some((b) => b.hasAttribute('aria-describedby'))).toBe(false);
    // Nothing runs any more: the list isn't read again.
    const calls = listScans.mock.calls.length;
    await new Promise((r) => setTimeout(r, 2500));
    expect(listScans.mock.calls.length).toBe(calls);
  }, 10000);

  it('a failed re-read keeps the list on show, said as out of date', async () => {
    listScans
      .mockResolvedValueOnce({ scans: [running], changes: {}, changesErrors: {} })
      .mockRejectedValueOnce(new Error('busy'))
      .mockRejectedValueOnce(new Error('busy'))
      .mockResolvedValue({ scans: [{ ...running, state: 'complete' }], changes: {}, changesErrors: {} });
    render(Page);
    await waitFor(() => expect(screen.getByText(/may be out of date/)).toBeTruthy(), { timeout: 8000 });
    expect(delButtons()).toHaveLength(1); // the list stays on show
    expect(screen.getByText(/HOPS keeps trying by itself/)).toBeTruthy();
  }, 15000);
});

// Task 119 fix round 1: Cancel on a row says what really happened.
describe('Discovery list: Cancel says what happened', () => {
  const running = { id: 's1', state: 'running', cidr: '192.0.2.0/24', intensity: 'light', createdAt: '2026-11-15T09:00:00Z', progressTotal: 254, progressDone: 10, label: '' };
  it('a scan that had already finished: its words, not "Cancelled"', async () => {
    const info = vi.spyOn(toast, 'info');
    const success = vi.spyOn(toast, 'success');
    const cancelScan = (api as unknown as { cancelScan: ReturnType<typeof vi.fn> }).cancelScan;
    cancelScan.mockResolvedValue({ result: 'finished', message: 'This scan had already finished, so there was nothing to cancel.' });
    listScans.mockResolvedValueOnce({ scans: [running], changes: {}, changesErrors: {} })
      .mockResolvedValue({ scans: [{ ...running, state: 'complete' }], changes: {}, changesErrors: {} });
    render(Page);
    await waitFor(() => expect(document.querySelector('td.actions button[data-action="cancel"]')).toBeTruthy());
    document.querySelector<HTMLButtonElement>('td.actions button[data-action="cancel"]')!.click();
    await waitFor(() => expect(info).toHaveBeenCalledWith('This scan had already finished, so there was nothing to cancel.'));
    expect(success).not.toHaveBeenCalled();
    info.mockRestore();
    success.mockRestore();
  });

  it('an older list that answers late never replaces a newer one', async () => {
    let lateResolve: (v: unknown) => void = () => {};
    listScans
      .mockResolvedValueOnce({ scans: [running], changes: {}, changesErrors: {} })
      .mockImplementationOnce(() => new Promise((r) => { lateResolve = r; })) // the live read, slow
      .mockResolvedValue({ scans: [{ ...running, state: 'cancelled' }], changes: {}, changesErrors: {} });
    const cancelScan = (api as unknown as { cancelScan: ReturnType<typeof vi.fn> }).cancelScan;
    cancelScan.mockResolvedValue({ result: 'cancelling' });
    render(Page);
    await waitFor(() => expect(document.querySelector('td.actions button[data-action="cancel"]')).toBeTruthy());
    await waitFor(() => expect(listScans).toHaveBeenCalledTimes(2), { timeout: 4000 }); // the live read is out
    document.querySelector<HTMLButtonElement>('td.actions button[data-action="cancel"]')!.click();
    await waitFor(() => expect(screen.getByText('Cancelled')).toBeTruthy());
    lateResolve({ scans: [running], changes: {}, changesErrors: {} });
    await new Promise((r) => setTimeout(r, 50));
    expect(screen.getByText('Cancelled')).toBeTruthy();
    expect(screen.queryByText('Running')).toBeNull();
  }, 10000);
});
