/**
 * Drag hit-testing. Every container the editing renderer draws registers the geometry it was
 * drawn with (the ContainerMetrics from geometry.ts — the one sizing source), keyed by its
 * `data-container-id` element. A hit test asks the DOM which element is under the pointer
 * (elementFromPoint), climbs to the nearest registered container that is not inside a dragged
 * node, and reports the pointer's offset from that container's content-box origin. Converting
 * that offset to cells is resolveDrop's job (pointToCell / the metrics), so there is no second
 * sizing path. Layout is read here only — the drag controller calls this once per animation frame.
 */
import type { ContainerMetrics } from '#lib/layout/geometry.ts';
import type { ContainerRef } from '../treeOps';

export interface ContainerInfo {
  ref: ContainerRef;
  /** The metrics the container was RENDERED with (hit-testing uses rendered geometry). */
  metrics: ContainerMetrics;
  /** How it is drawn right now: a tab's grid, a folder's ordered flow, or phone stacking. */
  layout: 'grid' | 'flow' | 'stacked';
}

export interface HitResult {
  /** The container under the pointer, with its content-box origin in viewport px; null = none. */
  container: (ContainerInfo & { left: number; top: number }) | null;
  /** Pointer offset in px from the container's content-box origin. */
  dx: number;
  dy: number;
  /** The (non-dragged) node directly under the pointer inside that container, if any (merge). */
  nodeId?: string;
  /** That node's RENDERED box in px from the container's content origin (a collapsed folder = one Medium tile). */
  node?: { id: string; left: number; top: number; width: number; height: number };
  /**
   * Item drags only (set by the drag controller's frame, not by hitTest): the item under the dragged
   * item's VISUAL centre (the ghost's centre), viewport px; null = none there. Absent = the centre is
   * the pointer, so `node` is that item. The merge / into-folder zone is judged by this.
   */
  centreNode?: { id: string; left: number; top: number; width: number; height: number } | null;
  /** A tab under the pointer (its `data-drag-tab` button, or anything in its `data-drag-tabbox`), with the button's viewport box. */
  tabId?: string;
  tabRect?: { left: number; top: number; width: number; height: number };
  /** The tab bar itself (`data-drag-tabbar`) is under the pointer, between or after the tabs. */
  tabBar?: boolean;
  /**
   * Inside the tab bar: every tab's box (`data-drag-tabbox`: the tab button plus its controls), in
   * bar order, viewport px. Tab reorder resolves to the nearest gap from these.
   */
  tabBoxes?: { id: string; left: number; top: number; width: number; height: number }[];
  /** A drag-breadcrumb crumb under the pointer (`data-drag-crumb`: "tab:<id>"). */
  crumb?: string;
  /**
   * A STACKED container (phones): the rendered boxes of its own items (its direct `data-node-id`
   * children, minus dragged ones) in px from its content origin, in DOM (= reading) order. A drop
   * goes before / after the nearest one.
   */
  stackBoxes?: { id: string; left: number; top: number; width: number; height: number }[];
  /** A STACKED container: the dragged item under the pointer (it stays drawn in its place), px as above: a drop there puts it back. */
  stackOwn?: { id: string; left: number; top: number; width: number; height: number };
  /** The scrollable panel (`data-drag-scroll`) holding the container, for auto-scroll. */
  scroller?: Element;
  /**
   * The one-row tab rail (`data-drag-tabrail`) under the pointer: a tab, the bar, or its scroll
   * arrows. Held near either end, the drag scrolls its strip (the `data-drag-tabbar` inside it).
   */
  tabRail?: Element;
  /**
   * open folders (Folder.svelte), never one being dragged. Its title bar (`data-folder-bar`: the
   * folder it is; a folder open in place has its own): a drop there goes in at the end.
   */
  folderBar?: { folderId: string; rect: Box };
  /** The page bar's ‹ / › (`data-page-bar`) of the folder showing `folderId` at `page` (PageNav draws ‹ only
   *  where there is a page before, › only where there is one after: its spacers carry no data-page-bar). */
  pageBar?: { folderId: string; dir: 'prev' | 'next'; page: number };
  /**
   * A folder's page (a `flow` container inside `data-folder-page`): the page shown, its size, how many
   * items it draws, and the RENDERED boxes of those not dragged (px from the container's content
   * origin, DOM = order). The drop's place in the order comes from these (targets.flowIndex).
   */
  /** `start`: the page's first item in the folder's order (pages hold whole items, so not always page x perPage). */
  flowPage?: {
    folderId: string; page: number; perPage: number; start?: number; count: number; boxes: (Box & { id: string })[];
    /** Dragged items a drag left out of this folder's flow (`data-folder-out`): its page counts without them. */
    out?: string[];
  };
  /** An open folder's body with nothing drawn in it (an empty folder): that folder, and the body's box for the cue. */
  emptyFolder?: { folderId: string; rect: Box };
  /**
   * Every item (`data-node-id`) the point is inside, innermost first, never a dragged one: a folder a drag
   * opened stays open while the drag is within it (Task 6).
   */
  within?: string[];
  /** The open folders the point is inside as drawn open (their body or title bar: `data-folder-id`, `data-folder-bar`). */
  withinOpen?: string[];
  /** Item drags only (the frame's): `within` / `withinOpen` at the dragged item's visual centre. */
  centreWithin?: string[];
  centreWithinOpen?: string[];
}

