// Task 34: a closed folder's preview draws each item as a miniature of how it looks open in the folder.
import { wireFixture } from '../../test/wireShape';
import { describe, it, expect } from 'vitest';
import { MINI_FOLDER_ITEMS, miniFolder, miniItem, miniTile } from './previewMini';
import type { FolderItem, TileItem } from '#lib/types/layout.ts';

const tile = (id: string, extra: Partial<TileItem> = {}): TileItem =>
  { const it = ({ kind: 'link', id, name: id, link: { url: 'http://x.test', statusCheck: false }, icon: 'mdi:home', size: 'medium', ...extra }) as TileItem; return wireFixture(it, 'item', 'placement' in (it as object)); };
const folder = (id: string, children: unknown[], extra: Omit<Partial<FolderItem>, 'folder'> & { folder?: Partial<FolderItem['folder']> } = {}): FolderItem =>
  { const it = ({ kind: 'folder', id, name: id, size: 'medium', ...extra, folder: { open: false, contentSize: 'medium', items: children, showTitle: true, stopsStatusChecks: false, ...extra.folder } }) as FolderItem; return wireFixture(it, 'item', 'placement' in (it as object)); };

/** The dashboard's icon entries the tests' pictures of yours come from. */
const PICS = [[{ ref: 'yours:x', address: '/pictures/x.png' }, { ref: 'yours:gh', address: '/pictures/gh.png' }, { ref: 'yours:a', address: '/pictures/a.png' }]];

