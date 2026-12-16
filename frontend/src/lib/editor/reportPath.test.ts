// The one path line and the row's icon (Task 54, L1): reportPath() and tileIconIn() in reportActions.
import { describe, it, expect } from 'vitest';
import { reportPath, tileIconIn } from './reportActions';
import type { TreeConfig } from '$lib/types/layout';

const doc = {
  layoutVersion: 2,
  dashboards: [{
    id: 'd', name: 'Home', path: '/home', position: 0, adminOnly: false, revision: 1, icons: [{ ref: 'yours:b', address: '/pictures/b.png' }],
    tabs: [{ id: 't', name: 'Main', stopsStatusChecks: false, items: [
      { kind: 'link', id: 'a', name: 'A', link: { url: 'https://a.example.lan/', statusCheck: false }, icon: 'mdi:nas' },
      { kind: 'link', id: 'b', name: 'B', link: { url: 'https://b.example.lan/', statusCheck: false }, icon: 'yours:b' },
      { kind: 'link', id: 'c', name: 'C', link: { url: 'https://c.example.lan/', statusCheck: false }, icon: 'none' },
      { kind: 'folder', id: 'f', name: 'Lab', icon: 'mdi:folder', folder: { items: [
        { kind: 'link', id: 'in', name: 'In', link: { url: 'https://in.example.lan/', statusCheck: false }, icon: 'mdi:server' }
      ], open: false, showTitle: true, stopsStatusChecks: false } }
    ] }]
  }]
} as unknown as TreeConfig;

describe('reportPath', () => {
  it('joins dashboard › tab › folders, saying a missing name as "Untitled"', () => {
    expect(reportPath(['Home', 'Main', 'Lab'])).toBe('Home › Main › Lab');
    expect(reportPath(['Home', '', undefined])).toBe('Home › Untitled › Untitled');
    expect(reportPath([])).toBe('');
  });
});

describe('tileIconIn', () => {
  it("gives the tile's own icon or picture, also inside a folder", () => {
    expect(tileIconIn(doc, 'd', 'a')).toEqual({ icon: 'mdi:nas' });
    expect(tileIconIn(doc, 'd', 'b')).toEqual({ iconUrl: '/pictures/b.png' });
    expect(tileIconIn(doc, 'd', 'in')).toEqual({ icon: 'mdi:server' });
  });
  it('gives nothing for a tile with No icon, a folder, a gone tile, another dashboard or no dashboards', () => {
    expect(tileIconIn(doc, 'd', 'c')).toEqual({});
    expect(tileIconIn(doc, 'd', 'f')).toEqual({});
    expect(tileIconIn(doc, 'd', 'gone')).toEqual({});
    expect(tileIconIn(doc, 'other', 'a')).toEqual({});
    expect(tileIconIn(null, 'd', 'a')).toEqual({});
  });
});
