<script lang="ts">
  import { errorReason } from '$lib/utils/errors';
  /**
   * THE add-a-category form (one rule for every category, owner rulings Task 74 and AI3): a heading
   * "Add a category", the Name, the Icon (detector categories only: THE icon field, TileIconField ›
   * the one icon editor), then Add category, full width. The name is checked here first (not empty, at most 100
   * characters, not taken ignoring case) and again by the server; every failure is shown under the form.
   * YourCategories draws it at the bottom of Settings › Icons, Settings › Backgrounds and Settings ›
   * Discovery › Detectors, and the icon and background pickers draw it too, so a category can be added
   * and uploaded into at once (renaming and deleting stay on the Settings page, through the manage link).
   * Icon and background categories have no icon of their own (they show the folder), so they ask none.
   */
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import { toast } from '$lib/stores/toast';
  import { nameProblem } from '$lib/icons/iconManage';
  import TileIconField from '$lib/components/admin/TileIconField.svelte';
  import { joinOneIcon, splitOneIcon } from '$lib/icons/oneIcon';

  interface Props {
    /** Every category's name, built-in ones too: a new name must not be one of them (any case). */
    takenNames: readonly string[];
    /** Adds a category called `name` (with `icon` when `withIcon`, else "") and reloads what lists it; a failure throws. Resolves to the new category's id when known. */
    create: (name: string, icon: string) => Promise<string | void>;
    /** The category has an icon of its own to choose (detector categories). */
    withIcon?: boolean;
    /** After a category was added: its name and id (when `create` gave one). */
    onadded?: (c: { name: string; id?: string }) => void;
    /** More room above the form (it follows "No categories of your own yet."). */
    spaced?: boolean;
  }

  let { takenNames, create, withIcon = false, onadded, spaced = false }: Props = $props();

  const fieldId = $props.id();
  // A new category starts with the folder; the icon editor changes it.
  const START_ICON = 'mdi:folder';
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
    // A category always has an icon: an emptied field gives the folder.
    const icon = withIcon ? joinOneIcon(newIcon, newIconUrl) || START_ICON : '';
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

<!-- One clearly grouped add form (owner, Task 74 and AI3): its heading, the Name, the Icon (detector categories), then Add category. -->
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
  {#if withIcon}
    <div class="field">
      <span class="label-text">Icon</span>
      <TileIconField bind:icon={newIcon} bind:iconUrl={newIconUrl} bind:open={iconOpen} emptyIsNoIcon background={false} allowNone={false} ownerName={newName} />
    </div>
  {/if}
  <div class="add-actions">
    <ActionButton action="add" type="submit" label="Add category" busy={adding} />
  </div>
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

  .add-cat .field-error {
    margin: 0;
  }
</style>
