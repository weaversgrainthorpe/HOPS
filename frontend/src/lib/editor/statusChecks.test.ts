import { describe, it, expect } from 'vitest';
import checkableCases from '../../../../backend/internal/configdoc/testdata/checkable_tile_cases.json';
import {
  dashboardBase, isCheckableTile, tileSetting, gateSetting, gatesAbove, gatePlace, levelNameIn,
  disabledTooltip, tileMayBeChecked
} from './statusChecks';
import type { LayoutDashboard } from '$lib/types/layout';

describe('gatesAbove', () => {
  const base = (global: boolean, dashboard: boolean) => ({ dashboardId: 'd', global, dashboard });
  it('all Enabled: null (allowed)', () => {
    expect(gatesAbove(base(true, true), { id: 't', statusChecksEnabled: true }, [{ id: 'f0', statusChecksEnabled: null }])).toBeNull();
  });
  it('names the outermost Disabled gate and counts the rest', () => {
    expect(gatesAbove(base(false, false), { id: 't', statusChecksEnabled: false }, [{ id: 'f0', statusChecksEnabled: false }])).toEqual({
      source: 'global', sourceId: '', more: 3
    });
    expect(gatesAbove(base(true, true), { id: 't' }, [{ id: 'f0', statusChecksEnabled: false }, { id: 'f1', statusChecksEnabled: false }])).toEqual({
      source: 'folder', sourceId: 'f0', more: 1
    });
  });
  it('the dashboard dialog leaves its own gate out', () => {
    expect(gatesAbove(base(true, false), null, [], true)).toBeNull();
    expect(gatesAbove(base(false, false), null, [], true)).toEqual({ source: 'global', sourceId: '', more: 0 });
  });
  it('unknown base: undefined, unless an invalid gate already decides', () => {
    expect(gatesAbove(null, { id: 't' }, [])).toBeUndefined();
    expect(gatesAbove(null, { id: 't', statusChecksEnabled: 'no' }, [])).toEqual({ source: 'invalid', sourceId: 't', more: 0 });
  });
});

describe('the settings as the dialogs see them', () => {
  it('tile: On only for enabled true; null, false and absent are Off', () => {
    expect(tileSetting({ statusCheck: { type: 'http', enabled: true } })).toBe('on');
    expect(tileSetting({ statusCheck: { type: 'http', enabled: false } })).toBe('off');
    expect(tileSetting({ statusCheck: { type: 'http', enabled: null } })).toBe('off');
    expect(tileSetting({})).toBe('off');
    expect(tileSetting({ statusCheck: null })).toBe('off');
    expect(tileSetting({ statusCheck: { type: 'http' } })).toBe('off');
    expect(tileSetting({ statusCheck: { type: 'http', enabled: 'yes' } })).toBe('invalid');
    expect(tileSetting({ statusCheck: 'on' })).toBe('invalid');
  });
  it('gate: only false is Disabled', () => {
    expect(gateSetting(undefined)).toBe('enabled');
    expect(gateSetting(null)).toBe('enabled');
    expect(gateSetting(true)).toBe('enabled');
    expect(gateSetting(false)).toBe('disabled');
    expect(gateSetting('yes')).toBe('invalid');
  });
  it('tileMayBeChecked: On or invalid (the badge says why), never Off', () => {
    expect(tileMayBeChecked({ statusCheck: { enabled: true } })).toBe(true);
    expect(tileMayBeChecked({ statusCheck: { enabled: 'yes' } })).toBe(true);
    expect(tileMayBeChecked({ statusCheck: { enabled: null } })).toBe(false);
    expect(tileMayBeChecked({})).toBe(false);
  });
});

describe('level names and the badge tooltip', () => {
  const dash = {
    id: 'd', name: 'Home', path: '/h', revision: 1,
    tabs: [{ id: 't', name: 'Main', root: { columns: 24, children: [
      { kind: 'folder', id: 'f0', name: 'Media', display: 'expanded', placement: { x: 0, y: 0, w: 2, h: 2 },
        content: { children: [{ kind: 'tile', id: 'x', name: 'Plex' }] } }
    ] } }]
  } as unknown as LayoutDashboard;

  it('finds each level by id', () => {
    expect(levelNameIn([dash], 'global', '')).toBe('Settings');
    expect(levelNameIn([dash], 'dashboard', 'd')).toBe('Home');
    expect(levelNameIn([dash], 'tab', 't')).toBe('Main');
    expect(levelNameIn([dash], 'folder', 'f0')).toBe('Media');
    expect(levelNameIn([dash], 'invalid', 'x')).toBe('Plex');
  });
  it('an id it cannot find is still named (by id), never blank', () => {
    expect(levelNameIn([dash], 'folder', 'gone')).toBe('a folder that is no longer on this dashboard');
  });
  it('gatePlace', () => {
    expect(gatePlace('global', undefined)).toBe('in Settings › Global settings');
    expect(gatePlace('tab', 'Main')).toBe('for tab Main');
    expect(gatePlace('folder', '  ')).toBe('for an untitled folder');
  });
  it('tooltip from the source', () => {
    expect(disabledTooltip([dash], 'dashboard', 'd')).toBe('Not checked: status checks are Off for dashboard Home');
    expect(disabledTooltip([dash], 'folder', 'f0')).toBe('Not checked: status checks are Off for folder Media');
    expect(disabledTooltip([dash], 'global', '')).toBe('Not checked: status checks are Off in Settings › Global settings');
    expect(disabledTooltip([dash], 'invalid', 'f0')).toBe("Not checked: the status check setting of Media can't be read. Open its dialog and set Status check to On or Off.");
    expect(disabledTooltip([dash], 'tile', 'x')).toBe('Status check is Off for this tile');
    expect(disabledTooltip([dash], undefined, undefined)).toBe('Status check is Off for this tile');
  });
});

// The twin of Go's configdoc.IsCheckableTile (same cases): the checker skips notes and URL-less tiles.
describe('isCheckableTile', () => {
  it.each([
    [{ url: 'http://a' }, true],
    [{ type: 'link', url: 'http://a' }, true],
    [{ type: 'note', url: 'http://a' }, false],
    [{ type: 'sshScript', url: 'http://a' }, false],
    [{ type: 'note' }, false],
    [{ url: '' }, false],
    [{}, false],
    [{ url: 7 }, false],
    [null, false]
  ])('%j → %s', (tile, want) => {
    expect(isCheckableTile(tile as never)).toBe(want);
  });
});

// THE checkable-tile rule's shared cases, run by the server's tests too (decision 16):
// backend/internal/configdoc/testdata/checkable_tile_cases.json.
describe('isCheckableTile: the shared cases (checkable_tile_cases.json)', () => {
  it("gives the server's answer for every case", () => {
    expect(checkableCases.cases.length).toBeGreaterThan(0);
    for (const c of checkableCases.cases) expect(isCheckableTile(c.tile as never), JSON.stringify(c.tile)).toBe(c.want);
  });
});
