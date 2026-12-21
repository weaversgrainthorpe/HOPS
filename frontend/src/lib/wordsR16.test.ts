import { describe, it, expect } from 'vitest';
import { importProblems, importNothingToDo, type ImportResult } from './utils/importResult';
import { parseComputers } from './helper/computers';
import { missingAssetsFromHeader, missingAssetLabel } from './utils/exportResult';
import { grownCopyText } from './editor/grownCopies';
import { alreadyPlaces, type TilePlace } from './settings/onDashboards';
import { tilesUsingComputer } from './helper/computerTiles';
import { usePlace, usageSummary, type IconUse } from './icons/iconManage';
import { folderHoverContent } from './utils/hoverCard';
import type { TreeDashboard } from './types/layout';

// Review 3.6c list r15.

// R15-1 (controller 2026-12-06): an import whose other dashboard's notes all need nothing is a success, each note under
// Nothing to do, never Check these.
describe('a note that needs nothing', () => {
  const line = `1 icon is shown in Font Awesome's solid style, because its regular style isn't in Font Awesome Free: "Docs". Nothing to do.`;
  const r = { success: true, message: 'From a Dashy file: added 1 dashboard, "Lab".', notCarried: [], notCarriedNothingToDo: [line] } as ImportResult;
  it('is under Nothing to do, and the import is a success', () => {
    expect(importProblems(r)).toEqual([]);
    expect(importNothingToDo(r)).toEqual([line]);
  });
});

// R15-5 (tenet 12, R29 2): every nameless thing is "Untitled", the kind word outside the quotes; never an id.
describe('a nameless thing is "Untitled" everywhere', () => {
  it('a computer with no name is "Untitled", never its id', () => {
    expect(parseComputers([{ id: 'h-1' }])[0].name).toBe('Untitled');
  });
  it('a picture the export couldn\'t name is said so, never "(unnamed)"', () => {
    const header = encodeURIComponent(JSON.stringify({ count: 1, lists: ['icons'], named: [{ list: 'icons', reason: 'could not be read' }] }));
    expect(missingAssetLabel(missingAssetsFromHeader(header).named[0])).toBe("a picture HOPS couldn't name");
  });
  it('a tile\'s place on a nameless dashboard, tab, folder and tile', () => {
    const p: TilePlace = {
      tile: ' ', dashboard: '', tileId: 'x', dashboardId: 'd', dashboardPath: '/d', tabId: 't', tabName: '',
      folders: [{ id: 'f', name: '' }]
    };
    expect(alreadyPlaces([p])[0].label).toBe('Untitled › Untitled › Untitled › Untitled – same address');
  });
  it('an SSH script tile\'s place on a nameless dashboard, tab, folder and tile', () => {
    const d = {
      id: 'd', name: '', path: '/d', position: 0, adminOnly: false, revision: 1,
      tabs: [{ id: 't', name: ' ', stopsStatusChecks: false, items: [
        { kind: 'folder', id: 'f', name: '', folder: { items: [
          { kind: 'script', id: 's', name: '', script: { computer: 'pc1', action: 'x', showOutput: true, whenClicked: 'run', signedInOnly: true } }
        ], open: false, showTitle: true, stopsStatusChecks: false } }
      ] }]
    } as unknown as TreeDashboard;
    expect(tilesUsingComputer([d], 'pc1').map((p) => p.label)).toEqual(['Untitled › Untitled › Untitled › Untitled']);
  });
  it('an icon\'s place: the name in quotes, the dashboard by its one word', () => {
    const use = (kind: string, name: string, dashboard: string, more: Partial<IconUse> = {}) => ({ kind, name, dashboard, dashboardId: 'd', ...more }) as IconUse;
    expect(usePlace(use('folder', '', 'Home'))).toBe('Folder "Untitled" on Home');
    expect(usePlace(use('tile', 'Plex', '', { tab: 'Main' }))).toBe('Tile "Plex" on Untitled › Main');
    expect(usageSummary([use('tile', 'Plex', '')])).toBe('Used by 1 tile on Untitled');
  });
  it('a folder\'s popup', () => {
    expect(folderHoverContent({ name: ' ' }).name).toBe('Untitled');
  });
});

// R15-7 (R4, R6): the two editor messages say no grid units.
describe('editor messages without grid units', () => {
  it('a copy made bigger', () => {
    expect(grownCopyText({ id: 'c', name: 'Tools', w: 8, h: 6 } as never)).toBe('The copy of "Tools" was made bigger, to fit what\'s in it.');
  });
});
