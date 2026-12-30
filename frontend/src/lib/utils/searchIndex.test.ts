import { describe, it, expect } from 'vitest';
import { buildSearchIndex, rankSearch, hostOf } from './searchIndex';
import type { TreeConfig } from '#lib/types/layout.ts';

const tile = (id: string, name: string, extra: any = {}): any => ({ kind: 'link', id, name, link: { url: 'http://x.test/' + id, statusCheck: false }, ...extra });
const folder = (id: string, name: string, children: any[], extra: any = {}): any => ({
  kind: 'folder', id, name, ...extra, folder: { open: true, items: children, showTitle: true, stopsStatusChecks: false, ...extra.folder }
});

// Media (minimised, paged) > Downloads > Sonarr, on tab "Media"; plus a flat tab.
const doc = (): TreeConfig => ({
  dashboards: [
    {
      id: 'd1', name: 'Home', path: '/home', position: 0, adminOnly: false, revision: 1,
      tabs: [
        { id: 't0', name: 'Main', stopsStatusChecks: false, items: [tile('a', 'Alpha', { description: 'the first one' })] },
        {
          id: 't1', name: 'Media',
          items: [
            folder('dl', 'Downloads', [
              ...Array.from({ length: 30 }, (_, i) => tile('f' + i, 'Filler ' + i)),
              folder('sub', 'Sub', [tile('sonarr', 'Sonarr', { link: { url: 'https://tv.example.org:8989/app', statusCheck: false } })])
            ], { folder: { open: false }, paging: { perPage: 10 } })
          ]
        }
      ]
    },
    { id: 'd2', name: 'Lab', path: '/lab', position: 0, adminOnly: false, revision: 1, tabs: [{ id: 'u', name: 'Bench', stopsStatusChecks: false, items: [tile('o', 'Other')] }] }
  ]
} as unknown as TreeConfig);

describe('buildSearchIndex', () => {
  it('indexes tiles at any depth, inside minimised and paged folders, with the path text', () => {
    const idx = buildSearchIndex(doc(), 'd1');
    const s = idx.find((r) => r.id === 'sonarr')!;
    expect(s.kind).toBe('tile');
    expect(s.path).toBe('Media › Downloads › Sub › Sonarr');
    expect(s.folderIds).toEqual(['dl', 'sub']);
    expect(s.tabId).toBe('t1');
    expect(idx.filter((r) => r.kind === 'tile').length).toBe(1 + 30 + 1); // Alpha, 30 fillers, Sonarr
  });
  it('indexes each tab: its own id, its name as the path, no folders', () => {
    const idx = buildSearchIndex(doc(), 'd1');
    expect(idx.filter((r) => r.kind === 'tab').map((r) => [r.id, r.tabId, r.path, r.folderIds])).toEqual([
      ['t0', 't0', 'Main', []],
      ['t1', 't1', 'Media', []]
    ]);
    expect(buildSearchIndex(doc()).filter((r) => r.kind === 'tab').map((r) => r.dashboardName)).toEqual(['Home', 'Home', 'Lab']);
  });
  it('indexes folders as results too; a folder\'s own chain ends with itself', () => {
    const idx = buildSearchIndex(doc(), 'd1');
    const sub = idx.find((r) => r.id === 'sub')!;
    expect(sub.kind).toBe('folder');
    expect(sub.path).toBe('Media › Downloads › Sub');
    expect(sub.folderIds).toEqual(['dl', 'sub']);
    expect(idx.find((r) => r.id === 'dl')!.folderIds).toEqual(['dl']);
  });
  it('scopes to one dashboard, or covers all when none is given', () => {
    expect(buildSearchIndex(doc(), 'd1').some((r) => r.id === 'o')).toBe(false);
    expect(buildSearchIndex(doc()).some((r) => r.id === 'o')).toBe(true);
  });
  it('tolerates junk nodes', () => {
    const d = doc();
    (d.dashboards[0].tabs![0].items as any).push(null, 5, { kind: 'tile' });
    expect(() => buildSearchIndex(d, 'd1')).not.toThrow();
  });
});

describe('hostOf', () => {
  it('extracts the host, empty for junk', () => {
    expect(hostOf('https://tv.example.org:8989/app')).toBe('tv.example.org:8989');
    expect(hostOf('nonsense')).toBe('');
    expect(hostOf(undefined)).toBe('');
  });
});

