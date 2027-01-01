import { describe, it, expect, beforeEach, afterEach, vi, onTestFinished } from 'vitest';
import { READ_FORMAT } from '#lib/generated/wire.ts';
import { render, screen, fireEvent, within } from '@testing-library/svelte';
import { tick } from 'svelte';
import { get } from 'svelte/store';

vi.mock('#lib/utils/api.ts', async () => {
  const actual = await vi.importActual<typeof import('#lib/utils/api.ts')>('#lib/utils/api.ts');
  return {
    ...actual,
    deleteDashboard: vi.fn(),
    deleteDashboards: vi.fn(),
    getConfig: vi.fn(),
    createDashboard: vi.fn(),
    saveDashboard: vi.fn(),
    reorderDashboards: vi.fn(),
    duplicateDashboard: vi.fn(),
    getDashboardSettings: vi.fn(),
    listSettings: vi.fn(),
    getBackgrounds: vi.fn(() => Promise.resolve({ categories: [], images: [] }))
  };
});

// The leave guard lives in the layout (editSession's guardNavigation); tests play navigations through it.
const nav = vi.hoisted(() => ({ goto: vi.fn(async (_h?: string) => {}), after: [] as (() => void)[] }));
vi.mock('$app/navigation', () => ({ goto: nav.goto, beforeNavigate: () => {}, afterNavigate: (fn: () => void) => nav.after.push(fn) }));
vi.mock('#lib/stores/confirmModal.ts', async () => ({
  ...(await vi.importActual<object>('#lib/stores/confirmModal.ts')),
  confirmChoice: vi.fn()
}));

import * as api from '#lib/utils/api.ts';
import DashboardList from './DashboardList.svelte';
import { config, saveConflict } from '#lib/stores/config.ts';
import { confirmModalState, closeConfirmModal, confirmChoice } from '#lib/stores/confirmModal.ts';
import { resetEditSessionForTests, guardNavigation, guardUnload, pageUnsaved, dirty, session, apply, setPageSave } from '#lib/stores/editSession.ts';
import { startSession } from '#lib/components/editor/editorTestKit.ts';
import { HopsUnreachableError, SIGNED_OUT_TEXT } from '#lib/utils/errors.ts';
import { toast } from '#lib/stores/toast.ts';
import type { Config } from '#lib/types/index.ts';
import type { TreeDashboard } from '#lib/types/layout.ts';

const home = (): TreeDashboard => ({ adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
  id: 'd1', name: 'Home', path: '/home', position: 0, revision: 2, 
  tabs: [{ id: 't1', name: 'Main', stopsStatusChecks: false, items: [] }]
});
// The Showcase: a free-layout dashboard (once "view-only (v3)"); now a dashboard like any other.
const showcase = (): TreeDashboard => ({ adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
  id: 'v3d', name: 'Fancy', path: '/fancy', position: 1, revision: 6, 
  tabs: [{ id: 'ft', name: 'Free', stopsStatusChecks: false, items: [] }]
});
const doc = (...ds: TreeDashboard[]) => ({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: ds });
const noOverrides = {
  statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null,
  editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null
};

function cfg(): Config {
  return { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [home(), showcase()] };
}

