<script lang="ts">
  /**
   * THE one list of icons, and THE one list of backgrounds (owner 2026-11-29: "there is only one set of results"):
   * Settings › Icons, Settings › Backgrounds, the icon picker and the background picker all draw this, over the
   * server's list (GET /api/icons or /api/backgrounds, the pictures tables). Built-ins and yours are one list, fully
   * mixed; each row says whether it is built in or, for one of yours, how it came in (Uploaded, Discovered, From an
   * address). One toolbar: Search (names, categories and where each is used), Source (All icons or All backgrounds, Yours, All built-in,
   * each built-in set), Category (a set's own categories instead of HOPS's once a set that has them is the Source), and Sort by over the whole
   * list. The server pages it (thousands of built-ins are never sent at once: Pi Zero).
   *
   * Each row lists where it is used (the server's places, with Locate and Edit…), and has Edit… (rename, move to
   * another category: any entry, a built-in too) and, for one of yours, Delete (with where it is used first).
   * Upload and From address bring a picture in through the server's one door, into Uploads; a picture already
   * there is not stored twice, and the message names the one HOPS used.
   *
   * `mode` 'manage' is the Settings page; 'choose' is a picker: each row has Choose (`onchoose`, given the row,
   * whose `entry` the picker adds to the draft as it is), the places are not listed (Locate would leave the
   * dialog), and the dialogs open above the picker. Every failure is shown; names are text only.
   */
  import { onDestroy, onMount, tick, untrack, type Snippet } from 'svelte';
  import Icon, { iconLoaded, loadIcons } from '@iconify/svelte';
  import { SuggestionPreviewLoader } from '#lib/utils/suggestionPreview.ts';
  import {
    getPictureList,
    getPictureUsage,
    uploadPicture,
    editPicture,
    replacePicture,
    deletePicture,
    PictureInUseError,
    type PictureKind
  } from '#lib/utils/api.ts';
  import type { PictureAdded, PictureList, PictureRow, PictureUsage, UsePlace } from '#lib/generated/wire.ts';
  import { errorReason } from '#lib/utils/errors.ts';
  import { toast } from '#lib/stores/toast.ts';
  import { confirm } from '#lib/stores/confirmModal.ts';
  import { themeBackdrop } from '#lib/stores/themeBackdrop.ts';
  import { iconSrc, chosenIconOnError } from '#lib/utils/packagedIcon.ts';
  import { presetUrl } from '#lib/utils/presetUrl.ts';
  import { drawnIcon } from '#lib/icons/iconPointer.ts';
  import { drawnIconName } from '#lib/icons/iconSets.ts';
  import { uploadResultsText, uploadingText, type UploadOutcome } from '#lib/utils/uploadResults.ts';
  import { clearLabel, nothingMatches } from '#lib/utils/noMatch.ts';
  import { markRow } from '#lib/utils/revealRow.ts';
  import { readPageSize } from '#lib/utils/pager.ts';
  import { PUT_TO_USE_SINCE, uncheckedDeleteText, unusedDeleteText } from '#lib/utils/deleteQuestions.ts';
  import { GLOBAL_SETTING_GROUPS } from '#lib/settings/globalGroups.ts';
  import {
    ICON_UPLOAD_KINDS,
    ICON_UPLOAD_TYPES,
    PICTURE_RIGHTS_HINT,
    shownIconName,
    uploadTypeProblem,
    uploadsHint as uploadsHintFor,
    usedByLine,
    usePlace
  } from '#lib/icons/iconManage.ts';
  import { BACKGROUND_PREVIEW_SIZE, BACKGROUND_UPLOAD_TYPES, afterDeleteText, backgroundTypeProblem, usedByLine as backgroundUsedByLine } from '#lib/backgrounds/backgroundManage.ts';
  import { iconPlace, pictureBackgroundPlace, backgroundPlaceLabel } from '#lib/usage/places.ts';
  import type { BackgroundPlaceRef } from '#lib/editor/reportActions.ts';
  import { FIRST_CATEGORIES, OTHER_SET_CATEGORY, PICTURE_WORDS, addedText, placesOf, rowFacts, rowParts, setNameOf } from '#lib/pictures/pictureList.ts';
  import SearchField from '#lib/components/shared/SearchField.svelte';
  import CategorySelect from '#lib/components/shared/CategorySelect.svelte';
  import CopyButton from '#lib/components/shared/CopyButton.svelte';
  import SortBy from '#lib/components/shared/SortBy.svelte';
  import Pager from '#lib/components/shared/Pager.svelte';
  import EmptyState from '#lib/components/shared/EmptyState.svelte';
  import LoadError from '#lib/components/shared/LoadError.svelte';
  import UsageGroup from '#lib/components/shared/UsageGroup.svelte';
  import PreviewThumb from '#lib/components/shared/PreviewThumb.svelte';
  import UploadButton from '#lib/components/shared/UploadButton.svelte';
  import UploadResults from '#lib/components/shared/UploadResults.svelte';
  import Button from '#lib/components/shared/Button.svelte';
  import ActionButton from '#lib/components/shared/ActionButton.svelte';
  import EditPictureDialog from '#lib/components/admin/EditPictureDialog.svelte';
  import InUseDeleteDialog from '#lib/components/admin/InUseDeleteDialog.svelte';
  import IconFromAddress from '#lib/components/admin/IconFromAddress.svelte';

  interface Props {
    kind: PictureKind;
    mode?: 'manage' | 'choose';
    /** Choose mode: Choose (or Add to / Remove from slideshow) on a row. */
    onchoose?: (row: PictureRow) => void;
    /** Choose mode: the refs chosen now (one, or a slideshow's), marked Chosen. */
    chosen?: readonly string[];
    /** Choose mode (backgrounds): a slideshow, so rows are added and removed rather than chosen. */
    multiple?: boolean;
    /** One of yours was deleted here, its row as it was (a picker drops it from what it chose). */
    ondeleted?: (row: PictureRow) => void;
    /** Edit… on a place's background (Settings › Backgrounds opens its picker). */
    oneditplace?: (place: BackgroundPlaceRef) => void;
    /** The Settings page draws Upload and From address in its title row (CA3-08); the list then draws none. */
    actionsInTitleRow?: boolean;
    /** Out: an upload is running. */
    busyUploading?: boolean;
    /**
     * Out, for the dialog that holds the list: one change it started is on its way (a picture uploading, being added
     * from its address or being deleted), so the dialog can't be closed. Several files at once don't hold it: each is
     * a request of its own, and together they can take minutes.
     */
    working?: boolean;
    /**
     * Out, for a dialog with a Save: pictures are uploading, or joining what they were uploaded for (a slideshow). Its
     * Save waits for them, however many there are, so nothing is saved without them.
     */
    uploadsPending?: boolean;
    /** Out: the built-in Sources with their counts (Settings › Icons' "All icons are inside HOPS"). */
    sources?: PictureList['sources'];
    /** Out: why the list couldn't be read ('' when it was): Settings › Icons says its counts couldn't be worked out. */
    loadError?: string;
    /** Under the toolbar (the picker's manage link). */
    belowToolbar?: Snippet;
    /** Stacking for the dialogs it opens (above a picker). */
    dialogZ?: string;
    /** A tile's name: an upload's name when its file gives none. */
    ownerName?: string;
  }

  let {
    kind, mode = 'manage', onchoose, chosen = [], multiple = false, ondeleted, oneditplace, actionsInTitleRow = false,
    busyUploading = $bindable(false), working = $bindable(false), uploadsPending = $bindable(false), sources = $bindable([]), loadError = $bindable(''), belowToolbar, dialogZ,
    ownerName = ''
  }: Props = $props();

  const words = $derived(PICTURE_WORDS[kind]);
  const choosing = $derived(mode === 'choose');
  /** THE uploads line (iconManage uploadsHint): on its own Settings page it doesn't send you to that page (Task 5.A8c, U12). */
  const uploadsHint = (section: string) => uploadsHintFor(section, !choosing);
  const isIcon = $derived(kind === 'icon');
  const UPLOADS_GROUP = GLOBAL_SETTING_GROUPS.find((g) => g.id === 'uploads')!;
  // svelte-ignore state_referenced_locally
  const PAGE_KEY = `pictures-${kind}-${mode}`;
  const listId = $props.id();

  // ── The toolbar and the page asked for ──
  let query = $state('');
  let source = $state('');
  let category = $state('');
  let setCategory = $state('');
  let sort = $state('name');
  let page = $state(1);
  let size = $state(readPageSize(PAGE_KEY));
  let searchBox = $state<HTMLInputElement>();
  const ORDERS = [
    { value: 'name', label: 'Name' },
    { value: 'most-used', label: 'Most used' },
    { value: 'unused-first', label: 'Not used first' }
  ];
  // While a search is typed, Sort by gains Best match (the exact name, then names that start with it, then the rest:
  // the server's sort=best) and starts on it; without a search it goes, back to Name (R3.4 fifth-builder ruling a).
  const SORTS = $derived(query.trim() ? [{ value: 'best', label: 'Best match' }, ...ORDERS] : ORDERS);

  /** Every change of the search goes through here, so the order follows it in the same step (one read, never two). */
  function setQuery(v: string) {
    const was = query.trim() !== '';
    const is = v.trim() !== '';
    query = v;
    if (is && !was) sort = 'best';
    else if (!is && sort === 'best') sort = 'name';
  }

  // ── The list (one page) and where each is used ──
  let list = $state<PictureList | null>(null);
  let listError = $state('');
  let loading = $state(false);
  let usage = $state<PictureUsage | null>(null);
  let usageError = $state('');
  // Each read of the list is numbered: an answer to an older one (the search typed on) is never shown over a newer one.
  let asked = 0;
  // Every read, of the list or of where each is used, numbered in the order it starts. A row's number is the read
  // of the list it first came in; the usage answer shown has its own. A row that came in after the usage answer
  // shown was asked for, while that answer is out of date (the last read failed), was never checked: its "where
  // used" is unknown, never "not used".
  let reads = 0;
  const firstRead = new Map<string, number>();
  let usageRead = $state(0);
  $effect(() => {
    loadError = listError;
  });

  /**
   * Reads the list as the toolbar asks, and, given `at` (a row just added or changed), the page that holds it
   * instead of the page asked for. The answer; 'failed' when it failed (said by the LoadError); 'superseded' when a
   * newer read replaced it (its answer was not shown).
   */
  async function loadList(at?: string): Promise<PictureList | 'failed' | 'superseded'> {
    const n = ++asked;
    const started = ++reads;
    loading = true;
    try {
      const l = await getPictureList(kind, { q: query.trim(), source, category, setCategory, sort, page, size, ...(at ? { at } : {}) });
      if (n !== asked) return 'superseded';
      for (const r of l.rows) if (!firstRead.has(r.entry.ref)) firstRead.set(r.entry.ref, started);
      if (l.page !== page) {
        // The page the server answered (the one holding `at`): shown without reading it again.
        lastPage = `${l.page}/${size}`;
        page = l.page;
      }
      list = l;
      listError = '';
      sources = l.sources;
      return l;
    } catch (e) {
      if (n !== asked) return 'superseded';
      listError = errorReason(e);
      return 'failed';
    } finally {
      if (n === asked) loading = false;
    }
  }

  async function loadUsage(): Promise<void> {
    const started = ++reads;
    try {
      usage = await getPictureUsage(kind);
      usageRead = started;
      usageError = '';
    } catch (e) {
      usageError = errorReason(e);
    }
  }

  /** Where a row is used, from the usage answer: null (unknown) when it was never checked (see `reads`). */
  function placesFor(ref: string): UsePlace[] | null {
    if (!usage) return null;
    const places = placesOf(usage, ref);
    if (usageError && places?.length === 0 && (firstRead.get(ref) ?? Infinity) > usageRead) return null;
    return places;
  }

  /** Reads the list and where each is used again (after a change made elsewhere: Manage categories closed). */
  export async function reload(): Promise<void> {
    await Promise.all([loadList(), loadUsage()]);
  }

  /** After a place's Edit… (or a place found gone): reads where each is used again; a failure throws (the row says so). */
  export async function refreshUsage(): Promise<void> {
    await loadUsage();
    if (usageError) throw new Error(usageError);
  }

  onMount(() => void reload());

  // A new search, Source, category or order: page 1, read again (typing waits a moment, so each key isn't a read).
  // A change made by reveal (which reads the list itself) sets lastFilters first, so it starts no read here.
  const filtersKey = () => JSON.stringify([query, source, category, setCategory, sort]);
  let lastFilters = '';
  $effect(() => {
    const key = filtersKey();
    if (!lastFilters || key === lastFilters) {
      lastFilters = key;
      return;
    }
    lastFilters = key;
    untrack(() => (page = 1));
    const t = setTimeout(() => void loadList(), 200);
    return () => clearTimeout(t);
  });
  // Another page or rows per page: read it.
  let lastPage = '';
  $effect(() => {
    const key = `${page}/${size}`;
    if (lastPage && key !== lastPage) untrack(() => void loadList());
    lastPage = key;
  });
  // Another Source: the Category list now lists other categories (a set's own, or HOPS's), so it starts on All.
  $effect(() => {
    void source;
    untrack(() => {
      category = '';
      setCategory = '';
    });
  });

  const rows = $derived(list?.rows ?? []);
  const sourceChoices = $derived((list?.sources ?? []).filter((s) => s.key !== '').map((s) => ({ id: s.key, name: s.label })));
  // The Source list keeps the server's order (Yours, All built-in, then each set: controller ruling 2026-12-03),
  // as every category list keeps its first ones (CategorySelect's firstIds), never A–Z.
  const sourceOrder = $derived(sourceChoices.map((s) => s.id));
  const sourceCounts = $derived(new Map((list?.sources ?? []).map((s) => [s.key, s.count])));
  const categoryChoices = $derived((list?.categories ?? []).map((c) => ({ id: c.ref, name: c.name })));
  const categoryCounts = $derived(new Map((list?.categories ?? []).map((c) => [c.ref, c.count])));
  const setChoices = $derived((list?.setCategories ?? []).map((c) => ({ id: c.name, name: c.name })));
  const setCounts = $derived(new Map((list?.setCategories ?? []).map((c) => [c.name, c.count])));
  const sourceName = $derived(list?.sources.find((s) => s.key === source)?.label ?? '');
  // THE one Category list (owner ruling 2026-12-04, R3.4 checkpoint): a set chosen as Source that has categories of
  // its own lists those ("Other" last); any other Source lists HOPS's categories. A category with nothing in it for
  // this Source is left out (a list of (0)s told nothing), except the one chosen, and Uploads and Discovered while
  // the Source is All or Yours (where a new picture goes). No notes about the counts: each count is just how many.
  const setMode = $derived(setChoices.length > 0);
  const keepEmpty = (id: string) =>
    setMode ? id === setCategory : id === category || ((source === '' || source === 'yours') && FIRST_CATEGORIES[kind].includes(id));
  const shownCategories = $derived(
    setMode
      ? setChoices.filter((c) => (setCounts.get(c.id) ?? 0) > 0 || keepEmpty(c.id))
      : categoryChoices.filter((c) => (categoryCounts.get(c.id) ?? 0) > 0 || keepEmpty(c.id))
  );
  // A row's words: a built-in names its set as the Source list does ("Built-in · Dashboard Icons": ruling c); a
  // background row's details line says its sizes, as before the one list.
  const wordsOf = (row: PictureRow) => ({ setName: setNameOf(row, list?.sources), sizes: !isIcon });
  const chosenFilters = $derived([
    source ? sourceName : '',
    category ? (list?.categories.find((c) => c.ref === category)?.name ?? '') : '',
    setCategory
  ]);
  const usageStale = $derived(!!usageError && !!usage);

  function clearFind() {
    setQuery('');
    source = '';
    category = '';
    setCategory = '';
  }

  /**
   * Where a row just added or changed is, when it can't be shown: the filters hide it (said, with the category it is
   * in, and Show), or HOPS didn't find it in the list. Never dropped silently.
   */
  let elsewhere = $state<{ ref: string; name: string; text: string; show: boolean } | null>(null);

  /** Changes the toolbar without the read a change starts (the caller reads the list itself). */
  function quietly(change: () => void) {
    change();
    lastFilters = filtersKey();
  }

  /**
   * Shows a row just added or changed (the one reveal and mark pattern, #lib/utils/revealRow): the list goes to the
   * page that holds it (the server says which: `at`) and marks it. A search that hides it is cleared (the search was
   * for something else); a Source, Category or set category that hides it stays, and the note says where it is, with
   * Show, which clears them and goes there.
   */
  async function reveal(ref: string, name: string) {
    elsewhere = null;
    if (!rows.some((r) => r.entry.ref === ref)) {
      let l = await readFor(ref);
      if (l === 'failed') return; // the failed read is said by the list's LoadError
      if (l !== 'superseded' && l.at?.hidden && query.trim()) {
        quietly(() => setQuery(''));
        l = await readFor(ref);
        if (l === 'failed') return;
      }
      if (l === 'superseded') {
        // Newer reads kept replacing this one (the toolbar changed meanwhile): said, never left quiet (B16).
        elsewhere = { ref, name, text: `"${name}" isn't marked: the list was read again meanwhile. Search for it to find it.`, show: false };
        return;
      }
      if (l.at?.hidden) {
        const where = l.at.categoryName ? ` It is in ${l.at.categoryName}.` : '';
        elsewhere = { ref, name, text: `The filters chosen here hide "${name}".${where}`, show: true };
        return;
      }
    }
    await tick();
    const marked = await markRow(`[data-picture-list="${listId}"] [data-picture-ref="${CSS.escape(ref)}"]`);
    if (!marked) {
      elsewhere = { ref, name, text: `Couldn't show "${name}" in the list: HOPS didn't find it there. Reload the page to read the list again.`, show: false };
    }
  }

  /** loadList(ref), asked again (twice at most) when a newer read replaced it: the newer read's filters apply. */
  async function readFor(ref: string): Promise<PictureList | 'failed' | 'superseded'> {
    let l = await loadList(ref);
    for (let again = 0; l === 'superseded' && again < 2; again++) l = await loadList(ref);
    return l;
  }

  /** Show: clears the filters that hide the row, and goes to it. */
  async function showElsewhere() {
    if (!elsewhere) return;
    const { ref, name } = elsewhere;
    quietly(() => {
      setQuery('');
      source = '';
      category = '';
      setCategory = '';
    });
    await reveal(ref, name);
  }

  // ── The change on its way (working) ──
  let changes = $state(0);
  let uploads = $state(0);
  let addingFromAddress = $state(false);
  $effect(() => {
    working = changes > 0 || addingFromAddress;
    uploadsPending = uploads > 0;
  });
  // The list has gone (its dialog closed, or a background changed to a type with no list): it holds nothing now, and
  // an upload still on its way chooses nothing; what came of it is said in a toast (sayUploaded).
  let gone = false;
  onDestroy(() => {
    gone = true;
    working = false;
    uploadsPending = false;
  });
  async function hold(change: () => Promise<void>): Promise<void> {
    changes++;
    try {
      await change();
    } finally {
      changes--;
    }
  }

  // Every choice made here (Choose on a row, an upload, From address) takes its number when it starts, and is used only
  // when no later one was used before it: a late answer never replaces a later choice. In a slideshow each one joins.
  let choicesStarted = 0;
  let lastUsed = 0;
  const startChoice = () => ++choicesStarted;
  const replaced = (choice: number) => !multiple && choice < lastUsed;
  /** Gives row to the dialog as that choice; false when a later one stands. */
  function choose(row: PictureRow, choice = startChoice()): boolean {
    if (replaced(choice)) return false;
    lastUsed = Math.max(lastUsed, choice);
    onchoose?.(row);
    return true;
  }
  let addressChoice = 0;
  $effect(() => {
    if (addingFromAddress) addressChoice = startChoice();
  });

  // ── Upload and From address ──
  let uploading = $state(false);
  $effect(() => {
    busyUploading = uploading;
  });
  let uploadProgress = $state('');
  let uploadResults = $state<UploadOutcome[]>([]);
  let showFromAddress = $state(false);

  /** The title row's Upload (actionsInTitleRow). */
  export function upload(files: File[]) {
    addFiles(files);
  }
  function addFiles(files: File[]) {
    const add = async () => {
      let show: PictureAdded | null;
      uploads++;
      try {
        show = await handleFiles(files);
      } finally {
        uploads--;
      }
      if (show) await reveal(show.entry.ref, show.entry.name ?? '');
    };
    void (files.length === 1 ? hold(add) : add());
  }
  /** The title row's From address (actionsInTitleRow): shows or hides the form. */
  export function toggleFromAddress() {
    showFromAddress = !showFromAddress;
  }

  /** The upload's results when the list has gone, and their card with it: a failure stays until dismissed. */
  function sayUploaded(results: UploadOutcome[], added: PictureAdded[]) {
    const text = uploadResultsText(results, { one: words.one, many: words.many });
    if (results.some((r) => !r.ok)) toast.error(text, 0);
    else toast.success(text);
    for (const a of added) if (a.reused || a.sameName) toast.success(addedText(a));
  }

  /** Uploads files and gives them to the dialog; returns the one to show in the list, null when there is none to show. */
  async function handleFiles(files: File[]): Promise<PictureAdded | null> {
    const choice = startChoice();
    uploading = true;
    uploadResults = [];
    const results: UploadOutcome[] = [];
    let firstAdded: PictureAdded | null = null;
    const added: PictureAdded[] = [];
    try {
      for (const [i, file] of files.entries()) {
        uploadProgress = uploadingText(i, files.length);
        const bad = isIcon ? uploadTypeProblem(file) : backgroundTypeProblem(file);
        if (bad) {
          results.push({ file: file.name, ok: false, message: bad });
          continue;
        }
        try {
          const a = await uploadPicture(kind, file, { tileName: ownerName });
          results.push({ file: file.name, ok: true, message: addedText(a) });
          firstAdded ??= a;
          added.push(a);
        } catch (err) {
          results.push({ file: file.name, ok: false, message: errorReason(err) });
        }
      }
    } finally {
      uploadResults = results;
      uploading = false;
      uploadProgress = '';
    }
    const goneMeanwhile = () => {
      if (gone) sayUploaded(results, added);
      return gone;
    };
    if (goneMeanwhile() || !firstAdded) return null;
    await reload();
    if (goneMeanwhile()) return null;
    if (choosing && multiple) {
      // A slideshow: every uploaded background joins it (one already in it stays in it). One HOPS can't find is
      // said beside the upload's results, never dropped quietly (R3.4 review B2).
      const notJoined: UploadOutcome[] = [];
      for (const a of added) {
        if (chosen.includes(a.entry.ref)) continue;
        const row = await rowOf(a.entry.ref);
        if (goneMeanwhile()) return null;
        if (row) choose(row, choice);
        else notJoined.push({ file: a.entry.name ?? '', ok: false, message: notJoinedText(a.entry.name ?? '') });
      }
      if (notJoined.length) uploadResults = [...uploadResults, ...notJoined];
    } else if (choosing && !results.some((r) => !r.ok) && !replaced(choice)) {
      // A picker: an upload made there is made to be used (as From address's "Add and use"), unless a file failed
      // (the picker stays open so its result can be read). Which one HOPS used, when the picture was already there,
      // is said in a toast, as the picker closes (R3.4 review B4).
      const row = await rowOf(firstAdded.entry.ref);
      if (goneMeanwhile()) return null;
      if (row && choose(row, choice)) {
        if (firstAdded.reused) toast.success(addedText(firstAdded));
        return null;
      }
    }
    // Which one HOPS used, when a picture was already there, is said in a toast too: showing the row below can
    // scroll the results card out of view (owner, preview 84838a67: "no message").
    for (const a of added) if (a.reused) toast.success(addedText(a));
    return firstAdded;
  }

  /**
   * The row of ref, asked of the server wherever it is (`at`: the page that holds it among yours, one row a page):
   * null when HOPS didn't find it or the read failed (said in a toast).
   */
  async function rowOf(ref: string): Promise<PictureRow | null> {
    const here = rows.find((r) => r.entry.ref === ref);
    if (here) return here;
    try {
      const l = await getPictureList(kind, { source: 'yours', size: 1, at: ref });
      return l.at?.found ? (l.rows.find((r) => r.entry.ref === ref) ?? null) : null;
    } catch (e) {
      toast.error(`Couldn't read the new ${words.one}: ${errorReason(e)}`);
      return null;
    }
  }

  /** An upload a slideshow picker couldn't add to the slideshow: where it is, and what to do. */
  const notJoinedText = (name: string) =>
    `Couldn't add "${name}" to the slideshow: HOPS didn't find it after the upload. It is in Uploads: choose it in the list to add it.`;

  async function fromAddressAdded(a: PictureAdded) {
    showFromAddress = false;
    toast.success(addedText(a, `Added "${a.entry.name}" (From an address)`));
    await reload();
    if (gone) return;
    if (choosing) {
      // The picker uses it (HOPS's copy, never the address); one already in a slideshow stays in it.
      const row = await rowOf(a.entry.ref);
      if (row && !gone && !(multiple && chosen.includes(row.entry.ref))) choose(row, addressChoice);
      return;
    }
    await reveal(a.entry.ref, a.entry.name ?? '');
  }

  // ── Edit… ──
  let editing = $state<PictureRow | null>(null);
  async function saveEdit(row: PictureRow, changes: { name?: string; category?: string; file?: File }) {
    const to = changes.category ?? row.category;
    const edit = {
      name: changes.name ?? row.name,
      category: to,
      categoryName: list?.categories.find((c) => c.ref === to)?.name ?? ''
    };
    // Replace picture: the new file with the name and category, in one change (all or nothing).
    if (changes.file) await replacePicture(kind, row.entry.ref, changes.file, edit);
    else await editPicture(kind, row.entry.ref, edit);
  }

  // ── Delete (yours): where it is used first ──
  let deleting = $state('');
  let inUse = $state<{ row: PictureRow; places: UsePlace[]; note?: string } | null>(null);
  let inUseError = $state('');

  async function remove(row: PictureRow) {
    await loadUsage();
    const places = usageError ? null : placesOf(usage, row.entry.ref);
    if (places && places.length > 0) {
      inUse = { row, places };
      inUseError = '';
      return;
    }
    const ok = await confirm({
      title: `Delete "${row.name}"?`,
      message: places ? unusedDeleteText(words.places) : uncheckedDeleteText(usageError),
      confirmText: 'Delete',
      confirmStyle: 'danger'
    });
    if (ok) await hold(() => doDelete(row, false, places !== null));
  }

  async function doDelete(row: PictureRow, clear: boolean, listed = true) {
    deleting = row.entry.ref;
    try {
      const done = await deletePicture(kind, row.entry.ref, { clear });
      inUse = null;
      if (done.fileKept) toast.warning(done.message);
      else toast.success(done.message);
      ondeleted?.(row);
      await reload();
    } catch (e) {
      if (e instanceof PictureInUseError) {
        // In use after all: show the places before anything goes.
        inUse = { row, places: e.places, note: listed ? PUT_TO_USE_SINCE : undefined };
        inUseError = '';
      } else if (inUse) {
        inUseError = `Couldn't delete "${row.name}": ${errorReason(e)}`;
      } else {
        toast.error(`Couldn't delete "${row.name}": ${errorReason(e)}`);
      }
    } finally {
      deleting = '';
    }
  }

  /** A place's row; a tile that uses an icon shows that icon (as a Duplicates row shows its tile's). */
  const placeRow = (u: UsePlace, i: number, row?: PictureRow) => {
    if (!isIcon) return pictureBackgroundPlace(u, i);
    const d = row && u.kind === 'tile' ? drawnIcon(row.entry.ref, [[row.entry]]) : {};
    return iconPlace(u, i, d.address ? { iconUrl: d.address } : d.name ? { icon: d.name } : {});
  };
  const placeWords = (u: UsePlace) => (isIcon || !['dashboard', 'tab', 'folder'].includes(u.kind) ? usePlace(u) : backgroundPlaceLabel(u));
  /** Edit…'s tip: on one of yours it is also where the picture is replaced (EditPictureDialog). */
  const editTip = (row: PictureRow) =>
    row.builtIn ? 'Rename, or move to another category' : `Rename, move to another category, or replace the ${isIcon ? 'picture' : 'background'}`;
  // What each place shows once it is deleted anyway: an icon's one sentence; a background's, one for each kind of place.
  const afterTextFor = (places: UsePlace[]) => (isIcon ? "tiles that use it show HOPS's plain icon, and anything else has no icon, until you choose another one." : afterDeleteText(places));
  // A row's picture that failed to load: shown as the unavailable mark, never as a broken image.
  let failed = $state<Record<string, true>>({});

  // ── Pictures HOPS sends (a built-in icon drawn by its name) ──
  // Every built-in icon the page doesn't carry comes from HOPS itself (hopsIcons.ts), whether or not this browser
  // has the internet (Task 171). The page's names are asked for once the page has been stable for a pause, in one
  // batch (nothing per keystroke); until then a loading mark shows, and one HOPS couldn't send shows "Preview
  // unavailable", never a blank.
  let previewTick = $state(0);
  const iconPreviews = new SuggestionPreviewLoader({
    load: (names, done) =>
      loadIcons(names, (loaded, missing, pending) => {
        const full = (l: { prefix: string; name: string }[]) => l.map((i) => `${i.prefix}:${i.name}`);
        done(full(loaded), full(missing), full(pending));
      }),
    isLoaded: (name) => iconLoaded(name),
    onChange: () => {
      previewTick++;
    }
  });
  onDestroy(() => iconPreviews.dispose());
  /** The name a row's built-in icon is drawn by, or '' (an address, or not an icon). */
  const iconName = (row: PictureRow) => {
    if (!isIcon) return '';
    const d = drawnIcon(row.entry.ref, [[row.entry]]);
    return !d.address && 'name' in d && d.name ? drawnIconName(d.name) : '';
  };
  $effect(() => {
    const names = rows.map(iconName).filter((n) => n !== '');
    untrack(() => iconPreviews.schedule(names));
  });
  function pictureState(name: string) {
    void previewTick;
    return iconPreviews.state(name);
  }
