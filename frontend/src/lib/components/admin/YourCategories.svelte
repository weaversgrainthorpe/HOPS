<script lang="ts">
  /**
   * THE "Your … categories" section (owner ruling, Task 74): Settings › Icons, Settings › Backgrounds and
   * Settings › Discovery › Detectors draw exactly this, and only the data differs. Your own categories,
   * each with what it holds, Rename (CategoryRenameForm) and Delete (the page's CategoryDeleteDialog, with
   * the in-use question and Locate); the "Add a category" form (CategoryAddForm, which the pickers draw
   * too); the hint; and every failure. The heading names the kind ("Your detector categories"), so the
   * three are never mixed up. A category has no icon to choose: yours all show the one folder icon.
   */
  import Icon from '@iconify/svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import CategoryRenameForm from '$lib/components/admin/CategoryRenameForm.svelte';
  import CategoryAddForm from '$lib/components/admin/CategoryAddForm.svelte';
  import EmptyState from '$lib/components/shared/EmptyState.svelte';

  type Category = { id: string; name: string };

  interface Props {
    /** Which page's categories: the heading says "Your <kind> categories". */
    kind: 'detector' | 'icon' | 'background';
    /** Your own categories, in the order to list them. */
    categories: readonly Category[];
    /** Every category's name, built-in ones too: a new name must not be one of them (any case). */
    takenNames: readonly string[];
    /** How many things each category holds. */
    counts: ReadonlyMap<string, number>;
    /** What a category holds: { one: 'icon', many: 'icons' }. */
    noun: { one: string; many: string };
    /** The list has been read (the section shows Loading… until then, nothing when it failed). */
    loaded: boolean;
    loadFailed: boolean;
    /** There are built-in categories (the hint saying they can't be changed is shown). */
    hasBuiltIns: boolean;
    /** A category is being deleted. */
    busy?: boolean;
    /** Adds a category called `name` and reloads what lists it; a failure throws. */
    create: (name: string) => Promise<string | void>;
    /** Renames one (CategoryRenameForm's `rename`); the icon category's by default. */
    rename?: (id: string, name: string) => Promise<void>;
    /** Delete was pressed for `c`. */
    ondelete: (c: Category) => void;
    /** The row's count line, instead of "n icons". */
    countText?: (c: Category) => string;
  }

  let {
    kind, categories, takenNames, counts, noun, loaded, loadFailed, hasBuiltIns, busy = false, create, rename, ondelete, countText
  }: Props = $props();

  let renamingId = $state<string | null>(null);

  const count = (n: number) => `${n} ${n === 1 ? noun.one : noun.many}`;
  const countOf = (c: Category) => (countText ? countText(c) : count(counts.get(c.id) ?? 0));
  const title = $derived(`Your ${kind} categories`);
</script>

<section class="block" aria-labelledby="categories-heading">
  <h3 id="categories-heading" class="sub-title" data-categories-kind={kind}>{title}</h3>
  {#if loaded}
    {#if categories.length === 0}
      <EmptyState text="No categories of your own yet. Add one below." />
    {:else}
      <ul class="cat-list" class:stale-data={loadFailed} aria-label={title}>
        {#each categories as c (c.id)}
          <li class="cat-row">
            {#if renamingId === c.id}
              <CategoryRenameForm category={c} {rename} onDone={() => (renamingId = null)} />
            {:else}
              <span class="cat-icon" aria-hidden="true"><Icon icon="mdi:folder" width="18" /></span>
              <span class="cat-name">{c.name}</span>
              <span class="cat-count">{countOf(c)}</span>
              <span class="cat-actions">
                <!-- Labelled small buttons, as Your icons' rows (a short row of two or three actions). -->
                <ActionButton action="rename" small onclick={() => (renamingId = c.id)} ariaLabel={`Rename category ${c.name}`} />
                <ActionButton action="delete" small onclick={() => ondelete(c)} disabled={busy} ariaLabel={`Delete category ${c.name}`} />
              </span>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
    <CategoryAddForm {takenNames} {create} spaced={categories.length === 0} />
    {#if hasBuiltIns}
      <p class="hint">Built-in categories can't be renamed or deleted, but you can use them.</p>
    {/if}
  {:else if !loadFailed}
    <p class="muted">Loading…</p>
  {/if}
</section>

<style>
  .block {
    margin-bottom: 1.75rem;
  }

  .muted {
    color: var(--text-secondary);
  }


  .cat-actions {
    display: flex;
    flex-wrap: wrap;
    margin-left: auto;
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
    flex: 1 1 4rem;
    min-width: 0;
    color: var(--text-primary);
    overflow-wrap: anywhere;
  }

  .cat-icon {
    display: inline-flex;
    color: var(--text-secondary);
  }


  .cat-count {
    flex: 0 1 auto;
    min-width: 0;
    text-align: right;
    color: var(--text-secondary);
    font-size: var(--font-small);
  }

  /* One rule for all three pages: the name and the buttons always share a line; the count sits
     between them, and in a narrow list (below 36rem) it goes on its own line under the name. */
  .cat-list {
    container-type: inline-size;
  }

  @container (max-width: 36rem) {
    .cat-count {
      order: 3;
      flex-basis: 100%;
      text-align: left;
    }
  }
</style>
