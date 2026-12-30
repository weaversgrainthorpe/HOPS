<script lang="ts">
  /**
   * THE category list (owner rulings Task 74, AI3, Task 82 and Task 96), drawn only inside THE Manage
   * categories dialog (CategoryManagerDialog) of Settings › Icons, Settings › Backgrounds and Settings ›
   * Discovery › Detectors: the three draw exactly this, and only the data differs. Your own categories,
   * each with its own icon if it has one (a stored picture drawn as an image; with no icon, an empty
   * space as wide as one, so the names line up), what it holds, Edit… (CategoryEditDialog: Name and
   * Icon) and Delete (the page's CategoryDeleteDialog, with the in-use question); the "Add a category"
   * form (CategoryAddForm: one row, Name and Add category), after which Edit… opens straight away on the
   * new category so its icon can be chosen (Task 85; Cancel leaves it with no icon, Task 87); then the
   * built-in categories, read-only (icon and name, no buttons), and the hint; and every failure. The
   * dialog's title names the kind ("Icon categories"), so the three lists are never mixed up: they are
   * independent, and every category, of every kind, can have its own icon (optional).
   */
  import { tick } from 'svelte';
  import Icon from '@iconify/svelte';
  import { drawnIconName } from '#lib/icons/iconSets.ts';
  import ActionButton from '#lib/components/shared/ActionButton.svelte';
  import CategoryEditDialog from '#lib/components/admin/CategoryEditDialog.svelte';
  import CategoryAddForm from '#lib/components/admin/CategoryAddForm.svelte';
  import EmptyState from '#lib/components/shared/EmptyState.svelte';
  import { iconSrc, showChosenIcon } from '#lib/utils/packagedIcon.ts';
  import { themeBackdrop } from '#lib/stores/themeBackdrop.ts';
  import { markRow } from '#lib/utils/revealRow.ts';
  import type { CategoryKind } from '#lib/icons/categoryIcon.ts';
  import type { PictureEntry } from '#lib/generated/wire.ts';
  import { drawnIcon } from '#lib/icons/iconPointer.ts';
  import { countWords } from '#lib/utils/formatCount.ts';

  /**
   * A category: its icon is `entry`, the draft entry (`ref` "" when none is chosen), on all three pages since phase
   * 3.7b b13 moved Discovery's categories to the tables. (The stored-string branch, `icon`, has no caller left; it
   * goes when the oneCategoriesWay guard stops requiring it, a guard change the owner approves.)
   */
  type Category = { id: string; name: string; entry?: PictureEntry };

  interface Props {
    /** Which page's categories (Edit category's icon editor names it). */
    kind: CategoryKind;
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
    /** The built-in categories, in the order to list them: shown read-only, with the hint saying they can't be changed. */
    builtIns: readonly Category[];
    /** A category to mark once the list shows (the address's `&category=`, from an in-use question's Locate). */
    reveal?: string;
    /** A category is being deleted. */
    busy?: boolean;
    /** Out: a category is being added (CategoryAddForm). */
    adding?: boolean;
    /** Adds a category called `name`, with no icon; resolves to the new category's id. A failure throws. */
    create: (name: string) => Promise<string>;
    /** Reads what lists the categories again, after an add or an edit; a failed read throws. */
    reload: () => Promise<void>;
    /** Saves Edit…'s changes (the name, the icon or both; icon "" is No icon); a failure throws. */
    save: (id: string, change: { name?: string; icon?: string }) => Promise<void>;
    /** Delete was pressed for `c`. */
    ondelete: (c: Category) => void;
    /** The row's count line, instead of "n icons". */
    countText?: (c: Category) => string;
  }

  let {
    kind, categories, takenNames, counts, noun, loaded, loadFailed, builtIns, reveal = '', busy = false, adding = $bindable(false), create, reload, save, ondelete,
    countText
  }: Props = $props();

  let editing = $state<Category | null>(null);
  // A category was added but isn't in the reloaded list, so its Edit… couldn't open (never silent).
  let addedMissing = $state('');

  // After Add category: THE Edit category dialog opens on the new one (Task 85), to choose its icon.
  async function added(c: { name: string; id: string }) {
    addedMissing = '';
    await tick();
    const made = categories.find((x) => x.id === c.id);
    if (made) editing = made;
    else addedMissing = `"${c.name}" was added, but it isn't in the list below, so its icon can't be chosen yet. Reload the page, then use Edit… on it.`;
  }

  const count = (n: number) => countWords(n, noun.one, noun.many);
  const countOf = (c: Category) => (countText ? countText(c) : count(counts.get(c.id) ?? 0));
  // The category the address names is marked when the list first shows it (THE row mark, revealRow), and
  // again whenever the address names another one while the dialog is open.
  let revealedId = '';
  $effect(() => {
    if (!reveal || reveal === revealedId || !loaded) return;
    if (![...categories, ...builtIns].some((c) => c.id === reveal)) return;
    revealedId = reveal;
    void markRow(`[data-category-row="${reveal.replace(/["\\]/g, '\\$&')}"]`);
  });
  // Pictures that failed to load (as the icon and picture lists keep theirs): shown as the unavailable mark.
  let brokenPictures = $state<Record<string, true>>({});
