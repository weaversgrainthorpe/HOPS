// R3.4 review B3: an icon picked in the tile, folder or tab dialog reaches the draft's icons list only when that
// dialog is saved (as its background's pictures do); the icon editor's own Save, and the dialog's Cancel, leave the
// draft as it was.
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';

const api = vi.hoisted(() => ({ getPictureList: vi.fn(), getPictureUsage: vi.fn() }));
vi.mock('#lib/utils/api.ts', async () => ({ ...(await vi.importActual<object>('#lib/utils/api.ts')), ...api }));
vi.mock('#lib/stores/editSession.ts', async () => ({
  ...(await vi.importActual<object>('#lib/stores/editSession.ts')),
  addPictureEntry: vi.fn()
}));
const names = vi.hoisted(() => ({ load: vi.fn() }));
vi.mock('#lib/icons/iconNames.ts', () => ({ loadIconNames: names.load }));

import * as editSession from '#lib/stores/editSession.ts';
import { editMode } from '#lib/stores/editMode.ts';
import FolderEditModal from './FolderEditModal.svelte';
import TabEditModal from '../admin/TabEditModal.svelte';
import EntryEditModal from '../admin/EntryEditModal.svelte';
import type { FolderItem } from '#lib/types/layout.ts';
import type { TileItem } from '#lib/types/index.ts';
import { narrowRows, pictureList, pictureRow, pictureUsage } from '../../../test/pictureListFixture';

const alpha = pictureRow('yours:1', 'Alpha');
const addEntry = vi.mocked(editSession.addPictureEntry);
const folder: FolderItem = {
  kind: 'folder', id: 'f1', name: 'Media', icon: 'mdi:home', size: 'medium', placement: { x: 0, y: 0, w: 12, h: 8 },
  folder: { open: true, contentSize: 'medium', items: [], showTitle: true, stopsStatusChecks: false, minimisedIcon: 'own' }
} as FolderItem;
const tile = { id: 't1', name: 'Router', link: { url: 'http://router.lan/', statusCheck: false }, icon: 'mdi:home', size: 'medium' } as TileItem;

const dialogs = [
  ['tile', () => render(EntryEditModal, { entry: tile, onSave: vi.fn(), onCancel: vi.fn() })],
  ['folder', () => render(FolderEditModal, { folder, onSave: vi.fn(), onCancel: vi.fn() })],
  ['tab', () => render(TabEditModal, { tabName: 'Media', tabIcon: 'mdi:home', onSave: vi.fn(), onCancel: vi.fn() })]
] as const;

beforeEach(() => {
  editMode.set(true);
  addEntry.mockReset();
  api.getPictureList.mockReset();
  api.getPictureList.mockImplementation(async (_kind: string, ask = {}) => pictureList(narrowRows([structuredClone(alpha)], ask)));
  api.getPictureUsage.mockResolvedValue(pictureUsage());
  names.load.mockResolvedValue({ suggest: [], known: new Set(['mdi:home']) });
});

async function pickAlpha() {
  await fireEvent.click(screen.getByRole('button', { name: /Edit icon/ }));
  const dlg = await screen.findByRole('dialog', { name: 'Edit icon' });
  await fireEvent.click(within(dlg).getByRole('button', { name: /Browse/ }));
  await fireEvent.click(await screen.findByRole('button', { name: 'Choose Alpha' }));
  await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Choose an icon' })).toBeNull());
  await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
  await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Edit icon' })).toBeNull());
}

describe('an icon pick reaches the draft only when its dialog is saved', () => {
  for (const [what, open] of dialogs) {
    it(`the ${what} dialog: the icon editor's Save adds nothing; the dialog's Save adds the picked entry`, async () => {
      const r = open();
      await pickAlpha();
      expect(addEntry).not.toHaveBeenCalled();
      await fireEvent.click(screen.getAllByRole('button', { name: /^Save/ }).at(-1)!);
      await waitFor(() => expect(addEntry).toHaveBeenCalledWith('icons', alpha.entry));
      expect(r.component).toBeTruthy();
    });
    it(`the ${what} dialog: Cancel after a pick adds nothing`, async () => {
      open();
      await pickAlpha();
      await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
      expect(addEntry).not.toHaveBeenCalled();
    });
  }
});
