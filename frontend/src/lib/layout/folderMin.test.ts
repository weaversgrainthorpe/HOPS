import { describe, it, expect } from 'vitest';
import cases from '../../../../backend/internal/store/testdata/folder_min_cases.json';
import { folderMinCells } from './geometry';
import { minOpenFolderCells } from '../../test/minOpenFolder';
import type { FolderItem } from '#lib/types/layout.ts';

// THE open-folder minimum table (wire form), shared with the Go twin (store.FolderMinCells). Conventions:
// backend/internal/store/testdata/folder_min_cases.README.md.
describe('folder minimum (shared Go/TS cases)', () => {
  it('has cases', () => {
    expect(cases.minOpen.length).toBeGreaterThan(0);
    expect(cases.folders.length).toBeGreaterThan(0);
  });
  for (const c of cases.minOpen) {
    it(`an empty folder of ${String(c.contentSize)} tiles`, () => {
      expect(minOpenFolderCells(c.contentSize)).toEqual(c.want);
    });
  }
  for (const c of cases.folders) {
    it(c.name, () => {
      const f = c.folder as unknown as FolderItem;
      expect(folderMinCells(f)).toEqual(c.min);
    });
  }
});
