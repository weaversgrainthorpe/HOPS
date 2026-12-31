<script module lang="ts">
  /**
   * Tick all's ticks still being saved, held outside the page: the save goes on after the page is left, and the next
   * visit waits for it before it reads the scan, so it never shows a tick the admin took off (R32-2).
   */
  let ticksSaving: Promise<unknown> = Promise.resolve();
</script>

<script lang="ts">
  import { formatDate, dateStyle } from '#lib/utils/dateTime.ts';
  import { formatCount } from '#lib/utils/formatCount.ts';
  import { IF_IT_KEEPS_HAPPENING } from '#lib/utils/reportWhere.ts';
  import ProgressBar from '#lib/components/shared/ProgressBar.svelte';
  import InputWithIcon from '#lib/components/shared/InputWithIcon.svelte';
  import CopyButton from '#lib/components/shared/CopyButton.svelte';
  import ActionButton from '#lib/components/shared/ActionButton.svelte';
  import PanelClose from '#lib/components/shared/PanelClose.svelte';
  import SearchField from '#lib/components/shared/SearchField.svelte';
  import TickAll from '#lib/components/shared/TickAll.svelte';
  import EmptyState from '#lib/components/shared/EmptyState.svelte';
  import { nothingMatches, clearLabel } from '#lib/utils/noMatch.ts';
  import LoadError from '#lib/components/shared/LoadError.svelte';
  import { errorReason, errorReasonShort, endSentence, NO_REASON } from '#lib/utils/errors.ts';
  import { warningsHeading } from '#lib/utils/scanWarnings.ts';
  import { onMount, onDestroy } from 'svelte';
  import { goto } from '$app/navigation';
  import Icon from '@iconify/svelte';
  import OneIcon from '#lib/components/shared/OneIcon.svelte';
  import Button from '#lib/components/shared/Button.svelte';
  import { isAuthenticated, waitForAuthChecked } from '#lib/stores/auth.ts';
  import { isValidUrl } from '#lib/utils/url.ts';
  import { toast } from '#lib/stores/toast.ts';
  import { confirm } from '#lib/stores/confirmModal.ts';
  import { loadConfig, applySavedLayout, dashboardHref, showSaveWarning, dashboards, config, configError, needsWholeConfig, otherDashboards } from '#lib/stores/config.ts';
  import { tilePlaces, rowPlaces, alreadyMark, alreadyPlaces, alreadyCountText, ALREADY_RULE, type TilePlace } from '#lib/settings/onDashboards.ts';
  import PlacesList from '#lib/components/shared/PlacesList.svelte';
  import FileCheckGroups from '#lib/components/admin/FileCheckGroups.svelte';
  import DetectorHonestyNote from '#lib/components/settings/DetectorHonestyNote.svelte';
  import NoScanYet from '#lib/components/settings/NoScanYet.svelte';
  import {
    getLatestScan, cancelLatestScan, clearScan, setResult, addResults, startScan, httpStatusOf,
    createDetector, EditLeaseError, FieldError,
    type ScanAnswer, type ShownResult, type Edits, type PromoteTarget,
  } from '#lib/utils/api.ts';
  import DetectorEditModal from '#lib/components/admin/DetectorEditModal.svelte';
  import PromoteDialog from '#lib/components/admin/PromoteDialog.svelte';
  import CategorySelect from '#lib/components/shared/CategorySelect.svelte';
  import { sortedCategories } from '#lib/utils/categoryOrder.ts';
  import ManageLink from '#lib/components/shared/ManageLink.svelte';
  import {
    discoveryCategories, loadDiscoveryCategories, categoryOptions, categoryShown, noteWithoutChoice, DISCOVERY_FIRST_CATEGORY_IDS, OTHER_CATEGORY
  } from '#lib/settings/discoveryCategories.ts';
  import { promotableRows, hiddenTickedCount, hiddenTickedMessage } from '#lib/settings/discoverySelection.ts';
  import { rowEntry, rowPageIcon, rowHopsPointer, editsFromEntry, rowEdits, detectorSeedFor, detectorCreatedText } from '#lib/settings/discoveryRowTile.ts';
  import DiscoveryRowIcon from '#lib/components/admin/DiscoveryRowIcon.svelte';
  import { provideIconEntries } from '#lib/icons/iconPointer.ts';
  import EntryEditModal from '#lib/components/admin/EntryEditModal.svelte';
  import { isFileScan, fileRowAddress, SCAN_KIND, progressText, clearScanQuestion, clearWhyNot, cancelToast, fileWarningLines, rowPaths, behindNote, nameNoSiteNote, certNote } from '#lib/settings/fileSites.ts';
  import { domainSwitch, domainSummary } from '#lib/settings/domainLinks.ts';
  import type { TileItem } from '#lib/types/index.ts';
  import type { DetectorSave, PictureEntry } from '#lib/generated/wire.ts';
  import type { DetectorSeed } from '#lib/settings/detectorPatterns.ts';

  // HOPS keeps one scan, the latest, and Settings › Discovery shows it itself (phase 3.7c; an old scan's address comes
  // here: [id]/+page.ts). Every read is the whole scan (GET /api/discovery/scan); while it runs the page reads it
  // again every 2 seconds. A read that fails is said (LoadError with Retry), never shown as "no scan" or an empty list;
  // a later read that fails keeps the rows on show, marked as possibly out of date.

  /** Said when a change meets a result the latest scan no longer has (a new scan or Clear replaced it; HOPS answers 404). */
  const RESULT_GONE =
    "That result is no longer in the latest scan (a new scan or Clear replaced it), so your change wasn't saved. The page now shows the latest scan.";

  let answer = $state<ScanAnswer | null>(null);
  const scan = $derived(answer?.scan ?? null);
  const results = $derived(scan?.results ?? []);
  const icons = $derived(scan?.icons ?? []);
  // Edit…'s icon field draws a row's icon of yours from the scan's own entries (as a dashboard's from its own).
  provideIconEntries(() => icons);
  // What this HOPS is doing on the scan now (only while it works on it).
  const live = $derived(answer?.live);
  let loading = $state(true);
  let loadError = $state('');
  // A read answered and there is no scan (never run, or it was cleared): said, never a blank page.
  const noScan = $derived(answer !== null && !scan);
  // Diagnostics works from the latest scan: off only when a read worked and there is none (a failed read is no
  // reason to say there is no scan), saying why on hover and to screen readers.
  const diagnosticsOff = $derived(noScan && !loadError);
  const diagnosticsOffReason = 'Not available until there is a scan: Diagnostics shows what your latest scan or file check found.';
  // Which scan the ticks and typed values belong to (its start): a new scan's rows start afresh.
  let heldScan = '';

  // The ticks and the values typed in each row, by its id; filled from the server, never over what is typed.
  let selected = $state<Record<number, boolean>>({});
  // Rows ticked only because they are high confidence; the admin has not touched them.
  let autoTicked = new Set<number>();
  let nameDrafts = $state<Record<number, string>>({});
  let urlDrafts = $state<Record<number, string>>({});
  // The Tile address as last committed (blur, Enter, a switch or path pick, Edit…, or as read): what
  // "Already a tile" is worked out from (Task 164 follow-up), never each keystroke, so typing through a
  // tile's address on the way to another one never changes the mark or drops a default tick.
  let urlCommitted = $state<Record<number, string>>({});
  // The category chosen in each row's drop-down, before HOPS answers.
  let categoryDrafts = $state<Record<number, string>>({});
  // Held page pictures that didn't load (gone since the page was read): their cell says so.
  let iconsNotLoaded = $state<Record<number, boolean>>({});
  // A change that met a result no longer there: said once, in words (never per row or by id).
  let listNotice = $state('');
  let editingRow = $state<{ r: ShownResult; entry: TileItem } | null>(null);
  /** Edit…: opens the tile dialog with the row as it is now (taken once, so a re-read never resets it). */
  function editRow(r: ShownResult) {
    rowEditError = '';
    editingRow = { r, entry: rowEntry(r, nameDrafts[r.id] ?? r.name, urlDrafts[r.id] ?? r.url) };
  }

  // Promote dialog (PromoteDialog picks the target from the v3 tree).
  let showPromote = $state(false);
  let promoting = $state(false);
  let rescanning = $state(false);

  // The search (SearchField, rulebook 28): name, address, host or category.
  let resultQuery = $state('');
  let resultSearchBox = $state<HTMLInputElement>();
  const visibleResults = $derived.by(() => {
    const q = resultQuery.trim().toLowerCase();
    if (!q) return results;
    return results.filter((r) =>
      [nameDrafts[r.id] ?? r.name, urlDrafts[r.id] ?? r.url, r.host, r.hostName, categoryShown($discoveryCategories.list, r.category).name]
        .some((t) => t.toLowerCase().includes(q))
    );
  });
  const resultsFiltered = $derived(visibleResults.length < results.length);
  // Already on your dashboards (Task 142; on the row since Task 146): a row whose Tile address (as shown)
  // or one of its other addresses is a tile's web address on any dashboard (Task 164) stays in its place in the list, marked "Already a tile (n)" with a closed list
  // of those tiles (each with Locate), unticked and never ticked by Select all (it would be a duplicate).
  // It can still be ticked by hand. Read from the dashboards HOPS holds; when they can't be read, that
  // is said and no row is marked. (A row whose own address is a tile's is Added: HOPS says so, and it is read-only.)
  // Known: every dashboard is held. Until then the rows wait unticked under a quiet "reading" line; only a
  // real failure is said as one (LoadError), never the wait (fix round 1, I6).
  const dashboardsKnown = $derived(!!$config && !needsWholeConfig($config));
  const dashboardsError = $derived(
    $configError || (typeof $otherDashboards === 'object' && $otherDashboards !== null ? $otherDashboards.error : '')
  );
  const places = $derived(dashboardsKnown ? tilePlaces($config) : new Map<string, TilePlace[]>());
  const placesOf = $derived.by(() => {
    const out: Record<number, TilePlace[]> = {};
    for (const r of results) {
      if (r.added) continue; // already a tile at its address: it is marked Added
      // Its Tile address as committed (typed, picked or switched; Task 164): an edit re-evaluates the
      // mark. An emptied address matches nothing (and the row can't be added until it has one).
      const p = rowPlaces(r, places, urlCommitted[r.id] ?? r.url);
      if (p.length > 0) out[r.id] = p;
    }
    return out;
  });
  const isAlready = (r: ShownResult) => !!placesOf[r.id];
  // The rows Tick all and Tick all likely matches act on: shown, not added yet, not already a tile.
  const tickable = $derived(visibleResults.filter((r) => !r.added && !isAlready(r)));
  const alreadyCount = $derived(results.filter((r) => isAlready(r)).length);
  // Which rows' "Already a tile" lists are open (closed at first).
  let alreadyOpen = $state<Record<number, boolean>>({});
  // A row that turns out to be on a dashboard loses a default tick; a tick given by hand stays. Rows
  // read before the dashboards wait unticked (waitingTick) and get their default tick only once the
  // dashboards are known and they aren't on one, so no row is shown ticked and then unticked.
  let waitingTick = new Set<number>();
  $effect(() => {
    for (const r of results) {
      if (isAlready(r) && autoTicked.has(r.id)) {
        autoTicked.delete(r.id);
        selected[r.id] = false;
      }
    }
  });
  $effect(() => {
    if (!dashboardsKnown || waitingTick.size === 0) return;
    for (const r of results) {
      if (!waitingTick.has(r.id)) continue;
      if (!isAlready(r) && !r.added && r.choice === 'none' && !selected[r.id]) {
        selected[r.id] = true;
        autoTicked.add(r.id);
      }
    }
    waitingTick = new Set();
  });
  // For a file check: how many of the file's own rows are already on your dashboards (a row found by trying a path
  // the file names isn't an address of the file).
  const fileRowsAlready = $derived(results.filter((r) => !r.pathWord && isAlready(r)).length);
  const allShownTicked = $derived(tickable.length > 0 && tickable.every((r) => selected[r.id]));
  const someShownTicked = $derived(visibleResults.some((r) => !r.added && selected[r.id]));
  // A "From your file" scan is a check of the addresses in one file: it is called a check.
  const fromFile = $derived(isFileScan(scan));
  const scanWord = $derived(fromFile ? 'check' : 'scan');
  // Why Clear is off: while the job runs (Task 119), or with no scan to clear; '' when it is on.
  const whyNoClear = $derived(clearWhyNot(scan, answer ? 'read' : loadError ? 'failed' : 'loading'));
  const running = $derived(scan?.state === 'running');
  // The warnings box: the scan's own, those HOPS couldn't save (held in memory), and what a file held that HOPS
  // couldn't use; each in the server's words.
  const scanWarnings = $derived([...(scan?.warnings ?? []), ...(answer?.unsavedWarnings ?? [])]);
  const warningLines = $derived([
    ...scanWarnings.map((w) => w.words),
    ...(fromFile ? fileWarningLines(scan?.file) : [])
  ]);
  // Your domain (Task 138): what the scan found when it tried each named machine's link, counted.
  const domainNote = $derived(
    domainSummary(results, scan?.domainTried, scan?.state, (scan?.warnings ?? []).some((w) => w.kind === 'names-missing'))
  );

  onMount(async () => {
    await waitForAuthChecked();
    if (!$isAuthenticated) {
      goto('/settings', { replace: true }); // logged out: Settings asks for the password in place
      return;
    }
    void loadCategories();
    void ticksSaving.then(() => refresh());
    await loadConfig();
  });

  // While the scan or check runs, the page reads it again every 2 seconds (the whole scan). One failed read is
  // not mentioned; from the second, the rows stay on show, dimmed, under the error, and it keeps trying (backing off
  // to 15 seconds). Each read is numbered: an answer older than the one shown is dropped.
  let liveTimer: ReturnType<typeof setTimeout> | null = null;
  let liveFailCount = 0;
  let destroyed = false;
  let readSeq = 0;
  let shownSeq = 0;

  onDestroy(() => {
    destroyed = true;
    if (liveTimer) clearTimeout(liveTimer);
  });

  function scheduleLive(delayMs: number) {
    if (liveTimer) clearTimeout(liveTimer);
    liveTimer = null;
    if (destroyed || scan?.state !== 'running') return;
    liveTimer = setTimeout(() => void refresh(true), delayMs);
  }

  async function refresh(live = false) {
    const seq = ++readSeq;
    try {
      const a = await getLatestScan();
      if (destroyed || seq < shownSeq) return;
      shownSeq = seq;
      adopt(a);
      loadError = '';
      liveFailCount = 0;
      scheduleLive(2000);
    } catch (e) {
      if (destroyed || seq < shownSeq) return; // a newer read already answered
      liveFailCount++;
      if (!live || liveFailCount > 1) loadError = errorReason(e);
      if (scan?.state === 'running') scheduleLive(Math.min(15000, 2000 * Math.pow(2, liveFailCount - 1)));
    } finally {
      if (!live) loading = false;
    }
  }

  /** Retry on the load error: read now, instead of waiting for the next re-read. */
  async function retryLoad() {
    if (liveTimer) clearTimeout(liveTimer);
    liveTimer = null;
    if (!scan) loading = true;
    await refresh();
  }

  /** Takes a read: a different scan (a new one started, or it was cleared) starts its rows afresh. */
  function adopt(a: ScanAnswer) {
    const next = a.scan ?? null;
    const key = next ? `${next.source} ${next.startedAt}` : '';
    if (key !== heldScan) {
      heldScan = key;
      selected = {};
      autoTicked = new Set();
      waitingTick = new Set();
      nameDrafts = {};
      urlDrafts = {};
      urlCommitted = {};
      categoryDrafts = {};
      alreadyOpen = {};
      iconsNotLoaded = {};
      editingRow = null;
    }
    answer = a;
    hydrateDrafts();
  }

  /** Puts a row as HOPS answered it (after a change) in its place. */
  function replaceRow(row: ShownResult) {
    if (!answer?.scan) return;
    answer.scan.results = answer.scan.results.map((x) => (x.id === row.id ? row : x));
  }

  /** Fills each row's tick and typed values from the server, never over what is typed. */
  function hydrateDrafts() {
    // A row ticked in an earlier visit stays ticked. A high-confidence row nobody has ticked or ignored is ticked for
    // you, unless it is already on your dashboards (it would be a duplicate); one that is Added is never ticked.
    for (const r of results) {
      if (selected[r.id] === undefined) {
        if (r.added || r.choice === 'ignored') {
          selected[r.id] = false;
        } else if (r.choice === 'ticked') {
          selected[r.id] = true;
        } else if (r.confidence === 'high' && !dashboardsKnown) {
          selected[r.id] = false;
          waitingTick.add(r.id);
        } else if (r.confidence === 'high' && !isAlready(r)) {
          selected[r.id] = true;
          autoTicked.add(r.id);
        } else {
          selected[r.id] = false;
        }
      }
      if (nameDrafts[r.id] === undefined) nameDrafts[r.id] = r.edits.name || r.name;
      if (urlDrafts[r.id] === undefined) {
        urlDrafts[r.id] = r.edits.url || r.url;
        urlCommitted[r.id] = urlDrafts[r.id];
      }
      // A category that no longer exists shows as Other (the row's note says so); it is never re-saved until chosen.
      if (categoryDrafts[r.id] === undefined) categoryDrafts[r.id] = r.categoryNote ? OTHER_CATEGORY : r.category || OTHER_CATEGORY;
    }
  }

  // Protocol-scheme URLs (postgres://, mongodb://, redis://, mysql://,
  // ssh://, etc.) aren't browser-clickable. They surface from
  // the TCP-port detector and the user is meant to copy-paste them into
  // a native client (pgAdmin, DBeaver, Finder, terminal). Render them
  // as a copy button instead of an open-in-new-tab link.
  function isCopyOnlyURL(url: string): boolean {
    if (!url) return false;
    const lower = url.toLowerCase();
    return !lower.startsWith('http://') && !lower.startsWith('https://');
  }

  let bootstrapSeed = $state<DetectorSeed | null>(null);
  /** Create detector: the form filled in from the row (Diagnostics opens it the same way). */
  async function createFromResult(r: ShownResult) {
    bootstrapSeed = await detectorSeedFor(r);
  }

  async function handleBootstrapSave(input: DetectorSave) {
    // A refused save throws: the form shows why and stays open, as on the Detectors page.
    await createDetector(input);
    bootstrapSeed = null;
    toast.success(detectorCreatedText(input.name));
  }

  async function handleCancel() {
    if (!scan) return;
    try {
      const said = cancelToast(await cancelLatestScan(), scanWord);
      toast[said.kind](said.text);
      await refresh();
    } catch (e) {
      toast.error(`Couldn't cancel the ${scanWord}: ${errorReason(e)}`);
    }
  }

  // "Edit & re-scan": New scan, filled in with this scan's addresses, intensity and Your domain, so the admin can
  // change them (e.g. add a !172.16.0.50 exclusion for the printer that jams on probes) before starting it.
  function handleEditAndRescan() {
    if (!scan) return;
    const params = new URLSearchParams();
    params.set('targets', scan.ranges ?? '');
    if (scan.intensity) params.set('intensity', scan.intensity);
    if (scan.domainTried) params.set('domain', scan.domainTried);
    stopReading();
    goto(`/settings/discovery/new?${params.toString()}`);
  }

  function stopReading() {
    if (liveTimer) clearTimeout(liveTimer);
    liveTimer = null;
  }

  async function handleRescan() {
    if (!scan || rescanning || !scan.intensity) return;
    rescanning = true;
    // Safety net for a request that never answers (a restart mid-request, a dropped connection that never errors
    // out): the button comes back after 15 s with words, never "Starting…" for ever.
    let resolved = false;
    const safety = setTimeout(() => {
      if (resolved) return;
      rescanning = false;
      toast.error(`The new scan didn't start in time. Click Re-scan again; ${IF_IT_KEEPS_HAPPENING}.`);
    }, 15_000);
    try {
      // The scan's own Your domain goes with it (Task 140).
      const fresh = await startScan({ ranges: scan.ranges ?? '', intensity: scan.intensity, domain: scan.domainTried ?? '' });
      toast.success('Started a new scan with the same settings');
      if (fresh.domainNotRemembered) toast.warning(fresh.domainNotRemembered);
      for (const m of fresh.messages ?? []) toast.warning(m);
    } catch (e) {
      // A domain HOPS refuses: said, with where to change it.
      toast.error(
        e instanceof FieldError && e.field === 'domain'
          ? `Couldn't start the new scan: ${e.message} Click Edit & re-scan to change Your domain.`
          : `Couldn't start the new scan: ${errorReason(e)}`
      );
    } finally {
      resolved = true;
      clearTimeout(safety);
      rescanning = false;
    }
    // The new scan replaced this one (or, if it didn't start, the page shows what HOPS holds now).
    await refresh();
  }

  // Clear (held decision 2 "a"): asks first; the page then shows the no-scan words.
  let clearing = $state(false);
  async function handleClear() {
    if (!scan) return;
    const ok = await confirm(clearScanQuestion(scan));
    if (!ok) return;
    const noun = scanWord;
    clearing = true;
    try {
      await clearScan();
      stopReading();
      toast.success(`Cleared the ${noun}`);
    } catch (e) {
      toast.error(`Couldn't clear the ${noun}: ${errorReason(e)}`);
      return;
    } finally {
      clearing = false;
    }
    // This page: it now shows what HOPS holds (no scan).
    await refresh();
  }

  function toggleAll(state: boolean) {
    // Added rows are read-only: bulk actions skip them. They also act on the rows shown only; ticks on rows the
    // search hides stay as they are. Rows already on your dashboards are never ticked by it: each is ticked by hand,
    // if at all (unticking all unticks them too).
    const rows = visibleResults.filter((r) => !r.added && !(state && isAlready(r)));
    for (const r of rows) {
      selected[r.id] = state;
      autoTicked.delete(r.id);
      waitingTick.delete(r.id);
    }
    saveTicks(rows);
  }
  function selectAllHigh() {
    // A row already on your dashboards keeps its tick as it is: never ticked for you.
    for (const r of tickable) {
      selected[r.id] = r.confidence === 'high';
      autoTicked.delete(r.id);
    }
    saveTicks(tickable);
  }

  const addedCount = $derived(results.reduce((n, r) => n + (r.added ? 1 : 0), 0));

  /** Why the last change failed (null: it didn't). */
  let lastChangeError: unknown = null;

  /**
   * Saves a change to a row (PATCH): the row as HOPS answered takes its place. False (and said, unless `quiet`) when
   * HOPS refused it or couldn't be reached. A result the latest scan no longer has is said once, and the page reads
   * the latest scan again; one that has become a tile meanwhile is said in HOPS's words, and shown as Added.
   */
  async function change(r: ShownResult, body: { choice?: 'none' | 'ticked' | 'ignored'; category?: string; edits?: Edits }, failed: string, quiet = false): Promise<boolean> {
    lastChangeError = null;
    try {
      replaceRow((await setResult(r.id, body)).result);
      return true;
    } catch (e) {
      lastChangeError = e;
      if (quiet) return false;
      if (await saidGone(e)) return false;
      toast.error(`${failed}: ${errorReason(e)}`);
      if (httpStatusOf(e) === 409) void refresh(); // already a tile: the read shows it Added
      return false;
    }
  }

  /** A change met a result that is no longer there (HOPS answers 404): said once, and the latest scan read again. */
  async function saidGone(e: unknown): Promise<boolean> {
    if (httpStatusOf(e) !== 404) return false;
    listNotice = RESULT_GONE;
    await refresh();
    return true;
  }

  const rowNameOf = (r: ShownResult) => nameDrafts[r.id] || r.name || r.host;
  const changesFailed = (r: ShownResult) => `The changes to "${rowNameOf(r)}" weren't saved`;

  /** A tick given or taken off by the admin, as saved: 'none' is a row nobody touched (a likely one comes ticked). */
  const choiceOf = (r: ShownResult) => (selected[r.id] ? 'ticked' : 'ignored');

  /** The row's tick (by hand), saved on it. */
  async function saveTick(r: ShownResult): Promise<void> {
    autoTicked.delete(r.id);
    waitingTick.delete(r.id);
    const sent = choiceOf(r), ofScan = heldScan;
    // Ticked or unticked again meanwhile (Tick all): this row once more, as it is now.
    if ((await change(r, { choice: sent }, changesFailed(r))) && heldScan === ofScan && choiceOf(r) !== sent) return saveTick(r);
  }

  /**
   * Tick all's and Tick all likely matches' ticks, each saved on its row as one given by hand is; a row the next visit
   * would show the same anyway is not sent. The first one HOPS refuses or doesn't answer ends it, said once with how
   * many weren't saved; one that became a tile meanwhile is passed over (it is then shown as Added).
   */
  function saveTicks(rows: ShownResult[]) {
    ticksSaving = Promise.allSettled([ticksSaving, sendTicks(rows)]);
  }
  async function sendTicks(rows: ShownResult[]) {
    const comesBackTicked = (r: ShownResult) => r.choice === 'ticked' || (r.choice === 'none' && r.confidence === 'high' && !isAlready(r));
    const left = rows.filter((r) => comesBackTicked(r) !== !!selected[r.id]);
    const ofScan = heldScan;
    let nowTiles = false;
    for (let i = 0; i < left.length; i++) {
      if (heldScan !== ofScan) return; // another scan's rows are on show now
      const sent = choiceOf(left[i]);
      if (await change(left[i], { choice: sent }, '', true)) {
        if (choiceOf(left[i]) !== sent) i--; // ticked or unticked again meanwhile: this row once more, as it is now
        continue;
      }
      const e = lastChangeError;
      if (httpStatusOf(e) === 409) {
        nowTiles = true;
        continue;
      }
      if (await saidGone(e)) return;
      const n = left.length - i;
      const failed = `Couldn't save your ticks for ${formatCount(n)} result${n === 1 ? '' : 's'} (${errorReasonShort(e)}).`;
      toast.error(destroyed // the page was left meanwhile: words that are true on any page
        ? `${failed} On Settings › Discovery, check the ticks before you click Add.`
        : `${failed} They stay as you set them only until you leave this page, so add the ones you want before then.`);
      break;
    }
    if (nowTiles) await refresh();
  }

  /** Your domain's switch, or another path: the row's link becomes that one, saved as a typed one is. */
  function useLink(r: ShownResult, url: string) {
    urlDrafts[r.id] = url;
    void persistRow(r);
  }

  // A Tile address changed (typed, picked or switched) to one a tile has: the row's default tick goes,
  // as for any row already on your dashboards (Task 164). A tick given by hand stays.
  function dropDefaultTickIfTile(r: ShownResult) {
    if (autoTicked.has(r.id) && isAlready(r)) selected[r.id] = false;
  }

  /** Saves the name and Tile address typed in the row (when they changed); false when HOPS refused or wasn't reached. */
  async function persistRow(r: ShownResult, quiet = false): Promise<boolean> {
    lastChangeError = null;
    // Saving is committing: the mark follows the Tile address now held.
    if (urlDrafts[r.id] !== undefined) urlCommitted[r.id] = urlDrafts[r.id];
    // A default tick stays a default tick through other edits (a typed address, a name), so a later
    // commit to a tile's address can still drop it; only a tick given by hand is kept (the checkbox).
    dropDefaultTickIfTile(r);
    if (r.added) return true; // read-only: HOPS would refuse it
    // An emptied name is HOPS's own again, shown as such (never a blank that quietly becomes another name).
    if (!(nameDrafts[r.id] ?? '').trim()) nameDrafts[r.id] = r.name;
    const edits = rowEdits(r, nameDrafts[r.id] ?? r.name, urlDrafts[r.id] ?? r.url);
    if (edits.name === r.edits.name && edits.url === r.edits.url) return true; // nothing to save
    return change(r, { edits }, changesFailed(r), quiet);
  }

  /** Edit…'s Save: the dialog's values are the row's (shown, saved on the row, and what Add creates). */
  // Saved first; the row takes the values only when HOPS accepted them. A refusal (the server's
  // tile checks, in the dialog's words) shows in the dialog, which stays open.
  let rowEditError = $state('');
  let rowEditBusy = $state(false);
  async function finishRowEdit(r: ShownResult, e: TileItem, extra: { size?: string; iconEntry?: PictureEntry }) {
    if (rowEditBusy) return;
    rowEditError = '';
    rowEditBusy = true;
    try {
      const saved = (await setResult(r.id, { edits: editsFromEntry(r, e, { size: extra.size }) })).result;
      // An icon picked from the list is drawn from its entry until the next read brings it with the scan's own.
      const picked = extra.iconEntry;
      if (picked && answer?.scan && !answer.scan.icons.some((x) => x.ref === picked.ref)) {
        answer.scan.icons = [...answer.scan.icons, picked];
      }
      replaceRow(saved);
    } catch (err) {
      rowEditBusy = false;
      if (httpStatusOf(err) === 404) {
        editingRow = null;
        await saidGone(err);
        return;
      }
      rowEditError = errorReason(err, "HOPS couldn't save the row's settings. Try again.");
      return;
    }
    rowEditBusy = false;
    nameDrafts[r.id] = e.name ?? '';
    urlDrafts[r.id] = urlCommitted[r.id] = e.link?.url ?? '';
    dropDefaultTickIfTile(r);
    autoTicked.delete(r.id);
    editingRow = null;
  }

  // The category list, read afresh when the page opens. Until it is (or when it can't be: LoadError
  // above the table) each row shows its category's name when known, never a drop-down from an old copy.
  let catsReady = $state(false);
  async function loadCategories() {
    catsReady = !(await loadDiscoveryCategories());
  }

  async function persistCategory(r: ShownResult) {
    if (r.added) return;
    const cat = categoryDrafts[r.id];
    if (!cat) return;
    await change(r, { category: cat }, `The category of "${rowNameOf(r)}" wasn't saved`);
  }

  // The rows Add adds: ticked, shown by the search, and not tiles yet. Ticks on hidden rows are kept but never
  // added while hidden.
  let selectedCount = $derived(promotableRows(visibleResults, selected).length);
  let hiddenTicked = $derived(hiddenTickedCount(results, visibleResults, selected));

  // Categories that will become folders when the user clicks Add: shown in the dialog, so the admin sees the
  // spread before committing.
  let categoriesInSelection = $derived.by(() => {
    // Named and iconned from the server's list, as the folders will be; a category that no longer
    // exists goes to Other (as the server files it).
    const counts = new Map<string, { label: string; icon: PictureEntry | undefined; count: number }>();
    for (const r of promotableRows(visibleResults, selected)) {
      const c = categoryShown($discoveryCategories.list, categoryDrafts[r.id] ?? r.category);
      const cur = counts.get(c.ref);
      counts.set(c.ref, { label: c.name, icon: c.icon, count: (cur?.count ?? 0) + 1 });
    }
    return sortedCategories([...counts].map(([ref, v]) => ({ id: ref, name: v.label, ...v })), DISCOVERY_FIRST_CATEGORY_IDS)
      .map((c) => ({ ref: c.id, label: c.label, icon: c.icon, count: c.count }));
  });

  // A ticked row whose Tile address was emptied: said, and nothing is added (the server would otherwise
  // fall back to the row's own link, which may be a tile already). Task 164 follow-up.
  function noAddressRow(): ShownResult | undefined {
    return promotableRows(visibleResults, selected).find((r) => urlDrafts[r.id] !== undefined && !urlDrafts[r.id].trim());
  }
  const noAddressText = (r: ShownResult) =>
    `"${rowNameOf(r)}" has no Tile address. Type one, or untick it, then click Add again.`;

  function openPromote() {
    if (selectedCount === 0) {
      toast.error('Tick at least one result to add');
      return;
    }
    const empty = noAddressRow();
    if (empty) {
      toast.error(noAddressText(empty));
      return;
    }
    showPromote = true;
  }

  async function doPromote(target: PromoteTarget) {
    if (!scan || promoting) return;
    const empty = noAddressRow();
    if (empty) {
      toast.error(noAddressText(empty));
      return;
    }
    promoting = true;
    listNotice = '';
    const rows = promotableRows(visibleResults, selected);
    // The names and addresses typed in the ticked rows are saved first. A row whose changes weren't saved stops the
    // add, said once (a result no longer there: the notice, and the latest scan read again).
    for (const r of rows) {
      if (!(await persistRow(r, true))) {
        promoting = false;
        if (await saidGone(lastChangeError)) {
          showPromote = false;
          return;
        }
        toast.error(`Nothing was added: the changes to "${rowNameOf(r)}" weren't saved (${errorReasonShort(lastChangeError)})`);
        return;
      }
    }
    try {
      const resp = await addResults(target, rows.map((r) => r.id));
      const dashName = target.newDashboard?.name ?? $dashboards.find((d) => d.id === target.dashboardId)?.name ?? '';
      const tiles = `${formatCount(resp.promoted)} tile${resp.promoted === 1 ? '' : 's'}`;
      toast.success(dashName ? `Added ${tiles} to "${dashName}"` : `Added ${tiles} to the dashboard`);
      if (resp.warning) showSaveWarning(resp.warning);
      // Take the committed document (a response without one marks the held
      // one stale and reloads it), so the tiles from before Add never show as current.
      applySavedLayout(resp);
      stopReading();
      // Take the user to where their new tiles now live; without one, this page reads the scan again (its rows Added).
      if (resp.dashboardPath) {
        try {
          await goto(dashboardHref(resp.dashboardPath));
        } catch (e) {
          toast.error(`Couldn't open "${dashName}": ${errorReason(e)}`);
        }
        if (destroyed) return;
      }
      promoting = false;
      showPromote = false;
      await refresh();
    } catch (e) {
      promoting = false;
      // Being edited in another browser: already said, with Take over editing (editLease.ts).
      if (e instanceof EditLeaseError) return;
      toast.error(`Couldn't add the tiles: ${e instanceof Error && e.message ? e.message : NO_REASON}`);
    }
  }

  const fmtTime = (ts?: string) => formatDate(ts, 'dateTime', $dateStyle);
