import { writable, readonly, get, type Readable, type Writable } from 'svelte/store';

/**
 * The height (px) each box's notes strip is drawn at, as measured on the page (Folder.svelte measures
 * it with the canvas's one observer). The box's growth (and, in edit mode, its page) uses the larger of
 * this and folderNotes' estimate, so a strip is never cut off by its box, whatever its text wraps to.
 * A viewing measurement only: never saved.
 */
type Strips = Record<string, number>;
const stores = new Map<string, Writable<Strips>>();
function storeOf(dashboardId: string): Writable<Strips> {
  let s = stores.get(dashboardId);
  if (!s) stores.set(dashboardId, (s = writable<Strips>({})));
  return s;
}

export function noteStripsFor(dashboardId: string): Readable<Strips> {
  return readonly(storeOf(dashboardId));
}

/** Record a box's strip as drawn (0 or less: it has none). Unchanged values write nothing. */
export function setNoteStrip(dashboardId: string, folderId: string, px: number): void {
  const st = storeOf(dashboardId);
  const cur = get(st);
  const v = Number.isFinite(px) && px > 0 ? Math.ceil(px) : 0;
  if ((cur[folderId] ?? 0) === v) return;
  const next = { ...cur };
  if (v === 0) delete next[folderId];
  else next[folderId] = v;
  st.set(next);
}

/** Test hook. */
export function resetNoteStripsForTests(): void {
  stores.clear();
}
