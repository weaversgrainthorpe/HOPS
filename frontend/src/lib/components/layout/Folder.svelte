<script lang="ts" module>
  /**
   * Per dashboard and folder, when last drawn: what was open below it, the page holding the folder open in
   * it and the page shown (the follow-the-open-folder effect).
   */
  const shownChains = new Map<string, { key: string; held: number; shown: number }>();
  /**
   * How many drawings of each dashboard and folder are mounted. When the last one goes (the folder was
   * deleted, or its tab or dashboard is no longer shown) its entry is pruned, once any drawing that
   * replaces it in the same update has had its turn: a mount (a tab switch, a reload) never follows anyway.
   */
  const shownMounts = new Map<string, number>();
  function holdShown(memo: string): void {
    shownMounts.set(memo, (shownMounts.get(memo) ?? 0) + 1);
  }
  function releaseShown(memo: string): void {
    const n = (shownMounts.get(memo) ?? 1) - 1;
    if (n > 0) {
      shownMounts.set(memo, n);
      return;
    }
    shownMounts.delete(memo);
    setTimeout(() => {
      if (!shownMounts.has(memo)) shownChains.delete(memo);
    }, 0);
  }
  /** Tests: forget what each folder last showed (a fresh browser). */
  export function resetShownChainsForTests(): void {
    shownChains.clear();
  }
  /** Tests: the dashboard-and-folder keys remembered. */
  export function shownChainKeysForTests(): string[] {
    return [...shownChains.keys()];
  }
</script>

