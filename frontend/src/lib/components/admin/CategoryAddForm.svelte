<script lang="ts">
  import { errorReason } from '$lib/utils/errors';
  /**
   * THE add-a-category form (one rule for every category): "New category name" and Add category,
   * with the name checked here first (not empty, at most 100 characters, not taken ignoring case)
   * and again by the server; every failure is shown under the form. YourCategories draws it at the
   * bottom of Settings › Icons, Settings › Backgrounds and Settings › Discovery › Detectors, and the
   * icon and background pickers draw it too, so a category can be added and uploaded into at once
   * (renaming and deleting stay on the Settings page, through the manage link).
   *
   * A category's icon is asked for only where HOPS shows it (`withIcon`: Discovery categories, whose
   * icon shows on scan results and the folder Add to dashboard makes), through THE icon field
   * (TileIconField › the one icon editor). Icon and background categories' icons are shown nowhere,
   * so neither asks; the server keeps its default for them.
   */
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import TileIconField from '$lib/components/admin/TileIconField.svelte';
  import { toast } from '$lib/stores/toast';
  import { nameProblem } from '$lib/icons/iconManage';
  import { joinOneIcon, splitOneIcon } from '$lib/icons/oneIcon';

  interface Props {
    /** Every category's name, built-in ones too: a new name must not be one of them (any case). */
    takenNames: readonly string[];
    /** Adds a category called `name` (with `icon` when `withIcon`) and reloads what lists it; a failure throws. Resolves to the new category's id when known. */
    create: (name: string, icon: string) => Promise<string | void>;
    /** The category has an icon of its own to choose (Discovery categories). */
    withIcon?: boolean;
    /** The icon a new category starts with (when `withIcon`). */
    defaultIcon?: string;
    /** After a category was added: its name and id (when `create` gave one). */
    onadded?: (c: { name: string; id?: string }) => void;
    /** More room above the form (it follows "No categories of your own yet."). */
    spaced?: boolean;
  }

  let { takenNames, create, withIcon = false, defaultIcon = 'mdi:folder', onadded, spaced = false }: Props = $props();

  const fieldId = $props.id();
  // svelte-ignore state_referenced_locally
  const startIcon = splitOneIcon(defaultIcon);
  let newIcon = $state<string | undefined>(startIcon.icon);
  let newIconUrl = $state<string | undefined>(startIcon.iconUrl);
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
    const icon = withIcon ? joinOneIcon(newIcon, newIconUrl) : '';
    if (withIcon && !icon) {
      error = 'Choose an icon for the category: click Choose an icon.';
      return;
    }
    adding = true;
    try {
      const id = await create(name, icon);
      newName = '';
      newIcon = startIcon.icon;
      newIconUrl = startIcon.iconUrl;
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

<form class="add-cat" class:spaced onsubmit={add} data-category-add-form>
  {#if withIcon}
    <div class="field icon-field">
      <span>Icon</span>
      <TileIconField bind:icon={newIcon} bind:iconUrl={newIconUrl} bind:open={iconOpen} emptyIsNoIcon background={false} allowNone={false} ownerName={newName} />
    </div>
  {/if}
  <label class="field grow" for={`${fieldId}-name`}>
    <span>New category name</span>
    <input
      id={`${fieldId}-name`}
      type="text"
      bind:value={newName}
      maxlength="100"
      autocomplete="off"
      aria-invalid={error !== ''}
      aria-describedby={error ? `${fieldId}-error` : undefined}
    />
  </label>
  <div class="field">
    <span aria-hidden="true">&nbsp;</span>
    <ActionButton action="add" type="submit" label="Add category" busy={adding} />
  </div>
</form>
{#if error}<p class="field-error" id={`${fieldId}-error`} role="alert">{error}</p>{/if}

<style>
  .add-cat {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    gap: 0.75rem 1rem;
    margin-bottom: 1rem;
  }

  /* Room between "No categories of your own yet." (shared/EmptyState) and the form it points to. */
  .add-cat.spaced {
    margin-top: 1rem;
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    font-size: var(--font-small);
    color: var(--text-secondary);
  }

  .field.grow {
    flex: 1 1 14rem;
  }

  .icon-field {
    flex: 1 1 100%;
  }

  .field input {
    min-width: 0;
    box-sizing: border-box;
    min-height: 2.4rem;
  }
</style>
