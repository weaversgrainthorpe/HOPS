<script lang="ts">
  /**
   * THE "Your categories" section, shared by Settings › Icons and Settings › Backgrounds: your own
   * categories, each with how many icons (or pictures) it holds, Rename (CategoryRenameForm) and
   * Delete (the page's CategoryDeleteDialog); then the New category name form. A name is checked
   * here first (not empty, at most 100 characters, not taken ignoring case) and again by the server;
   * every failure is shown under the form.
   */
  import Icon from '@iconify/svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import CategoryRenameForm from '$lib/components/admin/CategoryRenameForm.svelte';
  import { toast } from '$lib/stores/toast';
  import { nameProblem } from '$lib/icons/iconManage';

  type Category = { id: string; name: string };

  interface Props {
    /** Your own categories, in the order to list them. */
    categories: readonly Category[];
    /** Every category's name, built-in ones too: a new name must not be one of them (any case). */
    takenNames: readonly string[];
    /** How many icons or pictures each category holds. */
    counts: ReadonlyMap<string, number>;
    /** What a category holds: { one: 'icon', many: 'icons' }. */
    noun: { one: string; many: string };
    /** The list has been read (the section shows Loading… until then, nothing when it failed). */
    loaded: boolean;
    loadFailed: boolean;
    /** There are built-in categories (the sentence saying they can't be changed is shown). */
    hasBuiltIns: boolean;
    /** A category is being deleted. */
    busy?: boolean;
    /** Adds a category called `name` and reloads what lists it; a failure throws. */
    create: (name: string) => Promise<void>;
    /** Renames one (CategoryRenameForm's `rename`); the icon category's by default. */
    rename?: (id: string, name: string) => Promise<void>;
    /** Delete was pressed for `c`. */
    ondelete: (c: Category) => void;
  }

  let { categories, takenNames, counts, noun, loaded, loadFailed, hasBuiltIns, busy = false, create, rename, ondelete }: Props = $props();

  let newName = $state('');
  let error = $state('');
  let adding = $state(false);
  let renamingId = $state<string | null>(null);

  const count = (n: number) => `${n} ${n === 1 ? noun.one : noun.many}`;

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
    try {
      await create(name);
      newName = '';
      error = '';
      toast.success(`Added category "${name}"`);
    } catch (err) {
      error = `Couldn't add the category: ${err instanceof Error && err.message ? err.message : 'the request failed'}`;
    } finally {
      adding = false;
    }
  }
</script>

<section class="block" aria-labelledby="categories-heading">
  <h3 id="categories-heading" class="sub-title">Your categories</h3>
  {#if loaded}
    {#if categories.length === 0}
      <p class="muted">You haven't added any categories yet.</p>
    {:else}
      <ul class="cat-list" aria-label="Your categories">
        {#each categories as c (c.id)}
          {@const n = counts.get(c.id) ?? 0}
          <li class="cat-row">
            {#if renamingId === c.id}
              <CategoryRenameForm category={c} {rename} onDone={() => (renamingId = null)} />
            {:else}
              <span class="cat-name">{c.name}</span>
              <span class="cat-count">{count(n)}</span>
              <span class="cat-actions">
                <button type="button" class="btn-secondary btn-icon" onclick={() => (renamingId = c.id)} aria-label={`Rename category ${c.name}`} title="Rename"><Icon icon="mdi:pencil" width="18" /></button>
                <ActionButton action="delete" iconOnly onclick={() => ondelete(c)} disabled={busy} ariaLabel={`Delete category ${c.name}`} />
              </span>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
    <form class="add-cat" onsubmit={add}>
      <label class="field grow">
        <span>New category name</span>
        <input type="text" bind:value={newName} maxlength="100" autocomplete="off" />
      </label>
      <div class="field">
        <span aria-hidden="true">&nbsp;</span>
        <ActionButton action="add" type="submit" label="Add category" busy={adding} />
      </div>
    </form>
    {#if error}<p class="field-error" role="alert">{error}</p>{/if}
    {#if hasBuiltIns}
      <p class="muted small">
        Built-in categories can't be renamed or deleted, but your {noun.many} can go in them. Every category, with how many {noun.many} it
        holds, is in the Category list at the top of this page.
      </p>
    {/if}
  {:else if !loadFailed}
    <p class="muted">Loading…</p>
  {/if}
</section>

<style>
  .block {
    margin-bottom: 1.75rem;
  }

  .add-cat {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    gap: 0.75rem 1rem;
    margin-bottom: 1rem;
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    font-size: 0.85rem;
    color: var(--text-secondary);
  }

  .field.grow {
    flex: 1 1 14rem;
  }

  .field input {
    min-width: 0;
    box-sizing: border-box;
    min-height: 2.4rem;
  }

  .muted {
    color: var(--text-secondary);
  }

  .small {
    font-size: 0.85rem;
  }

  .field-error {
    margin: 0.25rem 0 0;
    font-size: 0.875rem;
    color: var(--color-error-text);
  }

  .cat-actions {
    display: flex;
    gap: 0.35rem;
  }

  .cat-list {
    list-style: none;
    margin: 0 0 1rem;
    padding: 0;
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
  }

  .cat-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem 1rem;
    padding: 0.5rem 0.75rem;
    border-bottom: 1px solid var(--border);
  }

  .cat-row:last-child {
    border-bottom: none;
  }

  .cat-name {
    flex: 1 1 10rem;
    color: var(--text-primary);
    overflow-wrap: anywhere;
  }

  .cat-count {
    color: var(--text-secondary);
    font-size: 0.85rem;
  }
</style>
