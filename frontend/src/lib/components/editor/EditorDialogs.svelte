<script lang="ts">
  // Renders the editor's item menu and dialogs (mounted once by Dashboard in
  // edit mode). Every save here edits the session draft through
  // editorActions → editSession.apply; nothing is sent to the server.
  //
  // The tab dialog ({kind:'tab'}) is rendered by Dashboard, next to the tab
  // bar it edits; this component only closes it when its tab is gone.
  import EntryEditModal from '../admin/EntryEditModal.svelte';
  import { NOT_EDITING } from '$lib/editor/editWords';
  import FolderEditModal, { type FolderFields } from './FolderEditModal.svelte';
  import MoveCopyDialog from './MoveCopyDialog.svelte';
  import TabOrderDialog from '../admin/TabOrderDialog.svelte';
  import NodeContextMenu from './NodeContextMenu.svelte';
  import { canvasStacked, editorDialog, editorMenu, openDialog } from '$lib/editor/editorUi';
  import { fitReason, fitToContents } from '$lib/editor/resize';
  import {
    addNode, blankFolder, blankTile, contentSizeProblem, shapeProblem, duplicate, editFolder, editNode, findIn,
    sizeTarget, type TileSize
  } from '$lib/editor/editorActions';
  import { session } from '$lib/stores/editSession';
  import { deleteSelection } from '$lib/editor/selectionActions';
  import { toast } from '$lib/stores/toast';
  import type { Entry } from '$lib/types';
  import { contextForContainer, contextForNode } from '$lib/editor/statusChecks';
  import type { FolderNode, LayoutNode, TileNode } from '$lib/types/layout';

  interface Props {
    /** The active tab (for context only; targets come with each request). */
    tabId: string;
    /** Opens the one Dashboard dialog at its Settings, over the folder dialog. */
    onOpenDashboardSettings?: () => void;
  }
  let { tabId, onOpenDashboardSettings }: Props = $props();

  const dlg = $derived($editorDialog);
  const draft = $derived($session?.draft ?? null);
  const existing = $derived(
    dlg && (dlg.kind === 'tile' || dlg.kind === 'folder') && dlg.id && draft ? findIn(draft, dlg.id) : undefined
  );
  // A dialog for an item that has gone (undo, or a reload) closes, saying so.
  $effect(() => {
    if (dlg && (dlg.kind === 'tile' || dlg.kind === 'folder') && dlg.id && draft && !existing) {
      toast.error('That tile or folder is no longer on this dashboard, so its dialog was closed.');
      editorDialog.set(null);
    }
    // The tab dialog (rendered by Dashboard, which owns the tab bar): the same rule.
    if (dlg && dlg.kind === 'tab' && draft && !draft.tabs.some((t) => t.id === dlg.id)) {
      toast.error('That tab no longer exists, so its dialog was closed.');
      editorDialog.set(null);
    }
  });
  // Leaving edit mode (session ended) closes everything.
  $effect(() => {
    if (!$session) {
      editorDialog.set(null);
      editorMenu.set(null);
    }
  });

  const close = () => editorDialog.set(null);

  // The levels above the edited (or new) item, for the status-check row.
  const statusContext = $derived.by(() => {
    if (!dlg || !draft || (dlg.kind !== 'tile' && dlg.kind !== 'folder')) return undefined;
    return dlg.id ? contextForNode(draft, dlg.id) : contextForContainer(draft, dlg.to ?? { tabId });
  });

  // A fresh blank per opened "new" dialog.
  const newTile = $derived(dlg && dlg.kind === 'tile' && !dlg.id ? blankTile() : null);
  const newFolder = $derived(dlg && dlg.kind === 'folder' && !dlg.id ? blankFolder() : null);

  // Size = the space a tile takes on a tab: the trial run of a picked size against the
  // draft (a refusal is shown in the dialog). A new tile has no place yet: every Size fits.
  function checkSize(size: TileSize): string | null {
    if (!dlg || dlg.kind !== 'tile' || !draft) return NOT_EDITING;
    if (!dlg.id) return null;
    const t = sizeTarget(draft, dlg.id, size);
    return t.kind === 'invalid' ? t.reason : null;
  }

  function saveTile(edited: Entry, extra: { size?: TileSize } = {}) {
    if (!dlg || dlg.kind !== 'tile') return;
    if (dlg.id) {
      if (editNode(dlg.id, edited as Partial<LayoutNode>, extra)) close();
      return;
    }
    const node = { ...blankTile(), ...edited } as TileNode;
    if (addNode(node, dlg.to ?? { tabId }, dlg.cell)) close();
  }

  function saveFolder(fields: FolderFields) {
    if (!dlg || dlg.kind !== 'folder') return;
    if (dlg.id) {
      if (editFolder(dlg.id, fields)) close();
      return;
    }
    // A new folder: a picked background is set on it (null = removed = no key).
    const { background, stopsStatusChecks, folder: part, ...rest } = fields;
    const blank = blankFolder();
    const node = {
      ...blank, ...rest,
      folder: { ...blank.folder, ...part, ...(background ? { background } : {}), stopsStatusChecks: stopsStatusChecks === true }
    } as FolderNode;
    if (addNode(node, dlg.to ?? { tabId }, dlg.cell)) close();
  }

  async function remove(id: string) {
    // The dialog closes before focus moves to the item next to the deleted one (its trap restores focus on close).
    await deleteSelection([id], { onDeleted: close });
  }
