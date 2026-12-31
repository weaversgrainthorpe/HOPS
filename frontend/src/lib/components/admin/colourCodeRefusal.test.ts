import { describe, it, expect, vi, beforeEach, afterEach, type Mock } from 'vitest';
import { render, screen, fireEvent, within } from '@testing-library/svelte';
import { tick } from 'svelte';
import { editMode } from '#lib/stores/editMode.ts';
import type { TileItem } from '#lib/types/index.ts';
import type { FolderItem } from '#lib/types/layout.ts';

// Every dialog with the colour picker: Save with something in the colour code box that is no colour code keeps the
// dialog open, with why under the box (Task 9.23, R23-1); a code it can use saves.
vi.mock('#lib/utils/api.ts', async (orig) => {
  const f = await import('../../../test/pictureListFixture');
  return {
    ...(await orig<object>()),
    getPictureList: vi.fn(async () => f.pictureList([])),
    getPictureUsage: vi.fn(async () => f.pictureUsage())
  };
});

import EntryEditModal from './EntryEditModal.svelte';
import TabEditModal from './TabEditModal.svelte';
import IconEditModal from './IconEditModal.svelte';
import BackgroundConfigModal from './BackgroundConfigModal.svelte';
import FolderEditModal from '../editor/FolderEditModal.svelte';

beforeEach(() => editMode.set(true));
afterEach(() => editMode.set(false));

const NOT_A_CODE = "That isn't a colour code, so the colour hasn't changed. Type # and then 6 characters, each 0 to 9 or a to f, or pick a colour above.";
const tile: TileItem = { id: 'e1', kind: 'link', name: 'Plex', link: { url: 'http://x.test', statusCheck: true }, icon: 'mdi:lan', size: 'medium' };
const pinned = { id: 'n1', kind: 'note', name: 'Note', size: 'medium', note: { shape: 'pinned', noteDroop: false } } as unknown as TileItem;
const folder: FolderItem = {
  kind: 'folder', id: 'f1', name: 'Media', size: 'medium', placement: { x: 0, y: 0, w: 12, h: 8 },
  folder: { open: true, contentSize: 'medium', items: [], showTitle: true, stopsStatusChecks: false }
};

type Save = Mock<(...a: unknown[]) => void>;
const dialogs: [name: string, group: string, open: (onSave: Save) => unknown][] = [
  ['the tile dialog', 'Colour', (onSave) => render(EntryEditModal, { entry: tile, onSave, onCancel: vi.fn() })],
  ["a pinned note's pin colour", 'Pin colour', (onSave) => render(EntryEditModal, { entry: pinned, onSave, onCancel: vi.fn() })],
  ['the folder dialog', 'Colour', (onSave) => render(FolderEditModal, { folder, onSave, onCancel: vi.fn() })],
  ['the tab dialog', 'Colour', (onSave) => render(TabEditModal, { tabName: 'Media', onSave, onCancel: vi.fn() })],
  ['the icon dialog', 'Icon background', (onSave) => render(IconEditModal, {
    iconUrl: '/pictures/1.png', icon: '', onIconChange: vi.fn(), onIconUrlChange: vi.fn(), onIconBgColorChange: vi.fn(), onSave, onClose: vi.fn()
  })],
  ['the background dialog', 'Colour', (onSave) => render(BackgroundConfigModal, {
    runtime: { folderAnimationsOn: true, reducedMotion: false }, level: 'tab', background: { kind: 'colour', color: '#1e293b' }, onSave, onCancel: vi.fn()
  })]
];

describe('Save with a colour code typed that is not one', () => {
  for (const [name, group, open] of dialogs) {
    it(`${name}: stays open with why, the box in view and ready to type in; a whole code saves`, async () => {
      const onSave: Save = vi.fn();
      open(onSave);
      await tick();
      const picker = screen.getByRole('group', { name: group });
      const box = within(picker).getByRole('textbox', { name: 'Custom colour (hex)' }) as HTMLInputElement;
      const save = () => fireEvent.click(screen.getByRole('button', { name: /^Save/ }));

      box.focus();
      await fireEvent.input(box, { target: { value: '#1e29' } });
      await fireEvent.blur(box); // the press on Save leaves the box first
      await save();
      expect(onSave).not.toHaveBeenCalled();
      expect(within(picker).getByRole('alert').textContent).toBe(NOT_A_CODE);
      expect(box.value).toBe('#1e29');
      expect(document.activeElement).toBe(box);

      await fireEvent.input(box, { target: { value: '#1e2940' } });
      await save();
      expect(onSave).toHaveBeenCalledTimes(1);
    });
  }

  it('the background dialog says it by its buttons too, as its other refusals are said', async () => {
    dialogs[5][2](vi.fn());
    const box = screen.getByRole('textbox', { name: 'Custom colour (hex)' });
    await fireEvent.input(box, { target: { value: '#1e29' } });
    await fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
    expect(screen.getAllByRole('alert').map((a) => a.textContent?.trim())).toContain(`Colour: ${NOT_A_CODE}`);
  });
});
