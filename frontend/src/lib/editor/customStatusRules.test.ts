import { describe, it, expect } from 'vitest';
import { findCustomRules } from './customStatusRules';
import type { TreeDashboard } from '#lib/types/layout.ts';

const tile = (id: string, rules: object = {}, extra: object = {}) => ({ kind: 'link', id, name: id.toUpperCase(), link: { url: `https://${id}.lan/`, statusCheck: false, ...rules }, ...extra });
const folder = (id: string, children: unknown[]) => ({ kind: 'folder', id, name: id.toUpperCase(), folder: { items: children, open: false, showTitle: true, stopsStatusChecks: false } });
const dash = (id: string, order: number, children: unknown[]) =>
  ({ id, name: id, path: `/${id}`, position: order, adminOnly: false, revision: 1, tabs: [{ id: `${id}-t`, name: 'Main', stopsStatusChecks: false, items: children }] }) as unknown as TreeDashboard;

describe('findCustomRules', () => {
  it('finds a nested folder tile with folderIds and path', () => {
    const rows = findCustomRules([dash('d', 0, [folder('f', [folder('g', [tile('a', { statusCheck: true, timeoutSeconds: 20 })])])])]);
    expect(rows).toEqual([{ key: 'd:a', dashboardId: 'd', tileId: 'a', tabId: 'd-t', folderIds: ['f', 'g'], path: ['Main', 'F', 'G', 'A'], timeoutSeconds: 20, checkIsOn: true }]);
  });
  it('empty-string and null fields are not rules', () => {
    expect(findCustomRules([dash('d', 0, [tile('a', { statusCheck: true, upCodes: [], mustContain: '' }), tile('b', { statusCheck: true })])])).toEqual([]);
  });
  it('lists an Off tile with checkIsOn false', () => {
    const rows = findCustomRules([dash('d', 0, [tile('a', { statusCheck: false, mustContain: 'Hi' })])]);
    expect(rows[0].checkIsOn).toBe(false);
    expect(rows[0].mustContain).toBe('Hi');
  });
  it('excludes notes and tiles without a URL', () => {
    const sc = { statusCheck: true, upCodes: [{ from: 200, to: 200 }] };
    expect(findCustomRules([dash('d', 0, [tile('a', sc, { kind: 'note' }), tile('b', { ...sc, url: undefined })])])).toEqual([]);
  });
  it('keeps dashboards in order', () => {
    const sc = { statusCheck: true, upCodes: [{ from: 200, to: 200 }] };
    const rows = findCustomRules([dash('x', 0, [tile('a', sc)]), dash('y', 1, [tile('b', sc)])]);
    expect(rows.map((r) => r.key)).toEqual(['x:a', 'y:b']);
  });
});
