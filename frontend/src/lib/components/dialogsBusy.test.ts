// Task 9.35 (A35-2, seen 4 times in the whole-code check): no dialog can be closed while its own request is on its way.
// Cancel is off, and Cancel, the ×, Escape and a click outside do nothing until the request has ended: closing never
// stopped it, so a Cancel that closed the dialog was a lie. The model is Edit dashboard (DashboardEditModal).
//
// Every dialog of HOPS is in one of the 2 lists below: HELD (its request is started here, and every way to close it is
// tried) or NOT_HELD (with why). A new dialog in neither list fails the first test.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import { createRawSnippet, type Component } from 'svelte';
import { globSync, readFileSync } from 'node:fs';
import { join } from 'node:path';

vi.mock('#lib/utils/api.ts', async () => {
  const f = await import('../../test/pictureListFixture');
  const actual = await vi.importActual<typeof import('#lib/utils/api.ts')>('#lib/utils/api.ts');
  return {
    ...actual,
    // The requests held here: each test gives its own answer (pending()).
    transferNodes: vi.fn(), saveDashboard: vi.fn(), importConfig: vi.fn(), exportConfig: vi.fn(), uploadPicture: vi.fn(),
    addPictureFromAddress: vi.fn(), deletePicture: vi.fn(), login: vi.fn(),
    // What the dialogs read as they open.
    previewImport: vi.fn(async () => ({
      preview: true, kind: 'A HOPS 3.2.0 export', dashboards: [{ index: 0, name: 'Garage', path: '/garage', tabs: 1, clash: null }]
    })),
    previewIconFromAddress: vi.fn(async () => ({ dataUrl: 'data:image/png;base64,iVBORw0KGgo=' })),
    getConfig: vi.fn(async () => { throw new Error('offline in tests'); }),
    getDashboardSettings: vi.fn(async () => ({
      overrides: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null },
      effective: { statusChecksEnabled: true, statusCheckIntervalMinutes: 5, statusCheckTimeoutSeconds: 10, editIdleTimeoutMinutes: 15, animatedFolderBackgrounds: false },
      revision: 5
    })),
    listSettings: vi.fn(async () => ({ settings: [] })),
    getDiscoveryCategories: vi.fn(async () => (await import('../../test/discoveryCategoryFixture')).categoryList()),
    getPictureList: vi.fn(async (kind: string) => f.pictureList([f.pictureRow('yours:1', 'Alpha', kind === 'icon' ? {} : { entry: { ref: 'yours:1', name: 'Alpha', address: '/pictures/1.jpg' } })])),
    getPictureUsage: vi.fn(async () => f.pictureUsage())
  };
});
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
vi.mock('#lib/stores/confirmModal.ts', async () => ({
  ...(await vi.importActual<object>('#lib/stores/confirmModal.ts')), confirm: vi.fn(async () => true)
}));

import * as api from '#lib/utils/api.ts';
import { home, other, resetEditor, setLayout, startSession, tile } from './editor/editorTestKit';
import MoveCopyDialog from './editor/MoveCopyDialog.svelte';
import DashboardEditModal from './editor/DashboardEditModal.svelte';
import TabOrderDialog from './admin/TabOrderDialog.svelte';
import ImportModal from './admin/ImportModal.svelte';
import ExportModal from './admin/ExportModal.svelte';
import EntryEditModal from './admin/EntryEditModal.svelte';
import ReportRowActions from './admin/ReportRowActions.svelte';
import DetectorEditModal from './admin/DetectorEditModal.svelte';
import EditPictureDialog from './admin/EditPictureDialog.svelte';
import CategoryEditDialog from './admin/CategoryEditDialog.svelte';
import CategoryDeleteDialog from './admin/CategoryDeleteDialog.svelte';
import CategoryManagerDialog from './admin/CategoryManagerDialog.svelte';
import InUseDeleteDialog from './admin/InUseDeleteDialog.svelte';
import PromoteDialog from './admin/PromoteDialog.svelte';
import BackgroundConfigModal from './admin/BackgroundConfigModal.svelte';
import IconEditModal from './admin/IconEditModal.svelte';
import IconPickerModal from './admin/IconPickerModal.svelte';
import ForcedPasswordModal from './admin/ForcedPasswordModal.svelte';
import LoginDialog from './LoginDialog.svelte';

