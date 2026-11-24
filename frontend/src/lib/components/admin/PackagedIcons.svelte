<script lang="ts">
  import { formatCount } from '$lib/utils/formatCount';
  import CopyButton from '$lib/components/shared/CopyButton.svelte';
  import { iconSrc, showChosenIcon } from '$lib/utils/packagedIcon';
  import { themeBackdrop } from '$lib/stores/themeBackdrop';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import Button from '$lib/components/shared/Button.svelte';
  import LoadError from '$lib/components/shared/LoadError.svelte';
  import { onDestroy, untrack } from 'svelte';
  import Icon, { iconLoaded, loadIcons } from '@iconify/svelte';
  import { isFontAwesome } from '$lib/icons/fontAwesome';
  import { toast } from '$lib/stores/toast';
  import { iconLibrary } from '$lib/icons/iconLibrary';
  import { usedByLine, type IconUsage } from '$lib/icons/iconManage';
  import UsageGroup from '$lib/components/shared/UsageGroup.svelte';
  import Pager from '$lib/components/shared/Pager.svelte';
  import EmptyState from '$lib/components/shared/EmptyState.svelte';
  import { clearLabel, nothingMatches } from '$lib/utils/noMatch';
  import PreviewThumb from '$lib/components/shared/PreviewThumb.svelte';
  import { readPageSize } from '$lib/utils/pager';
  import { iconPlace } from '$lib/usage/places';
  import {
    packagedUses,
    paginate,
    SOURCE_LABEL,
    SOURCE_ORDER,
    ONLINE_ONLY,
    ONLINE_ONLY_TIP,
    type PackagedIcon,
    type PackagedSource
  } from '$lib/icons/packagedIcons';
  import { SuggestionPreviewLoader } from '$lib/utils/suggestionPreview';
  import CategorySelect from '$lib/components/shared/CategorySelect.svelte';
  import { filterCategoryName } from '$lib/utils/categoryOrder';
  import { NO_REASON } from '$lib/utils/errors';
  import {
    builtInFilterPhrases,
    isSetSource,
    loadSetCategories,
    setCategories,
    setCategoryCounts,
    NOT_IN_SET_CATEGORY,
    SET_ALL_LABEL,
    SET_CATEGORY_FAILED,
    SET_CATEGORY_LABEL,
    SET_CATEGORY_NOTE
  } from '$lib/icons/setCategories';

  // The shared icon list's "Built-in icons" section (IconList: Settings › Icons and the icon picker).
  // Everything that ships with HOPS (Dashboard Icons, the Icon library, Material Design, Simple
  // Icons and Font Awesome), found by the list's one search (searchIcons), this section's own Source chips (each with
  // how many it holds in all), and one page of results at a time (the shared pager, rows per page
  // remembered in this browser). Offline icons draw at once; an online-only name is fetched only after
  // a pause, in one batch (the icon editor's SuggestionPreviewLoader), and a failure shows the "Preview
  // unavailable" glyph; such an icon carries the "Online only" mark. On Settings › Icons each row has
  // "Copy name" and lists where it is used (Locate); in the picker each row has Choose.
  // Material Design and Font Awesome each add their own category drop-down under Source (Task 149,
  // $lib/icons/setCategories): the shared CategorySelect, A–Z with counts, All first and "Not in a
  // category" last; it narrows the list with Search and Category, and goes (cleared) with its Source.

  interface Props {
    /** Every built-in icon (the heading's count, the chips' counts). */
    pool: readonly PackagedIcon[];
    /** What the list's one search gives for this section, in order. */
    results: readonly PackagedIcon[];
    /** The Source chip chosen ('' = All). */
    source: PackagedSource | '';
    /** Material Design's, Font Awesome's or Dashboard Icons' own category chosen under Source ('' = all; NO_CATEGORY = in none). */
    setCategory?: string;
    infoError: string | null;
    /** The Dashboard Icons list is read (its set category counts wait for it, Task 150). */
    infoLoaded?: boolean;
    onRetryInfo: () => void;
    namesState: 'loading' | 'ok' | 'failed';
    namesError: string;
    onRetryNames: () => void;
    usage: IconUsage | null;
    /** The last usage refresh failed: what is shown may be out of date. */
    usageStale: boolean;
    /** A tile edited (or found gone) from a place row: where icons are used is read again. */
    onUsageChanged?: () => void | Promise<void>;
    /** The list's Search and Category: no match's Clear filters resets them (and Source). */
    query: string;
    category: string;
    /** The list's Search box: Clear filters puts focus back in it. */
    searchBox?: HTMLInputElement;
    /** 'choose': the icon picker (each row has Choose; places are not listed). */
    mode?: 'manage' | 'choose';
    onchoose?: (item: PackagedIcon) => void;
    /** The icon or picture the dialog uses now (marked Chosen). */
    current?: { icon?: string; imageUrl?: string };
  }

  let {
    pool, results, source = $bindable(), setCategory = $bindable(''), infoError, infoLoaded = false, onRetryInfo, namesState, namesError, onRetryNames,
    usage, usageStale, onUsageChanged, query = $bindable(), category = $bindable(), searchBox,
    mode = 'manage', onchoose, current
  }: Props = $props();

  const choosing = $derived(mode === 'choose');
  const LIST_KEY = 'settings-icons-packaged';
  let page = $state(1);
  let pageSize = $state(readPageSize(LIST_KEY));

  let lib = $derived($iconLibrary);
  let shown = $derived(paginate(results, page, pageSize));
  const categoryName = (id: string) => filterCategoryName(id, lib.categories);
  // Each Source chip's count: how many that set holds in all (not only what the search shows).
  let sourceCounts = $derived.by(() => {
    const m: Record<PackagedSource, number> = { dashboard: 0, preset: 0, mdi: 0, 'simple-icons': 0, 'font-awesome': 0 };
    for (const i of pool) m[i.source]++;
    return m;
  });
  // Named in words that read after "Nothing matches … in" (never a reserved value, Task 150).
  let chosen = $derived(builtInFilterPhrases(source, category, setCategory, lib.categories));
  let onlineShown = $derived(shown.items.some((i) => !i.offline));
  function clearFind() {
    query = '';
    category = '';
    chooseSource('');
  }
  /** A Source button: the set drop-down goes with the Source it belongs to, and its choice with it. */
  function chooseSource(s: PackagedSource | '') {
    source = s;
    setCategory = '';
  }
  // The chosen set's categories, and their counts once the full name lists are read (before that, or
  // when they failed, the counts would be too low, so none are shown rather than wrong ones).
  let setCats = $derived(isSetSource(source) ? $setCategories[source] : null);
  let setCounts = $derived(
    isSetSource(source) && setCats?.data && (source === 'dashboard' ? infoLoaded : namesState === 'ok') ? setCategoryCounts(setCats.data, pool, source) : null
  );
  let setOptions = $derived(setCats?.data ? setCats.data.names.map((n) => ({ id: n, name: n })) : []);
  const isCurrent = (item: PackagedIcon) =>
    !!current && (item.imageUrl ? item.imageUrl === current.imageUrl : !!item.icon && !current.imageUrl && item.icon === current.icon);

  // A new search or filter starts at the first page.
  $effect(() => {
    void results;
    untrack(() => (page = 1));
  });

  // ── Pictures for online-only names ───────────────────────────────────
  let previewTick = $state(0);
  const isOnline = () => typeof navigator === 'undefined' || navigator.onLine !== false;
  const loadPictures = (names: string[], done: (l: string[], m: string[], p: string[]) => void) =>
    loadIcons(names, (loaded, missing, pending) => {
      const full = (l: { prefix: string; name: string }[]) => l.map((i) => `${i.prefix}:${i.name}`);
      done(full(loaded), full(missing), full(pending));
    });
  const pictures = new SuggestionPreviewLoader({
    load: loadPictures,
    isLoaded: (name) => iconLoaded(name),
    isOnline,
    onChange: () => {
      previewTick++;
    }
  });
  // Font Awesome works with no internet but isn't in the page: HOPS sends each picture when it is
  // first shown (fontAwesome.ts). So its pictures are fetched like online ones, from HOPS, whether or
  // not this browser has the internet (owner NE14, 2026-11-24: they stayed on the loading square).
  const faPictures = new SuggestionPreviewLoader({
    load: loadPictures,
    isLoaded: (name) => iconLoaded(name),
    isOnline: () => true,
    onChange: () => {
      previewTick++;
    }
  });
  onDestroy(() => {
    pictures.dispose();
    faPictures.dispose();
  });

  // The page on show changed: once it has been stable for the pause, fetch its pictures that the page
  // doesn't carry (online-only names, and Font Awesome from HOPS) in one batch each. Typing restarts
  // the pause, so nothing is fetched per keystroke.
  $effect(() => {
    const names = shown.items.filter((i) => i.icon).map((i) => i.icon as string);
    const fa = names.filter(isFontAwesome);
    const online = shown.items.filter((i) => i.icon && !i.offline && !isFontAwesome(i.icon)).map((i) => i.icon as string);
    untrack(() => {
      pictures.schedule(online);
      faPictures.schedule(fa);
    });
  });

  function pictureState(name: string) {
    void previewTick;
    return (isFontAwesome(name) ? faPictures : pictures).state(name);
  }

  // Dashboard Icons images that failed to load (shown as unavailable, never a blank box).
  let brokenImages = $state<Record<string, true>>({});