<script lang="ts">
  import { clamp01 } from '$lib/utils/opacity';
  import { iconSrc, chosenIconOnError, showChosenIcon } from '$lib/utils/packagedIcon';
  import { iconBackdrop } from '$lib/icons/iconVariant';
  import { themeBackdrop } from '$lib/stores/themeBackdrop';
  /**
   * THE folder : one component draws every folder, everywhere, in view and edit
   * mode, on the tab and on a phone.
   * - minimised: a tile of the folder's own size (on a tab, at the top-left of the space it keeps;
   *   inside a folder, at its own size or that folder's one size) with its name and up to four (2 x 2)
   *   or nine (3 x 3) child icons;
   * - open: a box with a title bar (name, edit handle in edit mode, minimise), ONE page
   *   of its items, each at its own size or all at its contents size (itemSizing), placed at the
   *   in-place engine's slots (only the current page is drawn, Tenet 4) and a page bar only when
   *   there is more than one page;
   * - open in place: a folder inside a folder, opened, is drawn in its block of the parent's cells
   *   (inPlace.flowFolder: items before it stay, items after it flow around it), with a compact head
   *   bar (its name, edit handle in edit mode, minimise: back to its tile) and its items at no more than
   *   its maximum (maxTiles, 4 x 3 of its own tiles by default), shrunk to what they take; more than that,
   *   or more than its parent's page holds, and it pages its own items, its arrows in its bar (batch D2);
   *   it draws its own surface (its colour, else the theme's), so its Auto text is its own.
   *   Its chrome is geometry.NESTED_CHROME_CELLS (one cell each way, scaling with the cells, on a phone
   *   too), no tab.
   * Click, Enter, the menu's "Open" and Restore all open a folder in place: nothing pops over.
   * A box's page (folderView) and which folder is open inside a folder (openInPlace) last this visit
   * only: never stored, forgotten on reload; entering edit mode closes folders opened inside folders.
   * Neither is ever saved to the layout.
   * The drag (hitTest) reads data-folder-id / data-folder-page / data-folder-per-page /
   * data-folder-page-start (the page shown and its first item: a drop goes at the pointer's place in
   * it), data-folder-bar (the title bar: a drop goes at the end of that folder) and data-page-bar
   * ("prev" / "next": held, it flips the page). A folder open in place is an item of its parent's
   * page (data-node-id) with its own bar and body.
   */
  import { getContext, setContext, tick, untrack } from 'svelte';
  import type { FolderNode, LayoutDashboard, LayoutTab, Placement } from '$lib/types/layout';
  import type { CanvasPlan, ContainerMetrics } from '$lib/layout/geometry';
  import {
    NESTED_CHROME_CELLS, folderFlowMetrics, folderPaging, folderTabRect, hasTab, isFolderShape,
    nodeBox, folderMinCells, openFolderContentBox, previewChildren, shapeOf, sizeSpan
  } from '$lib/layout/geometry';
  import { clampMaxTiles, maxOutline, maxTilesLimits, maxTilesOf, type OpenBlock, type OpenOf, type PageOf } from '$lib/layout/inPlace';
  import { setInnerLimits, type InnerResize } from '$lib/editor/resize';
  import { deriveFolderColours, outlineText } from '$lib/layout/folderColours';
  import { miniTabLabel, shapeParts, tabWantPx } from '$lib/layout/folderShapePaths';
  import { inPlaceTab } from '$lib/layout/inPlaceTab';
  import TileContent from './TileContent.svelte';
  import FolderShape from './FolderShape.svelte';
  import PreviewMini from './PreviewMini.svelte';
  import { FOLDER_ICON, minimisedShowsOwnIcon } from '$lib/layout/folderIcon';
  import Icon from '@iconify/svelte';
  import ColoredIcon from '../ColoredIcon.svelte';
  import ContainerView from './ContainerView.svelte';
  import PageNav from './PageNav.svelte';
  import { MORE_PAGES_NOTE, innerBarLayout, NAME_MIN_PX, PAGE_BAR_NAV, TOO_DEEP_TEXT, innerFolderDrawable, innerNavBudgetPx, innerNavMetrics, morePagesLabel } from '$lib/layout/pageNav';
  import { toast } from '$lib/stores/toast';
  import { failedBackgroundUrls, failedFor } from '$lib/stores/backgroundErrors';
  import { NOTE_TEXT } from '$lib/layout/barNoteTexts';
  import {
    FOLDER_VIEW_CONTEXT, clearFolderView, differsFromSaved, folderNavFor, pageReveal,
    setFolderPage, setFolderView, takePageReveal, type DrawnFolder, type FolderViewContext
  } from '$lib/stores/folderView';
  import {
    closeInPlace, dragLayerOn, dragOpenLayer as dragLayer, inPlacePagesFor, openInPlace, openInPlaceFor, setDragPage, setInPlacePage
  } from '$lib/stores/openInPlace';
  import { selectedNodes, toggleNode } from '$lib/stores/nodeSelection';
  import { cutIds } from '$lib/stores/nodeClipboard';
  import { editorMenu, openDialog, openMenu, menuPointFor, type MenuTarget } from '$lib/editor/editorUi';
  import { get } from 'svelte/store';
  import { displaySize, makeFolderBigEnough, setDisplay } from '$lib/editor/editorActions';
  import { counted } from '$lib/editor/selection';
  import { playDrill, playFolderToggle, playPageSlide } from '$lib/editor/drag/flourishes';
  import { drag, dragSource } from '$lib/editor/drag/dragController';
  import { pageDwellKey } from '$lib/editor/drag/targets';
  import { NOTE_STRIP, type BoxNote } from '$lib/layout/folderNotes';
  import { SHAPE_MEASURE_CONTEXT, type ShapeMeasure } from '$lib/layout/shapeMeasure';
  import { boxPage } from '$lib/layout/boxPage';
  import { COLLAPSED_HINT } from '$lib/editor/resize';
  import { hoverCard, folderHoverContent } from '$lib/utils/hoverCard';
  import { focusFolderControl } from '$lib/utils/overlayActions';
  import ResizeHandles from '../editor/ResizeHandles.svelte';
  import EditHandle from '../editor/EditHandle.svelte';
  import TickBox from '../editor/TickBox.svelte';
  import BackgroundFailedBadge from '../background/BackgroundFailedBadge.svelte';
  import { revealNote } from '$lib/utils/revealNote';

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
    /** An item on another folder's page: its minimised tile, or (open in place) its block. */
    item?: boolean;
    /** An item open in place on a tab-sized page: its block in the parent's cells (inPlace.flowFolder). */
    block?: OpenBlock;
    /** Edit mode: a click selects (a minimised folder: and opens), double-click / the handle edits, right-click = item menu. */
    editing?: boolean;
    /** On a phone (a tab's box): where it is drawn on the phone's cells (ContainerView's phoneTabFlow). */
    at?: Placement;
    /** An item in the first cell of its parent's page (top-left): its tick box sits right under its parent's. */
    topLeft?: boolean;
  }
  let {
    folder, style = '', plan, dashboard, tab, folderChain, parent, item = false, block, at, editing = false, topLeft = false
  }: Props = $props();

  // ---- open in place: which folder is open inside which (openInPlace; never saved)
  const openMap = $derived(openInPlaceFor(dashboard.id));
  const openOf: OpenOf = (f) => $openMap[f.id] ?? null;
  /** The page each folder open in place that pages its own items shows (openInPlace; never saved). */
  const inPlacePages = $derived(inPlacePagesFor(dashboard.id));
  const pageOf: PageOf = (f) => $inPlacePages[f.id] ?? 0;
  /** The folder this one is an item of (an item only). */
  const parentFolder = $derived(item ? folderChain[folderChain.length - 1] : undefined);
  /** A phone (Task 7): the same cells and engine; a folder open inside a folder takes the full width. */
  const phoneView = $derived(plan.kind === 'stacked');
  /**
   * An item open in place inside its parent: it has its block from the parent's flow (the one source of
   * where it is drawn), on a tab and on a phone alike.
   */
  const inPlace = $derived(item && !!parentFolder && block !== undefined);
  const minimised = $derived((item && !inPlace) || (!item && folder.display === 'collapsed'));

  // ---- tick boxes of folders open in place one inside another (coordinator rulings 2026-11-19: two tick
  // boxes never touch, they are tap targets; a box never covers a parent's title or controls). On a tab's
  // small cells a folder open in place has a one-cell chrome (ruling E): its first row starts less than 24 px
  // below its top, so a folder open in place in its top-left cell has its tick box right under its parent's.
  // That folder's tick box (and so its name) moves right, clear of its parent's box: by the overlap across
  // (24 px less the half cell between the two slots) and a 0.5 px gap, on top of its parent's own move.
  const SHIFT_KEY = 'hops.inPlaceTickShift';
  const parentTick = getContext<{ readonly boxLeftPx: number | null } | undefined>(SHIFT_KEY);
  setContext(SHIFT_KEY, {
    /** Where its own tick box starts, from its left edge (px); null: not a folder open in place on cells. */
    get boxLeftPx() {
      return inPlace && block && !phoneView ? tickBoxLeft0 + tickShiftPx : null;
    }
  });

  // ---- editing: select, edit, menu, drag (as every item)
  const selected = $derived(editing && $selectedNodes.has(folder.id));
  /** Cut, waiting for its paste: drawn dimmed with a dashed edge (app.css [data-cut]). */
  const cut = $derived(editing && $cutIds.has(folder.id));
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
    const body = !minimised && at instanceof Element ? at.closest('.folder-body, .inplace-body') : null;
    // Only this folder's own body: a folder open in place sits inside its parent's body, and its bar is its own.
    return body?.getAttribute('data-folder-id') === folder.id
      ? { kind: 'container', ref: { tabId: tab.id, folderId: folder.id } }
      : { kind: 'node', id: folder.id };
  }
  function menu(e: MouseEvent) {
    e.preventDefault();
    e.stopPropagation();
    cancelPendingOpen(); // the menu is the answer to this press, never also an open
    cancelPendingClose();
    openMenu({ ...menuPointFor(e, e.currentTarget as Element), target: menuTarget(e.target) });
  }
  /** Touch long-press released without moving: the same menu as a right-click there. */
  const pressed = (x: number, y: number) => {
    cancelPendingOpen();
    cancelPendingClose();
    openMenu({ x, y, target: menuTarget(document.elementFromPoint(x, y)) });
  };
  /** Every item edits the same way: the handle and a double-click open the folder dialog. */
  const edit = () => openDialog({ kind: 'folder', id: folder.id });
  const dragging = $derived(editing && ($drag?.ids.includes(folder.id) ?? false));
  /** One of its own handles is held (the drag layer draws its maximum then). */
  const resizingThis = $derived(editing && $drag?.resize?.id === folder.id);
  /** In edit mode a control's click (and double-click) is its own: it never also selects or edits the folder. */
  function own(e: Event) {
    if (editing) e.stopPropagation();
  }

  // ---- this viewer's remembered view and the saved default (TabCanvas has already applied the view)
  const views = getContext<FolderViewContext | undefined>(FOLDER_VIEW_CONTEXT);
  const remembered = $derived(views?.remembered(folder.id));
  const saved = $derived(views?.saved(folder.id) ?? folder.display);
  const showRestore = $derived(!editing && !item && !!views && differsFromSaved(saved, remembered));
  /** The folder's name in its controls' labels ("Untitled folder" when it shows none). */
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
   * Open in place (click, Enter, the menu's Open): a sub-folder on a page opens inside its parent
   * (openInPlace: one a parent, in view and edit mode alike, never saved); a folder on the tab opens
   * into the space it kept — in edit mode that is its saved default (undoable, as Minimise there),
   * else this viewer's view.
   */
  function open() {
    if (item) {
      if (!parentFolder) return;
      // A phone: opened here it would take its parent's full width, too narrow to draw (I1 ruling): said, not opened.
      if (phoneView && !innerFolderDrawable(parent.columns * parent.unitPx, parent.unitPx)) {
        toast.info(TOO_DEEP_TEXT);
        return;
      }
      // Its block grows from this tile; the box holding it recedes slightly.
      if (folderChain[0]) playDrill(dashboard.id, folder.id, folderChain[0].id, 'in');
      openInPlace(dashboard.id, parentFolder.id, folder.id);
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
   * a page opens in place and is not selected (it would be a selection nobody can see). Ctrl/Cmd/Shift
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
      // The second click of a double-click: the first already answered it (opened this tile, or closed
      // the folder by its name, leaving this tile under the pointer) — it never also re-opens it.
      if (e.detail > 1) return;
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
  /**
   * A click on an open folder's name closes it (closeTitle). Viewing, at once. In edit mode a
   * double-click there edits the folder (its dialog), so the close waits out the double-click window
   * and the dblclick cancels it: a double-click opens the dialog with the folder still open and the
   * draft untouched. The release of a long-press that opened the menu never closes.
   */
  let pendingClose: ReturnType<typeof setTimeout> | null = null;
  function cancelPendingClose() {
    if (pendingClose !== null) clearTimeout(pendingClose);
    pendingClose = null;
  }
  $effect(() => () => cancelPendingClose());
  // A drag starting, or leaving edit mode, within the double-click window never closes it afterwards.
  $effect(() => {
    if (!editing || $drag) cancelPendingClose();
  });
  function titleClick(e: MouseEvent, onClose: (e: Event) => void) {
    if (!editing) {
      onClose(e);
      return;
    }
    e.stopPropagation(); // never also selects the folder
    if (e.detail > 1) return; // the second click of a double-click: its dblclick edits
    if (get(editorMenu) !== null) return; // the release of the long-press that opened the menu
    cancelPendingClose();
    pendingClose = setTimeout(() => {
      pendingClose = null;
      onClose(e);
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
  /**
   * A folder open in place always draws its own surface (Rounded, its colour or the theme's), so its
   * text is that surface's: Auto with no colour is the theme's text — never a coloured parent's
   * inherited onto the theme surface.
   */
  const inPlaceText = $derived(deriveFolderColours(folder.color, folder.textColor).text || 'var(--text-primary)');
  /** Never silent: a stored look or colour that can't be drawn says so in edit mode. */
  function lookProblems(f: FolderNode): { unknownShape: string | null; unreadableColour: boolean } {
    return {
      unknownShape: f.shape !== undefined && !isFolderShape(f.shape) ? String(f.shape) : null,
      unreadableColour: deriveFolderColours(f.color, f.textColor).invalid
    };
  }
  const problems = $derived(lookProblems(folder));
  /** What the live region says (bgFailedLive): set after it is mounted, so the change is announced. */
  let bgFailedSaid = $state('');
  const bgFailedNow = $derived(editing && failedFor(folder.background, $failedBackgroundUrls).length > 0);
  $effect(() => {
    bgFailedSaid = bgFailedNow ? `${NOTE_TEXT.backgroundFailed}: ${boxName}` : '';
  });
  /**
   * Never silent: a tab-level folder STORED below its smallest open box (imported, converted, or saved
   * before the minimum — edits can't make one) is flagged in edit mode, with a one-click fix.
   */
  const belowMinAny = $derived.by(() => {
    // A minimised folder is drawn as its own-size tile (applyFolderViews shrinks its placement), so its
    // open box is not what is drawn: it is checked when opened, and the note never covers the tile.
    if (item || minimised || !folder.placement) return null;
    const m = folderMinCells(folder);
    const p = folder.placement;
    return p.w < m.w || p.h < m.h ? m : null;
  });
  /**
   * A tab-level box stored below its smallest open box (an old save: the UI can't make one), in view and
   * edit mode alike: only such a box may draw no page bar, naming what it can't reach (fix round 2).
   */
  const storedBelowMin = $derived.by(() => {
    if (item || !folder.placement) return false;
    const m = folderMinCells(folder);
    return folder.placement.w < m.w || folder.placement.h < m.h;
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
  /** Its own folders among them: the label counts tiles and folders, in HOPS words (never "items"). */
  const innerFolderCount = $derived(Array.isArray(folder.content?.children) ? folder.content.children.filter((c) => c?.kind === 'folder').length : 0);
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
  /** Its name's and its own icon's opacity (missing = 1, clamped), as a tile's textOpacity and iconOpacity. */
  const folderTextOpacity = $derived(String(clamp01(folder.textOpacity, 1)));
  const iconOpacityOf = (f: FolderNode) => String(clamp01(f.iconOpacity, 1));
  /**
   * What is behind a folder's icon (Task 115): its icon background (when drawn), else its colour as drawn
   * (the Outlined look is see-through: only a line), else the theme's. Picks a built-in icon's light or dark version.
   */
  const iconOnOf = (f: FolderNode, backing: boolean) =>
    iconBackdrop({
      color: shapeOf(f.shape) === 'folder-outline' ? null : deriveFolderColours(f.color, f.textColor).fill,
      opacity: f.opacity ?? 0.95,
      iconBgColor: backing ? f.iconBgColor : null,
      iconBgOpacity: Number(iconOpacityOf(f))
    }, $themeBackdrop);
  /** The own icon's uploaded image that failed to load: a folder glyph stands in (never an empty face). */
  let ownIconFailed = $state<string | null>(null);
  const collapsedLabel = $derived(
    `${folder.name}, ${itemCount === 0 ? 'empty folder' : `folder with ${counted(itemCount - innerFolderCount, innerFolderCount)}`}` +
      (unreadable ? " (can't display its contents)" : '')
  );

  // ---- open: the page model and the page shown (one geometry source: geometry.ts / inPlace.ts)
  const nav = $derived(folderNavFor(dashboard.id));
  const kids = $derived(Array.isArray(folder.content?.children) ? folder.content.children : []);
  /**
   * Where a box on the tab is drawn: its stored placement, or on a phone its place on the phone's cells
   * (`at`: the full width at its stored height, ContainerView's phoneTabFlow). Its items keep their spans of
   * the same cells (Task 7: phones keep sizes).
   */
  const drawnAt = $derived(item ? undefined : (at ?? folder.placement));
  // The open box: its content inset is its shape's (shapeInset), so a tab shape's page is the tab
  // allowance shorter than Rounded's.
  const openContent = $derived(drawnAt ? openFolderContentBox(nodeBox(drawnAt, parent), folder.shape, folder.tabPosition) : null);
  const openBoxWidthPx = $derived(drawnAt ? nodeBox(drawnAt, parent).widthPx : 0);
  const contentWidthPx = $derived(openContent?.widthPx ?? 0);
  /** Where the open folder's tab and its name sit (the same rect FolderShape draws). */
  const topTab = $derived(
    tabbed && !item ? folderTabRect(folder.shape, folder.tabPosition, { widthPx: openBoxWidthPx, heightPx: 0 }, wantOf(folder)) : null
  );
  /** A drag holding folders open (openInPlace's drag layer): the page it shows here is the drag's, never remembered. */
  const layerPage = $derived($dragLayer?.dashboardId === dashboard.id ? $dragLayer.pages[folder.id] : undefined);
  const asked = $derived(item ? 0 : (layerPage ?? $nav.page[folder.id] ?? 0));
  /**
   * The dragged items a drag left out of this folder's flow after a folder it opened here
   * (folderView.applyDragOut): listed for the drop's place (hitTest data-folder-out), so it counts them.
   */
  const dragOut = $derived(((folder as DrawnFolder).dragOut ?? []).join(' ') || undefined);
  /** The page model and the box's notes: one source, the same in view and edit mode (boxPage.ts). */
  const model = $derived(
    openContent
      ? boxPage({
          folder, content: openContent, cellPx: parent.unitPx, openOf, page: asked, pageOf,
          storedBelowMin, belowMin: belowMinAny, editing, phone: phoneView
        })
      : null
  );
  /** The height the notes strip has (px): its reserve, the same in both modes; the strip scrolls past it. */
  const stripPx = $derived(model?.reserve ?? 0);
  const pagingContent = $derived(model?.pc ?? null);
  const flowPage = $derived(model?.fp ?? null);
  /** The box's notes, drawn in its strip (folderNotes). */
  const notes = $derived(model?.notes ?? []);
  /** Notes whose strip doesn't fit beside a page: shown compact in the title bar instead, never dropped. */
  const barNotes = $derived(model?.barNotes ?? []);
  /** The bar's notes in words (its title, its mark's popup and its screen-reader text) and whether they carry the fix. */
  const barNotesText = $derived(barNotes.map((n) => n.text).join(' '));
  const barHasFix = $derived(barNotes.some((n) => n.fix === 'make-big-enough'));
  /**
   * How many warnings the open folder's bar holds in EITHER mode (Task 40 fix round 1, I1): a look that can't
   * be drawn, an unreadable colour, a background that failed, the box's notes in the bar. Most are drawn in
   * edit mode only, but the bar gives up its icon and its minimise control for them by this count in both
   * modes (.w1–.w4 below), so nothing in the bar moves when edit mode turns on or off.
   */
  const barWarnings = $derived(
    (problems.unknownShape !== null ? 1 : 0) +
      (problems.unreadableColour ? 1 : 0) +
      (failedFor(folder.background, $failedBackgroundUrls).length > 0 ? 1 : 0) +
      (model?.barWarn ? 1 : 0)
  );
  const paging = $derived.by(() => {
    // A folder open in place on a tab has no page of its own (its block holds all its items).
    if (!pagingContent || !flowPage) return { ...folderPaging({ widthPx: 0, heightPx: 0 }, folder.contentSize, parent.unitPx, 0, 0), starts: null };
    const g = folderPaging(pagingContent!, folder.contentSize, parent.unitPx, kids.length, asked);
    const p = flowPage!;
    // A box always draws its page (an item too big for a box stored below its minimum is drawn smaller
    // inside it and named in its notes).
    return { ...g, pages: p.pages, page: p.page, start: p.start, end: p.end, pageBar: p.pageBar, starts: p.starts };
  });
  const metrics = $derived({ ...folderFlowMetrics(paging, parent.unitPx, contentWidthPx), columns: flowPage?.cols ?? 1 });
  // The items drawn: one per slot (an item a box stored below its minimum has no room for is not drawn, and
  // is named in its note — fix round 1, I2).
  const pageKids = $derived(flowPage ? flowPage.slots.map((x) => x.node) : kids.slice(paging.start, paging.end));
  /**
   * A folder open in place: its items on its block's inner cells, at their size (R6: the parent's cell;
   * inPlace.block) — all of them; or, when it is bigger than a whole page of its parent and holds that
   * page (batch D), one page of them with its own page bar (`paged`: the page shown is this browser's,
   * openInPlace). On a phone the same, its block the full width of its parent (Task 7).
   */
  const inner = $derived.by(() => {
    if (!inPlace) return null;
    if (block) {
      // Its items keep their size (R6): the parent's cell, on the block's inner cells.
      const cellPx = parent.unitPx;
      const widthPx = block.innerCols * cellPx;
      const pg = block.paged ?? null;
      return {
        metrics: { columns: block.innerCols, unitPx: cellPx, rowPx: cellPx, innerWidthPx: widthPx, flow: { span: 1, perRow: block.innerCols } } as ContainerMetrics,
        slots: block.inner.slots,
        widthPx,
        paged: pg,
        shown: pg ? kids.slice(pg.start, pg.end) : kids
      };
    }
    return null;
  });
  /** The page item `idx` is on. */
  function pageOfItem(idx: number): number {
    if (!paging.starts) return Math.floor(idx / paging.perPage);
    let p = 0;
    while (p + 1 < paging.starts.length && paging.starts[p + 1] <= idx) p++;
    return p;
  }
  /** The dwell a drag is holding over this folder's page arrows (shown, so the hold is visible). */
  const holdingKey = $derived(editing ? ($drag?.dwell?.key ?? null) : null);

  function goPage(e: Event, n: number) {
    own(e);
    const p = Math.min(Math.max(0, n), paging.pages - 1);
    const from = paging.page;
    setFolderPage(dashboard.id, folder.id, p);
    // The new page slides in from the side it comes from (next from the right); a jump slides once.
    if (p !== from) playPageSlide(dashboard.id, folder.id, p > from ? 1 : -1);
  }
  /** A folder open in place that pages its own items: its page (openInPlace, this browser's view). */
  function goInnerPage(e: Event, n: number) {
    own(e);
    const pg = inner?.paged;
    if (!pg) return;
    const p = Math.min(Math.max(0, n), pg.pages - 1);
    setInPlacePage(dashboard.id, folder.id, p);
    if (p !== pg.page) playPageSlide(dashboard.id, folder.id, p > pg.page ? 1 : -1);
  }
  /**
   * Edit mode's notes in an inner folder's bar on a tab's cells (a look that can't be drawn, a failed
   * background): each drawn as an icon, a 24 px target with its text on hover and focus, a status — so it
   * always shows, however narrow the bar (its room is counted before the navigator's: layout/pageNav).
   */
  type BarNote = { kind: string; text: string; danger: boolean; attrs: Record<string, string> };
  // Worked out in view mode too, though drawn only in edit mode: their room is kept in both modes (the name's
  // and the navigator's), so nothing in the bar moves when edit mode turns on or off (Task 40).
  const innerBarNotes = $derived.by(() => {
    const t: BarNote[] = [];
    if (problems.unknownShape !== null)
      t.push({ kind: 'shape', danger: false, text: `${NOTE_TEXT.unknownShape(problems.unknownShape)}. ${NOTE_TEXT.unknownShapeFix}`, attrs: { 'data-shape-unknown': folder.id } });
    if (problems.unreadableColour)
      t.push({ kind: 'colour', danger: false, text: NOTE_TEXT.unreadableColour, attrs: { 'data-colour-unreadable': folder.id } });
    if (failedFor(folder.background, $failedBackgroundUrls).length)
      t.push({ kind: 'bg', danger: true, text: NOTE_TEXT.backgroundFailed, attrs: { 'data-bg-failed': 'folder' } });
    return t;
  });
  /**
   * What edit mode's tick box takes in its bar before the name beyond view mode (px), for a folder with no icon
   * only (a tab shape drawn with its tab keeps the same, unused): its 24 px slot and its gap, and its move right of
   * its parent's box (tickShiftPx's rule; the parent's box from parentTick, in both modes). Not on phones.
   */
  const tickRoomPx = $derived.by((): number => {
    if (!inPlace || !block || phoneView) return 0;
    const c = parent.unitPx;
    const hasIcon = folder.showTitle !== false && !!(folder.iconUrl || folder.icon);
    // A folder with an icon keeps no room (owner ruling, review N1): its move right (edit mode only) is taken from
    // its name, which ellipses (the whole name on hover).
    if (hasIcon) return 0;
    const slot = 24 + c * 0.2;
    const pl = parentTick?.boxLeftPx;
    let shift = 0;
    if (topLeft && pl !== null && pl !== undefined && c * 0.875 - 0.5 < 24.5 && c * 0.75 - 1 >= 15.5) {
      const mine = c * 0.5 + (hasIcon ? 1 : c * 0.5);
      if (!(mine + 24 <= pl - 2.5 || mine >= pl + 26.5)) shift = pl + 26.5 - mine;
    }
    return slot + shift;
  });
  /**
   * The room its title bar leaves its navigator (the name keeps its readable minimum: layout/pageNav),
   * as view mode has it. A tab shape decides whether it keeps its tab from this, so edit mode draws it as
   * view mode does (its tick box is in its tab, which never takes this room).
   */
  const viewNavBudget = $derived(
    block
      ? innerNavBudgetPx({
          widthPx: block.cols * parent.unitPx,
          cellPx: parent.unitPx,
          icon: folder.showTitle !== false && !!(folder.iconUrl || folder.icon),
          iconBacked: !!folder.iconBgColor,
          name: boxName,
          notes: innerBarNotes.length,
          tickRoomPx: tickRoomPx
        })
      : null
  );
  /**
   * Open in place on a phone where it is too narrow to draw (it was open when the screen narrowed, or a
   * view kept from before): closed again, saying why (I1 ruling) — never drawn with nothing to show.
   */
  const tooNarrowOpen = $derived(
    phoneView && inPlace && !!block && !innerFolderDrawable(block.cols * parent.unitPx, parent.unitPx)
  );
  $effect(() => {
    if (!tooNarrowOpen || !parentFolder) return;
    const d = dashboard.id, p = parentFolder.id;
    untrack(() => {
      closeInPlace(d, p);
      toast.info(TOO_DEEP_TEXT);
    });
  });
  /**
   * A tab-shape folder open in place keeps its tab (Jonathan, 2026-11-09; reverses Ruling D): its name on
   * its tab in the row its bar had, its controls in the rest of that row (layout/inPlaceTab). Null: it
   * draws its bar — a shape with no tab, or a row too narrow for its ‹ › (the more-pages note).
   */
  const barLayout = $derived(
    innerBarLayout({
      viewBudgetPx: viewNavBudget,
      pages: inner?.paged?.pageBar ? inner.paged.pages : null,
      metrics: innerNavMetrics(parent.unitPx),
      tab: (budgetPx) =>
        inPlace && tabbed && block
          ? inPlaceTab({
              shape: folder.shape,
              tabPosition: folder.tabPosition,
              widthPx: block.cols * parent.unitPx,
              cellPx: parent.unitPx,
              wantPx: wantOf(folder),
              notes: innerBarNotes.length,
              nav: inner?.paged?.pageBar ? { page: inner.paged.page, pages: inner.paged.pages, budgetPx } : null
            })
          : null
    })
  );
  const inTab = $derived(barLayout.inTab);
  /**
   * Where its tick box starts from its left edge before any move (px): just inside its border (it lies over the
   * bar's padding and icon), after the padding for a folder with no icon, or on a tab shape its tab's left and
   * the tab's padding (0.6em of its text).
   */
  const tickBoxLeft0 = $derived(
    inTab
      ? inTab.tab.leftPx + 0.6 * inTab.fontPx
      : folder.showTitle !== false && !!(folder.iconUrl || folder.icon)
        ? 1 // over the bar's padding and the icon, from its inner edge
        : parent.unitPx * 0.5 // no icon: its own slot, after the padding
  );
  /** How far right its tick box moves (px): see "tick boxes of folders open in place" above. */
  const tickShiftPx = $derived.by(() => {
    const pl = parentTick?.boxLeftPx;
    if (!inPlace || !block || !topLeft || pl === null || pl === undefined) return 0;
    const c = parent.unitPx;
    // Where its first row starts below its top (its bar, 1 px border, top padding): under 24.5 px a 24 px box
    // meets the next one; on phone-sized cells (a bar under 15.5 px) the boxes are drawn within their bars.
    if (c * 0.875 - 0.5 >= 24.5 || c * 0.75 - 1 < 15.5) return 0;
    // Its box, from its parent's left edge (it sits half a cell in: the parent's border and padding).
    const mine = c * 0.5 + tickBoxLeft0;
    // (A 2.5 px gap: the tab's left edge and padding are estimated here, never measured, to within 2 px.)
    if (mine + 24 <= pl - 2.5 || mine >= pl + 26.5) return 0;
    return pl + 26.5 - mine;
  });
  /** The room its BAR leaves its navigator: view mode's, less the tick box's 24 px when edit mode draws it there (not in a tab). */
  const innerNavBudget = $derived(barLayout.barBudgetPx);
  /**
   * Its bar can't draw even ‹ › (a folder open 8 or more levels deep on the narrowest phone): the
   * more-pages note takes the place of its icon, name and arrows — visible, and a tap shows the next page
   * (after the last, the first), so every page stays reachable. Never a silent gap.
   */
  const arrowsCantFit = $derived(barLayout.arrowsCantFit);
  /** Its own text on its tab and its body (its look's, as a folder open on a tab); the row beside the tab is its parent's. */
  const inTabText = $derived(lookText(folder) || 'var(--text-primary)');
  /**
   * Edit mode: what this folder open in place's handles set (batch D3): its maximum in its own tiles,
   * from its minimum to its room (its parent's page), and the outline each size draws at (maxOutline).
   */
  const handleLimits = $derived.by((): InnerResize | null => {
    if (!editing || !block?.atMax || !block.room) return null;
    const room = block.room;
    const lim = maxTilesLimits(folder, room);
    const cellPx = parent.unitPx;
    const f = folder;
    return {
      unitCells: lim.unit, cellPx, min: lim.min, max: lim.max, stored: maxTilesOf(f),
      start: clampMaxTiles(maxTilesOf(f), lim),
      outline: (t) => maxOutline(f, t, room, cellPx),
      atStart: { cols: (block.at?.x ?? 0) === 0, rows: (block.at?.y ?? 0) === 0 }
    };
  });
  // The keyboard (Shift+Arrow on the selected folder) steps the same maximum by a tile, within the same limits.
  $effect(() => {
    const l = handleLimits;
    const id = folder.id;
    if (!l) return;
    setInnerLimits(id, l);
    return () => setInnerLimits(id, null, l);
  });
  /** The page item `idx` is on in this folder open in place that pages its own items (-1: it does not page). */
  function innerPageOfItem(idx: number): number {
    const pg = inner?.paged;
    if (!pg) return -1;
    let p = 0;
    while (p + 1 < pg.starts.length && pg.starts[p + 1] <= idx) p++;
    return p;
  }
  /**
   * A folder open in place, grabbed by its bar: dragged as the tile it is on its parent's page — that
   * parent's item size, centred on the pointer — never as the wide block, so
   * the ghost and the drop it aims are the folder's own.
   */
  function grabbedTile(x: number, y: number) {
    const side = sizeSpan(displaySize(folder, parentFolder)) * parent.unitPx;
    return { left: x - side / 2, top: y - side / 2, width: side, height: side };
  }
  /**
   * A folder open in place, minimised: it closes back to its tile in the parent (openInPlace, in edit
   * mode too, never the draft). Focus goes to that tile.
   */
  function minimiseInPlace(e: Event) {
    own(e);
    if (!parentFolder) return;
    if (folderChain[0]) playDrill(dashboard.id, folder.id, folderChain[0].id, 'up');
    closeInPlace(dashboard.id, parentFolder.id);
    void tick().then(() => {
      const tile = Array.from(document.querySelectorAll<HTMLElement>('[data-node-id]'))
        .find((n) => n.getAttribute('data-node-id') === folder.id && !n.closest('[role="dialog"]'))
        ?.querySelector<HTMLElement>('.folder-collapsed-tile');
      if (tile) tile.focus();
      else if (folderChain[0]) focusFolderControl(folderChain[0].id);
    });
  }

  // A box minimised (by its control, its menu, Restore or its saved default) closes every folder open in
  // place inside it, so opening it again shows them closed.
  $effect(() => {
    if (item || !minimised || !$openMap[folder.id]) return;
    untrack(() => closeInPlace(dashboard.id, folder.id));
  });

  const shapeMeasure = getContext<ShapeMeasure | undefined>(SHAPE_MEASURE_CONTEXT);

  /**
   * The "max C × R" readout in the bar gives way first, and never half-shown: when it does not fit in full
   * it is hidden (the handles' names carry the same numbers), never cut mid-number (round 4, m1). `text`
   * is the parameter so a change of number measures again; the canvas's one observer sees the bar resize.
   */
  function fitOrHide(el: HTMLElement, _text: string) {
    const check = () => {
      el.style.visibility = el.scrollWidth > el.clientWidth + 0.5 ? 'hidden' : '';
    };
    check();
    const stop = shapeMeasure?.observe(el, check);
    return {
      update: check,
      destroy() {
        stop?.();
      }
    };
  }

  /**
   * The notes strip when its words wrap past the room its page reserves (folderNotes estimates it): it
   * scrolls inside that room. Where scrollbars are overlays (macOS, phones) nothing would show that, and
   * Safari gives a scroller no tab stop, so (Task 38 review 3, N4) while it overflows it is a tab stop (the
   * arrow keys scroll it) and fades out at its bottom edge until it is scrolled to its end. 'more': it
   * overflows and has more below; 'end': it overflows and is at its end; null: its words fit.
   */
  let notesOver = $state<'more' | 'end' | null>(null);
  /** The strip has focus: it stays a tab stop even if it stops overflowing, so focus is never dropped. */
  let notesFocused = $state(false);
  function notesScroll(el: HTMLElement, _text: string) {
    const check = () => {
      const over = el.scrollHeight > el.clientHeight + 0.5;
      notesOver = !over ? null : el.scrollTop + el.clientHeight < el.scrollHeight - 0.5 ? 'more' : 'end';
    };
    check();
    const stop = shapeMeasure?.observe(el, check);
    el.addEventListener('scroll', check, { passive: true });
    const focus = () => { notesFocused = true; };
    const blur = () => { notesFocused = false; };
    el.addEventListener('focus', focus);
    el.addEventListener('blur', blur);
    return {
      update: check,
      destroy() {
        stop?.();
        el.removeEventListener('scroll', check);
        el.removeEventListener('focus', focus);
        el.removeEventListener('blur', blur);
        notesFocused = false;
        notesOver = null;
      }
    };
  }

  /** A folder open in place's minimise is only "minimise": a press on it never drags the folder. */
  function noDrag(e: PointerEvent) {
    if (editing) e.stopPropagation();
  }

  /** Show the page holding item `itemId` (a box: its page; open in place and paging: its own page). */
  function showPageOf(itemId: string) {
    const idx = kids.findIndex((k) => (k as { id?: unknown } | null)?.id === itemId);
    // Not here: the Dashboard's reveal reports it ("may have been moved or removed").
    if (idx < 0) return;
    // While a drag holds folders open (Task 6), the page it shows is the drag's: never remembered.
    const during = dragLayerOn(dashboard.id);
    if (!item) {
      const p = pageOfItem(idx);
      if (p !== paging.page) (during ? setDragPage : setFolderPage)(dashboard.id, folder.id, p);
      return;
    }
    const p = innerPageOfItem(idx);
    if (p >= 0 && p !== inner?.paged?.page) (during ? setDragPage : setInPlacePage)(dashboard.id, folder.id, p);
  }
  // A reveal (search; an item just added or duplicated): the box holding the item, and each folder open
  // in place on the way to it, flips to the page holding it once it is shown.
  $effect(() => {
    const rs = $pageReveal;
    const id = folder.id;
    void paging; // the page model: a reveal waits for the page it lands on to be worked out
    void inner;
    if (rs.length === 0 || (item && !inPlace)) return;
    untrack(() => {
      const taken = takePageReveal(dashboard.id, id);
      // A minimised box takes it too, so it never waits (fix round 1); it has no page to show.
      if (taken && !minimised) showPageOf(taken.itemId);
    });
  });
  // A folder opened inside this one (or deeper inside that one) shows the page it is on (batch D: one
  // that no longer fits where it was is on the next page). Only when what is open below it CHANGES while
  // it is shown: mounting (a tab switch, a reload) or paging by hand never moves the page (fix round 1).
  // And when the layout moves the folder open in it to another page (entering or leaving edit mode draws it
  // at another size, R3; a resize, an undo or redo, an item added before it) — but only if that folder was
  // on the page shown just before: the page follows the folder, never overrides a page turned to by hand
  // (batch D3 fix round 1, M1/M2). What was seen is kept per dashboard and folder (shownChains), not per
  // drawing: a folder open in place is drawn anew when its parent's page is laid out again (batch D2), and a
  // fresh drawing must still see what changed.
  // Count this drawing, so the memory below is pruned once the folder is no longer drawn anywhere.
  $effect(() => {
    const memo = `${dashboard.id}\u0000${folder.id}`;
    holdShown(memo);
    return () => releaseShown(memo);
  });
  $effect(() => {
    const m = $openMap;
    const chain: string[] = [];
    for (let at = m[folder.id]; at !== undefined && !chain.includes(at); at = m[at]) chain.push(at);
    const key = chain.join('/');
    const hidden = (!item && minimised) || (item && !inPlace);
    // The page holding the folder open in it, and the page shown (a box: its page; open in place: its own, 0
    // when it doesn't page).
    void paging;
    void inner;
    const { held, shown } = untrack(() => {
      const idx = chain.length ? kids.findIndex((k) => (k as { id?: unknown } | null)?.id === chain[0]) : -1;
      if (!item) return { held: idx >= 0 ? pageOfItem(idx) : -1, shown: paging.page };
      return { held: idx >= 0 ? Math.max(0, innerPageOfItem(idx)) : -1, shown: inner?.paged?.page ?? 0 };
    });
    const memo = `${dashboard.id}\u0000${folder.id}`;
    // Closed (a minimised box, a closed inner folder): nothing is open in it to follow, so forget it. Shown
    // again, it starts afresh, as a mount does.
    if (hidden) {
      shownChains.delete(memo);
      return;
    }
    const seen = shownChains.get(memo);
    shownChains.set(memo, { key, held, shown });
    if (seen === undefined || chain.length === 0) return;
    if (key !== seen.key) untrack(() => showPageOf(chain[0]));
    else if (held !== seen.held && seen.held === seen.shown && held !== shown) untrack(() => showPageOf(chain[0]));
  });
</script>

<!-- Every box's controls: a box's bar and a folder open in place's bar draw the same
     minimise, last in the bar. `label` names the box ("Minimise <its name>", every box alike), so
     no two folders' controls share a name. The top folder's controls carry a data- hook for
     focusFolderControl (never found by label). -->
<!-- An open folder's title: a click (Enter, Space) on it closes the folder, as its minimise control
     does (a box: this browser's view, or the draft in edit mode; open in place: it and every folder
     open inside it) — in view and edit mode alike (batch F). In edit mode a press that moves past the
     drag threshold is a drag of the folder (the header's dragSource), and the drag engine swallows
     that press's click, so a drag never closes; and the close waits out the double-click window
     (titleClick), so a double-click edits instead (its dblclick bubbles to the folder's edit). -->
{#snippet closeTitle(name: string, onClose: (e: Event) => void)}
  <span
    role="button"
    tabindex="0"
    class="title-close"
    aria-label="{name}: minimise"
    aria-expanded="true"
    data-folder-title-close={folder.id}
    onclick={(e) => titleClick(e, onClose)}
    ondblclick={cancelPendingClose}
    onkeydown={(e) => {
      if (e.key === 'Enter' || e.key === ' ') {
        e.preventDefault();
        onClose(e);
      }
    }}><span class="title-text" style:opacity={folderTextOpacity}>{name}</span></span
  >
{/snippet}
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
        <Icon icon="mdi:window-restore" width="18" />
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
        <img use:chosenIconOnError={f.iconUrl} src={iconSrc(f.iconUrl, iconOnOf(f, false))} alt="" class="tab-icon" style:opacity={iconOpacityOf(f)} />
      {:else if f.icon}
        <Icon icon={f.icon} width="16" class="tab-icon" style="opacity: {iconOpacityOf(f)}" />
      {/if}
    {:else}
      {@render iconBacking(f, { width: compact ? '18' : '24', imgClass: 'folder-icon-img' })}
    {/if}
  {/if}
{/snippet}

<!-- The icon's slot at the start of a title bar or tab (owner ruling 2026-11-19): its icon in view mode; in edit
     mode its tick box in the same box (the icon kept, unseen, so the slot is exactly as wide), so nothing moves.
     At least 24 px (the tick box) in both modes, the icon centred in it. A folder with no icon has no slot in view
     mode; in edit mode its tick box takes that place and the name starts after it (the owner accepted this). -->
{#snippet iconSlot(tab: boolean, compact = false)}
  {@const hasIcon = folder.showTitle !== false && !!(folder.iconUrl || folder.icon)}
  {#if hasIcon || editing}
    <span class="icon-slot" class:tab-slot={tab} class:compact class:no-icon={!hasIcon} class:editing>
      {#if hasIcon}{@render headerIcon(folder, tab, compact)}{/if}
      {#if editing}<TickBox id={folder.id} name={boxName} checked={selected} placement="inline" />{/if}
    </span>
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
    style:opacity={iconOpacityOf(f)}
    data-own-icon={o.own ? '' : undefined}
    data-own-icon-fallback={failed ? '' : undefined}
  >
    {#if failed || (o.own && !f.iconUrl && !f.icon)}
      <ColoredIcon icon={FOLDER_ICON} width="100%" />
    {:else if f.iconUrl}
      <img src={iconSrc(f.iconUrl, iconOnOf(f, true))} alt="" class={o.imgClass} onerror={(e) => { if (showChosenIcon(e.currentTarget as HTMLImageElement, f.iconUrl)) return; if (o.own) ownIconFailed = f.iconUrl ?? null; }} />
    {:else if f.icon}
      {#if o.own}<ColoredIcon icon={f.icon} width={o.width} />{:else}<Icon icon={f.icon} width={o.width} />{/if}
    {/if}
  </span>
{/snippet}

<!-- Edit mode: a live region, mounted empty and only then given its words, so a background image that fails while
     editing is said to a screen reader (its warning is a press-to-show button, not itself announced). -->
{#snippet bgFailedLive()}
  {#if editing}<span class="sr-only" aria-live="polite" data-bg-failed-live={folder.id}>{bgFailedSaid}</span>{/if}
{/snippet}

{#snippet lookNotes(f: FolderNode, cls: string)}
  {#if editing}
    {@const p = lookProblems(f)}
    {#if p.unknownShape !== null}
      {@const full = `${NOTE_TEXT.unknownShape(p.unknownShape)}. ${NOTE_TEXT.unknownShapeFix}`}
      <span class="look-note {cls}" role="status" data-shape-unknown={f.id} title={cls === 'bar-note' ? undefined : full} use:revealNote={cls === 'bar-note' ? { text: full } : null}
        >{NOTE_TEXT.unknownShape(p.unknownShape)}</span
      >
    {/if}
    {#if p.unreadableColour}
      <span class="look-note {cls}" role="status" data-colour-unreadable={f.id} title={cls === 'bar-note' ? undefined : NOTE_TEXT.unreadableColour}
        use:revealNote={cls === 'bar-note' ? { text: NOTE_TEXT.unreadableColour } : null}>{NOTE_TEXT.unreadableColour}</span>
    {/if}
  {/if}
{/snippet}

<!-- One of the box's notes (folderNotes), with its one-click fix in edit mode. -->
{#snippet boxNote(n: BoxNote, cls: string)}
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
  <p
    class={cls}
    role="status"
    data-folder-item-too-big={n.kind === 'too-big' ? folder.id : undefined}
    data-folder-below-min={n.kind === 'below-min' ? folder.id : undefined}
    onclick={n.fix ? (e) => e.stopPropagation() : undefined}
    onpointerdown={n.fix ? (e) => e.stopPropagation() : undefined}
  >
    {n.text}
    {#if n.fix === 'make-big-enough'}
      <button type="button" data-folder-make-big-enough={folder.id}
        onclick={(e) => { e.stopPropagation(); makeFolderBigEnough(folder.id); }}>{NOTE_TEXT.makeBigEnough}</button>
    {/if}
  </p>
{/snippet}

{#snippet pageNav(pg: { page: number; pages: number }, go: (e: Event, n: number) => void)}
  <PageNav
    page={pg.page}
    pages={pg.pages}
    name={folder.name}
    {go}
    holding={(to) => holdingKey === pageDwellKey(folder.id, to)}
    budgetPx={Math.max(0, contentWidthPx - 16)}
    roomPx={contentWidthPx + 16}
    metrics={PAGE_BAR_NAV}
    variant="bar"
    ondblclick={own}
  />
{/snippet}

{#snippet pageArea()}
  {#if kids.length === 0}
    <span class="empty-note open-empty">Empty folder</span>
  {:else}
    <div class="page" data-folder-page-content={folder.id}>
      <ContainerView
        container={{ children: pageKids }}
        {metrics}
        slots={flowPage?.slots}
        {plan}
        {dashboard}
        {tab}
        folderChain={[...folderChain, folder]}
        {editing}
      />
    </div>
  {/if}
  {#if paging.pageBar}
    {@render pageNav(paging, goPage)}
  {/if}
  {#if notes.length > 0}
    <!-- Its notes: a strip below its items and page bar (the box has room for it: folderNotes), stacked. -->
    <!-- A group named for its folder. While its words overflow its room it is a tab stop and fades at its
         bottom edge (notesScroll); its notes are still said in full (role status). -->
    <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
    <div
      class="box-notes"
      role="group"
      aria-label="Notes for {boxName}{notesOver ? ' (scroll to read them all)' : ''}"
      tabindex={notesOver || notesFocused ? 0 : undefined}
      data-folder-notes={folder.id}
      data-notes-overflow={notesOver ?? undefined}
      style:max-height={stripPx > 0 ? `${stripPx - NOTE_STRIP.topPx}px` : undefined}
      use:notesScroll={`${stripPx}|${notes.map((n) => n.text).join('|')}`}
    >
      {#each notes as n (n.kind)}
        {@render boxNote(n, `box-note ${n.kind === 'below-min' ? 'min-note' : ''}`)}
      {/each}
    </div>
  {/if}
{/snippet}

<!-- A folder open in place inside a folder: an item of its parent's page (data-node-id), drawn in its
     block with NESTED_CHROME_CELLS' border, bar and padding, and all its items on the block's inner
     cells at their size. It draws its own surface (its colour, or the theme's), so its text is its own
     (never a coloured parent's). A tab shape keeps its tab (inTab): the tab is its bar's name, the bar's
     height, and the rest of that row is its parent showing through, its controls there. -->
{#snippet inPlaceBox()}
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
  <div
    class="folder inplace"
    class:selected
    class:editable={editing}
    class:dragging
    class:cells={!!block}
    class:at-max={editing && !!block?.atMax}
    class:tabbed={!!inTab}
    data-node-id={folder.id}
    data-cut={cut ? '' : undefined}
    data-open-in-place={folder.id}
    role="group"
    aria-label={folder.showTitle === false || !folder.name?.trim() ? boxName : `${boxName} folder`}
    aria-describedby={hasDesc ? descId : undefined}
    {style}
    onclick={editing ? select : undefined}
    ondblclick={editing
      ? (e) => {
          e.stopPropagation();
          edit();
        }
      : undefined}
    oncontextmenu={editing ? menu : undefined}
    style:--group-bg={folder.color || 'var(--bg-secondary)'}
    style:--nest-cell={block ? `${parent.unitPx}px` : undefined}
    style:--tick-shift={block && editing ? `${tickShiftPx}px` : undefined}
    style:color={inTab ? undefined : inPlaceText}
  >
    <FolderShape look={inTab ? folder : { ...folder, shape: 'rounded' }} variant="nested" dashboardId={dashboard.id} tabRect={inTab?.tab ?? null} nestedFrontMaxPx={inTab?.bodyTopPx} />
    <div
      class="inplace-header"
      class:tabbed={!!inTab}
      data-folder-bar={folder.id}
      style:padding-left={inTab ? `${inTab.padLeftPx}px` : undefined}
      style:padding-right={inTab ? `${inTab.padRightPx}px` : undefined}
      use:dragSource={{ id: folder.id, enabled: editing, onMenu: pressed, measure: (x, y) => grabbedTile(x, y) }}
    >
      {#if inTab}
        <!-- Its tab, where FolderShape draws it: its icon and name (the name closes it), in its own text colour. -->
        <div
          class="shape-tab nested-tab"
          data-folder-tab={folder.id}
          data-tab-position={tabPos}
          style:left="{inTab.tab.leftPx}px"
          style:width="{inTab.tab.widthPx}px"
          style:color={inTabText}
          style:--tab-icon-px="{Math.round((inTab.fontPx * 16) / 14)}px"
          use:hoverCard={showTitle ? folderHoverContent({ name: boxName, description: folder.description }) : null}
        >
          {#if showTitle}
            {@render iconSlot(true)}
            <span class="tab-name">{@render closeTitle(boxName, minimiseInPlace)}</span>
          {:else if editing}
            {@render iconSlot(true)}
          {/if}
        </div>
      {:else if inner?.paged?.pageBar && arrowsCantFit}
        <!-- No room for its ‹ › (a deep chain on the narrowest phone): the note, in place of its icon, name and
             arrows; a tap shows the next page. Its close stays. In edit mode its tick box is still there, first
             (as a folder with no icon: the note starts after it), so the folder can always be ticked (R11). -->
        {#if editing}
          <span class="icon-slot no-icon editing"><TickBox id={folder.id} name={boxName} checked={selected} placement="inline" /></span>
        {/if}
        <button
          type="button"
          class="more-pages"
          data-more-pages={folder.id}
          data-folder-page={inner.paged.page}
          aria-label={morePagesLabel(boxName, inner.paged.page, inner.paged.pages)}
          title={morePagesLabel(boxName, inner.paged.page, inner.paged.pages)}
          onclick={(e) => goInnerPage(e, inner!.paged!.page + 1 < inner!.paged!.pages ? inner!.paged!.page + 1 : 0)}
          ondblclick={own}
          onpointerdown={noDrag}
          ><span class="more-glyph" aria-hidden="true">›</span><span class="more-text" aria-hidden="true">{MORE_PAGES_NOTE}</span></button
        >
      {:else}
      {@render iconSlot(false, true)}
      <span
        class="nested-name"
        class:muted={folder.showTitle === false || !folder.name?.trim()}
        use:hoverCard={folderHoverContent({ name: boxName, description: folder.description })}
        >{@render closeTitle(boxName, minimiseInPlace)}</span
      >
      {/if}
      {#if editing && block?.atMax && handleLimits}
        <!-- Its maximum (R3'), in its own tiles; it gives way first when the bar has no room (the handles' names say it). -->
        <span class="max-readout" data-max-readout={folder.id} use:fitOrHide={`${handleLimits.start.cols}×${handleLimits.start.rows}`} title="The most tiles it shows: {handleLimits.start.cols} across, {handleLimits.start.rows} down"
          >max {handleLimits.start.cols} × {handleLimits.start.rows}</span
        >
      {/if}
      <!-- The edit handle's slot, in view mode too (empty), so the bar is laid out the same in both modes. -->
      <span class="handle-slot">
        {#if editing}<EditHandle name={folder.name} onEdit={edit} placement="inline" />{/if}
      </span>
      <!-- After the edit handle's slot: the handle (drawn leftwards from it) never covers the notes or the arrows. -->
      {#if block}
        {#each editing ? innerBarNotes : [] as n (n.kind)}
          <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
          <span class="note-icon" class:danger={n.danger} role="status" tabindex="0" {...n.attrs}
            ><Icon icon="mdi:alert-circle-outline" /><span class="sr-only">{n.text}</span><span class="note-tip" aria-hidden="true">{n.text}</span></span
          >
        {/each}
      {:else}
        {@render lookNotes(folder, 'bar-note')}
      {/if}
      {#if inner?.paged?.pageBar && !arrowsCantFit}
        <!-- Bigger than a whole page of its parent: it holds that page and pages its own items; its page
             arrows are in its bar (batch D), so they show whatever its page can hold. -->
        <PageNav
          page={inner.paged.page}
          pages={inner.paged.pages}
          name={boxName}
          go={goInnerPage}
          holding={(to) => holdingKey === pageDwellKey(folder.id, to)}
          budgetPx={inTab ? inTab.navBudgetPx : innerNavBudget}
          roomPx={inTab ? inTab.navBudgetPx : innerNavBudget === null ? null : innerNavBudget + NAME_MIN_PX}
          metrics={innerNavMetrics(parent.unitPx)}
          variant="inline"
          data-folder-id={folder.id}
          data-folder-page={inner.paged.page}
          ondblclick={own}
          onpointerdown={noDrag}
        />
      {/if}
      {#if !block}
        <BackgroundFailedBadge background={folder.background} {editing} level="folder" placement="inline" reveal />
      {/if}
      {@render controls(
        `Minimise ${boxName}`,
        `Minimise ${boxName} (back to ${parentFolder?.name?.trim() ? parentFolder.name : 'Untitled folder'})`,
        minimiseInPlace,
        true
      )}
    </div>
    <div
      class="inplace-body"
      data-drop-area={editing ? '' : undefined}
      data-folder-id={folder.id}
      data-folder-page={inner?.paged?.page ?? 0}
      data-folder-per-page={Math.max(1, inner?.paged ? inner.paged.end - inner.paged.start : kids.length)}
      data-folder-page-start={inner?.paged?.start ?? 0}
      data-folder-pages={inner?.paged?.pages}
      data-folder-out={dragOut}
      style:color={inTab ? inTabText : undefined}
    >
      {#if kids.length === 0}
        <span class="empty-note open-empty">Empty folder</span>
      {:else if inner}
        <div class="page" data-folder-page-content={folder.id} style:width={inner.widthPx === null ? undefined : `${inner.widthPx}px`}>
          <ContainerView
            container={{ children: inner.shown }}
            metrics={inner.metrics}
            slots={inner.slots}
            {plan}
            {dashboard}
            {tab}
            folderChain={[...folderChain, folder]}
            {editing}
          />
        </div>
      {/if}
    </div>
    {#if hasDesc}
      <span id={descId} class="sr-only">{folder.description}</span>
    {/if}
    {@render bgFailedLive()}
    {#if editing && block?.atMax && handleLimits}
      <!-- Edit mode (R3'): drawn exactly as view mode draws it; its own edge is the dashed edit edge, with the
           handles that set its maximum on it, inside its own drawn area (never over another item, never cut
           off by its parent). The maximum shows in its bar ("max C × R") and, while a handle is dragged, as a
           dashed outline in the drag layer above everything. -->
      <span class="max-outline" aria-hidden="true" data-max-outline={folder.id}></span>
      {#if selected && !resizingThis}
        <!-- Ticked (T1 review fix 2): its maximum stays outlined, faint and dashed, with its size — so a
             resize visibly sticks after release even while it is empty and drawn smaller, and the size is
             never hidden (the bar's readout gives way first when the bar is narrow). The drag layer's
             outline takes over while a handle is held. -->
        {@const mo = handleLimits.outline(handleLimits.start)}
        <span
          class="max-shown"
          aria-hidden="true"
          data-max-shown={folder.id}
          style:width="{mo.w * handleLimits.cellPx}px"
          style:height="{mo.h * handleLimits.cellPx}px"
        ><span class="max-label">max {handleLimits.start.cols} × {handleLimits.start.rows}</span></span>
      {/if}
      <ResizeHandles id={folder.id} name={folder.name} metrics={parent} inner={handleLimits} />
    {/if}
  </div>
{/snippet}

{#if inPlace}
  {@render inPlaceBox()}
{:else if minimised}
  <!-- The positioned wrapper carries the node id and placement; the tile (role=button) and
       the restore control are siblings, never nested. -->
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    class="folder-slot collapsed"
    class:selected
    class:editable={editing}
    class:dragging
    data-node-id={folder.id}
    data-cut={cut ? '' : undefined}
    {style}
    oncontextmenu={editing ? menu : undefined}
    use:dragSource={{ id: folder.id, enabled: editing, onMenu: pressed }}
  >
    <div
      class="folder tile-face folder-collapsed-tile"
      data-item-face
      class:tabbed
      role="button"
      tabindex="0"
      aria-label={collapsedLabel}
      aria-pressed={editing ? selected : undefined}
      aria-expanded={editing ? undefined : false}
      aria-describedby={[hasDesc ? descId : '', previews.length > 0 && !ownIcon && !unreadable ? `${descId}-preview` : '', editing && !item ? `resize-hint-${folder.id}` : ''].filter(Boolean).join(' ') || undefined}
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
          <span class="tab-name collapsed-name" style:opacity={folderTextOpacity}>{folder.name}</span>
        </div>
      {/if}
      <!-- ONE rule with the tiles beside it (TileContent): its name where a tile's is, at the same size and
           weight; the preview (2 x 2 or 3 x 3 icons inside, or its own icon) takes the icon's share. A tab shape's
           content sits inside its body, below the tab. -->
      <TileContent name={folder.name} size={shownSize} topPx={tabbed ? miniFrontPx : 0} showName={!miniLabel} nameClass="collapsed-name" textOpacity={folderTextOpacity}>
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
            <!-- Its items' names (and drawn dots' states) are the folder's description: a button's own content isn't read. -->
            <div class="preview-grid" class:nine id="{descId}-preview">
              {#each previews as p (p.id)}
                <span class="preview-cell">
                  <PreviewMini node={p} dashboardId={dashboard.id} />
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
      <!-- A sibling of the tile (never inside it): ticking never also opens the folder. -->
      <TickBox id={folder.id} name={boxName} checked={selected} placement="tile" />
      <EditHandle name={folder.name} onEdit={edit} />
    {/if}
    {#if hasDesc}
      <span id={descId} class="sr-only">{folder.description}</span>
    {/if}
    {@render bgFailedLive()}
    {#if showRestore}
      <span class="tile-restore">
        <button type="button" class="restore-btn" aria-label="Restore {boxName}" title="Restore {boxName}" data-folder-restore={folder.id} onclick={restore}>
          <Icon icon="mdi:window-restore" width="18" />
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
    data-cut={cut ? '' : undefined}
    role="group"
    aria-label="{folder.name} folder"
    aria-describedby={hasDesc ? descId : undefined}
    {style}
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
    <!-- Every open folder has its bar: an untitled one shows only its controls. A tab shape's bar is
         its tab (the name) plus the body's controls row (the minimise control and edit handle at its
         top-right). -->
    <!-- The bar is laid out alike in both modes (Task 40), but for the name: in view mode it has the whole bar
         (owner ruling 2026-11-20, Task 107: no end room for the handle, no handle slot), and in edit mode it
         shortens for the handle; this ruling deliberately ends Task 40's "nothing moves when edit mode turns on
         or off" for the name. The tick box takes the icon's slot at the start of the bar or tab (iconSlot). -->
    <div class="folder-header" class:flat={!(tabbed && topTab)} class:editing class:w1={barWarnings >= 1} class:w2={barWarnings >= 2} class:w3={barWarnings >= 3} class:w4={barWarnings >= 4} class:view-note={barNotes.length > 0} data-folder-bar={folder.id}>
      {#if tabbed && topTab}
        <div
          class="shape-tab"
          data-folder-tab={folder.id}
          data-tab-position={tabPos}
          style:left="{topTab.leftPx}px"
          style:width="{topTab.widthPx}px"
          use:hoverCard={showTitle ? folderHoverContent({ name: boxName, description: folder.description }) : null}
        >
          {#if showTitle}
            {@render iconSlot(true)}
            <span class="tab-name">{@render closeTitle(folder.name, minimise)}</span>
          {:else if editing}
            {@render iconSlot(true)}
          {/if}
        </div>
        <span class="title-space"></span>
      {:else if showTitle}
        {@render iconSlot(false)}
        <h3 use:hoverCard={folderHoverContent(folder)}>{@render closeTitle(folder.name, minimise)}</h3>
      {:else}
        {@render iconSlot(false)}
        <span class="title-space"></span>
      {/if}
      <!-- A zero-width slot at the end of the title: in edit mode the handle hangs from it over the title's end
           (never over the failed-background warning, the controls or an inner item, and taking no layout
           space). In view mode it is not drawn (display: none): the name has the whole bar (owner ruling
           2026-11-20, "Full name when viewing"). -->
      <span class="handle-slot">
        {#if editing}<EditHandle name={folder.name} onEdit={edit} placement="inline" />{/if}
      </span>
      <!-- After the handle's slot, as the box's notes: the handle (drawn leftwards from it) never covers them. -->
      {@render lookNotes(folder, 'bar-note')}
      {#if barNotes.length > 0}
        <!-- The box's notes when their strip doesn't fit beside a page (fix round 1): compact in the bar —
             after the edit handle's slot, so the handle (drawn leftwards from it) never covers their fix —
             a marker that says them (hover / screen reader) and the one-click fix — never dropped. -->
        <span class="bar-box-notes" role="status" data-folder-notes-in-bar={folder.id}>
          <!-- The red mark: the one warning (owner K2). A press (click, tap, Enter, Space) shows the notes in a small
               popup, with "Make this folder big enough" when they have the fix — the only way to the fix in the
               tightest bar, where the inline fix gives way to the name (Task 56 fix round 1, M2). -->
          <span class="bar-mark" data-folder-notes-mark={folder.id}
            use:revealNote={{ text: barNotesText, danger: true, action: barHasFix ? { label: NOTE_TEXT.makeBigEnough, run: () => makeFolderBigEnough(folder.id) } : undefined }}
            ><Icon icon="mdi:alert-circle-outline" width="16" /></span>
          <span class="sr-only">{barNotesText}</span>
          {#if barHasFix}
            <!-- Compact (an icon, its name on hover and for screen readers): the bar of a box this small has
                 little room, and the fix should stay inside it (batch D2 fix round 1). The red mark before it is
                 the one warning; this is a normal control whose tip says only what a click does (owner K2). In
                 the tightest bar it gives way (the mark's popup has it), so the name keeps some text. -->
            <button type="button" class="bar-fix" data-folder-make-big-enough={folder.id} aria-label={NOTE_TEXT.makeBigEnough} title={NOTE_TEXT.makeBigEnough}
              onclick={(e) => { e.stopPropagation(); makeFolderBigEnough(folder.id); }}><Icon icon="mdi:arrow-expand" width="14" /></button>
          {:else if model?.barFix}
            <!-- The fix is edit mode's only: its room is kept here, unseen, so nothing in the bar moves (N1). -->
            <span class="bar-fix bar-fix-room" aria-hidden="true"><Icon icon="mdi:arrow-expand" width="14" /></span>
          {/if}
        </span>
      {:else if model?.barWarn}
        <!-- Only the other mode has notes in the bar: their room is kept, unseen, so nothing moves (N1) — in edit mode only: in view mode it is not drawn (display: none) and the name has it (owner ruling 2026-11-20, "Full name when viewing"). -->
        <span class="bar-box-notes bar-notes-room" aria-hidden="true">
          <span class="bar-mark"><Icon icon="mdi:alert-circle-outline" width="16" /></span>
          {#if model.barFix}<span class="bar-fix bar-fix-room"><Icon icon="mdi:arrow-expand" width="14" /></span>{/if}
        </span>
      {/if}
      <BackgroundFailedBadge background={folder.background} {editing} level="folder" placement="inline" reveal />
      {@render controls(`Minimise ${boxName}`, editing ? `Minimise ${boxName} (sets how it starts)` : `Minimise ${boxName}`, minimise, false)}
    </div>
    <!-- data-drop-area: the whole body is a drop target for the folder, not just its items' rows. -->
    <div
      class="folder-body"
      data-drop-area={editing ? '' : undefined}
      data-folder-id={folder.id}
      data-folder-page={paging.page}
      data-folder-per-page={paging.perPage}
      data-folder-page-start={paging.start}
      data-folder-out={dragOut}
    >
      {@render pageArea()}
    </div>
    {#if editing && plan.kind !== 'stacked' && folder.placement}
      <!-- Handles on the rendered (open) box on a tab; a minimised folder has none. -->
      <ResizeHandles id={folder.id} name={folder.name} metrics={parent} />
    {/if}
    {#if hasDesc}
      <!-- Its description for screen readers (the group's aria-describedby; the hover popup is hidden from them). -->
      <span id={descId} class="sr-only">{folder.description}</span>
    {/if}
    {@render bgFailedLive()}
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
    --bar-h: 40px;
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding: 0.5rem 1rem;
    height: var(--bar-h);
    box-sizing: border-box;
    flex: none;
  }
  h3 {
    margin: 0;
    font-size: 1.25rem;
    font-weight: 600;
    flex: 1;
    min-width: 0;
    white-space: nowrap;
  }
  /* An open folder's name (h3, a tab's .tab-name, an inner bar's .nested-name) takes all the free width of
     its bar, as tall as the bar; its text ellipses only when it really doesn't fit (.title-text). */
  h3,
  .tab-name,
  .nested-name {
    display: flex;
    align-items: center;
    align-self: stretch;
  }
  /* It fills its name's box, so its clip (the ellipsis) is at the box's edge, never at its last letter's
     advance (a glyph's overhang is drawn as before). */
  .title-text {
    display: block;
    flex: 1 1 auto;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  /* The name is its close button (closeTitle), viewing and editing: its whole width and the bar's height, so its
     target is the name's box — never only its letters. */
  .title-close {
    position: relative;
    flex: 1 1 auto;
    align-self: stretch;
    display: flex;
    align-items: center;
    min-width: 0;
    cursor: pointer;
  }
  .title-close:focus-visible {
    outline: 2px solid var(--accent-solid);
    outline-offset: 2px;
    border-radius: 2px;
  }
  .title-space {
    flex: 1;
  }
  /* An open folder's bar (not a tab shape). Its tick box (edit mode) takes its icon's slot (.icon-slot). Laid out
     alike in view and edit mode (Task 40: nothing moves when edit mode turns on or off) — but for the name's room:
     owner ruling 2026-11-20 (Task 107), "Full name when viewing": in view mode the name has the whole bar, as in
     3.1 (no end room kept for the edit handle, no empty handle slot, and the − always shows); when edit mode
     turns on, the name shortens to make room for the handle. */
  .folder-header.flat {
    position: relative;
  }
  /* The edit handle hangs leftwards over the name's end (.handle-slot, 0.5rem gap): the name keeps that much
     room free at its end, so the handle only ever lies over this padding — never over its close target
     (.title-close) — at any width. No minimum width: the bar never needs more room than its controls.
     Edit mode only: in view mode there is no handle, and the name has that room too (owner ruling 2026-11-20,
     "Full name when viewing"; --handle-hang is 0.5rem there, so every "- 0.5rem" end room below is 0). */
  .folder-header.flat > h3 {
    box-sizing: border-box;
  }
  .folder-header.flat.editing > h3 {
    padding-inline-end: calc(var(--handle-hang) - 0.5rem);
  }
  /* A bar that holds a warning (counted in both modes: .w1): the name keeps at least its first letters and its
     end room — up to 40 % of the bar — so a warning drawn in edit mode never squeezes the name away (Task 40 fix
     round 1). Edit mode only in effect: in view mode the name gives way first (the rule after the widths below). */
  .folder-header.flat.w1 > h3 {
    min-width: min(calc(var(--handle-hang) - 0.5rem + 1.5em - var(--tick-room, 0px)), calc(40% - var(--tick-room, 0px)));
  }
  /* Nothing of the bar is ever drawn outside the folder: on a bar too narrow for all of it (a minimum-size folder on
     the narrowest grid), first the name gives way (it ellipses, to nothing), then the decorative icon, then the
     minimise control — which the folder's menu also has (Minimise); in edit mode only: in view mode the − always
     shows, the name giving way first (owner ruling 2026-11-20, Task 107). Widths are the bar's content box (inside its
     16 px padding each side, in view and edit mode alike): the handle's reach left of its slot (--handle-hang, 33.2 px: the name's 25.2 px end
     room plus the 8 px gap) and the 8 px gap after the slot (41.2), + the 24 px minimise (65.2), + the icon with
     its gap (up to about 42: 107.2 — under that the icon goes).
     A bar holding a warning (a look note, the box's notes, the failed-background badge) keeps the warning. The
     warnings are counted from the folder in both modes (.w1–.w4, barWarnings), though most are drawn in edit mode
     only, so the icon gives way at the same widths in view and edit mode (Task 40 fix round 1, I1); in edit mode
     the − gives way sooner (Task 117, at the widths below), and in view mode it never does (Task 107). The
     look notes and the badge lead with a fixed "!" mark and show as much of their text as fits (an ellipsis),
     down to the bare 16 px mark; their full text is a press away on touch too — a tap, click, Enter or Space
     shows it in a small popup (utils/revealNote; Escape closes) — and is their accessible name. The warning
     marks carry no native title where revealNote shows the same words (no double pop-ups, as the hover
     card); an icon-only button (the fix) always keeps its hover name.
     Before a warning shrinks, the name gives way, then the icon and minimise: they go below the room they and
     the warnings at their least need — each warning counted at 49 px, the widest one at its least (the box's
     notes with their inline fix: the 16 px red mark, a 4 px gap and the 21 px fix, 41 px, + the 8 px gap): with n
     warnings the icon goes below 113.2 + 49n px and minimise below 71.2 + 49n px (and always below 107.2 px): the
     6 px more is what the name's least text (.w1 > h3: about 1.5em past its end room) needs beyond the handle's
     reach, which the thresholds left out until Task 56 fix round 1 (a Medium-minimum folder with a note at 1280 px
     drew its minimise 2 px past its edge). In edit mode the name's least text is the whole 1.5em (about 30 px), so
     there minimise goes below 127.2 + 49n px (Task 117).
     In the tightest bar (under 107.2 px) the box's notes are their red mark alone (owner K2: the mark is the one
     warning and always shows); a press on it shows the notes with "Make this folder big enough" (utils/revealNote),
     and the folder's menu has that too, so the fix is never out of reach (Task 56 fix round 1, M2). There the
     first warning starts at the handle's right edge, warnings sit 2 px apart, they may use the bar's right
     padding, and the name keeps about 1.5em of text: two bare warnings (the box's notes and the
     failed-background badge) fit a Medium-minimum folder on the narrowest grid. */
  .folder-header.flat {
    container: bar / inline-size;
  }
  @container bar (max-width: 107.1px) {
    .folder-header.flat > .icon-slot:not(.editing) {
      display: none;
    }
    .folder-header.flat > .icon-slot.editing > .folder-icon-backing {
      display: none;
    }
    /* The room that slot takes from the name (the 24 px tick box and its gap): the name's least width gives it
       up, so the warnings and the − keep theirs. */
    .folder-header.flat.editing > h3 {
      --tick-room: calc(24px + 0.5rem);
    }
    .folder-header.flat.editing.w1 > .folder-controls {
      display: none;
    }
    /* The first warning starts right at the handle's right edge (its 4 px inset left of the slot, + the 8 px gap). */
    .folder-header.flat.w1 > .handle-slot {
      margin-right: -12px;
    }
    /* Warnings side by side: 2 px apart. */
    .folder-header.flat > :is(.look-note, .bar-box-notes) + :is(.look-note, .bar-box-notes, :global(.bg-failed-badge)) {
      margin-left: -6px;
    }
    /* The red mark is the one warning, so it always shows (owner K2). Its fix gives way here (and its unseen room in
       edit mode; view mode draws neither): a press on the mark shows the notes with "Make this folder big enough",
       and the folder's menu has it too (Task 56 fix round 1, M2). The room it frees goes to the name, which keeps
       about 1.5em of text (with an ellipsis) after its end room, past the 40 % cap. */
    .folder-header.flat > .bar-box-notes > .bar-fix {
      display: none;
    }
    .folder-header.flat.w1 > h3 {
      min-width: min(calc(var(--handle-hang) - 0.5rem + 1.5em - var(--tick-room, 0px)), calc(100% - 20px - var(--tick-room, 0px)));
    }
    /* …but never so wide that the bare warnings (16 px marks, 2 px apart) are pushed past the folder's edge. */
    .folder-header.flat.w2 > h3 {
      min-width: min(calc(var(--handle-hang) - 0.5rem + 1.5em - var(--tick-room, 0px)), calc(100% - 38px - var(--tick-room, 0px)));
    }
    .folder-header.flat.w3 > h3 {
      min-width: min(calc(var(--handle-hang) - 0.5rem + 1.5em - var(--tick-room, 0px)), calc(100% - 56px - var(--tick-room, 0px)));
    }
    .folder-header.flat.w4 > h3 {
      min-width: min(calc(var(--handle-hang) - 0.5rem + 1.5em - var(--tick-room, 0px)), calc(100% - 74px - var(--tick-room, 0px)));
    }
  }
  /* A bar whose icon has given way: in edit mode the tick box takes the slot and the name starts after it and the
     gap (the full width, as for a folder with no icon), where the bar holds that with the name's end room, the
     handle's slot and the −: from 97.2 px (no warning). In a narrower bar, or one with warnings (where the full
     width would push a warning or the − past the folder's edge), the slot lies over the bar's left padding
     instead, 1 px inside the edge and 2 px before the name, which still never covers it. */
  @container bar (max-width: 97.1px) {
    .folder-header.flat.editing > .icon-slot {
      margin-left: calc(1px - 1rem);
      margin-right: -6px;
    }
  }
  @container bar (max-width: 65.1px) {
    .folder-header.flat.editing > .folder-controls {
      display: none;
    }
  }
  @container bar (max-width: 162.1px) {
    .folder-header.flat.w1 > .icon-slot:not(.editing) {
      display: none;
    }
    .folder-header.flat.w1 > .icon-slot.editing > .folder-icon-backing {
      display: none;
    }
    /* The room that slot takes from the name (the 24 px tick box and its gap): the name's least width gives it
       up, so the warnings and the − keep theirs. */
    .folder-header.flat.w1.editing > .icon-slot {
      margin-left: calc(1px - 1rem);
      margin-right: -6px;
    }
    .folder-header.flat.w1.editing > h3 {
      --tick-room: calc(27px - 1rem);
    }
  }
  /* Edit mode's − gives way below 127.2 + 49n px, not 71.2 + 49n (Task 117): there the name keeps its least text
     (.w1 > h3: 1.5em past the handle's reach, about 30 px), not the 6 px those widths counted, so a bar with
     warnings and its icon was over-full (the Tiny folder's, 168 px at 1280 with one warning: 8 px) and drew its −
     into its padding. The − gives way rather than the icon or the name's start, so nothing else moves when edit
     mode turns on (Task 40); the folder's menu has Minimise. View mode never hides its − (Task 107). */
  @container bar (max-width: 176.1px) {
    .folder-header.flat.editing.w1 > .folder-controls {
      display: none;
    }
  }
  /* …and the box's notes, the bar's one warning there, keep their red mark where view mode draws it (Task 40:
     nothing moves): view mode's mark (16 px) ends before the − and its gap (32 px); edit mode's notes are the
     mark and their fix (41 px), so 16 + 32 - 41 = 7 px are kept after them. Above 107.2 px only: in a narrower bar the fix gives
     way and the mark may move into the −'s room, as before. */
  @container bar (min-width: 107.2px) and (max-width: 176.1px) {
    .folder-header.flat.editing.w1:not(.w2) > .bar-box-notes {
      margin-right: calc(16px + 0.5rem + 24px - 41px);
    }
  }
  @container bar (max-width: 211.1px) {
    .folder-header.flat.w2 > .icon-slot:not(.editing) {
      display: none;
    }
    .folder-header.flat.w2 > .icon-slot.editing > .folder-icon-backing {
      display: none;
    }
    /* The room that slot takes from the name (the 24 px tick box and its gap): the name's least width gives it
       up, so the warnings and the − keep theirs. */
    .folder-header.flat.w2.editing > .icon-slot {
      margin-left: calc(1px - 1rem);
      margin-right: -6px;
    }
    .folder-header.flat.w2.editing > h3 {
      --tick-room: calc(27px - 1rem);
    }
  }
  @container bar (max-width: 225.1px) {
    .folder-header.flat.editing.w2 > .folder-controls {
      display: none;
    }
  }
  @container bar (max-width: 260.1px) {
    .folder-header.flat.w3 > .icon-slot:not(.editing) {
      display: none;
    }
    .folder-header.flat.w3 > .icon-slot.editing > .folder-icon-backing {
      display: none;
    }
    /* The room that slot takes from the name (the 24 px tick box and its gap): the name's least width gives it
       up, so the warnings and the − keep theirs. */
    .folder-header.flat.w3.editing > .icon-slot {
      margin-left: calc(1px - 1rem);
      margin-right: -6px;
    }
    .folder-header.flat.w3.editing > h3 {
      --tick-room: calc(27px - 1rem);
    }
  }
  @container bar (max-width: 274.1px) {
    .folder-header.flat.editing.w3 > .folder-controls {
      display: none;
    }
  }
  @container bar (max-width: 309.1px) {
    .folder-header.flat.w4 > .icon-slot:not(.editing) {
      display: none;
    }
    .folder-header.flat.w4 > .icon-slot.editing > .folder-icon-backing {
      display: none;
    }
    /* The room that slot takes from the name (the 24 px tick box and its gap): the name's least width gives it
       up, so the warnings and the − keep theirs. */
    .folder-header.flat.w4.editing > .icon-slot {
      margin-left: calc(1px - 1rem);
      margin-right: -6px;
    }
    .folder-header.flat.w4.editing > h3 {
      --tick-room: calc(27px - 1rem);
    }
  }
  @container bar (max-width: 323.1px) {
    .folder-header.flat.editing.w4 > .folder-controls {
      display: none;
    }
  }
  /* View mode: the name gives way first, before anything after it moves (owner ruling 2026-11-20, "Full name when
     viewing": the − always shows, in its place). The least width a warning keeps for the name (.w1–.w4 above) is
     edit mode's, where the handle hangs over it; in view mode it would push a narrow bar's warning and − past the
     bar's content edge (b3-f at 120 px: the − 2 px into the padding). So in view mode the name gives way down to
     a 24 x 24 px target (WCAG 2.5.8), never less: it is the folder's close button and a Tab stop, and at 0 px its
     focus ring could not be seen (Task 117). By then the icon has gone, and only the warning marks drawn in view
     mode and the − are beside it, which a folder's real minimum widths still hold. */
  .folder-header.flat:not(.editing):is(.w1, .w2, .w3, .w4) > h3,
  .folder-header.flat:not(.editing) > h3 {
    min-width: 24px;
  }
  /* Only a bar narrower than that (a folder stored far below its minimum: under 90 px, or 114 px with the box's
     notes' red mark, the one warning view mode draws) has no room for the name's 24 px beside the − (the name, its
     gap and the −: 56 px; with the mark and its gap: 80 px). There the − is the close control (it does the same,
     a 24 px target), and the name — an ellipsis at most — is not drawn and leaves the Tab order, so no Tab stop
     has an unseen focus ring; the folder's own name (its group's label) still says it. */
  @container bar (max-width: 55.9px) {
    .folder-header.flat:not(.editing):is(.w1, .w2, .w3, .w4) > h3,
    .folder-header.flat:not(.editing) > h3 {
      min-width: 0;
    }
    .folder-header.flat:not(.editing) > h3 > .title-close {
      visibility: hidden;
    }
  }
  @container bar (max-width: 79.9px) {
    .folder-header.flat.view-note:not(.editing) > h3 {
      min-width: 0;
    }
    .folder-header.flat.view-note:not(.editing) > h3 > .title-close {
      visibility: hidden;
    }
  }
  /* The look notes and the failed-background badge in the bar: a fixed leading "!" mark, then as much of the
     text as fits, down to the bare 16 px mark (a round "!"); a press shows the whole text (utils/revealNote). */
  .folder-header.flat > .look-note,
  .folder-header.flat > :global(.bg-failed-badge) {
    position: relative;
    flex: 0 1 auto;
    min-width: 16px;
    max-width: 60%;
    box-sizing: border-box;
    height: 16px;
    padding: 0 0.35rem 0 16px;
    border-radius: 8px;
    font-size: var(--font-tiny);
    line-height: 16px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    cursor: pointer;
  }
  .folder-header.flat > .look-note::before,
  .folder-header.flat > :global(.bg-failed-badge)::before {
    content: '!';
    /* Drawn only: the warning's accessible name is its text (revealNote's aria-label), not "! …". */
    content: '!' / '';
    position: absolute;
    left: 0;
    top: 0;
    width: 16px;
    height: 16px;
    display: flex;
    align-items: center;
    justify-content: center;
    font-size: var(--font-tiny);
    font-weight: 700;
    line-height: 1;
  }
  .folder-header.flat > .look-note:focus-visible,
  .folder-header.flat > :global(.bg-failed-badge:focus-visible) {
    outline: 2px solid var(--accent-solid);
    outline-offset: 1px;
  }
  @container bar (max-width: 107.1px) {
    /* The tightest bar: no right padding, so a warning shrinks to exactly its 16 px mark. */
    .folder-header.flat > .look-note,
    .folder-header.flat > :global(.bg-failed-badge) {
      padding-right: 0;
    }
  }
  .folder-header.flat {
    /* The handle's reach left of its slot: its drawn width (EditHandle: a 16 px icon, 0.35rem padding each side,
       a 1 px border each side) plus its 0.25rem inset (.handle-slot > .edit-handle). */
    --handle-hang: calc(16px + 0.7rem + 2px + 0.25rem);
  }
  /* View mode: no handle, so no reach (only the bar's 0.5rem gap) and no empty slot (no extra gap): the name has
     the whole bar, as in 3.1 (owner ruling 2026-11-20, "Full name when viewing"). */
  .folder-header.flat:not(.editing) {
    --handle-hang: 0.5rem;
  }
  .folder-header.flat:not(.editing) > .handle-slot {
    display: none;
  }
  /* Nor is room kept, unseen, for notes or a fix that only edit mode draws in the bar (the Task 40 review's N1 room): in view
     mode the name has it (the same ruling). */
  .folder-header.flat:not(.editing) > .bar-notes-room,
  .folder-header.flat:not(.editing) > .bar-box-notes > .bar-fix-room {
    display: none;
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
  /* A folder open in place — a 1px border (.folder's), a bar and body padding (in cells, on a tab and a
     phone alike: .cells below), filling its block of
     the parent's cells; no tab (Ruling D). Its edge always shows. */
  .folder.inplace {
    border-color: color-mix(in srgb, currentColor 45%, transparent);
    box-sizing: border-box;
    min-width: 0;
    min-height: 0;
  }
  /* Edit mode (R3, batch D3): a folder open inside a folder is drawn at its maximum; this dashed outline
     (over its own edge, never taking a press) marks that maximum, its handles on it. */
  /* Above its parent's resize handles (they are its parent's, drawn after its body): where a deeper folder's
     handle meets its parent's, the deeper one takes the press (batch D3 fix round 1, M8). */
  .folder.inplace.at-max {
    z-index: 6;
  }
  /* The maximum in the bar of a folder open in place (edit mode): small, the first to give way. */
  .max-readout {
    flex: 0 100 auto;
    min-width: 0;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: clip;
    font-size: var(--font-tiny);
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    opacity: 0.8;
  }
  .max-outline {
    position: absolute;
    inset: -1px;
    border: 2px dashed var(--accent-solid);
    border-radius: inherit;
    pointer-events: none;
    z-index: 4;
  }
  /* Ticked: its maximum, faint and dashed, from its top-left (never past its parent: T1), with its size. */
  .max-shown {
    position: absolute;
    top: -1px;
    left: -1px;
    box-sizing: border-box;
    border: 2px dashed color-mix(in srgb, var(--accent-solid) 60%, transparent);
    border-radius: 0.5rem;
    pointer-events: none;
    z-index: 3;
  }
  .max-label {
    position: absolute;
    right: 2px;
    bottom: 2px;
    padding: 0 0.3rem;
    border-radius: 0.25rem;
    background: var(--bg-primary);
    color: var(--text-primary);
    font-size: var(--font-tiny);
    font-weight: 600;
    line-height: 1.4;
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }
  /* The same bar as .folder-header — name, handle and minimise in the same places — only
     compact (28px, NESTED_CHROME.titlePx). */
  .inplace-header {
    --pad-l: 0.75rem;
    position: relative;
    display: flex;
    align-items: center;
    gap: 0.5rem;
    height: 28px;
    padding: 0 0.5rem 0 var(--pad-l);
    box-sizing: border-box;
    flex: none;
    min-width: 0;
  }
  /* The bar is 28px high: a compact icon (and backing) so it never overflows the bar. */
  .inplace-header :global(.folder-icon-img) {
    width: 18px;
    height: 18px;
  }
  .inplace-header :global(.folder-icon-backing) {
    flex: none;
  }
  .inplace-header :global(.folder-icon-backing.has-bg) {
    padding: 0.15rem;
    border-radius: 0.3rem;
  }
  .bar-box-notes {
    display: inline-flex;
    align-items: center;
    gap: 0.25rem;
    flex: none;
    color: var(--color-error-text);
    font-size: var(--font-tiny);
  }
  .bar-box-notes button.bar-fix {
    position: relative;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    padding: 0 0.15rem;
  }
  /* A 24 x 24 px target (WCAG 2.5.8), as the tick box's, whatever size it is drawn (Task 56 fix round 1, M6). */
  .bar-box-notes button.bar-fix::before {
    content: '';
    position: absolute;
    left: 50%;
    top: 50%;
    width: 24px;
    height: 24px;
    transform: translate(-50%, -50%);
  }
  /* The red mark: a press shows the notes (revealNote makes it a button). */
  .bar-mark {
    display: inline-flex;
    align-items: center;
    border-radius: 50%;
    cursor: pointer;
  }
  .bar-notes-room .bar-mark {
    cursor: default;
  }
  /* The room of a note or fix only the other mode draws (N1): the same box, unseen and untouchable. */
  .bar-notes-room,
  .bar-fix-room {
    visibility: hidden;
    pointer-events: none;
  }
  .bar-box-notes .bar-fix-room {
    display: inline-flex;
    padding: 0 0.15rem;
    border: 1px solid transparent;
    border-radius: 0.25rem;
    font: inherit;
  }
  /* The fix: a normal control, not a second warning (owner K2): the theme's text and border colours, red only on its mark. */
  .bar-box-notes button {
    font: inherit;
    padding: 0 0.35rem;
    border-radius: 0.25rem;
    border: 1px solid var(--border);
    background: var(--bg-tertiary);
    color: var(--text-primary);
    cursor: pointer;
  }
  .bar-box-notes button:hover {
    background: var(--btn-secondary-hover);
  }
  /* On a tab its chrome is whole cells (ruling E, geometry.NESTED_CHROME_CELLS): one cell across — a 1px
     border and half a cell less 1px of padding each side — and one cell down — its bar (3/4 of a cell,
     with the top border), then padding and the bottom border in the last quarter. So the room it needs
     is the same number of cells at every screen width. Its text never goes below 11px: at the narrowest
     grid cell, 16px, the bar is 11px (3/4 of the cell less its 1px border) and the text's line is held to
     the bar, so it never clips vertically.
     Its close is DRAWN no bigger than the bar (--ctl, square); it is a 24 x 24px target (WCAG 2.5.8) by its
     ::before, never by its drawn size, so the bar fits the smallest box:
     - across: its margin makes its box 24px wide ((24px - --ctl) / 2 each side) and its ::before fills it, so
       it never overlaps the navigator's targets (PageNav: each part a 24px box, no taller than the bar) nor
       the name's; its target may use the bar's right padding;
     - down: the ::before starts at the folder's own top edge (its 1px border) and runs 24px down, over the
       top of its own body (the bar is above its body), never over its parent's items above it.
     The header has no gap: the controls' margins are their spacing, and the name ellipses. */
  /* The more-pages note (no room for ‹ ›): the bar's free width, one line, its words cut with an ellipsis
     (the whole of them on hover and to a screen reader); the › first, so it always shows. */
  .more-pages {
    flex: 1 1 auto;
    min-width: 0;
    align-self: stretch;
    display: flex;
    align-items: center;
    gap: 0.2em;
    padding: 0;
    background: none;
    border: none;
    color: inherit;
    font: inherit;
    font-style: italic;
    cursor: pointer;
    overflow: hidden;
  }
  .more-glyph {
    flex: none;
    font-style: normal;
    font-weight: 700;
  }
  .more-text {
    flex: 1 1 auto;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    text-align: start;
  }
  .folder.inplace.cells .inplace-header {
    --bar: calc(var(--nest-cell) * 0.75 - 1px);
    --ctl: min(1.5rem, calc(var(--bar) - 1px));
    --ctl-margin: max(2px, calc((24px - var(--ctl)) / 2));
    /* Above its body, so its controls' 24px targets reach over the body's top edge. */
    position: relative;
    z-index: 2;
    height: var(--bar);
    --pad-l: calc(var(--nest-cell) * 0.5 - 1px);
    padding: 0 calc(var(--nest-cell) * 0.25) 0 var(--pad-l);
    gap: 0;
    font-size: clamp(11px, calc(var(--nest-cell) * 0.4), 15px);
  }
  /* Edit mode's notes in the bar: each an icon in a 24 px box (INNER_NOTE_PX), drawn no taller than the
     bar, its 24 x 24 target its ::before (as the navigator's); its text on hover and keyboard focus. Their
     room is counted first, so they always show: the name gives way, then the navigator's parts. */
  .note-icon {
    position: relative;
    flex: none;
    width: 24px;
    height: var(--ctl);
    display: inline-flex;
    align-items: center;
    justify-content: center;
    color: var(--warning-solid);
    cursor: help;
    border-radius: 0.25rem;
  }
  .note-icon.danger {
    color: var(--danger-solid);
  }
  .note-icon :global(svg) {
    width: min(18px, var(--ctl));
    height: min(18px, var(--ctl));
  }
  .note-icon::before {
    content: '';
    position: absolute;
    left: 0;
    right: 0;
    top: calc((var(--ctl) - var(--bar)) / 2 - 1px);
    height: 24px;
  }
  .note-icon:focus-visible {
    outline: 2px solid var(--accent-solid);
    outline-offset: -1px;
  }
  .note-tip {
    display: none;
    position: absolute;
    top: calc(100% + 4px);
    left: 0;
    z-index: 20;
    white-space: nowrap;
    font-size: var(--font-tiny);
    font-weight: 600;
    line-height: 1.3;
    padding: 2px 6px;
    border-radius: 0.25rem;
    color: #fff;
    background: var(--warning-solid);
    pointer-events: none;
  }
  .note-icon.danger .note-tip {
    background: var(--danger-solid);
  }
  .note-icon:hover .note-tip,
  .note-icon:focus .note-tip {
    display: block;
  }
  .folder.inplace.cells .inplace-header > .icon-slot {
    margin-right: calc(var(--nest-cell) * 0.2);
  }
  .folder.inplace.cells .inplace-header .nested-name {
    font-size: inherit;
    line-height: min(1.3em, var(--bar));
  }
  /* The name's target (view mode) is 24 px tall however short the bar: its ::before runs from the
     folder's own top edge (its 1px border) down, across the name's whole width — clear of the controls'
     boxes beside it, never over its parent's items above. */
  .folder.inplace.cells .inplace-header .title-close::before {
    content: '';
    position: absolute;
    left: 0;
    right: 0;
    top: -1px;
    /* The bar, its top border and the body's top padding — never over the folder's own items (review fix
       round 1): 24 px where that is room enough (1920), else less (17 px at 1024, about 21.7 px at 1280). */
    height: min(24px, calc(var(--bar) + 1px + var(--nest-cell) * 0.125 - 0.5px));
  }
  .folder.inplace.cells .inplace-header :global(.folder-controls button) {
    position: relative;
    height: var(--ctl);
    width: var(--ctl);
    min-width: 0;
    padding: 0;
  }
  /* The close is last: its target may reach into the bar's right padding (never past it). On its left a
     1 px clear gap (pageNav CTL_GAP_PX) beyond its margin, so its 24 px target never reaches into the last
     navigator part's 24 px box, whatever whole pixels the browser snaps their edges to (Task 38). */
  .folder.inplace.cells .inplace-header :global(.folder-controls) {
    margin: 0 max(0px, calc(var(--ctl-margin) - var(--nest-cell) * 0.25)) 0 calc(var(--ctl-margin) + 1px);
  }
  .folder.inplace.cells .inplace-header :global(.folder-controls button)::before {
    content: '';
    position: absolute;
    left: 50%;
    width: 24px;
    transform: translateX(-50%);
    /* from the folder's top edge: the button is centred in the bar, which is under the 1px border */
    top: calc((var(--ctl) - var(--bar)) / 2 - 1px);
    height: 24px;
  }
  .folder.inplace.cells .inplace-header :global(.folder-controls) {
    gap: 0;
  }
  .folder.inplace.cells .inplace-header :global(.folder-controls svg),
  .folder.inplace.cells .inplace-header :global(.folder-icon-img),
  .folder.inplace.cells .inplace-header :global(.folder-icon-backing svg) {
    width: min(18px, calc(var(--nest-cell) * 0.5));
    height: min(18px, calc(var(--nest-cell) * 0.5));
  }
  /* A tab shape open in place (inTab): FolderShape draws its edge, so its border (kept, for the same
     geometry) is clear; its bar's row is its tab and, beside it, its parent showing through with its
     controls at the row's end (the header's padding, inline, keeps them clear of the tab). */
  .folder.inplace.tabbed {
    border-color: transparent;
  }
  .folder.inplace.cells .inplace-header.tabbed {
    justify-content: flex-end;
  }
  /* Not clipped: its name's 24 px target (.title-close::before) reaches below the tab, as in the bar. */
  .inplace-header > .shape-tab.nested-tab {
    overflow: visible;
    height: 100%;
    font-size: inherit;
    line-height: min(1.3em, var(--bar, 28px));
    gap: 0.25em;
    padding: 0 0.6em;
  }
  .shape-tab.nested-tab :global(.tab-icon) {
    width: var(--tab-icon-px);
    height: var(--tab-icon-px);
  }
  .shape-tab.nested-tab .tab-name {
    flex: 1 1 auto;
    align-self: stretch;
    display: flex;
    min-width: 0;
  }
  .folder.inplace.cells .inplace-body {
    padding: calc(var(--nest-cell) * 0.125 - 0.5px) calc(var(--nest-cell) * 0.5 - 1px);
  }
  /* Its bar is first, so it always shows (its close and page arrows reachable). Only in a page too short
     for even its padding (deep nesting in a tiny box) does its body run past the block: clipped at its
     edge, never over its parent's items; its items there are drawn smaller and named (inPlace.pagedBlock). */
  .inplace-body {
    position: relative;
    padding: 0.5rem;
    flex: 1;
    min-height: 0;
    overflow: hidden;
    display: flex;
    flex-direction: column;
    align-items: center;
  }
  .inplace-body > .page {
    max-width: 100%;
  }
  /* Tab shapes (geometry.shapeInset): the shape is drawn by FolderShape, so no CSS border; the tab
     allowance (24px) plus the 1px edge on top, the 1px edge on the other sides — the same content
     inset as the drawn shape, and the same totals as FOLDER_CHROME / NESTED_CHROME. */
  .folder.open.tabbed {
    --tab-top: 25px;
    border: none;
    border-radius: 0;
    padding: var(--tab-top) 1px 1px;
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
    font-size: var(--font-small);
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
  .tab-name {
    min-width: 0;
    white-space: nowrap;
  }
  /* A minimised folder's tab: its name is plain text (no close), so the tab-name ellipses it. */
  .shape-tab.mini-tab .tab-name {
    display: block;
    overflow: hidden;
    text-overflow: ellipsis;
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
    font-size: var(--font-tiny);
    font-weight: 600;
    font-style: normal;
    line-height: 1.3;
    padding: 0.05rem 0.35rem;
    border-radius: 0.25rem;
    color: #fff;
    background: var(--warning-solid);
  }
  /* The box's notes (folderNotes): a strip below its items and page bar, never over them; stacked. */
  .box-notes {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 2px;
    margin-top: 4px;
    /* Its height is the room the page reserves for it, the same in view and edit mode (max-height inline):
       a text that wraps past that estimate scrolls inside it, never cut off and never moving the page. */
    overflow-y: auto;
  }
  /* More of its words below (notesScroll): its bottom edge fades out (not while it has focus, so its focus ring shows in full), on overlay-scrollbar screens too. */
  .box-notes[data-notes-overflow='more']:not(:focus-visible) {
    -webkit-mask-image: linear-gradient(to bottom, #000 calc(100% - 14px), transparent);
    mask-image: linear-gradient(to bottom, #000 calc(100% - 14px), transparent);
  }
  .box-notes:focus-visible {
    /* Inside its edge: its folder's body clips what is drawn past it. */
    outline: 2px solid var(--accent-solid);
    outline-offset: -2px;
  }
  .box-note {
    margin: 0;
    padding: 4px 8px;
    border-radius: 0.25rem;
    font-size: var(--font-tiny);
    font-weight: 600;
    line-height: 1.125rem;
    text-align: center;
    overflow-wrap: anywhere;
    color: #fff;
    background: var(--danger-solid);
  }
  .box-note.min-note {
    background: var(--warning-solid);
  }
  /* On its own line under the text (folderNotes counts it so): wraps rather than overflow a narrow box. */
  .box-note button {
    display: block;
    max-width: 100%;
    margin: 2px auto 0;
    white-space: normal;
    font: inherit;
    line-height: 1rem;
    padding: 0 5px;
    border-radius: 0.25rem;
    /* The fix: the same normal control as in the bar (owner K2), not part of the red warning. */
    border: 1px solid var(--border);
    background: var(--bg-tertiary);
    color: var(--text-primary);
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
  /* All the bar's free room, from its own width (auto): where room is short, "max C × R" (flex-shrink 100) gives
     way long before the name does, so edit mode's readout never squeezes the name away (Task 40). */
  .nested-name {
    flex: 1 1 auto;
    min-width: 0;
    font-size: var(--font-small);
    font-weight: 600;
    white-space: nowrap;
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
  .page {
    flex: none;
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
  /* Edit-mode selection: a ring on the rendered box's edge (a layer above its content; both hosts are
     positioned). Theme token only, never a gradient. It leaves the box's own outline free, so Locate's
     arrival mark (an outline 3 px outside, Dashboard [data-search-hit]) shows round it: both visible. */
  .folder.selected::after,
  .folder-slot.selected::after {
    content: '';
    position: absolute;
    inset: 0;
    z-index: 3;
    border: 3px solid var(--accent-solid);
    border-radius: 0.5rem;
    box-shadow: inset 0 0 0 1px var(--on-accent);
    pointer-events: none;
  }
  .folder.selected::after {
    inset: -1px; /* over its own 1px border */
  }
  .folder-slot.selected::after {
    border-radius: 0.75rem;
  }
  /* An open folder's tick box (edit mode, in its icon's slot): shown on the folder's hover or focus, never while
     an item inside it is (TickBox's own rule keys on its parent, the slot). */
  .folder:hover:not(:has([data-node-id]:hover)) > .folder-header > .icon-slot > :global(.tick-box),
  .folder:focus-within:not(:has([data-node-id]:focus-within)) > .folder-header > .icon-slot > :global(.tick-box),
  .folder:hover:not(:has([data-node-id]:hover)) > .folder-header > .shape-tab > .icon-slot > :global(.tick-box),
  .folder:focus-within:not(:has([data-node-id]:focus-within)) > .folder-header > .shape-tab > .icon-slot > :global(.tick-box),
  .folder.inplace:hover:not(:has([data-node-id]:hover)) > .inplace-header > .icon-slot > :global(.tick-box),
  .folder.inplace:focus-within:not(:has([data-node-id]:focus-within)) > .inplace-header > .icon-slot > :global(.tick-box),
  .folder.inplace:hover:not(:has([data-node-id]:hover)) > .inplace-header > .shape-tab > .icon-slot > :global(.tick-box),
  .folder.inplace:focus-within:not(:has([data-node-id]:focus-within)) > .inplace-header > .shape-tab > .icon-slot > :global(.tick-box) {
    opacity: 1;
    pointer-events: auto;
  }
  /* A title bar's or tab's icon slot (owner ruling 2026-11-19): its icon in view mode, its tick box in edit mode
     in the same box (the icon kept, unseen, for its width). At least 24 px wide (the tick box) in both modes, the
     icon centred in it; a folder with no icon has a 24 px slot in edit mode only (the name starts after it). */
  .icon-slot {
    position: relative;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex: none;
    min-width: 24px;
  }
  .icon-slot.editing > .folder-icon-backing,
  .icon-slot.editing > :global(.tab-icon) {
    visibility: hidden;
  }
  /* (A flat bar too narrow for its icon: in edit mode its tick box takes the slot as for a folder with no icon,
     and the name starts after it and the gap; the name's least width gives up that room — see the container
     queries above.) */
  .icon-slot > :global(.tick-box) {
    position: absolute;
    left: 50%;
    top: 50%;
    transform: translate(-50%, -50%);
    z-index: 4;
  }
  /* A folder open in place on a tab's cells: its bar's chrome is whole cells (ruling E), so its icon's slot keeps
     the icon's own width in both modes (a 24 px slot would raise every folder's minimum, NESTED_BAR_MIN_CELLS).
     Its tick box lies over the bar's left padding and the icon (from the bar's inner edge), which together are
     always at least as wide, so the name does not move and no room is kept (owner: none in view mode), except
     in its parent's top-left cell on 22–28 px cells, where edit mode moves the box and the name right of its
     parent's box (the name ellipses; its whole name on hover). A folder with no icon: its slot is 24 px in edit
     mode and the name starts after it (the owner's accepted case; only what its name's least room can't give
     is kept in view mode: innerNavBudgetPx tickRoomPx).
     Down, a 24 px box starts at the folder's own top edge where the bar is shorter than 24 px (it may reach the
     first inner item's border or padding, never its content). On phone-sized cells (a bar under 15.5 px: 16 and
     20 px cells) the box is drawn as tall as the bar's other controls (TickBox --tick-draw), centred in the bar,
     covering nothing below it; its target stays 24 px across (owner ruling 2026-11-19).
     Its target's height stops where the first inner row starts (--tick-target-h), so on cells under 28 px it is
     under 24 px tall (about 24 x 17 px at 1024): it never covers an inner item, whose border and content start at
     its top edge. Owner ruling 2026-11-21 (Task 117, option b): allowed under WCAG 2.5.8's "equivalent" exception,
     because the folder's menu (right-click, long-press, or the keyboard's menu key or Shift+F10) has Tick /
     Untick, which does exactly what the tick box does, at full size (NodeContextMenu). */
  .folder.inplace.cells .inplace-header {
    --tick-draw: min(24px, max(var(--ctl), min(24px, calc((var(--bar) - 15.49px) * 1000))));
    /* Its 24 px-wide target, as its −'s: from the folder's own top edge (relative to the drawn box: wherever the
       box is placed in the bar), down to where the first inner row starts at most (its bar, 1 px border and top
       padding: 7/8 of a cell less 0.5 px) — never above the folder, over its first row or into its parent's. */
    /* (From the box's padding edge: inside its 2 px border, TickBox.) */
    --tick-target-top: calc(min(0px, calc(var(--tick-draw) / 2 - var(--bar) / 2 - 1px)) - 2px);
    --tick-target-h: min(24px, calc(var(--nest-cell) * 0.875 - 0.5px));
    --tick-target-y: 0px;
  }
  .folder.inplace.cells .inplace-header > .icon-slot {
    min-width: 0;
  }
  .folder.inplace.cells .inplace-header > .icon-slot.no-icon.editing {
    min-width: 24px;
  }
  .folder.inplace.cells .inplace-header > .icon-slot:not(.no-icon) > :global(.tick-box) {
    left: calc(-1 * var(--pad-l));
  }
  .folder.inplace.cells .inplace-header > .icon-slot.no-icon > :global(.tick-box) {
    left: 0;
  }
  .folder.inplace.cells .inplace-header > .icon-slot > :global(.tick-box),
  .folder.inplace.cells .inplace-header > .shape-tab > .icon-slot > :global(.tick-box) {
    /* A 24 px box: from the folder's top edge where the bar is shorter; a smaller one: centred in the bar. */
    top: max(calc(50% - var(--bar) / 2 - 1px), calc(50% - var(--tick-draw) / 2));
    transform: none;
  }
  .folder.inplace.cells .inplace-header > .shape-tab > .icon-slot > :global(.tick-box) {
    transform: translateX(-50%);
  }
  /* In its parent's top-left cell, under its parent's 24 px tick box: its slot (tick box and name after it)
     moves right clear of that box (Folder's tickShiftPx), in edit mode only. */
  .folder.inplace.cells .inplace-header > .icon-slot.editing,
  .folder.inplace.cells .inplace-header > .shape-tab > .icon-slot.editing {
    margin-left: var(--tick-shift, 0px);
  }
  .folder.editable,
  .folder-slot.editable {
    user-select: none;
    -webkit-user-select: none;
    -webkit-touch-callout: none;
  }
  .folder.dragging,
  .folder-slot.dragging {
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
  .folder:hover:not(:has([data-node-id]:hover)) > .folder-header > .handle-slot > :global(.edit-handle),
  .folder:focus-within:not(:has([data-node-id]:focus-within)) > .folder-header > .handle-slot > :global(.edit-handle),
  /* A folder open in place: its own handle on its hover or focus, never while an item inside it is. */
  .folder.inplace:hover:not(:has([data-node-id]:hover)) > .inplace-header > .handle-slot > :global(.edit-handle),
  .folder.inplace:focus-within:not(:has([data-node-id]:focus-within)) > .inplace-header > .handle-slot > :global(.edit-handle) {
    opacity: 1;
    pointer-events: auto;
  }
  .tile-restore {
    position: absolute;
    top: 0.15rem;
    right: 0.15rem;
  }
  .empty-note {
    font-size: var(--font-tiny);
    color: var(--text-secondary);
  }
  .empty-note.open-empty {
    margin: auto;
    font-size: var(--font-small);
  }
  .empty-note.unreadable {
    color: var(--color-error-text);
    text-align: center;
  }
  /* A minimised folder's notes sit in the icon's square. */
  .folder-collapsed-tile .empty-note {
    font-size: var(--font-tiny);
    line-height: 1.1;
    text-align: center;
  }
</style>