</script>

{#if $editorMenu}
  {#key $editorMenu}
    <NodeContextMenu request={$editorMenu} onClose={() => editorMenu.set(null)} />
  {/key}
{/if}

{#if dlg?.kind === 'tile'}
  {#if dlg.id && existing && existing.kind !== 'folder'}
    {@const id = dlg.id}
    {#key id}
      <EntryEditModal
        entry={existing}
        {checkSize}
        onSave={saveTile}
        onCancel={close}
        onDelete={() => remove(id)}
        onDuplicate={() => {
          if (duplicate(id)) close();
        }}
        onMoveCopy={() => openDialog({ kind: 'movecopy', ids: [id] })}
        {statusContext}
      />
    {/key}
  {:else if !dlg.id && newTile}
    <EntryEditModal entry={newTile} {checkSize} onSave={saveTile} onCancel={close} {statusContext} />
  {/if}
{:else if dlg?.kind === 'folder'}
  {#if dlg.id && existing && existing.kind === 'folder'}
    {@const id = dlg.id}
    {#key id}
      <FolderEditModal
        folder={existing}
        onSave={saveFolder}
        onCancel={close}
        onDelete={() => remove(id)}
        onDuplicate={() => {
          if (duplicate(id)) close();
        }}
        onMoveCopy={() => openDialog({ kind: 'movecopy', ids: [id] })}
        {statusContext}
        dashboardId={$session?.dashboardId}
        {onOpenDashboardSettings}
        checkContentSize={(cs) => (draft ? contentSizeProblem(draft, id, cs) : NOT_EDITING)}
        checkShape={(sh, pos) => (draft ? shapeProblem(draft, id, sh, pos) : NOT_EDITING)}
        onFit={() => fitToContents([id])}
        fitOff={fitReason(draft, [id], $canvasStacked)}
      />
    {/key}
  {:else if !dlg.id && newFolder}
    <FolderEditModal folder={newFolder} isNew onSave={saveFolder} onCancel={close} {statusContext} dashboardId={$session?.dashboardId} {onOpenDashboardSettings} />
  {/if}
{:else if dlg?.kind === 'movecopy'}
  <MoveCopyDialog ids={dlg.ids} tabIds={dlg.tabIds} onClose={close} />
{:else if dlg?.kind === 'taborder' && $session}
  <TabOrderDialog dashboardId={$session.dashboardId} saveTo="draft" onClose={close} />
{/if}
