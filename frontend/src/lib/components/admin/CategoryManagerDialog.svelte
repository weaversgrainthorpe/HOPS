<script lang="ts">
  /**
   * THE Manage categories dialog (owner ruling Task 96, 2026-11-20), the same for Settings › Icons,
   * Settings › Backgrounds and Settings › Discovery › Detectors: the page's Manage categories button
   * (ManageCategoriesButton, in its top row of main buttons) opens it, and so does the page's address
   * with `?manage=categories` (the pickers' ManageLink, an in-use question's Locate). Only the data
   * differs: the title names the kind ("Icon categories", "Background categories", "Discovery
   * categories"), and the body is THE category list (YourCategories: your categories with Edit… and
   * Delete, the one-row Add form, then the built-in categories, read-only).
   *
   * The shell is the icon picker's (IconPickerModal): the shared Modal, its title icon and the × at the
   * top right, and a body that scrolls. Every change is saved as it is made (Add category, Edit…'s
   * Save, Delete), so there is nothing to Cancel and no footer button (UI rulebook 30). Edit category,
   * the delete questions and the icon editor open over it, as nested dialogs do elsewhere (each is
   * portalled after it, so it is on top). Closing it is the page's cue to read its lists again
   * (`onclose`), so the Category filter and every row's category show a change at once; it can't be closed while a
   * category is being added or deleted, or those lists would be read before the change.
   */
  import type { ComponentProps, Snippet } from 'svelte';
  import Modal from '#lib/components/shared/Modal.svelte';
  import YourCategories from '#lib/components/admin/YourCategories.svelte';
  import LoadError from '#lib/components/shared/LoadError.svelte';
  import { CATEGORY_PAGES, MANAGE_CATEGORIES } from '#lib/icons/categoryIcon.ts';

  type ListProps = ComponentProps<typeof YourCategories>;

  interface Props extends Omit<ListProps, 'adding'> {
    /** The × (or Escape, or the backdrop). */
    onclose: () => void;
    /** Why the categories couldn't be read ('' when they could): said above the list, with Retry. */
    loadError: string;
    /** Reads them again. */
    onretry: () => unknown;
    /** Said above the list too (a page's other load problem: Discovery's "what uses each category"). */
    notice?: Snippet;
  }

  let { onclose, loadError, onretry, notice, ...list }: Props = $props();
  const page = $derived(CATEGORY_PAGES[list.kind]);
  let adding = $state(false);
</script>

<Modal id="category-manager" title={page.title} titleIcon={MANAGE_CATEGORIES.icon} onClose={onclose} onBeforeClose={() => !adding && !list.busy} size="medium">
  <div class="manager-body" data-category-manager={list.kind}>
    <p class="hint intro">
      Add your own categories, change their names and icons, or delete them. Every change is saved straight away.
    </p>
    <!-- Can't read is never shown as an empty list (the page's own LoadError is under this dialog). -->
    {#if loadError}
      <LoadError what="the categories" error={loadError} stale={list.loaded} retryLabel="Retry the categories" {onretry} />
    {/if}
    {#if notice}{@render notice()}{/if}
    <YourCategories {...list} bind:adding />
  </div>
</Modal>

<style>
  .manager-body {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }

  .intro {
    margin: 0 0 1rem;
  }
</style>
