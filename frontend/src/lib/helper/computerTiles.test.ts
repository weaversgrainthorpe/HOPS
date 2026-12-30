import { describe, it, expect } from 'vitest';
import { tilesUsingComputer } from './computerTiles';
import type { TreeDashboard } from '#lib/types/layout.ts';

const ssh = (id: string, computer: string, name = id.toUpperCase()) => ({ kind: 'script', id, name, script: { computer, action: 'backup', showOutput: true, whenClicked: 'run', signedInOnly: true } });
const link = (id: string) => ({ kind: 'link', id, name: id, link: { url: 'https://x.lan', statusCheck: false }, computer: 'pc1' });
const folder = (id: string, name: string, children: unknown[]) => ({ kind: 'folder', id, name, folder: { items: children, open: false, showTitle: true, stopsStatusChecks: false } });
const dash = (id: string, name: string, tabs: [string, string, unknown[]][]) => ({
  id, name, path: `/${id}`, position: 0, adminOnly: false, revision: 1, tabs: tabs.map(([tid, tname, children]) => ({ id: tid, name: tname, stopsStatusChecks: false, items: children }))
}) as unknown as TreeDashboard;

describe('tilesUsingComputer', () => {
  it('lists every remote script tile on that computer with its path and where Locate goes; nothing else', () => {
    const ds = [
      dash('d1', 'Home', [['t1', 'Main', [ssh('a', 'pc1'), ssh('b', 'pc2'), link('l'), folder('f', 'Admin', [folder('g', 'Deep', [ssh('c', 'pc1')])])]]]),
      dash('d2', 'Lab', [['t2', 'Servers', [ssh('d', 'pc1', 'Reboot')]]])
    ];
    const r = tilesUsingComputer(ds, 'pc1');
    expect(r.map((p) => p.label)).toEqual(['Home › Main › A', 'Home › Main › Admin › Deep › C', 'Lab › Servers › Reboot']);
    expect(r[1].locate).toEqual({ kind: 'tile', id: 'c', dashboardId: 'd1', dashboardPath: '/d1', dashboardName: 'Home', tabId: 't1', folderIds: ['f', 'g'] });
  });

  it('none: an empty list', () => {
    expect(tilesUsingComputer([dash('d1', 'Home', [['t1', 'Main', [ssh('a', 'pc2')]]])], 'pc1')).toEqual([]);
  });
});
