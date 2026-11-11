<script lang="ts">
  import Icon from '@iconify/svelte';
  import { session } from '$lib/stores/editSession';
  import { clearSelection, liveSelection, ticking } from '$lib/stores/nodeSelection';
  import { selectionTargets } from '$lib/editor/selection';
  import { deleteSelection } from '$lib/editor/selectionActions';
  import { toast } from '$lib/stores/toast';

  // The bar of actions for the ticked items. It shows while multi-select is on ($ticking) and sits
  // over the top of the canvas: it takes no layout space, so no tile moves when it appears.

  /** What the actions act on: an item inside a ticked folder goes with it and counts once. */
  const targets = $derived($session ? selectionTargets($session.draft, $liveSelection) : []);

  let barEl = $state<HTMLElement | null>(null);
  /** The button Tab lands on (roving focus): the last one an arrow key or click moved to. */
  let current = $state(0);

  function buttons(): HTMLButtonElement[] {
    return barEl ? Array.from(barEl.querySelectorAll<HTMLButtonElement>('button:not([disabled])')) : [];
  }

  function focusAt(i: number) {
    const list = buttons();
    if (list.length === 0) return;
    current = (i + list.length) % list.length;
    list[current].focus();
  }

  function onKey(e: KeyboardEvent) {
    const list = buttons();
    const i = list.indexOf(document.activeElement as HTMLButtonElement);
    if (i < 0) return;
    switch (e.key) {
      case 'ArrowRight': focusAt(i + 1); break;
      case 'ArrowLeft': focusAt(i - 1); break;
      case 'Home': focusAt(0); break;
      case 'End': focusAt(list.length - 1); break;
      default: return;
    }
    // Handled here: the editor's arrow-key shortcuts must not also move the selected items.
    e.preventDefault();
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

</script>

{#if $ticking}
  <!-- A zero-height sticky anchor: the bar hangs from it over the canvas, below the navbar. -->
  <div class="selection-anchor">
    <div class="selection-bar" role="toolbar" aria-label="Selection" tabindex="-1" bind:this={barEl} onkeydown={onKey}>
      <span class="count" aria-live="polite">{targets.length} selected</span>
      <button
        type="button"
        class="sb danger"
        tabindex={current === 0 ? 0 : -1}
        onfocus={() => (current = 0)}
        onclick={() => run('Delete', () => deleteSelection(targets))}
      >
        <Icon icon="mdi:trash-can-outline" width="16" /> Delete
      </button>
      <span class="spacer" aria-hidden="true"></span>
      <button
        type="button"
        class="sb"
        aria-keyshortcuts="Escape"
        tabindex={current === 1 ? 0 : -1}
        onfocus={() => (current = 1)}
        onclick={() => clearSelection()}
      >
        <Icon icon="mdi:close" width="16" /> Clear (Esc)
      </button>
    </div>
  </div>
{/if}

<style>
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
    top: 0.5rem;
    left: 1rem;
    right: 1rem;
    box-sizing: border-box;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.4rem 0.5rem;
    padding: 0.45rem 0.75rem;
    background: var(--accent-solid);
    color: var(--on-accent);
    border-radius: 0.5rem;
    box-shadow: 0 4px 16px var(--shadow, rgba(0, 0, 0, 0.35));
    font-size: 0.875rem;
  }
  .count {
    font-weight: 700;
    margin-right: 0.35rem;
    white-space: nowrap;
  }
  .spacer {
    flex: 1 1 0;
  }
  .sb {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    padding: 0.3rem 0.7rem;
    border: 1px solid color-mix(in srgb, var(--on-accent) 45%, transparent);
    border-radius: 0.375rem;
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
    outline-offset: 2px;
  }
  .sb.danger {
    background: var(--danger-solid);
    border-color: var(--danger-solid);
    color: white; /* --danger-solid is the fill for white text (app.css) */
  }
  .sb.danger:hover {
    background: var(--danger-solid-hover);
  }
  /* While an item is dragged or resized the bar lets the pointer through (a cell under it still
     takes the drop: the drag engine hit-tests with elementFromPoint). */
  :global(body.hops-dragging) .selection-bar,
  :global(body.hops-resizing) .selection-bar {
    pointer-events: none;
    opacity: 0.4;
  }
  /* Phones: closer to the edges; the buttons wrap onto a second row rather than overflow. */
  @media (max-width: 768px) {
    .selection-bar {
      left: 0.5rem;
      right: 0.5rem;
    }
    .spacer {
      display: none;
    }
  }
</style>
