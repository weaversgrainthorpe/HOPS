<script lang="ts" module>
  /** Delete for the ticked rows (the parent's: it asks, deletes, and says what happened). */
  export interface TickedDelete {
    /** The button's words for n ticked rows ("Delete", "Delete 3 dashboards"). */
    label: (n: number) => string;
    /** Why these rows can't be deleted ('' = they can): the button is then off, with this as its reason. */
    offReason: (ids: string[]) => string;
    /**
     * Asks and deletes; true when they were deleted (the ticks then clear). `hidden`: how many of
     * `ids` the find box hides (the question says so). `sending()`: call it once the request goes
     * (after the question), so the button shows it is working.
     */
    run: (ids: string[], info: { hidden: number; sending: () => void }) => Promise<boolean>;
  }
</script>

<script lang="ts">
  // THE order list (the Tab order dialog, and the Settings › Dashboards list itself):
  // numbered rows with a drag handle, a tick box and the reorder buttons; tick several to move them
  // together (to the top, the bottom or a typed position); Sort by name; a find box; Undo, Discard
  // and one Save. The working order is the parent's (`order`, against the stored `saved`), and
  // nothing is written until Save, which is the parent's (`onSave`). On a page, an unsaved order
  // joins the editor's leave guard, so leaving the page asks first (not in a dialog: pageGuard). A parent can draw a row's own content
  // (`main`) and add its own buttons after the reorder ones (`actions`), and give the ticked rows a
  // Delete (`deleting`: Settings › Dashboards, Task 129).
  import SearchField from '$lib/components/shared/SearchField.svelte';
  import { formatCount } from '$lib/utils/formatCount';
  import { tick, onDestroy, type Snippet } from 'svelte';
  import { afterNavigate } from '$app/navigation';
  import Icon from '@iconify/svelte';
  import { pageUnsaved, setPageSave } from '$lib/stores/editSession';
  import { moveBlock, sortByName, sameOrder } from '$lib/editor/tabOrder';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import Button from '$lib/components/shared/Button.svelte';
  import AmountField from '$lib/components/shared/AmountField.svelte';
  import TickAll from '$lib/components/shared/TickAll.svelte';
  import { amountProblem } from '$lib/settings/units';
  import ReorderButtons, { type ReorderMove } from '$lib/components/shared/ReorderButtons.svelte';
  import { toast } from '$lib/stores/toast';

  interface Props {
    /** The working order (ids). */
    order: string[];
    /** The order stored on the server; Discard returns to it. */
    saved: string[];
    /** Each id's name (an id with none shows itself). */
    names: Map<string, string>;
    /** What a row is: 'tab' or 'dashboard' (Tab name…, 3 tabs moved…). */
    noun: string;
    /** The data attribute each row carries, with its id (data-tab-row, data-dashboard-row). */
    rowAttr: string;
    busy: boolean;
    /** Why the last Save did not go through (shown under the list); Discard clears it. */
    problem: string;
    /** Saves `order` (the parent sets `saved` when it went through). */
    onSave: () => Promise<void>;
    /** A row's content in place of its name (given the row's id). */
    main?: Snippet<[string]>;
    /** More buttons on a row, after the reorder buttons (given the row's id). */
    actions?: Snippet<[string]>;
    /** A class on every row (the parent styles it with :global). */
    rowClass?: string;
    /** The list scrolls in its own box (a long list of short rows); false: it flows with the page. */
    scroll?: boolean;
    /** False: nothing to order (one row, nothing unsaved): the rows only, without the order controls. */
    ordering?: boolean;
    /** Delete for the ticked rows: shown in the bar while rows are ticked. */
    deleting?: TickedDelete;
    /**
     * True (a page): an unsaved order joins the leave guard, and the leave prompt's Save is this
     * list's Save. False (a dialog, which is closed rather than navigated away from: Tab order): it
     * never touches the page's guard, so the page's own unsaved state and Save stay as they are.
     */
    pageGuard?: boolean;
  }

  let {
    order = $bindable(), saved = $bindable(), names, noun, rowAttr, busy, problem = $bindable(), onSave,
    main, actions, rowClass = '', scroll = true, ordering = true, deleting, pageGuard = true
  }: Props = $props();

  const nouns = $derived(`${noun}s`);
  const Nouns = $derived(nouns.charAt(0).toUpperCase() + nouns.slice(1));

  let history = $state<string[][]>([]);
  let ticked = $state(new Set<string>());
  let filter = $state('');
  let positionText = $state('1');

  /** After a Save or a merge onto the latest version: no Undo across it, and ticks only on rows still listed (none after a Save). */
  export function settle(keepTicks: boolean) {
    history = [];
    ticked = keepTicks ? new Set([...ticked].filter((id) => order.includes(id))) : new Set();
  }

  /**
   * The parent changed the set of rows (a row deleted, or a new one added), with or without an
   * unsaved order: Undo never brings a deleted row back nor drops a new one, and ticks stay only on
   * rows still listed. `all` is the new working order. A new row goes at the end of each earlier
   * arrangement, or right after the row `after` names for it (a duplicate after its original).
   */
  export function follow(all: string[], after: ReadonlyMap<string, string> = new Map()) {
    const have = new Set(all);
    history = history.map((h) => {
      const next = h.filter((id) => have.has(id));
      const known = new Set(next);
      for (const id of all) {
        if (known.has(id)) continue;
        const anchor = after.get(id);
        const at = anchor !== undefined ? next.indexOf(anchor) : -1;
        if (at >= 0) next.splice(at + 1, 0, id);
        else next.push(id);
        known.add(id);
      }
      return next;
    });
    ticked = new Set([...ticked].filter((id) => have.has(id)));
  }

  /** Make the row `id` visible: clear Find when it hides that row. True when the row is listed. */
  export function showRow(id: string): boolean {
    if (!order.includes(id)) return false;
    if (filter && !shown.some((r) => r.id === id)) filter = '';
    return true;
  }

  const nameOf = (id: string) => names.get(id) ?? id;
  const dirty = $derived(!sameOrder(order, saved));
  const shown = $derived.by(() => {
    const f = filter.trim().toLowerCase();
    return order
      .map((id, i) => ({ id, pos: i + 1, name: nameOf(id) }))
      .filter((r) => !f || r.name.toLowerCase().includes(f));
  });

  function commit(next: string[]) {
    history = [...history, order];
    order = next;
  }
  function moveIds(ids: Set<string>, to: number) {
    commit(moveBlock(order, ids, to));
    announce(ids);
  }
  /** Moves one row by a button, then puts keyboard focus back on the same control. */
  async function moveRow(id: string, to: number, control: string) {
    moveIds(new Set([id]), to);
    await tick();
    document.querySelector<HTMLElement>(`[${rowAttr}="${CSS.escape(id)}"] [data-ctl="${control}"]:not(:disabled)`)?.focus();
  }
  /** A row's reorder buttons: where the row goes, and which control keeps focus afterwards. */
  function moveBy(r: { id: string; pos: number }, m: ReorderMove) {
    if (m === 'up') return moveRow(r.id, r.pos - 2, 'up');
    if (m === 'down') return moveRow(r.id, r.pos, 'down');
    // From the top or bottom the row can only go the other way next, so focus that button.
    if (m === 'top') return moveRow(r.id, 0, 'down');
    return moveRow(r.id, order.length, 'up');
  }
  function toggle(id: string, on: boolean) {
    const next = new Set(ticked);
    if (on) next.add(id);
    else next.delete(id);
    ticked = next;
  }
  function moveTicked(to: number) {
    if (!ticked.size) return;
    moveIds(new Set(ticked), to);
  }
  // The ticked block fits from position 1 to the last one that leaves room for it; anything else is refused
  // with the range (never clamped).
  const lastPosition = $derived(Math.max(1, order.length - ticked.size + 1));
  const positionProblem = $derived(amountProblem(positionText, { min: 1, max: lastPosition }));
  function moveToPosition() {
    if (positionProblem || !ticked.size) return;
    moveTicked(Number(positionText) - 1);
  }
  // Tick all: the rows shown (a search may hide some; their ticks stay).
  const allShownTicked = $derived(shown.length > 0 && shown.every((r) => ticked.has(r.id)));
  const someShownTicked = $derived(shown.some((r) => ticked.has(r.id)));
  const hiddenTicked = $derived([...ticked].filter((id) => !shown.some((r) => r.id === id)).length);
  function tickShown(on: boolean) {
    const next = new Set(ticked);
    for (const r of shown) {
      if (on) next.add(r.id);
      else next.delete(r.id);
    }
    ticked = next;
  }
  // ---- Delete the ticked rows (the parent's `deleting`) ----
  /** The ticked rows, in list order (rows hidden by Find included, as for the moves). */
  const tickedIds = $derived(order.filter((id) => ticked.has(id)));
  const deleteOff = $derived(deleting && tickedIds.length ? deleting.offReason(tickedIds) : '');
  let deletingNow = $state(false);
  /** The delete request is on its way (the button shows Deleting…; not while the question is open). */
  let sendingNow = $state(false);
  /**
   * Off: says why (never a silent no-op), as the ticked row's Delete does. The rule is
   * checked again at the click (it may have changed since the ticks did).
   */
  async function deleteTicked() {
    if (!deleting || deletingNow || !tickedIds.length) return;
    const ids = tickedIds;
    const why = deleting.offReason(ids);
    if (why) {
      toast.info(why);
      return;
    }
    deletingNow = true;
    let done = false;
    try {
      const shownIds = new Set(shown.map((r) => r.id));
      done = await deleting.run(ids, { hidden: ids.filter((id) => !shownIds.has(id)).length, sending: () => (sendingNow = true) });
    } finally {
      deletingNow = false;
      sendingNow = false;
    }
    if (!done) return;
    ticked = new Set();
    // The button went with the ticks: keyboard focus goes to the first row's tick box.
    await tick();
    listEl?.querySelector<HTMLElement>('input[type="checkbox"]')?.focus();
  }

  function sortAz() {
    commit(sortByName(order.map((id) => ({ id, name: nameOf(id) }))));
    say(`${Nouns} sorted by name.`);
  }
  function undo() {
    if (!history.length) return;
    order = history[history.length - 1];
    history = history.slice(0, -1);
    say('Last change undone.');
  }
  function discard() {
    order = saved;
    history = [];
    problem = '';
    say('Changes discarded. The saved order is back.');
  }

  // An unsaved arrangement joins the editor's leave guard (the layout's beforeNavigate and
  // beforeunload handlers), so a user with both this page and an edit session unsaved is asked once.
  // Not in a dialog (pageGuard false): it is fixed when the list is made.
  // svelte-ignore state_referenced_locally
  const guarded = pageGuard;
  $effect(() => {
    if (guarded) pageUnsaved.set(dirty);
  });
  // The leave prompt's Save is this page's Save: it goes on only when the order was saved (a refusal
  // or failure stays here, shown on the page as always).
  const disposePageSave = guarded
    ? setPageSave(async () => {
        await onSave();
        return !dirty;
      })
    : () => {};
  onDestroy(() => {
    if (!guarded) return;
    pageUnsaved.set(false);
    disposePageSave(); // only if it is still this page's (the next page may have registered its own)
  });
  // Leaving clears the flag, and a navigation that keeps this page open (same page, another query)
  // leaves the arrangement here still unsaved: guard it again.
  if (guarded) afterNavigate(() => pageUnsaved.set(dirty));

  /** What a screen reader hears. Only a change of text is read out, so a repeat differs by a space. */
  let announcement = $state('');
  function say(text: string) {
    announcement = announcement === text ? `${text} ` : text;
  }
  /** After a move: where the row(s) went. */
  function announce(ids: Set<string>) {
    const total = order.length;
    const first = order.findIndex((x) => ids.has(x)) + 1;
    say(ids.size === 1
      ? `${nameOf([...ids][0])} moved to position ${formatCount(first)} of ${formatCount(total)}.`
      : `${formatCount(ids.size)} ${nouns} moved to position ${formatCount(first)} of ${formatCount(total)}.`);
  }

  // Drag and drop. Dragging a ticked row moves every ticked row.
  let dragId = $state<string | null>(null);
  let overId = $state<string | null>(null);
  /** True while the dragged block starts above the row it is over, so it will land after that row. */
  const overAfter = $derived.by(() => {
    if (!dragId || !overId) return false;
    const ids = ticked.has(dragId) ? ticked : new Set([dragId]);
    return order.findIndex((x) => ids.has(x)) < order.indexOf(overId);
  });
  let listEl: HTMLElement | undefined = $state();
  function dragOver(e: DragEvent, id: string) {
    if (!dragId) return;
    e.preventDefault();
    overId = id;
    if (listEl) {
      const r = listEl.getBoundingClientRect();
      if (e.clientY < r.top + 40) listEl.scrollTop -= 20;
      else if (e.clientY > r.bottom - 40) listEl.scrollTop += 20;
    }
  }
  function drop(e: DragEvent, id: string) {
    if (!dragId) return;
    e.preventDefault();
    const ids = ticked.has(dragId) ? new Set(ticked) : new Set([dragId]);
    dragId = overId = null;
    if (ids.has(id)) return;
    const rest = order.filter((x) => !ids.has(x));
    const at = rest.indexOf(id);
    // Dropped on a row further down than the dragged one: land after it (otherwise before it).
    const movingDown = order.findIndex((x) => ids.has(x)) < order.indexOf(id);
    moveIds(ids, at + (movingDown ? 1 : 0));
  }
