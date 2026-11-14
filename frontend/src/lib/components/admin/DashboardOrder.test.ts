import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import { tick } from 'svelte';

vi.mock('$lib/utils/api', async () => ({
  ...(await vi.importActual<object>('$lib/utils/api')),
  reorderDashboards: vi.fn()
}));
const nav = vi.hoisted(() => ({ after: [] as (() => void)[] }));
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: () => {}, afterNavigate: (fn: () => void) => nav.after.push(fn) }));

import * as api from '$lib/utils/api';
import { get } from 'svelte/store';
import { config, configError } from '$lib/stores/config';
import { pageUnsaved } from '$lib/stores/editSession';
import DashboardOrder from './DashboardOrder.svelte';
import type { Config } from '$lib/types';
import type { LayoutDashboard } from '$lib/types/layout';

const put = vi.mocked(api.reorderDashboards);
const d = (id: string, name: string, order: number): LayoutDashboard => ({
  id, name, path: `/${id}`, revision: 1, order, tabs: [{ id: `${id}-t`, name: 'Main', root: { columns: 24, children: [] } }]
});
const doc = (...ds: LayoutDashboard[]) => ({ schemaVersion: 3 as const, layoutVersion: 3, dashboards: ds });
// Stored order: Zeta, alpha, Beta 10, Beta 2.
const FOUR = () => [d('z', 'Zeta', 0), d('a', 'alpha', 1), d('b10', 'Beta 10', 2), d('b2', 'Beta 2', 3)];

const rows = () => [...document.querySelectorAll('[data-dashboard-row]')].map((r) => r.getAttribute('data-dashboard-row'));
const btn = (name: string) => screen.getByRole('button', { name }) as HTMLButtonElement;

beforeEach(() => {
  put.mockReset();
  configError.set(null);
  config.set(doc(...FOUR()) as Config);
});
afterEach(() => {
  config.set(null);
  pageUnsaved.set(false);
});

describe('Dashboard order page: the Tab order list for dashboards', () => {
  it('lists every dashboard in the stored order, nothing unsaved', () => {
    render(DashboardOrder);
    expect(screen.getByRole('heading', { name: /Dashboard order/ }).textContent).toContain('(4 dashboards)');
    expect(rows()).toEqual(['z', 'a', 'b10', 'b2']);
    expect(screen.getByText('No changes')).toBeTruthy();
    expect(btn('Save')).toBeDisabled();
  });

  it('a move changes nothing on the server: it is shown as unsaved, and leaving would ask', async () => {
    render(DashboardOrder);
    await fireEvent.click(btn('Move Zeta down'));
    expect(rows()).toEqual(['a', 'z', 'b10', 'b2']);
    expect(screen.getByText('Unsaved changes')).toBeTruthy();
    expect(get(pageUnsaved)).toBe(true);
    expect(put).not.toHaveBeenCalled();
  });

  it('Sort by name: natural, capitals ignored, one Undo step', async () => {
    render(DashboardOrder);
    await fireEvent.click(btn('Sort by name'));
    expect(rows()).toEqual(['a', 'b2', 'b10', 'z']);
    await fireEvent.click(btn('Undo'));
    expect(rows()).toEqual(['z', 'a', 'b10', 'b2']);
  });

  it('Discard returns to the stored order and sends nothing', async () => {
    render(DashboardOrder);
    await fireEvent.click(btn('Move Beta 2 to the top'));
    expect(rows()).toEqual(['b2', 'z', 'a', 'b10']);
    await fireEvent.click(btn('Discard'));
    expect(rows()).toEqual(['z', 'a', 'b10', 'b2']);
    expect(screen.getByText('No changes')).toBeTruthy();
    expect(get(pageUnsaved)).toBe(false);
    expect(put).not.toHaveBeenCalled();
  });

  it('tick two and move them together', async () => {
    render(DashboardOrder);
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Beta 10' }));
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Beta 2' }));
    await fireEvent.click(btn('Move ticked to top'));
    expect(rows()).toEqual(['b10', 'b2', 'z', 'a']);
  });

  it('Save sends the whole order once, then shows it as saved', async () => {
    put.mockResolvedValue({ layout: doc(d('a', 'alpha', 0), d('b2', 'Beta 2', 1), d('b10', 'Beta 10', 2), d('z', 'Zeta', 3)) } as never);
    render(DashboardOrder);
    await fireEvent.click(btn('Sort by name'));
    await fireEvent.click(btn('Save'));
    await vi.waitFor(() => expect(put).toHaveBeenCalledWith(['a', 'b2', 'b10', 'z']));
    await vi.waitFor(() => expect(screen.getByText('No changes')).toBeTruthy());
    expect(rows()).toEqual(['a', 'b2', 'b10', 'z']);
    expect(get(pageUnsaved)).toBe(false);
    expect(put).toHaveBeenCalledTimes(1);
  });

  it('a failed Save says why under the list and keeps the order unsaved', async () => {
    put.mockRejectedValue(new Error('Order must list every dashboard exactly once.'));
    render(DashboardOrder);
    await fireEvent.click(btn('Move Zeta down'));
    await fireEvent.click(btn('Save'));
    await vi.waitFor(() => expect(screen.getByRole('alert').textContent).toBe('Not saved: Order must list every dashboard exactly once. Your order is kept.'));
    expect(rows()).toEqual(['a', 'z', 'b10', 'b2']);
    expect(screen.getByText('Unsaved changes')).toBeTruthy();
  });

  it('a dashboard added elsewhere meanwhile: Save sends nothing, applies the order to the latest list and says so', async () => {
    render(DashboardOrder);
    await fireEvent.click(btn('Move Zeta down'));
    config.set(doc(...FOUR(), d('n', 'New', 4)) as Config);
    await tick();
    expect(rows()).toEqual(['a', 'z', 'b10', 'b2']); // the user's arrangement is kept
    await fireEvent.click(btn('Save'));
    expect(put).not.toHaveBeenCalled();
    expect(rows()).toEqual(['a', 'z', 'b10', 'b2', 'n']);
    expect(screen.getByRole('alert').textContent).toMatch(/added or removed somewhere else.*new dashboards added at the end: New/);
  });

  it('with nothing unsaved it follows a change made elsewhere', async () => {
    render(DashboardOrder);
    config.set(doc(d('b2', 'Beta 2', 0), d('z', 'Zeta', 1), d('a', 'alpha', 2), d('b10', 'Beta 10', 3)) as Config);
    await tick();
    expect(rows()).toEqual(['b2', 'z', 'a', 'b10']);
    expect(screen.getByText('No changes')).toBeTruthy();
  });

  it('a failed config load shows the error and Retry, never an empty list', () => {
    config.set(null);
    configError.set('the server could not be reached');
    render(DashboardOrder);
    expect(screen.getByRole('alert').textContent).toContain('the server could not be reached');
    expect(btn('Retry')).toBeTruthy();
    expect(rows()).toEqual([]);
  });

  it('no dashboards: says so', () => {
    config.set(doc() as Config);
    render(DashboardOrder);
    expect(screen.getByText(/no dashboards yet/)).toBeTruthy();
  });
});
