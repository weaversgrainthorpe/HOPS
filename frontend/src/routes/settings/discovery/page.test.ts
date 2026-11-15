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
