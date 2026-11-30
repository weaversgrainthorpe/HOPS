import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { render, screen } from '@testing-library/svelte';

vi.mock('$lib/utils/showIt', () => ({ showOnDashboard: vi.fn() }));

import { showOnDashboard } from '$lib/utils/showIt';
import CustomStatusRules from './CustomStatusRules.svelte';
import { config, configError } from '$lib/stores/config';
import type { Config } from '$lib/types';
import type { LayoutDashboard } from '$lib/types/layout';

const dash = (children: unknown[]) =>
  ({ id: 'd', name: 'Home', path: '/home', position: 0, revision: 1,  tabs: [{ id: 't', name: 'Main', root: { columns: 24, children } }] }) as unknown as LayoutDashboard;
const tile = (id: string, sc: object) => ({ kind: 'tile', id, name: id.toUpperCase(), type: 'link', url: `https://${id}.lan/`, statusCheck: sc });
const set = (...c: unknown[]) => config.set({ schemaVersion: 3, layoutVersion: 2, dashboards: [dash(c)] } as Config);

beforeEach(() => { vi.clearAllMocks(); configError.set(null); });
afterEach(() => { config.set(null); configError.set(null); });

describe('CustomStatusRules', () => {
  it('shows heading, path and the rules in words', () => {
    set({ kind: 'folder', id: 'f', name: 'Fol', content: { children: [tile('a', { enabled: true, timeoutSeconds: 20, upCodes: '200-299, 404', mustContain: 'Welcome' })] } });
    render(CustomStatusRules);
    expect(screen.getByRole('heading', { name: 'Tiles with their own status rules' })).toBeTruthy();
    const row = screen.getByTestId('csr-row');
    expect(row).toHaveTextContent('Home › Main › Fol');
    expect(row).toHaveTextContent('Waits 20 s for an answer');
    expect(row).toHaveTextContent('Only these answer codes: 200-299, 404');
    expect(row).toHaveTextContent('Must contain: "Welcome"');
    expect(row).not.toHaveTextContent('Check is off');
  });
  it('marks an Off tile', () => {
    set(tile('a', { enabled: false, upCodes: '404' }));
    render(CustomStatusRules);
    expect(screen.getByTestId('csr-row')).toHaveTextContent('Check is off');
  });
  it('empty state once loaded', () => {
    set(tile('a', { enabled: true }));
    render(CustomStatusRules);
    expect(screen.getByText('No tile has its own status rules.')).toBeTruthy();
  });
  it('loading while config is absent, never the empty state', () => {
    render(CustomStatusRules);
    expect(screen.getByText('Loading…')).toBeTruthy();
    expect(screen.queryByText('No tile has its own status rules.')).toBeNull();
  });
  it('a config load error is shown, not an empty list', () => {
    configError.set('boom');
    render(CustomStatusRules);
    expect(screen.getByText(/boom/)).toBeTruthy();
    expect(screen.queryByText('No tile has its own status rules.')).toBeNull();
  });
  it('Locate on the row opens the tile on its dashboard', () => {
    set({ kind: 'folder', id: 'f', name: 'Fol', content: { children: [tile('a', { enabled: true, upCodes: '404' })] } });
    render(CustomStatusRules);
    screen.getByRole('button', { name: 'Locate A' }).click();
    expect(showOnDashboard).toHaveBeenCalledWith(expect.objectContaining({ kind: 'tile', id: 'a', dashboardId: 'd', tabId: 't', folderIds: ['f'] }));
  });
});
