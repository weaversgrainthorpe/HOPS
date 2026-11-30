// Shared fixtures for the editor component tests (not shipped: only *.test.ts import it).
import { get } from 'svelte/store';
import { expect, vi } from 'vitest';
import { config, layoutStale } from '$lib/stores/config';
import { begin, session, resetEditSessionForTests } from '$lib/stores/editSession';
import { clearSelection } from '$lib/stores/nodeSelection';
import { clearNodeClipboard } from '$lib/stores/nodeClipboard';
import { resetFolderViewsForTests } from '$lib/stores/folderView';
import { canvasStacked, editorDialog, editorMenu } from '$lib/editor/editorUi';
import { confirmModalState, closeConfirmModal } from '$lib/stores/confirmModal';
import { toast } from '$lib/stores/toast';
import { LAYOUT_VERSION } from '$lib/layout/geometry';
import type { Config } from '$lib/types';
import type { FolderNode, LayoutDashboard, LayoutNode, Placement } from '$lib/types/layout';

/**
 * A placement written in 3.1's 24-column cells, doubled onto the 48-column grid (as 3.2 converts every
 * 3.1 layout); w and h default to a Medium tile's span (2 x 2 there, 4 x 4 here).
 */
export const p = (x: number, y: number, w = 2, h = 2, z?: number): Placement =>
  z === undefined ? { x: 2 * x, y: 2 * y, w: 2 * w, h: 2 * h } : { x: 2 * x, y: 2 * y, w: 2 * w, h: 2 * h, z };
/** A placement as given, in 48-column cells. */
export const cells = (x: number, y: number, w: number, h: number): Placement => ({ x, y, w, h });
/** A tile; `pl` only on a tab (a tile inside a folder has no placement). */
export const tile = (id: string, pl?: Placement, extra: Record<string, unknown> = {}): LayoutNode =>
  ({
    kind: 'tile', id, name: id.toUpperCase(), url: 'http://x.test', icon: '', openMode: 'newtab', size: 'medium',
    order: 0, ...(pl ? { placement: pl } : {}), ...extra
  }) as unknown as LayoutNode;
/** A folder (Medium, Medium contents, ordered children); `pl` only on a tab. */
export const folder = (id: string, pl: Placement | undefined, children: LayoutNode[], over: Partial<FolderNode> = {}): FolderNode => ({
  kind: 'folder', id, name: id.toUpperCase(), display: 'expanded', size: 'medium', contentSize: 'medium',
  ...(pl ? { placement: pl } : {}), content: { children },
  ...over
});

/**
 * d1 (48 columns, Medium tiles 4 x 4): tab t1 (a, b, folder f1 [x], minimised folder
 * c1 [y]) and tab t2 (fa, fb).
 */
export function home(): LayoutDashboard {
  return {
    id: 'd1', name: 'Home', path: '/home', position: 0, revision: 5,
    header: { centerTitle: 'Saved title' },
    tabs: [
      { id: 't1', name: 'Main', root: { columns: 48, children: [
        tile('a', p(0, 0)), tile('b', p(2, 0)),
        folder('f1', p(0, 2, 8, 6), [tile('x')]),
        folder('c1', p(10, 2, 4, 4), [tile('y')], { display: 'collapsed' })
      ] } },
      { id: 't2', name: 'Two', root: { columns: 48, children: [
        tile('fa', p(0, 0)), tile('fb', p(4, 0))
      ] } }
    ]
  };
}

export function other(): LayoutDashboard {
  return { id: 'o', name: 'Other', path: '/other', position: 0, revision: 2, tabs: [
    { id: 'ot', name: 'OT', root: { columns: 48, children: [tile('o1', p(0, 0))] } }
  ] };
}

export function setLayout(dashes: LayoutDashboard[] = [home(), other()], extra: Partial<Config> = {}): void {
  config.set({ schemaVersion: 3, layoutVersion: LAYOUT_VERSION, dashboards: dashes, ...extra } as Config);
}

export function resetEditor(): void {
  if (get(confirmModalState).isOpen) closeConfirmModal(false);
  resetEditSessionForTests();
  layoutStale.set(false);
  clearSelection();
  clearNodeClipboard();
  resetFolderViewsForTests();
  editorDialog.set(null);
  editorMenu.set(null);
  canvasStacked.set(false);
  toast.clear();
}

export function startSession(id = 'd1'): void {
  begin(id);
  if (get(session)?.dashboardId !== id) throw new Error('session did not start');
}

export const draft = (): LayoutDashboard => get(session)!.draft;

export function nodeIn(d: LayoutDashboard, id: string): LayoutNode | undefined {
  const walk = (c: LayoutNode[]): LayoutNode | undefined => {
    for (const n of c) {
      if (n.id === id) return n;
      if (n.kind === 'folder') {
        const r = walk(n.content.children);
        if (r) return r;
      }
    }
    return undefined;
  };
  for (const t of d.tabs) {
    const r = walk(t.root.children);
    if (r) return r;
  }
  return undefined;
}

/** Answer the open confirm dialog. */
export async function answerConfirm(ok: boolean): Promise<void> {
  for (let i = 0; i < 20 && !get(confirmModalState).isOpen; i++) await new Promise((r) => setTimeout(r, 0));
  closeConfirmModal(ok);
  await new Promise((r) => setTimeout(r, 0));
}

export class FakeRO {
  cb: ResizeObserverCallback;
  constructor(cb: ResizeObserverCallback) { this.cb = cb; }
  observe(el: Element) {
    this.cb([{ target: el, contentRect: { width: 1440 } } as unknown as ResizeObserverEntry], this as unknown as ResizeObserver);
  }
  unobserve() {}
  disconnect() {}
}

/**
 * The dialogs edit the draft only: no request at all, except the status-check row's reads of the
 * gates above (GET: the dashboard's settings and the global settings), and a tile badge's status
 * read (GET).
 */
export function noRequestsButSettingsRead(spy: ReturnType<typeof vi.fn>): void {
  const other = spy.mock.calls.filter(([url, init]) => {
    const method = ((init as RequestInit | undefined)?.method ?? 'GET').toUpperCase();
    return !(method === 'GET' && /\/api\/(settings|dashboards\/[^/]+\/(settings|unknown-fields)|status\/[^/]+)$/.test(String(url)));
  });
  expect(other).toEqual([]);
}
