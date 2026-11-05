<script lang="ts">
  /**
   * THE folder : one component draws every folder, everywhere, in view and edit
   * mode, on the tab and on a phone.
   * - minimised: a tile of the folder's own size (on a tab, at the top-left of the space it keeps;
   *   inside a folder, at its own size or that folder's one size) with its name and up to four (2 x 2)
   *   or nine (3 x 3) child icons;
   * - open: a box with a title bar (name or breadcrumb, edit handle in edit mode, minimise), ONE page
   *   of its items, each at its own size or all at its contents size (itemSizing), placed at the
   *   in-place engine's slots (only the current page is drawn, Tenet 4) and a page bar only when
   *   there is more than one page;
   * - drilled: a folder inside a folder — every opened sub-folder level is an inset box inside
   *   the last (its own colour), and only the innermost box holds a page. Every box's title bar is the
   *   top folder's: its name on the left, the same minimise on the right (on an inset box it
   *   returns it to its tile in the parent: up one level). An outer box's title goes back up to that level.
   * Click, Enter, the menu's "Open" and Restore all open a folder in place: nothing pops over.
   * Page and drill-down are this browser's memory (folderView), never saved to the layout.
   * The drag (hitTest) reads data-folder-id / data-folder-page / data-folder-per-page /
   * data-folder-page-start (the page shown and its first item: a drop goes at the pointer's place in
   * it), data-folder-bar (the title bar: a drop goes at the end of the folder shown), data-page-bar
   * ("prev" / "next": held, it flips the page) and data-crumb (the folder id an outer box's title bar
   * goes back to: held, it goes up; a drop goes at its end). Only the innermost box's bar is data-folder-bar; inset boxes carry
   * data-nested-folder, never data-node-id (they are levels of this folder, not items).
   */
  import { getContext, tick, untrack } from 'svelte';
  import type { FolderNode, LayoutDashboard, LayoutTab } from '$lib/types/layout';
  import type { CanvasPlan, ContainerMetrics } from '$lib/layout/geometry';
  import {
    FOLDER_CHROME, NESTED_CHROME, NESTED_LEVEL_Y_PX, NO_ROOM_NOTE_PX, folderFlowMetrics, folderTabRect, hasTab, isFolderShape, nestedContentBox,
    nestedPaging, nodeBox, folderMinCells, openFolderContentBox, phoneFlowMetrics, phonePaging, previewChildren, shapeOf, sizeSpan
  } from '$lib/layout/geometry';
  import { pagedFolder } from '$lib/layout/inPlace';
  import { deriveFolderColours, outlineText } from '$lib/layout/folderColours';
  import { miniTabLabel, shapeParts, tabWantPx } from '$lib/layout/folderShapePaths';
  import TileContent from './TileContent.svelte';
  import FolderShape from './FolderShape.svelte';
  import { FOLDER_ICON, minimisedShowsOwnIcon } from '$lib/layout/folderIcon';
  import Icon from '@iconify/svelte';
  import ColoredIcon from '../ColoredIcon.svelte';
  import ContainerView from './ContainerView.svelte';
  import {
    FOLDER_VIEW_CONTEXT, clearFolderView, differsFromSaved, drillTo, folderNavFor, pageReveal, resolveDrill,
    setFolderDrill, setFolderPage, setFolderView, takePageReveal, type FolderViewContext
  } from '$lib/stores/folderView';
  import { selectedNodes, toggleNode } from '$lib/stores/nodeSelection';
  import { editorMenu, openDialog, openMenu, menuPointFor, type MenuTarget } from '$lib/editor/editorUi';
  import { get } from 'svelte/store';
  import { displaySize, makeFolderBigEnough, setDisplay } from '$lib/editor/editorActions';
  import { playDrill, playFolderToggle, playPageSlide } from '$lib/editor/drag/flourishes';
  import { drag, dragSource } from '$lib/editor/drag/dragController';
  import { crumbDwellKey, pageDwellKey } from '$lib/editor/drag/targets';
  import { COLLAPSED_HINT } from '$lib/editor/resize';
  import { hoverCard, folderHoverContent } from '$lib/utils/hoverCard';
  import { focusFolderControl } from '$lib/utils/overlayActions';
  import ResizeHandles from '../editor/ResizeHandles.svelte';
  import EditHandle from '../editor/EditHandle.svelte';
  import BackgroundFailedBadge from '../background/BackgroundFailedBadge.svelte';

  interface Props {
    folder: FolderNode;
    /** Grid placement CSS from the container it sits in. */
    style?: string;
    plan: CanvasPlan;
    dashboard: LayoutDashboard;
    tab: LayoutTab;
    /** Folders enclosing this one (outermost first); does not include `folder`. */
    folderChain: FolderNode[];
    /** Metrics of the container this folder sits in; every inner size derives from them. */
    parent: ContainerMetrics;
    /** An item on another folder's page: always its minimised tile; opening it drills in. */
    item?: boolean;
    /** Edit mode: a click selects (a minimised folder: and opens), double-click / the handle edits, right-click = item menu. */
    editing?: boolean;
    /** Rows this folder is drawn taller on this screen outside edit mode (render-only, never saved; 0 = as stored). */
    screenExtraRows?: number;
  }
  let { folder, style = '', plan, dashboard, tab, folderChain, parent, item = false, editing = false, screenExtraRows = 0 }: Props = $props();

  const minimised = $derived(item || folder.display === 'collapsed');

  // ---- editing: select, edit, menu, drag (as every item)
  const selected = $derived(editing && $selectedNodes.has(folder.id));
  function select(e: MouseEvent) {
    e.preventDefault();
    e.stopPropagation(); // an enclosing folder must not select itself too
    toggleNode(folder.id, e.ctrlKey || e.metaKey);
  }
  /**
   * The menu for a press at `at`: anywhere in an open folder's body (empty space below its items too)
   * is the shown folder's contents, so it gets the same Add tile / Add folder / Paste menu as the
   * space between its items; the folder's bar and frame get the folder's own menu.
   */
  function menuTarget(at: EventTarget | Element | null): MenuTarget {
    const body = !minimised && at instanceof Element ? at.closest('.folder-body') : null;
    return body
      ? { kind: 'container', ref: { tabId: tab.id, folderId: current.id } }
      : { kind: 'node', id: folder.id };
  }
  function menu(e: MouseEvent) {
    e.preventDefault();
    e.stopPropagation();
    cancelPendingOpen(); // the menu is the answer to this press, never also an open
    openMenu({ ...menuPointFor(e, e.currentTarget as Element), target: menuTarget(e.target) });
  }
  /** Touch long-press released without moving: the same menu as a right-click there. */
  const pressed = (x: number, y: number) => {
    cancelPendingOpen();
    openMenu({ x, y, target: menuTarget(document.elementFromPoint(x, y)) });
  };
  /** Every item edits the same way: the handle and a double-click open the folder dialog. */
  const edit = () => openDialog({ kind: 'folder', id: folder.id });
  const dragging = $derived(editing && ($drag?.ids.includes(folder.id) ?? false));
  /** In edit mode a control's click (and double-click) is its own: it never also selects or edits the folder. */
  function own(e: Event) {
    if (editing) e.stopPropagation();
  }

  // ---- this viewer's remembered view and the saved default (TabCanvas has already applied the view)
  const views = getContext<FolderViewContext | undefined>(FOLDER_VIEW_CONTEXT);
  const remembered = $derived(views?.remembered(folder.id));
  const saved = $derived(views?.saved(folder.id) ?? folder.display);
  const showRestore = $derived(!editing && !item && !!views && differsFromSaved(saved, remembered));
  /** The folder's name in its controls' labels, as an inset box's ("Untitled folder" when it shows none). */
  const boxName = $derived(folder.showTitle === false || !folder.name?.trim() ? 'Untitled folder' : folder.name);
  /** Its description, for screen readers (the hover popup shows it too; the popup itself is hidden from them). */
  const descId = $props.id();
  const hasDesc = $derived(!!folder.description?.trim());

  /** The clicked control is about to unmount: hand focus to whatever replaces it. */
  async function thenFocus() {
    await tick();
    focusFolderControl(folder.id);
  }

  /**
   * Open in place (click, Enter, the menu's Open): a sub-folder on a page drills in (this browser's
   * memory, in view and edit mode alike); a folder on the tab opens into the space it kept — in edit
   * mode that is its saved default (undoable, as Minimise there), else this viewer's view.
   */
  function open() {
    if (item) {
      // The inner box zooms forward from this tile; the open folder holding it recedes slightly.
      if (folderChain[0]) playDrill(dashboard.id, folder.id, folderChain[0].id, 'in');
      drillTo(dashboard.id, [...folderChain.map((f) => f.id), folder.id]);
      return;
    }
    playFolderToggle(dashboard.id, folder.id, 'open'); // it grows from its tile into its box
    if (editing) setDisplay(folder.id, 'expanded');
    else setFolderView(dashboard.id, folder.id, 'expanded');
    void thenFocus();
  }
  function minimise(e: Event) {
    own(e);
    playFolderToggle(dashboard.id, folder.id, 'minimise'); // it shrinks back into its tile
    if (editing) setDisplay(folder.id, 'collapsed');
    else setFolderView(dashboard.id, folder.id, 'collapsed');
    void thenFocus();
  }
  function restore(e: Event) {
    own(e);
    playFolderToggle(dashboard.id, folder.id, minimised ? 'open' : 'minimise');
    clearFolderView(dashboard.id, folder.id);
    void thenFocus();
  }
  /**
   * A click on the minimised tile opens it (click, Enter, the menu's Open — in edit mode
   * too). In edit mode a double-click edits it instead, so the open waits out the
   * double-click: the dblclick cancels it, and a double-click never also opens. Edit mode also
   * selects a folder on the tab at once (its outline shows; it is then the open box); a sub-folder on
   * a page drills in and is not selected (it would be a selection nobody can see). Ctrl/Cmd/Shift
   * only changes the selection, as on every item.
   */
  const OPEN_AFTER_DOUBLE_CLICK_MS = 300;
  let pendingOpen: ReturnType<typeof setTimeout> | null = null;
  function cancelPendingOpen() {
    if (pendingOpen !== null) clearTimeout(pendingOpen);
    pendingOpen = null;
  }
  $effect(() => () => cancelPendingOpen());
  function onTileClick(e: MouseEvent) {
    if (!editing) {
      open();
      return;
    }
    if (e.ctrlKey || e.metaKey || e.shiftKey) {
      select(e);
      return;
    }
    e.preventDefault();
    e.stopPropagation(); // an enclosing folder must not select itself too
    if (e.detail > 1) return; // the second click of a double-click: its dblclick edits
    // A menu is open: this click is the release of the long-press (or right-press) that opened it —
    // a tablet sends one after the long-press. A real new tap first presses outside the menu, which
    // closes it. So it neither opens nor selects.
    if (get(editorMenu) !== null) return;
    if (!item) toggleNode(folder.id, false);
    cancelPendingOpen();
    pendingOpen = setTimeout(() => {
      pendingOpen = null;
      open();
    }, OPEN_AFTER_DOUBLE_CLICK_MS);
  }
  function onTileKey(e: KeyboardEvent) {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      open();
    }
  }

  // ---- look: the folder's shape is drawn by FolderShape behind its content, in every state. Its
  // colour look applies to the SHAPE only, never to the tiles inside.
  const showTitle = $derived(folder.showTitle !== false);
  /** Tab shapes put the name on the tab and the controls at the top-right of the body. */
  const tabbed = $derived(hasTab(folder.shape));
  const tabPos = $derived(folder.tabPosition === 'centre' || folder.tabPosition === 'right' ? folder.tabPosition : 'left');
  /**
   * The text colour on a look: the one rule (deriveFolderColours, the same Auto choice as tiles) for every
   * look with a fill; Light and Dark are used as chosen, with a colour or without. An outline is
   * see-through, so Auto is the theme's text (what shows through; there is no fill to contrast with).
   * With no colour of its own the theme surface is drawn, so Auto is the theme's text token, set on the
   * folder (never inherited from a coloured folder around it).
   */
  function lookText(f: FolderNode): string | undefined {
    if (shapeOf(f.shape) === 'folder-outline') return outlineText(f.textColor);
    return deriveFolderColours(f.color, f.textColor).text;
  }
  const textColor = $derived(lookText(folder) ?? 'inherit');
  /** Never silent: a stored look or colour that can't be drawn says so in edit mode. */
  function lookProblems(f: FolderNode): { unknownShape: string | null; unreadableColour: boolean } {
    return {
      unknownShape: f.shape !== undefined && !isFolderShape(f.shape) ? String(f.shape) : null,
      unreadableColour: deriveFolderColours(f.color, f.textColor).invalid
    };
  }
  const problems = $derived(lookProblems(folder));
  /**
   * Never silent: a tab-level folder STORED below its smallest open box (imported, converted, or saved
   * before the minimum — edits can't make one) is flagged in edit mode, with a one-click fix.
   */
  const belowMin = $derived.by(() => {
    // A minimised folder is drawn as its own-size tile (applyFolderViews shrinks its placement), so its
    // open box is not what is drawn: it is checked when opened, and the note never covers the tile.
    if (!editing || item || minimised || !folder.placement) return null;
    const m = folderMinCells(folder);
    const p = folder.placement;
    return p.w < m.w || p.h < m.h ? m : null;
  });
  /** The width a tab's label asks for: its name (and icon); an untitled tab asks for none. */
  function wantOf(f: FolderNode, compact = false): number {
    return f.showTitle === false ? 0 : tabWantPx(f.name ?? '', !!(f.iconUrl || f.icon), compact);
  }

  // ---- minimised tile: a compact version of its shape (measured: its size depends on where it is)
  let tileW = $state(0);
  let tileH = $state(0);
  /**
   * A tab shape's name goes IN its tab, as when the folder is open (same font, icon and ellipsis), when the
   * tile is tall enough for a readable tab (folderShapePaths.miniTabLabel); the body then holds only the
   * preview. An untitled folder, or a tile too short, keeps its name in the body (as a Rounded tile does).
   */
  const miniLabel = $derived(tabbed && tileH > 0 && folder.showTitle !== false ? miniTabLabel(tileH) : null);
  /** The tab the name asks for: its open-tab width (tabWantPx at 14 px) scaled to the tab's font. */
  const miniTab = $derived(miniLabel ? { heightPx: miniLabel.tabPx, wantPx: (wantOf(folder) * miniLabel.fontPx) / 14 } : null);
  const miniParts = $derived(
    tabbed
      ? shapeParts(folder.shape, folder.tabPosition, 'minimised', { widthPx: tileW || 120, heightPx: tileH || 120 }, miniTab?.wantPx, miniTab?.heightPx)
      : null
  );
  /** A tab shape's tile lays its content out on the front panel, below the tab. */
  const miniFrontPx = $derived(miniParts ? miniParts.frontRect.topPx : 0);
  const previews = $derived(previewChildren(folder));
  /** Its 3 × 3 preview (minimisedIcon 'contents9'); otherwise 2 × 2. */
  const nine = $derived(folder.minimisedIcon === 'contents9');
  const itemCount = $derived(Array.isArray(folder.content?.children) ? folder.content.children.length : 0);
  // Children exist but none can be drawn: say so, never "Empty folder" (no silent failures).
  const unreadable = $derived(previews.length === 0 && itemCount > 0);
  /**
   * The size it is drawn at: its own on a tab and on the page of a folder whose items are each at their
   * own size; on a one-size folder's page, that folder's contents size.
   */
  const shownSize = $derived(displaySize(folder, item && folderChain.length > 0 ? folderChain[folderChain.length - 1] : undefined));
  /** A Small or Small+ tile (Small's text rules): its notes are short ones. */
  const small = $derived(shownSize === 'small' || shownSize === 'smallplus');
  /**
   * A minimised folder set to "A folder icon" shows it large instead of its items' icons: its own icon,
   * or a plain folder icon when none is set.
   */
  const ownIcon = $derived(minimisedShowsOwnIcon(folder));
  /** The own icon's uploaded image that failed to load: a folder glyph stands in (never an empty face). */
  let ownIconFailed = $state<string | null>(null);
  const collapsedLabel = $derived(
    `${folder.name}, folder with ${itemCount} ${itemCount === 1 ? 'item' : 'items'}` +
      (unreadable ? " (can't display its contents)" : '')
  );

  // ---- open: drill-down, the page model and the page shown (one geometry source: geometry.ts)
  const nav = $derived(folderNavFor(dashboard.id));
  const drilled = $derived(minimised ? [] : resolveDrill(folder, $nav.drill[folder.id]));
  const current = $derived(drilled.length > 0 ? drilled[drilled.length - 1] : folder);
  const chainShown = $derived([...folderChain, folder, ...drilled]);
  /** How many inset boxes deep the page is drawn (0 = this folder's own body). */
  const levels = $derived(drilled.length);
  const kids = $derived(Array.isArray(current.content?.children) ? current.content.children : []);
  // On a phone an open folder spans the stacked canvas (its width and the viewport come with the plan:
  // no extra observer, Tenet 4) and its items are the phone tab's tiles; on a tab it fills the box it
  // keeps and its items are tab cells at its contents size. One page model each (geometry.ts).
  const stacked = $derived(plan.kind === 'stacked' || !folder.placement);
  const phoneCanvasPx = $derived(plan.kind === 'stacked' ? (plan.widthPx ?? 0) : 0);
  // The open box: its content inset is its shape's (shapeInset), so a tab shape's page is the tab
  // allowance shorter than Rounded's.
  const openBoxWidthPx = $derived(stacked ? phoneCanvasPx : nodeBox(folder.placement!, parent).widthPx);
  const contentWidthPx = $derived(
    stacked
      ? Math.max(0, phoneCanvasPx - FOLDER_CHROME.padXPx)
      : openFolderContentBox(nodeBox(folder.placement!, parent), folder.shape, folder.tabPosition).widthPx
  );
  /** Where the open folder's tab and its name sit (the same rect FolderShape draws). */
  const topTab = $derived(
    tabbed ? folderTabRect(folder.shape, folder.tabPosition, { widthPx: openBoxWidthPx, heightPx: 0 }, wantOf(folder)) : null
  );
  /** A nested level's box (level k fills the body of level k - 1) and its tab. */
  function nestedTab(f: FolderNode, k: number) {
    const widthPx = Math.max(0, contentWidthPx - (k - 1) * NESTED_CHROME.padXPx);
    return folderTabRect(f.shape, f.tabPosition, { widthPx, heightPx: 0 }, wantOf(f, true));
  }
  // The innermost box's content width: one inset box (NESTED_CHROME) comes off each level.
  const innerWidthPx = $derived(Math.max(0, contentWidthPx - levels * NESTED_CHROME.padXPx));
  const asked = $derived($nav.page[current.id] ?? 0);
  const phone = $derived(
    stacked
      ? phonePaging(
          innerWidthPx,
          phoneCanvasPx,
          {
            widthPx: plan.kind === 'stacked' ? (plan.viewportWidthPx ?? phoneCanvasPx) : 0,
            // Each inset level's tab allowance, bar and padding come off the screen a page may use.
            heightPx:
              plan.kind === 'stacked'
                ? Math.max(0, (plan.viewportHeightPx ?? 0) - levels * NESTED_LEVEL_Y_PX - (tabbed ? FOLDER_CHROME.tabPx : 0))
                : 0
          },
          current.contentSize,
          kids.length,
          asked
        )
      : null
  );
  /** Nothing opens in place yet: an inner folder still drills in (its tile on the page). */
  const noneOpen = () => null;
  // The page on a tab is the in-place engine's (pagedFolder): whole items in order, each at its own size
  // or the folder's one size, at their slots on the tab's cells; a one-size folder pages exactly as 3.1.
  // Its notes (a box below its minimum, a drilled level with no room) are the contents-size model's.
  const openContent = $derived(stacked ? null : openFolderContentBox(nodeBox(folder.placement!, parent), folder.shape, folder.tabPosition));
  const flowPage = $derived(openContent ? pagedFolder(current, nestedContentBox(openContent, levels), parent.unitPx, noneOpen, asked) : null);
  const paging = $derived.by(() => {
    if (phone) return { ...phone, noRoom: false, noRoomInside: false, starts: null };
    const g = nestedPaging(openContent!, levels, current.contentSize, parent.unitPx, kids.length, asked);
    const p = flowPage!;
    const paged = { ...g, pages: p.pages, page: p.page, start: p.start, end: p.end, pageBar: p.pageBar, starts: p.starts };
    if (current.itemSizing !== 'own') return paged;
    // An own-size level draws its page whenever its box holds one cell: an item too big for it is drawn
    // smaller inside it and named (tooBig below). Below one cell nothing can be drawn unclipped, so it
    // says so as a one-size level does: "Too small" on the folder's own body, or "Not enough room" in
    // the innermost box when its body can hold that note, else on the folder's own body.
    const inner = nestedContentBox(openContent!, levels);
    const cant = inner.widthPx + 0.5 < parent.unitPx || inner.heightPx + 0.5 < parent.unitPx;
    const bodyPx = openContent!.heightPx - levels * NESTED_LEVEL_Y_PX + 2 * NESTED_CHROME.padPx;
    const deep = levels > 0;
    return {
      ...paged, tooSmall: !deep && cant, noRoom: deep && cant, noRoomInside: deep && cant && bodyPx + 0.5 >= NO_ROOM_NOTE_PX
    };
  });
  const metrics = $derived(
    phone ? phoneFlowMetrics(phone, innerWidthPx) : { ...folderFlowMetrics(paging, parent.unitPx, innerWidthPx), columns: flowPage!.cols }
  );
  const pageKids = $derived(kids.slice(paging.start, paging.end));
  /**
   * Never silent: an item on this page too big for the box (a box stored before it came in, or
   * narrower on this screen) is drawn smaller inside it (pagedFolder), and the box says which.
   */
  const tooBig = $derived.by(() => {
    const scaled = flowPage?.scaled ?? [];
    // No page is drawn (no room at all): that note says so instead.
    if (scaled.length === 0 || paging.noRoom || (paging.tooSmall && levels === 0)) return null;
    const name = (scaled[0] as { name?: unknown }).name;
    const first = `“${typeof name === 'string' && name.trim() ? name : 'Untitled'}”`;
    return scaled.length === 1 ? first : `${first} and ${scaled.length - 1} more`;
  });
  /** The page item `idx` is on. */
  function pageOfItem(idx: number): number {
    if (!paging.starts) return Math.floor(idx / paging.perPage);
    let p = 0;
    while (p + 1 < paging.starts.length && paging.starts[p + 1] <= idx) p++;
    return p;
  }
  /** Outside edit mode the box has grown as far as it can (screenGrowth), and a viewer can't resize it. */
  const noRoomNote = $derived(editing ? 'Not enough room — make the folder bigger.' : 'Not enough room to show this folder.');
  const pageNumbers = $derived(paging.pages <= 7 ? Array.from({ length: paging.pages }, (_, i) => i) : []);
  /** The dwell a drag is holding over this folder's page arrows or crumbs (shown, so the hold is visible). */
  const holdingKey = $derived(editing ? ($drag?.dwell?.key ?? null) : null);

  function goPage(e: Event, n: number) {
    own(e);
    const p = Math.min(Math.max(0, n), paging.pages - 1);
    const from = paging.page;
    setFolderPage(dashboard.id, current.id, p);
    // The new page slides in from the side it comes from (next from the right); a jump slides once.
    if (p !== from) playPageSlide(dashboard.id, current.id, p > from ? 1 : -1);
  }
  /** Back up to that level (0 = this folder itself): an inset box's minimise, or an outer box's title. */
  function goUp(e: Event, level: number) {
    own(e);
    // The box left shrinks back into its tile in the level above; the folder comes forward again.
    const leaving = drilled[level];
    if (leaving) playDrill(dashboard.id, leaving.id, folder.id, 'up');
    setFolderDrill(dashboard.id, folder.id, drilled.slice(0, level).map((f) => f.id));
  }
  /** An inset box's bar is that sub-folder: its right-click / long-press menu is the sub-folder's. */
  function subMenu(e: MouseEvent, id: string) {
    e.preventDefault();
    e.stopPropagation();
    openMenu({ ...menuPointFor(e, e.currentTarget as Element), target: { kind: 'node', id } });
  }
  /**
   * An inset box's bar grabbed: the sub-folder is dragged as the tile it is on its parent's
   * page — that parent's item size (a phone tab column there), centred on the pointer — never as the
   * wide bar, so the ghost and the drop it aims are the sub-folder's own.
   */
  function grabbedTile(x: number, y: number, parentFolder: FolderNode, sub: FolderNode) {
    const side = stacked ? (phone?.itemPx ?? 120) : sizeSpan(displaySize(sub, parentFolder)) * parent.unitPx;
    return { left: x - side / 2, top: y - side / 2, width: side, height: side };
  }
  /**
   * An inset box's minimise: it returns to its tile in the parent — up one level, this
   * browser's memory (in edit mode too, never the draft). Focus goes to that tile (or, when it is on
   * another page of the parent, to the folder's own control).
   */
  function minimiseSub(e: Event, k: number, id: string) {
    goUp(e, k - 1);
    void tick().then(() => {
      const tile = Array.from(document.querySelectorAll<HTMLElement>('[data-node-id]'))
        .find((n) => n.getAttribute('data-node-id') === id && !n.closest('[role="dialog"]'))
        ?.querySelector<HTMLElement>('.folder-collapsed-tile');
      if (tile) tile.focus();
      else focusFolderControl(folder.id);
    });
  }
  /** An inset box's minimise is only "minimise": a press on it never drags the sub-folder or the open folder. */
  function noDrag(e: PointerEvent) {
    if (editing) e.stopPropagation();
  }
  /** An inset box's edit handle / double-click edits THAT sub-folder. */
  function editSub(e: Event | null, id: string) {
    if (e) {
      e.stopPropagation();
      e.preventDefault();
    }
    openDialog({ kind: 'folder', id });
  }

  // Search reveal: the folder holding the item flips to the item's page once it is shown.
  $effect(() => {
    const r = $pageReveal;
    const id = current.id;
    void paging; // the page model: a reveal waits for the page it lands on to be worked out
    if (!r || minimised) return;
    untrack(() => {
      const taken = takePageReveal(dashboard.id, id);
      if (!taken) return;
      const idx = kids.findIndex((k) => (k as { id?: unknown } | null)?.id === taken.itemId);
      // Not here: the Dashboard's reveal reports it ("may have been moved or removed").
      if (idx >= 0) setFolderPage(dashboard.id, id, pageOfItem(idx));
    });
  });
