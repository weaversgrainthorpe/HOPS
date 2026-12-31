import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { READ_FORMAT } from '#lib/generated/wire.ts';
import { render, screen, within, fireEvent } from '@testing-library/svelte';

vi.mock('#lib/utils/api.ts', async () => {
  const actual = await vi.importActual<typeof import('#lib/utils/api.ts')>('#lib/utils/api.ts');
  return { ...actual, listSettings: vi.fn() };
});

vi.mock('#lib/utils/showIt.ts', () => ({ showOnDashboard: vi.fn() }));

import * as api from '#lib/utils/api.ts';
import { showOnDashboard } from '#lib/utils/showIt.ts';
import BlockedStatusChecks from './BlockedStatusChecks.svelte';
import { config, configError } from '#lib/stores/config.ts';
import type { Config } from '#lib/types/index.ts';
import type { TreeDashboard } from '#lib/types/layout.ts';
import { onTab } from '../../../test/wireShape';

const tile = (id: string, enabled?: boolean) => ({
  kind: 'link', id, name: id.toUpperCase(), link: { url: `https://${id}.lan/`, statusCheck: enabled === true }
});
const folder = (id: string, children: unknown[], gate?: boolean) => ({
  kind: 'folder', id, name: id.toUpperCase(), folder: { items: children, open: false, showTitle: true, stopsStatusChecks: gate === false }
});
const dash = (id: string, name: string, children: unknown[], gate?: boolean) => ({
  id, name, path: `/${id}`, position: 0, revision: 2, adminOnly: false,
  ...(gate === undefined ? {} : { settings: { statusChecksEnabled: gate } }),
  tabs: [{ id: `${id}-t`, name: 'Main', stopsStatusChecks: false, items: onTab(children) }]
}) as unknown as TreeDashboard;

function setConfig(...ds: TreeDashboard[]) {
  config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: ds } as Config);
}
function globalIs(v: string) {
  vi.mocked(api.listSettings).mockResolvedValue({
    settings: [{ key: 'status.checks_enabled', type: 'bool', value: v, chosen: false, default: 'true', restartRequired: false, description: '' }],
    runtime: { container: false, portMapped: false, os: 'linux', port: 8080, listen: 'all' },
    syslogOn: false
  });
}
const section = () => screen.getByTestId('blocked-status-checks');

beforeEach(() => {
  vi.clearAllMocks();
  globalIs('true');
});
afterEach(() => {
  config.set(null);
  configError.set(null);
});

describe('BlockedStatusChecks', () => {
  it('lists each blocked tile: where it is, what blocks it, and a link to its dashboard', async () => {
    setConfig(
      dash('d1', 'Home', [tile('a', true), folder('f', [tile('b', true), tile('c')], false)]),
      dash('d2', 'Media', [folder('g', [tile('m', true)], false)], false)
    );
    render(BlockedStatusChecks);
    await vi.waitFor(() => expect(document.querySelectorAll('[data-testid="bsc-row"]').length).toBe(2));
    const b = document.querySelector('[data-key="d1:b"]') as HTMLElement;
    expect(b).toHaveTextContent('B');
    expect(b).toHaveTextContent('Home › Main › F');
    expect(b).toHaveTextContent('Blocked by folder "F"');
    const m = document.querySelector('[data-key="d2:m"]') as HTMLElement;
    expect(m).toHaveTextContent('Blocked by dashboard "Media" +1 more');
    const group = document.querySelector('[data-bsc-group="d2"]') as HTMLElement;
    expect(within(group).getByRole('link', { name: 'Open dashboard' })).toHaveAttribute('href', expect.stringContaining('d2'));
  });

  it('each row has the one Locate button (not the tile name as a link), which shows the tile on its dashboard', async () => {
    setConfig(dash('d1', 'Home', [folder('f', [tile('b', true)], false)]));
    render(BlockedStatusChecks);
    await vi.waitFor(() => expect(document.querySelectorAll('[data-testid="bsc-row"]').length).toBe(1));
    const row = document.querySelector('[data-key="d1:b"]') as HTMLElement;
    expect(within(row).queryByRole('button', { name: 'B' })).toBeNull();
    await fireEvent.click(within(row).getByRole('button', { name: 'Locate' }));
    expect(showOnDashboard).toHaveBeenCalledWith(expect.objectContaining({ kind: 'tile', id: 'b', dashboardId: 'd1', folderIds: ['f'] }));
  });

  it('nothing blocked: says so', async () => {
    setConfig(dash('d1', 'Home', [tile('a', true), folder('f', [tile('b')], false)]));
    render(BlockedStatusChecks);
    await vi.waitFor(() => expect(section()).toHaveTextContent('No blocked status checks.'));
  });

  it('global Disabled: one line only, with a link to the setting', async () => {
    globalIs('false');
    setConfig(dash('d1', 'Home', [folder('f', [tile('b', true)], false)]));
    render(BlockedStatusChecks);
    await vi.waitFor(() => expect(section()).toHaveTextContent('Status checks are Off in Settings › Global settings, so nothing is checked.'));
    expect(document.querySelectorAll('[data-testid="bsc-row"]').length).toBe(0);
    expect(within(section()).getByRole('link')).toHaveAttribute('href', '/settings/global#status-checks');
  });

  it('the global setting failing to load is an error with Retry, never an empty report', async () => {
    vi.mocked(api.listSettings).mockRejectedValueOnce(new Error('boom'));
    setConfig(dash('d1', 'Home', [folder('f', [tile('b', true)], false)]));
    render(BlockedStatusChecks);
    await vi.waitFor(() => expect(section()).toHaveTextContent("Couldn't load the global setting for status checks: boom."));
    expect(section()).not.toHaveTextContent('No blocked status checks.');
    screen.getByRole('button', { name: 'Retry global setting' }).click();
    await vi.waitFor(() => expect(document.querySelectorAll('[data-testid="bsc-row"]').length).toBe(1));
  });

  it('dashboards that failed to load: never "Loading…" forever (review M7)', () => {
    config.set(null);
    configError.set('HOPS hit an error');
    render(BlockedStatusChecks);
    expect(section()).not.toHaveTextContent('Loading…');
    expect(section()).toHaveTextContent("Can't be shown: the dashboards didn't load (see below).");
  });
});
