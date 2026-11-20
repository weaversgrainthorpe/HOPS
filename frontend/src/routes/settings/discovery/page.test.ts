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
}));

import * as api from '$lib/utils/api';
import Page from './+page.svelte';

const listScans = (api as unknown as { listScans: ReturnType<typeof vi.fn> }).listScans;
const headerButtons = () =>
  Array.from(document.querySelectorAll('.section-actions button')).map((b) => b.textContent?.trim());
const diagnostics = () =>
  Array.from(document.querySelectorAll<HTMLButtonElement>('.section-actions button')).find((b) => b.textContent?.trim() === 'Diagnostics')!;

beforeEach(() => listScans.mockReset());

describe('Discovery page header', () => {
  it('puts New scan first, then Manage detectors, then Diagnostics', async () => {
    listScans.mockResolvedValue({ scans: [], changes: {}, changesErrors: {} });
    render(Page);
    await waitFor(() => expect(headerButtons()).toEqual(['New scan', 'Manage detectors', 'Diagnostics']));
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