</script>

{#snippet catIcon(c: Category)}
  {@const d = c.entry ? drawnIcon(c.entry.ref, [[c.entry]]) : null}
  {@const stored = c.entry ? c.entry.ref : ''}
  {@const f = d ? { icon: d.missing ? undefined : d.name, iconUrl: d.address } : { icon: undefined, iconUrl: undefined }}
  {#if !f.icon && !f.iconUrl}
    <!-- No icon (Task 87: a category's icon is optional): no picture, nothing for screen readers, but a
         space as wide as an icon, so the names still line up. -->
    <span class="cat-icon" aria-hidden="true" data-category-icon="" data-no-icon></span>
  {:else if f.iconUrl && brokenPictures[f.iconUrl]}
    <!-- The picture couldn't be loaded (deleted, or its file lost): still flagged, with the plain
         unavailable mark, "Icon unavailable", as Settings › Icons and Settings › Backgrounds mark a
         picture that won't load. -->
    <span class="cat-icon unavailable" role="img" aria-label="Icon unavailable" title="Icon unavailable" data-category-icon={stored} data-picture-unavailable>
      <Icon icon="mdi:image-off-outline" width="18" />
    </span>
  {:else}
    <span class="cat-icon" aria-hidden="true" data-category-icon={stored}>
      {#if f.iconUrl}
        {@const url = f.iconUrl}
        <img src={iconSrc(url, $themeBackdrop)} alt="" width="18" height="18" onerror={(e) => { if (!showChosenIcon(e.currentTarget as HTMLImageElement, url)) brokenPictures = { ...brokenPictures, [url]: true }; }} />
      {:else}<Icon icon={drawnIconName(f.icon)} width="18" />{/if}
    </span>
  {/if}
{/snippet}

<section aria-labelledby="categories-heading" data-categories-kind={kind}>
  <h3 id="categories-heading" class="sub-title">Your categories</h3>
  {#if loaded}
    {#if categories.length === 0}
      <EmptyState text="No categories of your own yet. Add one below." />
    {:else}
      <ul class="cat-list" class:stale-data={loadFailed} aria-label="Your categories">
        {#each categories as c (c.id)}
          <li class="cat-row" data-category-row={c.id}>
            {@render catIcon(c)}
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
    <CategoryAddForm {takenNames} {create} {reload} bind:adding spaced={categories.length === 0} onadded={(c) => void added(c)} />
    {#if addedMissing}<p class="field-error" role="alert" data-testid="category-added-missing">{addedMissing}</p>{/if}
    {#if builtIns.length > 0}
      <h3 id="builtin-categories-heading" class="sub-title builtin-title">Built-in categories</h3>
      <!-- Read-only: the same row, with no count and no buttons. -->
      <ul class="cat-list builtin-list" class:stale-data={loadFailed} aria-labelledby="builtin-categories-heading" data-builtin-categories>
        {#each builtIns as c (c.id)}
          <li class="cat-row" data-category-row={c.id}>
            {@render catIcon(c)}
            <span class="cat-name">{c.name}</span>
          </li>
        {/each}
      </ul>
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
    {kind}
    {save}
    {reload}
    onclose={() => (editing = null)}
  />
{/if}

<style>
  .builtin-title {
    margin-top: 1.5rem;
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

  /* Always an icon's width, with or without one, so the names line up. */
  .cat-icon {
    display: inline-flex;
    flex: 0 0 18px;
    width: 18px;
    height: 18px;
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