type Box = { left: number; top: number; width: number; height: number };

export interface HitEnv {
  elementFromPoint(x: number, y: number): Element | null;
  /** Every element at the point, topmost first (optional: without it a resize handle is not looked through). */
  elementsFromPoint?(x: number, y: number): Element[];
  rectOf(el: Element): { left: number; top: number; width?: number; height?: number };
}

export const domHitEnv: HitEnv = {
  elementFromPoint: (x, y) => (typeof document !== 'undefined' ? document.elementFromPoint(x, y) : null),
  elementsFromPoint: (x, y) => (typeof document !== 'undefined' && document.elementsFromPoint ? document.elementsFromPoint(x, y) : []),
  rectOf: (el) => el.getBoundingClientRect()
};

const registry = new WeakMap<Element, ContainerInfo>();

export function registerContainer(el: Element, info: ContainerInfo): void {
  registry.set(el, info);
}

/** The geometry a container element was drawn with, while it is drawn. */
export function registeredContainer(el: Element): ContainerInfo | undefined {
  return registry.get(el);
}

export function unregisterContainer(el: Element): void {
  registry.delete(el);
}

/** Svelte action for a container element: keeps its rendered geometry registered. */
export function dropContainer(el: HTMLElement, info: ContainerInfo) {
  registerContainer(el, info);
  return {
    update(next: ContainerInfo) {
      registerContainer(el, next);
    },
    destroy() {
      unregisterContainer(el);
    }
  };
}

const NO_HIT: HitResult = { container: null, dx: 0, dy: 0 };

