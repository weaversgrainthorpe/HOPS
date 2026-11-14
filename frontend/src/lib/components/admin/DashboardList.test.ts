import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { render, screen, fireEvent, within } from '@testing-library/svelte';
import { tick } from 'svelte';
import { get } from 'svelte/store';

vi.mock('$lib/utils/api', async () => {
  const actual = await vi.importActual<typeof import('$lib/utils/api')>('$lib/utils/api');
  return {
    ...actual,
    deleteDashboard: vi.fn(),
    getConfig: vi.fn(),
    createDashboard: vi.fn(),
    saveDashboardV3: vi.fn(),
    reorderDashboards: vi.fn(),
    getDashboardSettings: vi.fn(),
    saveDashboardSettings: vi.fn(),
    listSettings: vi.fn(),
    getBackgrounds: vi.fn(() => Promise.resolve({ categories: [], images: [] }))
  };
});

import * as api from '$lib/utils/api';
import DashboardList from './DashboardList.svelte';
import { config, saveConflict } from '$lib/stores/config';
import { confirmModalState, closeConfirmModal } from '$lib/stores/confirmModal';
import { resetEditSessionForTests } from '$lib/stores/editSession';
import { toast } from '$lib/stores/toast';
import type { Config } from '$lib/types';
import type { LayoutDashboard } from '$lib/types/layout';

const home = (): LayoutDashboard => ({
  id: 'd1', name: 'Home', path: '/home', revision: 2, order: 0,
  tabs: [{ id: 't1', name: 'Main', root: { columns: 24, children: [] } }]
});
// The Showcase: a free-layout dashboard (once "view-only (v3)"); now a dashboard like any other.
const showcase = (): LayoutDashboard => ({
  id: 'v3d', name: 'Fancy', path: '/fancy', revision: 6, order: 1,
  tabs: [{ id: 'ft', name: 'Free', root: { columns: 24, children: [] } }]
});
const doc = (...ds: LayoutDashboard[]) => ({ schemaVersion: 3 as const, layoutVersion: 3, dashboards: ds });
const noOverrides = {
  statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null,
  editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null
};

function cfg(): Config {
  return { schemaVersion: 3, layoutVersion: 3, dashboards: [home(), showcase()] };
}

beforeEach(() => {
  vi.clearAllMocks();
  config.set(cfg());
  saveConflict.set(null);
  resetEditSessionForTests();
  vi.mocked(api.getDashboardSettings).mockResolvedValue({
    overrides: noOverrides,
    effective: { statusChecksEnabled: true, statusCheckIntervalMinutes: 5, statusCheckTimeoutSeconds: 10, editIdleTimeoutMinutes: 15, animatedFolderBackgrounds: false },
    revision: 6
  } as never);
  vi.mocked(api.listSettings).mockResolvedValue({ settings: [{ key: 'status.checks_enabled', value: 'true' }] } as never);
});
afterEach(() => config.set(null));

async function confirmYes() {
  await vi.waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
  closeConfirmModal(true);
}

const row = (name: string) => within(screen.getByText(name).closest('.dashboard-item') as HTMLElement);

describe('DashboardList: every dashboard is a normal, editable row', () => {
  it('the Showcase has Edit dashboard, Export, QR, open and Delete like any other dashboard; no view-only badge', async () => {
    render(DashboardList);
    await tick();
    const w = row('Fancy');
    expect(screen.queryByText(/view-only/i)).toBeNull();
    for (const label of ['Edit dashboard Fancy', 'Export Fancy', 'Show QR code for Fancy', 'Delete Fancy']) {
      expect(w.getByRole('button', { name: label })).toBeInTheDocument();
    }
    expect(w.getByText('1 tab')).toBeInTheDocument();
  });
});

