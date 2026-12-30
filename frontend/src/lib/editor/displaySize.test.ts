// On a tab an item shows its own size; inside a folder it shows the folder's contents size.
// Its own size is never changed by being in a folder.
import { wireFixture } from '../../test/wireShape';
import { describe, it, expect } from 'vitest';
import { displaySize, tileSizeOf } from './editorActions';
import type { FolderItem, TreeItem } from '#lib/types/layout.ts';

const tile = (size?: unknown): TreeItem =>
  { const it = ({ kind: 'link', id: 't', name: 't', link: { url: 'http://x', statusCheck: false }, ...(size === undefined ? {} : { size }) }) as unknown as TreeItem; return wireFixture(it, 'item', 'placement' in (it as object)); };
const folder = (over: Omit<Partial<FolderItem>, 'folder'> & { folder?: Partial<FolderItem['folder']> } = {}): FolderItem =>
  { const it = ({ kind: 'folder', id: 'f', name: 'f', size: 'medium', ...over, folder: { open: true, contentSize: 'medium', items: [], showTitle: true, stopsStatusChecks: false, ...over.folder } }) as FolderItem; return wireFixture(it, 'item', 'placement' in (it as object)); };

describe('displaySize', () => {
  it('on the tab: the item\'s own size', () => {
    expect(displaySize(tile('large'), undefined)).toBe('large');
    expect(displaySize(tile('small'), undefined)).toBe('small');
    expect(displaySize(folder({ size: 'large' }), undefined)).toBe('large');
  });
  it('inside a folder: the folder\'s contents size, for tiles and sub-folders alike', () => {
    const parent = folder({ folder: { contentSize: 'small' } });
    expect(displaySize(tile('large'), parent)).toBe('small');
    expect(displaySize(folder({ size: 'large' }), parent)).toBe('small');
    expect(displaySize(tile('small'), folder({ folder: { contentSize: 'large' } }))).toBe('large');
  });
  it('a missing or unknown size is Medium', () => {
    expect(displaySize(tile(), undefined)).toBe('medium');
    expect(displaySize(tile('custom'), undefined)).toBe('medium');
    expect(displaySize(tile('large'), folder({ folder: { contentSize: undefined as never } }))).toBe('medium');
  });
});

describe('tileSizeOf: the tile dialog shows Small, Medium or Large only (no "Custom")', () => {
  it('is the stored size, Medium when missing or unknown', () => {
    expect(tileSizeOf({ size: 'large' })).toBe('large');
    expect(tileSizeOf({ size: 'small' })).toBe('small');
    expect(tileSizeOf({})).toBe('medium');
    expect(tileSizeOf({ size: 'custom' as never })).toBe('medium');
  });
});
