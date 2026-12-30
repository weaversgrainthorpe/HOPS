import { onTab } from '../../../test/wireShape';
import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { render, screen } from '@testing-library/svelte';

vi.mock('#lib/utils/showIt.ts', () => ({ showOnDashboard: vi.fn() }));

import { showOnDashboard } from '#lib/utils/showIt.ts';
import CustomStatusRules from './CustomStatusRules.svelte';
import { config, configError } from '#lib/stores/config.ts';
import type { Config } from '#lib/types/index.ts';
import type { TreeDashboard } from '#lib/types/layout.ts';

const dash = (children: unknown[]) =>
  ({ id: 'd', name: 'Home', path: '/home', position: 0, revision: 1, adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],  tabs: [{ id: 't', name: 'Main', stopsStatusChecks: false, items: onTab(children) }] }) as unknown as TreeDashboard;
const tile = (id: string, rules: object) => ({ kind: 'link', id, name: id.toUpperCase(), link: { url: `https://${id}.lan/`, ...rules } });
const set = (...c: unknown[]) => config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash(c)] } as Config);

beforeEach(() => { vi.clearAllMocks(); configError.set(null); });
afterEach(() => { config.set(null); configError.set(null); });

describe('CustomStatusRules', () => {
  it('shows heading, path and the rules in words', () => {
    set({ kind: 'folder', id: 'f', name: 'Fol', folder: { items: [tile('a', { statusCheck: true, timeoutSeconds: 90, upCodes: [{ from: 200, to: 299 }, { from: 404, to: 404 }], mustContain: 'Welcome' })], open: false, showTitle: true, stopsStatusChecks: false } });
    render(CustomStatusRules);
    expect(screen.getByRole('heading', { name: 'Tiles with their own status rules' })).toBeTruthy();
    const row = screen.getByTestId('csr-row');
    expect(row).toHaveTextContent('Home › Main › Fol');
    expect(row).toHaveTextContent('Waits 1 minute 30 seconds for an answer');
    expect(row).toHaveTextContent('Only these answer codes: 200-299, 404');
    expect(row).toHaveTextContent('Must contain: "Welcome"');
    expect(row).not.toHaveTextContent('Check is off');
  });
  it('marks an Off tile', () => {
    set(tile('a', { statusCheck: false, upCodes: [{ from: 404, to: 404 }] }));
    render(CustomStatusRules);
    expect(screen.getByTestId('csr-row')).toHaveTextContent('Check is off');
  });
  it('empty state once loaded', () => {
    set(tile('a', { statusCheck: true }));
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
    set({ kind: 'folder', id: 'f', name: 'Fol', folder: { items: [tile('a', { statusCheck: true, upCodes: [{ from: 404, to: 404 }] })], open: false, showTitle: true, stopsStatusChecks: false } });
    render(CustomStatusRules);
    screen.getByRole('button', { name: 'Locate A' }).click();
    expect(showOnDashboard).toHaveBeenCalledWith(expect.objectContaining({ kind: 'tile', id: 'a', dashboardId: 'd', tabId: 't', folderIds: ['f'] }));
  });
});
