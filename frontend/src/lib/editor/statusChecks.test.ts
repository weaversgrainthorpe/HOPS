import { describe, it, expect } from 'vitest';
import checkableCases from '../../../../backend/internal/store/testdata/checkable_tile_cases.json';
import gateCases from '../../../../backend/internal/store/testdata/status_checks_cases.json';
import {
  dashboardBase, isCheckableTile, tileSetting, gateSetting, gatesAbove, gatePlace, levelNameIn,
  disabledTooltip, tileMayBeChecked
} from './statusChecks';
import type { TreeDashboard } from '$lib/types/layout';

describe('gatesAbove', () => {
  const base = (global: boolean, dashboard: boolean) => ({ dashboardId: 'd', global, dashboard });
  it('all Enabled: null (allowed)', () => {
    expect(gatesAbove(base(true, true), { id: 't', stopsStatusChecks: false }, [{ id: 'f0' }])).toBeNull();
  });
  it('names the outermost Disabled gate and counts the rest', () => {
    expect(gatesAbove(base(false, false), { id: 't', stopsStatusChecks: true }, [{ id: 'f0', folder: { stopsStatusChecks: true } }])).toEqual({
      source: 'global', sourceId: '', more: 3
    });
    expect(gatesAbove(base(true, true), { id: 't' }, [{ id: 'f0', folder: { stopsStatusChecks: true } }, { id: 'f1', folder: { stopsStatusChecks: true } }])).toEqual({
      source: 'folder', sourceId: 'f0', more: 1
    });
  });
  it('the dashboard dialog leaves its own gate out', () => {
    expect(gatesAbove(base(true, false), null, [], true)).toBeNull();
    expect(gatesAbove(base(false, false), null, [], true)).toEqual({ source: 'global', sourceId: '', more: 0 });
  });
  it('unknown base: undefined, never a guess', () => {
    expect(gatesAbove(null, { id: 't' }, [])).toBeUndefined();
    expect(gatesAbove(null, { id: 't', stopsStatusChecks: true }, [])).toBeUndefined();
  });
});

describe('the settings as the dialogs see them', () => {
  it("tile: On only when its link's statusCheck is true; false, or no link part, is Off", () => {
    expect(tileSetting({ link: { statusCheck: true } })).toBe('on');
    expect(tileSetting({ link: { statusCheck: false } })).toBe('off');
    expect(tileSetting({ link: {} })).toBe('off');
    expect(tileSetting({})).toBe('off');
  });
  it('gate: only false is Disabled', () => {
    expect(gateSetting(undefined)).toBe('enabled');
    expect(gateSetting(null)).toBe('enabled');
    expect(gateSetting(true)).toBe('enabled');
    expect(gateSetting(false)).toBe('disabled');
    expect(gateSetting('yes')).toBe('invalid');
  });
  it('tileMayBeChecked: On, never Off', () => {
    expect(tileMayBeChecked({ link: { statusCheck: true } })).toBe(true);
    expect(tileMayBeChecked({ link: { statusCheck: false } })).toBe(false);
    expect(tileMayBeChecked({})).toBe(false);
  });
});

describe('level names and the badge tooltip', () => {
  const dash = {
    id: 'd', name: 'Home', path: '/h', position: 0, adminOnly: false, revision: 1,
    tabs: [{ id: 't', name: 'Main', stopsStatusChecks: false, items: [
      { kind: 'folder', id: 'f0', name: 'Media', folder: { open: true, items: [{ kind: 'link', id: 'x', name: 'Plex' }], showTitle: true, stopsStatusChecks: false }, placement: { x: 0, y: 0, w: 2, h: 2 } }
    ] }]
  } as unknown as TreeDashboard;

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
    expect(gatePlace('folder', '  ')).toBe('for folder Untitled');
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

// The twin of Go's store.Checkable: the checker skips notes, script tiles and links with no address. Beyond the
// shared cases: what the wire form can't hold (no kind, an address that isn't text).
describe('isCheckableTile', () => {
  it.each([
    [{ link: { url: 'http://a' } }, false],
    [{ kind: 'link', link: { url: 7 } }, false],
    [{ kind: 'note', link: { url: 'http://a' } }, false],
    [{}, false]
  ])('%j → %s', (tile, want) => {
    expect(isCheckableTile(tile as never)).toBe(want);
  });
});

// THE checkable-tile rule's shared cases, run by the server's tests too (decision 16):
// backend/internal/store/testdata/checkable_tile_cases.json.
describe('isCheckableTile: the shared cases (checkable_tile_cases.json)', () => {
  it("gives the server's answer for every case", () => {
    expect(checkableCases.cases.length).toBeGreaterThan(0);
    for (const c of checkableCases.cases) expect(isCheckableTile(c.tile as never), JSON.stringify(c.tile)).toBe(c.want);
  });
});

// THE gate rule's shared cases, run by the server's store.CheckedTiles test too (decision 16):
// backend/internal/store/testdata/status_checks_cases.json (conventions in its README). gatesAbove names the
// outermost Disabled gate; with none, the tile's own setting decides.
describe('gatesAbove and tileSetting: the shared gate cases (status_checks_cases.json)', () => {
  it('has cases', () => expect(gateCases.length).toBeGreaterThan(0));
  it.each(gateCases.map((c) => [c.name, c] as const))('%s', (_name, c) => {
    const base = { dashboardId: 'd', global: c.global, dashboard: c.dashboard };
    const tab = { id: 't', stopsStatusChecks: !c.tab };
    const folders = c.folders.map((enabled, i) => ({ id: `f${i}`, folder: { stopsStatusChecks: !enabled } }));
    const block = gatesAbove(base, tab, folders);
    const got = block
      ? { on: false, source: block.source as string, sourceId: block.sourceId }
      : { on: tileSetting({ link: { statusCheck: c.tile } }) === 'on', source: 'tile', sourceId: 'x' };
    const want = c.want as { on: boolean; source: string; sourceIdx?: number };
    const wantId =
      want.source === 'folder' ? `f${want.sourceIdx}` : ({ global: '', dashboard: 'd', tab: 't', tile: 'x' } as Record<string, string>)[want.source];
    expect(got).toEqual({ on: want.on, source: want.source, sourceId: wantId });
  });
});