/** What is under viewport point (x, y), ignoring the dragged nodes and everything inside them. */
export function hitTest(x: number, y: number, dragged: ReadonlySet<string>, env: HitEnv = domHitEnv): HitResult {
  let start: Element | null = env.elementFromPoint(x, y);
  if (!start) return NO_HIT;
  // An item being dragged over a resize handle is over what the handle covers (a folder's own tile, its
  // padding), not over the handle: an inner folder's handles lie inside its edge, over its own tiles (round 4, m2).
  if (dragged.size > 0 && start.closest('[data-resize]') && env.elementsFromPoint) {
    const beneath = env.elementsFromPoint(x, y).find((el) => !el.closest('[data-resize]'));
    if (beneath) start = beneath;
  }
  // Navigation targets outside any container: a breadcrumb crumb, a tab button, the tab bar.
  const crumbEl = start.closest('[data-drag-crumb]');
  if (crumbEl) return { ...NO_HIT, crumb: crumbEl.getAttribute('data-drag-crumb') ?? '' };
  // The tab rail: the bar (its scrolling strip) plus the scroll arrows beside it. An arrow, or the
  // rail's own gap, is the tab bar too: only the visible part of the row counts there, so a tab
  // dropped on an arrow goes to the visible end of the row beside it, never next to a hidden tab.
  const rail = start.closest('[data-drag-tabrail]') ?? undefined;
  const inBar = start.closest('[data-drag-tabbar]');
  const bar = inBar ?? rail?.querySelector('[data-drag-tabbar]') ?? null;
  const visible = !inBar && bar ? env.rectOf(bar) : null;
  const railOf = (): Pick<HitResult, 'tabRail'> => (rail ? { tabRail: rail } : {});
  // A tab is its whole box (`data-drag-tabbox`: the button plus its controls and padding), so a
  // control drawn over the button never hides the tab from a drop (real-browser bug).
  const tabBox = start.closest('[data-drag-tabbox]');
  const tabEl =
    start.closest('[data-drag-tab]') ?? (tabBox?.getAttribute('data-drag-tabbox') ? tabBox.querySelector('[data-drag-tab]') : null);
  const boxes = (): Pick<HitResult, 'tabBoxes'> => {
    if (!bar) return {};
    return {
      tabBoxes: Array.from(bar.querySelectorAll('[data-drag-tabbox]')).flatMap((b) => {
        const r = env.rectOf(b);
        const box = { id: b.getAttribute('data-drag-tabbox') ?? '', left: r.left, top: r.top, width: r.width ?? 0, height: r.height ?? 0 };
        if (!visible) return [box];
        // Clipped to the strip's visible box; a tab scrolled out of view is no target.
        const left = Math.max(box.left, visible.left);
        const right = Math.min(box.left + box.width, visible.left + (visible.width ?? 0));
        return right > left ? [{ ...box, left, width: right - left }] : [];
      })
    };
  };
  if (tabEl) {
    const r = env.rectOf(tabEl);
    return {
      ...NO_HIT,
      tabId: tabEl.getAttribute('data-drag-tab') ?? '',
      tabRect: { left: r.left, top: r.top, width: r.width ?? 0, height: r.height ?? 0 },
      ...boxes(),
      ...railOf()
    };
  }
  if (bar) return { ...NO_HIT, tabBar: true, ...boxes(), ...railOf() };
  // Climb out of the outermost dragged node: a dragged folder never targets its own content.
  for (let e: Element | null = start; e; e = e.parentElement) {
    const id = e.getAttribute('data-node-id');
    if (id !== null && dragged.has(id)) start = e.parentElement;
  }
  if (!start) return NO_HIT;
  const within: string[] = [];
  const withinOpen: string[] = [];
  for (let e: Element | null = start; e; e = e.parentElement) {
    const id = e.getAttribute('data-node-id');
    if (id !== null && !within.includes(id)) within.push(id);
    const open = e.getAttribute('data-folder-bar') ?? e.getAttribute('data-folder-id');
    if (open !== null && !withinOpen.includes(open)) withinOpen.push(open);
  }
  const box = (el: Element): Box => {
    const r = env.rectOf(el);
    return { left: r.left, top: r.top, width: r.width ?? 0, height: r.height ?? 0 };
  };
  // An open folder's own targets: its title bar (the nearest: a folder open in place has its own), its page bar.
  const nav: Pick<HitResult, 'folderBar' | 'pageBar'> = {};
  const barEl = start.closest('[data-folder-bar]');
  if (barEl) nav.folderBar = { folderId: barEl.getAttribute('data-folder-bar') ?? '', rect: box(barEl) };
  const pageBtn = start.closest('[data-page-bar]');
  const pageOf = pageBtn?.closest('[data-folder-page]');
  if (pageBtn && pageOf) {
    nav.pageBar = {
      folderId: pageOf.getAttribute('data-folder-id') ?? '',
      dir: pageBtn.getAttribute('data-page-bar') === 'prev' ? 'prev' : 'next',
      page: Number(pageOf.getAttribute('data-folder-page'))
    };
  }
  let cEl = start.closest('[data-container-id]');
  // A container element is only as tall as the rows its items fill, but it is DRAWN in a larger
  // space (`data-drop-area`: the canvas panel, an open folder's body). That
  // whole space is the container's: the canvas below the last row is the canvas, and a folder's
  // empty space below its items is that folder — never "not allowed", never the folder's parent.
  // An area nested deeper than the container found (a folder body inside the canvas) wins.
  const area = start.closest('[data-drop-area]');
  if (area && (!cEl || !area.contains(cEl))) {
    const own = area.querySelector('[data-container-id]');
    if (own && registry.has(own)) cEl = own;
    // An open folder's body with nothing drawn in it is that folder, never the canvas under it.
    else if (area.hasAttribute('data-folder-id')) {
      return { ...NO_HIT, ...nav, within, withinOpen, emptyFolder: { folderId: area.getAttribute('data-folder-id') ?? '', rect: box(area) } };
    }
  }
  const info = cEl ? registry.get(cEl) : undefined;
  if (!cEl || !info) return { ...NO_HIT, ...nav, within, withinOpen };
  let nodeId: string | undefined;
  const nEl = start.closest('[data-node-id]');
  if (nEl && cEl.contains(nEl) && nEl !== cEl) nodeId = nEl.getAttribute('data-node-id') ?? undefined;
  const r = env.rectOf(cEl);
  const out: HitResult = { container: { ...info, left: r.left, top: r.top }, dx: x - r.left, dy: y - r.top, ...nav, within, withinOpen };
  if (nodeId !== undefined && nEl) {
    out.nodeId = nodeId;
    const nr = env.rectOf(nEl);
    out.node = { id: nodeId, left: nr.left - r.left, top: nr.top - r.top, width: nr.width ?? 0, height: nr.height ?? 0 };
  }
  if (info.layout === 'stacked') {
    out.stackBoxes = [];
    for (const k of Array.from(cEl.children)) {
      const id = k.getAttribute('data-node-id');
      if (id === null) continue;
      const kr = box(k);
      const at = { id, left: kr.left - r.left, top: kr.top - r.top, width: kr.width, height: kr.height };
      if (!dragged.has(id)) out.stackBoxes.push(at);
      else if (x >= kr.left && x < kr.left + kr.width && y >= kr.top && y < kr.top + kr.height) out.stackOwn = at;
    }
  }
  const shown = info.layout === 'flow' ? cEl.closest('[data-folder-page]') : null;
  if (shown) {
    let count = 0;
    const boxes: (Box & { id: string })[] = [];
    for (const k of Array.from(cEl.children)) {
      const id = k.getAttribute('data-node-id');
      if (id === null) continue;
      count++;
      if (dragged.has(id)) continue;
      const kr = box(k);
      boxes.push({ id, left: kr.left - r.left, top: kr.top - r.top, width: kr.width, height: kr.height });
    }
    const left = shown.getAttribute('data-folder-out');
    out.flowPage = {
      ...(left ? { out: left.split(' ').filter(Boolean) } : {}),
      folderId: shown.getAttribute('data-folder-id') ?? '',
      page: Number(shown.getAttribute('data-folder-page')),
      perPage: Number(shown.getAttribute('data-folder-per-page')),
      ...(shown.hasAttribute('data-folder-page-start') ? { start: Number(shown.getAttribute('data-folder-page-start')) } : {}),
      count,
      boxes
    };
  }
  const scroller = cEl.closest('[data-drag-scroll]');
  if (scroller) out.scroller = scroller;
  return out;
}