/** The dialog's close, as whoever opened it hears it. */
const onClose = vi.fn();
/** Ends the request a test started, as a failure (so the dialog stays, and can then be closed). */
let end: () => void = () => {};
const pending = () => new Promise<never>((_, reject) => { end = () => reject(new Error('stopped by the test')); });
const waiting = (fn: unknown) => vi.mocked(fn as () => unknown).mockImplementation(pending);
const show = (c: unknown, props: Record<string, unknown>) => render(c as Component<Record<string, unknown>>, { props });

const button = (name: string | RegExp) => screen.getByRole('button', { name });
const press = async (name: string | RegExp) => fireEvent.click(await screen.findByRole('button', { name }));
async function chooseFile(files = [new File(['{}'], 'a.png', { type: 'image/png' })]) {
  const input = document.querySelector('input[type="file"]') as HTMLInputElement;
  Object.defineProperty(input, 'files', { value: files, configurable: true });
  await fireEvent.change(input);
}
const categories = (extra: Record<string, unknown> = {}) => ({
  kind: 'icon', categories: [{ id: 'pets', name: 'Pets', entry: { ref: '' } }], takenNames: ['Pets'], counts: new Map(), noun: { one: 'icon', many: 'icons' },
  loaded: true, loadFailed: false, builtIns: [], create: vi.fn(pending), reload: vi.fn(async () => {}), save: vi.fn(), ondelete: vi.fn(),
  onclose: onClose, loadError: '', onretry: vi.fn(), ...extra
});
const place = { label: 'Tab "Main" on Home', usage: { kind: 'tab', name: 'Main', path: '', key: 'tab:t1' } };
const colour = { kind: 'colour', color: '#112233' };
const pictures = { kind: 'picture', picture: 'yours:1' };

interface Held {
  file: string;
  /** What is on its way. */
  what: string;
  /** Opens the dialog and starts its request. */
  start: () => Promise<unknown>;
  /** The dialog has no Cancel (the × closes it). */
  noCancel?: true;
  /** The request belongs to whoever opened it (its `busy`): there is nothing to end here. */
  told?: true;
}

