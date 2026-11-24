<script lang="ts">
  import { errorReason } from '$lib/utils/errors';
  /**
   * THE icon management dialogs, shared by Settings › Icons and the icon picker (tile, folder and
   * tab dialogs), so the same action has the same capability wherever it is reached:
   *   - Edit icon: rename it and change its category, through the shared EditPictureDialog
   *     (Settings › Backgrounds' Edit background is the same dialog);
   *   - Delete: asks once when unused; when in use, lists every place (with Locate) first, through
   *     the shared InUseDeleteDialog ("Delete anyway"), as a background picture's delete does;
   *   - Delete category: asks once when empty; with icons, asks where they go ("Move icons and delete"),
   *     through the shared CategoryDeleteDialog (Settings › Backgrounds uses it too).
   * (Editing a category is CategoryEditDialog, opened by Edit… in the Manage categories dialog, also shared.)
   *
   * The caller opens a flow with `edit(icon)`, `remove(icon)` or `removeCategory(category)`
   * (bind:this). Every change reloads the shared icon library, so every list showing it updates.
   * Every failure is shown: in the open dialog, or as an error toast when no dialog is open.
   */
  import InUseDeleteDialog from '$lib/components/admin/InUseDeleteDialog.svelte';
  import EditPictureDialog from '$lib/components/admin/EditPictureDialog.svelte';
  import CategoryDeleteDialog from '$lib/components/admin/CategoryDeleteDialog.svelte';
  import { iconSrc, chosenIconOnError } from '$lib/utils/packagedIcon';
  import { themeBackdrop } from '$lib/stores/themeBackdrop';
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
  import { categoryCounts, iconFactsText, usePlace, UPLOADS_ICON_CATEGORY, YOUR_ICONS, type IconUse } from '$lib/icons/iconManage';
  import { iconPlace } from '$lib/usage/places';
  import { PUT_TO_USE_SINCE, uncheckedDeleteText, unusedDeleteText } from '$lib/utils/deleteQuestions';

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
    /** Opened away from Settings › Icons (the icon picker): Edit icon links to it under its Category. */
    manageLink?: boolean;
    /** Locate on the in-use question's places (default). False in the picker, opened while editing (Task 123). */
    locate?: boolean;
  }

  let {
    usesOf,
    loadUses,
    onIconDeleted,
    onIconSaved,
    onCategoryDeleted,
    deletingId = $bindable(null),
    categoryBusy = $bindable(false),
    zIndex,
    manageLink = false,
    locate = true
  }: Props = $props();

  // The built-in Uploads category: where a deleted category's icons go by default.
  const DEFAULT_CATEGORY = UPLOADS_ICON_CATEGORY;
  /** What can use an icon, for the "not used" question. */
  const ICON_PLACES = 'dashboard, tab, folder or tile';
  /** What the places show once the icon is gone. */
  const ICON_AFTER_DELETE = 'each of these shows no icon until you choose another one.';

  let lib = $derived($iconLibrary);
  let categories = $derived([...lib.categories].sort((a, b) => a.order - b.order));
  let counts = $derived(categoryCounts(lib.icons));
  const categoryName = (id: string) => categories.find((c) => c.id === id)?.name ?? id;


  // ── Edit (rename / recategorise): the shared Edit picture dialog ──
  let editing = $state<IconRow | null>(null);
  // The picture's size in pixels, read from the dialog's preview once it loads.
  let editSize = $state<{ width: number; height: number } | null>(null);

  export function edit(icon: IconRow) {
    editing = icon;
    editSize = null;
  }

  async function saveEdit(icon: IconRow, changes: { name?: string; category?: string }) {
    await updateIcon(icon.id, { ...(changes.name !== undefined ? { name: changes.name } : {}), ...(changes.category !== undefined ? { categoryId: changes.category } : {}) });
  }

  async function afterSave(icon: IconRow) {
    await loadIconLibrary();
    onIconSaved?.(icon);
  }

  // ── Delete: the shared in-use question (InUseDeleteDialog), as background pictures ──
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
      return { uses: null, why: errorReason(e) };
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
      message: uses ? unusedDeleteText(ICON_PLACES) : uncheckedDeleteText(why),
      confirmText: 'Delete',
      confirmStyle: 'danger'
    });
    if (!ok) return;
    await doDelete(icon, false, uses !== null);
  }

  async function doDelete(icon: IconRow, force: boolean, listed = true) {
    deletingId = icon.id;
    try {
      await deleteIcon(icon.id, { force });
      inUse = null;
      toast.success(`Deleted "${icon.name}"`);
      await loadIconLibrary();
      onIconDeleted?.(icon);
    } catch (e) {
      if (e instanceof IconInUseError) {
        // In use after all: show the places before anything goes.
        inUse = { icon, uses: e.usage, note: listed ? PUT_TO_USE_SINCE : undefined };
        inUseError = '';
      } else if (inUse) {
        inUseError = `Couldn't delete "${icon.name}": ${errorReason(e)}`;
      } else {
        toast.error(`Couldn't delete "${icon.name}": ${errorReason(e)}`);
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
  {@const icon = editing}
  <EditPictureDialog
    id="icon-edit-dialog"
    noun="icon"
    name={icon.name}
    category={icon.categoryId}
    {categories}
    facts={iconFactsText(icon, categoryName(icon.categoryId), editSize)}
    manage={manageLink ? 'icons' : undefined}
    save={(changes) => saveEdit(icon, changes)}
    onsaved={() => afterSave(icon)}
    onclose={() => (editing = null)}
    {zIndex}
  >
    {#snippet preview()}
      <!-- The icon large (about 128 px), so you can see what you are renaming. -->
      <div class="dialog-thumb">
        {#if icon.imageUrl}<img
            use:chosenIconOnError={icon.imageUrl}
            src={iconSrc(icon.imageUrl, $themeBackdrop)}
            alt={`Preview of ${icon.name}`}
            width="128"
            height="128"
            onload={(e) => {
              const img = e.currentTarget as HTMLImageElement;
              if (img.naturalWidth > 0) editSize = { width: img.naturalWidth, height: img.naturalHeight };
            }}
          />{/if}
      </div>
    {/snippet}
  </EditPictureDialog>
{/if}

{#if inUse}
  {@const target = inUse}
  <InUseDeleteDialog
    id="icon-in-use"
    title={`Delete "${target.icon.name}"?`}
    places={target.uses.map((u, i) => ({ label: usePlace(u), usage: iconPlace(u, i) }))}
    afterText={ICON_AFTER_DELETE}
    note={target.note}
    error={inUseError}
    busy={deletingId === target.icon.id}
    oncancel={() => (inUse = null)}
    ondelete={() => void doDelete(target.icon, true)}
    {zIndex}
    {locate}
  />
{/if}

<CategoryDeleteDialog
  bind:this={catDeleter}
  bind:busy={categoryBusy}
  {categories}
  headLabel={YOUR_ICONS.name}
  noun={{ one: 'icon', many: 'icons' }}
  kind="icon category"
  defaultTarget={DEFAULT_CATEGORY}
  {deleteCategory}
  reload={loadIconLibrary}
  onDeleted={(c) => onCategoryDeleted?.(c as IconCategory)}
  {zIndex}
/>

<style>
  .dialog-thumb {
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
</style>
