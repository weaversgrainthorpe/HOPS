<script lang="ts">
  import { MAX_NAME_CHARS } from '$lib/generated/limits';
  import { errorReason } from '$lib/utils/errors';
  /**
   * THE "Edit picture" dialog: rename an icon or a background picture and change its category.
   * Edit icon (IconManageDialogs: Settings › Icons and the icon picker) and Edit background
   * (Settings › Backgrounds) are this one dialog, so both check, save and fail the same way:
   *   - the picture large (the caller's `preview` snippet) with a facts line under it;
   *   - Name and Category, checked as the server checks them (`nameProblem`);
   *   - nothing changed: it closes without saving;
   *   - a failed save stays open and says `Couldn't save "Name": …`;
   *   - one of yours has Replace picture (Task 5.A8b, owner 2026-12-22: "replace picture"): the file chosen is checked
   *     as an upload is, shown in place of the picture, and given to the icon or background only by Save (Cancel
   *     throws it away, tenet 5), with the name and category in the same change.
   */
  import type { Snippet } from 'svelte';
  import Modal from '$lib/components/shared/Modal.svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import CategorySelect from '$lib/components/shared/CategorySelect.svelte';
  import ManageLink, { type ManagePlace } from '$lib/components/shared/ManageLink.svelte';
  import { toast } from '$lib/stores/toast';
  import { nameProblem, PICTURE_RIGHTS_HINT } from '$lib/icons/iconManage';
  import { editTitle } from '$lib/utils/editTitle';
  import UploadButton from '$lib/components/shared/UploadButton.svelte';

  type Category = { id: string; name: string };

  interface Props {
    id: string;
    /** What it is, for the name checks: "The icon name can't be empty." */
    noun: 'icon' | 'background';
    /** Its stored name and category. */
    name: string;
    category: string;
    /** The category the list starts on, when not the stored one (that category is gone). */
    startCategory?: string;
    /** Said under the Category list (why it starts where it does). */
    categoryNote?: string;
    categories: readonly Category[];
    firstIds?: readonly string[];
    /** The picture, large. */
    preview: Snippet;
    /** One line under it: where it comes from and its size. */
    facts: string;
    /** Saves the changes (only what changed); a failure throws. */
    /** Opened away from the Settings page that manages these: the link to it, under the Category drop-down. */
    manage?: ManagePlace;
    save: (changes: { name?: string; category?: string; file?: File }) => Promise<void>;
    /** One of yours: Replace picture, with the kinds an upload takes and its check of a chosen file ('' when fine). */
    replace?: { accept: readonly string[]; problem: (file: File) => string | null };
    /** After a save (the dialog has closed). */
    onsaved?: () => void | Promise<void>;
    onclose: () => void;
    zIndex?: string;
  }

  let {
    id, noun, name, category, startCategory, categoryNote = '', categories, firstIds, preview, facts, manage, save, replace, onsaved, onclose, zIndex
  }: Props = $props();

  // Replace picture: the file chosen, and its picture to show (a data: address: the page may show no other kind). A
  // background is never a "picture" in its words (owner, 2026-11-21, Task 112): its button is Replace background.
  const replaceWord = $derived(noun === 'icon' ? 'picture' : 'background');
  let newPicture = $state<File | null>(null);
  let newPreview = $state('');
  let pictureError = $state('');

  function choosePicture(file: File | undefined) {
    if (!file || !replace) return;
    const problem = replace.problem(file);
    if (problem) {
      pictureError = problem;
      return;
    }
    pictureError = '';
    newPicture = file;
    newPreview = '';
    const reader = new FileReader();
    reader.onload = () => {
      if (newPicture === file && typeof reader.result === 'string') newPreview = reader.result;
    };
    reader.onerror = () => {
      // The picture can't be shown here, but the file is still sent as chosen: the server checks it.
      if (newPicture === file) newPreview = '';
    };
    reader.readAsDataURL(file);
  }

  // The fields start from the stored values (the dialog is opened anew for each picture).
  // svelte-ignore state_referenced_locally
  let editName = $state(name);
  // The title names the picture as the dialog opened: "Edit icon: plex", "Edit background: Racks" (Task 124).
  const heading = $derived(editTitle(noun, name));
  // svelte-ignore state_referenced_locally
  let editCategory = $state(startCategory ?? category);
  let error = $state('');
  let saving = $state(false);
  const formId = $derived(`${id}-form`);
  const categoryId = $derived(`${id}-category`);
  const noteId = $derived(`${id}-category-note`);

  async function submit() {
    const problem = nameProblem(editName, noun);
    if (problem) {
      error = problem;
      return;
    }
    const changes: { name?: string; category?: string; file?: File } = {};
    if (editName.trim() !== name) changes.name = editName.trim();
    if (editCategory !== category) changes.category = editCategory;
    if (newPicture) changes.file = newPicture;
    if (Object.keys(changes).length === 0) {
      onclose();
      return;
    }
    // Read before the dialog closes: once closed, the caller's props may go.
    const was = name;
    saving = true;
    error = '';
    try {
      await save(changes);
    } catch (e) {
      error = `Couldn't save "${was}": ${errorReason(e)}`;
      saving = false;
      return;
    }
    saving = false;
    toast.success(`Saved "${changes.name ?? was}"`);
    // Saved: what happens next (re-reading the list) is the caller's, and says its own failures.
    // It is STARTED before the dialog closes: the caller's onsaved reads the picture it was opened
    // for (an {#if}'s @const), which closing clears; started after, it read null (owner NE9, 2026-11-24).
    let after: Promise<void> | void;
    try {
      after = onsaved?.();
    } catch (e) {
      after = Promise.reject(e);
    }
    onclose();
    try {
      await after;
    } catch (e) {
      toast.error(`Saved "${changes.name ?? was}", but the list couldn't be read again: ${errorReason(e)}`);
    }
  }
