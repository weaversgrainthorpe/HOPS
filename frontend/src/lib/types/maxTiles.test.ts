import { describe, it, expect } from 'vitest';
import shared from '../../../../backend/internal/configdoc/testdata/max_tiles.json';
import { DEFAULT_MAX_TILES, MAX_TILES_LIMIT } from './layout';
import { maxTilesOf } from '#lib/layout/inPlace.ts';
import type { FolderItem } from './layout';

// THE maxTiles limit and default, shared with the Go verifier (configdoc.MaxTilesLimit,
// testdata/max_tiles.json): what the server accepts, the client reads as stored.
describe('maxTiles twins (testdata/max_tiles.json)', () => {
  const f = (cols: number, rows: number) => ({ kind: 'folder', id: 'f', folder: { items: [], maxTiles: { cols, rows }, open: false, showTitle: true, stopsStatusChecks: false } }) as unknown as FolderItem;
  it('limit and default agree with the server', () => {
    expect(MAX_TILES_LIMIT).toBe(shared.limit);
    expect(DEFAULT_MAX_TILES).toEqual(shared.default);
  });
  it('every value the server accepts is read as stored; one past it is the default', () => {
    expect(maxTilesOf(f(shared.limit, 1))).toEqual({ cols: shared.limit, rows: 1 });
    expect(maxTilesOf(f(1, shared.limit))).toEqual({ cols: 1, rows: shared.limit });
    expect(maxTilesOf(f(shared.limit + 1, 1))).toEqual({ cols: shared.default.cols, rows: 1 });
  });
});
