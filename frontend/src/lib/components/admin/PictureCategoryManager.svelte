<script lang="ts">
  /**
   * Manage categories on Settings › Icons and on Settings › Backgrounds: THE Manage categories dialog
   * (CategoryManagerDialog, decision 15, tenet 12) over the category tables (GET /api/icon-categories or
   * /api/backgrounds/categories), so the two look and work exactly alike; only the kind differs. Your categories
   * with Edit… (name and icon) and Delete (where its contents go first), Add category, then HOPS's built-in ones.
   * Every change is saved as it is made; closing it is the page's cue to read its list again.
   */
  import { onMount } from 'svelte';
  import CategoryManagerDialog from '#lib/components/admin/CategoryManagerDialog.svelte';
  import CategoryDeleteDialog from '#lib/components/admin/CategoryDeleteDialog.svelte';
  import { getPictureCategories, addPictureCategory, editPictureCategory, deletePictureCategory, type PictureKind } from '#lib/utils/api.ts';
  import type { ListCategory } from '#lib/generated/wire.ts';
  import { errorReason } from '#lib/utils/errors.ts';
  import { FIRST_CATEGORIES, PICTURE_WORDS, UPLOADS_CATEGORY } from '#lib/pictures/pictureList.ts';
  import { sortedCategories } from '#lib/utils/categoryOrder.ts';

  interface Props {
    kind: PictureKind;
    /** A category to mark once the list shows (the address's `&category=`). */
    reveal?: string;
    onclose: () => void;
  }

  let { kind, reveal = '', onclose }: Props = $props();

  const words = $derived(PICTURE_WORDS[kind]);
  let all = $state<ListCategory[]>([]);
  let loaded = $state(false);
  let loadError = $state('');
  let busy = $state(false);
  let deleter = $state<CategoryDeleteDialog | null>(null);

  async function load(): Promise<void> {
    try {
      all = (await getPictureCategories(kind)).categories;
      loaded = true;
      loadError = '';
    } catch (e) {
      loadError = errorReason(e);
    }
  }

  /** Reads them again after a change; a failed read throws, so the change's own dialog says so. */
  async function reload(): Promise<void> {
    await load();
    if (loadError) throw new Error(loadError);
  }

  onMount(() => void load());

  // A category as the list draws it: its ref, its name, and its icon as the draft entry it is.
  const row = (c: ListCategory) => ({ id: c.ref, name: c.name, entry: c.icon });
  const mine = $derived(all.filter((c) => !c.builtIn).map(row));
  // HOPS's own in the one order of every category list (Uploads first, then A–Z: #lib/utils/categoryOrder).
  const builtIns = $derived(sortedCategories(all.filter((c) => c.builtIn).map(row), FIRST_CATEGORIES[kind]));
  const counts = $derived(new Map(all.map((c) => [c.ref, c.count])));
  // Uploads first in the "where its contents go" list, as everywhere an upload's category is offered.
  const UPLOADS = $derived(UPLOADS_CATEGORY[kind]);
</script>

<CategoryManagerDialog
  {kind}
  categories={mine}
  takenNames={all.map((c) => c.name)}
  {counts}
  noun={{ one: words.one, many: words.many }}
  {loaded}
  loadFailed={!!loadError}
  {builtIns}
  {reveal}
  {busy}
  create={(name) => addPictureCategory(kind, { name })}
  {reload}
  save={async (ref, change) => {
    await editPictureCategory(kind, ref, change);
    await reload();
  }}
  ondelete={(c) => void deleter?.remove(c, counts.get(c.id) ?? 0, !loaded)}
  {onclose}
  {loadError}
  onretry={load}
/>

<CategoryDeleteDialog
  bind:this={deleter}
  bind:busy
  categories={all.map(row)}
  firstIds={[UPLOADS]}
  noun={{ one: words.one, many: words.many }}
  kind={`${words.one} category`}
  defaultTarget={UPLOADS}
  deleteCategory={async (ref, moveTo) => {
    await deletePictureCategory(kind, ref, moveTo);
  }}
  {reload}
/>
