<script lang="ts">
  import { errorReason } from '$lib/utils/errors';
  /**
   * THE add-a-category form (one rule for every category, owner rulings Task 74, AI3, Task 82 and Task 85):
   * a heading "Add a category", then ONE row: the Name box on the left, filling the space, and Add category
   * on the right (the layout of the "From address" Name + Add row, IconFromAddress `.row` / `.field.grow`);
   * on a narrow width the button wraps under the box, full width. There is no Icon field here (Task 85):
   * a new category gets the kind's folder (CATEGORY_DEFAULT_ICON), and on a Settings page YourCategories
   * then opens THE Edit category dialog for it, where the icon is chosen. Every category has an icon, of
   * every kind (icon, background and detector categories alike).
   * The name is checked here first (not empty, at most 100 characters, not taken ignoring case) and
   * again by the server; every failure is shown under the row.
   * YourCategories draws it at the bottom of Settings › Icons, Settings › Backgrounds and Settings ›
   * Discovery › Detectors, and the icon and background pickers draw it too (`inPicker`), so a category
   * can be added and uploaded into at once. There no Edit dialog opens (ruling, Task 82: never an icon
   * editor from inside a picker that is itself inside an icon editor): one line says where to change the
   * icon. Renaming and deleting stay on the Settings page.
   */
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import { toast } from '$lib/stores/toast';
  import { nameProblem } from '$lib/icons/iconManage';
  import { CATEGORY_DEFAULT_ICON, pickerCategoryNote, type CategoryKind } from '$lib/icons/categoryIcon';

  interface Props {
    /** Every category's name, built-in ones too: a new name must not be one of them (any case). */
    takenNames: readonly string[];
    /** Which list the category goes in: its icon's default, and the words. */
    kind: CategoryKind;
    /** Adds a category called `name` with `icon` (the kind's folder); resolves to the new category's id. A failure throws. */
    create: (name: string, icon: string) => Promise<string>;
    /** Then reads what lists it again; a failed read throws (the category was added: the form says so). */
    reload: () => Promise<void>;
    /** Drawn in a picker: a line under the row says where to change the icon. */
    inPicker?: boolean;
    /** After a category was added: its name and id. */
    onadded?: (c: { name: string; id: string }) => void;
    /** More room above the form (it follows "No categories of your own yet."). */
    spaced?: boolean;
  }

  let { takenNames, kind, create, reload, inPicker = false, onadded, spaced = false }: Props = $props();

  const fieldId = $props.id();
  let newName = $state('');
  let error = $state('');
  // The category was added but the list couldn't be read again: said under the row (not a Name problem).
  let reloadError = $state('');
  let adding = $state(false);

  const sentence = (s: string) => (/[.!?]$/.test(s) ? s : `${s}.`);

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
    adding = true;
    reloadError = '';
    let id: string;
    try {
      // A category always has an icon: a new one starts on the kind's folder (Edit… changes it).
      id = await create(name, CATEGORY_DEFAULT_ICON[kind]);
    } catch (err) {
      error = `Couldn't add the category: ${errorReason(err)}`;
      adding = false;
      return;
    }
    // It was added: from here on, never "Couldn't add" (Task 85 fix round 1).
    newName = '';
    error = '';
    try {
      await reload();
    } catch (err) {
      // Added, but the list wasn't read again: say so, and open no Edit… on a list that may lack it.
      reloadError = `Added "${name}", but the list couldn't be reloaded: ${sentence(errorReason(err))} Reload the page to see it.`;
      adding = false;
      return;
    }
    adding = false;
    toast.success(`Added "${name}"`);
    onadded?.({ name, id });
  }
</script>

<!-- One clearly grouped add form (owner, Task 74 and Task 85): its heading, then one row: Name on the left, Add category on the right. -->
<form class="add-cat" class:spaced onsubmit={add} aria-labelledby={`${fieldId}-title`} data-category-add-form>
  <h4 class="add-title" id={`${fieldId}-title`}>Add a category</h4>
  <div class="row" data-category-add-row>
    <div class="field grow">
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
    <ActionButton action="add" type="submit" label="Add category" busy={adding} class="add-btn" />
  </div>
  {#if inPicker}<p class="hint picker-note" data-testid="category-icon-note">{pickerCategoryNote(kind)}</p>{/if}
  {#if error}<p class="field-error" id={`${fieldId}-error`} role="alert">{error}</p>{/if}
  {#if reloadError}<p class="field-error" role="alert" data-testid="category-reload-error">{reloadError}</p>{/if}
</form>

<style>
  .add-cat {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
    min-width: 0;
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

  /* The "From address" Name + Add row (IconFromAddress): the box fills the space, the button sits on
     its right. Too narrow for both (under 14rem of box), the button wraps under the box, full width:
     the box takes nearly all the free space on a shared line (999 to 1), the button all of it alone. */
  .row {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    gap: 0.6rem;
    min-width: 0;
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    min-width: 0;
  }


  .field.grow {
    flex: 999 1 14rem;
  }

  .field input {
    width: 100%;
    min-width: 0;
    box-sizing: border-box;
    min-height: 2.4rem;
  }

  .row :global(.add-btn) {
    flex: 1 1 auto;
    justify-content: center;
    max-width: 100%;
  }

  .add-cat .field-error,
  .picker-note {
    margin: 0;
  }
</style>
