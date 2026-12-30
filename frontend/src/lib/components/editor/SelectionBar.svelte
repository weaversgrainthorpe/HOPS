<script lang="ts">
  import Icon from '@iconify/svelte';
  import { formatCount } from '#lib/utils/formatCount.ts';
  import { tick, untrack } from 'svelte';
  import { visibleView } from '#lib/utils/hoverCard.ts';
  import { refusedWhileBusy, session } from '#lib/stores/editSession.ts';
  import { clearSelection, clearTabSelection, liveSelection, liveTabSelection, selectionNotice, tabTicking, ticking } from '#lib/stores/nodeSelection.ts';
  import { selectionTargets, tabsTickedParts, tickedParts } from '#lib/editor/selection.ts';
  import {
    actionTitle, focusFirstItem, runSelectionAction, selectionActions, tabSelectionActions, type SelectionAction, type SelectionChoice
  } from '#lib/editor/selectionActions.ts';
  import { cancelCut, cutWhat, nodeClipboard } from '#lib/stores/nodeClipboard.ts';
  import { portal } from '#lib/utils/portal.ts';
  import { UNTICK_ALL } from '#lib/editor/editWords.ts';

  // The ticked row: the actions for the ticked items. It shows while multi-select is on ($ticking), as
  // the top row of the one floating editing bar at the bottom of the screen (EditToolbar draws it above
  // its usual row: Task 130, owner 2026-11-22), so the top of the dashboard stays clear. It is always ONE
  // row; the total at its start always shows (what follows it is cut with "…" past half the row; the tip
  // has it all), and when the buttons after it don't fit they scroll sideways (with a visible scrollbar
  // and an edge marker on the side that has more).

  /** The tab being viewed (Make a folder names the tab its folder lands on when it is another one). */
  let { tabId = null }: { tabId?: string | null } = $props();

  /**
   * After Cut (the ticks clear): with nothing ticked, the bar says where the cut items go and offers
   * Cancel (Escape) until they are pasted or the cut is cancelled. Ticking items again shows the
   * actions; the cut stays pending (its items stay dimmed).
   */
  const cutText = $derived.by(() => {
    const c = $nodeClipboard;
    if (!$session || c?.mode !== 'cut' || c.nodes.length === 0) return null;
    const one = c.nodes.length === 1;
    return `Cut ${cutWhat(c)} — right-click (or press and hold) where ${one ? 'it' : 'they'} should go and choose Paste, or press Ctrl+V on the tab`;
  });
  /**
   * The bar shows: items ticked (their actions), tabs ticked (the tabs' actions: Task 18; never both,
   * ticking one kind clears the other), or a cut waiting for its paste (the guidance).
   */
  const tabMode = $derived($tabTicking && !$ticking);
  const shown = $derived($ticking || tabMode || !!cutText);
  const cutMode = $derived(!$ticking && !tabMode && !!cutText);
  const tabCount = $derived($liveTabSelection.length);
  const tabCountParts = $derived(tabsTickedParts(tabCount));

  /** What the actions act on: an item inside a ticked folder goes with it (it is never ticked beside it). */
  const targets = $derived($session ? selectionTargets($session.draft, $liveSelection) : []);
  /**
   * The count: the total first, equal to the ticks you can see, then what they are ("3 ticked: 2 tiles and Services
   * (and the 2 tiles in it)"). The total always shows in full; what follows may be cut with … (said in full on hover).
   */
  const itemCountParts = $derived($session ? tickedParts($session.draft, $liveSelection) : { total: `${formatCount(targets.length)} ticked`, what: '' });
  const words = (c: { total: string; what: string }) => (c.what ? `${c.total}: ${c.what}` : c.total);
  const tabCountText = $derived(words(tabCountParts));
  const itemCountText = $derived(words(itemCountParts));
  const countParts = $derived(tabMode ? tabCountParts : itemCountParts);
  const countText = $derived(tabMode ? tabCountText : itemCountText);

  // One live region, always in the page (a region that appears already filled is not read out):
  // it says the count as the row opens and changes, and "All unticked" as it closes.
  let announce = $state('');
  let wasTicking = false;
  $effect(() => {
    const on = $ticking;
    const tabs = tabMode;
    const words = itemCountText;
    const cut = cutText;
    if (on) announce = words;
    else if (tabs) announce = tabCountText;
    else if (cut) announce = cut;
    else if (wasTicking) announce = 'All unticked';
    wasTicking = on || tabs;
  });
  // A note for what the count can't say (Select all ticked items that aren't drawn; ticks dropped because tabs and
  // items are ticked apart, or because a ticked folder now includes them): read out with the count.
  $effect(() => {
    const note = $selectionNotice;
    if (!note) return;
    untrack(() => {
      const said = /[.!?]$/.test(note) ? note : `${note}.`;
      announce = $ticking || tabMode ? `${countText}. ${said}` : said;
      selectionNotice.set(null);
    });
  });

  /**
   * Roving focus over the bar's own buttons, however many there are (later actions add more): one Tab
   * stop, Left/Right move (wrapping), Home/End jump to the ends. It starts on the first button each
   * time the bar opens, and follows buttons that appear, go or are disabled.
   */
  function roving(node: HTMLElement) {
    let current = 0;
    const list = () => Array.from(node.querySelectorAll<HTMLButtonElement>('button:not([disabled])'));
    const sync = () => {
      const l = list();
      if (current >= l.length) current = Math.max(0, l.length - 1);
      l.forEach((b, i) => (b.tabIndex = i === current ? 0 : -1));
    };
    const focusAt = (i: number) => {
      const l = list();
      if (l.length === 0) return;
      current = (i + l.length) % l.length;
      sync();
      l[current].focus();
      l[current].scrollIntoView?.({ block: 'nearest', inline: 'nearest' });
    };
    const onFocusIn = (e: FocusEvent) => {
      const i = list().indexOf(e.target as HTMLButtonElement);
      if (i >= 0 && i !== current) {
        current = i;
        sync();
      }
    };
    const onKey = (e: KeyboardEvent) => {
      const l = list();
      const i = l.indexOf(document.activeElement as HTMLButtonElement);
      if (i < 0) return;
      switch (e.key) {
        case 'ArrowRight': focusAt(i + 1); break;
        case 'ArrowLeft': focusAt(i - 1); break;
        case 'Home': focusAt(0); break;
        case 'End': focusAt(l.length - 1); break;
        default: return;
      }
      // Handled here: the editor's arrow-key shortcuts must not also move the selected items.
      e.preventDefault();
    };
    sync();
    const mo = new MutationObserver(sync);
    mo.observe(node, { childList: true, subtree: true, attributes: true, attributeFilter: ['disabled'] });
    node.addEventListener('focusin', onFocusIn);
    node.addEventListener('keydown', onKey);
    return {
      destroy() {
        mo.disconnect();
        node.removeEventListener('focusin', onFocusIn);
        node.removeEventListener('keydown', onKey);
      }
    };
  }

  /** Marks the side(s) that have more buttons scrolled out of view (on the strip round the scrolling row). */
  function overflowMarks(node: HTMLElement) {
    const wrap = node.parentElement;
    const update = () => {
      if (!wrap) return;
      const max = node.scrollWidth - node.clientWidth;
      wrap.classList.toggle('more-left', node.scrollLeft > 1);
      wrap.classList.toggle('more-right', max - node.scrollLeft > 1);
    };
    const ro = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(update);
    // A menu hangs from a button that the scroll just moved: it closes (focus stays where it is).
    const onScroll = () => {
      closeMenu(false);
      update();
    };
    ro?.observe(node);
    node.addEventListener('scroll', onScroll, { passive: true });
    update();
    return {
      destroy() {
        ro?.disconnect();
        node.removeEventListener('scroll', onScroll);
      }
    };
  }

  /** Untick all (or Esc in the row): the ticks clear and focus goes to the first item that was ticked. */
  function clear() {
    if (tabMode) {
      // Ticked tabs: focus goes back to the first one's tab in the strip.
      const first = $liveTabSelection[0];
      clearTabSelection();
      if (first) document.querySelector<HTMLElement>(`[data-tab-button="${CSS.escape(first)}"]`)?.focus();
      return;
    }
    const first = [...targets];
    clearSelection();
    void focusFirstItem(first);
  }

  /**
   * The bar's actions: the selection's one action list (selectionActions), the same as the item
   * menu's, in the same order with the same labels, icons and reasons. Paste goes beside the first
   * selected item (into it when it is a folder), as the menu's Paste does beside the item it is on.
   */
  const actions = $derived(
    tabMode
      ? (void $session, tabSelectionActions({ tabIds: $liveTabSelection }))
      : selectionActions({
        ids: targets,
        anchor: targets[0] ?? null,
        clipboard: $nodeClipboard,
        viewedTabId: tabId
      })
  );

  // ---- Size ▾ and Status checks ▾: a menu (role="menu") that opens upward from its button (the bar is at
  // the bottom of the screen). It is drawn on the page body (fixed), so the row's sideways scrolling never
  // clips it, and kept inside the window. No animation: it opens and closes at once, whatever the Animations
  // setting.
  type MenuId = SelectionAction['id'];
  const openAction = $derived(openMenuAction());
  function openMenuAction(): SelectionAction | undefined {
    return actions.find((a) => a.id === openMenu);
  }
  let openMenu = $state<MenuId | null>(null);
  let menuLeft = $state(0);
  let menuTop = $state(0);
  let menuEl = $state<HTMLElement | null>(null);
  const buttons: Partial<Record<MenuId, HTMLButtonElement>> = {};

  const menuItems = () => Array.from(menuEl?.querySelectorAll<HTMLButtonElement>('[role="menuitem"]') ?? []);

  let menuMaxHeight = $state<number | null>(null);

  /**
   * Open menu `id` above its button (below it only when it doesn't fit above and there is more room
   * below) and focus its first (or last) item. It is kept 8px inside the window on every side; one
   * taller than the room scrolls.
   */
  async function showMenu(id: MenuId, focus: 'first' | 'last' = 'first') {
    const btn = buttons[id];
    if (!btn) return;
    // Status checks: the toast after On says when they are off for the whole of HOPS: ask for it now.
    actions.find((a) => a.id === id)?.onOpen?.();
    const r = btn.getBoundingClientRect();
    menuLeft = r.left;
    menuTop = r.top - 4;
    menuMaxHeight = null;
    openMenu = id;
    await tick();
    if (!menuEl) return;
    const m = menuEl.getBoundingClientRect();
    // The page's width, not the window's: never under the scrollbar's room the page keeps (Task 191 review 2, finding 7).
    const vw = visibleView().width;
    const vh = window.innerHeight;
    if (vw && m.width) menuLeft = Math.max(8, Math.min(r.left, vw - m.width - 8));
    if (vh) {
      const below = vh - (r.bottom + 4) - 8;
      const above = r.top - 4 - 8;
      if (m.height <= above || above >= below) {
        const h = Math.min(m.height, Math.max(0, above));
        menuTop = r.top - 4 - h;
        menuMaxHeight = h;
      } else {
        menuTop = r.bottom + 4;
        menuMaxHeight = Math.max(0, below);
      }
    }
    const list = menuItems();
    list[focus === 'first' ? 0 : list.length - 1]?.focus();
  }

  /**
   * Close the open menu. `restore` puts focus back on its button; focus inside the menu always goes
   * back there (without scrolling), so it never falls to the page body.
   */
  function closeMenu(restore = true) {
    const id = openMenu;
    if (!id) return;
    const inMenu = !!menuEl && menuEl.contains(document.activeElement);
    openMenu = null;
    if (restore || inMenu) buttons[id]?.focus({ preventScroll: !restore });
  }

  /** The page (or anything but the menu) scrolled: the menu would float away from its button. */
  function onWindowScroll(e: Event) {
    if (!openMenu) return;
    if (e.target instanceof Node && menuEl?.contains(e.target)) return;
    closeMenu(false);
  }

  function toggleMenu(a: SelectionAction) {
    if (openMenu === a.id) closeMenu();
    else if (a.disabledReason) void runSelectionAction(a); // says why
    else if (!refusedWhileBusy()) void showMenu(a.id);
  }

  function onMenuButtonKey(e: KeyboardEvent, id: MenuId) {
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      e.stopPropagation();
      if (!refusedWhileBusy()) void showMenu(id, e.key === 'ArrowUp' ? 'last' : 'first');
    }
  }

  function onMenuKey(e: KeyboardEvent) {
    const list = menuItems();
    const i = list.indexOf(document.activeElement as HTMLButtonElement);
    const focusAt = (n: number) => list[(n + list.length) % list.length]?.focus();
    switch (e.key) {
      case 'ArrowDown': focusAt(i + 1); break;
      case 'ArrowUp': focusAt(i < 0 ? list.length - 1 : i - 1); break;
      case 'Home': focusAt(0); break;
      case 'End': focusAt(list.length - 1); break;
      case 'Escape': closeMenu(); break; // the menu only: the selection stays
      // Back on its button first, so Tab / Shift+Tab move on from the bar (the menu is at the end of the page).
      case 'Tab': closeMenu(true); return;
      default: return;
    }
    // Handled here: the editor's shortcuts (Escape clears the selection) must not also act on it.
    e.preventDefault();
    e.stopPropagation();
  }

  function choose(item: SelectionChoice) {
    const a = openAction;
    closeMenu();
    if (a) void runSelectionAction(a, item);
  }

  function onWindowPointer(e: PointerEvent) {
    if (!openMenu || !(e.target instanceof Node)) return;
    if (menuEl?.contains(e.target) || buttons[openMenu]?.contains(e.target)) return;
    closeMenu(false);
  }

  // The row closing (everything unticked, or Edit ended) closes its menu.
  $effect(() => {
    if (!$ticking && !tabMode) openMenu = null;
  });

  function onBarKey(e: KeyboardEvent) {
    if (e.key !== 'Escape') return;
    // Handled here (the editor's Escape would untick too, but leave focus on a button that is gone).
    e.preventDefault();
    if (cutMode) cancelCut();
    else clear();
  }