describe('DashboardList create (POST /api/dashboards)', () => {
  it('creates through the endpoint and shows the new dashboard', async () => {
    vi.mocked(api.createDashboard).mockResolvedValue({
      id: 'n1', revision: 1, layout: doc(home(), showcase(), { id: 'n1', name: 'Media', path: '/media', revision: 1, order: 2, tabs: [] })
    });
    render(DashboardList);
    await fireEvent.click(screen.getByRole('button', { name: /new dashboard/i }));
    await tick();
    await fireEvent.input(screen.getByLabelText('Name'), { target: { value: 'Media' } });
    await fireEvent.input(screen.getByLabelText(/URL path/), { target: { value: '/media' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Create' }));
    await vi.waitFor(() => expect(api.createDashboard).toHaveBeenCalledWith('Media', '/media'));
    await vi.waitFor(() => expect(screen.getByText('Media')).toBeInTheDocument());
    expect(screen.queryByLabelText('Name')).toBeNull(); // the form closed
  });

  it('a refused create keeps the form open (nothing looks saved)', async () => {
    vi.mocked(api.createDashboard).mockRejectedValue(new Error('Path /home is already used by the dashboard Home'));
    render(DashboardList);
    await fireEvent.click(screen.getByRole('button', { name: /new dashboard/i }));
    await tick();
    await fireEvent.input(screen.getByLabelText('Name'), { target: { value: 'Dup' } });
    await fireEvent.input(screen.getByLabelText(/URL path/), { target: { value: '/home' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Create' }));
    await vi.waitFor(() => expect(api.createDashboard).toHaveBeenCalled());
    await tick();
    expect(screen.getByLabelText('Name')).toBeInTheDocument();
    expect(get(config)!.dashboards).toHaveLength(2);
  });
});

describe('DashboardList Edit dashboard (the one dialog; saves at the stored revision)', () => {
  it('the pencil is titled Edit dashboard and opens the Edit dashboard dialog on its Name section', async () => {
    render(DashboardList);
    await tick();
    const pencil = row('Fancy').getByRole('button', { name: 'Edit dashboard Fancy' });
    expect(pencil).toHaveAttribute('title', 'Edit dashboard');
    await fireEvent.click(pencil);
    const dlg = await screen.findByRole('dialog', { name: 'Edit dashboard' });
    expect(within(dlg).getByRole('tab', { name: 'Name' })).toHaveAttribute('aria-selected', 'true');
    expect((within(dlg).getByLabelText('Dashboard name') as HTMLInputElement).value).toBe('Fancy');
    expect((within(dlg).getByLabelText('Address') as HTMLInputElement).value).toBe('/fancy');
    expect(within(dlg).getAllByRole('tab').map((t) => t.textContent?.trim())).toEqual(['Name', 'Header', 'Background', 'Settings']);
  });

  it('Save renames and moves the Showcase straight away (v3 PUT at its revision) and closes', async () => {
    const renamed = { ...showcase(), name: 'Fancier', path: '/fancier', revision: 7 };
    vi.mocked(api.saveDashboardV3).mockResolvedValue({ revision: 7, layout: doc(home(), renamed) });
    render(DashboardList);
    await tick();
    await fireEvent.click(row('Fancy').getByRole('button', { name: 'Edit dashboard Fancy' }));
    const dlg = await screen.findByRole('dialog', { name: 'Edit dashboard' });
    await fireEvent.input(within(dlg).getByLabelText('Dashboard name'), { target: { value: 'Fancier' } });
    await fireEvent.input(within(dlg).getByLabelText('Address'), { target: { value: '/fancier' } });
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
    await vi.waitFor(() =>
      expect(api.saveDashboardV3).toHaveBeenCalledWith('v3d', expect.objectContaining({ name: 'Fancier', path: '/fancier', tabs: showcase().tabs }), 6)
    );
    await vi.waitFor(() => expect(screen.queryByRole('dialog', { name: 'Edit dashboard' })).toBeNull());
    expect(screen.getByText('Fancier')).toBeInTheDocument();
  });

  it('a 409 raises the conflict banner and keeps the dialog open with the reason', async () => {
    vi.mocked(api.saveDashboardV3).mockRejectedValue(new api.ConflictError('d1', 3));
    render(DashboardList);
    await tick();
    await fireEvent.click(row('Home').getByRole('button', { name: 'Edit dashboard Home' }));
    const dlg = await screen.findByRole('dialog', { name: 'Edit dashboard' });
    await fireEvent.input(within(dlg).getByLabelText('Dashboard name'), { target: { value: 'Lost' } });
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
    await vi.waitFor(() => expect(get(saveConflict)).toEqual({ dashboardId: 'd1' }));
    expect(await within(dlg).findByRole('alert')).toHaveTextContent(/changed somewhere else/);
    expect(screen.getByRole('dialog', { name: 'Edit dashboard' })).toBeInTheDocument();
    expect(get(config)!.dashboards[0].name).toBe('Home');
  });
});

describe('DashboardList delete (DELETE with revision)', () => {
  it('deletes the Showcase with its revision', async () => {
    vi.mocked(api.deleteDashboard).mockResolvedValue({ layout: doc(home()) });
    render(DashboardList);
    await tick();
    await fireEvent.click(row('Fancy').getByRole('button', { name: 'Delete Fancy' }));
    await confirmYes();
    await vi.waitFor(() => expect(api.deleteDashboard).toHaveBeenCalledWith('v3d', 6));
    await vi.waitFor(() => expect(screen.queryByText('Fancy')).toBeNull());
    expect(screen.getByText('Home')).toBeInTheDocument();
  });

  it('cancelling the confirmation sends nothing', async () => {
    render(DashboardList);
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: 'Delete Fancy' }));
    await vi.waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
    closeConfirmModal(false);
    await tick();
    expect(api.deleteDashboard).not.toHaveBeenCalled();
  });

  it('a 409 on delete surfaces like other conflicts and keeps the row', async () => {
    vi.mocked(api.deleteDashboard).mockRejectedValue(new api.ConflictError('v3d', 7));
    render(DashboardList);
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: 'Delete Fancy' }));
    await confirmYes();
    await vi.waitFor(() => expect(get(saveConflict)).toEqual({ dashboardId: 'v3d' }));
    expect(screen.getByText('Fancy')).toBeInTheDocument();
  });
});