beforeEach(() => {
  vi.clearAllMocks();
  config.set(cfg());
  saveConflict.set(null);
  resetEditSessionForTests();
  vi.mocked(api.getDashboardSettings).mockResolvedValue({
    overrides: noOverrides,
    effective: { statusChecksEnabled: true, statusCheckIntervalMinutes: 5, statusCheckTimeoutSeconds: 10, editIdleTimeoutMinutes: 15, animatedFolderBackgrounds: false },
    inherited: { statusChecksEnabled: true, statusCheckIntervalMinutes: 5, statusCheckTimeoutSeconds: 10, editIdleTimeoutMinutes: 15, animatedFolderBackgrounds: false },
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
      id: 'n1', revision: 1, layout: doc(home(), showcase(), { id: 'n1', name: 'Media', path: '/media', position: 2, revision: 1, adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],  tabs: [] })
    });
    render(DashboardList);
    await fireEvent.click(screen.getByRole('button', { name: /new dashboard/i }));
    await tick();
    await fireEvent.input(screen.getByLabelText('Name'), { target: { value: 'Media' } });
    await fireEvent.input(screen.getByLabelText(/^Address/), { target: { value: '/media' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Create' }));
    await vi.waitFor(() => expect(api.createDashboard).toHaveBeenCalledWith('Media', '/media'));
    await vi.waitFor(() => expect(screen.getByText('Media')).toBeInTheDocument());
    expect(screen.queryByLabelText('Name')).toBeNull(); // the form closed
  });

  it('a refused create keeps the form open (nothing looks saved)', async () => {
    vi.mocked(api.createDashboard).mockRejectedValue(api.withHttpStatus(new Error('/home is already the address of "Home"; choose another.'), 409));
    render(DashboardList);
    await fireEvent.click(screen.getByRole('button', { name: /new dashboard/i }));
    await tick();
    await fireEvent.input(screen.getByLabelText('Name'), { target: { value: 'Dup' } });
    await fireEvent.input(screen.getByLabelText(/^Address/), { target: { value: '/home' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Create' }));
    await vi.waitFor(() => expect(api.createDashboard).toHaveBeenCalled());
    await tick();
    expect(screen.getByLabelText('Name')).toBeInTheDocument();
    expect(get(config)!.dashboards).toHaveLength(2);
  });
});

// F5: Cancel closed the form while the dashboard was on its way, and it was made all the same.
describe('DashboardList create, until HOPS answers', () => {
  const NAME = 'New dashboard';
  it('Cancel and New dashboard are off, Create says Creating…; a refusal turns them on again and keeps what was typed', async () => {
    let refuse!: (e: unknown) => void;
    vi.mocked(api.createDashboard).mockImplementation(() => new Promise((_, no) => { refuse = no; }) as never);
    render(DashboardList);
    await fireEvent.click(screen.getByRole('button', { name: NAME }));
    await tick();
    await fireEvent.input(screen.getByLabelText('Name'), { target: { value: 'Media' } });
    expect(screen.getByRole('button', { name: 'Cancel' })).toBeEnabled();
    await fireEvent.click(screen.getByRole('button', { name: 'Create' }));
    await vi.waitFor(() => expect(screen.getByRole('button', { name: 'Creating…' })).toBeDisabled());
    expect(screen.getByRole('button', { name: 'Cancel' })).toBeDisabled();
    expect(screen.getByRole('button', { name: NAME })).toBeDisabled(); // it would empty the form
    const held = () => (screen.getByLabelText('Name').closest('.dashboard-edit-form') as HTMLElement).inert === true;
    expect(held()).toBe(true); // nothing typed meanwhile, which the new dashboard wouldn't have
    refuse(api.withHopsAnswer(api.withHttpStatus(new Error('The disk is full.'), 500)));
    await vi.waitFor(() => expect(screen.getByRole('button', { name: 'Cancel' })).toBeEnabled());
    expect(screen.getByRole('button', { name: NAME })).toBeEnabled();
    expect(held()).toBe(false);
    expect(screen.getByLabelText('Name')).toHaveValue('Media');
  });

  it.each([
    // HOPS may have made it: never "not created", or creating it again makes a second one.
    ['no answer came', () => new HopsUnreachableError(), 'No clear answer came back from HOPS. HOPS couldn\'t tell whether "Media" was created, so the dashboards are being reloaded to show what is there now.'],
    ['signed out meanwhile', () => api.withHttpStatus(new Error(SIGNED_OUT_TEXT), 401), 'Not created: You were signed out.'],
    ['HOPS refuses', () => api.withHttpStatus(new Error('/home is already the address of "Home"; choose another.'), 409), 'Not created: /home is already the address of "Home"; choose another.']
  ])('%s: said, and the form stays with what was typed', async (_what, why, words) => {
    vi.mocked(api.createDashboard).mockRejectedValue(why());
    vi.mocked(api.getConfig).mockResolvedValue(cfg());
    toast.clear();
    render(DashboardList);
    await fireEvent.click(screen.getByRole('button', { name: NAME }));
    await tick();
    await fireEvent.input(screen.getByLabelText('Name'), { target: { value: 'Media' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Create' }));
    await vi.waitFor(() => expect(get(toast).map((t) => t.message)).toEqual([words]));
    expect(screen.getByLabelText('Name')).toHaveValue('Media');
    toast.clear();
  });
});

describe('DashboardList Edit dashboard (the one dialog; saves at the stored revision)', () => {
  it('the pencil is titled Edit dashboard and opens the Edit dashboard dialog on its Name section', async () => {
    render(DashboardList);
    await tick();
    const pencil = row('Fancy').getByRole('button', { name: 'Edit dashboard Fancy' });
    expect(pencil).toHaveAttribute('title', 'Edit dashboard…');
    await fireEvent.click(pencil);
    const dlg = await screen.findByRole('dialog', { name: 'Edit dashboard: Fancy' });
    expect(within(dlg).getByRole('tab', { name: 'Name' })).toHaveAttribute('aria-selected', 'true');
    expect((within(dlg).getByLabelText('Dashboard name') as HTMLInputElement).value).toBe('Fancy');
    expect((within(dlg).getByLabelText('Address') as HTMLInputElement).value).toBe('/fancy');
    expect(within(dlg).getAllByRole('tab').map((t) => t.textContent?.trim())).toEqual(['Name', 'Header', 'Background', 'Settings']);
  });

  it('Save renames and moves the Showcase straight away (v3 PUT at its revision) and closes', async () => {
    const renamed = { ...showcase(), name: 'Fancier', path: '/fancier', position: 0, adminOnly: false, revision: 7 };
    vi.mocked(api.saveDashboard).mockResolvedValue({ revision: 7, layout: doc(home(), renamed) });
    render(DashboardList);
    await tick();
    await fireEvent.click(row('Fancy').getByRole('button', { name: 'Edit dashboard Fancy' }));
    const dlg = await screen.findByRole('dialog', { name: 'Edit dashboard: Fancy' });
    await fireEvent.input(within(dlg).getByLabelText('Dashboard name'), { target: { value: 'Fancier' } });
    await fireEvent.input(within(dlg).getByLabelText('Address'), { target: { value: '/fancier' } });
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
    await vi.waitFor(() =>
      expect(api.saveDashboard).toHaveBeenCalledWith('v3d', expect.objectContaining({ name: 'Fancier', path: '/fancier', tabs: showcase().tabs }), 6, { from: 'edit-dashboard-dialog' })
    );
    await vi.waitFor(() => expect(screen.queryByRole('dialog', { name: 'Edit dashboard: Fancy' })).toBeNull());
    expect(screen.getByText('Fancier')).toBeInTheDocument();
  });

  it('a 409 raises the conflict banner and keeps the dialog open with the reason', async () => {
    vi.mocked(api.saveDashboard).mockRejectedValue(new api.ConflictError('d1', 3));
    render(DashboardList);
    await tick();
    await fireEvent.click(row('Home').getByRole('button', { name: 'Edit dashboard Home' }));
    const dlg = await screen.findByRole('dialog', { name: 'Edit dashboard: Home' });
    await fireEvent.input(within(dlg).getByLabelText('Dashboard name'), { target: { value: 'Lost' } });
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
    await vi.waitFor(() => expect(get(saveConflict)).toEqual({ dashboardId: 'd1' }));
    expect(await within(dlg).findByRole('alert')).toHaveTextContent(/changed somewhere else/);
    expect(screen.getByRole('dialog', { name: 'Edit dashboard: Home' })).toBeInTheDocument();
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

describe('DashboardList single Delete: no clear answer', () => {
  beforeEach(() => toast.clear());
  afterEach(() => toast.clear());

  it('a network failure never says "Not deleted": it says it isn\'t known and reads the list again', async () => {
    vi.mocked(api.deleteDashboard).mockRejectedValue(new TypeError('Failed to fetch'));
    vi.mocked(api.getConfig).mockResolvedValue(doc(home()) as never);
    render(DashboardList);
    await tick();
    await fireEvent.click(row('Fancy').getByRole('button', { name: 'Delete Fancy' }));
    await confirmYes();
    await vi.waitFor(() => expect(get(toast).filter((t) => t.type === 'error').at(-1)?.message).toBe(
      'No clear answer came back from HOPS. HOPS couldn\'t tell whether "Fancy" was deleted, so the dashboards are being reloaded to show what is there now.'
    ));
    expect(get(toast).some((t) => /^Not deleted/.test(t.message))).toBe(false);
    await vi.waitFor(() => expect(api.getConfig).toHaveBeenCalled());
    await vi.waitFor(() => expect(screen.queryByText('Fancy')).toBeNull());
  });
});

// F4: nothing on the page moved until HOPS answered, and Delete could be clicked again.
describe('DashboardList single Delete, until HOPS answers', () => {
  it('its row dims with a spinner on Delete, no dashboard can be deleted meanwhile, and a refusal puts it all back', async () => {
    let refuse!: (e: unknown) => void;
    vi.mocked(api.deleteDashboard).mockImplementation(() => new Promise((_, no) => { refuse = no; }) as never);
    toast.clear();
    render(DashboardList);
    await tick();
    const del = (name: string) => row(name).getByRole('button', { name: `Delete ${name}` });
    const dims = (name: string) => screen.getByText(name).closest('.dashboard-item')!.querySelector('.dashboard-actions.busy') !== null;
    await fireEvent.click(del('Fancy'));
    await vi.waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
    expect(dims('Fancy')).toBe(false); // only once it is confirmed
    closeConfirmModal(true);
    await vi.waitFor(() => expect(del('Fancy')).toHaveAttribute('aria-busy', 'true'));
    expect(dims('Fancy')).toBe(true);
    expect(dims('Home')).toBe(false);
    expect(del('Fancy')).toBeDisabled();
    expect(del('Home')).toBeDisabled();
    expect(row('Fancy').getByRole('button', { name: 'Edit dashboard Fancy' })).toBeDisabled();
    expect(row('Home').getByRole('button', { name: 'Edit dashboard Home' })).toBeEnabled();
    refuse(api.withHopsAnswer(api.withHttpStatus(new Error('The disk is full.'), 500)));
    await vi.waitFor(() => expect(del('Fancy')).toBeEnabled());
    expect(dims('Fancy')).toBe(false);
    expect(get(toast).map((t) => t.message)).toEqual(['Not deleted: The disk is full.']);
    expect(api.deleteDashboard).toHaveBeenCalledTimes(1);
    toast.clear();
  });

  it.each([
    ['refused', () => api.withHopsAnswer(api.withHttpStatus(new Error('The disk is full.'), 500))],
    ['no answer', () => new HopsUnreachableError()]
  ])('left and opened again while HOPS is at it: the row still shows it, until it ends (%s)', async (_how, why) => {
    let refuse!: (e: unknown) => void;
    vi.mocked(api.deleteDashboard).mockImplementation(() => new Promise((_, no) => { refuse = no; }) as never);
    vi.mocked(api.getConfig).mockResolvedValue(cfg());
    const del = (name: string) => row(name).getByRole('button', { name: `Delete ${name}` });
    const first = render(DashboardList);
    await tick();
    await fireEvent.click(del('Fancy'));
    await confirmYes();
    await vi.waitFor(() => expect(api.deleteDashboard).toHaveBeenCalled());
    first.unmount();
    render(DashboardList);
    await tick();
    try {
      expect(del('Fancy')).toHaveAttribute('aria-busy', 'true');
      expect(del('Home')).toBeDisabled();
    } finally {
      refuse(why());
    }
    await vi.waitFor(() => expect(del('Fancy')).toBeEnabled());
    expect(del('Fancy')).not.toHaveAttribute('aria-busy', 'true');
    toast.clear();
  });
});

describe('DashboardList single Delete: signed out, or an error from between', () => {
  it.each([
    ['signed out meanwhile', () => api.withHttpStatus(new Error(SIGNED_OUT_TEXT), 401), 'Not deleted: You were signed out.'],
    ['a proxy that gave up waiting for a slow HOPS', () => api.withHttpStatus(new HopsUnreachableError(), 504),
      'An error came from between this browser and HOPS, not from HOPS itself. HOPS couldn\'t tell whether "Fancy" was deleted, so the dashboards are being reloaded to show what is there now.']
  ])('%s: said, and Delete can be clicked again', async (_what, why, words) => {
    vi.mocked(api.deleteDashboard).mockRejectedValue(why());
    vi.mocked(api.getConfig).mockResolvedValue(cfg() as never);
    toast.clear();
    render(DashboardList);
    await tick();
    await fireEvent.click(row('Fancy').getByRole('button', { name: 'Delete Fancy' }));
    await confirmYes();
    await vi.waitFor(() => expect(get(toast).map((t) => t.message)).toEqual([words]));
    await vi.waitFor(() => expect(row('Fancy').getByRole('button', { name: 'Delete Fancy' })).toBeEnabled());
    toast.clear();
  });
});

describe('DashboardList delete while the dashboard is being edited (audit #4)', () => {
  const lastError = () => get(toast).filter((t) => t.type === 'error').at(-1)?.message;
  afterEach(() => toast.clear());

  it('an open edit session: refused with the reason before the question, nothing sent', async () => {
    const { setOtherTabsEditing } = await import('#lib/stores/editSession.ts');
    setOtherTabsEditing(() => new Set(['v3d']));
    onTestFinished(() => setOtherTabsEditing(null));
    render(DashboardList);
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: 'Delete Fancy' }));
    await tick();
    expect(get(confirmModalState).isOpen).toBe(false);
    expect(lastError()).toBe(
      'Not deleted: "Fancy" is being edited in another tab or window of this browser. Save or discard any changes there and leave edit mode there (click the pencil in the top bar), then delete the dashboard.'
    );
    expect(api.deleteDashboard).not.toHaveBeenCalled();
  });

  it('a parked draft: refused, saying its changes are kept and the 2 ways out (its draft would have nothing to save to)', async () => {
    const { begin, apply, park } = await import('#lib/stores/editSession.ts');
    begin('v3d');
    apply('Change', (d) => ({ ...d, name: 'Unsaved' }));
    expect(park()).toBe(true);
    render(DashboardList);
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: 'Delete Fancy' }));
    await tick();
    expect(lastError()).toBe(
      'Not deleted: you still have unsaved changes to "Fancy", kept from before you were signed out. Open "Fancy" and click the pencil in the top bar to save them, or click Discard at the top of this page (close any open dialog first), then delete the dashboard.'
    );
    expect(api.deleteDashboard).not.toHaveBeenCalled();
    expect(screen.getByText('Fancy')).toBeInTheDocument();
  });
});

// The list orders the dashboards itself (Task 36; once its own Dashboard order page): THE order
// list Tab order uses, with one Save. Every other row button still works straight away.
describe('DashboardList: the list orders the dashboards (one Save)', () => {
  const d = (id: string, name: string, order: number): TreeDashboard => ({ adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
    id, name, path: `/${id}`, position: order, revision: 1, tabs: [{ id: `${id}-t`, name: 'Main', stopsStatusChecks: false, items: [] }]
  });
  // Stored order: Zeta, alpha, Beta 10, Beta 2.
  const FOUR = () => [d('z', 'Zeta', 0), d('a', 'alpha', 1), d('b10', 'Beta 10', 2), d('b2', 'Beta 2', 3)];
  const rows = () => [...document.querySelectorAll('[data-dashboard-row]')].map((r) => r.getAttribute('data-dashboard-row'));
  const btn = (name: string) => screen.getByRole('button', { name }) as HTMLButtonElement;
  const put = () => vi.mocked(api.reorderDashboards);

  beforeEach(() => {
    config.set(doc(...FOUR()) as Config);
  });
  afterEach(async () => {
    const { pageUnsaved } = await import('#lib/stores/editSession.ts');
    pageUnsaved.set(false);
    toast.clear();
  });

  it('lists every dashboard in the stored order with move buttons on each row, nothing unsaved', async () => {
    render(DashboardList);
    await tick();
    expect(rows()).toEqual(['z', 'a', 'b10', 'b2']);
    expect(row('alpha').getByRole('button', { name: 'Move alpha up' })).toBeInTheDocument();
    expect(row('alpha').getByRole('button', { name: 'Delete alpha' })).toBeInTheDocument();
    expect(btn('Sort by name')).toBeInTheDocument();
    expect(screen.getByText('No changes')).toBeInTheDocument();
    expect(btn('Save')).toBeDisabled();
    expect(screen.queryByRole('link', { name: 'Dashboard order' })).toBeNull();
  });

  it('a move changes nothing on the server: it is shown as unsaved, and leaving would ask', async () => {
    const { pageUnsaved } = await import('#lib/stores/editSession.ts');
    render(DashboardList);
    await tick();
    await fireEvent.click(btn('Move Zeta down'));
    expect(rows()).toEqual(['a', 'z', 'b10', 'b2']);
    expect(screen.getByText('Unsaved changes')).toBeInTheDocument();
    expect(get(pageUnsaved)).toBe(true);
    expect(put()).not.toHaveBeenCalled();
  });

  it('Sort by name: natural, capitals ignored, one Undo step', async () => {
    render(DashboardList);
    await tick();
    await fireEvent.click(btn('Sort by name'));
    expect(rows()).toEqual(['a', 'b2', 'b10', 'z']);
    await fireEvent.click(btn('Undo'));
    expect(rows()).toEqual(['z', 'a', 'b10', 'b2']);
  });

  it('tick two and move them together', async () => {
    render(DashboardList);
    await tick();
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Beta 10' }));
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Beta 2' }));
    await fireEvent.click(btn('Move ticked to top'));
    expect(rows()).toEqual(['b10', 'b2', 'z', 'a']);
  });

  it('Discard returns to the stored order and sends nothing', async () => {
    const { pageUnsaved } = await import('#lib/stores/editSession.ts');
    render(DashboardList);
    await tick();
    await fireEvent.click(btn('Move Beta 2 to the top'));
    expect(rows()).toEqual(['b2', 'z', 'a', 'b10']);
    await fireEvent.click(btn('Discard'));
    expect(rows()).toEqual(['z', 'a', 'b10', 'b2']);
    expect(screen.getByText('No changes')).toBeInTheDocument();
    expect(get(pageUnsaved)).toBe(false);
    expect(put()).not.toHaveBeenCalled();
  });

  it('Save sends the whole order once, then shows it as saved', async () => {
    const { pageUnsaved } = await import('#lib/stores/editSession.ts');
    put().mockResolvedValue({ layout: doc(d('a', 'alpha', 0), d('b2', 'Beta 2', 1), d('b10', 'Beta 10', 2), d('z', 'Zeta', 3)) } as never);
    render(DashboardList);
    await tick();
    await fireEvent.click(btn('Sort by name'));
    await fireEvent.click(btn('Save'));
    await vi.waitFor(() => expect(put()).toHaveBeenCalledWith(['a', 'b2', 'b10', 'z']));
    await vi.waitFor(() => expect(screen.getByText('No changes')).toBeInTheDocument());
    expect(rows()).toEqual(['a', 'b2', 'b10', 'z']);
    expect(get(pageUnsaved)).toBe(false);
    expect(put()).toHaveBeenCalledTimes(1);
  });

  it('a failed Save says why under the list and keeps the order unsaved', async () => {
    put().mockRejectedValue(new Error('the server could not be reached.'));
    vi.mocked(api.getConfig).mockResolvedValue(doc(...FOUR()) as never);
    render(DashboardList);
    await tick();
    await fireEvent.click(btn('Move Zeta down'));
    await fireEvent.click(btn('Save'));
    await vi.waitFor(() => expect(screen.getByRole('alert').textContent).toBe('Not saved: the server could not be reached. Your order is kept.'));
    expect(rows()).toEqual(['a', 'z', 'b10', 'b2']);
    expect(screen.getByText('Unsaved changes')).toBeInTheDocument();
  });

  it('a Save refused because a dashboard was added elsewhere: the list is read again, the new one joins the end, and the page says so', async () => {
    put().mockRejectedValue(new Error('Order must list every dashboard exactly once (4 given, 5 stored). Reload and try again.'));
    vi.mocked(api.getConfig).mockResolvedValue(doc(...FOUR(), d('n', 'New', 4)) as never);
    render(DashboardList);
    await tick();
    await fireEvent.click(btn('Move Zeta down'));
    await fireEvent.click(btn('Save'));
    await vi.waitFor(() => expect(screen.getByRole('alert').textContent).toMatch(/added or deleted somewhere else\. Your order is kept/));
    expect(rows()).toEqual(['a', 'z', 'b10', 'b2', 'n']);
    expect(screen.getByTestId('order-changes').textContent).toContain('Added at the end of your unsaved order: New.');
    expect(screen.getByText('Unsaved changes')).toBeInTheDocument();
  });

  it('deleting a dashboard while the order is unsaved takes it out of the unsaved order (and Undo never brings it back)', async () => {
    vi.mocked(api.deleteDashboard).mockResolvedValue({ layout: doc(d('z', 'Zeta', 0), d('b10', 'Beta 10', 1), d('b2', 'Beta 2', 2)) });
    put().mockResolvedValue({ layout: doc(d('b2', 'Beta 2', 0), d('z', 'Zeta', 1), d('b10', 'Beta 10', 2)) } as never);
    render(DashboardList);
    await tick();
    await fireEvent.click(btn('Move Beta 2 to the top'));
    expect(rows()).toEqual(['b2', 'z', 'a', 'b10']);
    await fireEvent.click(row('alpha').getByRole('button', { name: 'Delete alpha' }));
    await confirmYes();
    await vi.waitFor(() => expect(api.deleteDashboard).toHaveBeenCalledWith('a', 1));
    await vi.waitFor(() => expect(rows()).toEqual(['b2', 'z', 'b10']));
    expect(screen.getByText('Unsaved changes')).toBeInTheDocument();
    expect(screen.getByTestId('order-changes').textContent).toContain('Deleted, so taken out of your unsaved order: alpha.');
    await fireEvent.click(btn('Undo'));
    expect(rows()).toEqual(['z', 'b10', 'b2']);
    await fireEvent.click(btn('Move Beta 2 to the top'));
    await fireEvent.click(btn('Save'));
    await vi.waitFor(() => expect(put()).toHaveBeenCalledWith(['b2', 'z', 'b10']));
  });

  it('a dashboard created while the order is unsaved joins the end of it, and Save sends it', async () => {
    const withNew = [d('z', 'Zeta', 0), d('a', 'alpha', 1), d('b10', 'Beta 10', 2), d('b2', 'Beta 2', 3), d('m', 'Media', 4)];
    vi.mocked(api.createDashboard).mockResolvedValue({ id: 'm', revision: 1, layout: doc(...withNew) });
    put().mockResolvedValue({ layout: doc(...withNew) } as never);
    render(DashboardList);
    await tick();
    await fireEvent.click(btn('Move Beta 2 to the top'));
    await fireEvent.click(screen.getByRole('button', { name: /new dashboard/i }));
    await tick();
    await fireEvent.input(screen.getByLabelText('Name'), { target: { value: 'Media' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Create' }));
    await vi.waitFor(() => expect(rows()).toEqual(['b2', 'z', 'a', 'b10', 'm']));
    expect(screen.getByText('Unsaved changes')).toBeInTheDocument();
    expect(screen.getByTestId('order-changes').textContent).toContain('Added at the end of your unsaved order: Media.');
    await fireEvent.click(btn('Save'));
    await vi.waitFor(() => expect(put()).toHaveBeenCalledWith(['b2', 'z', 'a', 'b10', 'm']));
  });

  it('moved and moved back ("No changes", Undo still there), then a delete: Undo never brings the deleted one back', async () => {
    vi.mocked(api.deleteDashboard).mockResolvedValue({ layout: doc(d('z', 'Zeta', 0), d('a', 'alpha', 1), d('b10', 'Beta 10', 2)) });
    render(DashboardList);
    await tick();
    await fireEvent.click(btn('Move Zeta down'));
    await fireEvent.click(btn('Move Zeta up'));
    expect(screen.getByText('No changes')).toBeInTheDocument();
    expect(btn('Undo')).not.toBeDisabled();
    await fireEvent.click(row('Beta 2').getByRole('button', { name: 'Delete Beta 2' }));
    await confirmYes();
    await vi.waitFor(() => expect(rows()).toEqual(['z', 'a', 'b10']));
    await fireEvent.click(btn('Undo'));
    expect(rows()).toEqual(['a', 'z', 'b10']);
    await fireEvent.click(btn('Undo'));
    expect(rows()).toEqual(['z', 'a', 'b10']);
    expect(rows()).not.toContain('b2');
  });

  it('a no-op Sort by name, then a new dashboard: Undo keeps the new one', async () => {
    const sorted = [d('a', 'alpha', 0), d('b2', 'Beta 2', 1), d('b10', 'Beta 10', 2), d('z', 'Zeta', 3)];
    config.set(doc(...sorted) as Config);
    vi.mocked(api.createDashboard).mockResolvedValue({ id: 'm', revision: 1, layout: doc(...sorted, d('m', 'Media', 4)) });
    render(DashboardList);
    await tick();
    await fireEvent.click(btn('Sort by name'));
    expect(screen.getByText('No changes')).toBeInTheDocument();
    await fireEvent.click(screen.getByRole('button', { name: /new dashboard/i }));
    await tick();
    await fireEvent.input(screen.getByLabelText('Name'), { target: { value: 'Media' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Create' }));
    await vi.waitFor(() => expect(rows()).toEqual(['a', 'b2', 'b10', 'z', 'm']));
    await fireEvent.click(btn('Undo'));
    expect(rows()).toEqual(['a', 'b2', 'b10', 'z', 'm']);
  });

  it('a refused Save whose re-read fails says so, and never says to reload', async () => {
    put().mockRejectedValue(new Error('Order must list every dashboard exactly once (4 given, 5 stored). Reload and try again.'));
    vi.mocked(api.getConfig).mockRejectedValue(new Error('the server could not be reached'));
    render(DashboardList);
    await tick();
    await fireEvent.click(btn('Move Zeta down'));
    await fireEvent.click(btn('Save'));
    await vi.waitFor(() => expect(screen.getByRole('alert').textContent).toContain('could not be read again'));
    const text = screen.getByRole('alert').textContent ?? '';
    expect(text).not.toMatch(/reload/i);
    expect(text).toContain('Your order is kept: click Save again, or Discard.');
    expect(rows()).toEqual(['a', 'z', 'b10', 'b2']);
  });

  it('with nothing unsaved it follows a change made elsewhere', async () => {
    render(DashboardList);
    await tick();
    config.set(doc(d('b2', 'Beta 2', 0), d('z', 'Zeta', 1), d('a', 'alpha', 2), d('b10', 'Beta 10', 3)) as Config);
    await tick();
    expect(rows()).toEqual(['b2', 'z', 'a', 'b10']);
    expect(screen.getByText('No changes')).toBeInTheDocument();
  });

  it('the same dashboards reordered elsewhere while unsaved: the user\'s order stays (the last Save wins)', async () => {
    render(DashboardList);
    await tick();
    await fireEvent.click(btn('Move Zeta down'));
    config.set(doc(d('b2', 'Beta 2', 0), d('z', 'Zeta', 1), d('a', 'alpha', 2), d('b10', 'Beta 10', 3)) as Config);
    await tick();
    expect(rows()).toEqual(['a', 'z', 'b10', 'b2']);
    expect(screen.getByText('Unsaved changes')).toBeInTheDocument();
    expect(screen.queryByTestId('order-changes')).toBeNull();
  });

  it('with one dashboard there is nothing to order: no move buttons, no Save', async () => {
    config.set(doc(home()) as Config);
    render(DashboardList);
    await tick();
    expect(screen.queryByRole('button', { name: /^Move Home/ })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Save' })).toBeNull();
    expect(row('Home').getByRole('button', { name: 'Delete Home' })).toBeInTheDocument();
  });

  it('a failed config load shows the error and Retry, never "No dashboards yet"', async () => {
    const { configError } = await import('#lib/stores/config.ts');
    config.set(null);
    configError.set('the server could not be reached');
    render(DashboardList);
    await tick();
    expect(screen.getByRole('alert').textContent).toContain('the server could not be reached');
    expect(btn('Retry')).toBeInTheDocument();
    expect(screen.queryByText('No dashboards yet')).toBeNull();
    configError.set(null);
  });
});

// Duplicate a whole dashboard (owner's request after Task 36): the server copies the SAVED
// dashboard, names it by the copy rule and puts it right after the original.
describe('DashboardList: Duplicate a whole dashboard', () => {
  const d = (id: string, name: string, order: number): TreeDashboard => ({ adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
    id, name, path: `/${id}`, position: order, revision: 1, tabs: [{ id: `${id}-t`, name: 'Main', stopsStatusChecks: false, items: [] }]
  });
  const rows = () => [...document.querySelectorAll('[data-dashboard-row]')].map((r) => r.getAttribute('data-dashboard-row'));
  const dup = () => vi.mocked(api.duplicateDashboard);
  const lastToast = () => get(toast).at(-1);
  afterEach(async () => {
    const { pageUnsaved } = await import('#lib/stores/editSession.ts');
    pageUnsaved.set(false);
    toast.clear();
  });

  it('each row has Duplicate (the shared label and icon); the copy lands right after its original, outlined, and the toast names it, says its path and offers Open', async () => {
    config.set(doc(d('a', 'Alpha', 0), d('b', 'Beta', 1), d('c', 'Gamma', 2)) as Config);
    dup().mockResolvedValue({
      id: 'b2', name: 'Beta (Copy)', path: '/beta-copy', revision: 1,
      layout: doc(d('a', 'Alpha', 0), d('b', 'Beta', 1), { ...d('b2', 'Beta (Copy)', 2), path: '/beta-copy' }, d('c', 'Gamma', 3))
    });
    render(DashboardList);
    await tick();
    const btn = row('Beta').getByRole('button', { name: 'Duplicate Beta' });
    expect(btn).toHaveAttribute('title', 'Duplicate');
    await fireEvent.click(btn);
    await vi.waitFor(() => expect(api.duplicateDashboard).toHaveBeenCalledWith('b'));
    await vi.waitFor(() => expect(rows()).toEqual(['a', 'b', 'b2', 'c']));
    await vi.waitFor(() => expect(lastToast()?.message).toBe('Duplicated "Beta" as "Beta (Copy)", at /beta-copy.'));
    expect(lastToast()?.type).toBe('success');
    expect(lastToast()?.action?.label).toBe('Open');
    await vi.waitFor(() => expect(document.querySelector('[data-dashboard-row="b2"]')?.hasAttribute('data-copy-hit')).toBe(true));
    // Nothing about the order is unsaved: the copy's place is already stored.
    expect(screen.getByText('No changes')).toBeInTheDocument();
  });

  it('a copy of a copy shows the server\'s numbered name', async () => {
    config.set(doc(d('a', 'Alpha', 0), d('a1', 'Alpha (Copy)', 1)) as Config);
    dup().mockResolvedValue({
      id: 'a2', name: 'Alpha (Copy 2)', path: '/alpha-copy-2', revision: 1,
      layout: doc(d('a', 'Alpha', 0), d('a1', 'Alpha (Copy)', 1), d('a2', 'Alpha (Copy 2)', 2))
    });
    render(DashboardList);
    await tick();
    await fireEvent.click(row('Alpha (Copy)').getByRole('button', { name: 'Duplicate Alpha (Copy)' }));
    await vi.waitFor(() => expect(lastToast()?.message).toBe('Duplicated "Alpha (Copy)" as "Alpha (Copy 2)", at /alpha-copy-2.'));
  });

  it('with an unsaved order the copy joins it right after its original, and the order stays unsaved', async () => {
    config.set(doc(d('a', 'Alpha', 0), d('b', 'Beta', 1), d('c', 'Gamma', 2)) as Config);
    dup().mockResolvedValue({
      id: 'a2', name: 'Alpha (Copy)', path: '/alpha-copy', revision: 1,
      layout: doc(d('a', 'Alpha', 0), d('a2', 'Alpha (Copy)', 1), d('b', 'Beta', 2), d('c', 'Gamma', 3))
    });
    render(DashboardList);
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: 'Move Alpha to the bottom' }));
    expect(rows()).toEqual(['b', 'c', 'a']);
    await fireEvent.click(row('Alpha').getByRole('button', { name: 'Duplicate Alpha' }));
    await vi.waitFor(() => expect(rows()).toEqual(['b', 'c', 'a', 'a2']));
    expect(screen.getByText('Unsaved changes')).toBeInTheDocument();
    expect(screen.getByTestId('order-changes').textContent).toContain('Added right after its original in your unsaved order: Alpha (Copy).');
  });

  it('Undo after a Duplicate under an unsaved order keeps the copy right after its original', async () => {
    config.set(doc(d('a', 'Alpha', 0), d('b', 'Beta', 1), d('c', 'Gamma', 2)) as Config);
    dup().mockResolvedValue({
      id: 'a2', name: 'Alpha (Copy)', path: '/alpha-copy', revision: 1,
      layout: doc(d('a', 'Alpha', 0), d('a2', 'Alpha (Copy)', 1), d('b', 'Beta', 2), d('c', 'Gamma', 3))
    });
    render(DashboardList);
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: 'Move Alpha to the bottom' }));
    await fireEvent.click(row('Alpha').getByRole('button', { name: 'Duplicate Alpha' }));
    await vi.waitFor(() => expect(rows()).toEqual(['b', 'c', 'a', 'a2']));
    await fireEvent.click(screen.getByRole('button', { name: 'Undo' }));
    expect(rows()).toEqual(['a', 'a2', 'b', 'c']);
  });

  it('a Find that hides the new copy is cleared so the copy can be outlined', async () => {
    config.set(doc(d('a', 'Alpha', 0), d('b', 'Beta', 1)) as Config);
    render(DashboardList);
    await tick();
    await fireEvent.input(screen.getByRole('searchbox', { name: 'Search' }), { target: { value: 'Beta' } });
    expect(rows()).toEqual(['b']);
    // The server's copy name ("Bxx" here) doesn't match the Find text, so the new row is hidden by it.
    dup().mockResolvedValue({
      id: 'b2', name: 'Bxx', path: '/bxx', revision: 1,
      layout: doc(d('a', 'Alpha', 0), d('b', 'Beta', 1), d('b2', 'Bxx', 2))
    });
    await fireEvent.click(row('Beta').getByRole('button', { name: 'Duplicate Beta' }));
    await vi.waitFor(() => expect(document.querySelector('[data-dashboard-row="b2"]')?.hasAttribute('data-copy-hit')).toBe(true));
    expect((screen.getByRole('searchbox', { name: 'Search' }) as HTMLInputElement).value).toBe('');
  });

  it('a dashboard with unsaved changes in this browser can still be duplicated; the toast says the saved version was copied', async () => {
    const { begin } = await import('#lib/stores/editSession.ts');
    begin('v3d');
    dup().mockResolvedValue({
      id: 'v3e', name: 'Fancy (Copy)', path: '/fancy-copy', revision: 1,
      layout: doc(home(), showcase(), { ...showcase(), id: 'v3e', name: 'Fancy (Copy)', path: '/fancy-copy', adminOnly: false, revision: 1, position: 2 })
    });
    render(DashboardList);
    await tick();
    await fireEvent.click(row('Fancy').getByRole('button', { name: 'Duplicate Fancy' }));
    await vi.waitFor(() => expect(api.duplicateDashboard).toHaveBeenCalledWith('v3d'));
    await vi.waitFor(() => expect(lastToast()?.message).toContain("It copied the saved version: your unsaved changes aren't in the copy."));
  });

  it('a refusal is shown as it came (over a limit), and nothing is added', async () => {
    // The server's words (b4w B4: "Couldn't duplicate …", what is wrong and what to do), shown once, never led by more.
    const refused = 'Couldn\'t duplicate the dashboard "Fancy", nothing was changed: it has more than 200 tabs, the most one ' +
      'dashboard can have. To fix it: open "Fancy", click the pencil in the top bar, make that change and click Save; then ' +
      'duplicate it again.';
    dup().mockRejectedValue(api.withHttpStatus(new Error(refused), 409));
    render(DashboardList);
    await tick();
    await fireEvent.click(row('Fancy').getByRole('button', { name: 'Duplicate Fancy' }));
    await vi.waitFor(() => expect(lastToast()?.message).toBe(refused));
    expect(lastToast()?.type).toBe('error');
    expect(rows()).toEqual(['d1', 'v3d']);
  });

  it.each([
    ['refused for another reason: the same first words, then why', () => api.withHopsAnswer(api.withHttpStatus(new Error('The disk is full.'), 500)), "Couldn't duplicate the dashboard: The disk is full."],
    ['no answer came: the copy may be there, so the list is read again', () => new HopsUnreachableError(),
      "No clear answer came back from HOPS. HOPS couldn't tell whether the copy was made, so the dashboards are being reloaded to show what is there now."]
  ])('%s', async (_what, why, words) => {
    vi.mocked(api.getConfig).mockResolvedValue(cfg());
    dup().mockRejectedValue(why());
    render(DashboardList);
    await tick();
    await fireEvent.click(row('Fancy').getByRole('button', { name: 'Duplicate Fancy' }));
    await vi.waitFor(() => expect(lastToast()?.message).toBe(words));
    expect(lastToast()?.type).toBe('error');
    expect(rows()).toEqual(['d1', 'v3d']);
  });
});

// Task 93: an Admin only dashboard carries the small "Admin only" mark beside its name.
describe('DashboardList: the Admin only mark', () => {
  it('shows beside an Admin only dashboard only', async () => {
    config.set({ ...cfg(), dashboards: [{ ...home(), adminOnly: true }, showcase()] });
    render(DashboardList);
    await tick();
    const titles = [...document.querySelectorAll('.dashboard-item .row-title')] as HTMLElement[];
    const homeTitle = titles.find((t) => t.textContent?.includes('Home'))!;
    const fancyTitle = titles.find((t) => t.textContent?.includes('Fancy'))!;
    expect(homeTitle.querySelector('.badge')?.textContent).toBe('Admin only');
    expect(fancyTitle.querySelector('.badge')).toBeNull();
  });
});

// Task 123 (owner ruling): HOPS never opens itself in a new browser tab; a dashboard opens in the same tab.
describe('DashboardList: Open', () => {
  it('opens the dashboard in the same tab', () => {
    render(DashboardList);
    const open = screen.getByRole('link', { name: 'Open Home' });
    expect(open.getAttribute('href')).toBe('/home');
    expect(open.hasAttribute('target')).toBe(false);
    expect(screen.queryByRole('link', { name: /in a new tab/ })).toBeNull();
  });
});

// Task 129: Delete for the ticked rows (one request, all or none), worded as the editing selection
// bar's Delete, off with its reason while one of them has unsaved changes in this browser.
describe('DashboardList: delete the ticked dashboards', () => {
  const d = (id: string, name: string, order: number): TreeDashboard => ({ adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
    id, name, path: `/${id}`, position: order, revision: order + 3, tabs: [{ id: `${id}-t`, name: 'Main', stopsStatusChecks: false, items: [] }]
  });
  const FOUR = () => [d('z', 'Zeta', 0), d('a', 'alpha', 1), d('b10', 'Beta 10', 2), d('b2', 'Beta 2', 3)];
  const rows = () => [...document.querySelectorAll('[data-dashboard-row]')].map((r) => r.getAttribute('data-dashboard-row'));
  const btn = (name: string) => screen.getByRole('button', { name }) as HTMLButtonElement;
  const bulk = () => document.querySelector<HTMLButtonElement>('[data-delete-ticked]');
  const tickRow = (name: string) => fireEvent.click(screen.getByRole('checkbox', { name }));
  const lastToast = (type: string) => get(toast).filter((t) => t.type === type).at(-1)?.message;

  beforeEach(() => {
    config.set(doc(...FOUR()) as Config);
  });
  afterEach(async () => {
    const { pageUnsaved } = await import('#lib/stores/editSession.ts');
    pageUnsaved.set(false);
    toast.clear();
    closeConfirmModal(false);
  });

  it('shows only with rows ticked: "Delete" for one, "Delete N dashboards" for several, in the red Delete look', async () => {
    render(DashboardList);
    await tick();
    expect(bulk()).toBeNull();
    await tickRow('Beta 10');
    expect(bulk()!.textContent?.trim()).toBe('Delete');
    await tickRow('Zeta');
    await tickRow('alpha');
    expect(bulk()!.textContent?.trim()).toBe('Delete 3 dashboards');
    expect(bulk()).toHaveClass('btn-danger');
    expect(bulk()).toHaveAttribute('data-icon', 'mdi:trash-can');
    expect(bulk()).not.toHaveAttribute('aria-disabled');
  });

  it('the confirm names them, says what goes with them and that it can\'t be undone; Delete sends ONE request with each revision', async () => {
    vi.mocked(api.deleteDashboards).mockResolvedValue({ layout: doc(d('z', 'Zeta', 0), d('b2', 'Beta 2', 3)) });
    render(DashboardList);
    await tick();
    await tickRow('Beta 10');
    await tickRow('alpha');
    await fireEvent.click(btn('Delete 2 dashboards'));
    await vi.waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
    const ask = get(confirmModalState).options!;
    expect(ask.title).toBe('Delete these 2 dashboards?');
    expect(ask.message).toBe('"alpha", "Beta 10". All their tabs, folders and tiles go with them. This can\'t be undone.');
    expect(ask.confirmText).toBe('Delete 2 dashboards');
    closeConfirmModal(true);
    await vi.waitFor(() => expect(api.deleteDashboards).toHaveBeenCalledWith([{ id: 'a', revision: 4 }, { id: 'b10', revision: 5 }]));
    expect(api.deleteDashboards).toHaveBeenCalledTimes(1);
    expect(api.deleteDashboard).not.toHaveBeenCalled();
    await vi.waitFor(() => expect(rows()).toEqual(['z', 'b2']));
    expect(lastToast('success')).toBe('Deleted 2 dashboards');
    // The ticks cleared (the button went with them).
    expect(bulk()).toBeNull();
    expect(screen.getByText('0 ticked')).toBeInTheDocument();
  });

  it('many: up to five names, then "and N more"', async () => {
    const many = Array.from({ length: 8 }, (_, i) => d(`m${i}`, `Dash ${i}`, i));
    config.set(doc(...many) as Config);
    render(DashboardList);
    await tick();
    await fireEvent.click(screen.getByRole('checkbox', { name: /tick all/i }));
    await fireEvent.click(btn('Delete 8 dashboards'));
    await vi.waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
    expect(get(confirmModalState).options!.message).toBe(
      '"Dash 0", "Dash 1", "Dash 2", "Dash 3", "Dash 4" and 3 more. All their tabs, folders and tiles go with them. This can\'t be undone.' +
        ' That\'s every dashboard: HOPS will show "No dashboards yet" until you create or import one.'
    );
  });

  it('one ticked: the single Delete\'s own question, and the single request', async () => {
    vi.mocked(api.deleteDashboard).mockResolvedValue({ layout: doc(d('z', 'Zeta', 0), d('b10', 'Beta 10', 2), d('b2', 'Beta 2', 3)) });
    render(DashboardList);
    await tick();
    await tickRow('alpha');
    await fireEvent.click(bulk()!);
    await vi.waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
    expect(get(confirmModalState).options!.title).toBe('Delete "alpha"?');
    expect(get(confirmModalState).options!.message).toBe("All its tabs, folders and tiles go with it. This can't be undone.");
    closeConfirmModal(true);
    await vi.waitFor(() => expect(api.deleteDashboard).toHaveBeenCalledWith('a', 4));
    expect(api.deleteDashboards).not.toHaveBeenCalled();
  });

  it('cancelling sends nothing and keeps the ticks', async () => {
    render(DashboardList);
    await tick();
    await tickRow('Zeta');
    await tickRow('alpha');
    await fireEvent.click(btn('Delete 2 dashboards'));
    await vi.waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
    closeConfirmModal(false);
    await tick();
    expect(api.deleteDashboards).not.toHaveBeenCalled();
    expect(bulk()!.textContent?.trim()).toBe('Delete 2 dashboards');
  });

  it('off, with its reason, while a ticked one has unsaved changes in this browser; a click says why and asks nothing', async () => {
    const { setOtherTabsEditing } = await import('#lib/stores/editSession.ts');
    setOtherTabsEditing(() => new Set(['a']));
    onTestFinished(() => setOtherTabsEditing(null));
    render(DashboardList);
    await tick();
    await tickRow('Zeta');
    await tickRow('alpha');
    const reason = 'Can\'t delete: "alpha" is being edited in another tab or window of this browser. Save or discard any changes there and leave edit mode there (click the pencil in the top bar), then delete the dashboards. Or untick it.';
    expect(bulk()).toHaveAttribute('aria-disabled', 'true');
    expect(bulk()).toHaveAttribute('title', reason);
    expect(bulk()).toHaveAccessibleDescription(reason);
    await fireEvent.click(bulk()!);
    await tick();
    expect(get(confirmModalState).isOpen).toBe(false);
    expect(lastToast('info')).toBe(reason);
    expect(api.deleteDashboards).not.toHaveBeenCalled();
    // Unticking it turns the button back on.
    await tickRow('alpha');
    expect(bulk()).not.toHaveAttribute('aria-disabled');
  });

  it('a refusal deletes nothing: every row stays, the ticks stay, and the reason is shown', async () => {
    vi.mocked(api.deleteDashboards).mockRejectedValue(api.withHopsAnswer(api.withHttpStatus(new Error('Nothing was deleted: one of those dashboards is no longer on HOPS. Reload the page.'), 404)));
    render(DashboardList);
    await tick();
    await tickRow('Zeta');
    await tickRow('alpha');
    await fireEvent.click(btn('Delete 2 dashboards'));
    await confirmYes();
    await vi.waitFor(() => expect(lastToast('error')).toBe('Nothing was deleted: one of those dashboards is no longer on HOPS. Reload the page.'));
    expect(rows()).toEqual(['z', 'a', 'b10', 'b2']);
    expect(bulk()!.textContent?.trim()).toBe('Delete 2 dashboards');
  });

  it('a 409 says none were deleted and raises the conflict banner', async () => {
    vi.mocked(api.deleteDashboards).mockRejectedValue(new api.ConflictError('a', 9));
    render(DashboardList);
    await tick();
    await tickRow('Zeta');
    await tickRow('alpha');
    await fireEvent.click(btn('Delete 2 dashboards'));
    await confirmYes();
    await vi.waitFor(() => expect(get(saveConflict)).toEqual({ dashboardId: 'a' }));
    expect(lastToast('error')).toBe('Not deleted — changed somewhere else. None of them were deleted.');
    expect(rows()).toEqual(['z', 'a', 'b10', 'b2']);
  });

  it('no clear answer (a network failure): never "none were deleted"; it says it isn\'t known and reads the list again', async () => {
    vi.mocked(api.deleteDashboards).mockRejectedValue(new TypeError('Failed to fetch'));
    vi.mocked(api.getConfig).mockResolvedValue(doc(d('z', 'Zeta', 0), d('b2', 'Beta 2', 3)) as never);
    render(DashboardList);
    await tick();
    await tickRow('alpha');
    await tickRow('Beta 10');
    await fireEvent.click(btn('Delete 2 dashboards'));
    await confirmYes();
    await vi.waitFor(() => expect(lastToast('error')).toBe(
      "No clear answer came back from HOPS. HOPS couldn't tell whether the 2 dashboards were deleted, so the dashboards are being reloaded to show what is there now."
    ));
    expect(get(toast).some((t) => /None of them were deleted/.test(t.message))).toBe(false);
    // The list then shows what is really there (here: they were deleted).
    await vi.waitFor(() => expect(rows()).toEqual(['z', 'b2']));
  });

  it('a proxy\'s 502 is an unknown outcome too', async () => {
    vi.mocked(api.deleteDashboards).mockRejectedValue(api.withHttpStatus(new Error('Bad gateway'), 502));
    vi.mocked(api.getConfig).mockResolvedValue(doc(...FOUR()) as never);
    render(DashboardList);
    await tick();
    await tickRow('alpha');
    await tickRow('Beta 10');
    await fireEvent.click(btn('Delete 2 dashboards'));
    await confirmYes();
    await vi.waitFor(() => expect(lastToast('error')).toMatch(/^An error came from between this browser and HOPS, not from HOPS itself\. HOPS couldn't tell whether the 2 dashboards were deleted/));
  });

  it('ticked dashboards hidden by the search: the question says so (several, and one)', async () => {
    render(DashboardList);
    await tick();
    await tickRow('alpha');
    await tickRow('Zeta');
    await fireEvent.input(screen.getByPlaceholderText('Dashboard name…'), { target: { value: 'Beta' } });
    await tick();
    await tickRow('Beta 2');
    await fireEvent.click(btn('Delete 3 dashboards'));
    await vi.waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
    expect(get(confirmModalState).options!.message).toBe(
      '"Zeta", "alpha", "Beta 2". Including 2 not shown by your search. All their tabs, folders and tiles go with them. This can\'t be undone.'
    );
    closeConfirmModal(false);
    await tick();
    await tickRow('Beta 2'); // untick: only alpha and Zeta (both hidden) stay ticked
    await fireEvent.click(btn('Delete 2 dashboards'));
    await vi.waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
    expect(get(confirmModalState).options!.message).toMatch(/^"Zeta", "alpha"\. Neither is shown by your search\./);
  });

  it('one ticked and hidden by the search: "It isn\'t shown by your search."', async () => {
    render(DashboardList);
    await tick();
    await tickRow('alpha');
    await fireEvent.input(screen.getByPlaceholderText('Dashboard name…'), { target: { value: 'Beta' } });
    await tick();
    await fireEvent.click(bulk()!);
    await vi.waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
    expect(get(confirmModalState).options!.message).toBe("It isn't shown by your search. All its tabs, folders and tiles go with it. This can't be undone.");
  });

  it('every dashboard ticked: the question says so, and what HOPS then shows', async () => {
    render(DashboardList);
    await tick();
    await fireEvent.click(screen.getByRole('checkbox', { name: /tick all/i }));
    await fireEvent.click(btn('Delete 4 dashboards'));
    await vi.waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
    expect(get(confirmModalState).options!.message).toMatch(
      /This can't be undone\. That's every dashboard: HOPS will show "No dashboards yet" until you create or import one\.$/
    );
  });

  it('Deleting… shows while the request runs, not while the question is open', async () => {
    let finish: (v: unknown) => void = () => {};
    vi.mocked(api.deleteDashboards).mockImplementation(() => new Promise((r) => { finish = r; }) as never);
    render(DashboardList);
    await tick();
    await tickRow('Zeta');
    await tickRow('alpha');
    await fireEvent.click(btn('Delete 2 dashboards'));
    await vi.waitFor(() => expect(get(confirmModalState).isOpen).toBe(true));
    expect(bulk()!.textContent?.trim()).toBe('Delete 2 dashboards');
    closeConfirmModal(true);
    await vi.waitFor(() => expect(bulk()!.textContent?.trim()).toBe('Deleting…'));
    expect(bulk()).toBeDisabled();
    finish({ layout: doc(d('b10', 'Beta 10', 2), d('b2', 'Beta 2', 3)) });
    await vi.waitFor(() => expect(rows()).toEqual(['b10', 'b2']));
  });

  it.each([
    ['refused', () => api.withHopsAnswer(api.withHttpStatus(new Error('The disk is full.'), 500))],
    ['signed out', () => api.withHopsAnswer(api.withHttpStatus(new Error('Sign in first.'), 401))],
    ['no answer', () => new HopsUnreachableError()],
    ['done', null]
  ])('left and opened again while HOPS is at it: the rows and the button still show it, until it ends (%s)', async (_how, why) => {
    let yes!: (v: unknown) => void, no!: (e: unknown) => void;
    vi.mocked(api.deleteDashboards).mockImplementation(() => new Promise((y, n) => { yes = y; no = n; }) as never);
    vi.mocked(api.getConfig).mockResolvedValue(doc(...FOUR()) as never);
    const del = (name: string) => screen.getByRole('button', { name: `Delete ${name}` });
    const first = render(DashboardList);
    await tick();
    await tickRow('Zeta');
    await tickRow('alpha');
    await fireEvent.click(btn('Delete 2 dashboards'));
    await confirmYes();
    await vi.waitFor(() => expect(api.deleteDashboards).toHaveBeenCalled());
    first.unmount();
    render(DashboardList);
    await tick();
    try {
      for (const name of ['Zeta', 'alpha']) expect(del(name)).toHaveAttribute('aria-busy', 'true');
      expect(del('Beta 2')).toBeDisabled();
      expect(del('Beta 2')).not.toHaveAttribute('aria-busy', 'true');
      await tickRow('Beta 2');
      expect(bulk()!.textContent?.trim()).toBe('Deleting…');
      expect(bulk()).toBeDisabled();
    } finally {
      if (why) no(why());
      else yes({ layout: doc(d('b10', 'Beta 10', 2), d('b2', 'Beta 2', 3)) });
    }
    await vi.waitFor(() => expect(del('Beta 2')).toBeEnabled());
    expect(bulk()).toBeEnabled();
    expect(rows()).toEqual(why ? ['z', 'a', 'b10', 'b2'] : ['b10', 'b2']);
    expect(document.querySelector('[data-dashboard-row] [aria-busy="true"]')).toBeNull();
    expect(api.deleteDashboards).toHaveBeenCalledTimes(1);
  });

  it('the off state follows an edit that starts after the ticks (no click needed to see it)', async () => {
    const { begin } = await import('#lib/stores/editSession.ts');
    render(DashboardList);
    await tick();
    await tickRow('Zeta');
    await tickRow('alpha');
    expect(bulk()).not.toHaveAttribute('aria-disabled');
    begin('a');
    await tick();
    expect(bulk()).toHaveAttribute('aria-disabled', 'true');
    expect(bulk()!.getAttribute('title')).toMatch(/^Can't delete: "alpha" is being edited in another tab or window of this browser/);
  });

  it('with an unsaved order: the deleted ones leave it, the rest of it stays unsaved, and the page says which', async () => {
    vi.mocked(api.deleteDashboards).mockResolvedValue({ layout: doc(d('z', 'Zeta', 0), d('b10', 'Beta 10', 2)) });
    render(DashboardList);
    await tick();
    await fireEvent.click(btn('Move Beta 10 to the top'));
    expect(rows()).toEqual(['b10', 'z', 'a', 'b2']);
    await tickRow('alpha');
    await tickRow('Beta 2');
    await fireEvent.click(btn('Delete 2 dashboards'));
    await confirmYes();
    await vi.waitFor(() => expect(rows()).toEqual(['b10', 'z']));
    expect(screen.getByText('Unsaved changes')).toBeInTheDocument();
    expect(screen.getByTestId('order-changes').textContent).toContain('Deleted, so taken out of your unsaved order: alpha, Beta 2.');
    expect(api.reorderDashboards).not.toHaveBeenCalled();
  });
});

// Task 147: a row's Tab order button opens THE Tab order dialog over the list (no page), whose
// Save saves that dashboard's tab order straight away. A one-tab dashboard's button is off, saying why.
describe('DashboardList: Tab order is a dialog over the list', () => {
  const two = (): TreeDashboard => ({ adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
    id: 'd2', name: 'Two tabs', path: '/two', position: 0, revision: 3, 
    tabs: [{ id: 'a', name: 'Alpha', stopsStatusChecks: false, items: [] }, { id: 'b', name: 'Beta', stopsStatusChecks: false, items: [] }]
  });
  const dashRow = (name: string) => within(screen.getByText(name).closest('[data-dashboard-row]') as HTMLElement);
  beforeEach(() => {
    config.set(doc(two(), { ...home(), position: 1 }) as Config);
  });
  afterEach(async () => {
    const { pageUnsaved } = await import('#lib/stores/editSession.ts');
    pageUnsaved.set(false);
    toast.clear();
  });

  it('opens the dialog (never a link to a page); its Save saves only the tab order and closes it', async () => {
    vi.mocked(api.saveDashboard).mockResolvedValue({ revision: 4, layout: doc({ ...two(), revision: 4, tabs: [...two().tabs].reverse() }) } as never);
    const ok = vi.spyOn(toast, 'success');
    render(DashboardList);
    await tick();
    expect(screen.queryByRole('link', { name: 'Tab order for Two tabs' })).toBeNull();
    await fireEvent.click(dashRow('Two tabs').getByRole('button', { name: 'Tab order for Two tabs' }));
    const dlg = within(await screen.findByRole('dialog', { name: 'Tab order: Two tabs' }));
    await fireEvent.click(dlg.getByRole('button', { name: 'Move Alpha down' }));
    await fireEvent.click(dlg.getByRole('button', { name: 'Save' }));
    await vi.waitFor(() => expect(ok).toHaveBeenCalledWith('Saved the tab order'));
    const [id, sent, rev] = vi.mocked(api.saveDashboard).mock.calls[0];
    expect(id).toBe('d2');
    expect(rev).toBe(3);
    expect(sent).toEqual({ ...two(), tabs: [two().tabs[1], two().tabs[0]] });
    await vi.waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  });

  it("a one-tab dashboard's button is off with the reason, and a click says it", async () => {
    const info = vi.spyOn(toast, 'info');
    render(DashboardList);
    await tick();
    const b = dashRow('Home').getByRole('button', { name: 'Tab order for Home' });
    expect(b.getAttribute('aria-disabled')).toBe('true');
    expect(b.getAttribute('title')).toBe('This dashboard has only one tab, so there is nothing to reorder.');
    // The reason is announced too (title alone is not reliably read): as the ticked Delete's.
    expect(document.getElementById(b.getAttribute('aria-describedby')!)!.textContent).toBe('This dashboard has only one tab, so there is nothing to reorder.');
    await fireEvent.click(b);
    expect(info).toHaveBeenCalledWith('This dashboard has only one tab, so there is nothing to reorder.');
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(dashRow('Two tabs').getByRole('button', { name: 'Tab order for Two tabs' }).getAttribute('aria-disabled')).toBeNull();
  });

  it("the list's unsaved order keeps its leave guard while the dialog opens and closes", async () => {
    const { pageUnsaved } = await import('#lib/stores/editSession.ts');
    render(DashboardList);
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: 'Move Two tabs down' }));
    expect(get(pageUnsaved)).toBe(true);
    await fireEvent.click(dashRow('Two tabs').getByRole('button', { name: 'Tab order for Two tabs' }));
    const dlg = within(await screen.findByRole('dialog', { name: 'Tab order: Two tabs' }));
    await fireEvent.click(dlg.getByRole('button', { name: 'Move Alpha down' }));
    expect(get(pageUnsaved)).toBe(true);
    await fireEvent.click(dlg.getByRole('button', { name: 'Close' }));
    await vi.waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(get(pageUnsaved)).toBe(true);
    expect(api.saveDashboard).not.toHaveBeenCalled();
  });
});

// The list's leave guard (OrderList on a page: pageGuard on). These are the old Tab order page's
// leave-guard cases (Task 147 made Tab order a dialog, which never joins the guard), adapted to the
// one page list left: the dashboard order. The leave prompt's Save is the list's Save (reorderDashboards).
describe('DashboardList: leaving with an unsaved dashboard order', () => {
  const d = (id: string, name: string, order: number): TreeDashboard => ({ adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
    id, name, path: `/${id}`, position: order, revision: 1, tabs: [{ id: `${id}-t`, name: 'Main', stopsStatusChecks: false, items: [] }]
  });
  const FOUR = () => [d('z', 'Zeta', 0), d('a', 'alpha', 1), d('b10', 'Beta 10', 2), d('b2', 'Beta 2', 3)];
  const rows = () => [...document.querySelectorAll('[data-dashboard-row]')].map((r) => r.getAttribute('data-dashboard-row'));
  const btn = (name: string) => screen.getByRole('button', { name }) as HTMLButtonElement;
  const put = () => vi.mocked(api.reorderDashboards);
  const ask = vi.mocked(confirmChoice);
  const navTo = (path: string, extra: object = {}) => {
    const cancel = vi.fn();
    guardNavigation({ willUnload: false, to: { url: new URL(`http://hops.test${path}`) }, cancel, type: 'link', ...extra }, async (h) => { await nav.goto(h); });
    return cancel;
  };
  /** An unsaved edit session on Zeta. */
  const dirtyEdit = () => {
    startSession('z');
    apply('rename', (x) => ({ ...x, name: 'Renamed' }));
  };
  /** Render the list and make the order unsaved (Zeta one down). */
  async function unsavedOrder() {
    const r = render(DashboardList);
    await tick();
    await fireEvent.click(btn('Move Zeta down'));
    expect(rows()).toEqual(['a', 'z', 'b10', 'b2']);
    return r;
  }

  beforeEach(() => {
    config.set(doc(...FOUR()) as Config);
    nav.goto.mockClear();
    nav.after.length = 0;
    ask.mockReset();
    vi.mocked(api.getConfig).mockResolvedValue(doc(...FOUR()) as never);
  });
  afterEach(() => {
    pageUnsaved.set(false);
    toast.clear();
  });

  it('lets a navigation go with nothing unsaved', async () => {
    render(DashboardList);
    await tick();
    expect(navTo('/settings').mock.calls.length).toBe(0);
    expect(ask).not.toHaveBeenCalled();
  });

  it('an unsaved order is flagged to the shared leave guard, and cleared when it is discarded or the page closes', async () => {
    const { unmount } = await unsavedOrder();
    await vi.waitFor(() => expect(get(pageUnsaved)).toBe(true));
    await fireEvent.click(btn('Discard'));
    await vi.waitFor(() => expect(get(pageUnsaved)).toBe(false));
    await fireEvent.click(btn('Move Zeta down'));
    await vi.waitFor(() => expect(get(pageUnsaved)).toBe(true));
    unmount();
    expect(get(pageUnsaved)).toBe(false);
  });

  it('asks first; Stay keeps the page and the order', async () => {
    ask.mockResolvedValue('cancel');
    await unsavedOrder();
    expect(navTo('/settings').mock.calls.length).toBe(1);
    await vi.waitFor(() => expect(ask).toHaveBeenCalledTimes(1));
    // The list has a Save of its own, so the prompt offers Save / Discard / Stay.
    expect(ask.mock.calls[0][0]).toMatchObject({ title: 'Unsaved changes', confirmText: 'Save', alternateText: 'Discard', cancelText: 'Stay' });
    expect(ask.mock.calls[0][0].message).toContain('unsaved changes');
    await Promise.resolve();
    expect(nav.goto).not.toHaveBeenCalled();
    expect(rows()[0]).toBe('a');
    expect(get(pageUnsaved)).toBe(true);
  });

  it('Discard goes on to where the user was going, without asking again', async () => {
    ask.mockResolvedValue('alternate');
    await unsavedOrder();
    navTo('/settings/global?x=1');
    await vi.waitFor(() => expect(nav.goto).toHaveBeenCalledWith('/settings/global?x=1'));
    expect(navTo('/settings').mock.calls.length).toBe(0);
    expect(put()).not.toHaveBeenCalled();
  });

  it('with the list AND an edit session unsaved, one dialog asks once; Stay keeps both', async () => {
    ask.mockResolvedValue('cancel');
    await unsavedOrder();
    dirtyEdit();
    expect(get(dirty)).toBe(true);
    navTo('/settings');
    await vi.waitFor(() => expect(ask).toHaveBeenCalledTimes(1));
    await Promise.resolve();
    expect(ask).toHaveBeenCalledTimes(1);
    expect(get(dirty)).toBe(true);
    expect(get(pageUnsaved)).toBe(true);
    expect(rows()[0]).toBe('a');
  });

  it('with both unsaved, Discard discards both and goes on', async () => {
    ask.mockResolvedValue('alternate');
    await unsavedOrder();
    dirtyEdit();
    navTo('/settings');
    await vi.waitFor(() => expect(nav.goto).toHaveBeenCalledWith('/settings'));
    expect(ask).toHaveBeenCalledTimes(1);
    expect(get(dirty)).toBe(false);
    expect(get(pageUnsaved)).toBe(false);
  });

  it('Discard with only the list unsaved keeps a clean edit session open', async () => {
    ask.mockResolvedValue('alternate');
    await unsavedOrder();
    startSession('z');
    navTo('/settings');
    await vi.waitFor(() => expect(nav.goto).toHaveBeenCalledWith('/settings'));
    expect(get(session)?.dashboardId).toBe('z');
  });

  it('a navigation that leaves the page open puts the guard back on the order still unsaved', async () => {
    ask.mockResolvedValue('alternate');
    await unsavedOrder();
    navTo('/settings/dashboards?x=1');
    await vi.waitFor(() => expect(nav.goto).toHaveBeenCalledTimes(1));
    await vi.waitFor(() => expect(get(pageUnsaved)).toBe(false));
    nav.after.forEach((fn) => fn());
    expect(get(pageUnsaved)).toBe(true);
    ask.mockClear();
    ask.mockResolvedValue('cancel');
    expect(navTo('/settings').mock.calls.length).toBe(1);
    await vi.waitFor(() => expect(ask).toHaveBeenCalledTimes(1));
    expect(rows()[0]).toBe('a');
  });

  it("Save in the leave prompt is the list's Save (the dashboard order), then goes on", async () => {
    ask.mockResolvedValue('confirm');
    put().mockResolvedValue({ layout: doc(d('a', 'alpha', 0), d('z', 'Zeta', 1), d('b10', 'Beta 10', 2), d('b2', 'Beta 2', 3)) } as never);
    await unsavedOrder();
    navTo('/settings');
    await vi.waitFor(() => expect(nav.goto).toHaveBeenCalledWith('/settings'));
    expect(put()).toHaveBeenCalledTimes(1);
    expect(put()).toHaveBeenCalledWith(['a', 'z', 'b10', 'b2']);
    expect(api.saveDashboard).not.toHaveBeenCalled();
    expect(get(pageUnsaved)).toBe(false);
  });

  it('a Save in the leave prompt that fails stays here, with the order kept and the reason shown', async () => {
    ask.mockResolvedValue('confirm');
    put().mockRejectedValue(new Error('Network down'));
    await unsavedOrder();
    navTo('/settings');
    await vi.waitFor(() => expect(screen.getByRole('alert').textContent).toContain('Not saved: Network down'));
    expect(nav.goto).not.toHaveBeenCalled();
    expect(rows()[0]).toBe('a');
    expect(get(pageUnsaved)).toBe(true);
  });

  it("closing the list after the next page registered its Save leaves that page's Save in place", async () => {
    const { unmount } = render(DashboardList);
    await tick();
    const next = vi.fn(async () => true);
    const disposeNext = setPageSave(next); // the incoming page, created before this one is destroyed
    unmount();
    pageUnsaved.set(true); // the incoming page has unsaved changes
    ask.mockResolvedValue('confirm');
    navTo('/settings');
    await vi.waitFor(() => expect(nav.goto).toHaveBeenCalledWith('/settings'));
    expect(ask.mock.calls[0][0]).toMatchObject({ confirmText: 'Save', alternateText: 'Discard' });
    expect(next).toHaveBeenCalledTimes(1);
    expect(put()).not.toHaveBeenCalled();
    disposeNext();
  });

  it('a navigation that leaves a clean list open sets nothing', async () => {
    render(DashboardList);
    await tick();
    nav.after.forEach((fn) => fn());
    expect(get(pageUnsaved)).toBe(false);
  });

  it("going back to the edit session's own dashboard still asks while the order is unsaved", async () => {
    ask.mockResolvedValue(false as never);
    await unsavedOrder();
    dirtyEdit();
    const cancel = vi.fn();
    guardNavigation({ willUnload: false, to: { url: new URL('http://hops.test/z') }, cancel }, async (h) => { await nav.goto(h); }, 'z');
    expect(cancel).toHaveBeenCalled();
    await vi.waitFor(() => expect(ask).toHaveBeenCalledTimes(1));
  });

  it('a page unload is held back while the order is unsaved', async () => {
    render(DashboardList);
    await tick();
    const e = new Event('beforeunload', { cancelable: true });
    guardUnload(e as BeforeUnloadEvent);
    expect(e.defaultPrevented).toBe(false);
    await fireEvent.click(btn('Move Zeta down'));
    const e2 = new Event('beforeunload', { cancelable: true });
    guardUnload(e2 as BeforeUnloadEvent);
    expect(e2.defaultPrevented).toBe(true);
  });
});
