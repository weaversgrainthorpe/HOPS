<script lang="ts" module>
  import { errorReasonInline } from '#lib/utils/errors.ts';
  import type { TileItem } from '#lib/types/layout.ts';
  /** What a row action changed, so the report updates the row (or drops it) without being run again. */
  export type RowChange =
    | { kind: 'deleted'; id: string }
    | { kind: 'edited'; id: string; before: TileItem; after: TileItem }
    /** The tile wasn't where the row says (deleted or moved elsewhere since the report was made). */
    | { kind: 'gone'; id: string }
    /** A save met a dashboard changed elsewhere; the dashboards have been reloaded. */
    | { kind: 'conflict'; id: string };
</script>

<script lang="ts">
  // The one set of row actions every Settings › Dashboards report offers on a tile, in one order:
  // Locate, Edit…, Open address (when the row has one), Delete. A report's own extras (Merge, Watch
  // these, Delete for the ticked tiles) come after, in its own toolbar. Edit… opens the tile dialog and Delete asks first, naming the tile and where it is;
  // both save straight to the tile's dashboard through the revision-checked save the Duplicates merge
  // uses (reportActions). Every failure is said on the row (and a lease refusal also with Take over
  // editing, from fetchAPI); success is a toast, and the report updates the row through `onchanged`.
  import EntryEditModal from './EntryEditModal.svelte';
  import ActionButton from '#lib/components/shared/ActionButton.svelte';
  import { showOnDashboard } from '#lib/utils/showIt.ts';
  import { toast } from '#lib/stores/toast.ts';
  import { tileProblem, sizeTarget, type TileSize } from '#lib/editor/editorActions.ts';
  import { contextForNode } from '#lib/editor/statusChecks.ts';
  import {
    storedTile, goneText, deleteReportTiles, saveReportTileEdit, openReportAddress, rebaseEdit, EDIT_CONFLICT_CLOSED,
    type ReportTile
  } from '#lib/editor/reportActions.ts';

  import type { TreeDashboard, TreeItem } from '#lib/types/layout.ts';

  interface Props {
    tile: ReportTile;
    /** The row's address (Open address is shown only when there is one). */
    address?: string;
    /**
     * Why nothing can be done to this tile (it was deleted after the report was made): Locate, Edit…
     * and Delete then say it on the row instead of acting.
     */
    gone?: string;
    /**
     * After an Edit… save or a Delete, when the tile turned out to be gone, or after a conflict (the
     * dashboards were reloaded): the report updates its rows. Awaited before the row says that the
     * list was brought up to date, so that is true when it is said.
     */
    onchanged?: (c: RowChange) => void | Promise<void>;
    /**
     * False: no Delete, on the row or in the Edit… dialog (Settings › Icons lists the tiles that use an
     * icon with Locate and Edit… only; deleting tiles belongs to the reports).
     */
    deletable?: boolean;
    /**
     * Which place the buttons are for, in their screen-reader names ("Locate Plex", "Edit Plex"), where a
     * list repeats them (Settings › Icons). Without it they are plain "Locate" and "Edit…".
     */
    label?: string;
    /** Small buttons (a detail row: the places that use an icon or a background, UsageGroup). */
    small?: boolean;
  }
  let { tile, address, gone = '', onchanged, deletable = true, label, small = false }: Props = $props();

  /** What the last action had to say (a refusal or failure), shown on the row. */
  let note = $state('');
  let deleting = $state(false);
  /**
   * The open Edit… dialog: the tile as it was (`before`), the dashboard (and revision) it was read
   * from, what the dialog starts with (`entry`: `before`, or after a conflict the user's changes on top
   * of the tile as it is now) and `round` (a new round redraws the dialog from `entry`).
   */
  let editing = $state<{ before: TileItem; dashboard: TreeDashboard; entry: TileItem; round: number } | null>(null);
  let saving = $state(false);
  let saveError = $state('');

  /**
   * Say `msg` on the row, and in a toast unless `lease`: another browser's edit lease is already
   * shown by fetchAPI in its own toast, with Take over editing (one message, not two).
   */
  function say(msg: string, lease = false) {
    note = msg;
    if (!lease) toast.error(msg);
  }

  /**
   * Bring the report up to date; '' when it is, else what to say instead (the list could not be read
   * again, so nothing may claim that it was — the row says this rather than a "brought up to date" message).
   */
  async function refresh(c: RowChange): Promise<string> {
    try {
      await onchanged?.(c);
      return '';
    } catch (e) {
      const msg = `The list couldn't be brought up to date: ${errorReasonInline(e)}. Reload the page (press F5) before trying again.`;
      toast.error(msg);
      return msg;
    }
  }

  /** The tile as stored now, or (gone) the reason said on the row once the report has caught up. */
  async function present(): Promise<ReturnType<typeof storedTile>> {
    if (gone) {
      say(gone);
      return undefined;
    }
    const s = storedTile(tile);
    if (!s) {
      const why = goneText(tile);
      const failed = await refresh({ kind: 'gone', id: tile.id });
      note = failed || why;
      if (!failed) toast.error(why);
    }
    return s;
  }

  function locate() {
    note = '';
    if (gone) return say(gone);
    showOnDashboard({ kind: 'tile', ...tile });
  }

  async function edit() {
    note = '';
    const s = await present();
    if (!s) return;
    saveError = '';
    editing = { before: s.tile, dashboard: s.dashboard, entry: s.tile, round: (editing?.round ?? 0) + 1 };
  }

  function checkSize(size: TileSize): string | null {
    if (!editing) return 'That tile is no longer open for editing.';
    const t = sizeTarget(editing.dashboard, tile.id, size);
    return t.kind === 'invalid' ? t.reason : null;
  }

  async function saveEdit(edited: TileItem, extraFields: { size?: TileSize }) {
    if (!editing || saving) return;
    saveError = '';
    const why = tileProblem({ ...editing.entry, ...(edited as Partial<TileItem>) });
    if (why) {
      saveError = why;
      return;
    }
    saving = true;
    try {
      const was = editing;
      const r = await saveReportTileEdit(tile, was.before, was.dashboard.revision, edited as Partial<TreeItem>, extraFields);
      if (r.ok) {
        editing = null;
        toast.success(r.message);
        // Saved, but the list couldn't be read again: said on the row too, not only in a toast.
        const failed = await refresh({ kind: 'edited', id: tile.id, before: r.before, after: r.after });
        if (failed) note = failed;
        return;
      }
      if (!r.conflict) {
        saveError = r.message; // a lease refusal is also in fetchAPI's toast, with Take over editing
        return;
      }
      // Changed elsewhere (the dashboards are reloaded by now): carry on from the tile as it is now,
      // with the user's changes on top, when that is clean; else close and say to start again.
      const failed = await refresh({ kind: 'conflict', id: tile.id });
      if (failed) {
        editing = null;
        note = failed;
        return;
      }
      const rb = r.reloadError ? null : rebaseEdit(tile, was.before, edited as unknown as Record<string, unknown>, extraFields);
      if (rb) {
        editing = { ...rb, round: was.round + 1 };
        saveError = 'Not saved: someone else changed this dashboard meanwhile. The dialog now shows the tile as it is there, with your changes on top. Check it, then click Save again.';
        return;
      }
      editing = null;
      say(r.reloadError ? r.message : EDIT_CONFLICT_CLOSED);
    } finally {
      saving = false;
    }
  }

  async function remove() {
    note = '';
    if (deleting) return;
    if (!(await present())) return;
    deleting = true;
    try {
      const r = await deleteReportTiles([tile]);
      if (r.ok) {
        editing = null;
        toast.success(r.message);
        const failed = await refresh({ kind: 'deleted', id: tile.id });
        if (failed) note = failed;
        return;
      }
      if (r.cancelled) return;
      if (r.conflict || r.goneIds.length) {
        editing = null;
        const failed = await refresh({ kind: r.conflict ? 'conflict' : 'gone', id: tile.id });
        if (failed) {
          note = failed;
          return;
        }
      }
      // In the dialog when Delete came from there, else on the row.
      if (editing) saveError = r.message;
      else say(r.message, r.leaseRefused);
    } finally {
      deleting = false;
    }
  }

  function openAddress() {
    note = '';
    const why = address ? openReportAddress(address) : 'This tile has no address to open.';
    if (why) say(why);
  }
