// The one path line and the row's icon (Task 54, L1): reportPath() and tileIconIn() in reportActions.
import { describe, it, expect } from 'vitest';
import { reportPath, tileIconIn } from './reportActions';
import type { LayoutDoc } from '$lib/types/layout';

const doc = {
  layoutVersion: 2,
  dashboards: [{
    id: 'd', name: 'Home', path: '/home', position: 0, revision: 1, 
    tabs: [{ id: 't', name: 'Main', items: [
      { kind: 'link', id: 'a', name: 'A', link: { url: 'https://a.example.lan/', statusCheck: false }, icon: 'mdi:nas' },
      { kind: 'link', id: 'b', name: 'B', link: { url: 'https://b.example.lan/', statusCheck: false }, iconUrl: '/icons/b.png' },
      { kind: 'link', id: 'c', name: 'C', link: { url: 'https://c.example.lan/', statusCheck: false }, icon: '' },
      { kind: 'folder', id: 'f', name: 'Lab', icon: 'mdi:folder', folder: { items: [
        { kind: 'link', id: 'in', name: 'In', link: { url: 'https://in.example.lan/', statusCheck: false }, icon: 'mdi:server' }
      ], open: false, showTitle: true, stopsStatusChecks: false } }
    ] }]
  }]
} as unknown as LayoutDoc;

describe('reportPath', () => {
  it('joins dashboard › tab › folders, saying a missing name as "(no name)"', () => {
    expect(reportPath(['Home', 'Main', 'Lab'])).toBe('Home › Main › Lab');
    expect(reportPath(['Home', '', undefined])).toBe('Home › (no name) › (no name)');
    expect(reportPath([])).toBe('');
  });
});

describe('tileIconIn', () => {
  it("gives the tile's own icon or picture, also inside a folder", () => {
    expect(tileIconIn(doc, 'd', 'a')).toEqual({ icon: 'mdi:nas', iconUrl: undefined });
    expect(tileIconIn(doc, 'd', 'b')).toEqual({ icon: undefined, iconUrl: '/icons/b.png' });
    expect(tileIconIn(doc, 'd', 'in')).toEqual({ icon: 'mdi:server', iconUrl: undefined });
  });
  it('gives nothing for a tile without an icon, a folder, a gone tile, another dashboard or no dashboards', () => {
    expect(tileIconIn(doc, 'd', 'c')).toEqual({ icon: undefined, iconUrl: undefined });
    expect(tileIconIn(doc, 'd', 'f')).toEqual({});
    expect(tileIconIn(doc, 'd', 'gone')).toEqual({});
    expect(tileIconIn(doc, 'other', 'a')).toEqual({});
    expect(tileIconIn(null, 'd', 'a')).toEqual({});
  });
});
