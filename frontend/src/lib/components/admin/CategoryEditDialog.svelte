<script lang="ts">
  import { errorReason } from '$lib/utils/errors';
  /**
   * THE "Edit category" dialog (owner rulings AI3, Task 82 and Task 85, 2026-11-19), opened by Edit… on a
   * row of the Manage categories dialog (CategoryManagerDialog › YourCategories) on Settings › Icons, Settings › Backgrounds and Settings ›
   * Discovery › Detectors, and straight after Add category there (the add form asks the Name only; an
   * icon can be chosen here, and Cancel leaves the new category with no icon): the same dialog for all
   * three, laid out as the Edit picture dialog (EditPictureDialog).
   * Every category, of every kind, can have its own icon (optional, Task 87), so all three have the same
   * fields:
   *   - Name, checked as the server checks it (`nameProblem`, and not another category's name);
   *   - Icon: THE icon field (TileIconField › the one icon editor, with search, Browse and Upload, titled
   *     `Icon for <kind> category "<name>"`), with No icon (the ×) exactly as a tile's icon has; saving
   *     with No icon stores an empty icon;
   *   - Cancel and Save; nothing changed: it closes without saving;
   *   - a failed save stays open and says `Couldn't save "Name": …`.
   */
  import Modal from '$lib/components/shared/Modal.svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import TileIconField from '$lib/components/admin/TileIconField.svelte';
  import { toast } from '$lib/stores/toast';
  import { nameProblem } from '$lib/icons/iconManage';
  import { editTitle } from '$lib/utils/editTitle';
  import { joinOneIcon, splitOneIcon } from '$lib/icons/oneIcon';
  import { categoryIconTitle, type CategoryKind } from '$lib/icons/categoryIcon';
  import type { PictureEntry } from '$lib/generated/wire';

  /** `entry`: a pictures table's category (its icon is a pointer, sent as it is); else Discovery's icon string (`icon`). */
  export type EditableCategory = { id: string; name: string; icon?: string; entry?: PictureEntry };

  interface Props {
    category: EditableCategory;
    /** Every category's name, built-in ones too: the new name must not be another's (any case). */
    takenNames: readonly string[];
    /** Which list the category is in (the icon editor's title says so). */
    kind: CategoryKind;
    /** Saves what changed (the name, the icon or both; icon "" is No icon) and reloads what lists it; a failure throws. */
    save: (id: string, change: { name?: string; icon?: string }) => Promise<void>;
    onclose: () => void;
  }

  let { category, takenNames, kind, save, onclose }: Props = $props();

  const id = $props.id();
  const formId = `${id}-form`;
  // The fields start from the stored values (the dialog is opened anew for each category).
  // svelte-ignore state_referenced_locally
  let editName = $state(category.name);
  // The title names the category as the dialog opened (Task 124).
  const heading = $derived(editTitle('category', category.name));
  // svelte-ignore state_referenced_locally
  const start = splitOneIcon(category.icon);
  let icon = $state<string | undefined>(start.icon);
  let iconUrl = $state<string | undefined>(start.iconUrl);
  // A pictures table's category holds a pointer ("" none chosen), drawn from its entry and from what is picked.
  // svelte-ignore state_referenced_locally
  const holdsPointer = category.entry !== undefined;
  // svelte-ignore state_referenced_locally
  let pointer = $state<string | undefined>(category.entry?.ref || undefined);
  // svelte-ignore state_referenced_locally
  let pickedEntry = $state<PictureEntry | undefined>(category.entry?.ref ? category.entry : undefined);
  let iconOpen = $state(false);
  let error = $state('');
  let saving = $state(false);

  // Escape (or the ×) closes the icon editor first, as in the tab and folder dialogs.
  function beforeClose(): boolean {
    if (iconOpen) {
      iconOpen = false;
      return false;
    }
    return true;
  }

  async function submit() {
    const problem = nameProblem(editName, 'category');
    if (problem) {
      error = problem;
      return;
    }
    const name = editName.trim();
    const lower = name.toLowerCase();
    if (lower !== category.name.trim().toLowerCase() && takenNames.some((n) => n.trim().toLowerCase() === lower)) {
      error = `There is already a category called "${name}".`;
      return;
    }
    const change: { name?: string; icon?: string } = {};
    if (name !== category.name) change.name = name;
    // No icon is a choice: an emptied field saves an empty icon (Task 87).
    if (holdsPointer) {
      // The pointer as it is: "" (no icon chosen) when the field is emptied.
      if ((pointer ?? '') !== (category.entry?.ref ?? '')) change.icon = pointer ?? '';
    } else {
      const chosen = joinOneIcon(icon, iconUrl, category.icon);
      if (chosen !== (category.icon ?? '')) change.icon = chosen;
    }
    if (Object.keys(change).length === 0) {
      onclose();
      return;
    }
    const was = category.name;
    saving = true;
    error = '';
    try {
      await save(category.id, change);
    } catch (e) {
      error = `Couldn't save "${was}": ${errorReason(e)}`;
      saving = false;
      return;
    }
    saving = false;
    toast.success(`Saved "${change.name ?? was}"`);
    onclose();
  }
</script>

<Modal id={`${id}-edit-category`} title={heading.title} titleName={heading.titleName} titleIcon="mdi:pencil" onClose={onclose} onBeforeClose={beforeClose} size="small">
  <form id={formId} class="dialog-form" onsubmit={(e) => { e.preventDefault(); void submit(); }} data-category-edit-form>
    <div class="field">
      <label for={`${id}-name`}>Name</label>
      <input
        id={`${id}-name`}
        type="text"
        bind:value={editName}
        maxlength="100"
        autocomplete="off"
        aria-invalid={error !== ''}
        aria-describedby={error ? `${id}-error` : undefined}
      />
    </div>
    <div class="field">
      <span class="label-text">Icon</span>
      <TileIconField
        bind:icon
        bind:iconUrl
        {holdsPointer}
        bind:pointer
        bind:entry={pickedEntry}
        pointerFor={`this ${kind} category`}
        bind:open={iconOpen}
        emptyIsNoIcon
        background={false}
        ownerName={editName}
        editorTitle={categoryIconTitle(kind, editName.trim() || category.name)}
      />
    </div>
    {#if error}<p class="field-error" id={`${id}-error`} role="alert">{error}</p>{/if}
  </form>
  {#snippet footer()}
    <ActionButton action="cancel" onclick={onclose} />
    <ActionButton action="save" type="submit" form={formId} busy={saving} />
  {/snippet}
</Modal>

<style>
  .field {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    min-width: 0;
  }

  .field input {
    min-width: 0;
  }
</style>
