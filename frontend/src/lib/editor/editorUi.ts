/**
 * Which editor menu or dialog is open. The editing renderer (ContainerView,
 * Folder), the toolbar and the keyboard ask for one here; EditorDialogs
 * (mounted once by Dashboard in edit mode) renders it. Display state only:
 * the edits themselves go through editorActions → editSession.apply.
 */
import { writable, get } from 'svelte/store';
import type { ContainerRef } from './treeOps';
import type { Cell } from './editorActions';

export type EditorDialog =
  /** id set: edit that tile; otherwise a new tile going into `to` (at `cell` if free). */
  | { kind: 'tile'; id?: string; to?: ContainerRef; cell?: Cell }
  | { kind: 'folder'; id?: string; to?: ContainerRef; cell?: Cell }
  /** Move or copy items (`ids`), or whole tabs (`tabIds`, Task 18: the destination is a dashboard). */
  | { kind: 'movecopy'; ids: string[]; tabIds?: string[] }
  /** Edit a tab of the draft (TabEditModal, mounted by Dashboard). */
  | { kind: 'tab'; id: string };

export const editorDialog = writable<EditorDialog | null>(null);

export type MenuTarget =
  | { kind: 'node'; id: string }
  | { kind: 'container'; ref: ContainerRef; cell?: Cell }
  /** A tab in the tab bar: Edit, Select, Select everything on…, Select all tabs, then the tabs' actions (Move or copy to…, Duplicate, Delete). */
  | { kind: 'tab'; id: string };

export interface MenuRequest {
  x: number;
  y: number;
  target: MenuTarget;
}

export const editorMenu = writable<MenuRequest | null>(null);

/**
 * The editing canvas is in the phone (stacked) layout: no resize handles;
 * the toolbar shows a one-line hint; on a phone (480 px and narrower, phoneScreen) each tile and folder
 * shows one ⋯ (its menu) in place of its pencil, and its tick box only while something is ticked (Task 91). TabCanvas sets it while editing.
 */
export const canvasStacked = writable(false);

export function openDialog(d: EditorDialog): void {
  editorMenu.set(null);
  editorDialog.set(d);
}

export function openMenu(m: MenuRequest): void {
  editorMenu.set(m);
}

/**
 * A tab the editor asks the dashboard to show (after a menu Duplicate shows the copy). Dashboard
 * takes it (and clears it); a request for a tab it does not have is reported, never dropped.
 */
export const showTabRequest = writable<string | null>(null);

/**
 * Where an add or paste without a target goes: the tab root (folders open in place on the
 * tab, so there is no "top" folder to prefer; the menu's "Add here" names a folder explicitly).
 */
export function currentContainer(tabId: string): ContainerRef {
  return { tabId };
}

/**
 * True when `target` belongs to `el` itself rather than to an item (or nested container) inside
 * it: the closest [data-node-id] at or above the target is not inside `el`. Used so a long-press
 * opens only the innermost menu.
 */
export function ownsTarget(el: Element, target: EventTarget | null): boolean {
  if (!(target instanceof Element)) return false;
  const n = target.closest('[data-node-id]');
  return !n || n === el || !el.contains(n);
}

/** Opens item `id`'s menu just below the button that asked for it (a phone's ⋯, Task 91). */
export function openNodeMenuAt(button: Element, id: string): void {
  const r = button.getBoundingClientRect();
  openMenu({ x: r.left, y: r.bottom + 4, target: { kind: 'node', id } });
}

/** Viewport position for a menu opened from the keyboard (no pointer position): the element's corner. */
export function menuPointFor(e: MouseEvent, el: Element): { x: number; y: number } {
  if (e.clientX || e.clientY) return { x: e.clientX, y: e.clientY };
  const r = el.getBoundingClientRect();
  return { x: r.left + Math.min(24, r.width / 2), y: r.top + Math.min(24, r.height / 2) };
}