</script>

<div class="row-actions" data-row-actions>
  <div class="btns">
    <ActionButton action="locate" {small} onclick={locate} ariaLabel={label ? `Locate ${label}` : undefined} />
    <ActionButton action="edit" {small} onclick={edit} data-row-edit ariaLabel={label ? `Edit ${label}` : undefined} />
    {#if address}<ActionButton action="open" {small} onclick={openAddress} />{/if}
    {#if deletable}<ActionButton action="delete" {small} busy={deleting} onclick={remove} data-row-delete />{/if}
  </div>
  {#if note}<p class="error" role="alert" data-row-note>{note}</p>{/if}
</div>

{#if editing}
  {#key editing.round}
    <EntryEditModal
      entry={editing.entry as unknown as TileItem}
      outsideEditor
      {checkSize}
      {saveError}
      busy={saving ? 'save' : deleting ? 'delete' : undefined}
      statusContext={contextForNode(editing.dashboard, tile.id)}
      onSave={(e, x) => void saveEdit(e, x)}
      onCancel={() => (editing = null)}
      onDelete={deletable ? () => void remove() : undefined}
    />
  {/key}
{/if}

<style>
  .row-actions {
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
    align-items: flex-end;
    min-width: 0;
  }
  .btns {
    display: flex;
    gap: 0.5rem;
    align-items: flex-start;
    flex-wrap: wrap;
    justify-content: flex-end;
  }
  .error {
    margin: 0;
    color: var(--color-error-text);
    font-size: var(--font-small);
    max-width: 32rem;
    overflow-wrap: anywhere;
  }
</style>
