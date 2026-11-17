<script lang="ts">
  /**
   * THE "Your categories" section, shared by Settings › Icons and Settings › Backgrounds: your own
   * categories, each with how many icons (or pictures) it holds, Rename (CategoryRenameForm) and
   * Delete (the page's CategoryDeleteDialog); then the New category name form. A name is checked
   * here first (not empty, at most 100 characters, not taken ignoring case) and again by the server;
   * every failure is shown under the form.
   *
   * Settings › Discovery › Detectors uses it too, with icons: each category shows its icon, Add
   * category takes an icon as well as a name (`pickIcon`, the shared icon picker), each row has
   * Change icon (`changeIcon`), its count line says what uses it (`countText`), and the locked
   * built-in categories are listed under the sentence (`builtIns`).
   */
  import Icon from '@iconify/svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import CategoryRenameForm from '$lib/components/admin/CategoryRenameForm.svelte';
  import { toast } from '$lib/stores/toast';
  import { nameProblem } from '$lib/icons/iconManage';
  import { iconSrc } from '$lib/utils/packagedIcon';

  type Category = { id: string; name: string; icon?: string };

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
    create: (name: string, icon: string) => Promise<void>;
    /** Renames one (CategoryRenameForm's `rename`); the icon category's by default. */
    rename?: (id: string, name: string) => Promise<void>;
    /** Delete was pressed for `c`. */
    ondelete: (c: Category) => void;
    /**
     * Categories have icons: opens the shared icon picker on `current` and resolves to the chosen
     * icon (null when cancelled). Add category then takes an icon, passed to `create`.
     */
    pickIcon?: (current: string) => Promise<string | null>;
    /** The icon a new category starts with (when `pickIcon` is given). */
    defaultIcon?: string;
    /** Saves another icon for one of your categories; a failure throws (shown as an error toast). */
    changeIcon?: (id: string, icon: string) => Promise<void>;
    /** The row's count line, instead of "n icons". */
    countText?: (c: Category) => string;
    /** The built-in categories, listed locked under the sentence (with `countText`). */
    builtIns?: readonly Category[];
    /** The sentence's second half, instead of "Every category … is in the Category list at the top of this page." */
    builtInWhere?: string;
  }

  let {
    categories, takenNames, counts, noun, loaded, loadFailed, hasBuiltIns, busy = false, create, rename, ondelete,
    pickIcon, defaultIcon = 'mdi:folder', changeIcon, countText, builtIns, builtInWhere
  }: Props = $props();

  // svelte-ignore state_referenced_locally
  let newIcon = $state(defaultIcon);
  let iconBusyId = $state<string | null>(null);

  let newName = $state('');
  let error = $state('');
  let adding = $state(false);
  let renamingId = $state<string | null>(null);

  const count = (n: number) => `${n} ${n === 1 ? noun.one : noun.many}`;
  const countOf = (c: Category) => (countText ? countText(c) : count(counts.get(c.id) ?? 0));
  const isImage = (icon: string) => icon.startsWith('/') || icon.startsWith('http');

  async function chooseNewIcon() {
    const icon = await pickIcon?.(newIcon);
    if (icon) newIcon = icon;
  }

  async function chooseIconFor(c: Category) {
    if (!changeIcon || !pickIcon) return;
    const icon = await pickIcon(c.icon ?? '');
    if (!icon || icon === c.icon) return;
    iconBusyId = c.id;
    try {
      await changeIcon(c.id, icon);
      toast.success(`Changed the icon of "${c.name}"`);
    } catch (err) {
      toast.error(`Couldn't change the icon of "${c.name}": ${err instanceof Error && err.message ? err.message : 'the request failed'}`);
    } finally {
      iconBusyId = null;
    }
  }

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
      await create(name, newIcon);
      newName = '';
      newIcon = defaultIcon;
      error = '';
      toast.success(`Added category "${name}"`);
    } catch (err) {
      error = `Couldn't add the category: ${err instanceof Error && err.message ? err.message : 'the request failed'}`;
    } finally {
      adding = false;
    }
  }
