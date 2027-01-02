/**
 * The menu of a container's empty space (a tab, or an open folder's page): Add tile here, Add folder here,
 * Paste here. ContainerView opens it on the container itself; the whole editing panel of the dashboard opens it
 * for the tab, as the tab's grid is only as tall as its tiles (the same space a drop uses: hitTest data-drop-area).
 */
import { pointToCell } from '#lib/layout/geometry.ts';
import { registeredContainer, type ContainerInfo } from './drag/hitTest.ts';
import { menuPointFor, openMenu, ownsTarget } from './editorUi.ts';

/** Opens it at viewport (x, y). `fromPointer`: on a tab's grid, what is added goes at that place. */
export function openContainerMenu(el: HTMLElement, info: ContainerInfo, x: number, y: number, fromPointer: boolean): void {
  let cell: { x: number; y: number } | undefined;
  if (fromPointer && info.layout === 'grid') {
    const r = el.getBoundingClientRect();
    cell = pointToCell(info.metrics, x - r.left, y - r.top);
  }
  openMenu({ x, y, target: { kind: 'container', ref: info.ref, ...(cell ? { cell } : {}) } });
}

/** The tab drawn in `panel`: the first container in it. None while the layout is being refreshed. */
function tabIn(panel: HTMLElement): { el: HTMLElement; info: ContainerInfo } | null {
  const el = panel.querySelector<HTMLElement>('[data-container-id]');
  const info = el ? registeredContainer(el) : undefined;
  return el && info ? { el, info } : null;
}

/** Right-click (or the keyboard's menu key) on the editing panel, outside everything drawn on the tab. */
export function onPanelMenu(e: MouseEvent): void {
  const panel = e.currentTarget as HTMLElement;
  const tab = tabIn(panel);
  if (!tab) return;
  e.preventDefault();
  const pt = menuPointFor(e, panel);
  openContainerMenu(tab.el, tab.info, pt.x, pt.y, !!(e.clientX || e.clientY));
}

/** Touch press and hold on the editing panel (pressMenu), outside everything drawn on the tab. */
export function onPanelPress(panel: HTMLElement | null, x: number, y: number, target: EventTarget | null): void {
  const tab = panel && ownsTarget(panel, target) ? tabIn(panel) : null;
  if (tab) openContainerMenu(tab.el, tab.info, x, y, true);
}