</script>

<section class="block" aria-labelledby={choosing ? 'picker-packaged-heading' : 'packaged-heading'}>
  <h3 id={choosing ? 'picker-packaged-heading' : 'packaged-heading'} class="sub-title">Built-in icons <span class="heading-count">({formatCount(pool.length)})</span></h3>
  {#if choosing}
    <p class="muted small intro">Icons that come with HOPS: click Choose to use one. The search above matches their names.</p>
  {:else}
    <p class="muted small intro">
      Icons that come with HOPS. They can't be changed or deleted here; see which set each is from and whether it works with no
      internet, and copy a name to use in the icon editor. The search at the top of the page matches their names.
    </p>
  {/if}

  <!-- Only here: the sets apply to built-in icons alone. The one chip look for a short fixed filter. -->
  <div class="filter-toggles source" role="group" aria-label="Source">
    <button type="button" aria-pressed={source === ''} onclick={() => chooseSource('')}>All <span class="count" aria-label={`${formatCount(pool.length)} in all`}>{formatCount(pool.length)}</span></button>
    {#each SOURCE_ORDER as s (s)}
      <button type="button" aria-pressed={source === s} onclick={() => chooseSource(s)}>{SOURCE_LABEL[s]} <span class="count" aria-label={`${formatCount(sourceCounts[s])} in all`}>{formatCount(sourceCounts[s])}</span></button>
    {/each}
  </div>

  {#if isSetSource(source) && setCats}
    {@const setSource = source}
    {#if setCats.state === 'failed'}
      <LoadError
        what={`the ${SOURCE_LABEL[setSource]} categories`}
        error={`${SET_CATEGORY_FAILED[setSource]} (${setCats.error || NO_REASON})`}
        whole
        retryLabel={`Retry the ${SOURCE_LABEL[setSource]} categories`}
        onretry={() => loadSetCategories(setSource)}
      />
    {:else if setCats.data}
      {@const id = `${choosing ? 'picker' : 'icons'}-set-category`}
      <div class="field set-category" data-set-category={setSource}>
        <label for={id}>{SET_CATEGORY_LABEL[setSource]}</label>
        <CategorySelect
          {id}
          categories={setOptions}
          firstIds={[]}
          counts={setCounts?.per ?? null}
          allLabel={SET_ALL_LABEL[setSource]}
          allCount={setCounts?.all}
          noCategoryLabel={NOT_IN_SET_CATEGORY}
          noCategoryCount={setCounts?.none}
          bind:value={setCategory}
        />
        <!-- About the counts, so only while they are shown (Task 149 review). -->
        {#if setCounts}<p class="muted small set-note">{SET_CATEGORY_NOTE}</p>{/if}
      </div>
    {:else}
      <p class="muted small set-category" role="status">Loading the {SOURCE_LABEL[setSource]} categories…</p>
    {/if}
  {/if}

  {#if infoError}
    <LoadError
      what="the Dashboard Icons list"
      error={infoError}
      note={lib.loadedAt ? 'Only the Dashboard Icons in the icon library are listed.' : undefined}
      retryLabel="Retry the Dashboard Icons list"
      onretry={onRetryInfo}
    />
  {/if}
  {#if namesState === 'failed'}
    <LoadError
      what="the full Material Design, Simple Icons and Font Awesome name lists"
      error={namesError}
      note="Only the offline Material Design and Simple Icons are listed, and no Font Awesome icons."
      retryLabel="Retry the icon name lists"
      onretry={onRetryNames}
    />
  {/if}

  <div id={choosing ? 'picker-packaged-results' : 'packaged-results'}>
    {#if results.length === 0}
      {@const loadingNote = namesState === 'loading' ? ' The full name lists are still loading.' : ''}
      {#if pool.length === 0}
        <!-- Nothing could be listed: the errors above say why. -->
        <EmptyState text={`No built-in icons could be listed.${loadingNote}`} />
      {:else}
        <EmptyState text={`${nothingMatches(query, chosen)}${loadingNote}`} clear={{ label: clearLabel(chosen), onclick: clearFind, focus: () => searchBox }} />
      {/if}
    {:else}
      <!-- The heading's (n) is the total; the pager below says "Showing …" when it pages or a filter is on. This only says the list may still grow. -->
      {#if namesState === 'loading'}
        <p class="muted still-loading" role="status">The full name lists are still loading, so more icons may appear.</p>
      {/if}
      {#if onlineShown}
        <!-- What the "Online only" mark means, wherever it shows (Settings › Icons and the icon picker). -->
        <p class="muted small hint online-tip" data-online-tip>{ONLINE_ONLY}: {ONLINE_ONLY_TIP}</p>
      {/if}
      <ul class="icon-grid" aria-label="Built-in icons">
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
              { text: item.offline ? 'Offline' : ONLINE_ONLY, kind: 'tag' as const },
              ...(cat && cat !== SOURCE_LABEL[item.source] ? [{ text: cat }] : []),
              ...(choosing && isCurrent(item) ? [{ text: 'Chosen', kind: 'tag' as const }] : [])
            ]}
            compact={choosing}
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
                    <img src={iconSrc(url, $themeBackdrop)} alt="" loading="lazy" decoding="async" data-preview="ready" style:width="{px}px" style:height="{px}px" onerror={(e) => { if (!showChosenIcon(e.currentTarget as HTMLImageElement, url)) brokenImages = { ...brokenImages, [url]: true }; }} />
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
              <PreviewThumb name={item.label} source={`${SOURCE_LABEL[item.source]} · ${item.offline ? 'Offline' : ONLINE_ONLY}`} picture={pic} />
            {/snippet}
            {#snippet actions()}
              {#if choosing}
                <Button variant="secondary" size="small" icon="mdi:check" ariaLabel={`Choose ${item.label}`} onclick={() => onchoose?.(item)}>Choose</Button>
              {:else}
                <CopyButton text={item.name} what="name" label="Copy name" iconOnly ariaLabel={`Copy name ${item.name}`} copiedText={() => `Copied the name "${item.name}"`} />
              {/if}
            {/snippet}
          </UsageGroup>
        {/each}
      </ul>
      <Pager listKey={LIST_KEY} total={results.length} bind:page bind:size={pageSize} name="Built-in icons" />
    {/if}
  </div>

</section>

<style>
  .block {
    margin-bottom: 1.75rem;
  }

  .source {
    margin-bottom: 0.75rem;
  }

  /* Under the Source buttons, labelled like the list's Category field (IconList). */
  .set-category {
    margin: 0 0 0.75rem;
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    font-size: var(--font-small);
    color: var(--text-secondary);
  }

  .field :global(select) {
    align-self: flex-start;
    max-width: 100%;
    min-width: 0;
    box-sizing: border-box;
    min-height: 2.4rem;
  }

  .set-note {
    margin: 0;
  }

  .intro {
    margin: 0 0 0.75rem;
  }

  .muted {
    color: var(--text-secondary);
  }

  .small {
    font-size: var(--font-small);
  }

  .online-tip {
    margin: 0 0 0.5rem;
  }

  .still-loading {
    margin: 0 0 0.5rem;
    font-size: var(--font-small);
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


</style>
