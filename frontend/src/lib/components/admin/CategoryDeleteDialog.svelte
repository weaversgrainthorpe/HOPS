<script lang="ts">
  import { errorReason, errorReasonShort } from '#lib/utils/errors.ts';
  /**
   * THE "delete a category" flow, shared by Settings › Icons and Settings › Backgrounds
   * (PictureCategoryManager) and Settings › Discovery:
   *   - an empty category: the shared delete question (Delete "X"?), once;
   *   - one that holds icons or pictures: a dialog asking where they go ("Move icons and delete").
   *     They are never deleted with it, and never moved without being asked.
   * If it gained some since the list was read, the server refuses (CategoryNotEmptyError) and the
   * dialog opens with the server's count. Every failure is shown: in the open dialog, or as an error
   * toast when no dialog is open.
   */
  import ActionButton from '#lib/components/shared/ActionButton.svelte';
  import Modal from '#lib/components/shared/Modal.svelte';
  import CategorySelect from '#lib/components/shared/CategorySelect.svelte';
  import { toast } from '#lib/stores/toast.ts';
  import { confirm } from '#lib/stores/confirmModal.ts';
  import { CategoryNotEmptyError } from '#lib/utils/api.ts';
  import { countWords } from '#lib/utils/formatCount.ts';

  type Category = { id: string; name: string };

  interface Props {
    /** Every category (the dialog offers the others as where the contents go). */
    categories: readonly Category[];
    /** The Category list's first entries (CategorySelect). */
    firstIds?: readonly string[];
    /** What a category holds: { one: 'icon', many: 'icons' }. */
    noun: { one: string; many: string };
    /** "icon category", "background category": the empty category's question. */
    kind: string;
    /** Where the contents go by default (the built-in Uploads category's id). */
    defaultTarget: string;
    /** Deletes it (moving its contents to `moveTo` when given); a failure throws. */
    deleteCategory: (id: string, moveTo: string) => Promise<void>;
    /** Reads what lists the categories again, after a delete; a failed read may throw (the category was deleted: the toast says so). */
    reload: () => Promise<void>;
    /** True while a category is being deleted. */
    busy?: boolean;
    /**
     * The dialog's first sentence for a category holding `count`, instead of '"X" has n icons. Icons
     * are never deleted with their category: choose where they go.' (Discovery says what uses it.)
     */
    describe?: (category: Category, count: number) => string;
    /**
     * Words for a category whose contents aren't one kind of thing (Discovery: detectors
     * and scan results): the button ("Move them and delete"), the field ("Move what
     * uses it to"), the empty category's sentence ("This category isn't used yet.") and what moved
     * in the toast ("what used it"). Default: from `noun` ("Move icons and delete", "Move its icons to").
     */
    words?: { move: string; field: string; empty: string; moved: string };
  }

  let { categories, firstIds, noun, kind, defaultTarget, deleteCategory, reload, busy = $bindable(false), describe, words }: Props = $props();

  const moveLabel = $derived(words?.move ?? `Move ${noun.many} and delete`);
  const fieldLabel = $derived(words?.field ?? `Move its ${noun.many} to`);
  const emptyText = $derived(words?.empty ?? `This ${kind} has no ${noun.many}.`);
  const movedWhat = $derived(words?.moved ?? `its ${noun.many}`);

  const categoryName = (id: string) => categories.find((c) => c.id === id)?.name ?? id;
  const capital = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);
  // Where its contents go by default: Uploads, else the first other category.
  const moveTarget = (fromId: string) =>
    (fromId !== defaultTarget && categories.some((x) => x.id === defaultTarget)
      ? defaultTarget
      : categories.find((x) => x.id !== fromId)?.id) ?? '';

  let open = $state<{ category: Category; count: number } | null>(null);
  let target = $state('');
  let error = $state('');

  /**
   * Start deleting `c`, which holds `count` icons or pictures as far as the caller knows. `unknown`:
   * the caller couldn't count them (the question says so; the server still refuses, and this dialog
   * then asks where they go, if it holds any).
   */
  export async function remove(c: Category, count: number, unknown = false) {
    if (count > 0 && !unknown) {
      open = { category: c, count };
      target = moveTarget(c.id);
      error = '';
      return;
    }
    const ok = await confirm({
      title: `Delete "${c.name}"?`,
      message: unknown
        ? `HOPS couldn't count what uses it. If anything does, you'll be asked where it goes. This can't be undone.`
        : `${emptyText} This can't be undone.`,
      confirmText: 'Delete',
      confirmStyle: 'danger'
    });
    if (!ok) return;
    await run(c, '');
  }

  async function run(c: Category, moveTo: string) {
    busy = true;
    try {
      await deleteCategory(c.id, moveTo);
    } catch (err) {
      if (err instanceof CategoryNotEmptyError) {
        // It gained some since the list was read: ask where they go.
        open = { category: c, count: err.count };
        target = moveTarget(c.id);
        error = '';
      } else if (open) {
        error = `Couldn't delete the category: ${errorReason(err)}`;
      } else {
        toast.error(`Couldn't delete "${c.name}": ${errorReason(err)}`);
      }
      busy = false;
      return;
    }
    // It was deleted: from here on, never "Couldn't delete" (as CategoryAddForm).
    open = null;
    const done = moveTo ? `Deleted "${c.name}"; ${movedWhat} moved to "${categoryName(moveTo)}"` : `Deleted "${c.name}"`;
    try {
      await reload();
      toast.success(done);
    } catch (err) {
      toast.warning(`${done}, but the list couldn't be reloaded: ${errorReasonShort(errorReason(err))}. Reload the page to see the list as it is now.`);
    } finally {
      busy = false;
    }
  }
</script>

{#if open}
  {@const cd = open}
  <Modal id="category-delete" title={`Delete "${cd.category.name}"?`} titleIcon="mdi:alert-circle-outline" onClose={() => (open = null)} onBeforeClose={() => !busy} size="small" initialFocus=".close-btn">
    <form id="category-delete-form" class="dialog-form" onsubmit={(e) => { e.preventDefault(); void run(cd.category, target); }}>
      <p>{describe ? describe(cd.category, cd.count) : `"${cd.category.name}" has ${countWords(cd.count, noun.one, noun.many)}. ${capital(noun.many)} are never deleted with their category: choose where they go.`}</p>
      <div class="field">
        <label for="category-delete-target">{fieldLabel}</label>
        <CategorySelect id="category-delete-target" categories={categories.filter((c) => c.id !== cd.category.id)} {firstIds} bind:value={target} />
      </div>
      {#if error}<p class="field-error" role="alert">{error}</p>{/if}
    </form>
    {#snippet footer()}
      <ActionButton action="cancel" onclick={() => (open = null)} disabled={busy} />
      <ActionButton action="delete" label={moveLabel} type="submit" form="category-delete-form" {busy} disabled={!target} />
    {/snippet}
  </Modal>
{/if}

<style>
  .field {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    font-size: var(--font-small);
    color: var(--text-secondary);
  }

  .field :global(select) {
    min-width: 0;
  }
</style>
