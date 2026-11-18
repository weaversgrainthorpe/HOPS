<script lang="ts" module>
  /** The picture to delete: what the question names, and where its uses are looked up. */
  export interface DeletablePicture {
    id: string;
    name?: string;
    url: string;
  }
</script>

<script lang="ts">
  /**
   * THE background picture delete, shared by Settings › Backgrounds and the background picker in the
   * dashboard, tab and folder dialogs (as IconManageDialogs is for icons), so deleting a picture asks
   * the same question wherever it is done:
   *   - not used anywhere: one confirm, `Delete "Name"?`;
   *   - in use: lists every place (with Locate), says what they show afterwards, "Delete anyway";
   *   - where it is used couldn't be read: the confirm says so and why, and what the places will show.
   * Where it is used is read again when a delete starts, so the question is never from an old list.
   * The caller starts it with `remove(picture)` (bind:this). Every failure is shown: in the open
   * dialog, or as an error toast when no dialog is open.
   */
  import Modal from '$lib/components/shared/Modal.svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import PlacesList, { type Place } from '$lib/components/shared/PlacesList.svelte';
  import { goto } from '$app/navigation';
  import { toast } from '$lib/stores/toast';
  import { confirm } from '$lib/stores/confirmModal';
  import { dashboardHref } from '$lib/stores/config';
  import { deleteBackground, getBackgroundUsage } from '$lib/utils/api';
  import { afterDeleteText, locateTarget, placeLabel, type BackgroundUsage, type BackgroundUse } from '$lib/backgrounds/backgroundManage';

  interface Props {
    /** Reads where every picture is used now; throws when it can't. Default: the server's answer. */
    loadUses?: () => Promise<BackgroundUsage>;
    /** After a picture is deleted (the caller updates its own list). */
    onDeleted?: (picture: DeletablePicture) => void | Promise<void>;
    /** The picture being deleted (for a busy mark on its button), else null. */
    deletingId?: string | null;
    /** Stacking for dialogs opened above another dialog (the background picker). */
    zIndex?: string;
  }

  let { loadUses = getBackgroundUsage, onDeleted, deletingId = $bindable(null), zIndex }: Props = $props();

  const errText = (e: unknown, fallback: string) => (e instanceof Error && e.message ? e.message : fallback);
  /** The picture's name in quotes, or plain words when it has none (no quotes around a non-name). */
  const nameOf = (p: DeletablePicture) => (p.name?.trim() ? `"${p.name.trim()}"` : 'this background');

  let inUse = $state<{ picture: DeletablePicture; uses: BackgroundUse[] } | null>(null);
  let inUseError = $state('');

  export async function remove(p: DeletablePicture) {
    let uses: BackgroundUse[] | null = null;
    let why = '';
    try {
      uses = (await loadUses()).uses[p.url] ?? [];
    } catch (e) {
      why = errText(e, 'the request failed');
    }
    if (uses && uses.length > 0) {
      inUse = { picture: p, uses };
      inUseError = '';
      return;
    }
    const ok = await confirm({
      title: `Delete ${nameOf(p)}?`,
      message: uses
        ? "No dashboard, tab or folder uses it. This can't be undone."
        : `Where it is used couldn't be checked (${why}). Any dashboard, tab or folder that uses it will show no picture there, and is marked "Background image couldn't be loaded" in edit mode. This can't be undone.`,
      confirmText: 'Delete',
      confirmStyle: 'danger'
    });
    if (!ok) return;
    await doDelete(p);
  }

  async function doDelete(p: DeletablePicture) {
    deletingId = p.id;
    try {
      await deleteBackground(p.id);
      inUse = null;
      toast.success(`Deleted ${nameOf(p)}`);
      await onDeleted?.(p);
    } catch (e) {
      if (inUse) inUseError = `Couldn't delete it: ${errText(e, 'the request failed')}`;
      else toast.error(`Couldn't delete ${nameOf(p)}: ${errText(e, 'the request failed')}`);
    } finally {
      deletingId = null;
    }
  }

  // The list of places: Locate shows a tab or folder; a dashboard itself is opened.
  function placesOf(uses: readonly BackgroundUse[]): Place[] {
    return uses.map((u, i) => {
      const target = locateTarget(u);
      const label = placeLabel(u);
      return target
        ? { key: String(i), label, locate: target }
        : { key: String(i), label, open: () => openDashboard(u) };
    });
  }

  function openDashboard(u: BackgroundUse) {
    goto(dashboardHref(u.dashboardPath)).catch((e) => toast.error(`Couldn't open "${u.dashboard}": ${errText(e, 'HOPS gave no reason')}`));
  }
</script>

{#if inUse}
  {@const target = inUse}
  <Modal id="background-in-use" title={`Delete ${nameOf(target.picture)}?`} titleIcon="mdi:alert-outline" onClose={() => (inUse = null)} maxWidth="560px" {zIndex}>
    <div class="dialog-form">
      <p>It is used by {target.uses.length === 1 ? 'this place' : `these ${target.uses.length} places`}:</p>
      <PlacesList label="Where it is used" places={placesOf(target.uses)} />
      <p>If you delete it: {afterDeleteText(target.uses)}</p>
      {#if inUseError}<p class="field-error" role="alert">{inUseError}</p>{/if}
      <div class="dialog-actions">
        <!-- A "don't do it" choice: a plain secondary button, no icon (like Keep editing). -->
        <button type="button" class="btn-secondary" onclick={() => (inUse = null)}>Keep picture</button>
        <ActionButton action="delete" label="Delete anyway" busy={deletingId === target.picture.id} onclick={() => void doDelete(target.picture)} />
      </div>
    </div>
  </Modal>
{/if}

<style>
  .dialog-form {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }

  .dialog-form p {
    margin: 0;
    color: var(--text-primary);
    overflow-wrap: anywhere;
  }

  .dialog-form .field-error {
    font-size: 0.875rem;
    color: var(--color-error-text);
  }

  .dialog-actions {
    display: flex;
    justify-content: flex-end;
    flex-wrap: wrap;
    gap: 0.5rem;
  }
</style>
