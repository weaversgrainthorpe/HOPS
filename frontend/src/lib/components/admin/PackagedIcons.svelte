<script lang="ts">
  import { iconSrc } from '$lib/utils/packagedIcon';
  import { onDestroy, onMount, untrack } from 'svelte';
  import Icon, { iconLoaded, listIcons, loadIcons } from '@iconify/svelte';
  import Button from '$lib/components/shared/Button.svelte';
  import { toast } from '$lib/stores/toast';
  import { iconLibrary } from '$lib/icons/iconLibrary';
  import { loadIconNames } from '$lib/icons/iconNames';
  import { sortByUse, usedByLine, type IconSort, type IconUsage } from '$lib/icons/iconManage';
  import UsageGroup from '$lib/components/shared/UsageGroup.svelte';
  import Pager from '$lib/components/shared/Pager.svelte';
  import PreviewThumb from '$lib/components/shared/PreviewThumb.svelte';
  import { readPageSize } from '$lib/utils/pager';
  import { iconPlace } from '$lib/usage/places';
  import {
    buildPackagedPool,
    packagedUses,
    paginate,
    searchPackaged,
    SOURCE_LABEL,
    SOURCE_ORDER,
    type PackagedIcon,
    type PackagedInfo,
    type PackagedSource
  } from '$lib/icons/packagedIcons';
  import { SuggestionPreviewLoader } from '$lib/utils/suggestionPreview';
  import { copyText } from '$lib/utils/clipboard';

  // Settings › Icons › Packaged icons: read-only. The page's one Search, Category and Sort by (at the
  // top of Settings › Icons, shared with Your icons) across everything that ships with HOPS (Dashboard
  // Icons, the preset library, Material Design and Simple Icons), this section's own Source filter,
  // and one page of results at a time (the shared pager, rows per page remembered in this browser). Offline icons draw at once; an online-only name is fetched
  // only after a pause, in one batch (the icon editor's SuggestionPreviewLoader), and a failure
  // shows the "Preview unavailable" glyph. No edit or delete: only "Copy name". Each is a group like
  // Your icons (shared/UsageGroup.svelte): the places that use it are listed under it, each with Locate.

  interface Props {
    /** GET /api/icons/packaged, or null when not loaded. */
    info: PackagedInfo | null;
    infoError: string | null;
    onRetryInfo: () => void;
    usage: IconUsage | null;
    /** The last usage refresh failed: what is shown may be out of date. */
    usageStale: boolean;
    /** A tile edited (or found gone) from a place row: where icons are used is read again. */
    onUsageChanged?: () => void | Promise<void>;
    /** The page's Search (packaged icons match by name), Category ('' = any) and Sort by. */
    query: string;
    category: string;
    sort: IconSort;
  }

  let { info, infoError, onRetryInfo, usage, usageStale, onUsageChanged, query, category, sort }: Props = $props();

  const bundled = listIcons('');
  let allNames = $state<string[] | null>(null);
  let namesState = $state<'loading' | 'ok' | 'failed'>('loading');
  let namesError = $state('');

  function loadNames() {
    namesState = 'loading';
    loadIconNames().then(
      (n) => {
        allNames = n.suggest;
        namesState = 'ok';
      },
      (err) => {
        namesError = err instanceof Error && err.message ? err.message : String(err);
        namesState = 'failed';
      }
    );
  }
  onMount(loadNames);

  const LIST_KEY = 'settings-icons-packaged';
  let source = $state<PackagedSource | ''>('');
  let page = $state(1);
  let pageSize = $state(readPageSize(LIST_KEY));

  let lib = $derived($iconLibrary);
  let pool = $derived(
    buildPackagedPool({ dashboardNames: info?.dashboardNames ?? null, libraryIcons: lib.icons, bundled, allNames })
  );
  let results = $derived(sortByUse(searchPackaged(pool, query, source, category), sort, (i) => packagedUses(usage, i)));
  let shown = $derived(paginate(results, page, pageSize));
  const categoryName = (id: string) => lib.categories.find((c) => c.id === id)?.name ?? id;

  // A new search or filter starts at the first page.
  $effect(() => {
    void query;
    void source;
    void category;
    void sort;
    untrack(() => (page = 1));
  });

  // ── Pictures for online-only names ───────────────────────────────────
  let previewTick = $state(0);
  const isOnline = () => typeof navigator === 'undefined' || navigator.onLine !== false;
  const pictures = new SuggestionPreviewLoader({
    load: (names, done) =>
      loadIcons(names, (loaded, missing, pending) => {
        const full = (l: { prefix: string; name: string }[]) => l.map((i) => `${i.prefix}:${i.name}`);
        done(full(loaded), full(missing), full(pending));
      }),
    isLoaded: (name) => iconLoaded(name),
    isOnline,
    onChange: () => {
      previewTick++;
    }
  });
  onDestroy(() => pictures.dispose());

  // The page on show changed: once it has been stable for the pause, fetch its online-only
  // pictures in one batch. Typing restarts the pause, so nothing is fetched per keystroke.
  $effect(() => {
    const names = shown.items.filter((i) => i.icon && !i.offline).map((i) => i.icon as string);
    untrack(() => pictures.schedule(names));
  });

  function pictureState(name: string) {
    void previewTick;
    return pictures.state(name);
  }

  // Dashboard Icons images that failed to load (shown as unavailable, never a blank box).
  let brokenImages = $state<Record<string, true>>({});

  async function copyName(item: PackagedIcon) {
    try {
      await copyText(item.name);
      toast.success(`Copied "${item.name}"`);
    } catch (e) {
      toast.error(`Couldn't copy "${item.name}": ${e instanceof Error && e.message ? e.message : 'the browser refused'}`);
    }
  }

  const fmt = (n: number) => n.toLocaleString('en-GB');