const HELD: Held[] = [
  { file: 'editor/MoveCopyDialog', what: 'a move to another dashboard', start: async () => {
    setLayout([home(), other()]);
    startSession();
    waiting(api.transferNodes);
    show(MoveCopyDialog, { ids: ['a'], onClose });
    await fireEvent.keyDown(screen.getByRole('treeitem', { name: /^Other/ }), { key: 'ArrowRight' });
    await fireEvent.click(document.getElementById('mc-t:o:ot')!);
    await press(/^Move$/);
  } },
  { file: 'editor/DashboardEditModal', what: 'its save (Settings › Dashboards)', start: async () => {
    waiting(api.saveDashboard);
    show(DashboardEditModal, { dashboardId: 'd1', saveTo: 'server', onClose });
    await fireEvent.input(await screen.findByLabelText('Dashboard name'), { target: { value: 'New name' } });
    await press('Save');
    await waitFor(() => expect(api.saveDashboard).toHaveBeenCalled());
  } },
  { file: 'editor/DashboardEditModal', what: 'a background uploading in its Background section', start: async () => {
    waiting(api.uploadPicture);
    startSession();
    show(DashboardEditModal, { dashboardId: 'd1', background: pictures, initialSection: 'background', onClose });
    await screen.findByRole('button', { name: 'Edit Alpha' });
    await chooseFile();
  } },
  { file: 'admin/TabOrderDialog', what: 'its save (Settings › Dashboards)', noCancel: true, start: async () => {
    waiting(api.saveDashboard);
    show(TabOrderDialog, { dashboardId: 'd1', saveTo: 'server', onClose });
    await press('Move Main down');
    await press('Save');
  } },
  { file: 'admin/ImportModal', what: 'the import', start: async () => {
    waiting(api.importConfig);
    show(ImportModal, { onClose });
    await chooseFile([new File(['{}'], 'conf.json', { type: 'application/json' })]);
    await screen.findByTestId('import-rows');
    await fireEvent.click(screen.getByTestId('import-confirm'));
  } },
  { file: 'admin/ExportModal', what: 'an export of every dashboard', noCancel: true, start: async () => {
    waiting(api.exportConfig);
    show(ExportModal, { onClose });
    await press(/^Export all/);
  } },
  { file: 'admin/ExportModal', what: 'an export of one dashboard', noCancel: true, start: async () => {
    waiting(api.exportConfig);
    show(ExportModal, { onClose });
    await press('Export Home');
  } },
  { file: 'admin/EntryEditModal', what: "the save of whoever opened it (a report's row, a Discovery row)", told: true, start: async () => {
    show(EntryEditModal, { entry: tile('a'), forRow: true, busy: 'save', onSave: vi.fn(), onCancel: onClose });
  } },
  { file: 'admin/ReportRowActions', what: "its tile dialog's save", start: async () => {
    waiting(api.saveDashboard);
    show(ReportRowActions, { tile: { id: 'a', name: 'A', dashboardId: 'd1', dashboardName: 'Home', dashboardPath: '/home', tabId: 't1', tabName: 'Main', folderIds: [], folderNames: [] } });
    await press('Edit…');
    await fireEvent.input(await screen.findByLabelText('Name *'), { target: { value: 'New name' } });
    await press('Save');
    await waitFor(() => expect(api.saveDashboard).toHaveBeenCalled());
  } },
  { file: 'admin/ReportRowActions', what: "its tile dialog's Delete", start: async () => {
    waiting(api.saveDashboard);
    show(ReportRowActions, { tile: { id: 'a', name: 'A', dashboardId: 'd1', dashboardName: 'Home', dashboardPath: '/home', tabId: 't1', tabName: 'Main', folderIds: [], folderNames: [] } });
    await press('Edit…');
    await fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Delete' }));
    await waitFor(() => expect(api.saveDashboard).toHaveBeenCalled());
  } },
  { file: 'admin/DetectorEditModal', what: 'its save', start: async () => {
    show(DetectorEditModal, {
      detector: null, seed: { name: 'My app', category: '', ports: [8080], rules: { 'body-contains': ['my-app-page'] }, confidence: 'high' },
      onSave: vi.fn(pending), onCancel: onClose
    });
    await press('Create');
  } },
  { file: 'admin/EditPictureDialog', what: 'its save', start: async () => {
    show(EditPictureDialog, {
      id: 'pic', noun: 'icon', name: 'Plex', category: 'uploads', categories: [{ id: 'uploads', name: 'Uploads' }], firstIds: ['uploads'], facts: '',
      preview: createRawSnippet(() => ({ render: () => '<span>pic</span>' })), save: vi.fn(pending), onclose: onClose
    });
    await fireEvent.input(screen.getByLabelText('Name'), { target: { value: 'New name' } });
    await press('Save');
  } },
  { file: 'admin/CategoryEditDialog', what: 'its save', start: async () => {
    show(CategoryEditDialog, { category: { id: 'pets', name: 'Pets', entry: { ref: '' } }, takenNames: ['Pets'], kind: 'icon', save: vi.fn(pending), reload: vi.fn(), onclose: onClose });
    await fireEvent.input(screen.getByLabelText('Name'), { target: { value: 'New name' } });
    await press('Save');
  } },
  { file: 'admin/CategoryDeleteDialog', what: 'the delete', start: async () => {
    const { component } = show(CategoryDeleteDialog, {
      categories: [{ id: 'pets', name: 'Pets' }, { id: 'uploads', name: 'Uploads' }], noun: { one: 'icon', many: 'icons' }, kind: 'icon category',
      defaultTarget: 'uploads', deleteCategory: vi.fn(pending), reload: vi.fn()
    });
    await (component as unknown as { remove: (c: unknown, n: number) => Promise<void> }).remove({ id: 'pets', name: 'Pets' }, 3);
    await press('Move icons and delete');
  } },
  { file: 'admin/CategoryManagerDialog', what: 'a category being added', noCancel: true, start: async () => {
    show(CategoryManagerDialog, categories());
    await fireEvent.input(screen.getByLabelText('New category name'), { target: { value: 'New name' } });
    await press('Add category');
  } },
  { file: 'admin/CategoryManagerDialog', what: 'a category being deleted', noCancel: true, told: true, start: async () => {
    show(CategoryManagerDialog, categories({ busy: true }));
  } },
  { file: 'admin/InUseDeleteDialog', what: 'the delete', told: true, start: async () => {
    show(InUseDeleteDialog, { id: 'in-use', title: 'Delete "Pic"?', places: [place], afterText: 'they show no icon.', busy: true, oncancel: onClose, ondelete: vi.fn() });
  } },
  { file: 'admin/PromoteDialog', what: 'the tiles being added', told: true, start: async () => {
    show(PromoteDialog, { count: 3, categories: [], busy: true, onSubmit: vi.fn(), onCancel: onClose });
  } },
  { file: 'admin/BackgroundConfigModal', what: 'the save of whoever opened it (Settings › Backgrounds)', told: true, start: async () => {
    show(BackgroundConfigModal, { level: 'tab', runtime: {}, background: colour, busy: true, onSave: vi.fn(), onCancel: onClose });
  } },
  { file: 'admin/BackgroundConfigModal', what: 'a background uploading', start: async () => {
    waiting(api.uploadPicture);
    show(BackgroundConfigModal, { level: 'tab', runtime: {}, background: pictures, onSave: vi.fn(), onCancel: onClose });
    await screen.findByRole('button', { name: 'Edit Alpha' });
    await chooseFile();
  } },
  { file: 'admin/IconEditModal', what: 'an icon uploading', start: async () => {
    waiting(api.uploadPicture);
    show(IconEditModal, { icon: '', onIconChange: vi.fn(), onIconUrlChange: vi.fn(), onIconBgColorChange: vi.fn(), onSave: vi.fn(), onClose });
    await chooseFile();
  } },
  { file: 'admin/IconPickerModal', what: 'an icon uploading', noCancel: true, start: async () => {
    waiting(api.uploadPicture);
    show(IconPickerModal, { onSelect: vi.fn(), onCancel: onClose });
    await screen.findByRole('button', { name: 'Edit Alpha' });
    await chooseFile();
  } },
  { file: 'admin/IconPickerModal', what: 'an icon being deleted', noCancel: true, start: async () => {
    waiting(api.deletePicture);
    show(IconPickerModal, { onSelect: vi.fn(), onCancel: onClose });
    await press('Delete Alpha');
    await waitFor(() => expect(api.deletePicture).toHaveBeenCalled());
  } },
  { file: 'admin/IconPickerModal', what: 'an icon being added from an address', noCancel: true, start: async () => {
    waiting(api.addPictureFromAddress);
    show(IconPickerModal, { onSelect: vi.fn(), onCancel: onClose });
    await screen.findByRole('button', { name: 'Edit Alpha' });
    await press('From address');
    await fireEvent.input(screen.getByPlaceholderText('https://example.com/logo.png'), { target: { value: 'https://example.com/logo.png' } });
    await press('Preview');
    await press('Add and use');
  } },
  { file: 'LoginDialog', what: 'the sign-in', start: async () => {
    waiting(api.login);
    show(LoginDialog, { onSuccess: vi.fn(), onCancel: onClose });
    await fireEvent.input(screen.getByLabelText('Password'), { target: { value: 'made-up' } });
    await press('Sign in');
  } },
  // Never closed before a new password is set, so while the change is on its way neither.
  { file: 'admin/ForcedPasswordModal', what: 'the first password change', noCancel: true, told: true, start: async () => {
    show(ForcedPasswordModal, { onClose });
  } }
];

