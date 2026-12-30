import { folderMinCells } from '#lib/layout/geometry.ts';
import type { FolderItem } from '#lib/types/layout.ts';

/** The smallest open box of an empty folder whose tiles are `contentSize`: folderMinCells with nothing in it (the shared cases' `minOpen`). */
export function minOpenFolderCells(contentSize: unknown): { w: number; h: number } {
  return folderMinCells({ kind: 'folder', id: 'empty', name: 'empty', folder: { contentSize, items: [] } } as unknown as FolderItem);
}
