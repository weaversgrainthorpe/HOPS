import { describe, it, expect } from 'vitest';
import { foldersOf } from './utils/addToHops';
import { disabledTooltip, levelNameIn } from './editor/statusChecks';
import { placeName } from './editor/editorActions';
import type { ConfigDashboard, TreeDashboard } from './types/layout';
import { everyLine } from '../test/everyLine';

// Review 3.6c list r16, R16-2 (tenet 12; the controller's rule: a nameless thing is "Untitled", from one source per
// side): the last local stand-ins for a missing name say "Untitled" through named() / UNTITLED.

const folder = (id: string, name: string, items: unknown[] = []) => ({
  kind: 'folder', id, name, folder: { items, open: false, showTitle: true, stopsStatusChecks: false, contentSize: 'medium' }, size: 'medium'
});
const dash = {
  id: 'd', name: 'Lab', path: '/lab', position: 0, adminOnly: false, revision: 1,
  tabs: [
    { id: 't', name: 'Main', stopsStatusChecks: false, items: [
      folder('f0', '', [{ kind: 'link', id: 'l1', name: 'Plex', link: { url: 'http://a' } }]),
      folder('f1', 'Media', [folder('f2', '  ')])
    ] },
    { id: 't2', name: ' ', stopsStatusChecks: true, items: [] }
  ]
} as unknown as TreeDashboard;

describe('a nameless thing is "Untitled" (R16-2)', () => {
  it('the Add to HOPS folder list', () => {
    everyLine('Add to HOPS, the folder list, a nameless folder in "Media"', foldersOf(dash, 't')[2].label);
    expect(foldersOf(dash, 't')).toEqual([
      { id: 'f0', label: 'Untitled' },
      { id: 'f1', label: 'Media' },
      { id: 'f2', label: 'Media › Untitled' }
    ]);
  });
  it('the status check tooltip and the level names', () => {
    const d = [dash] as unknown as ConfigDashboard[];
    everyLine('status check badge, a nameless folder', disabledTooltip(d, 'folder', 'f0'));
    everyLine('status check badge, a nameless tab', disabledTooltip(d, 'tab', 't2'));
    expect(disabledTooltip(d, 'folder', 'f0')).toBe('Not checked: status checks are Off for folder Untitled');
    expect(disabledTooltip(d, 'tab', 't2')).toBe('Not checked: status checks are Off for tab Untitled');
    expect(levelNameIn([dash], 'folder', 'f2')).toBe('Untitled');
    expect(levelNameIn([dash], 'tab', 't2')).toBe('Untitled');
    expect(disabledTooltip(d, 'invalid', 'l1')).toBe("Not checked: the status check setting of Plex can't be read. Open its dialog and set Status check to On or Off.");
  });
  it('where a transfer put tiles: a nameless folder is "Untitled", one no longer there "a folder"', () => {
    everyLine('where a transfer put tiles, a nameless folder', placeName(dash, 't', 'f0'));
    everyLine('where a transfer put tiles, a folder no longer there', placeName(dash, 't', 'gone'));
    expect(placeName(dash, 't', 'f0')).toBe('Lab › Main › Untitled');
    expect(placeName(dash, 't', 'gone')).toBe('Lab › Main › a folder');
  });
});