</script>

<Modal {id} title={heading.title} titleName={heading.titleName} titleIcon="mdi:pencil" onClose={onclose} size="small" {zIndex}>
  <form id={formId} class="dialog-form" onsubmit={(e) => { e.preventDefault(); void submit(); }}>
    <div class="edit-preview" data-testid="edit-preview">
      {#if newPicture && newPreview}
        <img class="new-picture" src={newPreview} alt={`The new ${replaceWord} for ${name}`} />
      {:else}
        {@render preview()}
      {/if}
    </div>
    {#if newPicture}
      <p class="muted small preview-facts" data-testid="edit-facts">New {replaceWord}: {newPicture.name}. Click Save to show it wherever this {noun} is used; Cancel keeps the old one.</p>
    {:else}
      <p class="muted small preview-facts" data-testid="edit-facts">{facts}</p>
    {/if}
    {#if replace}
      <div class="replace-row">
        <UploadButton what="" label={`Replace ${replaceWord}`} multiple={false} variant="secondary" inputLabel={`Choose a new ${replaceWord} for ${name}`}
          accept={replace.accept} onfiles={(f) => choosePicture(f[0])} testid="replace-picture-input" />
      </div>
      <p class="muted small" data-testid="picture-rights-hint">{PICTURE_RIGHTS_HINT}</p>
      {#if pictureError}<p class="field-error" role="alert">{pictureError}</p>{/if}
    {/if}
    <label class="field">
      <span>Name</span>
      <input type="text" bind:value={editName} maxlength={MAX_NAME_CHARS} autocomplete="off" />
    </label>
    <div class="field">
      <label for={categoryId}>Category</label>
      <CategorySelect id={categoryId} {categories} {firstIds} bind:value={editCategory} aria-describedby={categoryNote ? noteId : undefined} />
    </div>
    {#if categoryNote}<p class="muted small" id={noteId}>{categoryNote}</p>{/if}
    {#if manage}<ManageLink to={manage} />{/if}
    {#if error}<p class="field-error" role="alert">{error}</p>{/if}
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
    font-size: var(--font-small);
    color: var(--text-secondary);
  }

  .field input,
  .field :global(select) {
    min-width: 0;
  }

  .edit-preview {
    align-self: center;
    display: flex;
    max-width: 100%;
  }

  .dialog-form p.muted {
    color: var(--text-secondary);
  }

  .small {
    font-size: var(--font-small);
  }

  .preview-facts {
    text-align: center;
  }

  .replace-row {
    align-self: center;
  }

  .new-picture {
    max-width: 100%;
    max-height: 320px;
    object-fit: contain;
  }
</style>
