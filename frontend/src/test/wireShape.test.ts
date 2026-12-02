import { describe, it, expect } from 'vitest';
import { wireFixture } from './wireShape';

// wireFixture refuses a fixture the server would never send, at once and by name, for where it sits.
const link = { url: 'https://a.example.lan/', statusCheck: false };
const dash = (items: unknown[]) => ({ id: 'd', name: 'D', path: '/d', position: 0, revision: 1, adminOnly: false,
  tabs: [{ id: 't', name: 'Main', stopsStatusChecks: false, items }] });

describe('wireFixture', () => {
  it('passes the wire form through unchanged', () => {
    const d = dash([
      { id: 'a', kind: 'link', name: 'A', size: 'medium', placement: { x: 0, y: 0 }, link },
      { id: 'n', kind: 'note', name: 'N', size: 'small', placement: { x: 4, y: 0, w: 6, h: 2 }, note: { shape: 'plain', noteDroop: false } },
      { id: 'f', kind: 'folder', name: 'F', placement: { x: 0, y: 8, w: 16, h: 12 },
        folder: { open: true, showTitle: true, stopsStatusChecks: false, items: [{ id: 'k', kind: 'link', name: 'K', link }] } }
    ]);
    expect(wireFixture(d)).toBe(d);
    expect(wireFixture({ ...d, display: {}, icons: [], backgrounds: [] })).toBeTruthy();
  });

  it.each([
    ['a tile with w and h', { id: 'a', kind: 'link', name: 'A', size: 'medium', placement: { x: 0, y: 0, w: 4, h: 4 }, link }, 'a tile with a size of its own'],
    ['a note no wider than its size', { id: 'n', kind: 'note', name: 'N', size: 'medium', placement: { x: 0, y: 0, w: 4, h: 2 }, note: {} }, 'no wider than its size'],
    ['a folder on a tab without its box', { id: 'f', kind: 'folder', name: 'F', placement: { x: 0, y: 0 }, folder: { open: true, showTitle: true, items: [] } }, 'a folder without its size'],
    ['a folder with w and no h', { id: 'f', kind: 'folder', name: 'F', placement: { x: 0, y: 0, w: 8 }, folder: { open: true, showTitle: true, items: [] } }, 'a folder without its size'],
    ['a note with w and no h', { id: 'n', kind: 'note', name: 'N', placement: { x: 0, y: 0, w: 8 }, note: {} }, 'w or h alone'],
    ['an old field', { id: 'a', kind: 'link', name: 'A', order: 1, placement: { x: 0, y: 0 }, link }, '.order'],
    ['a part on another kind', { id: 'a', kind: 'link', name: 'A', placement: { x: 0, y: 0 }, link, note: {} }, 'note (on a link)'],
    ['no placement on a tab', { id: 'a', kind: 'link', name: 'A', link }, 'missing on a tab']
  ])('refuses %s', (_what, it_, said) => {
    expect(() => wireFixture(dash([it_]))).toThrow(said);
    expect(() => wireFixture(it_, 'item')).toThrow(said);
  });

  it('refuses a required key left out (the generated WIRE_REQUIRED, from Go\'s wire:"required" tags)', () => {
    const d = dash([{ id: 'a', kind: 'link', name: 'A', placement: { x: 0, y: 0 }, link: { url: 'https://a.example.lan/' } }]);
    expect(() => wireFixture(d)).toThrow('dashboard.tabs[0].items[0].link.statusCheck (left out)');
    const { adminOnly: _gone, ...noAdminOnly } = dash([]);
    expect(() => wireFixture(noAdminOnly)).toThrow('dashboard.adminOnly (left out)');
    expect(() => wireFixture({ id: 't', name: 'T', items: [] }, 'tab')).toThrow('tab.stopsStatusChecks (left out)');
  });

  it('refuses a placement inside a folder', () => {
    const f = { id: 'f', kind: 'folder', name: 'F', placement: { x: 0, y: 0, w: 16, h: 12 },
      folder: { open: true, showTitle: true, items: [{ id: 'k', kind: 'link', name: 'K', placement: { x: 0, y: 0 }, link }] } };
    expect(() => wireFixture(dash([f]))).toThrow('folder.items[0].placement (inside a folder)');
    expect(() => wireFixture({ id: 'k', kind: 'link', name: 'K', placement: { x: 0, y: 0 }, link }, 'item', false)).toThrow('inside a folder');
  });

  it('checks a tab fixture', () => {
    expect(() => wireFixture({ id: 't', name: 'T', order: 0, items: [] }, 'tab')).toThrow('tab.order');
    expect(() => wireFixture({ id: 't', name: 'T', items: [{ id: 'a', kind: 'link', name: 'A', placement: { x: 0, y: 0, w: 4, h: 4 }, link }] }, 'tab'))
      .toThrow('a tile with a size of its own');
  });
});