describe('rankSearch', () => {
  const idx = () => buildSearchIndex(doc(), 'd1');
  it('matches name, description and URL host', () => {
    expect(rankSearch(idx(), 'sonarr', 50).items.map((r) => r.id)).toContain('sonarr');
    expect(rankSearch(idx(), 'first one', 50).items.map((r) => r.id)).toEqual(['a']);
    expect(rankSearch(idx(), 'example.org', 50).items.map((r) => r.id)).toEqual(['sonarr']);
  });
  it('ranks exact name, then prefix, then contains, then host/description', () => {
    const items = buildSearchIndex({
      dashboards: [{ id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 1, tabs: [{ id: 't', name: 'T', stopsStatusChecks: false, items: [
        tile('1', 'my plex box'), tile('2', 'Other', { description: 'plex notes' }), tile('3', 'Plexus'), tile('4', 'Plex'),
        tile('5', 'Z', { link: { url: 'http://plex.lan/', statusCheck: false } })
      ] }] }]
    } as unknown as TreeConfig);
    expect(rankSearch(items, 'plex', 50).items.map((r) => r.id)).toEqual(['4', '3', '1', '5', '2']);
  });
  it('with a grouping: best match first; on a tie, the current dashboard, then dashboard order', () => {
    const dash = (id: string, kids: any[]) => ({ id, name: id, path: '/' + id, position: 0, adminOnly: false, revision: 1, tabs: [{ id: id + 't', name: 'T', items: kids }] });
    const items = buildSearchIndex({
      dashboards: [
        dash('lab', [tile('labExact', 'Plex'), tile('labHost', 'Q', { link: { url: 'http://plex.lan/', statusCheck: false } })]),
        dash('home', [tile('homeHost', 'Z', { link: { url: 'http://plex.home/', statusCheck: false } }), tile('homeContains', 'my plex')]),
        dash('garage', [tile('garageContains', 'old plex'), tile('garageExact', 'plex')])
      ]
    } as unknown as TreeConfig);
    const group = { first: 'home', order: ['garage', 'home', 'lab'] };
    expect(rankSearch(items, 'plex', 50, group).items.map((r) => r.id)).toEqual([
      'garageExact', 'labExact', // exact names (score 0): garage before lab by dashboard order
      'homeContains', 'garageContains', // contains: home (current) first, then garage
      'homeHost', 'labHost' // host matches: home first
    ]);
    // Without a grouping: unchanged (score, then layout order).
    expect(rankSearch(items, 'plex', 50).items.map((r) => r.id)).toEqual([
      'labExact', 'garageExact', 'homeContains', 'garageContains', 'labHost', 'homeHost'
    ]);
  });
  it('tabs rank by the same rules: an exact tab name beats a partial tile match', () => {
    const items = buildSearchIndex({
      dashboards: [{ id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 1, tabs: [
        { id: 'tA', name: 'Main', stopsStatusChecks: false, items: [tile('sh', 'Shapes demo'), folder('fo', 'More shapes', [])] },
        { id: 'tS', name: 'Shapes', stopsStatusChecks: false, items: [] }
      ] }]
    } as unknown as TreeConfig);
    const r = rankSearch(items, 'shapes', 50);
    expect(r.items.map((i) => [i.kind, i.id])).toEqual([['tab', 'tS'], ['tile', 'sh'], ['folder', 'fo']]);
    expect(r.counts).toEqual({ tab: 1, folder: 1, tile: 1 });
  });
  it('tabs: on a tie, this dashboard first, then dashboard order', () => {
    const dash = (id: string) => ({ id, name: id, path: '/' + id, position: 0, adminOnly: false, revision: 1, tabs: [{ id: id + 'T', name: 'Shapes', items: [] }] });
    const items = buildSearchIndex({ dashboards: [dash('lab'), dash('home'), dash('garage')] } as unknown as TreeConfig);
    const group = { first: 'home', order: ['garage', 'home', 'lab'] };
    expect(rankSearch(items, 'shapes', 50, group).items.map((r) => r.id)).toEqual(['homeT', 'garageT', 'labT']);
  });
  it('a type filter keeps only those kinds; counts still count every kind', () => {
    const items = buildSearchIndex(doc(), 'd1');
    const r = rankSearch(items, 'm', 50, undefined, new Set(['tile'] as const));
    expect(r.items.every((i) => i.kind === 'tile')).toBe(true);
    expect(r.counts.tab).toBe(2); // Main, Media
    expect(r.total).toBe(r.counts.tile);
  });
  it('caps the results and ignores an empty query', () => {
    const capped = rankSearch(idx(), 'filler', 5);
    expect(capped.items).toHaveLength(5);
    expect(capped.total).toBe(30);
    expect(rankSearch(idx(), '  ', 5)).toEqual({ items: [], total: 0, counts: { tab: 0, folder: 0, tile: 0 } });
  });
});
