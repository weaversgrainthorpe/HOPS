import { wireFixture } from '../../test/wireShape';
import { describe, it, expect } from 'vitest';
import { NARROW_HINT, resizeTarget } from './resize';
import { PHONE_BREAKPOINT_PX } from '#lib/layout/geometry.ts';
import { textSizeConfigs } from '#lib/stores/textSize.ts';
import type { FolderItem, TreeDashboard, TreeItem, GridBox } from '../types/layout';

// Resize limits are never silent: a size clamped to the folder's minimum (or the tab's width) says so.
const p = (x: number, y: number, w: number, h: number): GridBox => ({ x, y, w, h });
const tile = (id: string): TreeItem => { const it = ({ kind: 'link', id, name: id, link: { url: 'http://x', statusCheck: false }, size: 'medium' }) as unknown as TreeItem; return wireFixture(it, 'item', 'placement' in (it as object)); };
const folder = (id: string, pl: GridBox): FolderItem =>
  { const it = ({ kind: 'folder', id, name: 'Box', folder: { open: true, contentSize: 'medium', items: [tile('k')], showTitle: true, stopsStatusChecks: false }, size: 'medium', placement: pl }) as FolderItem; return wireFixture(it, 'item', 'placement' in (it as object)); };
const dash = (pl: GridBox): TreeDashboard =>
  (wireFixture({ id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 1, tabs: [{ id: 't', name: 'T', stopsStatusChecks: false, items: [folder('f', pl)] }] } as unknown as TreeDashboard)) as unknown as TreeDashboard;

describe('resizeTarget limits', () => {
  it('grows in height freely: no limit note', () => {
    const t = resizeTarget(dash(p(0, 0, 16, 12)), 'f', 16, 18);
    expect(t.kind).toBe('resize');
    if (t.kind !== 'resize') return;
    expect(t.at).toMatchObject({ w: 16, h: 18 });
    expect(t.limit).toBeUndefined();
  });
  it('below the minimum height: clamped, and the limit is told', () => {
    const t = resizeTarget(dash(p(0, 0, 16, 16)), 'f', 16, 4);
    expect(t.kind).toBe('resize');
    if (t.kind !== 'resize') return;
    expect(t.at.h).toBe(8); // the Medium minimum at the reference cell
    expect(t.limit).toMatch(/can't be any shorter: it needs room/i);
  });
  it('below the minimum width: clamped, and the limit is told', () => {
    const t = resizeTarget(dash(p(0, 0, 16, 16)), 'f', 2, 16);
    if (t.kind !== 'resize') throw new Error(t.reason);
    expect(t.at.w).toBe(6);
    expect(t.limit).toMatch(/can't be any narrower: it needs room/i);
  });
  it('wider than the tab: clamped, and the limit is told', () => {
    const t = resizeTarget(dash(p(40, 0, 8, 16)), 'f', 18, 16);
    if (t.kind !== 'resize') throw new Error(t.reason);
    expect(t.at.w).toBe(8);
    expect(t.limit).toMatch(/can't be any wider/i);
  });
});

it('the width a window must be to resize is enough at every text size', () => {
  const said = Number(NARROW_HINT.match(/at least (\d+) px wide$/)?.[1]);
  const biggest = Math.max(...Object.values(textSizeConfigs).map((c) => parseInt(c.fontSize, 10)));
  // The tab's grid, the dashboard's 2rem at each side (Dashboard.svelte .canvas-panel), and the page's scrollbar (17 px).
  expect(said).toBeGreaterThanOrEqual(PHONE_BREAKPOINT_PX + 4 * biggest + 17);
});
