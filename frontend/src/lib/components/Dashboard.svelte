<script lang="ts">
  import type { TextColorMode } from '#lib/generated/lists.ts';
  import { clamp01 } from '#lib/utils/opacity.ts';
  import Button from '#lib/components/shared/Button.svelte';
  import LoadError from '#lib/components/shared/LoadError.svelte';
  import { iconSrc, chosenIconOnError } from '#lib/utils/packagedIcon.ts';
  import { iconBackdrop } from '#lib/icons/iconVariant.ts';
  import { themeBackdrop } from '#lib/stores/themeBackdrop.ts';
  import type { Background } from '#lib/types/index.ts';
  import type { Header } from '#lib/generated/wire.ts';
  import type { TreeDashboard, TreeTab } from '#lib/types/layout.ts';
  import TabCanvas from './layout/TabCanvas.svelte';
  import BackgroundLayer from './background/BackgroundLayer.svelte';
  import PartyTime from './PartyTime.svelte';
  import { partyActive, endParty } from '#lib/stores/easterEggs.ts';
  import { config, layoutStale, loadConfig, configError, stickyBarsFor } from '#lib/stores/config.ts';
  import { isAuthenticated, toldWhy } from '#lib/stores/auth.ts';
  import { drawnIcon, entryLists, provideIconEntries } from '#lib/icons/iconPointer.ts';
  import { provideBackgroundEntries } from '#lib/backgrounds/backgroundPointer.ts';
  import { stickyBars, stuckHeight } from '#lib/layout/stickyBars.ts';
  import { revealRequest, takeReveal, type RevealRequest } from '#lib/stores/reveal.ts';
  import { animationsAllowed } from '#lib/editor/drag/dropAnimation.ts';
  import { playTabSlide } from '#lib/editor/drag/flourishes.ts';
  import TabRail, { revealTab } from './tabbar/TabRail.svelte';
  import { clearPageReveal, revealInFolders } from '#lib/stores/folderView.ts';
  import { editMode } from '#lib/stores/editMode.ts';
  import { session, apply } from '#lib/stores/editSession.ts';
  import TabEditModal from './admin/TabEditModal.svelte';
  import { sizeOf } from '#lib/layout/geometry.ts';
  import DashboardEditModal from './editor/DashboardEditModal.svelte';
  import EditToolbar from './editor/EditToolbar.svelte';
  import { phoneScreen, editTooNarrow, EDIT_TOO_NARROW_TEXT } from '#lib/stores/phoneScreen.ts';
  import EditorDialogs from './editor/EditorDialogs.svelte';
  import EditHandle from './editor/EditHandle.svelte';
  import TickBox from './editor/TickBox.svelte';
  import { liveTabSelection, tabTicking, tickTab, toggleTab } from '#lib/stores/nodeSelection.ts';
  import { writeLastViewed } from '#lib/utils/addToHops.ts';
  import { editorDialog, openDialog, openMenu, menuPointFor, showTabRequest } from '#lib/editor/editorUi.ts';
  import { onPanelMenu, onPanelPress } from '#lib/editor/containerMenu.ts';
  import DragLayer from '#lib/editor/drag/DragLayer.svelte';
  import { pressMenu, tabSource } from '#lib/editor/drag/dragController.ts';
  import {
    addTabWith, editTab, findIn, setOpen, tabFields
  } from '#lib/editor/editorActions.ts';
  import { reorderTabs } from '#lib/editor/treeOps.ts';
  import { deleteTabs, duplicateTabs } from '#lib/editor/tabActions.ts';
  import { contextForTab } from '#lib/editor/statusChecks.ts';
  import Icon from '@iconify/svelte';
  import { drawnIconName } from '#lib/icons/iconSets.ts';
  import { onDestroy, onMount, setContext, tick, untrack } from 'svelte';
  import { get } from 'svelte/store';
  import { snapshot } from '$app/navigation';
  import { toast } from '#lib/stores/toast.ts';
  import { reportBackgroundError, markBackgroundLoaded } from '#lib/stores/backgroundErrors.ts';
  import { reducedMotion } from '#lib/stores/backgroundAnimation.ts';
  import RecentRow from './RecentRow.svelte';
  import { textColourOn } from '#lib/utils/colorContrast.ts';
  import { recentOn, recordTileOpen, RECENT_CONTEXT, type RecentContext } from '#lib/utils/recentTiles.ts';
  import { named } from '#lib/utils/untitled.ts';

  // The route's dashboard: the stored v3 dashboard (every dashboard is editable).
  let { dashboard }: { dashboard: TreeDashboard } = $props();
  let activeTabIndex = $state(0);
  // "Recently used" (per browser): every tile opened on this dashboard records here, the row's included.
  setContext<RecentContext>(RECENT_CONTEXT, { record: (tileId) => recordTileOpen(dashboard.id, tileId) });

  // Editing needs a window at least 720 px wide (Task 109; a phone, Task 92, is inside that): edit mode
  // still on in a narrower window (Keep editing, when a window turned narrow with unsaved changes) shows the
  // dashboard as viewers see it, its changes kept in the draft until the window is wide enough again.
  const editing = $derived($editMode && !$editTooNarrow);

  // Edit mode works on the edit session's DRAFT of this dashboard (Tenet 5):
  // every change below goes through editSession.apply, and nothing is saved
  // before Save.
  const draft = $derived<TreeDashboard | null>(
    editing && $session && $session.dashboardId === dashboard.id ? $session.draft : null
  );

  /** What the tab bar needs from a tab (saved or draft). */
  interface BarTab {
    id: string;
    name: string;
    /** Its icon pointer (iconPointer.ts). */
    icon?: string;
    iconBgColor?: string;
    color?: string;
    opacity?: number;
    /** 0–1 opacity of its name and of its icon (missing = 1), as a tile's; clamped when drawn. */
    textOpacity?: number;
    iconOpacity?: number;
    /** Auto (missing), Light or Dark: the one text rule, as tiles and folders. */
    textColor?: TextColorMode;
    background?: Background;
    stopsStatusChecks?: boolean;
  }
  // The tabs shown: the draft's while editing (added/renamed/reordered tabs live there), else the saved ones.
  // Edit mode on before this dashboard's draft is ready (arriving here in edit mode, the session still
  // starting) shows the saved tabs for that moment, never an empty bar; their editing chrome waits for
  // the draft (tabsEditable), since every tab edit goes to it.
  // The icons its items and tabs point at, as the server sent them (the draft holds the same while editing).
  provideIconEntries(() => draft?.icons ?? dashboard.icons);
  provideBackgroundEntries(() => draft?.backgrounds ?? dashboard.backgrounds);
  const iconLists = $derived(entryLists(draft?.icons ?? dashboard.icons, $config));
  const tabDrawnOf = (t: BarTab) => drawnIcon(t.icon, iconLists);
  const barTabs = $derived<BarTab[]>((draft?.tabs ?? dashboard.tabs) as unknown as BarTab[]);
  const tabsEditable = $derived(draft !== null);
  // Edit mode: tabs whose stored colour can't be read (drawn in the theme). Each is named in a visible
  // note under the tab bar, which is also that tab's accessible description (never a tooltip only).
  const unreadableTabs = $derived(
    tabsEditable ? barTabs.filter((t) => textColourOn(t.color, t.textColor).invalid) : []
  );
  const tabNoteId = (id: string) => `tab-colour-note-${id}`;

  // The dashboard-level look (background, per-tab backgrounds) the page shows: the draft's while editing.
  type Look = { background?: Background; header?: Header; newItemSize?: unknown };
  const look = $derived<Look>((draft ?? dashboard) as unknown as Look);

  // View mode renders the saved dashboard through the layout engine; the tab
  // is followed by id.
  const activeTabId = $derived(barTabs[activeTabIndex]?.id);
  const layoutTab = $derived(dashboard.tabs.find((t) => t.id === activeTabId));
  // "Add to HOPS" proposes the dashboard and tab this browser last showed (a per-browser convenience).
  $effect(() => writeLastViewed({ dashboardId: dashboard.id, ...(activeTabId ? { tabId: activeTabId } : {}) }));
  /** A tab the renderer can draw: it has a list of items. */
  const drawable = (t: TreeTab | undefined): t is TreeTab => !!t && Array.isArray(t.items);
  const draftTab = $derived<TreeTab | undefined>(draft?.tabs.find((t) => t.id === activeTabId));

  // A reload, entering edit mode, or any new tabs array keeps the ACTIVE TAB
  // ID, not its index: when the tab moved, follow it. An explicit index change
  // (tab click, add, reveal) always wins, even in the same flush as new tabs.
  // Another dashboard (the route draws every dashboard with this one component) opens on its first tab.
  let heldDashboard = untrack(() => dashboard.id);
  let heldTabs: unknown = undefined;
  let heldIndex = -1;
  let heldTabId: string | undefined = undefined;
  $effect.pre(() => {
    const id = dashboard.id;
    const tabs = barTabs;
    const idx = activeTabIndex;
    untrack(() => {
      if (id !== heldDashboard) {
        heldDashboard = id;
        heldTabs = tabs;
        heldIndex = 0;
        heldTabId = tabs[0]?.id;
        activeTabIndex = 0;
        return;
      }
      if (tabs !== heldTabs && idx === heldIndex && heldTabId !== undefined && tabs[idx]?.id !== heldTabId) {
        const j = tabs.findIndex((t) => t.id === heldTabId);
        if (j !== -1) {
          heldTabs = tabs;
          heldIndex = j;
          activeTabIndex = j;
          return;
        }
      }
      heldTabs = tabs;
      heldIndex = idx;
      heldTabId = tabs[idx]?.id;
    });
  });

  // The browser's Back and Forward return to the tab that was open there. Only within one load of the page: a reload
  // opens the first tab.
  snapshot({
    id: 'dashboard-tab',
    capture: () => ({ tab: activeTabId, load: performance.timeOrigin }),
    restore: (was) => {
      const i = was.load === performance.timeOrigin ? barTabs.findIndex((t) => t.id === was.tab) : -1;
      if (i !== -1) activeTabIndex = i;
    }
  });

  // Keep the active index in range when tabs disappear (e.g. a reload or a deleted tab).
  $effect(() => {
    const n = barTabs.length;
    if (n > 0 && activeTabIndex >= n) untrack(() => (activeTabIndex = n - 1));
  });

  // Search asked to show a tile on this dashboard: switch tab, open the
  // collapsed folders on its path (outermost first), then focus the tile.
  // It searches the tabs it will show: in edit mode that is THIS dashboard's draft, so while edit mode
  // is on and the draft isn't ready yet (arriving here in edit mode; the session still on the last
  // dashboard), the request waits — this effect runs again when the draft comes, or when edit mode
  // turns off (the session couldn't begin: the saved tabs are shown). Only then may it say a tab is gone.
  // If neither happens soon, it says why it can't show the tile and what to do (REVEAL_DRAFT_WAIT_MS).
  const REVEAL_DRAFT_WAIT_MS = 3000;
  let draftWait: ReturnType<typeof setTimeout> | null = null;
  /** The request the running wait is for: a new request gets its own full wait. */
  let draftWaitFor: RevealRequest | null = null;
  function stopDraftWait() {
    if (draftWait) clearTimeout(draftWait);
    draftWait = null;
    draftWaitFor = null;
  }
  $effect(() => {
    const req = $revealRequest;
    const waiting = editing && draft === null;
    if (!req || req.dashboardId !== dashboard.id) {
      untrack(stopDraftWait); // the request was taken, replaced by one for elsewhere, or expired
      return;
    }
    untrack(() => {
      if (waiting) {
        if (draftWaitFor !== req) {
          stopDraftWait();
          draftWaitFor = req;
          draftWait = setTimeout(draftNeverCame, REVEAL_DRAFT_WAIT_MS);
        }
        return;
      }
      stopDraftWait();
      const taken = takeReveal(dashboard.id);
      if (taken) void reveal(taken);
    });
  });
  /** What it asked for, in the reader's words. */
  const wanted = (req: RevealRequest) => req.kind ?? 'tile';
  function draftNeverCame() {
    draftWait = null;
    draftWaitFor = null;
    if (!(editing && draft === null)) return;
    const req = takeReveal(dashboard.id);
    if (!req) return;
    toast.error(
      `Couldn't show that ${wanted(req)}: edit mode is on, but editing this dashboard hasn't started. ` +
        'Turn edit mode off with the pencil in the top bar, then try again.'
    );
  }

  const nextFrame = () =>
    new Promise<void>((r) =>
      typeof requestAnimationFrame === 'function' ? requestAnimationFrame(() => r()) : setTimeout(r, 16)
    );

  function findTileEl(tileId: string): HTMLElement | null {
    const all = Array.from(document.querySelectorAll<HTMLElement>('[data-node-id]')).filter(
      (el) => el.getAttribute('data-node-id') === tileId && !el.closest('[inert]')
    );
    return all[all.length - 1] ?? null;
  }

  /** Bumped by every reveal and on destroy: a reveal still waiting when a newer one starts never marks. */
  let revealGen = 0;
  /** The Dashboard has gone: a reveal still waiting marks nothing. */
  let destroyed = false;
  async function reveal(req: RevealRequest) {
    const myReveal = ++revealGen;
    const idx = barTabs.findIndex((t) => t.id === req.tabId);
    if (idx === -1) {
      if (req.kind === 'tab') {
        toast.error("Couldn't show that tab: it is no longer on this dashboard.");
        return;
      }
      // Deleted in this draft but still saved: say so, and how to get it back (never "gone" for good).
      if (draft && dashboard.tabs.some((t) => t.id === req.tabId)) {
        toast.error(
          `Couldn't show that ${wanted(req)}: its tab is deleted in your unsaved changes. Use Undo or Discard in the edit toolbar to get it back.`
        );
      } else {
        toast.error(`Couldn't show that ${wanted(req)}: its tab is no longer on this dashboard.`);
      }
      return;
    }
    activeTabIndex = idx;
    await tick(); // let the canvas switch tab first
    if (req.kind === 'tab') {
      await showTabButtons(req, myReveal);
      return;
    }
    // New copies (Task 31): nothing is opened (their folders are open, or the closed folder holding one is
    // the target), and a folder's page is turned only if the copy isn't drawn yet (a Duplicate's own
    // flourish turns it after its pinch: that is waited for first).
    const copies = req.mark === 'copies';
    if (copies) {
      await revealCopies(req, myReveal);
      return;
    }
    // Open the folder chain in place, each inside the last, and flip the box to the page holding it.
    // Edit mode shows the saved layout, so a folder saved minimised there is opened exactly as its
    // menu's "Open" does: an undoable draft change, never a dead end.
    if (editing && draft && req.folderIds.length > 0) {
      const top = findIn(draft, req.folderIds[0]);
      if (top?.kind === 'folder' && !top.folder.open) setOpen(top.id, true);
    }
    // (Edit mode never writes this viewer's open/minimised view; the page and the folders open inside it does.)
    revealInFolders(dashboard.id, req.folderIds, req.tileId, { view: !editing });
    // A folder result: opening it is the whole job. One on the tab has no page to find; one inside a
    // box needs the box's page holding its chain (the box flips to it). It is marked where it opened.
    const isFolder = req.kind === 'folder';
    if (isFolder && req.folderIds.length < 2) clearPageReveal();
    const wantId = req.tileId;
    let el: HTMLElement | null = null;
    for (let i = 0; i < 60 && !el; i++) {
      await tick();
      el = findTileEl(wantId);
      if (!el) await nextFrame();
    }
    if (!el) {
      clearPageReveal();
      toast.error(`Couldn't show that ${wanted(req)}: it may have been moved or removed — reload and try again.`);
      return;
    }
    // After the folder's own focus-on-open (next frame), focus the tile.
    await nextFrame();
    const target =
      el.querySelector<HTMLElement>('a[href], button:not([disabled]), [tabindex]:not([tabindex="-1"])') ?? el;
    if (target === el && !el.hasAttribute('tabindex')) el.setAttribute('tabindex', '-1');
    target.focus();
    target.scrollIntoView?.({ block: 'nearest' });
    if (req.activate && !isFolder) target.click();
    await settled(el);
    if (myReveal !== revealGen || !el.isConnected) return; // a newer reveal, or the Dashboard went away
    markFound(el);
  }

  /** `id`'s element, waiting up to ~60 frames for it to be drawn. */
  async function drawnEl(id: string): Promise<HTMLElement | null> {
    let el: HTMLElement | null = null;
    for (let i = 0; i < 60 && !el; i++) {
      await tick();
      el = findTileEl(id);
      if (!el) await nextFrame();
    }
    return el;
  }

  /** Wait (at most ~3 s) until no flourish is running anywhere (a Duplicate's split, a page turn). */
  async function flourishesDone() {
    const gen = revealGen;
    for (let i = 0; i < 180 && gen === revealGen && document.querySelector('[data-flourish]'); i++) await nextFrame();
  }

  /**
   * How much of the top of the window is covered: the sticky navbar, the tabs (and Recently used) kept
   * at the top ([data-sticky-bar]): the lowest bottom of them all.
   */
  function coveredTop(): number {
    let top = 0;
    const bars = [
      document.querySelector<HTMLElement>('nav.navbar'),
      ...document.querySelectorAll<HTMLElement>('[data-sticky-bar]')
    ];
    for (const el of bars) {
      const b = el?.getBoundingClientRect().bottom ?? 0;
      if (b > top && b < window.innerHeight) top = b;
    }
    return top;
  }

  /**
   * `el` is wholly on screen, clear of the navbar and stuck bars above and the floating editing bar below (its
   * ticked row included).
   */
  function fullyVisible(el: HTMLElement): boolean {
    const r = el.getBoundingClientRect();
    const bar = document.querySelector<HTMLElement>('[role="toolbar"][aria-label="Editing"]');
    const barTop = bar ? bar.getBoundingClientRect().top : Infinity;
    const bottom = Math.min(window.innerHeight, barTop > 0 ? barTop : Infinity);
    return r.top >= coveredTop() && r.left >= 0 && r.bottom <= bottom && r.right <= window.innerWidth;
  }

  /**
   * The new copies of a Duplicate or Paste (Task 31): the first is focused (its tick box, as the
   * keyboard reaches items in edit mode) and scrolled to the middle of the screen only when it isn't
   * already fully visible (smoothly where motion is allowed); then every copy drawn is marked briefly.
   */
  async function revealCopies(req: RevealRequest, myReveal: number) {
    let el = await drawnEl(req.tileId);
    if (!el && myReveal === revealGen) {
      await flourishesDone();
      revealInFolders(dashboard.id, req.folderIds, req.tileId, { view: !editing });
      el = await drawnEl(req.tileId);
    }
    if (!el && myReveal !== revealGen) return; // a newer reveal took over before this copy was drawn
    if (myReveal !== revealGen) {
      // A newer Duplicate or Paste took over (re-review M-a): that one is focused and scrolled to; this
      // copy is still marked once it has settled, so both copies are shown.
      const mine = el!;
      await settled(mine);
      if (mine.isConnected && !destroyed) markCopies([mine, ...(req.also ?? []).map(findTileEl).filter((n): n is HTMLElement => !!n)]);
      return;
    }
    if (!el) {
      clearPageReveal();
      const where = named(barTabs.find((t) => t.id === req.tabId)?.name);
      toast.error(`Couldn't show ${req.called ?? 'the new copy'}: it isn't drawn yet. Look for it on the tab "${where}".`);
      return;
    }
    await nextFrame();
    const motion = animationsAllowed(dashboard.id);
    const box = Array.from(el.querySelectorAll<HTMLElement>('[data-tick-box]')).find((b) => b.closest('[data-node-id]') === el);
    const target = box ?? el.querySelector<HTMLElement>('a[href], button:not([disabled]), [tabindex]:not([tabindex="-1"])') ?? el;
    if (target === el && !el.hasAttribute('tabindex')) el.setAttribute('tabindex', '-1');
    target.focus({ preventScroll: true, focusVisible: true } as FocusOptions);
    // Measured once its flourish has ended: a Duplicate's copy slides out from the original, so before
    // that it is drawn where the original is (often in view) rather than where it lands.
    await settled(el);
    if (!el.isConnected || destroyed) return;
    const also = (req.also ?? []).map(findTileEl).filter((n): n is HTMLElement => !!n);
    // A newer Duplicate or Paste took over while this one waited (re-review M-a): its copy is the one
    // focused and scrolled to, but this copy is still marked, so both copies are shown.
    if (myReveal !== revealGen) {
      markCopies([el, ...also]);
      return;
    }
    if (!fullyVisible(el)) el.scrollIntoView?.({ block: 'center', inline: 'nearest', behavior: motion ? 'smooth' : 'auto' });
    markCopies([el, ...also]);
  }

  /** Duplicated tabs (Task 31): the first one's tab is focused and scrolled into its row; all are marked. */
  async function showTabButtons(req: RevealRequest, myReveal: number) {
    const btn = (id: string) => document.querySelector<HTMLElement>(`[data-tab-button="${CSS.escape(id)}"]`);
    let first = btn(req.tabId);
    for (let i = 0; i < 60 && !first && myReveal === revealGen; i++) {
      await nextFrame();
      first = btn(req.tabId);
    }
    if (myReveal !== revealGen) return; // a newer reveal took over
    if (!first) {
      const name = named(barTabs.find((t) => t.id === req.tabId)?.name);
      toast.error(`Couldn't show the tab "${name}": it isn't drawn. Look for it in the tab row.`);
      return;
    }
    const motion = animationsAllowed(dashboard.id);
    first.focus({ preventScroll: true, focusVisible: true } as FocusOptions);
    const strip = first.closest<HTMLElement>('[role="tablist"]');
    if (strip) revealTab(strip, req.tabId, motion);
    if (req.mark === 'copies') markCopies([first, ...(req.also ?? []).map(btn).filter((n): n is HTMLElement => !!n)]);
  }

  // New copies (Task 31): a brief mark, about 1.5 s: one ring pulse where the Animations setting allows
  // motion, else a static outline. The ring is --accent-solid (>= 3:1 on the page, Task 17).
  const COPY_MARK_MS = 1500;
  /** Each marked copy's own end (re-review M-a): a newer Duplicate's mark never wipes an earlier copy's. */
  const copyTimers = new Map<HTMLElement, ReturnType<typeof setTimeout>>();
  function markCopies(els: HTMLElement[]) {
    const how = animationsAllowed(dashboard.id) ? 'pulse' : 'still';
    for (const el of els) {
      const was = copyTimers.get(el);
      if (was) clearTimeout(was);
      el.setAttribute('data-copy-hit', how);
      copyTimers.set(el, setTimeout(() => {
        copyTimers.delete(el);
        el.removeAttribute('data-copy-hit');
      }, COPY_MARK_MS));
    }
  }

  /**
   * Wait (at most ~3 s) until no flourish is running on `el` or around it (a folder opening in place,
   * the outer box receding, a page turning), so the arrival mark plays where the eye can follow it
   * instead of inside a moving box.
   */
  async function settled(el: HTMLElement) {
    const gen = revealGen;
    for (let i = 0; i < 180 && gen === revealGen; i++) {
      const moving = Array.from(document.querySelectorAll('[data-flourish]')).some((n) => n.contains(el) || el.contains(n));
      if (!moving) return;
      await nextFrame();
    }
  }

  // Locate / search: mark what it landed on so the eye finds it on a busy dashboard. Where the
  // Animations setting allows motion (the flourishes' own gate): an accent ring that pulses twice
  // and a brief grow-and-settle, about 2 s. Otherwise a static, thick accent outline for 3 s.
  const HIT_PULSE_MS = 2200;
  const HIT_STILL_MS = 3000;
  let hitTimer: ReturnType<typeof setTimeout> | null = null;
  function markFound(el: HTMLElement) {
    if (hitTimer) clearTimeout(hitTimer);
    document.querySelectorAll('[data-search-hit]').forEach((n) => n.removeAttribute('data-search-hit'));
    const motion = animationsAllowed(dashboard.id);
    el.setAttribute('data-search-hit', motion ? 'pulse' : 'still');
    hitTimer = setTimeout(() => {
      hitTimer = null;
      el.removeAttribute('data-search-hit');
    }, motion ? HIT_PULSE_MS : HIT_STILL_MS);
  }
  // The tab being edited: one editor dialog request ({kind:'tab'}), opened by the tab's handle,
  // a double-click or its menu's Edit — the same flow as every item.
  const editingTabId = $derived($editorDialog?.kind === 'tab' ? $editorDialog.id : null);
  const closeTabDialog = () => editorDialog.set(null);

  // --- room for the floating toolbar. The panel's bottom padding (the same in both modes) is
  // the baseline; when the toolbar reaches higher than that (it wrapped, a warning or the hint shows),
  // an edit-only spacer BELOW all content makes up the rest, so the last row can always be scrolled
  // clear of it. Space below the last row moves nothing, so view and edit positions still match.
  let editPanelEl = $state<HTMLElement | null>(null);
  let toolbarSpacerPx = $state(0);
  const TOOLBAR_GAP_PX = 8;
  function onToolbarReach(reach: number) {
    const pad = editPanelEl ? parseFloat(getComputedStyle(editPanelEl).paddingBottom) || 0 : 0;
    toolbarSpacerPx = Math.max(0, Math.ceil(reach + TOOLBAR_GAP_PX - pad));
  }
  let showAddTabModal = $state(false);
  /** The one dashboard dialog (Name, Header, Background, Settings). */
  let showDashboardEdit = $state(false);
  /**
   * How it opens: from the toolbar at its first section (Name); from a folder background picker's
   * note at Settings with the named setting shown, above that picker.
   */
  let dashboardEditFrom = $state<{ section?: 'settings'; focusSetting?: string; raised: boolean }>({
    raised: false
  });
  function openDashboardEdit(from: typeof dashboardEditFrom) {
    dashboardEditFrom = from;
    showDashboardEdit = true;
  }
  // Edit mode ending (Exit, idle timeout) closes it for good: it never reopens on the next entry.
  $effect(() => {
    if (!editing) untrack(() => (showDashboardEdit = false));
  });

  // ---- background layers ----
  // The dashboard's layer, then the active tab's own layer above it (at its
  // opacity). No background of its own (absent) draws no layer at that level.
  /** A level's own background, or undefined for none. */
  const ownBackground = (bg: Background | undefined): Background | undefined =>
    bg && typeof bg === 'object' && bg.kind ? bg : undefined;
  const dashboardBackground = $derived(ownBackground(look.background));
  const tabBackground = $derived(ownBackground(barTabs[activeTabIndex]?.background));
  const finite = (n: unknown): n is number => typeof n === 'number' && Number.isFinite(n);
  /** The active tab's background is fully opaque: it hides the dashboard's entirely. */
  const tabOpaque = $derived(!!tabBackground && (finite(tabBackground.opacity) ? tabBackground.opacity >= 1 : true));
  // One canvas-level overlay: from the topmost FULLY OPAQUE layer — the tab
  // when it is, else the dashboard. Values are clamped (security checklist).
  const overlaySource = $derived(tabOpaque ? tabBackground : dashboardBackground);
  const overlayOpacity = $derived(
    finite(overlaySource?.overlayOpacity) ? Math.min(1, Math.max(0, overlaySource.overlayOpacity)) : 0.7
  );
  const overlayBlur = $derived(
    finite(overlaySource?.overlayBlur) ? Math.min(20, Math.max(0, overlaySource.overlayBlur)) : 10
  );
  // Reduced motion freezes both slideshows. A fully opaque tab pauses the
  // dashboard's layer: nothing more loads (nothing at all if it starts there),
  // and it resumes at its current image when a see-through tab is shown.
  const dashboardAnimates = $derived(!$reducedMotion && !tabOpaque);
  const tabAnimates = $derived(!$reducedMotion);

  // The party (logo triple-click while editing): it moves where the Animations setting allows motion
  // (read as it starts, and again if reduced motion changes); otherwise it stands still. Leaving
  // this dashboard (another dashboard here, or another page) ends it.
  const partyMotion = $derived.by(() => {
    void $reducedMotion;
    return $partyActive && animationsAllowed(dashboard.id);
  });
  $effect(() => {
    void dashboard.id;
    untrack(() => endParty());
  });

  onDestroy(() => {
    endParty();
    destroyed = true;
    revealGen++; // a reveal still waiting stops
    stopDraftWait();
    if (hitTimer) clearTimeout(hitTimer);
    hitTimer = null;
    for (const t of copyTimers.values()) clearTimeout(t);
    copyTimers.clear();
  });

  // Clicking a tab always switches to it — even in edit mode. Editing the tab
  // itself is its handle, a double-click or its menu.
  // Ctrl/Cmd-click a tab in edit mode ticks it (or unticks it) instead, as on tiles (Task 18).
  function handleTabClick(index: number, e?: MouseEvent) {
    const id = barTabs[index]?.id;
    if (tabsEditable && e && (e.ctrlKey || e.metaKey) && id) {
      e.preventDefault();
      toggleTab(id, true);
      return;
    }
    switchTab(index);
  }

  /** A touch long-press on a tab (held still, then let go): its menu, as tiles and folders have (audit #15). */
  function tabPressMenu(x: number, y: number, tabId: string) {
    openMenu({ x, y, target: { kind: 'tab', id: tabId } });
  }

  // The tab shown, as you switch it (a click, Enter, the arrow keys): the new tab's content slides a
  // short way in from the side of the change. Not on first load, and not for the editor's own switches.
  let viewPanelEl = $state<HTMLElement | null>(null);
  function switchTab(index: number) {
    const from = activeTabIndex;
    activeTabIndex = index;
    if (index === from) return;
    const panel = () => (editing ? editPanelEl : viewPanelEl);
    playTabSlide(dashboard.id, () => (panel()?.firstElementChild as HTMLElement | null) ?? null, index > from ? 1 : -1, panel);
  }

  function editTabAt(tabId: string) {
    openDialog({ kind: 'tab', id: tabId });
  }

  function tabMenu(e: MouseEvent, tabId: string) {
    e.preventDefault();
    e.stopPropagation();
    openMenu({ ...menuPointFor(e, e.currentTarget as Element), target: { kind: 'tab', id: tabId } });
  }

  // The editor (a menu Duplicate) asks to show a tab: switch to it, or say why not.
  $effect(() => {
    const want = $showTabRequest;
    if (!want) return;
    untrack(() => {
      showTabRequest.set(null);
      void showDraftTab(want).then((shown) => {
        if (!shown) toast.error("Couldn't show that tab: it is no longer on this dashboard.");
      });
    });
  });

  /** Switch to a tab of the draft by id (after an add or duplicate). */
  async function showDraftTab(tabId: string | null): Promise<boolean> {
    if (!tabId) return false;
    await tick();
    const i = (get(session)?.draft.tabs ?? []).findIndex((t) => t.id === tabId);
    if (i !== -1) activeTabIndex = i;
    return i !== -1;
  }

  // ---- edit mode: every change edits the draft (editorActions → apply).

  function handleAddTab() {
    showAddTabModal = true;
  }

  function handleSaveNewTab(...args: Parameters<typeof tabFields>) {
    const id = addTabWith(tabFields(...args));
    if (!id) return;
    showAddTabModal = false;
    void showDraftTab(id);
  }

  function handleUpdateTab(tabId: string, ...args: Parameters<typeof tabFields>) {
    if (editTab(tabId, tabFields(...args))) closeTabDialog();
  }

  // The same Duplicate as the tab menu and the bar (duplicateTabs: it shows the copy).
  function handleDuplicateTab(tabId: string) {
    const copies = duplicateTabs([tabId]);
    if (copies.length === 0) return; // already said why
    closeTabDialog();
  }

  async function handleDeleteTab(tabId: string) {
    if (await deleteTabs([tabId])) closeTabDialog();
  }

  /** A drag (the editor's drag engine) asks to show a tab: the drag continues there. */
  function showTabForDrag(tabId: string): boolean {
    const i = barTabs.findIndex((t) => t.id === tabId);
    if (i === -1) {
      toast.error("That tab is no longer on this dashboard, so the drag stayed where it was.");
      return false;
    }
    activeTabIndex = i;
    return true;
  }

  /** The tab row (the tablist) a tab event happened in. */
  const tablistOf = (e: Event) => (e.currentTarget as HTMLElement).closest<HTMLElement>('[role="tablist"]');

  /** A tab got focus (Tab into the row, or a key move): scroll it into view if it is off-screen. */
  function revealFocusedTab(e: FocusEvent, tabId: string) {
    const strip = tablistOf(e);
    if (strip) revealTab(strip, tabId, false);
  }

  /** Arrow/Home/End on a tab: select that tab, focus it and scroll it into view (within this tab row). */
  function selectTabByKey(strip: HTMLElement | null, to: number) {
    const id = barTabs[to]?.id;
    if (!id || !strip) return;
    switchTab(to);
    void tick().then(() => {
      strip.querySelector<HTMLElement>(`[data-tab-button="${CSS.escape(id)}"]`)?.focus({ preventScroll: true });
      revealTab(strip, id, animationsAllowed(dashboard.id));
    });
  }

  /** Where a plain Left/Right/Home/End on tab `index` goes, held at the row's ends; null = not such a key. */
  function tabKeyTarget(key: string, index: number): number | null {
    switch (key) {
      case 'ArrowLeft': return Math.max(0, index - 1);
      case 'ArrowRight': return Math.min(barTabs.length - 1, index + 1);
      case 'Home': return 0;
      case 'End': return barTabs.length - 1;
      default: return null;
    }
  }

  /** Keys on a tab: Enter/Space open it, Left/Right/Home/End move along the row, and in edit mode
   *  Alt+Left / Alt+Right moves the focused tab one place. */
  function handleTabKey(e: KeyboardEvent, index: number) {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault(); // Space would also scroll the page
      handleTabClick(index);
      return;
    }
    if (!e.altKey && !e.ctrlKey && !e.metaKey && !e.shiftKey) {
      const to = tabKeyTarget(e.key, index);
      if (to !== null) {
        // The tab row owns these keys, at either end too: the tiles' arrow navigation (the layout's
        // window handler) must not also take them and pull focus out of the row.
        e.preventDefault();
        e.stopPropagation();
        if (to !== index) selectTabByKey(tablistOf(e), to);
        return;
      }
    }
    if (!tabsEditable || !e.altKey || (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight')) return;
    e.preventDefault();
    const to = index + (e.key === 'ArrowLeft' ? -1 : 1);
    const name = barTabs[index]?.name || 'Tab';
    if (to < 0 || to >= barTabs.length) {
      toast.info(`"${name}" is already ${to < 0 ? 'first' : 'last'} (position ${index + 1} of ${barTabs.length})`);
      return;
    }
    const ids = barTabs.map((t) => t.id);
    [ids[index], ids[to]] = [ids[to], ids[index]];
    const focusId = ids[to];
    // The active tab is followed by id when the draft's tab order changes.
    if (apply('Reorder tabs', (d) => reorderTabs(d, ids))) {
      toast.info(`Moved "${name}" to position ${to + 1} of ${ids.length}`);
      void tick().then(() => document.querySelector<HTMLElement>(`[data-drag-tab="${CSS.escape(focusId)}"]`)?.focus());
    }
  }

  // The tab dialog's status-check row names the gates above the tab (global, dashboard).
  const tabStatusContext = $derived(contextForTab(draft ?? dashboard));

  // ---- The tabs (and Recently used, on a tall screen) kept at the top while the dashboard scrolls
  // (Settings › Global settings › Look & motion; the rule is lib/layout/stickyBars). Sticking never
  // moves anything: the bars keep their place in the page, and their stuck look (the theme background,
  // a border line and a shadow, as the Settings phone chip row) is drawn only once the page has
  // scrolled and they are actually stuck, so nothing changes at the top of the page. Edit mode changes
  // none of it (the Task 40 rule).
  const stickySetting = $derived(stickyBarsFor(dashboard.id));
  let viewportH = $state(typeof window !== 'undefined' ? window.innerHeight : 0);
  const sticky = $derived(stickyBars($stickySetting, viewportH));
  // The navbar's height (measured, as the Settings chip row does), and the two bars' own heights.
  let navbarH = $state(0);
  let recentBandEl = $state<HTMLElement | null>(null);
  let headerEl = $state<HTMLElement | null>(null);
  let recentH = $state(0);
  let headerH = $state(0);
  const tabsTop = $derived(navbarH + (sticky.recent ? recentH : 0));
  let recentStuck = $state(false);
  let tabsStuck = $state(false);

  onMount(() => {
    const nav = document.querySelector('nav.navbar');
    if (!(nav instanceof HTMLElement) || typeof ResizeObserver === 'undefined') return;
    const ro = new ResizeObserver(() => (navbarH = nav.getBoundingClientRect().height));
    ro.observe(nav);
    return () => ro.disconnect();
  });
  function observeHeight(el: HTMLElement | null, set: (h: number) => void) {
    // Gone (Recently used hidden): it takes no room, never its last height.
    if (!el) {
      set(0);
      return;
    }
    if (typeof ResizeObserver === 'undefined') return;
    const ro = new ResizeObserver(() => set(el.getBoundingClientRect().height));
    ro.observe(el);
    return () => ro.disconnect();
  }
  $effect(() => observeHeight(recentBandEl, (h) => (recentH = h)));
  $effect(() => observeHeight(headerEl, (h) => (headerH = h)));

  // Stuck = the page has scrolled and the bar sits at its sticking place. Read once a frame at most.
  let stuckFrame = 0;
  function measureStuck() {
    stuckFrame = 0;
    const scrolled = (window.scrollY || 0) > 0;
    recentStuck = sticky.recent && scrolled && !!recentBandEl && recentBandEl.getBoundingClientRect().top <= navbarH + 0.5;
    tabsStuck = sticky.tabs && scrolled && !!headerEl && headerEl.getBoundingClientRect().top <= tabsTop + 0.5;
  }
  function onScrollStuck() {
    if (!stuckFrame) stuckFrame = requestAnimationFrame(measureStuck);
  }
  $effect(() => {
    void sticky.tabs; void sticky.recent; void navbarH; void recentH; void headerH;
    untrack(() => (typeof requestAnimationFrame === 'function' ? onScrollStuck() : undefined));
  });

  // The stuck band's height, for the page: a scroll into view (Locate, search, Show it, keyboard focus)
  // stops below it (scroll-margin-top, the .hops-stuck-bars rule below) and the drag auto-scroll starts
  // at its bottom ([data-sticky-bar], dragController).
  $effect(() => {
    const root = document.documentElement;
    const h = stuckHeight(sticky, recentH, headerH);
    if (h > 0) {
      root.style.setProperty('--stuck-bars', `${h}px`);
      root.classList.add('hops-stuck-bars');
    } else {
      root.style.removeProperty('--stuck-bars');
      root.classList.remove('hops-stuck-bars');
    }
  });
  onDestroy(() => {
    if (stuckFrame) cancelAnimationFrame(stuckFrame);
    if (typeof document === 'undefined') return;
    document.documentElement.style.removeProperty('--stuck-bars');
    document.documentElement.classList.remove('hops-stuck-bars');
  });
</script>

<svelte:window bind:innerHeight={viewportH} onscroll={onScrollStuck} />

<main class="dashboard">
  <BackgroundLayer
    background={dashboardBackground}
    scope="viewport"
    level="dashboard"
    animate={dashboardAnimates}
    paused={tabOpaque}
    onError={reportBackgroundError}
    onLoad={markBackgroundLoaded}
    fallbackColor="#1e293b"
  />
  <BackgroundLayer
    background={tabBackground}
    scope="viewport"
    level="tab"
    animate={tabAnimates}
    onError={reportBackgroundError}
    onLoad={markBackgroundLoaded}
    fallbackColor={barTabs[activeTabIndex]?.color || '#1e293b'}
  />
  <PartyTime motion={partyMotion} />

  <!-- The header and tab row are identical in both modes. Every editing control (the Dashboard
       pencil and Add tab included) is in the floating EditToolbar, which takes no layout space. -->
  <!-- Recently used: above the tabs because it spans every tab; stays (dimmed, inert) in edit mode so nothing jumps; never in the layout. -->
  {#if $recentOn}
    <!-- The band round the row: what sticks (its margin included, so no tile shows round it). -->
    <div
      class="recent-band"
      class:sticky={sticky.recent}
      class:lift={sticky.tabs}
      class:stuck={recentStuck}
      data-sticky-bar={sticky.recent ? '' : undefined}
      style:--stick-top={sticky.recent ? `${navbarH}px` : undefined}
      bind:this={recentBandEl}
    >
      <RecentRow {dashboard} {editing} />
    </div>
  {/if}
  <div
    class="dashboard-header"
    class:sticky={sticky.tabs}
    class:stuck={tabsStuck}
    data-sticky-bar={sticky.tabs ? '' : undefined}
    style:--stick-top={sticky.tabs ? `${tabsTop}px` : undefined}
    bind:this={headerEl}
  >
    {#if barTabs.length >= 1}
      <TabRail activeTabId={activeTabId ?? null} animate={animationsAllowed(dashboard.id)}>
      <div
        class="tabs"
        data-dashboard-tabs
        role="tablist"
        aria-label="Dashboard tabs"
        data-drag-tabbar={tabsEditable ? '' : undefined}
      >
        {#each barTabs as tab, index (tab.id)}
          <!-- A coloured tab's name: THE one text rule (textColourOn), as tiles and folders. A colour that
               can't be read draws the theme, and edit mode marks the tab and says why (never silent). -->
          {@const tabText = textColourOn(tab.color, tab.textColor)}
          {@const tabTicked = tabsEditable && $liveTabSelection.includes(tab.id)}
          <div class="tab-container" class:ticked={tabTicked} data-drag-tabbox={tabsEditable ? tab.id : undefined}>
            <div
              class="tab"
              class:active={activeTabIndex === index}
              class:custom-color={!tabText.themed}
              class:colour-unreadable={tabsEditable && tabText.invalid}
              class:draggable={tabsEditable}
              style:--tab-bg={tabText.themed ? 'var(--bg-secondary)' : tabText.fill}
              style:--tab-text={tabText.themed ? undefined : tabText.text}
              style:--tab-opacity={tab.opacity !== undefined ? tab.opacity : 0.95}
              role="tab"
              tabindex={activeTabIndex === index ? 0 : -1}
              aria-selected={activeTabIndex === index}
              aria-label={`Switch to ${tab.name} tab`}
              title={tabsEditable ? 'Drag to reorder (or Alt+Left / Alt+Right); drop tiles and folders here to move them to this tab' : undefined}
              aria-describedby={tabsEditable && tabText.invalid ? tabNoteId(tab.id) : undefined}
              data-drag-tab={tabsEditable ? tab.id : undefined}
              data-tab-button={tab.id}
              use:tabSource={{ tabId: tab.id, enabled: tabsEditable, onMenu: (x, y) => tabPressMenu(x, y, tab.id) }}
              onclick={(e) => handleTabClick(index, e)}
              ondblclick={tabsEditable ? () => editTabAt(tab.id) : undefined}
              oncontextmenu={tabsEditable ? (e) => tabMenu(e, tab.id) : undefined}
              onkeydown={(e) => handleTabKey(e, index)}
              onfocus={(e) => revealFocusedTab(e, tab.id)}
            >
              {#if tabDrawnOf(tab).address || tabDrawnOf(tab).name}
                <span class="tab-icon-backing"
                      class:has-bg={tab.iconBgColor}
                      style:background-color={tab.iconBgColor}
                      style:opacity={String(clamp01(tab.iconOpacity, 1))}>
                  {#if tabDrawnOf(tab).address}
                    <img use:chosenIconOnError={tabDrawnOf(tab).address} src={iconSrc(tabDrawnOf(tab).address, iconBackdrop({ color: tabText.fill, opacity: tab.opacity ?? 0.95, iconBgColor: tab.iconBgColor, iconBgOpacity: clamp01(tab.iconOpacity, 1) }, $themeBackdrop))} alt="" class="tab-icon-img" />
                  {:else if tabDrawnOf(tab).name}
                    <Icon icon={drawnIconName(tabDrawnOf(tab).name)} width="24" />
                  {/if}
                </span>
              {/if}
              <span class="tab-name" data-text={tab.name} style:opacity={String(clamp01(tab.textOpacity, 1))}>{tab.name}</span>
            </div>
            {#if tabsEditable}
              <!-- The same tick box as tiles and folders: ticks the tab (tabs are selected on their own).
                   Drawn at the tab's left (CSS); after the tab in the Tab order, before its pencil. -->
              <TickBox id={tab.id} name="{tab.name} tab" checked={tabTicked} placement="inline" shown={$tabTicking}
                tabindex={activeTabIndex === index ? 0 : -1} onTick={() => tickTab(tab.id)} />
              <!-- The shared edit handle, inside the tab's box: a drop on it counts as the tab. -->
              <EditHandle name="{tab.name} tab" placement="inline" tabindex={activeTabIndex === index ? 0 : -1} onEdit={() => editTabAt(tab.id)} />
            {/if}
          </div>
        {/each}
      </div>
      </TabRail>
    {/if}
    {#each unreadableTabs as t (t.id)}
      <p class="status-banner boxed tone-error tab-colour-note" id={tabNoteId(t.id)} role="status">
        <Icon icon="mdi:alert-circle-outline" width="20" />
        "{t.name}" tab: its colour can't be read, so the theme colour shows. Pick a colour in Edit tab.
      </p>
    {/each}
  </div>

  {#if $editMode && $editTooNarrow}
    <p class="status-banner boxed tone-info narrow-edit-note" role="status">
      <Icon icon="mdi:information-outline" width="20" />
      Your changes are kept. Widen the window to keep editing.
    </p>
  {/if}
  {#if editing}
    {#if draft}
      <EditToolbar
        tabId={activeTabId ?? ''}
        onAddTab={handleAddTab}
        onEditDashboard={() => openDashboardEdit({ raised: false })}
        {dashboardBackground}
        {tabBackground}
        onReach={onToolbarReach}
      />
      {#if draftTab}
        <!-- data-drop-area: the whole panel is the canvas for a drop, below the last row too; and for the tab's menu. -->
        <!-- svelte-ignore a11y_no_static_element_interactions -->
        <div
          class="canvas-panel editing"
          data-drop-area=""
          bind:this={editPanelEl}
          oncontextmenu={onPanelMenu}
          use:pressMenu={{ enabled: true, onMenu: (x, y, t) => onPanelPress(editPanelEl, x, y, t) }}
          style:--overlay-opacity={overlayOpacity}
          style:--overlay-blur="{overlayBlur}px"
        >
          <TabCanvas dashboard={draft} tab={draftTab} editing />
          <div class="toolbar-spacer" aria-hidden="true" style:height="{toolbarSpacerPx}px"></div>
        </div>
      {:else}
        <div class="empty-dashboard">
          <p>No tabs yet on this dashboard</p>
          <p class="hint">Tabs let you organise tiles and folders by purpose (e.g. Media, Tools, Networking).</p>
          <Button variant="primary" icon="mdi:plus" class="add-first-tab-btn" onclick={handleAddTab}>Add your first tab</Button>
        </div>
      {/if}
      <EditorDialogs
        tabId={activeTabId ?? ''}
        onOpenDashboardSettings={() =>
          openDashboardEdit({ section: 'settings', focusSetting: 'animatedFolderBackgrounds', raised: true })}
      />
      <DragLayer tabId={activeTabId ?? null} onSwitchTab={showTabForDrag} />
    {:else}
      <!-- Edit mode is on but no session is open for this dashboard yet (it follows the route). -->
      <div role="status" class="layout-refreshing">Starting the edit session…</div>
    {/if}
  {:else if dashboard.tabs.length > 0}
    {#if drawable(layoutTab)}
      <div class="canvas-panel" bind:this={viewPanelEl} style:--overlay-opacity={overlayOpacity} style:--overlay-blur="{overlayBlur}px">
        <TabCanvas {dashboard} tab={layoutTab} />
      </div>
    {:else if $layoutStale}
      <div role="status" class="layout-refreshing">Refreshing layout…</div>
    {:else}
      <div class="layout-missing">
        <LoadError what="this tab" error={$toldWhy ? $configError || 'HOPS sent it without its layout' : null} onretry={() => loadConfig()} />
      </div>
    {/if}
  {:else}
    <!-- Signed in: where to add one, as an empty tab says it (TabCanvas). A visitor is only told there are none. -->
    <div class="empty-dashboard">
      <p>No tabs yet on this dashboard</p>
      {#if $phoneScreen || $isAuthenticated}
        <p class="hint">Tabs let you organise tiles and folders by purpose (e.g. Media, Tools, Networking).</p>
      {/if}
      {#if $phoneScreen}
        <!-- A narrow screen can't edit (Task 92). -->
        <p class="hint">To add tabs, use a tablet or computer.</p>
      {:else if $isAuthenticated && $editTooNarrow}
        <!-- Nor can a window narrower than 720 px (Task 109). -->
        <p class="hint">{EDIT_TOO_NARROW_TEXT}</p>
      {:else if $isAuthenticated}
        <p class="hint">To add one, click the pencil in the top bar, then Add your first tab.</p>
      {/if}
    </div>
  {/if}
</main>

{#if editing && showAddTabModal}
  <TabEditModal
    tabName=""
    statusContext={tabStatusContext}
    onSave={handleSaveNewTab}
    onCancel={() => (showAddTabModal = false)}
  />
{/if}

{#if editing && editingTabId !== null && barTabs.find((x) => x.id === editingTabId)}
  {@const t = barTabs.find((x) => x.id === editingTabId)!}
  {#key t.id}
    <TabEditModal
      tabName={t.name}
      tabIcon={t.icon}
      tabIconBgColor={t.iconBgColor}
      tabColor={t.color}
      tabOpacity={t.opacity}
      tabTextColor={t.textColor}
      tabTextOpacity={t.textOpacity}
      tabIconOpacity={t.iconOpacity}
      tabBackground={t.background}
      tabStopsStatusChecks={t.stopsStatusChecks === true}
      statusContext={tabStatusContext}
      onSave={(...args) => handleUpdateTab(t.id, ...args)}
      onCancel={closeTabDialog}
      onDelete={() => handleDeleteTab(t.id)}
      onDuplicate={() => handleDuplicateTab(t.id)}
      onMoveCopy={() => openDialog({ kind: 'movecopy', ids: [], tabIds: [t.id] })}
    />
  {/key}
{/if}

{#if editing && draft && showDashboardEdit}
  <DashboardEditModal
    dashboardId={dashboard.id}
    initialSection={dashboardEditFrom.section}
    focusSetting={dashboardEditFrom.focusSetting}
    raised={dashboardEditFrom.raised}
    name={draft.name}
    path={draft.path}
    header={look.header}
    background={look.background}
    newItemSize={sizeOf(look.newItemSize)}
    onClose={() => (showDashboardEdit = false)}
  />
{/if}

<style>
  /* What Locate / search landed on (Dashboard.markFound). Theme token only, never a gradient. */
  :global([data-search-hit]) {
    outline: 3px solid var(--accent-solid);
    outline-offset: 3px;
    /* The second tone, in the gap, as where a dragged tile lands: the dashboard's layer is dark in light themes too. */
    box-shadow: 0 0 0 3px var(--on-accent);
    border-radius: 0.5rem;
    z-index: 5;
  }
  /* No motion: a static, thick outline (3 s). */
  :global([data-search-hit='still']) {
    outline-width: 5px;
  }
  /* Motion: the ring pulses twice (2 × 1 s) while the item grows a little and settles (1.5 s, R23). The
     independent `scale` property leaves the item's own transform (its place, a flourish) alone. */
  :global([data-search-hit='pulse']) {
    animation:
      search-hit-ring 1s ease-in-out 2,
      search-hit-grow 1.5s ease-out 1;
  }
  @keyframes search-hit-ring {
    0% { outline-offset: 3px; outline-width: 3px; }
    50% { outline-offset: 10px; outline-width: 5px; outline-color: color-mix(in srgb, var(--accent-solid) 25%, transparent); }
    100% { outline-offset: 3px; outline-width: 3px; }
  }
  /* The new-copy outline ([data-copy-hit]) is in app.css: Settings › Dashboards marks a duplicated
     dashboard's row with it too. */
  @keyframes search-hit-grow {
    0% { scale: 1; }
    40% { scale: 1.12; }
    100% { scale: 1; }
  }
  /* A column filling the page area below the navbar (the layout's .app-page), so the
     tab panel can take the rest of the screen. */
  .dashboard {
    flex: 1 0 auto;
    display: flex;
    flex-direction: column;
    background-size: cover;
    background-position: center;
    background-attachment: fixed;
  }

  /* Room below the last row for the floating edit toolbar. The same in BOTH modes, so every
     item sits at exactly the same place in view and edit mode; the user can scroll the last row
     clear of the toolbar. Phones: the toolbar's button row scrolls sideways and stays one row. */
  .dashboard {
    --edit-toolbar-room: 4.5rem;
  }
  @media (max-width: 480px) {
    .dashboard {
      --edit-toolbar-room: 6.5rem;
    }
  }

  /* Edit mode kept on a narrow screen (Task 92): one plain line where the editor would be. */
  .narrow-edit-note {
    position: relative;
    z-index: 1;
    margin: 0.5rem 1rem;
  }

  .canvas-panel {
    position: relative;
    padding: 2rem;
    padding-bottom: calc(2rem + var(--edit-toolbar-room));
    background: rgba(15, 23, 42, var(--overlay-opacity, 0.7));
    backdrop-filter: blur(var(--overlay-blur, 10px));
    /* Chromium painted this tint a second time under a fading child (a folder's look, at its opacity) once the folder's
       bar held the red note: a dark rectangle behind its corners. A layer that is the panel's own stops that; the blur
       makes one already, so it costs nothing (Task 9.60, folder-corner.spec.ts). */
    will-change: transform;
    min-height: 400px;
    /* Fills the screen below the tab bar on short content; grows with long content. */
    flex: 1 0 auto;
    border-top: 1px solid var(--border);
  }

  /* Focus lands on the edit canvas itself when the ticked row closes and no item is left to take
     it (selectionActions.focusFirstItem): it shows. */
  .canvas-panel.editing:focus-visible {
    outline: 2px solid var(--ring-over);
    outline-offset: -2px;
    box-shadow: inset 0 0 0 4px var(--ring-under);
  }

  .layout-missing {
    margin: 2rem;
  }

  .layout-refreshing {
    margin: 2rem;
    padding: 1rem 1.25rem;
    border-radius: 0.5rem;
    display: flex;
    align-items: center;
    gap: 1rem;
  }

  .layout-refreshing {
    background: var(--bg-secondary);
    color: var(--text-secondary);
  }

  .dashboard-header {
    padding: 1rem 2rem 0;
    background: rgba(15, 23, 42, 0.8);
    backdrop-filter: blur(10px);
  }

  /* Kept at the top while the dashboard scrolls (stickyBars). Below the navbar. */
  .recent-band.sticky,
  .dashboard-header.sticky {
    position: sticky;
    top: var(--stick-top, var(--navbar-height));
    z-index: calc(var(--z-navbar) - 2);
    /* Never the browser's scroll anchor: a stuck bar doesn't move with the page, so anchoring to it
       would let the page jump when the canvas is swapped (entering or leaving edit mode). */
    overflow-anchor: none;
  }
  /* Recently used above the sticking tabs, so its "…" menu (which opens down over the tabs) is never
     under them. The band never overlaps the tabs in layout: lifting it only frees its menu. */
  .recent-band.lift {
    position: relative;
    z-index: calc(var(--z-navbar) - 1);
  }
  .recent-band.lift.sticky {
    position: sticky;
  }
  /* Stuck (the page has scrolled): the theme background so no tile shows through, the border line and
     the shadow under it. Drawn with shadows only, so being stuck changes no size: nothing moves. Only the
     lowest stuck bar (the tabs) casts the shadow; Recently used above them keeps just the line. */
  .recent-band.stuck,
  .dashboard-header.stuck {
    background: var(--bg-primary);
    box-shadow: 0 1px 0 var(--border);
  }
  .dashboard-header.stuck {
    box-shadow:
      0 1px 0 var(--border),
      0 2px 10px var(--shadow);
  }
  /* A scroll into view of anything on the canvas (Locate, search, Show it, keyboard focus) stops below
     the navbar and the stuck bars, and while editing above the floating editing bar at the bottom (its
     reach, --edit-toolbar-reach, grows while the ticked row shows: Task 130). A margin on the items,
     never the page's scroll-padding: a page scroll-padding makes Chrome move the page when edit mode
     swaps the canvas. */
  :global(:root.hops-stuck-bars .canvas-panel *) {
    scroll-margin-top: calc(var(--navbar-height, 0px) + var(--stuck-bars, 0px));
  }
  :global(.canvas-panel.editing *) {
    scroll-margin-bottom: calc(var(--edit-toolbar-reach, 0px) + 0.5rem);
  }

  .tabs {
    display: flex;
    gap: 0.25rem;
    position: relative;
    z-index: 1;
  }

  .tab-container {
    position: relative;
    flex-shrink: 0;
    display: flex;
    align-items: center;
    /* Task 137: the tick box's inset from the tab's top and left edges, handleFit tickInset for a tab (48 px tall,
       its 0.5rem top corners): 2 px at every tab width. Twin of tickInset, pinned by tickInsetTwin.test.ts. */
    --tab-tick-inset: 2px;
  }

  .tab {
    /* Task 137: the left padding is the tick box's room (--tick-room, as a folder bar's): the icon and name start
       clear of the tick, in view and edit mode alike, so the tab row is the same width in both. Never under
       1.5rem (the right padding), at every text size. */
    padding: 0 1.5rem 0 max(1.5rem, var(--tick-room));
    height: 48px;
    background: transparent;
    border: 1px solid var(--border);
    border-bottom: none;
    border-radius: 0.5rem 0.5rem 0 0;
    color: var(--text-secondary);
    font-weight: 500;
    transition: all 0.2s;
    position: relative;
    cursor: pointer;
    display: flex;
    align-items: center;
    gap: 0.5rem;
  }

  .tab::before {
    content: '';
    position: absolute;
    inset: 0;
    background: var(--tab-bg, var(--bg-secondary));
    opacity: var(--tab-opacity, 0.95);
    border-radius: inherit;
    z-index: -1;
  }

  .tab.draggable {
    cursor: grab;
  }

  .tab.draggable:active {
    cursor: grabbing;
  }

  .tab:hover {
    color: var(--text-primary);
  }

  .tab:hover::before {
    background: var(--tab-bg, var(--bg-tertiary));
    opacity: 1;
  }

  /* The open tab's outline: the accent lightened (dark themes); darkened towards the text colour on
     light themes, where lightening would vanish against the page (>= 3:1). */
  .tab {
    --tab-outline: color-mix(in srgb, var(--accent-solid) 70%, white);
  }
  :global(:root[data-theme='light']) .tab {
    --tab-outline: color-mix(in srgb, var(--accent-solid) 75%, var(--text-primary));
  }

  .tab.active {
    color: var(--text-primary);
    font-weight: 700;
    border-color: var(--tab-outline);
    border-width: 2px;
    border-bottom: 2px solid var(--bg-primary);
    margin-bottom: -1px;
    box-shadow: 0 0 12px color-mix(in srgb, var(--accent-solid) 55%, transparent);
    z-index: 2;
  }

  /* A new copy's mark (app.css), in place of the open tab's glow. */
  .tab.active:global([data-copy-hit]) {
    box-shadow: 0 0 0 3px var(--on-accent);
  }

  .tab.active::before {
    background: var(--tab-bg, var(--bg-primary));
    opacity: 1;
  }

  .tab.active::after {
    content: '';
    position: absolute;
    top: -2px;
    left: 0;
    right: 0;
    height: 4px;
    background: var(--accent);
    border-radius: 0.25rem 0.25rem 0 0;
  }

  /* A coloured tab: its name is --tab-text, from the one text rule (textColourOn). The colour is drawn
     in the rule's colour (textColourOn.fill: as chosen, or moved so Auto's text reaches 4.5:1; no
     brightness filter), so the contrast the rule picked is the contrast shown; hover
     and open are shown by the border, the fill going opaque, and (open) bold text and the strip. */
  .tab.custom-color,
  .tab.custom-color:hover,
  .tab.custom-color.active {
    color: var(--tab-text);
  }

  .tab.custom-color {
    border-color: rgba(255, 255, 255, 0.3);
  }

  /* Hover: the theme's outline token (the accent, lightened on dark themes and darkened on light ones),
     which stands out against the page in both themes; white vanished on a light page. */
  .tab.custom-color:hover {
    border-color: var(--tab-outline);
  }

  /* Edit mode: a stored colour that can't be read is drawn as the theme and marked; the note under the
     tab bar says why. An inset shadow, not an outline, so the keyboard focus ring still shows. */
  .tab.colour-unreadable {
    box-shadow: inset 0 0 0 2px var(--color-error);
  }
  /* The open tab keeps its glow alongside the marker. */
  .tab.active.colour-unreadable {
    box-shadow:
      inset 0 0 0 2px var(--color-error),
      0 0 12px color-mix(in srgb, var(--accent-solid) 55%, transparent);
  }

  /* The keyboard focus ring, in the two tones of a tile's (app.css --ring-*): within the 4px the scrolling
     tab row leaves above a tab. */
  .tab:focus-visible,
  .tab.active:focus-visible {
    outline: 2px solid var(--ring-over);
    outline-offset: 1px;
    box-shadow: 0 0 0 4px var(--ring-under);
  }
  .tab.colour-unreadable:focus-visible,
  .tab.active.colour-unreadable:focus-visible {
    box-shadow: inset 0 0 0 2px var(--color-error), 0 0 0 4px var(--ring-under);
  }

  .tab-colour-note {
    margin: 0.5rem 0 0;
  }

  .tab.custom-color.active {
    border-color: white;
    border-width: 2px;
    border-bottom: 2px solid var(--bg-primary);
    margin-bottom: -1px;
  }

  .tab.custom-color.active::after {
    background: white;
  }
  /* Light theme: the white border and top strip made a white line along a coloured open tab, against
     a light page. The accent outline takes their place. */
  :global(:root[data-theme='light']) .tab.custom-color.active {
    border-color: var(--tab-outline);
    border-bottom-color: var(--bg-primary);
  }
  :global(:root[data-theme='light']) .tab.custom-color.active::after {
    background: var(--tab-outline);
  }

  .tab-name {
    display: block;
  }

  /* The open tab is bold, which is wider. An invisible bold copy of the name reserves that width in
     every tab, so opening a tab never changes the row's width (no arrows appearing or tabs shifting). */
  .tab-name::after {
    content: attr(data-text);
    display: block;
    height: 0;
    overflow: hidden;
    visibility: hidden;
    font-weight: 700;
  }

  .tab-icon-img {
    width: 24px;
    height: 24px;
    object-fit: contain;
  }

  /* Optional coloured backing behind the tab icon. Same pattern as
     tile / folder — invisible until iconBgColor is set. */
  .tab-icon-backing {
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }

  .tab-icon-backing.has-bg {
    padding: 0.25rem;
    border-radius: 0.3rem;
  }

  /* A ticked tab: the same ring as a ticked tile, on the tab's box (Task 18). */
  .tab-container.ticked::after {
    content: '';
    position: absolute;
    inset: 0;
    z-index: 2;
    border: 3px solid var(--accent-solid);
    border-radius: 0.5rem 0.5rem 0 0;
    box-shadow: inset 0 0 0 1px var(--on-accent);
    pointer-events: none;
  }
  /* The tick box (24 px, as every tick box) sits INSIDE the tab's top-left corner, --tab-tick-inset in from its top
     and left edges (Task 137: the same rule as tiles, notes and folders, handleFit tickInset), in the tab's left
     padding (--tick-room), so it never covers the icon or name, as the edit handle sits in its right. The open tab's
     sides are 2 px (1 px wider) and its top strip reaches 4 px down (3 px further): its tick goes in by those, so it
     keeps the same 1 px gap clear of its edge and strip as every other tab's. */
  .tab-container > :global(.tick-box) {
    position: absolute;
    top: var(--tab-tick-inset);
    left: var(--tab-tick-inset);
    z-index: 3;
  }
  .tab-container:has(> .tab.active) > :global(.tick-box) {
    top: calc(var(--tab-tick-inset) + 3px);
    left: calc(var(--tab-tick-inset) + 1px);
  }
  /* The tab's edit handle takes no layout space (the tab row is identical in both modes). It sits
     inside the tab's own right padding (1.5rem), so it never covers the tab's icon or name, and it
     is inside the tab box, so a drop on it counts as the tab. It takes pointer events only while
     shown, and never during a drag (EditHandle) — hidden, it never swallows a tab click. */
  .tab-container > :global(.edit-handle) {
    position: absolute;
    top: 50%;
    right: 2px;
    transform: translateY(-50%);
    z-index: 3;
    box-sizing: border-box;
    min-width: 0;
    width: 1.375rem;
    height: 1.375rem;
    padding: 0;
  }

  .empty-dashboard {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    /* On a panel, as "No tiles yet" is: over a background picture the words can't be read. */
    align-self: center;
    min-height: calc(400px - 4rem);
    margin: 2rem 1rem;
    border-radius: var(--radius-lg);
    background: var(--bg-secondary);
    gap: 1rem;
    padding: 2rem;
    text-align: center;
  }

  .empty-dashboard p {
    color: var(--text-secondary);
    margin: 0;
  }

  .empty-dashboard .hint {
    max-width: 32rem;
  }

</style>
