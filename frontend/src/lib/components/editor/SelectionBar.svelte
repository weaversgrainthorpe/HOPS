<script lang="ts">
  import Icon from '@iconify/svelte';
  import { onDestroy } from 'svelte';
  import { session } from '$lib/stores/editSession';
  import { clearSelection, liveSelection, ticking } from '$lib/stores/nodeSelection';
  import { selectionTargets } from '$lib/editor/selection';
  import { deleteSelection, focusFirstItem, makeFolderFromSelection } from '$lib/editor/selectionActions';
  import { toast } from '$lib/stores/toast';

  // The bar of actions for the ticked items. It shows while multi-select is on ($ticking) and sits
  // over the top of the canvas, inside the canvas's own top padding: it takes no layout space and
  // covers nothing of the first row. It is always ONE row; when its buttons don't fit it scrolls
  // sideways (with a visible scrollbar and an edge marker on the side that has more).

  /** The tab being viewed (Make a folder names the tab its folder lands on when it is another one). */
  let { tabId = null }: { tabId?: string | null } = $props();

  /** What the actions act on: an item inside a ticked folder goes with it and counts once. */
  const targets = $derived($session ? selectionTargets($session.draft, $liveSelection) : []);

  // One live region, always in the page (a region that appears already filled is not read out):
  // it says the count as the bar opens and changes, and "Selection cleared" as it closes.
  let announce = $state('');
  let wasTicking = false;
  $effect(() => {
    const on = $ticking;
    const n = targets.length;
    if (on) announce = `${n} selected`;
    else if (wasTicking) announce = 'Selection cleared';
    wasTicking = on;
  });

  // Keyboard focus never sits under the bar: while it shows, scrolling a focused item into view
  // keeps it below the navbar and the bar.
  $effect(() => {
    const root = document.documentElement;
    if ($ticking) root.style.setProperty('scroll-padding-top', 'calc(var(--navbar-height, 0px) + var(--selection-bar-reach))');
    else root.style.removeProperty('scroll-padding-top');
  });
  onDestroy(() => {
    if (typeof document !== 'undefined') document.documentElement.style.removeProperty('scroll-padding-top');
  });

  /**
   * Roving focus over the bar's own buttons, however many there are (later actions add more): one Tab
   * stop, Left/Right move (wrapping), Home/End jump to the ends. It starts on the first button each
   * time the bar opens, and follows buttons that appear, go or are disabled.
   */
  function roving(node: HTMLElement) {
    let current = 0;
    const list = () => Array.from(node.querySelectorAll<HTMLButtonElement>(':scope > button:not([disabled])'));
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

  /** Marks the side(s) that have more buttons scrolled out of view. */
  function overflowMarks(node: HTMLElement) {
    const wrap = node.parentElement;
    const update = () => {
      if (!wrap) return;
      const max = node.scrollWidth - node.clientWidth;
      wrap.classList.toggle('more-left', node.scrollLeft > 1);
      wrap.classList.toggle('more-right', max - node.scrollLeft > 1);
    };
    const ro = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(update);
    ro?.observe(node);
    node.addEventListener('scroll', update, { passive: true });
    update();
    return {
      destroy() {
        ro?.disconnect();
        node.removeEventListener('scroll', update);
      }
    };
  }

  async function run(label: string, action: () => unknown) {
    try {
      await action();
    } catch (err) {
      // Never fail silently.
      console.error(`${label} failed`, err);
      toast.error(`${label} failed: ${err instanceof Error ? err.message : String(err)}`);
    }
  }

  /** Clear (or Esc in the bar): the selection ends and focus goes to the first item that was ticked. */
  function clear() {
    const first = [...targets];
    clearSelection();
    void focusFirstItem(first);
  }

  /** Make a folder: the bar closes (the selection clears) and focus goes to the new folder. */
  function makeFolder() {
    const id = makeFolderFromSelection(targets, tabId ? { viewedTabId: tabId } : {});
    if (id) void focusFirstItem([id]);
  }

  function onBarKey(e: KeyboardEvent) {
    if (e.key !== 'Escape') return;
    // Handled here (the editor's Escape would clear too, but leave focus on a button that is gone).
    e.preventDefault();
    clear();
  }
</script>

<span class="sr-only" role="status" aria-live="polite">{announce}</span>

{#if $ticking}
  <!-- A zero-height sticky anchor: the bar hangs from it inside the canvas's top padding. -->
  <div class="selection-anchor">
    <div class="selection-bar">
      <!-- Focus is on its buttons (one Tab stop, roving), never on the toolbar itself. -->
      <!-- svelte-ignore a11y_interactive_supports_focus -->
      <div class="row" role="toolbar" aria-label="Selection" use:roving use:overflowMarks onkeydown={onBarKey}>
        <span class="count">{targets.length} selected</span>
        <button type="button" class="sb danger" tabindex="-1" onclick={() => run('Delete', () => deleteSelection(targets))}>
          <Icon icon="mdi:trash-can-outline" width="14" /> Delete
        </button>
        <button type="button" class="sb" tabindex="-1" onclick={() => run('Make a folder', makeFolder)}>
          <Icon icon="mdi:folder-plus-outline" width="14" /> Make a folder
        </button>
        <span class="spacer" aria-hidden="true"></span>
        <button type="button" class="sb" aria-keyshortcuts="Escape" tabindex="-1" onclick={clear}>
          <Icon icon="mdi:close" width="14" /> Clear (Esc)
        </button>
      </div>
    </div>
  </div>
{/if}

<style>
  /* The contract with the canvas (SelectionBar.test.ts checks it): the bar starts --selection-bar-top
     into the canvas and is --selection-bar-height tall, all inside the canvas's 2rem top padding
     (.canvas-panel in Dashboard.svelte), so it covers nothing of the first row: no tick box, edit
     handle or tab-shape folder's tab. */
  :global(:root) {
    --selection-bar-top: 0.25rem;
    --selection-bar-height: 1.75rem;
    /* How far below the navbar the bar reaches (keyboard focus is kept clear of it). */
    --selection-bar-reach: 2.25rem;
  }
  .selection-anchor {
    /* Sticks just below the navbar while the page scrolls; zero height, so it reserves no room. */
    position: sticky;
    top: var(--navbar-height, 0px);
    height: 0;
    flex: none;
    /* Over the canvas and its items, under the navbar's menus. */
    z-index: calc(var(--z-navbar) - 1);
  }
  .selection-bar {
    position: absolute;
    top: var(--selection-bar-top);
    left: 1rem;
    right: 1rem;
    box-sizing: border-box;
    height: var(--selection-bar-height);
    overflow: hidden;
    background: var(--accent-solid);
    color: var(--on-accent);
    border-radius: 0.375rem;
    box-shadow: 0 2px 10px var(--shadow, rgba(0, 0, 0, 0.35));
    font-size: 0.8125rem;
    line-height: 1.2;
  }
  .row {
    box-sizing: border-box;
    height: 100%;
    display: flex;
    flex-wrap: nowrap;
    align-items: flex-start;
    gap: 0.4rem;
    /* 2px above the buttons; 6px below them for the thin scrollbar when the row scrolls. */
    padding: 2px 0.5rem 0;
    overflow-x: auto;
    overflow-y: hidden;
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
  .selection-bar::before,
  .selection-bar::after {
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
  .selection-bar::before {
    content: '‹';
    left: 0;
  }
  .selection-bar::after {
    content: '›';
    right: 0;
  }
  .selection-bar:global(.more-left)::before,
  .selection-bar:global(.more-right)::after {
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
    border: 1px solid color-mix(in srgb, var(--on-accent) 45%, transparent);
    border-radius: 0.25rem;
    background: color-mix(in srgb, var(--on-accent) 14%, transparent);
    color: var(--on-accent);
    font: inherit;
    white-space: nowrap;
    cursor: pointer;
  }
  .sb:hover {
    background: color-mix(in srgb, var(--on-accent) 26%, transparent);
  }
  .sb:focus-visible {
    outline: 2px solid var(--on-accent);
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
  }
  .sb.danger:focus-visible {
    outline-color: white;
  }
  /* While an item is dragged or resized the bar lets the pointer through (a cell under it still
     takes the drop: the drag engine hit-tests with elementFromPoint). */
  :global(body.hops-dragging) .selection-bar,
  :global(body.hops-resizing) .selection-bar {
    pointer-events: none;
    opacity: 0.4;
  }
  /* Phones: closer to the edges; still one row (it scrolls sideways), never wrapped. */
  @media (max-width: 768px) {
    .selection-bar {
      left: 0.5rem;
      right: 0.5rem;
    }
  }
</style>