</script>

<div class="order-list">
  <div class="sr-only" aria-live="polite" data-testid="{noun}-order-announce">{announcement}</div>
  {#if ordering}
  <div class="bar">
    <SearchField class="find" bind:value={filter} placeholder="{noun[0].toUpperCase() + noun.slice(1)} name…" found={shown.length} total={order.length} />
    <TickAll checked={allShownTicked} some={someShownTicked} filtered={shown.length < order.length} disabled={!shown.length} onchange={tickShown} />
    <span class="muted">{formatCount(ticked.size)} ticked{hiddenTicked ? ` (${formatCount(hiddenTicked)} hidden by the search)` : ''}</span>
    <Button variant="secondary" disabled={!ticked.size} onclick={() => moveTicked(0)}>Move ticked to top</Button>
    <Button variant="secondary" disabled={!ticked.size} onclick={() => moveTicked(order.length)}>Move ticked to bottom</Button>
    <label class="pos" for="{noun}-order-position">Move ticked to position</label>
    <AmountField
      id="{noun}-order-position"
      width="5rem"
      bind:value={positionText}
      disabled={!ticked.size}
      error={ticked.size && positionProblem ? positionProblem : null}
    />
    <Button variant="secondary" disabled={!ticked.size || !!positionProblem} onclick={moveToPosition}>Move</Button>
    <Button variant="secondary" onclick={sortAz}>Sort by name</Button>
    {#if deleting && tickedIds.length}
      <!-- Off with a reason (aria-disabled, still focusable), as the ticked row's Delete with every tab ticked. -->
      <ActionButton
        action="delete"
        label={deleting.label(tickedIds.length)}
        busy={sendingNow}
        aria-disabled={deleteOff ? 'true' : undefined}
        aria-describedby={deleteOff ? `${noun}-delete-off` : undefined}
        title={deleteOff || undefined}
        data-delete-ticked
        onclick={() => void deleteTicked()}
      />
      {#if deleteOff}<span class="sr-only" id="{noun}-delete-off">{deleteOff}</span>{/if}
    {/if}
  </div>
  {/if}

  <ul class="list" class:scroll bind:this={listEl}>
    {#each shown as r (r.id)}
      <li
        class="row {rowClass}"
        class:sel={ticked.has(r.id)}
        class:over={overId === r.id && dragId !== r.id && !overAfter}
        class:over-after={overId === r.id && dragId !== r.id && overAfter}
        {...{ [rowAttr]: r.id }}
        ondragstart={(e) => { dragId = r.id; if (e.dataTransfer) { e.dataTransfer.effectAllowed = 'move'; e.dataTransfer.setData('text/plain', r.id); } }}
        ondragover={(e) => dragOver(e, r.id)}
        ondragleave={() => { if (overId === r.id) overId = null; }}
        ondrop={(e) => drop(e, r.id)}
        ondragend={() => { dragId = overId = null; }}
      >
        <!-- Pointer-only: the move buttons are the keyboard path, so the handle is no tab stop. -->
        {#if ordering}
          <!-- Only the handle starts a drag, so a row's text can be selected and its links dragged as links. -->
          <span class="grip" aria-hidden="true" title="Drag" draggable="true"><Icon icon="mdi:drag" width="20" /></span>
          <input type="checkbox" aria-label={r.name} checked={ticked.has(r.id)} onchange={(e) => toggle(r.id, e.currentTarget.checked)} />
          <span class="num">{formatCount(r.pos)}</span>
        {/if}
        {#if main}
          <div class="name main">{@render main(r.id)}</div>
        {:else}
          <span class="name">{r.name}</span>
        {/if}
        <span class="acts">
          {#if ordering}
            <ReorderButtons name={r.name} first={r.pos === 1} last={r.pos === order.length} onMove={(m) => moveBy(r, m)} />
          {/if}
          {@render actions?.(r.id)}
        </span>
      </li>
    {/each}
  </ul>

  {#if problem}<p class="field-error" role="alert" data-order-problem {...{ [`data-${noun}-order-problem`]: '' }}>{problem}</p>{/if}

  {#if ordering}
  <div class="foot">
    <span class="status" role="status" class:unsaved={dirty}>{dirty ? 'Unsaved changes' : 'No changes'}</span>
    <ActionButton action="undo" disabled={!history.length || busy} onclick={undo} />
    <ActionButton action="discard" disabled={!dirty || busy} onclick={discard} />
    <ActionButton action="save" disabled={!dirty} {busy} onclick={() => void onSave()} />
  </div>
  {/if}
</div>

<style>
  p { margin: 0.4rem 0; line-height: 1.45; }
  .muted { color: var(--text-secondary); font-size: var(--font-small); }
  .bar { display: flex; flex-wrap: wrap; gap: 0.5rem; align-items: center; margin: 0.75rem 0; }
  .bar :global(.find) { min-width: 12rem; }
  .pos { display: inline-flex; align-items: center; gap: 0.4rem; }
  /* The position's problem goes on its own line under the bar. */
  .bar :global(.field-error) { order: 10; flex-basis: 100%; margin: 0; }
  .list { list-style: none; margin: 0; padding: 0; border: 1px solid var(--border); border-radius: 0.5rem; }
  .list.scroll { max-height: 60vh; overflow: auto; }
  .row { display: flex; align-items: center; gap: 0.6rem; padding: 0.35rem 0.6rem; border-bottom: 1px solid var(--border); }
  .row.sel { background: color-mix(in srgb, var(--accent-solid) 14%, transparent); }
  .row.over { box-shadow: inset 0 3px 0 var(--accent-solid); }
  .row.over-after { box-shadow: inset 0 -3px 0 var(--accent-solid); }
  .grip { cursor: grab; background: none; border: none; color: var(--text-secondary); padding: 0.1rem; display: inline-flex; }
  .num { min-width: 2.2rem; text-align: right; color: var(--text-secondary); font-variant-numeric: tabular-nums; }
  .name { flex: 1; min-width: 0; overflow-wrap: anywhere; }
  .acts { display: inline-flex; flex-wrap: wrap; gap: 0.5rem; max-width: 100%; }
  .foot { display: flex; flex-wrap: wrap; gap: 0.5rem; align-items: center; justify-content: flex-end; margin-top: 0.75rem; }
  .status { margin-right: auto; color: var(--text-secondary); font-size: var(--font-small); }
  .status.unsaved { color: var(--color-warning-text); font-weight: 600; }
</style>
