// The one colour block (audit #13): the tile, folder and tab dialogs show the same controls in the
// same order (colour, background opacity, text colour, text opacity, icon opacity), leaving out only
// what a level truly lacks, and the same No icon button where the item shows an icon.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, fireEvent, within } from '@testing-library/svelte';
import FolderEditModal from './FolderEditModal.svelte';
import TabEditModal from '../admin/TabEditModal.svelte';
import EntryEditModal from '../admin/EntryEditModal.svelte';
import { editMode } from '#lib/stores/editMode.ts';
import type { FolderItem } from '#lib/types/layout.ts';
import type { TileItem } from '#lib/types/index.ts';

beforeEach(() => editMode.set(true));
afterEach(() => editMode.set(false));

const folder = (extra: Omit<Partial<FolderItem>, 'folder'> & { folder?: Partial<FolderItem['folder']> } = {}): FolderItem => ({
  kind: 'folder', id: 'f1', name: 'Media', size: 'medium',
  placement: { x: 0, y: 0, w: 12, h: 8 }, ...extra, folder: { open: true, contentSize: 'medium', items: [], showTitle: true, stopsStatusChecks: false, ...extra.folder }
});
const tile = (extra: Partial<TileItem> = {}): TileItem => ({
  id: 'e1', name: 'Plex', link: { url: 'https://plex.lan', statusCheck: false }, icon: 'mdi:plex', size: 'medium', ...extra
} as TileItem);

const block = () => document.querySelector('[data-colour-block]') as HTMLElement;
/** The block's controls, in order: the slider labels and the Text colour legend. */
const controls = () =>
  Array.from(block().querySelectorAll('label[for], legend')).map((l) => l.textContent?.trim().replace(/\s+\d+%$/, '') ?? '');
const slider = (name: RegExp) => within(block()).getByRole('slider', { name });
const setSlider = (name: RegExp, v: number) => fireEvent.input(slider(name), { target: { value: String(v) } });

describe('the same colour block in the tile, folder and tab dialogs', () => {
  it('the tile dialog: colour, background, text colour, text and icon opacity', () => {
    render(EntryEditModal, { entry: tile(), onSave: vi.fn(), onCancel: vi.fn() });
    expect(within(block()).getByRole('heading', { name: 'Colour' })).toBeTruthy();
    for (const n of [/^Background opacity/, /^Text opacity/, /^Icon opacity/]) expect(slider(n)).toBeTruthy();
    expect(within(block()).getByText('Text colour')).toBeTruthy();
  });

  it('the folder dialog: the same controls in the same order as the tile dialog', () => {
    render(EntryEditModal, { entry: tile(), onSave: vi.fn(), onCancel: vi.fn() });
    const tileOrder = controls();
    document.body.innerHTML = '';
    render(FolderEditModal, { folder: folder({ icon: 'mdi:movie' }), onSave: vi.fn(), onCancel: vi.fn() });
    expect(controls()).toEqual(tileOrder);
  });

  it('the tab dialog: the same controls in the same order', () => {
    render(EntryEditModal, { entry: tile(), onSave: vi.fn(), onCancel: vi.fn() });
    const tileOrder = controls();
    document.body.innerHTML = '';
    render(TabEditModal, { tabName: 'Media', tabIcon: 'mdi:movie', onSave: vi.fn(), onCancel: vi.fn() });
    expect(controls()).toEqual(tileOrder);
  });

  it('a folder or tab with no icon of its own shows no Icon opacity and no No icon (it shows none)', () => {
    render(FolderEditModal, { folder: folder(), onSave: vi.fn(), onCancel: vi.fn() });
    expect(within(block()).queryByRole('slider', { name: /^Icon opacity/ })).toBeNull();
    expect(screen.queryByRole('button', { name: 'No icon' })).toBeNull();
    document.body.innerHTML = '';
    render(TabEditModal, { tabName: 'Media', onSave: vi.fn(), onCancel: vi.fn() });
    expect(within(block()).queryByRole('slider', { name: /^Icon opacity/ })).toBeNull();
    expect(screen.queryByRole('button', { name: 'No icon' })).toBeNull();
  });

  it('a folder shown closed as "A folder icon" shows its folder icon, so Icon opacity is offered', () => {
    render(FolderEditModal, { folder: folder({ folder: { minimisedIcon: 'own' } }), onSave: vi.fn(), onCancel: vi.fn() });
    expect(slider(/^Icon opacity/)).toBeTruthy();
  });
});

describe('the folder dialog saves its text and icon opacity, and No icon removes its icon', () => {
  it('Save passes textOpacity and iconOpacity', async () => {
    const onSave = vi.fn();
    render(FolderEditModal, { folder: folder({ icon: 'mdi:movie', textOpacity: 0.5 }), onSave, onCancel: vi.fn() });
    expect((slider(/^Text opacity/) as HTMLInputElement).value).toBe('50');
    await setSlider(/^Icon opacity/, 30);
    await fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
    expect(onSave).toHaveBeenCalledWith(expect.objectContaining({ textOpacity: 0.5, iconOpacity: 0.3 }));
  });

  it('No icon clears the icon pointer, then goes away', async () => {
    const onSave = vi.fn();
    render(FolderEditModal, { folder: folder({ icon: 'mdi:movie' }), onSave, onCancel: vi.fn() });
    await fireEvent.click(screen.getByRole('button', { name: 'No icon' }));
    expect(screen.queryByRole('button', { name: 'No icon' })).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
    expect(onSave).toHaveBeenCalledWith(expect.objectContaining({ icon: undefined }));
    expect(onSave.mock.calls[0][0]).not.toHaveProperty('iconUrl');
  });
});

describe('the tab dialog saves its text and icon opacity, and No icon removes its icon', () => {
  it('Save passes textOpacity and iconOpacity last', async () => {
    const onSave = vi.fn();
    render(TabEditModal, { tabName: 'Media', tabIcon: 'mdi:movie', tabIconOpacity: 0.6, onSave, onCancel: vi.fn() });
    await setSlider(/^Text opacity/, 40);
    await fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
    const args = onSave.mock.calls[0];
    expect(args[8]).toBe(0.4);
    expect(args[9]).toBe(0.6);
  });

  it('No icon clears the icon', async () => {
    const onSave = vi.fn();
    // One of your icons (its pointer, as held): No icon removes it.
    render(TabEditModal, { tabName: 'Media', tabIcon: 'yours:x', onSave, onCancel: vi.fn() });
    await fireEvent.click(screen.getByRole('button', { name: 'No icon' }));
    await fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
    expect(onSave.mock.calls[0][1]).toBeUndefined();
    expect(onSave.mock.calls[0]).toHaveLength(10);
  });
});
