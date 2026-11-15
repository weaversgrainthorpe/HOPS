<script lang="ts" module>
  import type { TileNode } from '$lib/types/layout';
  /** What a row action changed, so the report updates the row (or drops it) without being run again. */
  export type RowChange =
    | { kind: 'deleted'; id: string }
    | { kind: 'edited'; id: string; before: TileNode; after: TileNode }
    /** The tile wasn't where the row says (deleted or moved elsewhere since the report was made). */
    | { kind: 'gone'; id: string };
</script>

<script lang="ts">
  // The one set of row actions every Settings › Dashboards report offers on a tile, in one order:
  // Locate, Edit…, Open address (when the row has one), Delete; then the report's own extras
  // (`extra`). Edit… opens the tile dialog and Delete asks first, naming the tile and where it is;
  // both save straight to the tile's dashboard through the revision-checked save the Duplicates merge
  // uses (reportActions). Every failure is said on the row (and a lease refusal also with Take over
  // editing, from fetchAPI); success is a toast, and the report updates the row through `onchanged`.
  import type { Snippet } from 'svelte';
  import EntryEditModal from './EntryEditModal.svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import { showOnDashboard } from '$lib/utils/showIt';
  import { toast } from '$lib/stores/toast';
  import { tileProblem, sizeTarget, type TileSize } from '$lib/editor/editorActions';
  import { contextForNode } from '$lib/editor/statusChecks';
  import {
    storedTile, goneText, deleteReportTiles, saveReportTileEdit, openReportAddress, type ReportTile
  } from '$lib/editor/reportActions';
  import type { Entry } from '$lib/types';
  import type { LayoutDashboard, LayoutNode } from '$lib/types/layout';

  interface Props {
    tile: ReportTile;
    /** The row's address (Open address is shown only when there is one). */
    address?: string;
    /**
     * Why nothing can be done to this tile (it was deleted after the report was made): Locate, Edit…
     * and Delete then say it on the row instead of acting.
     */
    gone?: string;
    /** After an Edit… save or a Delete, or when the tile turned out to be gone. */
    onchanged?: (c: RowChange) => void;
    /** The report's own actions, after the common ones. */
    extra?: Snippet;
  }
  let { tile, address, gone = '', onchanged, extra }: Props = $props();

  /** What the last action had to say (a refusal or failure), shown on the row. */
  let note = $state('');
  let deleting = $state(false);
  /** The open Edit… dialog: the tile as it was, and the revision its dashboard was at. */
  let editing = $state<{ before: TileNode; dashboard: LayoutDashboard } | null>(null);
  let saving = $state(false);
  let saveError = $state('');

  function say(msg: string) {
    note = msg;
    toast.error(msg);
  }

  /** The tile as stored now, or (gone) the reason said on the row. */
  function present(): ReturnType<typeof storedTile> {
    if (gone) {
      say(gone);
      return undefined;
    }
    const s = storedTile(tile);
    if (!s) {
      say(goneText(tile));
      onchanged?.({ kind: 'gone', id: tile.id });
    }
    return s;
  }

  function locate() {
    note = '';
    if (gone) return say(gone);
    showOnDashboard({ kind: 'tile', ...tile });
  }

  function edit() {
    note = '';
    const s = present();
    if (!s) return;
    saveError = '';
    editing = { before: s.tile, dashboard: s.dashboard };
  }

  function checkSize(size: TileSize): string | null {
    if (!editing) return 'That tile is no longer open for editing.';
    const t = sizeTarget(editing.dashboard, tile.id, size);
    return t.kind === 'invalid' ? t.reason : null;
  }

  async function saveEdit(edited: Entry, extraFields: { size?: TileSize }) {
    if (!editing || saving) return;
    saveError = '';
    const why = tileProblem({ ...editing.before, ...(edited as Partial<TileNode>) });
    if (why) {
      saveError = why;
      return;
    }
    saving = true;
    try {
      const r = await saveReportTileEdit(tile, editing.before, editing.dashboard.revision, edited as Partial<LayoutNode>, extraFields);
      if (!r.ok) {
        saveError = r.message;
        return;
      }
      editing = null;
      toast.success(`Saved "${r.after.name || '(no name)'}".`);
      onchanged?.({ kind: 'edited', id: tile.id, before: r.before, after: r.after });
    } finally {
      saving = false;
    }
  }

  async function remove() {
    note = '';
    if (deleting) return;
    if (!present()) return;
    deleting = true;
    try {
      const r = await deleteReportTiles([tile]);
      if (r.ok) {
        editing = null;
        toast.success(r.message);
        onchanged?.({ kind: 'deleted', id: tile.id });
      } else if (!r.cancelled) {
        // In the dialog when Delete came from there, else on the row.
        if (editing) saveError = r.message;
        else say(r.message);
      }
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
    <button type="button" class="btn-secondary" onclick={locate}>Locate</button>
    <button type="button" class="btn-secondary" onclick={edit} data-row-edit>Edit…</button>
    {#if address}<button type="button" class="btn-secondary" onclick={openAddress}>Open address</button>{/if}
    <ActionButton action="delete" busy={deleting} onclick={remove} data-row-delete />
    {@render extra?.()}
  </div>
  {#if note}<p class="error" role="alert" data-row-note>{note}</p>{/if}
</div>

{#if editing}
  {#key tile.id}
    <EntryEditModal
      entry={editing.before as unknown as Entry}
      outsideEditor
      {checkSize}
      {saveError}
      statusContext={contextForNode(editing.dashboard, tile.id)}
      onSave={(e, x) => void saveEdit(e, x)}
      onCancel={() => (editing = null)}
      onDelete={() => void remove()}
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
    color: var(--color-error, #ef4444);
    font-size: 0.85rem;
    max-width: 32rem;
    overflow-wrap: anywhere;
  }
</style>