</script>

{#snippet catIcon(icon: string)}
  <span class="cat-icon" aria-hidden="true">
    {#if !icon}<Icon icon="mdi:folder" width="18" />{:else if isImage(icon)}<img src={iconSrc(icon)} alt="" width="18" height="18" />{:else}<Icon {icon} width="18" />{/if}
  </span>
{/snippet}

<section class="block" aria-labelledby="categories-heading">
  <h3 id="categories-heading" class="sub-title">Your categories</h3>
  {#if loaded}
    {#if categories.length === 0}
      <p class="muted">You haven't added any categories yet.</p>
    {:else}
      <ul class="cat-list" aria-label="Your categories">
        {#each categories as c (c.id)}
          <li class="cat-row">
            {#if renamingId === c.id}
              <CategoryRenameForm category={c} {rename} onDone={() => (renamingId = null)} />
            {:else}
              {#if pickIcon}{@render catIcon(c.icon ?? '')}{/if}
              <span class="cat-name">{c.name}</span>
              <span class="cat-count">{countOf(c)}</span>
              <span class="cat-actions">
                {#if changeIcon && pickIcon}
                  <button type="button" class="btn-secondary btn-icon" onclick={() => void chooseIconFor(c)} disabled={iconBusyId === c.id} aria-label={`Change the icon of category ${c.name}`} title="Change icon"><Icon icon="mdi:image-edit-outline" width="18" /></button>
                {/if}
                <button type="button" class="btn-secondary btn-icon" onclick={() => (renamingId = c.id)} aria-label={`Rename category ${c.name}`} title="Rename"><Icon icon="mdi:pencil" width="18" /></button>
                <ActionButton action="delete" iconOnly onclick={() => ondelete(c)} disabled={busy} ariaLabel={`Delete category ${c.name}`} />
              </span>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
    <form class="add-cat" onsubmit={add}>
      {#if pickIcon}
        <div class="field">
          <span>Icon</span>
          <button type="button" class="btn-secondary icon-choose" onclick={() => void chooseNewIcon()} aria-label="Choose the new category's icon" title="Choose icon">{@render catIcon(newIcon)}</button>
        </div>
      {/if}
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
        Built-in categories can't be renamed or deleted, but your {noun.many} can go in them.
        {#if builtInWhere}{builtInWhere}{:else}Every category, with how many {noun.many} it holds, is in the Category list at the top of this page.{/if}
      </p>
    {/if}
    {#if builtIns && builtIns.length > 0}
      <details class="builtins">
        <summary>Built-in categories ({builtIns.length})</summary>
        <ul class="cat-list" aria-label="Built-in categories">
          {#each builtIns as c (c.id)}
            <li class="cat-row" data-locked>
              {#if pickIcon}{@render catIcon(c.icon ?? '')}{/if}
              <span class="cat-name">{c.name}</span>
              <span class="cat-count">{countOf(c)}</span>
              <span class="cat-lock" title="Built-in: can't be renamed, given another icon or deleted"><Icon icon="mdi:lock-outline" width="18" /><span class="sr-only">Built-in, locked</span></span>
            </li>
          {/each}
        </ul>
      </details>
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

  .cat-icon {
    display: inline-flex;
    color: var(--text-secondary);
  }

  .cat-icon img {
    object-fit: contain;
  }

  .icon-choose {
    min-height: 2.4rem;
    min-width: 2.4rem;
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }

  .cat-lock {
    display: inline-flex;
    color: var(--text-secondary);
  }

  .builtins summary {
    cursor: pointer;
    color: var(--text-secondary);
    font-size: 0.9rem;
    margin: 0.5rem 0;
  }

  .cat-count {
    color: var(--text-secondary);
    font-size: 0.85rem;
  }
</style>