/** Dialogs with nothing to hold, or held by a test of their own. */
const NOT_HELD: Record<string, string> = {
  'lib/components/AboutModal': 'only reads: Check now asks GitHub for the newest version, and nothing changes',
  'lib/components/ConfirmModal': 'a question: it closes as it is answered, before anything is sent',
  'lib/components/Entry': "a note's whole text: no request",
  'lib/components/HelpModal': 'no request',
  'lib/components/IframeModal': 'an outside page in its own window: no request of HOPS',
  'lib/components/PartyTime': 'no request',
  'lib/components/PopupModal': 'an outside page in its own window: no request of HOPS',
  'lib/components/ScriptRunPopup': "shows a script's run: a run has no time limit, closing never claims to stop it (Stop does), and the tile shows it again",
  'lib/components/SearchModal': 'no request',
  'lib/components/admin/QRCodeModal': 'no request',
  'lib/components/admin/RestoreBackupDialog': 'closes as Restore is clicked: the page shows the restore',
  'lib/components/admin/TabEditModal': 'its Save changes the draft: no request (its icon and background dialogs are held)',
  'lib/components/admin/ThemePickerModal': 'the theme is kept in this browser: no request',
  'lib/components/editor/FolderEditModal': 'its Save changes the draft: no request (its icon and background dialogs are held)',
  'routes/settings/discovery/detectors/+page': 'Compare: held, tested in detectors.test.ts'
};