</script>

<section class="block" aria-labelledby="packaged-heading">
  <div class="section-head">
    <h3 id="packaged-heading" class="sub-title">Packaged icons <span class="heading-count">({fmt(results.length)})</span></h3>
    <!-- Only here: the sets apply to packaged icons alone. -->
    <div class="field source">
      <label for="packaged-source">Source</label>
      <select id="packaged-source" bind:value={source}>
        <option value="">All sources</option>
        {#each SOURCE_ORDER as s (s)}
          <option value={s}>{SOURCE_LABEL[s]}</option>
        {/each}
      </select>
    </div>
  </div>
  <p class="muted small intro">
    Icons that come with HOPS. They can't be changed or deleted here; see which set each is from and whether it works with no
    internet, and copy a name to use in the icon editor. The search at the top of the page matches their names.
  </p>

  {#if infoError}
    <div class="alert-error" role="alert">
      Couldn't load the Dashboard Icons list from the server: {infoError}.{' '}
      {#if lib.loadedAt}Only the Dashboard Icons in the icon library are listed.{/if}
      <Button variant="secondary" size="small" icon="mdi:refresh" onclick={onRetryInfo}>Retry</Button>
    </div>
  {/if}
  {#if namesState === 'failed'}
    <div class="alert-error" role="alert">
      Couldn't load the full Material Design and Simple Icons name lists: {namesError}. Only their offline icons are listed.
      <Button variant="secondary" size="small" icon="mdi:refresh" onclick={loadNames}>Retry</Button>
    </div>
  {/if}

  <div id="packaged-results">
    {#if results.length === 0}
      <p class="muted" role="status">
        {#if !query.trim() && !source && !category}No packaged icons are listed.{:else}No packaged icons match{query.trim() ? ` "${query.trim()}"` : ''}{source ? ` in ${SOURCE_LABEL[source]}` : ''}{category ? ` in ${categoryName(category)}` : ''}.{/if}
        {#if namesState === 'loading'}The full name lists are still loading.{/if}
      </p>
    {:else}
      <!-- The pager below has the one "Showing x–y of n"; this only says the list may still grow. -->
      {#if namesState === 'loading'}
        <p class="muted count" role="status">The full name lists are still loading, so more icons may appear.</p>
      {/if}
      <ul class="icon-grid" aria-label="Packaged icons">
        {#each shown.items as item (item.key)}
          {@const uses = packagedUses(usage, item)}
          {@const cat = item.categoryId ? categoryName(item.categoryId) : ''}
          <UsageGroup
            data-key={item.key}
            data-source={item.source}
            name={item.label}
            parts={[
              ...(item.name !== item.label ? [{ text: item.name }] : []),
              { text: SOURCE_LABEL[item.source], kind: 'tag' as const },
              { text: item.offline ? 'Offline' : 'Online only', kind: 'tag' as const },
              ...(cat && cat !== SOURCE_LABEL[item.source] ? [{ text: cat }] : [])
            ]}
            usedText={uses ? usedByLine(uses) : ''}
            places={uses ? uses.map((u, i) => iconPlace(u, i, u.kind !== 'tile' ? {} : item.imageUrl ? { iconUrl: item.imageUrl } : { icon: item.icon })) : null}
            stale={usageStale}
            placesLabel={`Where ${item.label} is used`}
            onplacechanged={onUsageChanged}
          >
            {#snippet thumb()}
              {#snippet pic(px: number)}
                {@const glyph = Math.round(px * 0.875)}
                {#if item.imageUrl}
                  {#if brokenImages[item.imageUrl]}
                    <span class="unavailable" data-preview="unavailable" role="img" aria-label="Preview unavailable" title="Preview unavailable">
                      <Icon icon="mdi:image-off-outline" width={glyph} />
                    </span>
                  {:else}
                    {@const url = item.imageUrl}
                    <img src={iconSrc(url)} alt="" loading="lazy" decoding="async" data-preview="ready" style:width="{px}px" style:height="{px}px" onerror={() => (brokenImages = { ...brokenImages, [url]: true })} />
                  {/if}
                {:else if item.icon}
                  {@const pv = pictureState(item.icon)}
                  {#if pv === 'ready'}
                    <span data-preview="ready" aria-hidden="true"><Icon icon={item.icon} width={px} /></span>
                  {:else if pv === 'loading'}
                    <span data-preview="loading" role="img" aria-label="Loading preview" title="Loading preview"><span class="loading-mark" style:width="{glyph}px" style:height="{glyph}px"></span></span>
                  {:else}
                    {@const why = pv === 'offline' ? 'Preview unavailable (offline)' : 'Preview unavailable'}
                    <span class="unavailable" data-preview={pv} role="img" aria-label={why} title={why}>
                      <Icon icon="mdi:image-off-outline" width={glyph} />
                    </span>
                  {/if}
                {/if}
              {/snippet}
              <PreviewThumb name={item.label} source={`${SOURCE_LABEL[item.source]} · ${item.offline ? 'Offline' : 'Online only'}`} picture={pic} />
            {/snippet}
            {#snippet actions()}
              <Button variant="secondary" size="small" icon="mdi:content-copy" onclick={() => void copyName(item)} ariaLabel={`Copy name ${item.name}`} />
            {/snippet}
          </UsageGroup>
        {/each}
      </ul>
      {#if results.length > 0}
        <Pager listKey={LIST_KEY} total={results.length} bind:page bind:size={pageSize} name="Packaged icons" />
      {/if}
    {/if}
  </div>

</section>

<style>
  .block {
    margin-bottom: 1.75rem;
  }

  .section-head {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    justify-content: space-between;
    gap: 0.5rem 1rem;
    margin-bottom: 0.5rem;
  }

  .sub-title {
    font-size: 1.05rem;
    margin: 0;
    color: var(--text-primary);
  }

  .heading-count {
    font-weight: 400;
    color: var(--text-secondary);
  }

  .intro {
    margin: 0 0 0.75rem;
  }

  .muted {
    color: var(--text-secondary);
  }

  .small {
    font-size: 0.85rem;
  }

  .alert-error {
    margin-bottom: 0.75rem;
  }

  .alert-error :global(button) {
    margin-left: 0.5rem;
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    font-size: 0.85rem;
    color: var(--text-secondary);
  }

  .field select {
    padding: 0.45rem 0.6rem;
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    background: var(--bg-secondary);
    color: var(--text-primary);
    font: inherit;
    font-size: 0.9rem;
    min-width: 0;
  }

  .count {
    margin: 0 0 0.5rem;
    font-size: 0.85rem;
  }

  /* One group each (shared/UsageGroup.svelte), in one column like Your icons. */
  .icon-grid {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }

  .unavailable {
    display: inline-flex;
    color: var(--text-secondary);
  }

  .loading-mark {
    display: inline-block;
    border-radius: 4px;
    background: var(--text-secondary);
    opacity: 0.25;
    animation: packaged-pulse 1.2s ease-in-out infinite;
  }

  @keyframes packaged-pulse {
    50% {
      opacity: 0.1;
    }
  }

  @media (prefers-reduced-motion: reduce) {
    .loading-mark {
      animation: none;
    }
  }

</style>
