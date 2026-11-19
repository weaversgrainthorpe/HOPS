<script lang="ts">
  /**
   * THE "Your … categories" section (owner rulings Task 74 and AI3): Settings › Icons, Settings ›
   * Backgrounds and Settings › Discovery › Detectors draw exactly this, and only the data differs. Your
   * own categories, each with its icon, what it holds, Edit… (CategoryEditDialog: Name, and Icon for a
   * detector category) and Delete (the page's CategoryDeleteDialog, with the in-use question and Locate);
   * the "Add a category" form (CategoryAddForm, which the pickers draw too); the hint; and every failure.
   * The heading names the kind ("Your detector categories"), so the three are never mixed up. Detector
   * categories have an icon of their own (`withIcon`); icon and background categories show the folder.
   */
  import Icon from '@iconify/svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import CategoryEditDialog from '$lib/components/admin/CategoryEditDialog.svelte';
  import CategoryAddForm from '$lib/components/admin/CategoryAddForm.svelte';
  import EmptyState from '$lib/components/shared/EmptyState.svelte';
  import { iconSrc } from '$lib/utils/packagedIcon';
  import { splitOneIcon } from '$lib/icons/oneIcon';
  import { updateIconCategory } from '$lib/utils/api';
  import { loadIconLibrary } from '$lib/icons/iconLibrary';

  type Category = { id: string; name: string; icon?: string };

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
    /** Adds a category called `name` (with `icon` when `withIcon`) and reloads what lists it; a failure throws. */
    create: (name: string, icon: string) => Promise<string | void>;
    /** Saves Edit…'s changes and reloads what lists it; a failure throws. An icon category's by default. */
    save?: (id: string, change: { name?: string; icon?: string }) => Promise<void>;
    /** Your categories have an icon of their own (detector categories): shown, asked for and edited. */
    withIcon?: boolean;
    /** Delete was pressed for `c`. */
    ondelete: (c: Category) => void;
    /** The row's count line, instead of "n icons". */
    countText?: (c: Category) => string;
  }

  let {
    kind, categories, takenNames, counts, noun, loaded, loadFailed, hasBuiltIns, busy = false, create, save, withIcon = false, ondelete, countText
  }: Props = $props();

  const saveIconCategory = async (id: string, change: { name?: string }) => {
    if (change.name !== undefined) await updateIconCategory(id, { name: change.name });
    await loadIconLibrary();
  };

  let editing = $state<Category | null>(null);

  const count = (n: number) => `${n} ${n === 1 ? noun.one : noun.many}`;
  const countOf = (c: Category) => (countText ? countText(c) : count(counts.get(c.id) ?? 0));
  const title = $derived(`Your ${kind} categories`);
  const FOLDER = 'mdi:folder';
</script>

{#snippet catIcon(stored: string)}
  {@const f = splitOneIcon(stored)}
  <span class="cat-icon" aria-hidden="true" data-category-icon={stored}>
    {#if f.iconUrl}<img src={iconSrc(f.iconUrl)} alt="" width="18" height="18" />{:else}<Icon icon={f.icon || FOLDER} width="18" />{/if}
  </span>
{/snippet}

<section class="block" aria-labelledby="categories-heading">
  <h3 id="categories-heading" class="sub-title" data-categories-kind={kind}>{title}</h3>
  {#if loaded}
    {#if categories.length === 0}
      <EmptyState text="No categories of your own yet. Add one below." />
    {:else}
      <ul class="cat-list" class:stale-data={loadFailed} aria-label={title}>
        {#each categories as c (c.id)}
          <li class="cat-row">
            {@render catIcon(withIcon ? c.icon || FOLDER : FOLDER)}
            <span class="cat-name">{c.name}</span>
            <span class="cat-count">{countOf(c)}</span>
            <span class="cat-actions">
              <!-- Labelled small buttons, as Your icons' rows (a short row of two actions). -->
              <ActionButton action="edit" small onclick={() => (editing = c)} ariaLabel={`Edit category ${c.name}`} />
              <ActionButton action="delete" small onclick={() => ondelete(c)} disabled={busy} ariaLabel={`Delete category ${c.name}`} />
            </span>
          </li>
        {/each}
      </ul>
    {/if}
    <CategoryAddForm {takenNames} {create} {withIcon} spaced={categories.length === 0} />
    {#if hasBuiltIns}
      <p class="hint">Built-in categories can't be changed or deleted, but you can use them.</p>
    {/if}
  {:else if !loadFailed}
    <p class="muted">Loading…</p>
  {/if}
</section>

{#if editing}
  <CategoryEditDialog
    category={editing}
    takenNames={takenNames}
    {withIcon}
    save={save ?? saveIconCategory}
    onclose={() => (editing = null)}
  />
{/if}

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

  .cat-icon img {
    object-fit: contain;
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
