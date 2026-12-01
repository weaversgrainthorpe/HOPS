import { describe, it, expect } from 'vitest';
import { resizeTarget } from './resize';
import type { FolderNode, LayoutDashboard, LayoutNode, Placement } from '../types/layout';

// Resize limits are never silent: a size clamped to the folder's minimum (or the tab's width) says so.
const p = (x: number, y: number, w: number, h: number): Placement => ({ x, y, w, h });
const tile = (id: string): LayoutNode => ({ kind: 'link', id, name: id, link: { url: 'http://x', statusCheck: false }, size: 'medium' }) as unknown as LayoutNode;
const folder = (id: string, pl: Placement): FolderNode =>
  ({ kind: 'folder', id, name: 'Box', folder: { open: true, contentSize: 'medium', items: [tile('k')], showTitle: true, stopsStatusChecks: false }, size: 'medium', placement: pl }) as FolderNode;
const dash = (pl: Placement): LayoutDashboard =>
  ({ id: 'd', name: 'D', path: '/d', revision: 1, tabs: [{ id: 't', name: 'T', items: [folder('f', pl)] }] }) as unknown as LayoutDashboard;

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
