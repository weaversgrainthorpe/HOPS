<script lang="ts">
  import { errorReason } from '$lib/utils/errors';
  /**
   * THE add-a-category form (one rule for every category, owner rulings Task 74, AI3 and Task 82): a
   * heading "Add a category", the Name, the Icon (THE icon field, TileIconField › the one icon editor,
   * whose title says what it is for: "Icon for the new <kind> category"), then Add category, full
   * width. Every category has an icon, of every kind (icon, background and detector categories alike);
   * a new one starts with the kind's folder (CATEGORY_DEFAULT_ICON), and there is no No icon. An icon
   * uploaded in the editor goes into Your icons › Uploads, with no question, and becomes the icon.
   * The name is checked here first (not empty, at most 100 characters, not taken ignoring case) and
   * again by the server; every failure is shown under the form.
   * YourCategories draws it at the bottom of Settings › Icons, Settings › Backgrounds and Settings ›
   * Discovery › Detectors, and the icon and background pickers draw it too (`inPicker`), so a category
   * can be added and uploaded into at once. There it asks the Name only (ruling, Task 82: never an icon
   * editor from inside a picker that is itself inside an icon editor): the category gets the kind's
   * folder, and one line says where to change it. Renaming and deleting stay on the Settings page.
   */
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import { toast } from '$lib/stores/toast';
  import { nameProblem } from '$lib/icons/iconManage';
  import TileIconField from '$lib/components/admin/TileIconField.svelte';
  import { joinOneIcon, splitOneIcon } from '$lib/icons/oneIcon';
  import { CATEGORY_DEFAULT_ICON, categoryIconTitle, pickerCategoryNote, type CategoryKind } from '$lib/icons/categoryIcon';

  interface Props {
    /** Every category's name, built-in ones too: a new name must not be one of them (any case). */
    takenNames: readonly string[];
    /** Which list the category goes in: its icon's default, and the words. */
    kind: CategoryKind;
    /** Adds a category called `name` with `icon` (never "") and reloads what lists it; a failure throws. Resolves to the new category's id when known. */
    create: (name: string, icon: string) => Promise<string | void>;
    /** Drawn in a picker: the Name only (the kind's folder icon), with a line saying where to change it. */
    inPicker?: boolean;
    /** After a category was added: its name and id (when `create` gave one). */
    onadded?: (c: { name: string; id?: string }) => void;
    /** More room above the form (it follows "No categories of your own yet."). */
    spaced?: boolean;
  }

  let { takenNames, kind, create, inPicker = false, onadded, spaced = false }: Props = $props();

  const fieldId = $props.id();
  // A new category starts with the kind's folder; the icon editor changes it.
  // svelte-ignore state_referenced_locally
  const START_ICON = CATEGORY_DEFAULT_ICON[kind];
  let newIcon = $state<string | undefined>(splitOneIcon(START_ICON).icon);
  let newIconUrl = $state<string | undefined>(splitOneIcon(START_ICON).iconUrl);
  let iconOpen = $state(false);
  let newName = $state('');
  let error = $state('');
  let adding = $state(false);

  async function add(e: Event) {
    e.preventDefault();
    const problem = nameProblem(newName, 'category');
    if (problem) {
      error = problem;
      return;
    }
    const name = newName.trim();
    if (takenNames.some((n) => n.trim().toLowerCase() === name.toLowerCase())) {
      error = `There is already a category called "${name}".`;
      return;
    }
    // A category always has an icon: an emptied field (or a picker's name-only form) gives the folder.
    const icon = (inPicker ? '' : joinOneIcon(newIcon, newIconUrl)) || START_ICON;
    adding = true;
    try {
      const id = await create(name, icon);
      newName = '';
      ({ icon: newIcon, iconUrl: newIconUrl } = splitOneIcon(START_ICON));
      error = '';
      toast.success(`Added "${name}"`);
      onadded?.({ name, id: id || undefined });
    } catch (err) {
      error = `Couldn't add the category: ${errorReason(err)}`;
    } finally {
      adding = false;
    }
  }
</script>

<!-- One clearly grouped add form (owner, Task 74, AI3 and Task 82): its heading, the Name, the Icon (not in a picker), then Add category. -->
<form class="add-cat" class:spaced onsubmit={add} aria-labelledby={`${fieldId}-title`} data-category-add-form>
  <h4 class="add-title" id={`${fieldId}-title`}>Add a category</h4>
  <div class="field">
    <!-- Seen as "Name" under the heading; its accessible name says which name (pages have other Name boxes). -->
    <span class="label-text" aria-hidden="true">Name</span>
    <input
      id={`${fieldId}-name`}
      type="text"
      bind:value={newName}
      maxlength="100"
      autocomplete="off"
      aria-label="New category name"
      aria-invalid={error !== ''}
      aria-describedby={error ? `${fieldId}-error` : undefined}
    />
  </div>
  {#if !inPicker}
    <div class="field">
      <span class="label-text">Icon</span>
      <TileIconField bind:icon={newIcon} bind:iconUrl={newIconUrl} bind:open={iconOpen} emptyIsNoIcon background={false} allowNone={false} ownerName={newName} editorTitle={categoryIconTitle(kind)} />
    </div>
  {/if}
  <div class="add-actions">
    <ActionButton action="add" type="submit" label="Add category" busy={adding} />
  </div>
  {#if inPicker}<p class="hint picker-note" data-testid="category-icon-note">{pickerCategoryNote(kind)}</p>{/if}
  {#if error}<p class="field-error" id={`${fieldId}-error`} role="alert">{error}</p>{/if}
</form>

<style>
  .add-cat {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
    margin: 1rem 0;
    padding: 0.75rem 1rem;
    border: 1px solid var(--border);
    border-radius: var(--radius-lg);
  }

  /* Room between "No categories of your own yet." (shared/EmptyState) and the form it points to. */
  .add-cat.spaced {
    margin-top: 1.25rem;
  }

  .add-title {
    margin: 0;
    font-size: 1rem;
    font-weight: 600;
    color: var(--text-primary);
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    min-width: 0;
  }

  .field input {
    min-width: 0;
    box-sizing: border-box;
    min-height: 2.4rem;
  }

  .add-actions {
    display: flex;
  }

  .add-cat .field-error,
  .picker-note {
    margin: 0;
  }
</style>
