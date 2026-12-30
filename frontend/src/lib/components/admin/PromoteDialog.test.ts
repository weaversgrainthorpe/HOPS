import { describe, it, expect, beforeEach, afterEach, vi, onTestFinished } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
// Iconify draws nothing in jsdom: a stub shows every Icon drawn, so a chip that draws one for an empty
// icon is caught (Task 87 fix round 1).
vi.mock('@iconify/svelte', async () => ({ default: (await import('../../../test/mocks/IconStub.svelte')).default }));
import PromoteDialog from './PromoteDialog.svelte';
import { config } from '#lib/stores/config.ts';
import type { TreeDashboard, TreeItem } from '#lib/types/layout.ts';

/** A folder; `onTab` gives it its open box (a folder inside a folder has no placement). */
const folder = (id: string, name: string, children: TreeItem[] = [], onTab = false): TreeItem =>
  ({ kind: 'folder', id, name, folder: { open: true, contentSize: 'medium', items: children, showTitle: true, stopsStatusChecks: false }, ...(onTab ? { placement: { x: 0, y: 0, w: 16, h: 12 } } : {}), size: 'medium' }) as TreeItem;

// Home: tab Main > folder Media > folder Deep (depth 2). Showcase: a free tab.
const home: TreeDashboard = { adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
  id: 'd1', name: 'Home', path: '/home', position: 0, revision: 3, 
  tabs: [{ id: 't1', name: 'Main', stopsStatusChecks: false, items: [folder('f1', 'Media', [folder('f2', 'Deep')], true)] }]
};
const showcase: TreeDashboard = { adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
  id: 's1', name: 'Showcase', path: '/showcase', position: 1, revision: 2, 
  tabs: [{ id: 'st', name: 'Free', stopsStatusChecks: false, items: [] }]
};
const categories = [
  { ref: 'media', label: 'Media', icon: { ref: 'mdi:play' }, count: 2 },
  { ref: 'network', label: 'Network', icon: { ref: 'mdi:lan' }, count: 1 }
];

const onSubmit = vi.fn();
const onCancel = vi.fn();
const item = (name: RegExp) => screen.getByRole('treeitem', { name });
const expand = (name: RegExp) => fireEvent.keyDown(item(name), { key: 'ArrowRight' });
const promote = () => screen.getByRole('button', { name: /^Add$/ });

beforeEach(() => {
  onSubmit.mockReset();
  onCancel.mockReset();
  config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [home, showcase] });
});
afterEach(() => config.set(null));