</script>

<svelte:window onpointerdowncapture={onWindowPointer} onresize={() => closeMenu(false)} onscrollcapture={onWindowScroll} />

<span class="sr-only" role="status" aria-live="polite">{announce}</span>

{#if shown}
  <!-- The ticked row, the top row of the floating editing bar. Focus is on its buttons (one Tab stop, roving),
       never on the toolbar itself. The count sits outside the part that scrolls, so its total always shows. -->
  <!-- svelte-ignore a11y_interactive_supports_focus -->
  <div class="selection-bar" role="toolbar" aria-label="Ticked items" use:roving onkeydown={onBarKey}>
    {#if !cutMode}
      <span class="count tally" data-ticked-count title={countText}><span class="tally-total">{countParts.total}{countParts.what ? ':' : ''}</span>{#if countParts.what}<span class="tally-what">&nbsp;{countParts.what}</span>{/if}</span>
    {/if}
    <div class="strip">
      <div class="row" use:overflowMarks>
        {#if cutMode}
        <span class="count cut-note" data-cut-note>{cutText}</span>
        <span class="spacer" aria-hidden="true"></span>
        <button type="button" class="sb" aria-keyshortcuts="Escape" tabindex="-1" title="Cancel the cut: the tiles and folders stay where they are (Esc)" onclick={() => cancelCut()}>
          <Icon icon="mdi:close" width="14" /> Cancel (Esc)
        </button>
        {:else}
        {#each actions as a (a.id)}
          {#if a.choices}
            <button
              type="button"
              class="sb"
              tabindex="-1"
              data-action={a.id}
              aria-haspopup="menu"
              aria-expanded={openMenu === a.id}
              aria-controls={openMenu === a.id ? 'selection-menu' : undefined}
              aria-disabled={a.disabledReason ? 'true' : undefined}
              title={actionTitle(a)}
              bind:this={buttons[a.id]}
              onclick={() => toggleMenu(a)}
              onkeydown={(e) => onMenuButtonKey(e, a.id)}
            >
              <Icon icon={a.icon} width="14" /> {a.label} <span aria-hidden="true">▾</span>
            </button>
          {:else}
            <button
              type="button"
              class="sb"
              class:danger={a.danger}
              tabindex="-1"
              data-action={a.id}
              aria-disabled={a.disabledReason ? 'true' : undefined}
              aria-keyshortcuts={a.keys}
              title={actionTitle(a)}
              onclick={() => void runSelectionAction(a)}
            >
              <Icon icon={a.icon} width="14" /> {a.label}
            </button>
          {/if}
        {/each}
        <span class="spacer" aria-hidden="true"></span>
        <button type="button" class="sb" aria-keyshortcuts="Escape" tabindex="-1" onclick={clear}>
          <Icon icon="mdi:close" width="14" /> {UNTICK_ALL} (Esc)
        </button>
        {/if}
      </div>
    </div>
  </div>
{/if}

{#if openMenu}
  <div
    id="selection-menu"
    class="selection-menu"
    role="menu"
    tabindex="-1"
    aria-label={openAction?.label ?? ''}
    bind:this={menuEl}
    use:portal
    style:left="{Math.round(menuLeft)}px"
    style:top="{Math.round(menuTop)}px"
    style:max-height={menuMaxHeight === null ? undefined : `${Math.round(menuMaxHeight)}px`}
    onkeydown={onMenuKey}
  >
    {#each openAction?.choices ?? [] as item (item.label)}
      <button type="button" role="menuitem" class="mi" tabindex="-1" onclick={() => choose(item)}>{item.label}</button>
    {/each}
  </div>
{/if}

<style>
  /* The ticked row: one row, --selection-bar-height tall, in the bar's own accent fill (the look the strip under
     the tabs had before Task 130). The count is at its start and never scrolls; the buttons after it scroll
     sideways when they don't fit (the strip clips them, the row scrolls). */
  :global(:root) {
    --selection-bar-height: 1.75rem;
  }
  .selection-bar {
    box-sizing: border-box;
    height: var(--selection-bar-height);
    display: flex;
    flex-wrap: nowrap;
    align-items: flex-start;
    min-width: 0;
    overflow: hidden;
    padding-left: 0.5rem;
    background: var(--accent-solid);
    color: var(--on-accent);
    border-radius: 0.375rem;
    font-size: var(--font-tiny);
    line-height: 1.2;
  }
  .selection-bar > .count {
    margin-top: 2px;
  }
  .strip {
    position: relative;
    flex: 1 1 auto;
    min-width: 0;
    height: 100%;
    overflow: hidden;
  }
  .row {
    box-sizing: border-box;
    height: 100%;
    display: flex;
    flex-wrap: nowrap;
    align-items: flex-start;
    gap: 0.4rem;
    /* 2px above the buttons; 6px below them for the thin scrollbar when the row scrolls. */
    padding: 2px 0.5rem 0 0.25rem;
    overflow-x: auto;
    overflow-y: hidden;
    scrollbar-color: auto; /* not the page's: its own, below (app.css body) */
  }
  /* A visible, thin scrollbar in the bar's own colours (it sits in the 6px under the buttons). */
  .row::-webkit-scrollbar {
    height: 4px;
  }
  .row::-webkit-scrollbar-track {
    background: transparent;
  }
  .row::-webkit-scrollbar-thumb {
    background: var(--on-accent);
    border-radius: 2px;
  }
  @supports not selector(::-webkit-scrollbar) {
    .row {
      scrollbar-width: thin;
      scrollbar-color: var(--on-accent) transparent;
    }
  }
  /* An edge marker on each side that has more buttons out of view. */
  .strip::before,
  .strip::after {
    position: absolute;
    top: 0;
    bottom: 0;
    width: 1rem;
    display: none;
    align-items: center;
    justify-content: center;
    background: var(--accent-solid);
    color: var(--on-accent);
    font-weight: 700;
    pointer-events: none;
    z-index: 1;
  }
  .strip::before {
    content: '‹';
    left: 0;
  }
  .strip::after {
    content: '›';
    right: 0;
  }
  .strip:global(.more-left)::before,
  .strip:global(.more-right)::after {
    display: flex;
  }
  .count {
    flex: none;
    height: 1.25rem;
    display: inline-flex;
    align-items: center;
    font-weight: 700;
    margin-right: 0.25rem;
    white-space: nowrap;
  }
  /* The ticked count: it may give way to the buttons at narrow widths, but only what follows the total (cut with …);
     the total ("3 ticked:") never shrinks. */
  .count.tally {
    flex: none;
    /* At most half the row, so the buttons keep room: past that, what follows the total is cut with …. */
    max-width: 50%;
  }
  .tally-total {
    flex: none;
  }
  .tally-what {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  /* After Cut: the guidance in place of the count (it scrolls sideways with the row when long). */
  .count.cut-note {
    font-weight: 600;
  }
  .spacer {
    flex: 1 1 0;
    min-width: 0;
  }
  .sb {
    flex: none;
    box-sizing: border-box;
    height: 1.25rem;
    display: inline-flex;
    align-items: center;
    gap: 0.25rem;
    padding: 0 0.55rem;
    /* T4 (owner try: "blue on the blue bar"): a solid page-coloured button with the page's text, on
       every preset >= 8:1 for its text and >= 4.5:1 against the bar (preset-contrast.spec.ts). */
    border: 1px solid var(--bg-primary);
    border-radius: 0.25rem;
    background: var(--bg-primary);
    color: var(--text-primary);
    font: inherit;
    white-space: nowrap;
    cursor: pointer;
  }
  .sb:hover:not([aria-disabled='true']) {
    background: var(--bg-secondary);
    border-color: var(--bg-secondary);
  }
  /* Off (Paste with nothing to paste): still focusable, so its reason (title) can be read and said. */
  .sb[aria-disabled='true'] {
    /* The one disabled dimming (--disabled-opacity, per preset: theme.ts disabledOpacity keeps it >= 3:1
       here) on the bar's own fill — the grey fill would fall below 3:1 on the coloured bar. The fill and the
       text are dimmed, not the button, so its focus ring stays at full strength. */
    background: color-mix(in srgb, var(--bg-primary) calc(var(--disabled-opacity) * 100%), var(--accent-solid));
    border-color: color-mix(in srgb, var(--bg-primary) calc(var(--disabled-opacity) * 100%), var(--accent-solid));
    color: color-mix(in srgb, var(--text-primary) calc(var(--disabled-opacity) * 100%), var(--accent-solid));
    opacity: 1;
    cursor: not-allowed;
  }
  .sb:focus-visible {
    outline: 2px solid var(--text-primary);
    outline-offset: -3px;
  }
  /* Delete: white on the solid danger fill (>= 4.5:1, theme.test.ts), with an --on-accent edge
     (>= 4.5:1 on --accent-solid, theme.test.ts), so it stands apart from the bar on every preset,
     the red-pink "rose" one included. */
  .sb.danger {
    background: var(--danger-solid);
    border-color: var(--on-accent);
    color: white;
  }
  .sb.danger:hover {
    background: var(--danger-solid-hover);
    border-color: var(--on-accent);
  }
  .sb.danger:focus-visible {
    outline-color: white;
  }
  /* Off (Delete with every tab ticked): the same dimming as every other off button on the bar. It comes
     after the danger fill and wins over it, and the hover changes nothing (the owner's second try:
     the red fill outranked the off rule, so it looked clickable). */
  .sb.danger[aria-disabled='true'],
  .sb.danger[aria-disabled='true']:hover {
    background: color-mix(in srgb, var(--bg-primary) calc(var(--disabled-opacity) * 100%), var(--accent-solid));
    border-color: color-mix(in srgb, var(--bg-primary) calc(var(--disabled-opacity) * 100%), var(--accent-solid));
    color: color-mix(in srgb, var(--text-primary) calc(var(--disabled-opacity) * 100%), var(--accent-solid));
    opacity: 1;
    cursor: not-allowed;
  }
  /* While an item is dragged or resized the whole editing bar (EditToolbar) lets the pointer through and is
     dimmed, this row with it. */
  /* Size ▾ / Status checks ▾ menus: on the page body, fixed above their button, over the bar. */
  .selection-menu {
    position: fixed;
    z-index: calc(var(--z-modal) - 10);
    box-sizing: border-box;
    min-width: 8rem;
    max-width: calc(100% - 16px); /* 100% of a fixed box: the page, without the scrollbar's room */
    overflow-y: auto;
    padding: 0.25rem;
    background: var(--bg-primary);
    color: var(--text-primary);
    border: 1px solid var(--border);
    border-radius: 0.5rem;
    box-shadow: 0 8px 24px var(--shadow);
  }
  .mi {
    display: flex;
    align-items: center;
    width: 100%;
    min-height: 2rem;
    padding: 0.35rem 0.75rem;
    border: none;
    border-radius: 0.375rem;
    background: transparent;
    color: inherit;
    font-size: var(--font-small);
    text-align: left;
    white-space: nowrap;
    cursor: pointer;
  }
  .mi:hover,
  .mi:focus-visible {
    background: var(--bg-tertiary);
    outline: none;
  }
  .mi:focus-visible {
    /* --accent-solid: --accent can be a gradient, which a box-shadow can't use. */
    box-shadow: inset 0 0 0 2px var(--accent-solid);
  }
  /* Touch screens: 24px buttons for a finger, still inside the same 28px row (2px above, 2px below
     for a thinner scrollbar). */
  @media (pointer: coarse) {
    .sb,
    .count {
      height: 1.5rem;
    }
    .row::-webkit-scrollbar {
      height: 2px;
    }
  }
</style>
