<script lang="ts">
  import { onMount, tick, untrack } from 'svelte';
  import { visibleView } from '$lib/utils/hoverCard';
  import { countWords } from '$lib/utils/formatCount';
  import Icon from '@iconify/svelte';
  import type { MenuRequest } from '$lib/editor/editorUi';
  import type { LayoutDashboard, LayoutNode } from '$lib/types/layout';
  import { openDialog } from '$lib/editor/editorUi';
  import { childLevel, locate } from '$lib/editor/treeOps';
  import { duplicate, extractAndDelete, findIn, makeFolderBigEnough, setDisplay } from '$lib/editor/editorActions';
  import { folderMinCells } from '$lib/layout/geometry';
  import { NOTE_TEXT } from '$lib/layout/barNoteTexts';
  import { refusedWhileBusy, session } from '$lib/stores/editSession';
  import {
    clearSelection, clearTabSelection, liveSelection, liveTabSelection, selectOnly, selectTabsOnly, selectedNodes, showTabKeepingSelection,
    tabTicking, ticking, toggleNode
  } from '$lib/stores/nodeSelection';
  import { selectionTargets, tabsTickedParts, theTickedTabs, tickedParts } from '$lib/editor/selection';
  import {
    actionTitle, deleteSelection, runSelectionAction, selectAllIn, selectionActions, tabSelectionActions, type SelectionAction, type SelectionChoice
  } from '$lib/editor/selectionActions';
  import { nodeClipboard, pasteInto } from '$lib/stores/nodeClipboard';
  import { closeInPlace, openChildOf, openInPlace } from '$lib/stores/openInPlace';
  import { playDrill, playFolderToggle } from '$lib/editor/drag/flourishes';
  import { get } from 'svelte/store';
  import { portal } from '$lib/utils/portal';
  import { toast } from '$lib/stores/toast';
  import { MAX_NESTING_DEPTH, tooDeepMessage } from '$lib/editor/bounds';
  import { UNTICK_ALL } from '$lib/editor/editWords';
  import { deleteTabs } from '$lib/editor/tabActions';

  interface Props {
    request: MenuRequest;
    onClose: () => void;
  }
  let { request: requestProp, onClose }: Props = $props();
  // The parent keys the menu on its request and nulls it when the menu closes, which
  // happens BEFORE the chosen action runs. Capture the request once (it never changes
  // for this instance) so nothing below reads a null request after closing.
  // svelte-ignore state_referenced_locally
  const request: MenuRequest = requestProp;

  const SELECT_ALL_ICON = 'mdi:checkbox-multiple-marked-outline';

  interface Item {
    label: string;
    icon: string;
    run: () => unknown;
    disabled?: boolean;
    danger?: boolean;
    separatorBefore?: boolean;
    /** One of the selection's actions (selectionActions): run, titled and refused the bar's way. */
    action?: SelectionAction;
    /** Starts a section of its own, under this heading (the menu beside the ticks: Task 130). */
    heading?: string;
  }

  // The ticked items before this menu opened (null: not ticking), so its Tick / Untick does exactly what the
  // item's tick box does to them: add it, or take it out (Task 117 fix round 2).
  const tickedBefore: string[] | null = get(ticking) ? [...get(liveSelection)] : null;
  // Right-clicking an item outside the selection selects just it (as Explorer does), unless things are ticked: then
  // the ticks are kept, whatever is right-clicked (an item inside a ticked folder too), and the menu acts on what is
  // ticked, naming it (Task 130 fix round 1). Nothing is unticked unless Untick is chosen.
  const initial = request.target;
  /** No tab is ticked: selecting the right-clicked item would untick them otherwise (the N5 ruling). */
  function noTabsTicked(): boolean {
    return get(liveTabSelection).length === 0;
  }
  const besideTicks = initial.kind === 'node' && tickedBefore !== null && !tickedBefore.includes(initial.id);
  if (initial.kind === 'node' && !$selectedNodes.has(initial.id) && !besideTicks && noTabsTicked()) {
    if ($session && locate($session.draft, initial.id)) toggleNode(initial.id, false);
  }
  // A tab outside the ticked tabs: the ticks stay (opening a menu never unticks anything: N5 ruling); the menu has a
  // section for that tab and one for the ticked tabs (besideTheTickedTabs).
  const tabsTickedBefore: string[] = [...$liveTabSelection];
  const besideTabTicks = initial.kind === 'tab' && tabsTickedBefore.length > 0 && !tabsTickedBefore.includes(initial.id);
  /** The tab asked on is one of several ticked tabs: the tabs' actions act on all of them. */
  const onTabSelection = $derived(
    request.target.kind === 'tab' && $liveTabSelection.length > 1 && $liveTabSelection.includes(request.target.id)
  );

  const draft = $derived($session?.draft ?? null);
  const node = $derived(draft && request.target.kind === 'node' ? findIn(draft, request.target.id) : undefined);
  /** The item asked on is part of a selection of several: the actions act on the selection. */
  const onSelection = $derived(
    request.target.kind === 'node' && $liveSelection.length > 1 && $liveSelection.includes(request.target.id)
  );
  /** The ticked items, as the group section's heading names them ("The 2 ticked: 1 tile and Services (…)"). */
  const tickedNow = $derived.by(() => {
    if (!besideTicks || !draft || $liveSelection.length === 0) return null;
    const { total, what } = tickedParts(draft, $liveSelection);
    return { short: `the ${total}`, heading: what ? `The ${total}: ${what}` : `The ${total}` };
  });
  /**
   * The items an action applies to: the selection when the item is part of it (an item inside a
   * selected folder goes with the folder, so it counts once), else the item.
   */
  const targetIds = $derived.by(() => {
    if (request.target.kind !== 'node') return [];
    return onSelection && draft ? selectionTargets(draft, $liveSelection) : [request.target.id];
  });
  const tab = $derived(
    draft && request.target.kind === 'tab' ? draft.tabs.find((t) => t.id === (request.target as { id: string }).id) : undefined
  );
  const canPaste = $derived(!!$nodeClipboard && $nodeClipboard.nodes.length > 0);

  const items = $derived.by((): Item[] => {
    const t = request.target;
    if (t.kind === 'container') {
      // At the deepest level nothing more fits: say so now, before a dialog is filled in.
      const full = () => {
        const level = draft ? childLevel(draft, t.ref.folderId) : 1;
        if (level <= MAX_NESTING_DEPTH) return false;
        toast.error(tooDeepMessage(level));
        return true;
      };
      const adds: Item[] = [
        { label: 'Add tile here', icon: 'mdi:plus', run: () => full() || openDialog({ kind: 'tile', to: t.ref, ...(t.cell ? { cell: t.cell } : {}) }) },
        { label: 'Add folder here', icon: 'mdi:folder-plus', run: () => full() || openDialog({ kind: 'folder', to: t.ref, ...(t.cell ? { cell: t.cell } : {}) }) },
        { label: 'Paste here', icon: 'mdi:content-paste', disabled: !canPaste, run: () => pasteInto(t.ref, t.cell) }
      ];
      // Inside a folder: the folder's own items follow, as on its title bar (its Paste here is the one above).
      const f = draft && t.ref.folderId ? findIn(draft, t.ref.folderId) : undefined;
      if (!t.ref.folderId) {
        // On the tab itself: Select everything on the tab, after the add items.
        const tabId = t.ref.tabId;
        const named = draft?.tabs.find((x) => x.id === tabId);
        if (!named) return adds;
        return [...adds, {
          label: `Select everything on ${named.name || 'Untitled'}`, icon: SELECT_ALL_ICON, separatorBefore: true,
          run: () => selectAllIn({ tabId })
        }];
      }
      if (!f || !draft) return adds;
      // The one documented exception to the shared list: its "Paste here" above (into this folder) stands
      // in for the list's Paste, so there aren't two.
      const own = itemsFor(f, draft, [f.id]).filter((it) => it.action?.id !== 'paste');
      if (own[0]) own[0] = { ...own[0], separatorBefore: true };
      return [...adds, ...own];
    }
    if (t.kind === 'tab') {
      if (!tab) return [];
      if (besideTabTicks && $liveTabSelection.length > 0) return besideTheTickedTabs(tab.id, tab.name || 'Untitled');
      const id = tab.id;
      // A menu on one of several ticked tabs acts only on them: no single-tab actions (as for items).
      const ids = onTabSelection ? [...$liveTabSelection] : [id];
      const out: Item[] = [];
      // The tabs' one action list, exactly as the ticked row shows it for ticked tabs (for one tab it
      // leads with Edit, Select (not when ticking: the tab is already ticked) Select everything on <tab> and Select all tabs).
      tabSelectionActions({ tabIds: ids, withSelect: !$tabTicking }).forEach((a) => {
        out.push({
          label: a.label,
          icon: a.icon,
          danger: a.danger,
          separatorBefore: (a.id === 'movecopy' && out.length > 0) || a.id === 'delete',
          action: a,
          run: () => runSelectionAction(a)
        });
      });
      // The other way to reorder (owner ruling D10, both kept): the Tab order dialog, for big moves. It
      // works on the draft over the dashboard (Task 147): the session stays open, and its Save is one
      // "Reorder tabs" step in the editor's Undo.
      if (!onTabSelection && $session) {
        const at = out.findIndex((it) => it.action?.id === 'delete');
        out.splice(at === -1 ? out.length : at, 0, {
          label: 'Tab order…',
          icon: 'mdi:sort',
          run: () => openDialog({ kind: 'taborder' })
        });
      }
      return out;
    }
    if (!node || !draft) return [];
    if (tickedNow) return besideTheTicks(node, draft, tickedNow);
    return itemsFor(node, draft, [...targetIds], onSelection);
  });

  /**
   * A tile's or folder's own items; `ids` is what Cut/Copy/Move/Delete act on (the selection, or just
   * it). `group`: the menu is on a member of a selection of several, so it acts only on the group.
   */
  function itemsFor(node: LayoutNode, draft: LayoutDashboard, ids: string[], group = false): Item[] {
    // Capture everything the actions need now: they run after the menu has closed.
    const id = node.id;
    const kind = node.kind;
    const d = draft;
    // A menu on any member of a selection of several acts only on the group: no single-item actions.
    const many = group || ids.length > 1;
    const out: Item[] = [];
    if (!many) out.push({ label: 'Edit…', icon: 'mdi:pencil', run: () => openDialog({ kind: kind === 'folder' ? 'folder' : 'tile', id }) });
    // Folders open in place: a sub-folder opens inside its parent (not saved, forgotten on reload); a
    // folder on the tab opens into the space it kept — in edit mode, as its saved default (undoable).
    const chain = locate(d, id)?.folderChain ?? [];
    const nested = chain.length > 0;
    const parentId = nested ? chain[chain.length - 1] : null;
    // A sub-folder open in place already: its menu minimises it (back to its tile), never Open. The
    // same word and icon as a top-level folder's Minimise and every folder's title-bar control.
    if (!many && parentId !== null && node.kind === 'folder' && openChildOf(d.id, parentId) === id) {
      out.push({ label: 'Minimise', icon: 'mdi:window-minimize', run: () => {
        playDrill(d.id, id, chain[0], 'up');
        closeInPlace(d.id, parentId);
      } });
    } else if (!many && node.kind === 'folder' && (nested || node.display === 'collapsed')) {
      out.push({
        label: 'Open',
        icon: 'mdi:folder-open',
        run: () => {
          if (parentId !== null) {
            playDrill(d.id, id, chain[0], 'in');
            openInPlace(d.id, parentId, id);
            return;
          }
          playFolderToggle(d.id, id, 'open');
          return setDisplay(id, 'expanded');
        }
      });
    }
    if (!many) out.push({ label: 'Duplicate', icon: 'mdi:content-duplicate', run: () => duplicate(id) });
    // Its tick box at full size: the way to tick an item whose tick box is small or gave way (a folder open in
    // place on small cells, or many levels deep) without Ctrl/Cmd-click, e.g. on a touch screen. Not ticking yet:
    // Tick ticks it and starts multi-select. Ticking: Tick adds it to the ticked items, and on a ticked item
    // Untick takes just it out, as its tick box does (WCAG 2.5.8's "equivalent" for the small box).
    // Inside a ticked folder it has no tick of its own (it goes with the folder: Task 130 part B), so no Tick here.
    const covered = tickedBefore !== null && chain.some((f) => tickedBefore!.includes(f));
    if (tickedBefore === null) {
      if (!many && !get(ticking)) out.push({ label: 'Tick', icon: 'mdi:check-circle-outline', run: () => selectOnly([id], 'tick') });
    } else if (covered) {
      // nothing: untick its folder to tick it on its own
    } else if (tickedBefore.includes(id)) {
      const rest = tickedBefore.filter((x) => x !== id);
      out.push({ label: many ? `Untick ${node.name || 'Untitled'}` : 'Untick', icon: 'mdi:close-circle-outline', run: () => selectOnly(rest, 'tick') });
    } else {
      const plus = [...tickedBefore, id];
      out.push({ label: many ? `Tick ${node.name || 'Untitled'}` : 'Tick', icon: 'mdi:check-circle-outline', run: () => selectOnly(plus, 'tick') });
    }
    // Ticks everything directly inside the folder (an empty one says so). Not on a group: it would
    // replace the selection the menu acts on.
    if (!many && node.kind === 'folder') {
      const tabId = locate(d, id)?.tabId;
      if (tabId !== undefined) {
        out.push({ label: `Select everything in ${node.name || 'Untitled'}`, icon: SELECT_ALL_ICON, run: () => selectAllIn({ tabId, folderId: id }) });
      }
    }
    // A folder with items: they all move to its own container and it is deleted (one undo step, no confirm).
    if (!many && node.kind === 'folder' && (node.content?.children?.length ?? 0) > 0) {
      out.push({ label: 'Take everything out, then delete folder', icon: 'mdi:folder-arrow-up-outline', run: () => extractAndDelete(id) });
    }
    // A folder stored below its smallest open box (its red mark in the title bar): the fix, reachable without the
    // bar too — in the tightest bar it is only in the mark's popup (owner K2; Task 56 fix round 1, M2).
    if (!many && node.kind === 'folder' && !nested && node.display !== 'collapsed' && node.placement) {
      const m = folderMinCells(node);
      if (node.placement.w < m.w || node.placement.h < m.h) {
        out.push({ label: NOTE_TEXT.makeBigEnough, icon: 'mdi:arrow-expand', run: () => makeFolderBigEnough(id) });
      }
    }
    if (!many && node.kind === 'folder' && !nested && node.display !== 'collapsed') {
      out.push({ label: 'Minimise', icon: 'mdi:window-minimize', run: () => {
        playFolderToggle(d.id, id, 'minimise');
        return setDisplay(id, 'collapsed');
      } });
    }
    // Then the selection's one action list, exactly as the ticked row shows it (no subset). Paste
    // goes beside this item, or into it when it is a folder.
    const shared = selectionActions({
      ids,
      anchor: id,
      clipboard: $nodeClipboard,
      viewedTabId: locate(d, id)?.tabId ?? null
    });
    shared.forEach((a, i) => {
      out.push({
        label: a.label,
        icon: a.icon,
        danger: a.danger,
        separatorBefore: i === 0 || a.id === 'delete',
        action: a,
        run: () => runSelectionAction(a)
      });
    });
    return out;
  }

  /**
   * The menu on an item that isn't ticked while other things are (Task 130, controller ruling): two clearly headed
   * sections, and every action names its target, so nothing acts on what you didn't mean.
   *  - "Kilo": the item's own actions (Edit, Open/Minimise, Copy, Size, Fit, Status checks, Tick, Delete). None of them
   *    touches the ticks. The ones that would (Cut, Paste, Move or copy, Make a folder, Duplicate: they select or
   *    untick) are left to its menu with nothing ticked.
   *  - "The 2 ticked: …": the ticked items' actions, named for them, then Untick all.
   * An item inside a ticked folder gets the same two sections, without Tick (it goes with its folder).
   * Opening the menu never unticks anything.
   */
  function besideTheTicks(node: LayoutNode, d: LayoutDashboard, ticked: { short: string; heading: string }): Item[] {
    const id = node.id;
    const kind = node.kind;
    const name = node.name || 'Untitled';
    const chain = locate(d, id)?.folderChain ?? [];
    const covered = chain.some((f) => (tickedBefore ?? []).includes(f));
    const own: Item[] = [{ label: `Edit ${name}…`, icon: 'mdi:pencil', heading: `"${name}"`, run: () => openDialog({ kind: kind === 'folder' ? 'folder' : 'tile', id }) }];
    // Its folder controls (Open, Minimise), from its usual menu.
    for (const it of itemsFor(node, d, [id])) {
      if (it.label === 'Open' || it.label === 'Minimise') own.push({ ...it, label: `${it.label} ${name}` });
    }
    const keep = new Set(['copy', 'size', 'fit', 'status']);
    const anchor = id;
    for (const a of selectionActions({ ids: [id], anchor, clipboard: $nodeClipboard, viewedTabId: locate(d, id)?.tabId ?? null })) {
      if (keep.has(a.id)) {
        // Every action here names its item (review N1); a submenu keeps the name (Size of Kilo).
        const label = ({ copy: `Copy ${name}`, size: `Size of ${name}`, fit: `Fit ${name} to its contents`, status: `Status checks for ${name}` } as Record<string, string>)[a.id] ?? a.label;
        own.push({ label, icon: a.icon, action: { ...a, label }, run: () => runSelectionAction({ ...a, label }) });
      }
    }
    if (!covered && tickedBefore) {
      const plus = [...tickedBefore, id];
      own.push({ label: `Tick ${name}`, icon: 'mdi:check-circle-outline', run: () => selectOnly(plus, 'tick') });
    }
    const del: SelectionAction = {
      id: 'delete', label: `Delete ${name}`, icon: 'mdi:trash-can', danger: true, changes: true, disabledReason: null,
      hint: 'Delete (you can undo this until you save)', run: () => deleteSelection([id], { keepTicks: true })
    };
    own.push({ label: del.label, icon: del.icon, danger: true, separatorBefore: true, action: del, run: () => runSelectionAction(del) });

    // The ticked items' section.
    const ids = selectionTargets(d, tickedBefore ?? []);
    const t = ticked.short;
    const named: Partial<Record<string, string>> = {
      cut: `Cut ${t}`, copy: `Copy ${t}`, movecopy: `Move or copy ${t}…`, makefolder: `Make a folder of ${t}`, delete: `Delete ${t}`,
      size: `Size of ${t}`, fit: `Fit ${t} to their contents`, status: `Status checks for ${t}`
    };
    const group: Item[] = [];
    for (const a of selectionActions({ ids, anchor: ids[0] ?? null, clipboard: $nodeClipboard, viewedTabId: locate(d, id)?.tabId ?? null })) {
      if (a.id === 'paste') continue; // Paste goes beside an item: from that item's own menu
      const label = named[a.id] ?? a.label;
      const act = { ...a, label };
      group.push({ label, icon: a.icon, danger: a.danger, separatorBefore: a.id === 'delete', action: act, run: () => runSelectionAction(act) });
    }
    group.push({ label: UNTICK_ALL, icon: 'mdi:close', run: () => clearSelection() });
    group[0] = { ...group[0], heading: ticked.heading };
    return [...own, ...group];
  }

  /**
   * The menu on a tab that isn't ticked while other tabs are (Task 130, N5 ruling): as for items, two headed sections,
   * each naming its target. "Home": Edit Home…, Tick Home, Delete Home (none touches the ticked tabs; a dashboard
   * keeps at least one tab, Delete's own rule). "The 2 ticked: 2 tabs": Move or copy / Duplicate / Delete the 2 ticked
   * tabs, Untick all.
   */
  function besideTheTickedTabs(id: string, name: string): Item[] {
    const own: Item[] = [];
    for (const a of tabSelectionActions({ tabIds: [id] })) {
      if (a.id === 'edit') own.push({ label: `Edit ${name}…`, icon: a.icon, action: { ...a, label: `Edit ${name}…` }, run: () => runSelectionAction(a) });
      if (a.id === 'delete') {
        const del: SelectionAction = { ...a, label: `Delete ${name}`, run: () => deleteTabs([id], { keepTicks: true }) };
        own.push({ label: del.label, icon: a.icon, danger: true, separatorBefore: true, action: del, run: () => runSelectionAction(del) });
      }
    }
    own.splice(1, 0, { label: `Tick ${name}`, icon: 'mdi:check-circle-outline', run: () => selectTabsOnly([...tabsTickedBefore, id]) });
    own[0] = { ...own[0], heading: `"${name}"` };
    const ticked = [...$liveTabSelection];
    const t = theTickedTabs(ticked.length);
    const named: Partial<Record<string, string>> = { movecopy: `Move or copy ${t}…`, duplicate: `Duplicate ${t}`, delete: `Delete ${t}` };
    const group: Item[] = [];
    for (const a of tabSelectionActions({ tabIds: ticked })) {
      const label = named[a.id];
      if (!label) continue; // Select all tabs and the one-tab items: not for the group
      const act = { ...a, label };
      group.push({ label, icon: a.icon, danger: a.danger, separatorBefore: a.id === 'delete', action: act, run: () => runSelectionAction(act) });
    }
    group.push({ label: UNTICK_ALL, icon: 'mdi:close', run: () => clearTabSelection() });
    const parts = tabsTickedParts(ticked.length);
    group[0] = { ...group[0], heading: `The ${parts.total}: ${parts.what}` };
    return [...own, ...group];
  }

  /** The items in their sections (one section, unheaded, for every other menu). */
  const sections = $derived.by(() => {
    const out: { heading: string | null; items: Item[] }[] = [];
    for (const it of items) {
      if (it.heading !== undefined || out.length === 0) out.push({ heading: it.heading ?? null, items: [] });
      out[out.length - 1].items.push(it);
    }
    return out;
  });

  const insideFolder = $derived(
    draft && request.target.kind === 'container' && request.target.ref.folderId
      ? findIn(draft, request.target.ref.folderId)
      : undefined
  );
  const label = $derived(
    request.target.kind === 'container'
      ? insideFolder
        ? `Folder actions: ${insideFolder.name || 'Untitled'}`
        : 'Container actions'
      : request.target.kind === 'tab'
        ? besideTabTicks ? `Actions: "${tab?.name || 'Untitled'}", and ${theTickedTabs($liveTabSelection.length)}` : onTabSelection ? `Tab actions: ${countWords($liveTabSelection.length, 'tab')}` : `Tab actions: ${tab?.name || 'Untitled'}`
        : node
        ? tickedNow ? `Actions: "${node.name || 'Untitled'}", and ${tickedNow.short}` : `${node.kind === 'folder' ? 'Folder' : 'Tile'} actions: ${node.name || 'Untitled'}`
        : 'Actions'
  );

  let menuEl = $state<HTMLElement | null>(null);
  let left = $state(0);
  let top = $state(0);
  let opener: HTMLElement | null = null;

  function enabledItems(): HTMLButtonElement[] {
    return menuEl ? Array.from(menuEl.querySelectorAll<HTMLButtonElement>('[role="menuitem"]:not([disabled])')) : [];
  }

  // The item a menu is for, when opening it selected nothing (beside the ticks, or while tabs are ticked: review R2):
  // marked with the focus ring's look until the menu closes, so you can see which one it is.
  $effect(() => {
    const t = request.target;
    if (t.kind !== 'node' || untrack(() => $selectedNodes.has(t.id))) return;
    const hosts = [...document.querySelectorAll<HTMLElement>(`.canvas-panel.editing [data-node-id="${CSS.escape(t.id)}"]`)];
    for (const h of hosts) h.setAttribute('data-menu-for', '');
    return () => { for (const h of hosts) h.removeAttribute('data-menu-for'); };
  });

  onMount(() => {
    opener = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    // Keep the menu on screen (measured once, on open).
    left = request.x;
    top = request.y;
    void tick().then(() => {
      if (!menuEl) return;
      const r = menuEl.getBoundingClientRect();
      // The page's width, not the window's: never under the scrollbar's room the page keeps (Task 191 review 2, finding 7).
      const vw = visibleView().width || 0;
      const vh = window.innerHeight || 0;
      if (vw && r.width && left + r.width > vw - 8) left = Math.max(8, vw - r.width - 8);
      if (vh && r.height && top + r.height > vh - 8) top = Math.max(8, vh - r.height - 8);
      enabledItems()[0]?.focus();
    });
  });

  function close(restore = true) {
    onClose();
    if (restore && opener && document.contains(opener)) opener.focus();
  }

  /**
   * A submenu open in place of the menu (Size, Status checks): its choices, with Back first. Drawn
   * in the same menu box, so it works the same on a phone (long-press) as with a mouse or keys.
   */
  let sub = $state<SelectionAction | null>(null);
  /** Which item opened the submenu (its place among the items): Back returns to that one (review N2). */
  let subFrom = -1;

  async function openSub(a: SelectionAction) {
    a.onOpen?.();
    subFrom = enabledItems().findIndex((b) => b === document.activeElement || b.textContent?.replace(/[›\s]+/g, ' ').trim() === a.label);
    sub = a;
    await tick();
    enabledItems()[1]?.focus(); // the first choice (Back is first)
  }

  async function back() {
    const from = sub;
    sub = null;
    await tick();
    const list = enabledItems();
    const btn = (subFrom >= 0 && list[subFrom]?.dataset.action === from?.id ? list[subFrom] : null)
      ?? list.find((b) => b.dataset.action === from?.id);
    (btn ?? list[0])?.focus();
  }

  function chooseSub(c: SelectionChoice) {
    const a = sub;
    close(false);
    if (a) void runSelectionAction(a, c);
  }

  async function choose(it: Item) {
    if (it.disabled) return;
    // A submenu opens in place (refused at once, saying why, while the editor is busy).
    if (it.action?.choices && !it.action.disabledReason) {
      if (it.action.changes && refusedWhileBusy()) {
        close(false);
        return;
      }
      void openSub(it.action);
      return;
    }
    close(false);
    try {
      await it.run();
    } catch (err) {
      // Never fail silently: the menu is already gone, so say so out loud.
      console.error('Menu action failed', err);
      toast.error(`${it.label.replace(/…$/, '')} failed: ${err instanceof Error ? err.message : String(err)}`);
    }
  }

  function onKey(e: KeyboardEvent) {
    const list = enabledItems();
    const i = list.indexOf(document.activeElement as HTMLButtonElement);
    const focusAt = (n: number) => list[(n + list.length) % list.length]?.focus();
    switch (e.key) {
      case 'ArrowDown': focusAt(i + 1); break;
      case 'ArrowUp': focusAt(i < 0 ? list.length - 1 : i - 1); break;
      case 'Home': focusAt(0); break;
      case 'End': focusAt(list.length - 1); break;
      case 'ArrowLeft': if (sub) void back(); else return; break;
      case 'Escape': close(); break;
      case 'Tab': close(); return; // let focus move on
      default: return;
    }
    // Handled here: a modal or another Escape handler must not also act on it.
    e.preventDefault();
    e.stopPropagation();
  }

  function onWindowPointer(e: PointerEvent) {
    if (menuEl && e.target instanceof Node && !menuEl.contains(e.target)) close(false);
  }

  const px = (v: number) => `${Math.round(v)}px`;
