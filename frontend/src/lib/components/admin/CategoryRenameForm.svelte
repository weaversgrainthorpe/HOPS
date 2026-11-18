<script lang="ts">
  /**
   * THE "rename a category" form, shared by Settings › Icons and Settings › Backgrounds (in the
   * category's row, YourCategories) and the icon picker (above its icons): the same check, the same
   * save, the same messages. A failure is shown under the field and the form stays open.
   */
  import { onMount } from 'svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import { toast } from '$lib/stores/toast';
  import { updateIconCategory } from '$lib/utils/api';
  import { loadIconLibrary } from '$lib/icons/iconLibrary';
  import { nameProblem } from '$lib/icons/iconManage';

  interface Props {
    category: { id: string; name: string };
    /** The form is finished: renamed, unchanged or cancelled. */
    onDone: () => void;
    /**
     * Saves the new name and reloads what lists it; a failure throws (shown under the field). By
     * default an icon category's (and the shared icon library is reloaded).
     */
    rename?: (id: string, name: string) => Promise<void>;
  }

  const renameIconCategory = async (id: string, name: string) => {
    await updateIconCategory(id, { name });
    await loadIconLibrary();
  };

  let { category, onDone, rename = renameIconCategory }: Props = $props();

  // svelte-ignore state_referenced_locally
  let renameText = $state(category.name);
  let renameError = $state('');
  let busy = $state(false);
  let input = $state<HTMLInputElement | null>(null);

  onMount(() => input?.focus());

  async function save() {
    const problem = nameProblem(renameText, 'category');
    if (problem) {
      renameError = problem;
      return;
    }
    if (renameText.trim() === category.name) {
      onDone();
      return;
    }
    busy = true;
    try {
      await rename(category.id, renameText.trim());
      toast.success(`Renamed "${category.name}" to "${renameText.trim()}"`);
      onDone();
    } catch (err) {
      renameError = `Couldn't rename the category: ${err instanceof Error && err.message ? err.message : 'the request failed'}`;
    } finally {
      busy = false;
    }
  }
</script>

<form class="rename" onsubmit={(e) => { e.preventDefault(); void save(); }}>
  <label class="sr-only" for={`rename-${category.id}`}>New name for {category.name}</label>
  <input id={`rename-${category.id}`} bind:this={input} type="text" bind:value={renameText} maxlength="100" />
  <ActionButton action="cancel" small onclick={onDone} />
  <ActionButton action="save" type="submit" small {busy} />
</form>
{#if renameError}<p class="field-error" role="alert">{renameError}</p>{/if}

<style>
  .rename {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
    flex: 1;
  }

  .rename input {
    flex: 1 1 12rem;
    min-width: 0;
  }

  .field-error {
    margin: 0.25rem 0 0;
    font-size: 0.875rem;
    color: var(--color-error-text);
  }
</style>