</script>

{#snippet resultsTable(rows: ShownResult[], label: string)}
  <div class="table-scroll results-scroll"><table class="data-table results" aria-label={label}>
        <thead>
          <tr>
            <th class="check-col"></th>
            <th class="icon-col"></th>
            <th>Address</th>
            <th>Port</th>
            <th>How sure</th>
            <th>Category</th>
            <th>Name</th>
            <th>Tile address</th>
          </tr>
        </thead>
        <!-- Each result is its own <tbody>: its fields, then a full-width line with its actions (Task 51
             fix round 2), so the actions never start past the table's edge. One tbody per result lets
             the two lines share hover, the selected look and one separator. -->
    {#each rows as r (r.id)}
          {@const isAdded = r.added}
          {@const rowName = rowNameOf(r)}
          {@const addr = urlDrafts[r.id] || r.url}
          <tbody class="result row-group" class:selected={selected[r.id]} class:promoted={isAdded} data-result-id={r.id}>
            <tr class="fields">
              <td>
                {#if isAdded}
                  <Icon icon="mdi:check-circle-outline" width="20" class="promoted-icon" />
                {:else}
                  <input
                    type="checkbox"
                    aria-label={`Tick ${rowName}`}
                    bind:checked={selected[r.id]}
                    onchange={() => saveTick(r)}
                  />
                {/if}
              </td>
              <DiscoveryRowIcon row={r} {icons} notLoaded={!!iconsNotLoaded[r.id]} onNotLoaded={() => (iconsNotLoaded[r.id] = true)} />
              <td class:mono={!fromFile}>
                {#if fromFile}
                  <!-- From your file: the address in full, as the file wrote it, with its path. -->
                  <span class="file-address">{fileRowAddress(r)}</span>
                {:else}
                  {r.host}
                  {#if r.hostName}<div class="muted small">{r.hostName}</div>{/if}
                {/if}
                {#if r.gatewayNote}<div class="muted small" data-testid="gateway-note">{r.gatewayNote}</div>{/if}
                {#if behindNote(r)}<div class="muted small" data-testid="behind-note">{behindNote(r)}</div>{/if}
                {#if nameNoSiteNote(r)}<div class="muted small" data-testid="name-no-site-note">{nameNoSiteNote(r)}</div>{/if}
                {#if certNote(r)}<div class="muted small" data-testid="cert-note">{certNote(r, scanWarnings)}</div>{/if}
                {#if placesOf[r.id]}
                  <!-- Already on your dashboards (Task 146): the mark, under the row's other notes. It opens
                       the list of tiles on the full-width line under the row (too cramped in this cell at
                       720 px). Closed at first. -->
                  <button type="button" class="already-mark" data-testid="already-tile" aria-expanded={!!alreadyOpen[r.id]}
                    aria-controls={alreadyOpen[r.id] ? `already-${r.id}` : undefined} onclick={() => (alreadyOpen[r.id] = !alreadyOpen[r.id])}
                    ><Icon icon={alreadyOpen[r.id] ? 'mdi:chevron-down' : 'mdi:chevron-right'} width="16" /><span
                      class="badge badge--neutral">{alreadyMark(placesOf[r.id])}</span></button>
                {/if}
              </td>
              <td class="mono">{r.port || ''}</td>
              <td>
                {#if isAdded}
                  <span class="badge badge--accent" title="A tile on one of your dashboards already has this address: it won't be added again.">Added</span>
                {:else}
                  <span class="badge badge--{r.confidence === 'high' ? 'success' : r.confidence === 'medium' ? 'warning' : 'neutral'}">{r.confidence.charAt(0).toUpperCase() + r.confidence.slice(1)}</span>
                {/if}
              </td>
              <td class="cat-cell">
                {#if isAdded}
                  {@const catShown = categoryShown($discoveryCategories.list, r.category)}
                  <span class="cat-static">
                    <OneIcon icon={catShown.icon} size={14} />
                    {catShown.name}
                  </span>
                {:else if catsReady && !$discoveryCategories.error}
                  <CategorySelect
                    class="cat-select"
                    aria-label="Category of {rowName}"
                    categories={categoryOptions($discoveryCategories.list)}
                    firstIds={DISCOVERY_FIRST_CATEGORY_IDS}
                    bind:value={categoryDrafts[r.id]}
                    onchange={() => persistCategory(r)}
                  />
                {:else if $discoveryCategories.list.length > 0}
                  <span class="cat-static">{categoryShown($discoveryCategories.list, r.category).name}</span>
                {/if}
                {#if r.categoryNote}
                  <div class="muted small cat-note" data-testid="category-note">{isAdded ? noteWithoutChoice(r.categoryNote) : r.categoryNote}</div>
                {/if}
              </td>
              <td>
                <input
                  class="inline-input"
                  type="text"
                  aria-label="Name of the tile for {r.host}{r.port ? `:${r.port}` : ''}"
                  bind:value={nameDrafts[r.id]}
                  onblur={() => persistRow(r)}
                  disabled={isAdded}
                />
                {#if r.edits.edited}
                  <span class="badge badge--neutral edited-mark" data-testid="row-edited" title="Edited with Edit…: Add creates the tile with these settings">Edited</span>
                {/if}
              </td>
              <td>
                <InputWithIcon
                  class="inline-input mono"
                  ariaLabel={`Tile address for ${rowName}`}
                  bind:value={urlDrafts[r.id]}
                  onblur={() => persistRow(r)}
                  onenter={() => persistRow(r)}
                  disabled={isAdded}
                >
                  {#if isCopyOnlyURL(addr)}
                    <CopyButton
                      text={addr}
                      what="address"
                      pronoun="the address field"
                      iconOnly
                      class="field-icon"
                      ariaLabel={`Copy the address of ${rowName}`}
                      title="Copy the address, to paste into the program that opens it"
                    />
                  {:else if isValidUrl(addr)}
                    <a
                      href={addr}
                      target="_blank"
                      rel="noopener noreferrer"
                      class="field-icon open-link"
                      aria-label={`Open ${rowName} in a new tab`}
                      title="Open this address in a new tab"
                    >
                      <Icon icon="mdi:open-in-new" width="16" />
                    </a>
                  {:else}
                    <button type="button" class="field-icon open-link" disabled aria-label={`Open ${rowName} in a new tab`} title="Not a web address HOPS can open">
                      <Icon icon="mdi:open-in-new" width="16" />
                    </button>
                  {/if}
                </InputWithIcon>
                {#if rowPaths(r).length > 0 && !isAdded}
                  <!-- A row found by trying the file's path words: the other pages found on that site (each checked),
                       one click away (Your domain's switch, below, does the same for the link by name). -->
                  {@const choices = [r.url, ...rowPaths(r)]}
                  <div class="muted small path-choice" data-testid="path-choice">
                    <label>Other addresses:
                      <select class="path-select" aria-label={`Other addresses for ${rowName}`} value={choices.includes(addr) ? addr : ''}
                        onchange={(e) => { const v = (e.currentTarget as HTMLSelectElement).value; if (v) useLink(r, v); }}>
                        {#if !choices.includes(addr)}<option value="">(typed)</option>{/if}
                        {#each choices as c (c)}<option value={c}>{c}</option>{/each}
                      </select>
                    </label>
                  </div>
                {/if}
                {#if r.domain}
                  <!-- Your domain (Task 138): what the scan found at the machine's link by name (the server's words,
                       for the link the row uses), and the other link one click away. -->
                  {@const sw = isAdded ? null : domainSwitch(r.domain, addr)}
                  <div class="muted small domain-note" data-testid="domain-note">
                    {r.domain.words}
                    {#if sw}
                      <Button variant="secondary" size="small" ariaLabel={`${sw.label}, for ${rowName}`} onclick={() => useLink(r, sw.url)}>{sw.label}</Button>
                    {/if}
                  </div>
                {/if}
              </td>
            </tr>
            {#if !isAdded}
            <tr class="actions-line">
              <td colspan="8">
                {#if placesOf[r.id] && alreadyOpen[r.id]}
                  <!-- Each tile that uses this address, with the shared Locate (PlacesList, as the delete
                       question and HOPS helpers list places). -->
                  <div class="already-places" id={`already-${r.id}`} data-testid="already-places">
                    <PlacesList label={`Tiles that already use ${rowName}`} places={alreadyPlaces(placesOf[r.id])} />
                  </div>
                {/if}
                <!-- Create detector, then Edit…; left-aligned, wrapping. (Open and Copy sit inside the Tile address box.)
                     Names say which result each button belongs to. Create detector is on the rows no app's detector
                     recognised (the server says which): it is most useful there, since the admin can make an
                     unrecognised web service a recognised one with a couple of clicks. -->
                <div class="row-actions" role="group" aria-label={`Actions for ${rowName}`}>
                  {#if r.notRecognised}
                    <ActionButton
                      action="create"
                      small
                      label="Create detector"
                      ariaLabel={`Create detector from ${rowName}`}
                      onclick={() => createFromResult(r)}
                      title="Create a detector from this — HOPS will identify this service in future scans"
                    />
                  {/if}
                  <ActionButton action="edit" small class="edit-row" ariaLabel={`Edit ${rowName}`} onclick={() => editRow(r)}
                    title="Edit the tile this adds" />
                </div>
              </td>
            </tr>
            {/if}
          </tbody>
    {/each}
  </table></div>
{/snippet}

<div class="page">
  <header class="section-header">
    <h2 class="section-title">Discovery</h2>
    <div class="section-actions">
      <!-- E1 (a): the pages under Discovery, named as the sidebar names them; then Clear, for the latest scan (the
           destructive action left of the main one); then New scan, the main action, last on the right (rulebook 15). -->
      <Button variant="secondary" icon="mdi:file-search-outline" onclick={() => goto('/settings/discovery/file')}>
        Sites from a file
      </Button>
      <Button variant="secondary" icon="mdi:radar" onclick={() => goto('/settings/discovery/detectors')}>
        Detectors
      </Button>
      <!-- Diagnostics works from the latest scan: with none it is off, and says why (hover or focus). -->
      <span class="diag-wrap" title={diagnosticsOff ? diagnosticsOffReason : undefined}>
        <Button
          variant="secondary"
          icon="mdi:magnify-scan"
          disabled={diagnosticsOff}
          onclick={() => goto('/settings/discovery/diagnostics')}
        >
          Diagnostics
        </Button>
        {#if diagnosticsOff}<span class="sr-only">({diagnosticsOffReason})</span>{/if}
      </span>
      <!-- Clear (E1): off while the job runs (Task 119: HOPS won't clear it until it has finished) and with no scan,
           saying why on hover and to screen readers. -->
      <ActionButton action="clear" onclick={handleClear} busy={clearing} disabled={!!whyNoClear} title={whyNoClear || undefined}
        aria-describedby={whyNoClear ? 'clear-why' : undefined} />
      {#if whyNoClear}<span class="sr-only" id="clear-why">{whyNoClear}</span>{/if}
      <Button variant="primary" icon="mdi:radar" onclick={() => goto('/settings/discovery/new')}>
        New scan
      </Button>
    </div>
  </header>

  <p class="lede">
    Scan your home network for devices and services — web apps, NAS drives,
    smart-home devices, printers, UPSes — or check the sites listed in a file you
    already have (Sites from a file), then add the ones you want as tiles.
    HOPS keeps your latest scan or file check until you start another or click Clear, so you can start one now and
    pick from it later.
  </p>
  <p class="lede-aside">
    It's a head start, not magic: what it finds depends on your network and any
    firewalls or security software, so expect a few wrong guesses and a few
    misses. Nothing is added until you click <b>Add … to dashboard</b>. HOPS ticks
    the results it is surest of: untick any you don't want. Use
    <b>Diagnostics</b> to teach HOPS about anything it didn't recognise.
  </p>
  <DetectorHonestyNote />

  {#if scan}
    <!-- The latest scan's own line (E1 (a)): what it was, with its own buttons beside it. -->
    <div class="scan-line" data-testid="scan-line">
      <div class="sub">
        {#if fromFile}
          From your file · {fmtTime(scan.startedAt)}
        {:else}
          <span class="mono">{scan.ranges}</span> · {SCAN_KIND[scan.intensity ?? ''] ?? scan.intensity} · {fmtTime(scan.startedAt)}
          {#if scan.domainTried}· Your domain: {scan.domainTried}{/if}
        {/if}
      </div>
      {#if running}
        <div class="scan-actions">
          <!-- THE Cancel (ActionButton), with the job named (fix round 1, M7). -->
          <ActionButton action="cancel" label={fromFile ? 'Cancel check' : 'Cancel scan'} onclick={handleCancel} />
        </div>
      {:else if !fromFile}
        <!-- A check has none: to check a file again, Sites from a file is in the header (E1 (a), one way). -->
        <div class="scan-actions">
          <Button variant="secondary" icon="mdi:radar" onclick={handleRescan} disabled={rescanning}>
            {rescanning ? 'Starting…' : 'Re-scan'}
          </Button>
          <Button variant="secondary" icon="mdi:pencil-box-outline" onclick={handleEditAndRescan}>
            Edit & re-scan
          </Button>
        </div>
      {/if}
    </div>
    <p class="scan-lede">
      {#if fromFile}What this check found. Tick the sites you want, then add them to a dashboard as tiles.
      {:else}What this scan found. Tick the devices and services you want, then add them to a dashboard as tiles.{/if}
    </p>
  {/if}

  {#each answer?.problems ?? [] as problem (problem)}
    <!-- What HOPS couldn't check about the scan while reading it (the server's words). -->
    <div class="alert-error scan-error" role="alert">{problem}</div>
  {/each}

  {#if listNotice}
    <div class="list-notice" role="alert" data-testid="list-notice">
      <span>{listNotice}</span>
      <PanelClose onclick={() => (listNotice = '')} />
    </div>
  {/if}

  {#if loading && !answer}
    <p class="muted">Loading…</p>
  {:else if loadError && !answer}
    <LoadError what="the latest scan" error={loadError} onretry={retryLoad} />
  {:else if noScan}
    {#if loadError}
      <LoadError what="the latest scan" error={loadError} stale staleNote="This was loaded earlier and may be out of date." onretry={retryLoad} />
    {/if}
    <!-- Read, and there is no scan: never run, or it was cleared (never said for a read that failed). -->
    <NoScanYet />
  {:else if scan}

    {#if loadError}
      <LoadError
        what={`this ${scanWord}`}
        error={loadError}
        stale
        staleNote="What is shown below was loaded earlier and may be out of date."
        note={running ? 'HOPS keeps trying by itself (reconnecting…).' : undefined}
        onretry={retryLoad}
      />
    {/if}
    <div class:stale-data={!!loadError}>

    {#if running}
      <!-- One ProgressBar (rulebook 52): its words hold the count and the phase, read out as they change. -->
      <div class="progress" data-testid="scan-progress">
        <ProgressBar value={scan.progressDone} max={scan.progressTotal} label={fromFile ? 'Progress of the check' : 'Addresses scanned'}
          text={progressText(scan, live?.phase ?? '', live?.progressOf ?? '')} />
        {#if (live?.recentHosts ?? []).length > 0}
          <p class="recent muted small">Now: <span class="mono">{live?.recentHosts.slice(0, 5).join(', ')}</span></p>
        {/if}
      </div>
    {:else if scan.state === 'failed'}
      <div class="alert-error scan-error" role="alert" data-testid="scan-failed">{endSentence(scan.failureWords || `Couldn't finish the ${scanWord}`)}</div>
    {/if}

    {#if warningLines.length > 0 || scan.outOfTimeWords || scan.warningsLostWords}
      <div class="status-banner boxed lines warnings" role="alert">
        <Icon icon="mdi:alert-outline" width="20" />
        <div>
          <!-- THE group heading over its list (app.css .line-group; tenet 12): the same element and look as the notices'
               list and the Import dialog's groups, inside the banner's text as theirs are (round 9 of the 3.6c list
               fixes, item 4). -->
          <div class="line-group">
            <strong class="line-group-heading">{warningsHeading(scan.state, scanWord)}</strong>
            <ul>
              {#each warningLines as w, i (i)}<li>{w}</li>{/each}
              {#if scan.warningsLostWords}
                <!-- Task 161 follow-up (N10): a warning that couldn't be saved is a real failure: the warnings box. -->
                <li data-testid="warnings-lost">{scan.warningsLostWords}</li>
              {/if}
              {#if scan.outOfTimeWords}
                <li data-testid="out-of-time-warning">
                  {scan.outOfTimeWords} See what HOPS couldn't finish on
                  <a href="/settings/discovery/diagnostics#out-of-time">Settings › Discovery › Diagnostics</a>.
                </li>
              {/if}
            </ul>
          </div>
        </div>
      </div>
    {/if}

    {#if fromFile}
      <!-- Where every address of the file went (Task 142): the server's counts, then each group with its addresses. -->
      <FileCheckGroups {scan} alreadyRows={fileRowsAlready} {dashboardsKnown} />
    {/if}

    {#if domainNote}
      <!-- Your domain (Task 138): the counts of what each named machine's link gave, the file note's look. -->
      <p class="status-banner boxed tone-info domain-summary" role="status" data-testid="domain-summary">
        <Icon icon="mdi:information-outline" width="20" />
        <span>{domainNote}</span>
      </p>
    {/if}

    {#if scan.leftOut.length > 0}
      {@const n = scan.leftOut.length}
      <p class="status-banner boxed tone-info left-out-note" role="status" data-testid="left-out-note">
        <Icon icon="mdi:information-outline" width="20" />
        <span>
          {formatCount(n)} other answer{n === 1 ? " wasn't a web page, so it isn't" : "s weren't web pages, so they aren't"} listed.
          See {n === 1 ? 'it' : 'them'} on <a href="/settings/discovery/diagnostics#not-listed">Settings › Discovery › Diagnostics</a>.
        </span>
      </p>
    {/if}

    {#if results.length === 0}
      {#if scan.state === 'cancelled'}
        <EmptyState icon="mdi:cancel">
          {#if fromFile}
            Check cancelled before any site answered. To check again, give HOPS the file again on <a href="/settings/discovery/file">Settings › Discovery › Sites from a file</a>.
          {:else}
            Scan cancelled before any services were found. Click <b>Re-scan</b> above when you're ready.
          {/if}
        </EmptyState>
      {:else if scan.state === 'complete'}
        <EmptyState icon="mdi:magnify-close" data-testid={fromFile ? 'file-empty' : undefined}>
          {#if fromFile}
            {#if scan.file?.countsWords}
              The groups above say where each address went.
            {:else}
              The check finished with no sites to add. The note above says what went wrong.
            {/if}
          {:else}
            The scan finished and found {scan.leftOut.length > 0 ? 'no web pages' : 'nothing'} at {scan.ranges}. Check the
            addresses{scan.intensity === 'full' ? '' : `, or scan again with ${scan.intensity === 'light' ? '' : 'Light or '}Thorough`} (Edit &amp; re-scan).
          {/if}
        </EmptyState>
      {:else if scan.state === 'failed'}
        <!-- Task 161 (L3): a failed job with no rows says it stopped, under the red banner above. -->
        <EmptyState icon="mdi:alert-circle-outline" data-testid="failed-empty" text={`The ${scanWord} stopped before it found anything.`} />
      {:else}
        <EmptyState text="No results yet." />
      {/if}
    {:else}
      <SearchField bind:value={resultQuery} bind:input={resultSearchBox} placeholder="Name, address or category…"
        found={visibleResults.length} total={results.length} />
      {#if visibleResults.length === 0 && resultQuery.trim()}
        <EmptyState text={nothingMatches(resultQuery)} clear={{ label: clearLabel(), onclick: () => (resultQuery = ''), focus: () => resultSearchBox }} />
      {/if}
      <div class="curate-toolbar">
        <div class="bulk">
          <TickAll checked={allShownTicked} some={someShownTicked} filtered={resultsFiltered} disabled={tickable.length === 0} onchange={toggleAll} />
          <Button variant="secondary" size="small" onclick={selectAllHigh}>Tick all likely matches</Button>
        </div>
        <!-- Any scan, any search: ticked rows it hides are said, never quiet. -->
        {#if hiddenTicked > 0}
          <p class="hint hidden-ticked" role="status" data-testid="hidden-ticked">{hiddenTickedMessage(hiddenTicked)} <Button variant="secondary" size="small" onclick={() => (resultQuery = '')}>Show all</Button></p>
        {/if}
        <div class="bulk">
          {#if addedCount > 0}
            <span class="muted">{formatCount(addedCount)} already added ·</span>
          {/if}
          <span class="muted">{formatCount(selectedCount)} ticked</span>
          <Button
            variant="primary"
            icon="mdi:check-bold"
            disabled={selectedCount === 0}
            onclick={openPromote}
          >
            Add {formatCount(selectedCount)} to dashboard
          </Button>
        </div>
      </div>

      {#if dashboardsError}
        <!-- Never quiet (Task 142): a failed read of the dashboards is said, also when an earlier copy is
             still used for the comparison (fix round 2, r1). -->
        <LoadError what="your dashboards" error={dashboardsError}
          note={dashboardsKnown ? undefined : "So HOPS can't say which of these are already on your dashboards: none is marked, and none is ticked for you."}
          stale={dashboardsKnown} staleNote="The rows are compared with the dashboards read earlier, which may be out of date."
          retryLabel="Retry reading your dashboards" onretry={() => loadConfig()} />
      {:else if !dashboardsKnown}
        <p class="muted small" role="status" data-testid="reading-dashboards">Reading your dashboards to find which of these you already have…</p>
      {/if}
      {#if dashboardsKnown && alreadyCount > 0 && !fromFile}
        <!-- A file check says it in its note above (FileCheckGroups). -->
        <p class="muted small" data-testid="already-count">{alreadyCountText(alreadyCount)}.</p>
      {/if}
      {#if dashboardsKnown && results.length > 0}
        <!-- The one rule (Task 164), so a row that isn't marked is never a puzzle. -->
        <p class="muted small" data-testid="already-rule">{ALREADY_RULE}</p>
      {/if}
      {#if $discoveryCategories.error}
        <LoadError what="the discovery categories" error={$discoveryCategories.error} stale={$discoveryCategories.loaded} retryLabel="Retry the discovery categories" onretry={loadCategories} />
      {/if}
      <ManageLink to="discovery-categories" link />
      {#if visibleResults.length > 0}
        {@render resultsTable(visibleResults, fromFile ? 'Sites found' : 'Results')}
      {/if}
    {/if}
    </div>
  {/if}
</div>

{#if showPromote && scan}
  <PromoteDialog
    count={selectedCount}
    categories={categoriesInSelection}
    busy={promoting}
    onSubmit={doPromote}
    onCancel={() => (showPromote = false)}
  />
{/if}

{#if editingRow}
  {@const r = editingRow.r}
  <EntryEditModal
    forRow
    entry={editingRow.entry}
    pageIcon={rowPageIcon(r)}
    rowHopsIcon={rowHopsPointer(r)}
    onSave={(e, extra) => finishRowEdit(r, e, extra)}
    onCancel={() => (editingRow = null)}
    saveError={rowEditError}
    busy={rowEditBusy ? 'save' : undefined}
  />
{/if}

{#if bootstrapSeed}
  <DetectorEditModal
    detector={null}
    seed={bootstrapSeed}
    onSave={handleBootstrapSave}
    onCancel={() => (bootstrapSeed = null)}
  />
{/if}

<style>
  /* Width, title and header-action layout come from the settings shell. */
  .page { color: var(--text-primary); }
  /* The latest scan's line: what it was, its buttons beside it (wrapping when narrow). */
  .scan-line { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 0.5rem 1rem; margin: 1rem 0 0.25rem; }
  .scan-actions { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  .sub { color: var(--text-secondary); font-size: var(--font-small); }
  .scan-lede { margin: 0 0 1rem; color: var(--text-secondary); }

  .muted { color: var(--text-secondary); }
  .small { font-size: var(--font-tiny); }
  .edited-mark { margin-left: 0.35rem; font-size: var(--font-tiny); }
  .list-notice {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    margin: 0 0 0.75rem;
    padding: 0.6rem 0.8rem;
    border-left: 3px solid var(--color-error-text);
    background: var(--bg-secondary);
    color: var(--text-primary);
  }
  .list-notice span { flex: 1; }
  .mono { font-family: var(--font-mono); }
  /* A web address in the normal font (rulebook decision 14), wrapping when long. */
  .file-address { overflow-wrap: anywhere; }
  .scan-error { margin-bottom: 1rem; }
  /* Your domain's summary: the warnings box's spacing. */
  .domain-summary { margin: 0 0 1rem; }
  /* Your domain's line under a row's link, its switch button beside it (wrapping when narrow). */
  .domain-note { display: flex; flex-wrap: wrap; align-items: center; gap: 0.25rem 0.5rem; margin-top: 0.25rem; overflow-wrap: anywhere; }
  .progress { margin-bottom: 1rem; }
  .recent { margin: 0.4rem 0 0; }
  /* The look is app.css .status-banner.boxed (warning): the theme's colours. */
  /* The card and its list are app.css's .status-banner.boxed.lines and .line-group (shared with the Import dialog,
     review 3.6c list r10, R10-12); this only sets its place on the page. */
  .warnings {
    margin: 0 0 1rem;
  }

  .curate-toolbar .hidden-ticked {
    flex-basis: 100%;
    order: 10;
    margin: 0;
  }
  /* A row's "Already a tile (n)": opens its list of tiles on the line under the row. */
  .already-mark {
    display: inline-flex; align-items: center; gap: 0.2rem; margin-top: 0.25rem; padding: 0;
    background: none; border: 0; cursor: pointer; color: var(--accent-text); font: inherit;
  }
  .already-places { margin: 0 0 0.5rem; font-size: var(--font-small); }
  /* Locate right after its place, never at the far end of a table wider than the window (720 px). */
  .already-places :global(li) { justify-content: flex-start; }
  .path-choice { margin-top: 0.25rem; }
  .path-select { max-width: 100%; }
  .curate-toolbar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 1rem;
    margin: 1rem 0;
  }
  .bulk { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }

  /* table.results chrome ships from .data-table. Only padding +
     row-state tweaks specific to the curate view remain. */
  table.results th, table.results td { padding: 0.55rem 0.8rem; vertical-align: top; }
  /* One result = one <tbody>: fields line + actions line, one hover, one selected look, one separator. */
  table.results tbody.result.selected { background: rgba(79,140,255,0.05); }
  /* Half a step: the secondary buttons (--bg-tertiary) must not vanish into a hovered result. */
  table.results tbody.result:hover { background: color-mix(in srgb, var(--bg-tertiary) 45%, transparent); }
  /* Hovered and selected: keep the selected tint under the hover. */
  table.results tbody.result.selected:hover { background: color-mix(in srgb, rgba(79,140,255,0.12) 60%, var(--bg-tertiary) 25%); }
  .check-col { width: 1%; }
  .icon-col { width: 1%; }
  /* A container, so the cells tighten when the table frame is narrow (not the window). */
  .results-scroll { container-type: inline-size; position: relative; }
  @container (max-width: 60rem) {
    /* Tighter cells, and Name / Address never squeezed to a few letters. */
    table.results th, table.results td { padding: 0.5rem 0.4rem; }
    .inline-input { min-width: 7rem; }
  }
  .inline-input {
    width: 100%;
    padding: 0.2rem 0.4rem;
  }

  /* Confidence + promoted badges now use the shared .badge / .badge--{tone}
     taxonomy in app.css. No page-local CSS needed. */

  .cat-cell { vertical-align: middle; }
  .cat-cell :global(.cat-select) {
    padding: 0.2rem 0.4rem;
    max-width: 9rem;
  }
  .cat-note { max-width: 14rem; margin-top: 0.2rem; }

  .cat-static {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    color: var(--text-secondary);
    font-size: var(--font-small);
  }

  /* Promoted rows fade slightly to signal "this one's done"; the icon in
     the checkbox cell takes the row's accent so it doesn't look ticked. */
  table.results tbody.result.promoted { background: color-mix(in srgb, var(--color-accent-violet) 4%, transparent); }
  table.results tbody.result.promoted td { color: var(--text-secondary); }
  table.results tbody.result.promoted :global(.promoted-icon) { color: var(--color-success-text); }
  table.results tbody.result.promoted .inline-input:disabled {
    color: var(--text-secondary);
    cursor: not-allowed;
  }

</style>
