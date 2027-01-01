<script lang="ts">
  // "Recently used": this browser's most-used tiles on this dashboard, above the tabs (it spans
  // every tab, so it never belongs to one). Kept only in this browser (recentTiles.ts). A slim
  // single-line strip of chips (icon, name, status) about as tall as the tab bar (48px: the
  // chips are 40px, the phone tap target). Each chip is the ordinary tile's Entry in chip form, so
  // Home/Away, open mode and the recorder are the grid's own. A tile that no longer exists is left
  // out; empty, the row hides. While editing it stays at the same size and place (so nothing
  // below jumps) but dimmed and inert (no clicks, no tab stops, no drag or selection); it is never
  // part of the layout.
  import Icon from '@iconify/svelte';
  import Entry from './Entry.svelte';
  import type { TileItem as EntryT } from '#lib/types/index.ts';
  import type { TreeDashboard } from '#lib/types/layout.ts';
  import { liveTiles, loadRecent, rankRecent, recentVersion, setRecentOn } from '#lib/utils/recentTiles.ts';
  import { theme } from '#lib/stores/theme.ts';
  import { hiddenRecentText } from '#lib/utils/recentTiles.ts';
  import { toast } from '#lib/stores/toast.ts';
  import { askClearRecent } from '#lib/stores/clearRecent.ts';
  import { menuKeydown } from '#lib/utils/menuKeys.ts';
  import { tick } from 'svelte';

  let { dashboard, editing = false }: { dashboard: TreeDashboard; editing?: boolean } = $props();

  // Re-ranked only when the history or the dashboard changes, never on an unrelated render.
  const shown = $derived.by(() => {
    void $recentVersion;
    const live = liveTiles(dashboard);
    return rankRecent(loadRecent(dashboard.id), Date.now(), (id) => live.has(id)).map(
      (id) => live.get(id) as unknown as EntryT
    );
  });

  let menuOpen = $state(false);
  let menuBtn = $state<HTMLButtonElement | null>(null);
  let menuEl = $state<HTMLElement | null>(null);

  function closeMenu(refocus = false) {
    menuOpen = false;
    if (refocus) menuBtn?.focus();
  }
  // As the Manage menu of Settings › HOPS helpers: opening it goes to its first item, the arrows move, Escape closes it
  // wherever the focus is, and so does tabbing out of it.
  function toggleMenu() {
    menuOpen = !menuOpen;
    if (menuOpen) void tick().then(() => menuEl?.querySelector<HTMLElement>('[role="menuitem"]')?.focus());
  }
  function onWindowKey(e: KeyboardEvent) {
    if (e.key !== 'Escape' || !menuOpen) return;
    e.preventDefault();
    closeMenu(true);
  }
  /** Only when the focus moves to a real element outside it: a click gives none in Safari (onWindowDown closes it). */
  function onFocusOut(e: FocusEvent) {
    const to = e.relatedTarget as Node | null;
    if (menuOpen && to && !(e.currentTarget as HTMLElement).contains(to)) closeMenu();
  }
  function onWindowDown(e: PointerEvent) {
    if (!menuOpen) return;
    const t = e.target as Node | null;
    if (t && (menuEl?.contains(t) || menuBtn?.contains(t))) return;
    closeMenu();
  }

  /** Hide recently used: says how to get it back, naming the theme button as it looks now. */
  function hideRow() {
    setRecentOn(false);
    closeMenu();
    toast.success(hiddenRecentText($theme));
  }
</script>

<svelte:window onpointerdown={onWindowDown} onkeydown={onWindowKey} />