describe('PromoteDialog: targets from the v3 tree', () => {
  it('an existing folder two levels deep is a target; every tile goes there', async () => {
    render(PromoteDialog, { count: 3, categories, busy: false, onSubmit, onCancel });
    expect(promote()).toBeDisabled();
    await expand(/^Home/);
    await expand(/^Main/);
    await expand(/^Media/);
    await fireEvent.click(item(/^Deep/));
    expect(screen.getByText(/All 3 tiles go into the folder/)).toHaveTextContent('Deep');
    await fireEvent.click(promote());
    expect(onSubmit).toHaveBeenCalledWith({ dashboardId: 'd1', tabId: 't1', folderId: 'f2' });
  });

  it('a tab gets one folder per category (on any dashboard, the Showcase included)', async () => {
    render(PromoteDialog, { count: 3, categories, busy: false, onSubmit, onCancel });
    await expand(/^Showcase/);
    await fireEvent.click(item(/^Free/));
    expect(screen.getByText(/Each category becomes a folder/)).toBeInTheDocument();
    for (const c of ['Media', 'Network']) expect(screen.getAllByText(c).length).toBeGreaterThan(0);
    await fireEvent.click(promote());
    expect(onSubmit).toHaveBeenCalledWith({ dashboardId: 's1', tabId: 'st' });
  });

  it('a category with no icon (Task 87) shows its chip with no picture, as its folder will have none', async () => {
    const withBare = [...categories, { ref: 'yours:2', label: 'Bare', icon: undefined, count: 1 }];
    render(PromoteDialog, { count: 4, categories: withBare, busy: false, onSubmit, onCancel });
    await expand(/^Showcase/);
    await fireEvent.click(item(/^Free/));
    const chip = screen.getByText('Bare').closest('.chip') as HTMLElement;
    expect(chip).toBeTruthy();
    expect(chip.querySelector('img')).toBeNull();
    expect(chip.querySelector('[data-icon-stub]')).toBeNull();
    // The chips with an icon do draw it (the stub shows it).
    const media = screen.getAllByText('Media').map((e) => e.closest('.chip')).find(Boolean) as HTMLElement;
    expect(media.querySelector('[data-icon-stub]')?.getAttribute('data-icon-stub')).toBe('mdi:play');
    expect(chip.textContent).toContain('1');
  });

  it('dashboards themselves are not targets (pick a tab or folder)', async () => {
    render(PromoteDialog, { count: 1, categories, busy: false, onSubmit, onCancel });
    expect(item(/^Home/)).toHaveAttribute('aria-disabled', 'true');
  });

  it('a new tab on an existing dashboard', async () => {
    render(PromoteDialog, { count: 1, categories, busy: false, onSubmit, onCancel });
    await fireEvent.click(screen.getByLabelText('A new tab on an existing dashboard'));
    await fireEvent.click(document.getElementById('promote-dash-d:s1')!); // the shared tree, dashboards only
    expect(promote()).toBeDisabled();
    await fireEvent.input(screen.getByLabelText('New tab name'), { target: { value: 'Found' } });
    await fireEvent.click(promote());
    expect(onSubmit).toHaveBeenCalledWith({ dashboardId: 's1', newTab: { name: 'Found' } });
  });

  it('a new dashboard needs a name; its one tab is Home, as any new dashboard (owner 2026-11-23)', async () => {
    render(PromoteDialog, { count: 1, categories, busy: false, onSubmit, onCancel });
    await fireEvent.click(screen.getByLabelText('A new dashboard'));
    expect(screen.queryByLabelText('New tab name')).toBeNull();
    expect(screen.getByTestId('promote-home-tab')).toHaveTextContent('one tab, Home');
    expect(promote()).toBeDisabled();
    await fireEvent.input(screen.getByLabelText('New dashboard name'), { target: { value: 'Lab' } });
    await fireEvent.click(promote());
    // The one new-dashboard rule: the address is made from the name and sent with it.
    expect(onSubmit).toHaveBeenCalledWith({ newDashboard: { name: 'Lab', path: '/lab' }, newTab: { name: 'Home' } });
  });

  it('a new tab on an existing dashboard still asks for its name', async () => {
    render(PromoteDialog, { count: 1, categories, busy: false, onSubmit, onCancel });
    await fireEvent.click(screen.getByLabelText('A new tab on an existing dashboard'));
    expect(screen.getByLabelText('New tab name')).toBeInTheDocument();
  });

  it('a chosen folder that disappears (refresh) is dropped and said so', async () => {
    render(PromoteDialog, { count: 1, categories, busy: false, onSubmit, onCancel });
    await expand(/^Home/);
    await expand(/^Main/);
    await fireEvent.click(item(/^Media/));
    config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...home, tabs: [{ ...home.tabs[0], items: [] }] }, showcase] });
    await vi.waitFor(() => expect(screen.getByText('That destination no longer exists. Choose another.')).toBeInTheDocument());
    expect(promote()).toBeDisabled();
  });

  it('Cancel sends nothing', async () => {
    render(PromoteDialog, { count: 1, categories, busy: false, onSubmit, onCancel });
    await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(onCancel).toHaveBeenCalled();
    expect(onSubmit).not.toHaveBeenCalled();
  });
});

describe('PromoteDialog: refused while the target dashboard is being edited (audit #4)', () => {
  afterEach(async () => (await import('#lib/stores/editSession.ts')).resetEditSessionForTests());

  it('an open edit session on the target: refused with the reason, nothing submitted', async () => {
    const { setOtherTabsEditing } = await import('#lib/stores/editSession.ts');
    setOtherTabsEditing(() => new Set(['s1']));
    onTestFinished(() => setOtherTabsEditing(null));
    render(PromoteDialog, { count: 1, categories, busy: false, onSubmit, onCancel });
    await expand(/^Showcase/);
    await fireEvent.click(item(/^Free/));
    await fireEvent.click(promote());
    expect(onSubmit).not.toHaveBeenCalled();
    expect(screen.getByRole('alert')).toHaveTextContent(
      'Not added: "Showcase" is being edited in another tab or window of this browser. Save or discard any changes there and leave edit mode there (click the pencil in the top bar), then add the tiles.'
    );
  });

  it('a parked draft on the target: refused, saying its changes are kept; another dashboard and a new one still go', async () => {
    const { begin, apply, park } = await import('#lib/stores/editSession.ts');
    begin('s1');
    apply('Change', (d) => ({ ...d, name: 'Unsaved' }));
    expect(park()).toBe(true);
    render(PromoteDialog, { count: 1, categories, busy: false, onSubmit, onCancel });
    await fireEvent.click(screen.getByLabelText('A new tab on an existing dashboard'));
    await fireEvent.click(document.getElementById('promote-dash-d:s1')!); // the shared tree, dashboards only
    await fireEvent.input(screen.getByLabelText('New tab name'), { target: { value: 'Found' } });
    await fireEvent.click(promote());
    expect(onSubmit).not.toHaveBeenCalled();
    expect(screen.getByRole('alert')).toHaveTextContent(
      'Not added: you still have unsaved changes to "Showcase", kept from before you were signed out. Open "Showcase" and click the pencil in the top bar to save them, or click Discard at the top of this page (close any open dialog first), then add the tiles.'
    );
    await fireEvent.click(document.getElementById('promote-dash-d:d1')!); // the shared tree, dashboards only
    await fireEvent.click(promote());
    expect(onSubmit).toHaveBeenCalledWith({ dashboardId: 'd1', newTab: { name: 'Found' } });
  });
});
