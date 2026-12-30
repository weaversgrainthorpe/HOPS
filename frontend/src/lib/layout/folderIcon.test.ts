import { describe, it, expect } from 'vitest';
import { minimisedShowsOwnIcon } from './folderIcon';
import type { FolderItem } from '#lib/types/layout.ts';

const f = (o: Omit<Partial<FolderItem>, 'folder'> & { folder?: Partial<FolderItem['folder']> }) => ({ ...o, folder: { ...o.folder } }) as FolderItem;

describe('minimisedShowsOwnIcon', () => {
  it('is true for own with an icon', () => {
    expect(minimisedShowsOwnIcon(f({ folder: { minimisedIcon: 'own' }, icon: 'mdi:home' }))).toBe(true);
  });
  it('is true for own with one of your icons', () => {
    expect(minimisedShowsOwnIcon(f({ folder: { minimisedIcon: 'own' }, icon: 'yours:1' }))).toBe(true);
  });
  it('is true for own with no icon (a plain folder icon is drawn)', () => {
    expect(minimisedShowsOwnIcon(f({ folder: { minimisedIcon: 'own' } }))).toBe(true);
  });
  it('is false when absent', () => {
    expect(minimisedShowsOwnIcon(f({ icon: 'mdi:home' }))).toBe(false);
  });
  it('is false for contents', () => {
    expect(minimisedShowsOwnIcon(f({ folder: { minimisedIcon: 'contents' }, icon: 'mdi:home' }))).toBe(false);
  });
});
