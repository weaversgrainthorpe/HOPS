import { describe, it, expect, beforeEach, vi } from 'vitest';
import { READ_FORMAT } from '#lib/generated/wire.ts';
import { render, screen, waitFor, fireEvent, within } from '@testing-library/svelte';

// An icon picked in Edit icon and deleted there again, while the field holds another: the page's own icon, which the
// lookup found, is what Save then leaves. Its note says so in both places an address is looked up (R25-1).
import { setPage } from '../../test/mocks/app/page.svelte';
setPage({ url: new URL('http://localhost/add?url=https%3A%2F%2Fexample.lan%2F&title=Example'), params: {}, route: { id: '/add' } });
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), afterNavigate: () => {}, beforeNavigate: () => {} }));
vi.mock('#lib/utils/api.ts', async () => ({
  ...(await vi.importActual<object>('#lib/utils/api.ts')),
  getConfig: vi.fn(),
  lookupAddress: vi.fn(),
  getPictureList: vi.fn(),
  getPictureUsage: vi.fn(),
  deletePicture: vi.fn()
}));

import * as api from '#lib/utils/api.ts';
import { config, configLoading, resetPartialLoadingForTests, configError, layoutStale } from '#lib/stores/config.ts';
import { isAuthenticated, authChecked, mustChangePassword } from '#lib/stores/auth.ts';
import { editMode } from '#lib/stores/editMode.ts';
import type { Config, TileItem } from '#lib/types/index.ts';
import EntryEditModal from '#lib/components/admin/EntryEditModal.svelte';
import { narrowRows, pictureList, pictureRow, pictureUsage } from '../../test/pictureListFixture';
import AddPage from './+page.svelte';

const whole = (): Config =>
  ({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ id: 'a', name: 'Home', path: '/home', position: 0, adminOnly: false, revision: 3, tabs: [{ id: 't', name: 'Main', stopsStatusChecks: false, items: [] }] }] }) as unknown as Config;
let rows = [pictureRow('yours:1', 'Alpha'), pictureRow('yours:2', 'Beta')];

beforeEach(() => {
  rows = [pictureRow('yours:1', 'Alpha'), pictureRow('yours:2', 'Beta')];
  vi.mocked(api.getConfig).mockResolvedValue(whole());
  vi.mocked(api.lookupAddress).mockResolvedValue({ host: 'example.lan', reached: true, name: 'Example', nameSource: 'title', iconUrl: 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUg==', iconSource: 'page' });
  vi.mocked(api.getPictureList).mockImplementation(async (_kind, ask = {}) => pictureList(narrowRows(rows, ask)));
  vi.mocked(api.getPictureUsage).mockResolvedValue(pictureUsage({ 'yours:1': [{ kind: 'tile', id: 't1', name: 'Plex', dashboard: 'Home', dashboardId: 'a', tab: 'Main' }] }));
  vi.mocked(api.deletePicture).mockResolvedValue({ message: 'Deleted "Alpha".', changed: 1 } as never);
  resetPartialLoadingForTests();
  configError.set(null);
  layoutStale.set(false);
  mustChangePassword.set(false);
  config.set(whole());
  configLoading.set(false);
  isAuthenticated.set(true);
  authChecked.set(true);
  editMode.set(true);
});

const summary = () => screen.getByTestId('icon-summary-text').textContent;
async function editIcon() {
  await fireEvent.click(screen.getByRole('button', { name: /Edit icon/ }));
  return screen.findByRole('dialog', { name: 'Edit icon' });
}
async function pick(edit: HTMLElement, name: string) {
  await fireEvent.click(within(edit).getByRole('button', { name: /Browse/ }));
  await fireEvent.click(await screen.findByRole('button', { name: `Choose ${name}` }));
}

describe("an icon deleted where the page's own was found", () => {
  it.each([
    ['Add to HOPS', async () => { render(AddPage); }],
    ['the tile dialog', async () => {
      render(EntryEditModal, { entry: { id: '', name: '', link: { url: '', statusCheck: false }, icon: '', size: 'medium' } as unknown as TileItem, onSave: vi.fn(), onCancel: vi.fn() });
      const address = screen.getByLabelText('Address *');
      await fireEvent.input(address, { target: { value: 'https://example.lan/' } });
      await fireEvent.blur(address);
    }]
  ])('%s: the note in Edit icon says the page\'s own icon takes its place', async (_where, open) => {
    await open();
    await waitFor(() => expect(summary()).toContain("The page's own icon"));
    let edit = await editIcon();
    await pick(edit, 'Beta');
    await fireEvent.click(within(edit).getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(summary()).toContain('Beta'));
    edit = await editIcon();
    await pick(edit, 'Alpha');
    await fireEvent.click(within(edit).getByRole('button', { name: /Browse/ }));
    await fireEvent.click(await screen.findByRole('button', { name: 'Delete Alpha' }));
    rows = rows.slice(1);
    await fireEvent.click(within(await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ })).getByRole('button', { name: 'Delete anyway' }));
    expect((await screen.findByTestId('icon-deleted-notice')).textContent).toBe(
      'The icon "Alpha" was deleted from your icons, so this now gets the page\'s own icon. Choose another icon if you want one.'
    );
    await fireEvent.click(within(screen.getByRole('dialog', { name: 'Choose an icon' })).getAllByRole('button', { name: 'Close' })[0]);
    await fireEvent.click(within(edit).getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(summary()).toContain("The page's own icon"));
  });
});
