<script lang="ts" module>
  /** The picture to delete: what the question names, and where its uses are looked up. */
  export interface DeletablePicture {
    id: string;
    name?: string;
    url: string;
  }
</script>

<script lang="ts">
  import { errorReason } from '$lib/utils/errors';
  /**
   * THE background picture delete, shared by Settings › Backgrounds and the background picker in the
   * dashboard, tab and folder dialogs (as IconManageDialogs is for icons), so deleting a picture asks
   * the same question wherever it is done:
   *   - not used anywhere: one confirm, `Delete "Name"?`;
   *   - in use: lists every place (with Locate), says what they show afterwards, "Delete anyway";
   *   - where it is used couldn't be read: the confirm says so and why; the server then checks and
   *     refuses a picture in use, and the in-use question opens with its places (as for icons).
   * Where it is used is read again when a delete starts, so the question is never from an old list.
   * The in-use question is the shared InUseDeleteDialog, the same one icons use.
   * The caller starts it with `remove(picture)` (bind:this). Every failure is shown: in the open
   * dialog, or as an error toast when no dialog is open.
   */
  import InUseDeleteDialog from '$lib/components/admin/InUseDeleteDialog.svelte';
  import { toast } from '$lib/stores/toast';
  import { confirm } from '$lib/stores/confirmModal';
  import { BackgroundInUseError, deleteBackground, getBackgroundUsage } from '$lib/utils/api';
  import { afterDeleteText, placeLabel, type BackgroundUsage, type BackgroundUse } from '$lib/backgrounds/backgroundManage';
  import { backgroundPlace } from '$lib/usage/places';
  import { PUT_TO_USE_SINCE, uncheckedDeleteText, unusedDeleteText } from '$lib/utils/deleteQuestions';

  interface Props {
    /** Reads where every picture is used now; throws when it can't. Default: the server's answer. */
    loadUses?: () => Promise<BackgroundUsage>;
    /** After a picture is deleted (the caller updates its own list). */
    onDeleted?: (picture: DeletablePicture) => void | Promise<void>;
    /** The picture being deleted (for a busy mark on its button), else null. */
    deletingId?: string | null;
    /** Stacking for dialogs opened above another dialog (the background picker). */
    zIndex?: string;
    /** Locate on the in-use question's places (default). False in the picker, opened while editing (Task 123). */
    locate?: boolean;
  }

  let { loadUses = getBackgroundUsage, onDeleted, deletingId = $bindable(null), zIndex, locate = true }: Props = $props();

  /** What can use a picture, for the "not used" question. */
  const PICTURE_PLACES = 'dashboard, tab or folder';
  /** The picture's name in quotes, or plain words when it has none (no quotes around a non-name). */
  const nameOf = (p: DeletablePicture) => (p.name?.trim() ? `"${p.name.trim()}"` : 'this background');

  let inUse = $state<{ picture: DeletablePicture; uses: BackgroundUse[]; note?: string } | null>(null);
  let inUseError = $state('');

  export async function remove(p: DeletablePicture) {
    let uses: BackgroundUse[] | null = null;
    let why = '';
    try {
      uses = (await loadUses()).uses[p.url] ?? [];
    } catch (e) {
      why = errorReason(e);
    }
    if (uses && uses.length > 0) {
      inUse = { picture: p, uses };
      inUseError = '';
      return;
    }
    const ok = await confirm({
      title: `Delete ${nameOf(p)}?`,
      message: uses ? unusedDeleteText(PICTURE_PLACES) : uncheckedDeleteText(why),
      confirmText: 'Delete',
      confirmStyle: 'danger'
    });
    if (!ok) return;
    await doDelete(p, false, uses !== null);
  }

  /**
   * Deletes it. Without `force` the server refuses a picture in use (BackgroundInUseError): the
   * in-use question then opens with its places, so nothing goes unseen.
   */
  async function doDelete(p: DeletablePicture, force: boolean, listed = true) {
    deletingId = p.id;
    try {
      await deleteBackground(p.id, { force });
      inUse = null;
      toast.success(`Deleted ${nameOf(p)}`);
      await onDeleted?.(p);
    } catch (e) {
      if (e instanceof BackgroundInUseError) {
        inUse = { picture: p, uses: e.usage, note: listed ? PUT_TO_USE_SINCE : undefined };
        inUseError = '';
      } else if (inUse) inUseError = `Couldn't delete ${nameOf(p)}: ${errorReason(e)}`;
      else toast.error(`Couldn't delete ${nameOf(p)}: ${errorReason(e)}`);
    } finally {
      deletingId = null;
    }
  }
</script>

{#if inUse}
  {@const target = inUse}
  <InUseDeleteDialog
    id="background-in-use"
    title={`Delete ${nameOf(target.picture)}?`}
    places={target.uses.map((u, i) => ({ label: placeLabel(u), usage: backgroundPlace(u, i) }))}
    afterText={afterDeleteText(target.uses)}
    note={target.note}
    error={inUseError}
    busy={deletingId === target.picture.id}
    oncancel={() => (inUse = null)}
    ondelete={() => void doDelete(target.picture, true)}
    {zIndex}
    {locate}
  />
{/if}
