<script lang="ts">
  /**
   * THE icon management dialogs, shared by Settings › Icons and the icon picker (tile, folder and
   * tab dialogs), so the same action has the same capability wherever it is reached:
   *   - Edit icon: rename it and change its category;
   *   - Delete: asks once when unused; when in use, lists every place first ("Delete anyway");
   *   - Delete category: asks once when empty; with icons, asks where they go ("Move icons and delete"),
 *     through the shared CategoryDeleteDialog (Settings › Backgrounds uses it too).
   * (Renaming a category is CategoryRenameForm, an inline form, also shared.)
   *
   * The caller opens a flow with `edit(icon)`, `remove(icon)` or `removeCategory(category)`
   * (bind:this). Every change reloads the shared icon library, so every list showing it updates.
   * Every failure is shown: in the open dialog, or as an error toast when no dialog is open.
   */
  import PlacesList from '$lib/components/shared/PlacesList.svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import Modal from '$lib/components/shared/Modal.svelte';
  import CategorySelect from '$lib/components/shared/CategorySelect.svelte';
  import CategoryDeleteDialog from '$lib/components/admin/CategoryDeleteDialog.svelte';
  import { iconSrc } from '$lib/utils/packagedIcon';
  import { toast } from '$lib/stores/toast';
  import { confirm } from '$lib/stores/confirmModal';
  import {
    updateIcon,
    deleteIcon,
    deleteIconCategory,
    IconInUseError,
    type Icon as IconRow,
    type IconCategory
  } from '$lib/utils/api';
  import { iconLibrary, loadIconLibrary } from '$lib/icons/iconLibrary';
  import { categoryCounts, nameProblem, usePlace, type IconUse } from '$lib/icons/iconManage';

  interface Props {
    /**
     * Where an icon is used, when the caller already knows (Settings › Icons loads it): null =
     * unknown. Without it, the server's answer is read when a delete starts.
     */
    usesOf?: (id: string) => IconUse[] | null;
    /** Reads where the icons are used now (used when `usesOf` is not given). */
    loadUses?: () => Promise<Record<string, IconUse[]>>;
    /** After an icon is deleted (the library is already reloaded). */
    onIconDeleted?: (icon: IconRow) => void;
    /** After Edit icon saved a change (the library is already reloaded): Settings › Icons shows its row. */
    onIconSaved?: (icon: IconRow) => void;
    /** After a category is deleted (the library is already reloaded). */
    onCategoryDeleted?: (category: IconCategory) => void;
    /** The icon being deleted (for a busy mark on its button), else null. */
    deletingId?: string | null;
    /** True while a category is being deleted. */
    categoryBusy?: boolean;
    /** Stacking for dialogs opened above another dialog (the icon picker). */
    zIndex?: string;
  }

  let {
    usesOf,
    loadUses,
    onIconDeleted,
    onIconSaved,
    onCategoryDeleted,
    deletingId = $bindable(null),
    categoryBusy = $bindable(false),
    zIndex
  }: Props = $props();

  // The built-in Uploads category: where a deleted category's icons go by default.
  const DEFAULT_CATEGORY = 'uploads';

  let lib = $derived($iconLibrary);
  let categories = $derived([...lib.categories].sort((a, b) => a.order - b.order));
  let counts = $derived(categoryCounts(lib.icons));

  const errText = (e: unknown, fallback: string) => (e instanceof Error && e.message ? e.message : fallback);

  // ── Edit (rename / recategorise) ─────────────────────────────────────
  let editing = $state<IconRow | null>(null);
  let editName = $state('');
  let editCategory = $state('');
  let editError = $state('');
  let editSaving = $state(false);

  export function edit(icon: IconRow) {
    editing = icon;
    editName = icon.name;
    editCategory = icon.categoryId;
    editError = '';
  }

  async function saveEdit() {
    if (!editing) return;
    const problem = nameProblem(editName, 'icon');
    if (problem) {
      editError = problem;
      return;
    }
    const changes: { name?: string; categoryId?: string } = {};
    if (editName.trim() !== editing.name) changes.name = editName.trim();
    if (editCategory !== editing.categoryId) changes.categoryId = editCategory;
    if (Object.keys(changes).length === 0) {
      editing = null;
      return;
    }
    editSaving = true;
    try {
      const saved = editing;
      await updateIcon(saved.id, changes);
      toast.success(`Saved "${changes.name ?? saved.name}"`);
      editing = null;
      await loadIconLibrary();
      onIconSaved?.(saved);
    } catch (e) {
      editError = `Couldn't save the icon: ${errText(e, 'the request failed')}`;
    } finally {
      editSaving = false;
    }
  }

  // ── Delete ───────────────────────────────────────────────────────────
  let inUse = $state<{ icon: IconRow; uses: IconUse[]; note?: string } | null>(null);
  let inUseError = $state('');

  /** Where the icon is used: the caller's answer, else the server's now (null, and why, if it can't be read). */
  async function currentUses(id: string): Promise<{ uses: IconUse[] | null; why: string }> {
    if (usesOf) return { uses: usesOf(id), why: '' };
    if (!loadUses) return { uses: null, why: '' };
    try {
      const all = await loadUses();
      return { uses: Object.hasOwn(all, id) ? all[id] : null, why: '' };
    } catch (e) {
      return { uses: null, why: errText(e, 'the request failed') };
    }
  }

  export async function remove(icon: IconRow) {
    const { uses, why } = await currentUses(icon.id);
    if (uses && uses.length > 0) {
      inUse = { icon, uses };
      inUseError = '';
      return;
    }
    const ok = await confirm({
      title: `Delete "${icon.name}"?`,
      message: uses
        ? "It isn't used on any dashboard. Its image file is removed from HOPS. This can't be undone."
        : `Where it is used couldn't be checked here${why ? ` (${why})` : ''}, so HOPS checks before deleting and stops if it is in use. This can't be undone.`,
      confirmText: 'Delete',
      confirmStyle: 'danger'
    });
    if (!ok) return;
    await doDelete(icon, false);
  }

  async function doDelete(icon: IconRow, force: boolean) {
    deletingId = icon.id;
    try {
      await deleteIcon(icon.id, { force });
      inUse = null;
      toast.success(`Deleted "${icon.name}"`);
      await loadIconLibrary();
      onIconDeleted?.(icon);
    } catch (e) {
      if (e instanceof IconInUseError) {
        // In use after all (it changed since the list was read): show the places before anything goes.
        inUse = { icon, uses: e.usage, note: 'It has been put on a dashboard since this list was read.' };
        inUseError = '';
      } else if (inUse) {
        inUseError = `Couldn't delete the icon: ${errText(e, 'the request failed')}`;
      } else {
        toast.error(`Couldn't delete "${icon.name}": ${errText(e, 'the request failed')}`);
      }
    } finally {
      deletingId = null;
    }
  }

  // ── Delete a category: the shared flow (CategoryDeleteDialog), told how many icons it holds ──
  let catDeleter = $state<CategoryDeleteDialog | null>(null);

  export async function removeCategory(c: IconCategory) {
    await catDeleter?.remove(c, counts.get(c.id) ?? 0);
  }

  const deleteCategory = (id: string, moveTo: string) => deleteIconCategory(id, moveTo ? { moveTo } : {});