</script>

<svelte:window onpointerdowncapture={onWindowPointer} onresize={() => close(false)} />

<div
  class="node-menu"
  role="menu"
  tabindex="-1"
  aria-label={sub ? sub.label : label}
  bind:this={menuEl}
  use:portal
  style:left={px(left)}
  style:top={px(top)}
  onkeydown={onKey}
  oncontextmenu={(e) => e.preventDefault()}
>
  {#if sub}
    <button type="button" role="menuitem" class="item" tabindex="-1" onclick={() => void back()}>
      <Icon icon="mdi:chevron-left" width="18" />
      Back
    </button>
    <div class="sep" role="separator"></div>
    <!-- What the choices change, named (Size of Kilo / Size of the 2 ticked): the menu's name says it too. -->
    {#if tickedNow}<p class="gone group-note" aria-hidden="true" data-sub-heading>{sub.label}</p>{/if}
    {#each sub.choices ?? [] as c (c.label)}
      <button type="button" role="menuitem" class="item" tabindex="-1" onclick={() => chooseSub(c)}>
        <span class="no-icon" aria-hidden="true"></span>
        {c.label}
      </button>
    {/each}
  {:else}
    {#if items.length === 0}
      <p class="gone" role="none">This tile or folder is no longer on this dashboard.</p>
    {/if}
    {#each sections as sec, si (si)}
      {#if sec.heading !== null}
        {#if si > 0}<div class="sep" role="separator"></div>{/if}
        <div role="group" aria-label={sec.heading} data-menu-section={si}>
          <p class="gone group-note" aria-hidden="true">{sec.heading}</p>
          {@render rows(sec.items, true)}
        </div>
      {:else}
        {@render rows(sec.items, false)}
      {/if}
    {/each}
  {/if}
</div>

{#snippet rows(list: Item[], headed: boolean)}
  {#each list as it, k (it.label)}
    {#if it.separatorBefore && !(headed && k === 0)}<div class="sep" role="separator"></div>{/if}
    <button
      type="button"
      role="menuitem"
      class="item"
      class:danger={it.danger}
      disabled={it.disabled}
      tabindex="-1"
      data-action={it.action?.id}
      aria-disabled={it.action?.disabledReason ? 'true' : undefined}
      aria-haspopup={it.action?.choices ? 'menu' : undefined}
      aria-keyshortcuts={it.action?.keys}
      title={it.action ? actionTitle(it.action) : undefined}
      onclick={() => choose(it)}
    >
      <Icon icon={it.icon} width="18" />
      {it.label}
      {#if it.action?.choices}<span class="more" aria-hidden="true">›</span>{/if}
    </button>
  {/each}
{/snippet}

<style>
  .node-menu {
    position: fixed;
    /* Above the page and the editor toolbar, below modals. */
    z-index: calc(var(--z-modal) - 10);
    min-width: 12rem;
    padding: 0.25rem;
    /* The one menu surface (the navbar switcher and Recently used's menu are the same). */
    background: var(--bg-secondary);
    color: var(--text-primary);
    border: 1px solid var(--border);
    border-radius: 0.5rem;
    box-shadow: 0 8px 24px var(--shadow);
  }
  .item {
    display: flex;
    align-items: center;
    gap: 0.6rem;
    width: 100%;
    padding: 0.5rem 0.75rem;
    border: none;
    border-radius: 0.375rem;
    background: transparent;
    color: inherit;
    font-size: var(--font-small);
    text-align: left;
    cursor: pointer;
  }
  .item:hover:not(:disabled):not([aria-disabled='true']),
  .item:focus-visible {
    background: var(--bg-tertiary);
    outline: none;
  }
  .item:focus-visible {
    box-shadow: inset 0 0 0 2px var(--accent-solid);
  }
  .item:disabled,
  .item[aria-disabled='true'] {
    /* The one disabled dimming (app.css --disabled-opacity) on its text and icon, not the item, so its
       focus ring stays at full strength; on the menu's own background. */
    opacity: 1;
    color: color-mix(in srgb, var(--text-primary) calc(var(--disabled-opacity) * 100%), var(--bg-primary));
    cursor: not-allowed;
  }
  .more {
    margin-left: auto;
    padding-left: 1rem;
  }
  .no-icon {
    display: inline-block;
    width: 18px;
  }
  .item.danger {
    color: var(--color-error-text);
  }
  /* Off wins over the danger colour: a Delete that can't be used is dimmed like every other off item. */
  .item.danger:disabled,
  .item.danger[aria-disabled='true'] {
    color: color-mix(in srgb, var(--text-primary) calc(var(--disabled-opacity) * 100%), var(--bg-primary));
  }
  .sep {
    height: 1px;
    margin: 0.25rem 0.5rem;
    background: var(--border);
  }
  .gone {
    margin: 0.5rem 0.75rem;
    color: var(--color-error-text);
    font-size: var(--font-small);
  }
  /* The item the menu is for, when it isn't selected (review R2): the focus ring's look (rulebook 59). */
  :global(.canvas-panel.editing [data-menu-for]) {
    outline: 2px solid var(--accent-solid);
    outline-offset: 2px;
  }
  /* The same line, as plain information: the heading of a section (the menu beside the ticks: what it acts on). */
  .gone.group-note {
    color: var(--text-secondary);
    max-width: 22rem;
  }
</style>