{#if shown.length > 0}
  <section
    class="recent-row"
    class:editing
    aria-label="Recently used"
    data-recent-row
    data-recent-editing={editing ? '' : undefined}
    inert={editing}
  >
    <h2 class="recent-title">Recently used</h2>
    <ul class="recent-tiles">
      {#each shown as tile (tile.id)}
        <li class="recent-cell" data-recent-id={tile.id}>
          <Entry entry={tile} chip />
        </li>
      {/each}
    </ul>
    <div class="recent-menu-wrap" onfocusout={onFocusOut}>
      <button
        type="button"
        class="recent-menu-btn"
        bind:this={menuBtn}
        aria-label="Recently used options"
        title="Recently used options"
        aria-haspopup="menu"
        aria-expanded={menuOpen}
        onclick={toggleMenu}
      >
        <Icon icon="mdi:dots-horizontal" width="20" height="20" />
      </button>
      {#if menuOpen && !editing}
        <div class="recent-menu" role="menu" tabindex="-1" aria-label="Recently used options" bind:this={menuEl} onkeydown={menuKeydown}>
          <button type="button" role="menuitem" onclick={() => { closeMenu(true); void askClearRecent(); }}>
            <Icon icon="mdi:history" width="18" height="18" /> Clear history
          </button>
          <button type="button" role="menuitem" onclick={hideRow}>
            <Icon icon="mdi:eye-off-outline" width="18" height="18" /> Hide recently used
          </button>
        </div>
      {/if}
    </div>
    {#if editing}
      <span class="recent-note" data-recent-note>Recently used — not part of the layout</span>
    {/if}
  </section>
{/if}

<style>
  /* One line, 48px (the tab bar's height): 40px chips (the phone tap target) + 3px padding + 1px
     border. Same box in view and edit mode, so entering edit mode moves nothing. */
  .recent-row {
    position: relative;
    display: flex;
    align-items: center;
    gap: 0.5rem;
    box-sizing: border-box;
    height: 48px;
    margin: 0.5rem 2rem 0;
    padding: 0 0.5rem 0 0.75rem;
    border-radius: 0.75rem;
    background: color-mix(in srgb, var(--bg-primary) 70%, transparent);
    border: 1px solid var(--border);
    min-width: 0;
  }
  .recent-row.editing {
    pointer-events: none;
    user-select: none;
  }
  /* Its parts are faded, not the row: the note that says why stays at full strength. */
  .recent-row.editing :is(.recent-title, .recent-tiles, .recent-menu-wrap) {
    opacity: 0.45;
  }
  .recent-title {
    flex: 0 0 auto;
    margin: 0;
    font-size: var(--font-tiny);
    font-weight: 600;
    color: var(--text-secondary);
    letter-spacing: 0.02em;
    white-space: nowrap;
  }
  .recent-note {
    position: absolute;
    right: 3rem;
    top: 50%;
    transform: translateY(-50%);
    padding: 0.125rem 0.5rem;
    border-radius: 0.375rem;
    background: var(--bg-secondary);
    border: 1px solid var(--border);
    color: var(--text-primary);
    font-size: var(--font-tiny);
    white-space: nowrap;
    pointer-events: none;
  }
  .recent-menu-wrap {
    position: relative;
    flex: 0 0 auto;
  }
  /* Drawn like the chips beside it (Entry .recent-chip: the panel colour, its border, 40px), with the
     main text colour, so it reads over any dashboard background picture and in every theme preset. */
  .recent-menu-btn {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    box-sizing: border-box;
    width: 40px;
    height: 40px;
    padding: 0;
    border-radius: 0.5rem;
    border: 1px solid var(--border);
    background: var(--bg-secondary);
    color: var(--text-primary);
    cursor: pointer;
  }
  .recent-menu-btn :global(svg) {
    flex: none;
  }
  .recent-menu-btn:hover,
  .recent-menu-btn:focus-visible {
    background: var(--bg-tertiary);
  }
  .recent-menu-btn:focus-visible {
    outline: 2px solid var(--ring-over);
    outline-offset: 2px;
    box-shadow: 0 0 0 4px var(--ring-under);
  }
  .recent-menu {
    position: absolute;
    right: 0;
    top: calc(100% + 0.25rem);
    z-index: var(--z-dropdown);
    min-width: 12rem;
    padding: 0.25rem;
    border-radius: 0.5rem;
    border: 1px solid var(--border);
    background: var(--bg-secondary);
    box-shadow: 0 8px 24px var(--shadow);
  }
  .recent-menu button {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    width: 100%;
    min-height: 40px;
    padding: 0.5rem 0.75rem;
    border: none;
    border-radius: 0.375rem;
    background: transparent;
    color: var(--text-primary);
    font-size: var(--font-small);
    text-align: left;
    cursor: pointer;
  }
  .recent-menu button:hover,
  .recent-menu button:focus-visible {
    background: var(--bg-tertiary);
  }
  /* The chips scroll sideways inside the strip (never wrap, never widen the page). 4px of room round them, taken back
     by the margin so nothing moves, keeps a chip's focus ring whole, also when the keyboard scrolls to it. */
  .recent-tiles {
    flex: 1 1 0;
    min-width: 0;
    list-style: none;
    margin: -4px;
    padding: 4px;
    scroll-padding: 4px;
    display: flex;
    flex-wrap: nowrap;
    align-items: center;
    gap: 0.4rem;
    overflow-x: auto;
    overflow-y: hidden;
    scrollbar-width: none;
    -webkit-overflow-scrolling: touch;
  }
  .recent-tiles::-webkit-scrollbar {
    display: none;
  }
  .recent-cell {
    flex: 0 0 auto;
    min-width: 0;
  }
  @media (max-width: 480px) {
    .recent-row {
      margin: 0.5rem 1rem 0;
    }
  }
</style>