describe('DashboardList delete while the dashboard is being edited (audit #4)', () => {
  const lastError = () => get(toast).filter((t) => t.type === 'error').at(-1)?.message;
  afterEach(() => toast.clear());

  it('an open edit session: refused with the reason before the question, nothing sent', async () => {
    const { begin } = await import('$lib/stores/editSession');
    begin('v3d');
    render(DashboardList);
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: 'Delete Fancy' }));
    await tick();
    expect(get(confirmModalState).isOpen).toBe(false);
    expect(lastError()).toBe(
      'Not deleted: "Fancy" is being edited (an edit session or unsaved draft is open). Save or discard that first, then delete the dashboard.'
    );
    expect(api.deleteDashboard).not.toHaveBeenCalled();
  });

  it('a parked draft: refused the same way (its draft would have nothing to save to)', async () => {
    const { begin, apply, park } = await import('$lib/stores/editSession');
    begin('v3d');
    apply('Change', (d) => ({ ...d, name: 'Unsaved' }));
    expect(park()).toBe(true);
    render(DashboardList);
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: 'Delete Fancy' }));
    await tick();
    expect(lastError()).toMatch(/^Not deleted: "Fancy" is being edited/);
    expect(api.deleteDashboard).not.toHaveBeenCalled();
    expect(screen.getByText('Fancy')).toBeInTheDocument();
  });
});

describe('DashboardList reorder (PUT /api/dashboards/order)', () => {
  it('Move down sends every id in the new order and the list follows the response', async () => {
    vi.mocked(api.reorderDashboards).mockResolvedValue({ layout: doc({ ...home(), order: 1 }, { ...showcase(), order: 0 }) });
    render(DashboardList);
    await tick();
    expect(row('Home').getByRole('button', { name: 'Move Home up' })).toBeDisabled();
    await fireEvent.click(row('Home').getByRole('button', { name: 'Move Home down' }));
    await vi.waitFor(() => expect(api.reorderDashboards).toHaveBeenCalledWith(['v3d', 'd1']));
    await vi.waitFor(() => {
      const names = Array.from(document.querySelectorAll('.dashboard-info h3')).map((h) => h.textContent);
      expect(names).toEqual(['Fancy', 'Home']);
    });
  });

  it('a refused reorder leaves the order as it was', async () => {
    vi.mocked(api.reorderDashboards).mockRejectedValue(new Error('Order must list every dashboard exactly once'));
    render(DashboardList);
    await tick();
    await fireEvent.click(row('Fancy').getByRole('button', { name: 'Move Fancy up' }));
    await vi.waitFor(() => expect(api.reorderDashboards).toHaveBeenCalledWith(['v3d', 'd1']));
    await tick();
    const names = Array.from(document.querySelectorAll('.dashboard-info h3')).map((h) => h.textContent);
    expect(names).toEqual(['Home', 'Fancy']);
  });
});

describe('DashboardList to top and to bottom', () => {
  const three = () => doc({ ...home(), order: 0 }, { ...showcase(), order: 1 }, { ...home(), id: 'd3', name: 'Third', path: '/third', order: 2 });

  it('Move to the top sends the whole order with that dashboard first', async () => {
    vi.mocked(api.reorderDashboards).mockResolvedValue({ layout: three() });
    config.set(three() as Config);
    render(DashboardList);
    await tick();
    await fireEvent.click(row('Third').getByRole('button', { name: 'Move Third to the top' }));
    await vi.waitFor(() => expect(api.reorderDashboards).toHaveBeenCalledWith(['d3', 'd1', 'v3d']));
  });

  it('Move to the bottom sends it last, and the ends disable what does not apply', async () => {
    vi.mocked(api.reorderDashboards).mockResolvedValue({ layout: three() });
    config.set(three() as Config);
    render(DashboardList);
    await tick();
    expect(row('Home').getByRole('button', { name: 'Move Home to the top' })).toBeDisabled();
    expect(row('Third').getByRole('button', { name: 'Move Third to the bottom' })).toBeDisabled();
    await fireEvent.click(row('Home').getByRole('button', { name: 'Move Home to the bottom' }));
    await vi.waitFor(() => expect(api.reorderDashboards).toHaveBeenCalledWith(['v3d', 'd3', 'd1']));
  });

  it('after a move, keyboard focus is back on the same dashboard buttons', async () => {
    vi.mocked(api.reorderDashboards).mockResolvedValue({ layout: three() });
    config.set(three() as Config);
    render(DashboardList);
    await tick();
    await fireEvent.click(row('Third').getByRole('button', { name: 'Move Third up' }));
    await vi.waitFor(() => expect(document.activeElement?.getAttribute('aria-label')).toBe('Move Third up'));
  });
});