describe('a nested folder looks like itself in the preview', () => {
  it('carries its colour, shape and tab position', () => {
    const m = miniFolder(folder('f', [tile('a')], { color: '#8b5cf6', folder: { shape: 'folder-flat', tabPosition: 'right' }, opacity: 0.8 }));
    expect(m.look).toEqual({ color: '#8b5cf6', shape: 'folder-flat', tabPosition: 'right', opacity: 0.8 });
    expect(m.glyphColour).toMatch(/^#[0-9a-f]{6}/i); // its colour as the folder draws it
    expect(m.text).toMatch(/^#|^rgb|var\(/);
  });
  it('shows its own icon when it shows one closed', () => {
    const m = miniFolder(folder('f', [tile('a')], { folder: { minimisedIcon: 'own' }, icon: 'mdi:star', iconBgColor: '#123456' }));
    expect(m.inside).toEqual({ kind: 'own', icon: { name: 'mdi:star' }, iconBgColor: '#123456' });
    // One of your icons is drawn from the dashboard's icon entries (iconPointer.ts).
    const img = miniFolder(folder('g', [], { folder: { minimisedIcon: 'own' }, icon: 'yours:x' }), PICS);
    expect(img.inside).toEqual({ kind: 'own', icon: { address: '/pictures/x.png' } });
  });
  it('otherwise a tiny preview of its first items, at most four', () => {
    const many = Array.from({ length: 9 }, (_, i) => tile(`t${i}`, { icon: `mdi:n${i}` }));
    const m = miniFolder(folder('f', many, { folder: { minimisedIcon: 'contents9' } }));
    expect(m.inside.kind).toBe('items');
    if (m.inside.kind !== 'items') return;
    expect(m.inside.items).toHaveLength(MINI_FOLDER_ITEMS);
    expect(m.inside.items.map((i) => i.name)).toEqual(['mdi:n0', 'mdi:n1', 'mdi:n2', 'mdi:n3']);
    const two = miniFolder(folder('g', [tile('a', { icon: 'mdi:youtube' }), tile('b', { icon: 'yours:gh' })]), PICS);
    expect(two.inside).toEqual({ kind: 'items', items: [{ id: 'a', name: 'mdi:youtube' }, { id: 'b', address: '/pictures/gh.png' }] });
  });
  it('a plain folder glyph only when it is empty (or shows a folder icon and has none), in its own colour', () => {
    expect(miniFolder(folder('e', [], { color: '#22c55e' })).inside).toEqual({ kind: 'glyph' });
    expect(miniFolder(folder('e', [], { color: '#22c55e' })).glyphColour?.toLowerCase()).toBe('#22c55e');
    expect(miniFolder(folder('o', [tile('a')], { folder: { minimisedIcon: 'own' } })).inside).toEqual({ kind: 'glyph' });
    // No colour of its own: the colour around it (the closed folder's text colour), never a fixed colour.
    expect(miniFolder(folder('t', [])).glyphColour).toBeNull();
  });
  it('the owner\'s case: "this folder has a much longer name" shows YouTube and GitHub, not a folder glyph', () => {
    const inner = folder('long', [tile('yt', { icon: 'mdi:youtube' }), tile('gh', { icon: 'mdi:github' }), folder('nf', [tile('g')])], { folder: { shape: 'folder-flat' } });
    const m = miniItem(inner);
    expect(m.kind).toBe('folder');
    if (m.kind !== 'folder' || m.inside.kind !== 'items') throw new Error('expected items');
    expect(m.inside.items.map((i) => i.name)).toEqual(['mdi:youtube', 'mdi:github', 'mdi:folder']);
  });
});

describe('preview items are mini tiles', () => {
  it('a coloured tile carries its fill, background opacity, icon opacity and text colour', () => {
    const m = miniTile(tile('a', { color: '#1d4ed8', opacity: 0.6, iconOpacity: 0.4 }));
    expect(m.fill?.toLowerCase()).toMatch(/^#/);
    expect(m.bgOpacity).toBe('0.6');
    expect(m.iconOpacity).toBe('0.4');
    expect(m.text).not.toBeNull();
    expect(m.label).toBe('a');
  });
  it('a tile with no colour uses the theme surface (no fixed colour) and the full tile\'s defaults', () => {
    const m = miniTile(tile('a'));
    expect(m.fill).toBeNull();
    expect(m.text).toBeNull();
    expect(m.bgOpacity).toBe('0.95');
    expect(m.iconOpacity).toBe('1');
  });
  it('opacities are clamped as the full tile\'s', () => {
    const m = miniTile(tile('a', { opacity: 3, iconOpacity: -1 }));
    expect(m.bgOpacity).toBe('1');
    expect(m.iconOpacity).toBe('0');
  });
  it('its icon: an image, an icon, none for No icon or an icon-less note', () => {
    expect(miniTile(tile('a', { icon: 'yours:a' }), PICS).glyph).toEqual({ address: '/pictures/a.png' });
    expect(miniTile(tile('a', { icon: 'app:plex' })).glyph).toEqual({ address: '/api/icons/dashboard/plex.svg' });
    expect(miniTile(tile('a', { icon: 'mdi:lan' })).glyph).toEqual({ name: 'mdi:lan' });
    expect(miniTile(tile('a', { icon: 'none' })).glyph).toBeNull();
    expect(miniTile(tile('a', { kind: 'note', link: undefined, note: { noteDroop: false }, icon: '' } as Partial<TileItem>)).glyph).toBeNull();
  });
  it('its dot: a checked link tile\'s status, a remote script tile\'s computer, none for a note or a tile switched off', () => {
    expect(miniTile(tile('a', { link: { url: 'http://a.test', statusCheck: true } })).dot).toBe('status');
    expect(miniTile(tile('a')).dot).toBeNull();
    expect(miniTile(tile('a', { kind: 'script', link: undefined, script: { computer: 'nas', action: 'backup', showOutput: true, whenClicked: 'run', signedInOnly: true } } as Partial<TileItem>)).dot).toBe('script');
    expect(miniTile(tile('a', { kind: 'note', link: undefined, note: { noteDroop: false } } as Partial<TileItem>)).dot).toBeNull();
    expect(miniTile(tile('a', { link: { url: 'http://a.test', statusCheck: false } })).dot).toBeNull();
  });
});

describe('fix round 1, M-2: a drawn dot is said in words', async () => {
  const { statusWords } = await import('./previewMini');
  it('up, down, a failed check, checking, old data; nothing for no check', () => {
    expect(statusWords({ status: 'up' })).toBe('up');
    expect(statusWords({ status: 'down' })).toBe('down');
    expect(statusWords({ status: 'error' })).toBe("couldn't be checked");
    expect(statusWords({ status: 'loading' })).toBe('checking');
    expect(statusWords({ status: 'up', fetchError: 'x' })).toBe('status out of date');
    expect(statusWords({ status: 'up' }, true)).toBe('status out of date');
    expect(statusWords({ status: 'disabled' })).toBe('');
    expect(statusWords(undefined)).toBe('');
  });
});