</script>

{#if editing}
  <Modal id="icon-edit-dialog" title="Edit icon" titleIcon="mdi:pencil" onClose={() => (editing = null)} maxWidth="460px" {zIndex}>
    <form class="dialog-form" onsubmit={(e) => { e.preventDefault(); void saveEdit(); }}>
      <!-- The icon large (about 128 px), so you can see what you are renaming. -->
      <div class="dialog-thumb" data-testid="edit-preview">
        {#if editing.imageUrl}<img src={iconSrc(editing.imageUrl)} alt={`Preview of ${editing.name}`} width="128" height="128" />{/if}
      </div>
      <label class="field">
        <span>Name</span>
        <input type="text" bind:value={editName} maxlength="100" autocomplete="off" />
      </label>
      <div class="field">
        <label for="icon-edit-category">Category</label>
        <CategorySelect id="icon-edit-category" categories={categories} bind:value={editCategory} />
      </div>
      {#if editError}<p class="field-error" role="alert">{editError}</p>{/if}
      <div class="dialog-actions">
        <ActionButton action="cancel" onclick={() => (editing = null)} />
        <ActionButton action="save" type="submit" busy={editSaving} />
      </div>
    </form>
  </Modal>
{/if}

{#if inUse}
  {@const target = inUse}
  <Modal id="icon-in-use" title={`Delete "${target.icon.name}"?`} titleIcon="mdi:alert-outline" onClose={() => (inUse = null)} maxWidth="560px" {zIndex}>
    <div class="dialog-form">
      <p>
        "{target.icon.name}" is used in {target.uses.length} place{target.uses.length === 1 ? '' : 's'}.{#if target.note}{' '}{target.note}{/if}{' '}If you delete it, these will show no image:
      </p>
      <PlacesList label="Where it is used" places={target.uses.map((u, i) => ({ key: String(i), label: usePlace(u) }))} />
      {#if inUseError}<p class="field-error" role="alert">{inUseError}</p>{/if}
      <div class="dialog-actions">
        <!-- A "don't do it" choice: a plain secondary button, no icon (like Keep editing). -->
        <button type="button" class="btn-secondary" onclick={() => (inUse = null)}>Keep icon</button>
        <ActionButton action="delete" label="Delete anyway" busy={deletingId === target.icon.id} onclick={() => void doDelete(target.icon, true)} />
      </div>
    </div>
  </Modal>
{/if}

<CategoryDeleteDialog
  bind:this={catDeleter}
  bind:busy={categoryBusy}
  {categories}
  noun={{ one: 'icon', many: 'icons' }}
  kind="icon category"
  defaultTarget={DEFAULT_CATEGORY}
  {deleteCategory}
  reload={loadIconLibrary}
  onDeleted={(c) => onCategoryDeleted?.(c as IconCategory)}
  {zIndex}
/>

<style>
  .field {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    font-size: 0.85rem;
    color: var(--text-secondary);
  }

  .field input,
  .field :global(select) {
    min-width: 0;
  }

  .field-error {
    margin: 0.25rem 0 0;
    font-size: 0.875rem;
    color: var(--color-error-text);
  }

  .dialog-thumb {
    align-self: center;
    width: 144px;
    height: 144px;
    display: flex;
    align-items: center;
    justify-content: center;
    border-radius: 0.4rem;
    background: var(--bg-tertiary);
  }

  .dialog-thumb img {
    width: 128px;
    height: 128px;
    object-fit: contain;
  }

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

  .dialog-actions {
    display: flex;
    justify-content: flex-end;
    flex-wrap: wrap;
    gap: 0.5rem;
  }
</style>
