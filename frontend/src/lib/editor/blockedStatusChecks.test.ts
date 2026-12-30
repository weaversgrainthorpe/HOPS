import { describe, it, expect } from 'vitest';
import { findBlocked } from './blockedStatusChecks';
import type { TreeDashboard } from '#lib/types/layout.ts';

const tile = (id: string, enabled?: boolean, extra: Record<string, unknown> = {}) => ({
  kind: 'link', id, name: id.toUpperCase(), link: { url: `https://${id}.lan/`, statusCheck: enabled === true }, ...extra
});
const folder = (id: string, children: unknown[], gate?: boolean) => ({
  kind: 'folder', id, name: id.toUpperCase(), folder: { items: children, open: false, showTitle: true, stopsStatusChecks: gate === false }
});
const dash = (id: string, children: unknown[], opts: { gate?: unknown; tabGate?: unknown } = {}) => ({
  id, name: `Dash ${id}`, path: `/${id}`, position: 0, adminOnly: false, revision: 1,
  ...(opts.gate === undefined ? {} : { settings: { statusChecksEnabled: opts.gate } }),
  tabs: [{ id: `${id}-t`, name: 'Main', ...(opts.tabGate === false ? { stopsStatusChecks: true } : {}), items: children }]
}) as unknown as TreeDashboard;

describe('findBlocked', () => {
  it('lists only On tiles under a Disabled gate', () => {
    const d = dash('d', [
      tile('a', true),
      folder('f', [tile('b', true), tile('c', false), tile('n')], false),
      folder('g', [tile('e', true)])
    ]);
    const rows = findBlocked([d]);
    expect(rows.map((r) => r.key)).toEqual(['d:b']);
    expect(rows[0]).toMatchObject({
      tabId: 'd-t', folderIds: ['f'], path: ['Main', 'F', 'B'],
      blockedBy: { source: 'folder', sourceId: 'f', name: 'F', more: 0 }
    });
  });

  it('names the outermost Disabled gate and counts the others', () => {
    const d = dash('d', [folder('f', [folder('g', [tile('x', true)], false)], false)], { gate: false, tabGate: false });
    expect(findBlocked([d])[0].blockedBy).toEqual({ source: 'dashboard', sourceId: 'd', name: 'Dash d', more: 3 });
  });

  it('a dashboard stored true or null is Enabled; notes and URL-less tiles are never listed', () => {
    expect(findBlocked([dash('d', [tile('a', true)], { gate: true })])).toEqual([]);
    expect(findBlocked([dash('d', [tile('a', true)], { gate: null })])).toEqual([]);
    expect(findBlocked([dash('d', [tile('a', true, { kind: 'note' }), tile('b', true, { link: { statusCheck: true } })], { gate: false })])).toEqual([]);
  });

});