</script>

{#snippet picture(row: PictureRow, px: number, alt = '')}
  {@const d = isIcon ? drawnIcon(row.entry.ref, [[row.entry]]) : { address: row.entry.address }}
  {#if row.missing || row.unknown || failed[row.entry.ref] || (!d.address && !('name' in d && d.name))}
    <span class="unavailable" role="img" aria-label={isIcon ? 'Icon unavailable' : 'Background unavailable'} title={isIcon ? 'Icon unavailable' : 'Background unavailable'}>
      <Icon icon="mdi:image-off-outline" width={px > 100 ? 48 : 22} />
    </span>
  {:else if d.address && isIcon}
    <img use:chosenIconOnError={d.address} src={iconSrc(d.address, $themeBackdrop)} {alt} loading="lazy" decoding="async" data-preview="ready" style:width="{px}px" style:height="{px}px" />
  {:else if d.address}
    <img src={presetUrl(d.address)} {alt} loading="lazy" decoding="async" onerror={() => (failed = { ...failed, [row.entry.ref]: true })} />
  {:else if 'name' in d && d.name}
    {@const name = drawnIconName(d.name)}
    {@const pv = pictureState(name)}
    {@const glyph = Math.round(px * 0.875)}
    {#if pv === 'ready'}
      <span data-preview="ready" aria-hidden={alt ? undefined : 'true'}><Icon icon={name} width={px} height={px} aria-label={alt || undefined} role={alt ? 'img' : undefined} /></span>
    {:else if pv === 'loading'}
      <span data-preview="loading" role="img" aria-label="Loading preview" title="Loading preview"><span class="loading-mark" style:width="{glyph}px" style:height="{glyph}px"></span></span>
    {:else}
      <span class="unavailable" data-preview={pv} role="img" aria-label="Preview unavailable" title="Preview unavailable">
        <Icon icon="mdi:image-off-outline" width={glyph} />
      </span>
    {/if}
  {/if}
{/snippet}

<div class="picture-list" data-picture-list={listId} data-picture-kind={kind}>
  {#if listError}
    <LoadError what={`the ${words.many}`} error={listError} stale={!!list} retryLabel={`Retry the ${words.many}`} onretry={loadList} />
  {/if}
  {#if usageError}
    <LoadError
      what={`where the ${words.many} are used`}
      error={`Couldn't work out where the ${words.many} are used: ${usageError}`}
      whole
      note="Deleting still checks first."
      stale={!!usage}
      staleNote={`What each ${words.one} shows is from an earlier check and may be out of date.`}
      retryLabel={`Retry where the ${words.many} are used`}
      onretry={loadUsage}
    />
  {/if}
  {#if list?.problem}
    <p class="alert-warning" role="status" data-testid="picture-list-problem">{list.problem}.</p>
  {/if}

  <div class="toolbar top-toolbar" role="group" aria-label={`Find ${words.many}`}>
    <SearchField class="field grow" bind:value={() => query, setQuery} bind:input={searchBox} placeholder="Name, category or where used…"
      found={list?.total} total={list?.all} narrowed={!!(category || setCategory)} />
    <div class="field">
      <label for={`${listId}-source`}>Source</label>
      <CategorySelect id={`${listId}-source`} categories={sourceChoices} firstIds={sourceOrder} counts={sourceCounts} allLabel={`All ${words.many}`} allCount={sourceCounts.get('')} bind:value={source} />
    </div>
    <div class="field">
      <label for={`${listId}-category`}>Category</label>
      <CategorySelect id={`${listId}-category`} categories={shownCategories} firstIds={setMode ? [] : FIRST_CATEGORIES[kind]}
        lastIds={setMode ? [OTHER_SET_CATEGORY] : []} counts={setMode ? setCounts : categoryCounts} allLabel="All categories" allCount={list?.all}
        bind:value={() => (setMode ? setCategory : category), (v) => (setMode ? (setCategory = v) : (category = v))} />
    </div>
    <SortBy bind:value={sort} options={SORTS} />
  </div>
  {#if belowToolbar}{@render belowToolbar()}{/if}

  {#if !actionsInTitleRow}
    <div class="toolbar" role="group" aria-label={`${isIcon ? 'Icon' : 'Background'} actions`}>
      <UploadButton what={words.many} inputLabel={`Choose ${isIcon ? 'icon images' : 'backgrounds'} to upload`} accept={isIcon ? ICON_UPLOAD_TYPES : BACKGROUND_UPLOAD_TYPES}
        {uploading} disabled={!list} onfiles={addFiles} />
      <Button variant="secondary" icon="mdi:link-variant" onclick={() => (showFromAddress = !showFromAddress)} disabled={!list}>From address</Button>
    </div>
  {/if}
  <!-- Where an upload goes (always Uploads, Tasks 90 and 95), how to move one, the rights line (Task 152), the largest file. -->
  <p class="muted small note" data-testid="upload-hint">{uploadsHint(words.list)}</p>
  <p class="muted small note" data-testid="picture-rights-hint">{PICTURE_RIGHTS_HINT}</p>
  <p class="muted small note last-note" data-testid="upload-limit">
    The largest {words.one} file you can upload is set in {#if choosing}Settings › Global settings › {UPLOADS_GROUP.label}{:else}<a class="settings-link" href={`/settings/global#${UPLOADS_GROUP.id}`}>Settings › Global settings › {UPLOADS_GROUP.label}</a>{/if}.
  </p>

  {#if showFromAddress}
    <div class="from-address-panel">
      <IconFromAddress {kind} addLabel={choosing ? 'Add and use' : 'Add'} bind:adding={addingFromAddress} onAdded={(a) => void hold(() => fromAddressAdded(a))} onCancel={() => (showFromAddress = false)} />
    </div>
  {/if}
  {#if uploadProgress}<p class="muted" role="status">{uploadProgress}</p>{/if}
  {#if uploadResults.length > 0}
    <UploadResults results={uploadResults} noun={{ one: words.one, many: words.many }} ondismiss={() => (uploadResults = [])} />
  {/if}
  {#if elsewhere}
    <!-- A row just added or changed that can't be shown here: where it is, and Show (never dropped silently). -->
    <div class="alert-warning elsewhere" role="status" data-testid="picture-elsewhere">
      <span>{elsewhere.text}</span>
      {#if elsewhere.show}
        <Button variant="secondary" size="small" onclick={() => void showElsewhere()} ariaLabel={`Show ${elsewhere.name}`}>Show</Button>
      {/if}
    </div>
  {/if}

  {#if !list && !listError}
    <p class="muted">Loading…</p>
  {:else if list}
    {#if list.all === 0 && source === 'yours'}
      <EmptyState icon="mdi:image-multiple-outline"
        text={isIcon
          ? `No icons of your own yet. Upload ${ICON_UPLOAD_KINDS} images, one or several at a time, or add one From address.`
          : 'No backgrounds of your own yet. Upload JPEG, PNG, GIF or WebP backgrounds, one or several at a time, or add one From address.'} />
    {:else if rows.length === 0}
      <EmptyState text={nothingMatches(query, chosenFilters)} clear={{ label: clearLabel(chosenFilters), onclick: clearFind, focus: () => searchBox }} />
    {:else}
      <ul class="picture-rows" class:stale-data={!!listError || loading} aria-label={words.list}>
        {#each rows as row (row.entry.ref)}
          {@const places = placesFor(row.entry.ref)}
          {@const isChosen = choosing && chosen.includes(row.entry.ref)}
          <UsageGroup
            data-picture-ref={row.entry.ref}
            data-built-in={row.builtIn ? '' : undefined}
            data-chosen={isChosen ? '' : undefined}
            name={row.name}
            shownName={shownIconName(row.name)}
            thumbShape={isIcon ? 'icon' : 'picture'}
            parts={rowParts(row, isChosen && !multiple, wordsOf(row)).concat(isChosen && multiple ? [{ text: 'In the slideshow', kind: 'tag' }] : [])}
            usedText={places ? (isIcon ? usedByLine(places) : backgroundUsedByLine(places)) : ''}
            places={places ? places.map((u, i) => placeRow(u, i, row)) : null}
            stale={usageStale}
            placesLabel={`Where ${row.name} is used`}
            onplacechanged={refreshUsage}
            {oneditplace}
            compact={choosing}
          >
            {#snippet thumb()}
              {#snippet pic(px: number)}{@render picture(row, px)}{/snippet}
              <PreviewThumb name={row.name} source={rowFacts(row, wordsOf(row))} picture={pic} shape={isIcon ? 'icon' : 'picture'}
                largeSize={isIcon ? undefined : BACKGROUND_PREVIEW_SIZE} aspect={!isIcon && row.width && row.height ? row.width / row.height : null} />
            {/snippet}
            {#snippet actions()}
              {#if choosing}
                {#if multiple}
                  <Button variant="secondary" size="small" icon={isChosen ? 'mdi:minus' : 'mdi:plus'} ariaLabel={`${isChosen ? 'Remove' : 'Add'} ${row.name} ${isChosen ? 'from' : 'to'} the slideshow`} onclick={() => choose(row)}>{isChosen ? 'Remove from slideshow' : 'Add to slideshow'}</Button>
                {:else}
                  <Button variant="secondary" size="small" icon="mdi:check" ariaLabel={`Choose ${row.name}`} onclick={() => choose(row)}>Choose</Button>
                {/if}
              {/if}
              <ActionButton action="edit" small={choosing} onclick={() => (editing = row)} ariaLabel={`Edit ${row.name}`} title={editTip(row)} />
              {#if row.builtIn && isIcon && !choosing}
                <!-- Its name, to type in an icon's name box (as the old built-in list's rows had). -->
                <CopyButton text={row.entry.ref} what="name" label="Copy name" iconOnly ariaLabel={`Copy name ${row.entry.ref}`} copiedText={() => `Copied the name "${row.entry.ref}"`} />
              {/if}
              {#if !row.builtIn}
                <ActionButton action="delete" small={choosing} busy={deleting === row.entry.ref} disabled={deleting !== ''} ariaLabel={`Delete ${row.name}`} onclick={() => void remove(row)} />
              {/if}
            {/snippet}
          </UsageGroup>
        {/each}
      </ul>
      <Pager listKey={PAGE_KEY} total={list.total} bind:page bind:size name={words.list} />
    {/if}
  {/if}
</div>

{#if editing}
  {@const row = editing}
  <EditPictureDialog
    id={`${listId}-edit`}
    noun={kind}
    name={row.name}
    category={row.category}
    categories={categoryChoices}
    firstIds={FIRST_CATEGORIES[kind]}
    facts={rowFacts(row, wordsOf(row))}
    manage={choosing ? (isIcon ? 'icons' : 'backgrounds') : undefined}
    save={(changes) => saveEdit(row, changes)}
    replace={row.builtIn ? undefined : { accept: isIcon ? ICON_UPLOAD_TYPES : BACKGROUND_UPLOAD_TYPES, problem: (f) => (isIcon ? uploadTypeProblem(f) : backgroundTypeProblem(f)) }}
    onsaved={async () => {
      await reload();
      await reveal(row.entry.ref, rows.find((r) => r.entry.ref === row.entry.ref)?.name ?? row.name);
    }}
    onclose={() => (editing = null)}
    zIndex={dialogZ}
  >
    {#snippet preview()}
      <!-- A background's box keeps its own proportions (16:9 until its size is known), as before the one list. -->
      <div class="dialog-thumb" class:wide={!isIcon} style:aspect-ratio={isIcon ? undefined : row.width && row.height ? `${row.width} / ${row.height}` : '16 / 9'}>
        {@render picture(row, isIcon ? 128 : 320, `Preview of ${row.name}`)}
      </div>
    {/snippet}
  </EditPictureDialog>
{/if}

{#if inUse}
  {@const target = inUse}
  <InUseDeleteDialog
    id={`${listId}-in-use`}
    title={`Delete "${target.row.name}"?`}
    places={target.places.map((u, i) => ({ label: placeWords(u), usage: placeRow(u, i) }))}
    afterText={afterTextFor(target.places)}
    note={target.note}
    error={inUseError}
    busy={deleting === target.row.entry.ref}
    oncancel={() => (inUse = null)}
    ondelete={() => void hold(() => doDelete(target.row, true))}
    zIndex={dialogZ}
    locate={!choosing}
  />
{/if}

<style>
  .toolbar {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    gap: 0.75rem 1rem;
    margin-bottom: 1rem;
  }
  .top-toolbar {
    margin-bottom: 1.25rem;
  }
  .field {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    font-size: var(--font-small);
    color: var(--text-secondary);
  }
  .toolbar :global(.field.grow) {
    flex: 1 1 14rem;
  }
  .toolbar :global(.field input),
  .field :global(select) {
    min-width: 0;
    box-sizing: border-box;
    min-height: 2.4rem;
  }
  .note {
    margin: 0 0 0.25rem;
  }
  .last-note {
    margin-bottom: 1rem;
  }
  .elsewhere {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem 0.75rem;
    margin-bottom: 1rem;
  }
  .from-address-panel {
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    padding: 0.75rem 0.9rem;
    margin-bottom: 1rem;
    background: var(--bg-secondary);
  }
  .muted {
    color: var(--text-secondary);
  }
  .small {
    font-size: var(--font-small);
  }
  .picture-rows {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }
  .unavailable {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 100%;
    height: 100%;
    color: var(--color-warning-text);
  }
  .loading-mark {
    display: inline-block;
    border-radius: 4px;
    background: var(--text-secondary);
    opacity: 0.25;
    animation: picture-pulse 1.2s ease-in-out infinite;
  }
  @keyframes picture-pulse {
    50% {
      opacity: 0.1;
    }
  }
  .dialog-thumb {
    width: 144px;
    height: 144px;
    display: flex;
    align-items: center;
    justify-content: center;
    border-radius: 0.4rem;
    background: var(--bg-tertiary);
  }
  .dialog-thumb.wide {
    width: 320px;
    max-width: 100%;
    height: auto;
    max-height: 50vh;
    overflow: hidden;
  }
  .dialog-thumb :global(img) {
    max-width: 100%;
    object-fit: contain;
  }
  .dialog-thumb.wide :global(img) {
    width: 100%;
    height: 100%;
  }
</style>