/** Every way to close the open dialog: Cancel (when it has one), the ×, Escape and a click outside. */
async function tryToClose(d: Held) {
  const dialog = screen.getByRole('dialog');
  if (!d.noCancel) button('Cancel').click();
  within(dialog).queryByRole('button', { name: 'Close' })?.click();
  await fireEvent.keyDown(dialog, { key: 'Escape' });
  await fireEvent.click(document.querySelector('.modal-backdrop')!);
}

beforeEach(() => {
  vi.clearAllMocks();
  resetEditor();
  setLayout([home(), other()]);
  end = () => {};
});
afterEach(async () => {
  end();
  await Promise.resolve();
  resetEditor();
});

describe('a dialog while its own request is on its way (A35-2)', () => {
  it('every dialog of HOPS is held, or is said here to have nothing to hold', () => {
    const src = join(process.cwd(), 'src');
    const dialogs = globSync('**/*.svelte', { cwd: src })
      .filter((f) => /<Modal\b|^\s*role="dialog"/m.test(readFileSync(join(src, f), 'utf8')))
      .map((f) => f.replace(/\.svelte$/, ''))
      .filter((f) => f !== 'lib/components/shared/Modal')
      .sort();
    expect(dialogs.length).toBeGreaterThan(30);
    const held = HELD.map((d) => `lib/components/${d.file}`).filter((f) => !f.endsWith('ReportRowActions'));
    expect([...new Set([...held, ...Object.keys(NOT_HELD)])].sort()).toEqual(dialogs);
  });

  it.each(HELD.map((d) => [d.file, d.what, d] as const))('%s: %s: it cannot be closed', async (_file, _what, d) => {
    await d.start();
    await tryToClose(d);
    expect(onClose).not.toHaveBeenCalled();
    expect(screen.getByRole('dialog')).toBeInTheDocument();
    if (!d.noCancel) expect(button('Cancel')).toBeDisabled();
    if (d.told) return;
    // The request has ended (here: failed): the dialog can be closed again.
    end();
    if (!d.noCancel) await waitFor(() => expect(button('Cancel')).toBeEnabled());
    await waitFor(async () => {
      within(screen.getByRole('dialog')).getByRole('button', { name: 'Close' }).click();
      await Promise.resolve();
      expect(onClose.mock.calls.length > 0 || !screen.queryByRole('dialog')).toBe(true);
    });
  });
});