</script>

<!-- Every box's controls: the top folder's bar and each inset box's bar draw the same
     minimise, last in the bar. `label` names the box ("Minimise <its name>", every box alike), so
     no two folders' controls share a name. The top folder's controls carry a data- hook for
     focusFolderControl (never found by label). -->
{#snippet controls(label: string, title: string, onMinimise: (e: Event) => void, inset: boolean)}
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <span class="folder-controls" ondblclick={own}>
    <button
      type="button"
      aria-label={label}
      {title}
      data-folder-minimise={inset ? undefined : folder.id}
      onclick={onMinimise}
      onpointerdown={inset ? noDrag : undefined}
    >
      <Icon icon="mdi:window-minimize" width="18" />
    </button>
    {#if showRestore && !inset}
      <button type="button" aria-label="Restore {boxName}" title="Restore {boxName}" data-folder-restore={folder.id} onclick={restore}>
        <Icon icon="mdi:restore" width="18" />
      </button>
    {/if}
  </span>
{/snippet}

<!-- Edit mode only: a look that can't be drawn as stored says so — never a silent swap. -->
<!-- A folder's own icon: on a tab shape a small icon on the tab, else the (optionally backed) icon beside the
     name. Nothing for an untitled folder or one with no icon. Reused wherever a folder draws its icon. -->
{#snippet headerIcon(f: FolderNode, tab: boolean, compact = false)}
  {#if f.showTitle !== false && (f.iconUrl || f.icon)}
    {#if tab}
      {#if f.iconUrl}
        <img src={f.iconUrl} alt="" class="tab-icon" />
      {:else if f.icon}
        <Icon icon={f.icon} width="16" class="tab-icon" />
      {/if}
    {:else}
      {@render iconBacking(f, { width: compact ? '18' : '24', imgClass: 'folder-icon-img' })}
    {/if}
  {/if}
{/snippet}

<!-- The backing (its optional colour) around a folder's icon: the image if it has one, else the iconify icon.
     Shared by the header (small) and the minimised own icon (large, in the previews' box). `own` draws the
     large form: brand-coloured, and with no icon set, or an uploaded image that won't load, a folder glyph, never nothing. -->
{#snippet iconBacking(f: FolderNode, o: { width: string; imgClass?: string; own?: boolean })}
  {@const failed = !!o.own && !!f.iconUrl && ownIconFailed === f.iconUrl}
  <span
    class="folder-icon-backing"
    class:own-icon={o.own}
    class:has-bg={f.iconBgColor}
    style:background-color={f.iconBgColor}
    data-own-icon={o.own ? '' : undefined}
    data-own-icon-fallback={failed ? '' : undefined}
  >
    {#if failed || (o.own && !f.iconUrl && !f.icon)}
      <ColoredIcon icon={FOLDER_ICON} width="100%" />
    {:else if f.iconUrl}
      <img src={f.iconUrl} alt="" class={o.imgClass} onerror={o.own ? () => (ownIconFailed = f.iconUrl ?? null) : undefined} />
    {:else if f.icon}
      {#if o.own}<ColoredIcon icon={f.icon} width={o.width} />{:else}<Icon icon={f.icon} width={o.width} />{/if}
    {/if}
  </span>
{/snippet}

{#snippet lookNotes(f: FolderNode, cls: string)}
  {#if editing}
    {@const p = lookProblems(f)}
    {#if p.unknownShape !== null}
      <span class="look-note {cls}" role="status" data-shape-unknown={f.id} title="Pick a look in its dialog"
        >Unknown look “{p.unknownShape}” — drawn as Rounded</span
      >
    {/if}
    {#if p.unreadableColour}
      <span class="look-note {cls}" role="status" data-colour-unreadable={f.id}>Colour can't be read — theme colour shown</span>
    {/if}
  {/if}
{/snippet}

<!-- Edit mode: a box stored below its minimum says so, why, and fixes it in one undoable step (an item
     drawn smaller says it instead, with the same fix). -->
{#snippet minNote()}
  {#if belowMin && !tooBig}
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
    <div class="min-note" role="status" data-folder-below-min={folder.id}
      onclick={(e) => e.stopPropagation()} onpointerdown={(e) => e.stopPropagation()}>
      <span>Smaller than it can be drawn ({folder.placement?.w}×{folder.placement?.h}; needs at least {belowMin.w}×{belowMin.h})</span>
      <button type="button" data-folder-make-big-enough={folder.id}
        onclick={(e) => { e.stopPropagation(); makeFolderBigEnough(folder.id); }}>Make it big enough</button>
    </div>
  {/if}
{/snippet}

{#snippet pageArea()}
  {#if paging.tooSmall && levels === 0 && editing && screenExtraRows > 0 && !belowMin}
    <!-- (option A): edit mode draws the SAVED box so drag/drop geometry is exact; outside edit
         mode this screen draws it taller (screenGrowth). Said in place of its contents, never clipped. -->
    <p class="too-small taller-here" role="status" data-folder-too-small data-folder-taller-here={folder.id}>
      Taller on this screen — shown at its saved size while editing. Edit on a wider screen, or make it bigger.
    </p>
  {:else if paging.tooSmall && levels === 0}
    <!-- Never a silent clip: a box below its minimum says so, and how to fix it. -->
    <p class="too-small" role="status" data-folder-too-small>
      Too small to show its contents — resize it{editing ? '' : ' in edit mode'}.
    </p>
  {/if}
  {#if paging.noRoom || (paging.tooSmall && levels === 0)}
    <!-- No room for this level's page (or a box below its minimum, noted above) (one item, or the page bar it needs): nothing is drawn clipped.
         The note is here when this box can hold it, else on the folder's own body. -->
    {#if paging.noRoomInside}
      <p class="too-small" role="status" data-folder-no-room>{noRoomNote}</p>
    {/if}
  {:else if kids.length === 0}
    <span class="empty-note open-empty">Empty folder</span>
  {:else}
    <div class="page" data-folder-page-content={current.id}>
      <ContainerView
        container={{ children: pageKids }}
        {metrics}
        slots={flowPage?.slots}
        {plan}
        {dashboard}
        {tab}
        folderChain={chainShown}
        {editing}
      />
    </div>
  {/if}
  {#if tooBig}
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
    <p class="too-small item-too-big" role="status" data-folder-item-too-big={folder.id}
      onclick={(e) => e.stopPropagation()} onpointerdown={(e) => e.stopPropagation()}>
      {#if !editing}
        Too small to show {tooBig} at its size, so it is shown smaller — resize it in edit mode.
      {:else if belowMin}
        Too small to show {tooBig} at its size, so it is shown smaller.
        <button type="button" data-folder-make-big-enough={folder.id}
          onclick={(e) => { e.stopPropagation(); makeFolderBigEnough(folder.id); }}>Make it big enough</button>
      {:else}
        Too small on this screen to show {tooBig} at its size, so it is shown smaller. Edit on a wider screen, or make it bigger.
      {/if}
    </p>
  {/if}
  {#if paging.pageBar && !paging.noRoom && !(paging.tooSmall && levels === 0)}
    <!-- svelte-ignore a11y_no_static_element_interactions -->
    <nav class="page-bar" aria-label="{current.name} pages" ondblclick={own}>
      <button type="button" aria-label="First page" disabled={paging.page === 0} onclick={(e) => goPage(e, 0)}>«</button>
      <button
        type="button"
        aria-label="Previous page"
        data-page-bar="prev"
        class:holding={holdingKey === pageDwellKey(current.id, paging.page - 1)}
        disabled={paging.page === 0}
        onclick={(e) => goPage(e, paging.page - 1)}>‹</button
      >
      {#if pageNumbers.length > 0}
        {#each pageNumbers as n (n)}
          <button
            type="button"
            class="page-num"
            aria-label="Page {n + 1}"
            aria-current={n === paging.page ? 'page' : undefined}
            onclick={(e) => goPage(e, n)}>{n + 1}</button
          >
        {/each}
      {:else}
        <span class="page-of" aria-live="polite">Page {paging.page + 1} of {paging.pages}</span>
      {/if}
      <button
        type="button"
        aria-label="Next page"
        data-page-bar="next"
        class:holding={holdingKey === pageDwellKey(current.id, paging.page + 1)}
        disabled={paging.page >= paging.pages - 1}
        onclick={(e) => goPage(e, paging.page + 1)}>›</button
      >
      <button type="button" aria-label="Last page" disabled={paging.page >= paging.pages - 1} onclick={(e) => goPage(e, paging.pages - 1)}>»</button>
    </nav>
  {/if}
{/snippet}

<!-- One drilled level: sub-folder drilled[k - 1] as an inset box in the level above, with its
     own bar — the top folder's: its name, its edit handle, the same minimise (back to its
     tile, up one level) — and its own colour; it holds the next level, or (the innermost) the page.
     Not an item: no data-node-id. -->
{#snippet level(k: number)}
  {@const sub = drilled[k - 1]}
  {@const up = k === 1 ? folder : drilled[k - 2]}
  {@const innermost = k === drilled.length}
  {@const untitled = sub.showTitle === false || !sub.name?.trim()}
  {@const shownName = untitled ? 'Untitled folder' : sub.name}
  {@const ownLook = !!sub.color || !!(sub.background && !sub.background.inherit && sub.background.type)}
  {@const subTabbed = hasTab(sub.shape)}
  {@const subTab = subTabbed ? nestedTab(sub, k) : null}
  {@const subPos = sub.tabPosition === 'centre' || sub.tabPosition === 'right' ? sub.tabPosition : 'left'}
  <!-- A tab shape's tab fills the level's tab allowance; a Rounded box keeps it as spare room in its
       body (one minimum for every shape) — never an empty band above the box. A level that draws no
       surface of its own (Rounded, no colour or background) is see-through like an outline: its Auto
       text is what it sits in (the level above shows through); every other level draws its surface. -->
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    class="nested-box"
    role="group"
    aria-label={untitled ? shownName : `${shownName} folder`}
    aria-describedby={sub.description?.trim() ? `${descId}-${sub.id}` : undefined}
    class:tabbed={subTabbed}
    class:dragging={editing && ($drag?.ids.includes(sub.id) ?? false)}
    data-nested-folder={sub.id}
    style:color={subTabbed || ownLook ? lookText(sub) : outlineText(sub.textColor)}
    ondblclick={editing ? (e) => editSub(e, sub.id) : undefined}
  >
    {#if sub.description?.trim()}
      <span id="{descId}-{sub.id}" class="sr-only">{sub.description}</span>
    {/if}
    {#if subTabbed || ownLook}
      <FolderShape look={sub} variant="nested" dashboardId={dashboard.id} tabRect={subTab} />
    {/if}
    <!-- The bar IS the sub-folder: it drags that sub-folder and its menu is the sub-folder's.
         On a tab shape the name is on its tab (part of the bar), the controls at the bar's right. -->
    <div
      class="nested-header"
      class:holding={!subTabbed && !innermost && holdingKey === crumbDwellKey(folder.id, sub.id)}
      data-crumb={subTabbed || innermost ? undefined : sub.id}
      data-folder-bar={innermost ? sub.id : undefined}
      oncontextmenu={editing ? (e) => subMenu(e, sub.id) : undefined}
      use:dragSource={{
        id: sub.id,
        enabled: editing,
        onMenu: (x, y) => openMenu({ x, y, target: { kind: 'node', id: sub.id } }),
        measure: (x, y) => grabbedTile(x, y, up, sub)
      }}
    >
      <!-- An untitled sub-folder still says what it is (muted), so an outer one can be clicked to go up. -->
      {#if subTabbed && subTab}
        <div
          class="shape-tab nested-tab"
          class:holding={!innermost && holdingKey === crumbDwellKey(folder.id, sub.id)}
          data-folder-tab={sub.id}
          data-tab-position={subPos}
          data-crumb={innermost ? undefined : sub.id}
          style:left="{subTab.leftPx}px"
          style:width="{subTab.widthPx}px"
          use:hoverCard={folderHoverContent({ name: shownName, description: sub.description }, innermost ? [] : [`Back to ${shownName}`])}
        >
          {#if untitled}
            <!-- An untitled tab is small and empty; its name is still the controls' and the go-up's. -->
            {#if !innermost}
              <button type="button" class="title-button tab-fill" aria-label="Back to {shownName}" onclick={(e) => goUp(e, k)} ondblclick={own}></button>
            {/if}
          {:else if innermost}
            {@render headerIcon(sub, true)}
            <span class="tab-name" aria-current="page">{shownName}</span>
          {:else}
            {@render headerIcon(sub, true)}
            <!-- svelte-ignore a11y_no_static_element_interactions -->
            <button type="button" class="title-button tab-name" onclick={(e) => goUp(e, k)} ondblclick={own}>{shownName}</button>
          {/if}
        </div>
        <span class="title-space"></span>
      {:else if innermost}
        {@render headerIcon(sub, false, true)}
        <span class="nested-name" class:muted={untitled} aria-current="page" use:hoverCard={folderHoverContent({ name: shownName, description: sub.description })}>{shownName}</span>
      {:else}
        {@render headerIcon(sub, false, true)}
        <!-- svelte-ignore a11y_no_static_element_interactions -->
        <button
          type="button"
          class="title-button nested-name"
          class:muted={untitled}
          use:hoverCard={folderHoverContent({ name: shownName, description: sub.description }, [`Back to ${shownName}`])}
          onclick={(e) => goUp(e, k)}
          ondblclick={own}>{shownName}</button
        >
      {/if}
      {@render lookNotes(sub, 'bar-note')}
      {#if editing}
        <span class="handle-slot">
          <EditHandle name={sub.name} onEdit={() => editSub(null, sub.id)} placement="inline" />
        </span>
      {/if}
      <BackgroundFailedBadge background={sub.background} {editing} level="folder" placement="inline" />
      {@render controls(`Minimise ${shownName}`, `Minimise ${shownName} (back to ${up.name?.trim() ? up.name : 'Untitled folder'})`, (e) => minimiseSub(e, k, sub.id), true)}
    </div>
    {#if innermost}
      <div class="nested-body" data-folder-id={current.id} data-folder-page={paging.page} data-folder-per-page={paging.perPage}
        data-folder-page-start={paging.start}>
        {@render pageArea()}
      </div>
    {:else}
      <div class="nested-body">
        {@render level(k + 1)}
      </div>
    {/if}
  </div>
{/snippet}

{#if minimised}
  <!-- The positioned wrapper carries the node id and placement; the tile (role=button) and
       the restore control are siblings, never nested. -->
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    class="folder-slot collapsed"
    class:selected
    class:editable={editing}
    class:dragging
    data-node-id={folder.id}
    {style}
    oncontextmenu={editing ? menu : undefined}
    use:dragSource={{ id: folder.id, enabled: editing, onMenu: pressed }}
  >
    <div
      class="folder tile-face folder-collapsed-tile"
      class:tabbed
      role="button"
      tabindex="0"
      aria-label={collapsedLabel}
      aria-pressed={editing ? selected : undefined}
      aria-describedby={[hasDesc ? descId : '', editing && !item ? `resize-hint-${folder.id}` : ''].filter(Boolean).join(' ') || undefined}
      use:hoverCard={folderHoverContent(folder, editing && !item ? [COLLAPSED_HINT] : [])}
      style:color={textColor}
      onclick={onTileClick}
      ondblclick={editing
        ? (e) => {
            // Edit mode: double-click edits, like every item — and cancels the click's open.
            e.stopPropagation();
            cancelPendingOpen();
            edit();
          }
        : undefined}
      onkeydown={onTileKey}
    >
      <!-- Its shape, compact (the first image, still, on its front); the name and icons on the front.
           Every size shows its name, Small too. -->
      <FolderShape
        look={folder}
        variant="minimised"
        dashboardId={dashboard.id}
        {miniTab}
        onSize={(mw, mh) => {
          tileW = mw;
          tileH = mh;
        }}
      />
      {#if miniLabel && miniParts?.tab}
        <!-- Its name in its tab, as the open folder shows it. Hidden from screen readers: the tile's own
             accessible name already says it. -->
        <div
          class="shape-tab mini-tab"
          aria-hidden="true"
          data-folder-mini-tab={folder.id}
          style:left="{miniParts.tab.leftPx}px"
          style:width="{miniParts.tab.widthPx}px"
          style:height="{miniLabel.tabPx}px"
          style:line-height="{miniLabel.tabPx}px"
          style:font-size="{miniLabel.fontPx}px"
          style:--tab-icon-px="{Math.round((miniLabel.fontPx * 16) / 14)}px"
        >
          {@render headerIcon(folder, true)}
          <span class="tab-name collapsed-name">{folder.name}</span>
        </div>
      {/if}
      <!-- ONE rule with the tiles beside it (TileContent): its name where a tile's is, at the same size and
           weight; the preview (2 x 2 or 3 x 3 icons inside, or its own icon) takes the icon's share. A tab shape's
           content sits inside its body, below the tab. -->
      <TileContent name={folder.name} size={shownSize} topPx={tabbed ? miniFrontPx : 0} showName={!miniLabel} nameClass="collapsed-name">
        {#snippet icon()}
          {#if unreadable}
            <span class="empty-note unreadable">{small ? "Can't display" : "Can't display this folder's contents"}</span>
          {:else if ownIcon}
            {@render iconBacking(folder, { width: '100%', own: true })}
          {:else if previews.length === 0}
            <span class="empty-note">{small ? 'Empty' : 'Empty folder'}</span>
          {:else}
            <!-- A size container: the preview is a 2 x 2 square, or one row of two when the box is too
                 short for 2 x 2 to be readable (a Small tile under its two-line name). -->
            <div class="preview-wrap">
            <div class="preview-grid" class:nine>
              {#each previews as p (p.id)}
                <span class="preview-cell">
                  {#if p.iconUrl}
                    <img src={p.iconUrl} alt="" />
                  {:else if p.icon}
                    <ColoredIcon icon={p.icon} width="100%" />
                  {:else}
                    <ColoredIcon icon={p.kind === 'folder' ? 'mdi:folder' : 'mdi:application'} width="100%" />
                  {/if}
                </span>
              {/each}
            </div>
            </div>
          {/if}
        {/snippet}
      </TileContent>
    </div>
    <!-- Edit mode: a failed background image, flagged on a tab outside the tile (never on its content). -->
    <BackgroundFailedBadge background={folder.background} {editing} level="folder" placement="corner" />
    {@render minNote()}
    {#if editing && (problems.unknownShape !== null || problems.unreadableColour)}
      <span class="tile-notes">
        {@render lookNotes(folder, 'tile-note')}
      </span>
    {/if}
    {#if editing}
      {#if !item}
        <!-- The hover popup's hint, also for screen readers (a minimised folder has no handles). -->
        <span id="resize-hint-{folder.id}" class="sr-only">{COLLAPSED_HINT}</span>
      {/if}
      <EditHandle name={folder.name} onEdit={edit} />
    {/if}
    {#if hasDesc}
      <span id={descId} class="sr-only">{folder.description}</span>
    {/if}
    {#if showRestore}
      <span class="tile-restore">
        <button type="button" class="restore-btn" aria-label="Restore {boxName}" title="Restore {boxName}" data-folder-restore={folder.id} onclick={restore}>
          <Icon icon="mdi:restore" width="18" />
        </button>
      </span>
    {/if}
  </div>
{:else}
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
  <div
    class="folder open"
    class:tabbed
    class:selected
    class:editable={editing}
    class:dragging
    data-node-id={folder.id}
    role="group"
    aria-label="{folder.name} folder"
    aria-describedby={hasDesc ? descId : undefined}
    {style}
    data-render-grown={!editing && screenExtraRows > 0 ? screenExtraRows : undefined}
    onclick={editing ? select : undefined}
    ondblclick={editing
      ? (e) => {
          e.stopPropagation();
          edit();
        }
      : undefined}
    oncontextmenu={editing ? menu : undefined}
    use:dragSource={{ id: folder.id, enabled: editing, onMenu: pressed }}
    style:--group-bg={folder.color || 'var(--bg-secondary)'}
    style:color={textColor}
  >
    <FolderShape look={folder} variant="open" dashboardId={dashboard.id} tabRect={topTab} />
    <!-- Every open folder has its bar: an untitled one shows only its controls. Its title
         is never replaced: drilled in, the title (Rounded: the whole bar; a tab shape: its tab)
         is the go-up target and the name goes up. A tab shape's bar is its tab (the name) plus the
         body's controls row (the minimise control and edit handle at its top-right). -->
    <div
      class="folder-header"
      class:holding={!tabbed && levels > 0 && holdingKey === crumbDwellKey(folder.id, folder.id)}
      data-folder-bar={levels === 0 ? folder.id : undefined}
      data-crumb={!tabbed && levels > 0 ? folder.id : undefined}
    >
      {#if tabbed && topTab}
        <div
          class="shape-tab"
          class:holding={levels > 0 && holdingKey === crumbDwellKey(folder.id, folder.id)}
          data-folder-tab={folder.id}
          data-tab-position={tabPos}
          data-crumb={levels > 0 ? folder.id : undefined}
          style:left="{topTab.leftPx}px"
          style:width="{topTab.widthPx}px"
          use:hoverCard={showTitle || levels > 0 ? folderHoverContent({ name: boxName, description: folder.description }, levels > 0 ? [`Back to ${boxName}`] : []) : null}
        >
          {#if showTitle}
            {@render headerIcon(folder, true)}
            {#if levels > 0}
              <!-- svelte-ignore a11y_no_static_element_interactions -->
              <button type="button" class="title-button tab-name" onclick={(e) => goUp(e, 0)} ondblclick={own}>{folder.name}</button>
            {:else}
              <span class="tab-name">{folder.name}</span>
            {/if}
          {:else if levels > 0}
            <button type="button" class="title-button tab-fill" aria-label="Back to {boxName}" onclick={(e) => goUp(e, 0)} ondblclick={own}></button>
          {/if}
        </div>
        <span class="title-space"></span>
      {:else if showTitle}
        {@render headerIcon(folder, false)}
        <h3 use:hoverCard={folderHoverContent(folder, levels > 0 ? [`Back to ${boxName}`] : [])}>
          {#if levels > 0}
            <!-- svelte-ignore a11y_no_static_element_interactions -->
            <button type="button" class="title-button" onclick={(e) => goUp(e, 0)} ondblclick={own}
              >{folder.name}</button
            >
          {:else}
            {folder.name}
          {/if}
        </h3>
      {:else}
        <span class="title-space"></span>
      {/if}
      {@render lookNotes(folder, 'bar-note')}
      {#if editing}
        <!-- A zero-width slot at the end of the title: the handle hangs from it over the title's end
             (never over the failed-background warning, the controls or an inner item, and taking no
             layout space). -->
        <span class="handle-slot">
          <EditHandle name={folder.name} onEdit={edit} placement="inline" />
        </span>
      {/if}
      <BackgroundFailedBadge background={folder.background} {editing} level="folder" placement="inline" />
      {@render controls(`Minimise ${boxName}`, editing ? `Minimise ${boxName} (sets how it starts)` : `Minimise ${boxName}`, minimise, false)}
    </div>
    <!-- data-drop-area: the whole body is a drop target for the folder shown (the innermost), not just
         its items' rows. -->
    {#if levels === 0}
      <div
        class="folder-body"
        data-drop-area={editing ? '' : undefined}
        data-folder-id={current.id}
        data-folder-page={paging.page}
        data-folder-per-page={paging.perPage}
        data-folder-page-start={paging.start}
      >
        {@render pageArea()}
      </div>
    {:else}
      <div class="folder-body" data-drop-area={editing ? '' : undefined} data-folder-id={current.id}>
        {@render level(1)}
        {#if paging.noRoom && !paging.noRoomInside}
          <!-- Never a silent clip: so deep that the inset bars themselves run out of room, the
               note is drawn over this folder's own body, where it is always seen. -->
          <p class="too-small" role="status" data-folder-no-room>{noRoomNote}</p>
        {/if}
      </div>
    {/if}
    {#if editing && plan.kind !== 'stacked' && folder.placement}
      <!-- Handles on the rendered (open) box on a tab; a minimised folder has none. -->
      <ResizeHandles id={folder.id} name={folder.name} metrics={parent} />
    {/if}
    {#if hasDesc}
      <!-- Its description for screen readers (the group's aria-describedby; the hover popup is hidden from them). -->
      <span id={descId} class="sr-only">{folder.description}</span>
    {/if}
    {@render minNote()}
  </div>
{/if}

<style>
  .folder {
    position: relative;
    display: flex;
    flex-direction: column;
    min-width: 0;
    min-height: 0;
    border: 1px solid var(--border);
    border-radius: 0.5rem;
    isolation: isolate;
  }
  /* geometry.FOLDER_CHROME: a 40px bar, 8px body padding, 1px border; PAGE_BAR_PX: a 32px bar. */
  .folder-header {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding: 0.5rem 1rem;
    height: 40px;
    box-sizing: border-box;
    flex: none;
  }
  h3 {
    margin: 0;
    font-size: 1.25rem;
    font-weight: 600;
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .title-space {
    flex: 1;
  }
  .folder-icon-img {
    width: 24px;
    height: 24px;
    object-fit: contain;
  }
  .folder-icon-backing {
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }
  .folder-icon-backing.has-bg {
    padding: 0.3rem;
    border-radius: 0.35rem;
  }
  /* Drilled in, an outer title goes back up to its level: a plain-looking button. */
  .title-button {
    background: none;
    border: none;
    color: inherit;
    font: inherit;
    padding: 0;
    margin: 0;
    cursor: pointer;
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    text-align: left;
  }
  .title-button:hover,
  .title-button:focus-visible {
    text-decoration: underline;
  }
  /* geometry.NESTED_CHROME: one inset box a drilled level — the 24px tab allowance, a 1px
     border, a 28px bar, 8px body padding; it fills the body of the level above. Rounded: the
     plain box, its tab allowance spare room at the bottom of its body (no band above it); a tab
     shape: its tab fills the allowance (.tabbed). */
  .nested-box {
    position: relative;
    isolation: isolate;
    flex: 1;
    min-width: 0;
    min-height: 0;
    display: flex;
    flex-direction: column;
    border: 1px solid color-mix(in srgb, currentColor 45%, transparent);
    border-radius: 0.5rem;
  }
  /* The same bar as .folder-header — name, handle and minimise in the same places — only
     compact (28px, NESTED_CHROME.titlePx). */
  .nested-header {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    height: 28px;
    padding: 0 1rem;
    box-sizing: border-box;
    flex: none;
    min-width: 0;
  }
  /* The nested bar is 28px high: a compact icon (and backing) so it never overflows the bar. */
  .nested-header :global(.folder-icon-img) {
    width: 18px;
    height: 18px;
  }
  .nested-header :global(.folder-icon-backing) {
    flex: none;
  }
  .nested-header :global(.folder-icon-backing.has-bg) {
    padding: 0.15rem;
    border-radius: 0.3rem;
  }
  /* Tab shapes (geometry.shapeInset): the shape is drawn by FolderShape, so no CSS border; the tab
     allowance (24px) plus the 1px edge on top, the 1px edge on the other sides — the same content
     inset as the drawn shape, and the same totals as FOLDER_CHROME / NESTED_CHROME. */
  .folder.open.tabbed,
  .nested-box.tabbed {
    border: none;
    border-radius: 0;
    padding: 25px 1px 1px;
  }
  .folder.tile-face.tabbed {
    border: none;
    border-radius: 0;
  }
  /* The keyboard focus ring is the shape's own silhouette (FolderShape's focus ring). */
  .folder.tile-face.tabbed:focus-visible {
    outline: none;
  }
  /* The tab: the tab allowance high, at its rect (geometry.folderTabRect); the name is real text. */
  .shape-tab {
    position: absolute;
    top: 0;
    height: 24px;
    box-sizing: border-box;
    display: flex;
    align-items: center;
    gap: 0.3rem;
    padding: 0 0.6rem;
    min-width: 0;
    overflow: hidden;
    z-index: 1;
    font-size: 0.875rem;
    font-weight: 600;
    line-height: 24px;
  }
  /* A minimised folder's tab: the open tab's look, sized to the compact tab (inline height and font). */
  .shape-tab.mini-tab {
    gap: 0.25em;
    padding: 0 0.6em;
  }
  .shape-tab.mini-tab :global(.tab-icon) {
    width: var(--tab-icon-px);
    height: var(--tab-icon-px);
  }
  .shape-tab.nested-tab {
    font-size: 0.8125rem;
  }
  .shape-tab.holding {
    outline: 2px solid var(--accent);
    outline-offset: -2px;
  }
  .tab-name {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .tab-fill {
    position: absolute;
    inset: 0;
  }
  .shape-tab :global(.tab-icon) {
    width: 16px;
    height: 16px;
    flex: none;
    object-fit: contain;
  }
  .look-note {
    flex: none;
    max-width: 60%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 0.6875rem;
    font-weight: 600;
    font-style: normal;
    line-height: 1.3;
    padding: 0.05rem 0.35rem;
    border-radius: 0.25rem;
    color: #fff;
    background: var(--warning-solid);
  }
  .min-note {
    position: absolute;
    top: 0.15rem;
    left: 0.15rem;
    right: 0.15rem;
    z-index: 5;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.2rem 0.35rem;
    padding: 0.15rem 0.35rem;
    border-radius: 0.25rem;
    font-size: 0.6875rem;
    font-weight: 600;
    line-height: 1.3;
    color: #fff;
    background: var(--warning-solid);
  }
  /* Its fix is a button, so this note takes clicks (the other too-small notes are see-through to them). */
  .too-small.item-too-big {
    pointer-events: auto;
  }
  .min-note button,
  .item-too-big button {
    font: inherit;
    padding: 0.05rem 0.4rem;
    border-radius: 0.25rem;
    border: 1px solid rgba(255, 255, 255, 0.8);
    background: rgba(0, 0, 0, 0.25);
    color: inherit;
    cursor: pointer;
  }
  .tile-notes {
    position: absolute;
    left: 0.15rem;
    bottom: 0.15rem;
    right: 0.15rem;
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 0.1rem;
    z-index: 3;
    pointer-events: none;
  }
  .tile-notes .look-note {
    max-width: 100%;
  }
  .nested-name.muted {
    font-weight: 400;
    font-style: italic;
    opacity: 0.7;
  }
  .nested-name {
    flex: 1;
    min-width: 0;
    font-size: 0.9375rem;
    font-weight: 600;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .nested-body {
    position: relative;
    padding: 0.5rem;
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }
  .folder-body {
    position: relative;
    padding: 0.5rem;
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }
  .too-small {
    position: absolute;
    inset: auto 0 0 0;
    z-index: 2;
    margin: 0;
    padding: 0.25rem 0.5rem;
    font-size: 0.75rem;
    font-weight: 600;
    line-height: 1.2;
    text-align: center;
    color: #fff;
    background: var(--danger-solid);
    pointer-events: none;
  }
  .page {
    flex: none;
  }
  .page-bar {
    margin-top: auto;
    height: 32px;
    box-sizing: border-box;
    flex: none;
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 0.25rem;
  }
  .page-bar button {
    background: none;
    border: 1px solid transparent;
    color: inherit;
    font: inherit;
    min-width: 1.75rem;
    height: 1.75rem;
    padding: 0 0.35rem;
    border-radius: 0.375rem;
    cursor: pointer;
    opacity: 0.85;
  }
  .page-bar button:hover:not(:disabled),
  .page-bar button:focus-visible {
    opacity: 1;
    background: rgba(128, 128, 128, 0.25);
  }
  .page-bar button:disabled {
    opacity: 0.35;
    cursor: default;
  }
  .page-bar button[aria-current='page'] {
    border-color: currentColor;
    font-weight: 600;
    opacity: 1;
  }
  /* A drag holding here: it goes up / turns the page once the hold ripens (OPEN_DWELL_MS). */
  .folder-header.holding,
  .nested-header.holding,
  .page-bar button.holding {
    opacity: 1;
    outline: 2px solid var(--accent);
    outline-offset: 1px;
  }
  .page-of {
    font-size: 0.875rem;
    padding: 0 0.5rem;
  }
  .folder-controls {
    display: inline-flex;
    gap: 0.25rem;
    flex: none;
  }
  .folder-controls button,
  .restore-btn {
    background: none;
    border: none;
    color: inherit;
    cursor: pointer;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    box-sizing: border-box;
    width: 1.5rem;
    height: 1.5rem;
    padding: 0;
    border-radius: 0.25rem;
    opacity: 0.8;
  }
  .folder-controls button:hover,
  .folder-controls button:focus-visible,
  .restore-btn:hover,
  .restore-btn:focus-visible {
    opacity: 1;
    background: rgba(128, 128, 128, 0.25);
  }

  .tile-face {
    align-items: center;
    justify-content: center;
    gap: 0.25rem;
    padding: 0.5rem;
    cursor: pointer;
  }
  /* The preview fills the icon's box (TileContent): 2 x 2 (or 3 x 3) icons in a square, or the folder's own icon. */
  .preview-wrap {
    width: 100%;
    height: 100%;
    min-height: 0;
    container: pv / size;
    display: flex;
    align-items: center;
    justify-content: center;
  }
  .preview-grid {
    --side: min(100cqw, 100cqh);
    display: grid;
    grid-template-columns: repeat(2, 1fr);
    grid-template-rows: repeat(2, 1fr);
    gap: calc(var(--side) * 0.08);
    width: var(--side);
    height: var(--side);
  }
  .preview-grid.nine {
    grid-template-columns: repeat(3, 1fr);
    grid-template-rows: repeat(3, 1fr);
    gap: calc(var(--side) * 0.06);
  }
  /* PREVIEW_ROW_BELOW_PX = 28: a box too short for a readable 2 x 2 shows one row of two, each as big as
     the box allows (the first two icons; the name and tooltip still say how many there are). */
  @container pv (max-height: 27.99px) {
    .preview-grid {
      --cell: min(100cqh, calc((100cqw - 2px) / 2));
      grid-template-columns: repeat(2, var(--cell));
      grid-template-rows: var(--cell);
      gap: 2px;
      width: auto;
      height: auto;
    }
    .preview-cell:nth-child(n + 3) {
      display: none;
    }
    /* 3 x 3 in a short box: one row of three. */
    .preview-grid.nine {
      grid-template-columns: repeat(3, min(100cqh, calc((100cqw - 4px) / 3)));
    }
    .preview-grid.nine .preview-cell:nth-child(3) {
      display: flex;
    }
  }
  .own-icon {
    height: 100%;
    aspect-ratio: 1;
    max-width: 100%;
    min-height: 0;
    box-sizing: border-box;
  }
  .own-icon img,
  .own-icon :global(svg) {
    width: 100%;
    height: 100%;
    object-fit: contain;
  }
  .own-icon.has-bg {
    padding: 8%;
    border-radius: 12%;
  }
  .preview-cell {
    display: flex;
    align-items: center;
    justify-content: center;
    min-width: 0;
    min-height: 0;
  }
  .preview-cell img,
  .preview-cell :global(svg) {
    width: 100%;
    height: 100%;
    object-fit: contain;
  }
  /* Edit-mode selection outline on the rendered box. */
  .folder.selected,
  .folder-slot.selected {
    outline: 3px solid var(--accent);
    outline-offset: 2px;
  }
  .folder.editable,
  .folder-slot.editable {
    user-select: none;
    -webkit-user-select: none;
    -webkit-touch-callout: none;
  }
  .folder.dragging,
  .folder-slot.dragging,
  .nested-box.dragging {
    opacity: 0.4;
  }
  .folder-slot {
    position: relative;
    /* Its own stacking context: the edit handle inside its corner stacks with the item (as a tile's). */
    isolation: isolate;
    display: flex;
    min-width: 0;
    min-height: 0;
  }
  .folder-slot > .tile-face {
    flex: 1;
    min-width: 0;
  }
  /* The edit handle: hung from a zero-width slot just left of the controls, centred in the bar.
     Shown like every handle — on the folder's hover or focus, only when no inner item is hovered /
     focused (EditHandle's own rule keys on its parent, here the slot). */
  .handle-slot {
    position: relative;
    flex: none;
    width: 0;
    align-self: stretch;
  }
  .handle-slot > :global(.edit-handle) {
    position: absolute;
    top: 50%;
    right: 0.25rem;
    transform: translateY(-50%);
    z-index: 4;
  }
  .folder:hover:not(:has([data-node-id]:hover, .nested-box:hover)) > .folder-header > .handle-slot > :global(.edit-handle),
  .folder:focus-within:not(:has([data-node-id]:focus-within, .nested-box:focus-within)) > .folder-header > .handle-slot > :global(.edit-handle),
  /* An inset box's own handle: on its hover or focus, never while a deeper box or an item is. */
  .nested-box:hover:not(:has([data-node-id]:hover, .nested-box:hover)) > .nested-header > .handle-slot > :global(.edit-handle),
  .nested-box:focus-within:not(:has([data-node-id]:focus-within, .nested-box:focus-within)) > .nested-header > .handle-slot > :global(.edit-handle) {
    opacity: 1;
    pointer-events: auto;
  }
  .tile-restore {
    position: absolute;
    top: 0.15rem;
    right: 0.15rem;
  }
  .empty-note {
    font-size: 0.75rem;
    color: var(--text-secondary);
  }
  .empty-note.open-empty {
    margin: auto;
    font-size: 0.875rem;
  }
  .empty-note.unreadable {
    color: var(--color-error, #dc2626);
    text-align: center;
  }
  /* A minimised folder's notes sit in the icon's square. */
  .folder-collapsed-tile .empty-note {
    font-size: 11px;
    line-height: 1.1;
    text-align: center;
  }
</style>
