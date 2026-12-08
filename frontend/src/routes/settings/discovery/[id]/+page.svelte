<script lang="ts">
  import { LOGS_HAVE_REASON, IF_IT_KEEPS_HAPPENING } from '$lib/utils/reportWhere';
  import { formatDate, dateStyle, isKnownTime } from '$lib/utils/dateTime';
  import { formatCount } from '$lib/utils/formatCount';
  import ProgressBar from '$lib/components/shared/ProgressBar.svelte';
  import InputWithIcon from '$lib/components/shared/InputWithIcon.svelte';
  import CopyButton from '$lib/components/shared/CopyButton.svelte';
  import BackLink from '$lib/components/shared/BackLink.svelte';
  import { pageTitleOverride } from '$lib/settings/settingsPages';
  import { iconSrc, chosenIconOnError } from '$lib/utils/packagedIcon';
  import { themeBackdrop } from '$lib/stores/themeBackdrop';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import PanelClose from '$lib/components/shared/PanelClose.svelte';
  import SearchField from '$lib/components/shared/SearchField.svelte';
  import TickAll from '$lib/components/shared/TickAll.svelte';
  import EmptyState from '$lib/components/shared/EmptyState.svelte';
  import { nothingMatches, clearLabel } from '$lib/utils/noMatch';
  import LoadError from '$lib/components/shared/LoadError.svelte';
  import { errorReason, errorReasonInline } from '$lib/utils/errors';
  import { warningsHeading } from '$lib/utils/scanWarnings';
  import { onMount, onDestroy } from 'svelte';
  import { goto } from '$app/navigation';
  import { page } from '$app/state';
  import Icon from '@iconify/svelte';
  import { drawnIconName } from '$lib/icons/iconSets';
  import OneIcon from '$lib/components/shared/OneIcon.svelte';
  import { hoverCard } from '$lib/utils/hoverCard';
  import Button from '$lib/components/shared/Button.svelte';
  import { isAuthenticated, waitForAuthChecked } from '$lib/stores/auth';
  import { isValidUrl } from '$lib/utils/url';
  import { toast } from '$lib/stores/toast';
  import { confirm } from '$lib/stores/confirmModal';
  import { loadConfig, applySavedLayout, dashboardHref, showSaveWarning, dashboards, config, configError, needsWholeConfig, otherDashboards } from '$lib/stores/config';
  import { tilePlaces, rowPlaces, alreadyMark, alreadyPlaces, alreadyCountText, ALREADY_RULE, type TilePlace } from '$lib/settings/onDashboards';
  import PlacesList from '$lib/components/shared/PlacesList.svelte';
  import FileCheckGroups from '$lib/components/admin/FileCheckGroups.svelte';
  import {
    getScan, cancelScan, deleteScan, updateScanResult, promoteScan, createScan, EditLeaseError, ResultsGoneError, FieldError,
    createDetector, getScanDiff, type FileCheckNotes,
    type ScanDiff,
    type DiscoveryScan, type DiscoveryResult, type DiscoveryReplacement,
    type DiscoveryDetector, type DiscoveryDetectorInput, type PromoteTarget,
  } from '$lib/utils/api';
  import DetectorEditModal from '$lib/components/admin/DetectorEditModal.svelte';
  import PromoteDialog from '$lib/components/admin/PromoteDialog.svelte';
  import CategorySelect from '$lib/components/shared/CategorySelect.svelte';
  import { sortedCategories } from '$lib/utils/categoryOrder';
  import ManageLink from '$lib/components/shared/ManageLink.svelte';
  import {
    discoveryCategories, loadDiscoveryCategories, categoryOptions, categoryShown, noteWithoutChoice, DISCOVERY_FIRST_CATEGORY_IDS, OTHER_CATEGORY
  } from '$lib/settings/discoveryCategories';
  import { promotableRows, hiddenTickedCount, hiddenTickedMessage, untickUnchangedDefaults } from '$lib/settings/discoverySelection';
  import { rowIcon, draftFromOverrides, rowEntry, draftFromEntry, rowOverrides, vanishedRows, vanishedMessage, SITE_NO_ICON, titleSignature, type RowDraft } from '$lib/settings/discoveryRowTile';
  import EntryEditModal from '$lib/components/admin/EntryEditModal.svelte';
  import { isFileScan, isFileRow, fileRowAddress, SCAN_KIND, progressText, deleteScanQuestion, deleteWhyNot, cancelToast, fileWarningLines, rowPaths, rowPathsChecked, behindNote, nameNoSiteNote, isPathWordRow, warningsNotKeptText } from '$lib/settings/fileSites';
  import { NO_REASON, NO_REASON_SHORT } from '$lib/utils/errors';
  import { domainLine, domainSwitch, domainSummary, normaliseDomain, OLD_DOMAIN_NOTE } from '$lib/settings/domainLinks';
  import type { TileItem } from '$lib/types';
  // Task 161 (M3, fix round M-d): a row whose saved changes, or what HOPS found for it, couldn't be read back
  // says which, in its own words.
  const OVERRIDES_UNREADABLE = "HOPS couldn't read the changes you made to this row, so it shows what HOPS found. Make your changes again before adding it. " + LOGS_HAVE_REASON + '.';
  const foundUnreadable = (file: boolean) =>
    `HOPS couldn't read some of what it found for this row (such as its icon and other paths), so they aren't shown. ${file ? 'Give HOPS the file again in Settings › Discovery › Sites from a file' : 'Click Re-scan above'} to find them again. ${LOGS_HAVE_REASON}.`;

  const scanId = $derived(page.params.id ?? '');

  let scan = $state<DiscoveryScan | null>(null);
  let results = $state<DiscoveryResult[]>([]);
  let recentHosts = $state<string[]>([]);
  let phase = $state('');
  let progressOf = $state('');
  let warnings = $state<string[]>([]);
  // Task 161: names HOPS couldn't look up (typed), and why warnings may not all be shown.
  let namesMissing = $state(false);
  let warningsNotKept = $state('');
  // Some warnings couldn't be saved (N10): said in the warnings box, not as an information note.
  const warningsLost = $derived(warningsNotKept === 'some-lost' ? warningsNotKeptText(warningsNotKept, scan) : '');
  // Your domain (Task 138): what the scan found when it tried each named machine's link, counted.
  let domainNote = $derived(domainSummary(results, scan?.domainLinks, scan?.state, namesMissing));
  // The machines this scan ran out of time on, named (Task 119); shown with the warnings and a link
  // to this scan's Diagnostics.
  let outOfTime = $state('');
  // Answers that weren't web pages, so aren't listed (Task 114): their count, and a link to them in
  // Diagnostics › Not listed. A count that couldn't be read is said, never as none.
  let leftOutCount = $state(0);
  let leftOutError = $state('');
  // Cursor for delta polling. After each successful poll, set to the
  // max createdAt seen so far; the next poll only fetches rows
  // at or after this (the server is inclusive: one-second timestamps; rows we already have are skipped by id). Cleared when navigating to a different
  // scan (in the scanId effect below).
  let lastResultTs = $state('');
  let loading = $state(true);
  let loadError = $state('');
  let pollTimer: ReturnType<typeof setTimeout> | null = null;
  let stopped = false;
  // Count of consecutive failed polls. Resets on success. Drives the
  // exponential backoff so a flaky network doesn't hammer the API and
  // doesn't freeze the live progress UI either.
  let pollFailCount = 0;

  // Curate state — selected IDs + per-row override drafts (name, url).
  // We sync to the server via PATCH on blur so a half-curated draft
  // survives a reload.
  let selected = $state<Record<string, boolean>>({});
  // Rows ticked only because they are high confidence; the admin has not touched them.
  let autoTicked = new Set<string>();
  let nameDrafts = $state<Record<string, string>>({});
  let urlDrafts = $state<Record<string, string>>({});
  // The Tile address as last committed (blur, Enter, a switch or path pick, Edit…, or as read): what
  // "Already a tile" is worked out from (Task 164 follow-up), never each keystroke, so typing through a
  // tile's address on the way to another one never changes the mark or drops a default tick.
  let urlCommitted = $state<Record<string, string>>({});

  // Local per-row category override before any PATCH lands. Lets the
  // dropdown reflect the user's choice immediately without waiting on
  // the server round-trip.
  let categoryDrafts = $state<Record<string, string>>({});

  // Edit…: a row edited with the tile dialog. Its other tile fields (icon, description, open mode,
  // size, away address, status check, colours) and whether it was edited; saved on the row and used by Add.
  let rowDrafts = $state<Record<string, RowDraft>>({});
  let editedRows = $state<Record<string, boolean>>({});
  // Rows removed (or, on an old scan, replaced) while the page listed them (said once, in words;
  // never per row or by id).
  let listNotice = $state('');
  let editingRow = $state<{ r: DiscoveryResult; entry: TileItem } | null>(null);
  /** Edit…: opens the tile dialog with the row as it is now (taken once, so polling never resets it). */
  function editRow(r: DiscoveryResult) {
    rowEditError = '';
    editingRow = { r, entry: rowEntry(r, nameDrafts[r.id] ?? r.suggestedName, urlDrafts[r.id] ?? r.suggestedUrl, rowDrafts[r.id] ?? {}) };
  }
  /** The icon a row shows: exactly the one its tile gets. */
  const shownIcon = (r: DiscoveryResult) => rowIcon(r);

  // Promote dialog (PromoteDialog picks the target from the v3 tree).
  let showPromote = $state(false);
  let promoting = $state(false);
  let rescanning = $state(false);

  // What's new since the previous completed scan of this range.
  type DiffFilter = 'new' | 'all' | 'gone';
  let diff = $state<ScanDiff | null>(null);
  let diffError = $state('');
  let diffFilter = $state<DiffFilter>('all');
  let diffLoadedFor = '';
  const finished = $derived(scan?.state === 'complete' || scan?.state === 'promoted');
  $effect(() => {
    const id = scan?.id;
    // A check of a file looks only at that file: it is never compared with another file's check.
    if (!id || !finished || isFileScan(scan) || diffLoadedFor === id) return;
    diffLoadedFor = id;
    diff = null;
    diffError = '';
    getScanDiff(id).then((d) => {
      if (scan?.id !== id) return;
      diff = d;
      if (d.comparable) untickUnchangedDefaults(selected, autoTicked, d.states);
      // Default to the changes when there is something to compare against.
      diffFilter = d.comparable ? 'new' : 'all';
    }).catch((e) => {
      if (scan?.id !== id) return;
      diffError = e instanceof Error && e.message ? e.message : NO_REASON_SHORT;
    });
  });
  // The search (SearchField, rulebook 28): name, address, host or category.
  let resultQuery = $state('');
  let resultSearchBox = $state<HTMLInputElement>();
  const diffShown = $derived(
    diff?.comparable && diffFilter === 'new'
      ? results.filter((r) => diff!.states[r.id] === 'new' || diff!.states[r.id] === 'changed')
      : results
  );
  const visibleResults = $derived.by(() => {
    const q = resultQuery.trim().toLowerCase();
    if (!q) return diffShown;
    return diffShown.filter((r) =>
      [r.suggestedName, r.suggestedUrl, r.host, r.hostname ?? '', r.category].some((t) => t.toLowerCase().includes(q))
    );
  });
  const resultsFiltered = $derived(visibleResults.length < results.length);
  // Already on your dashboards (Task 142; on the row since Task 146): a row whose Tile address (as shown)
  // or one of its other paths is a tile's web address on any dashboard (Task 164) stays in its place in the list, marked "Already a tile (n)" with a closed list
  // of those tiles (each with Locate), unticked and never ticked by Select all (it would be a duplicate).
  // It can still be ticked by hand. Read from the dashboards HOPS holds; when they can't be read, that
  // is said and no row is marked.
  // Known: every dashboard is held. Until then the rows wait unticked under a quiet "reading" line; only a
  // real failure is said as one (LoadError), never the wait (fix round 1, I6).
  const dashboardsKnown = $derived(!!$config && !needsWholeConfig($config));
  const dashboardsError = $derived(
    $configError || (typeof $otherDashboards === 'object' && $otherDashboards !== null ? $otherDashboards.error : '')
  );
  const places = $derived(dashboardsKnown ? tilePlaces($config) : new Map<string, TilePlace[]>());
  const placesOf = $derived.by(() => {
    const out: Record<string, TilePlace[]> = {};
    for (const r of results) {
      if (r.curateState === 'promoted') continue; // added by this job: it stays in the list, marked Added
      // Its Tile address as committed (typed, picked or switched; Task 164): an edit re-evaluates the
      // mark. An emptied address matches nothing (and the row can't be added until it has one).
      const p = rowPlaces(r, places, urlCommitted[r.id] ?? r.suggestedUrl);
      if (p.length > 0) out[r.id] = p;
    }
    return out;
  });
  const isAlready = (r: DiscoveryResult) => !!placesOf[r.id];
  // The rows Tick all and Tick all likely matches act on: shown, not added yet, not already a tile.
  const tickable = $derived(visibleResults.filter((r) => r.curateState !== 'promoted' && !isAlready(r)));
  const alreadyCount = $derived(results.filter((r) => isAlready(r)).length);
  // Which rows' "Already a tile" lists are open (closed at first).
  let alreadyOpen = $state<Record<string, boolean>>({});
  // A row that turns out to be on a dashboard loses a default tick; a tick given by hand stays. Rows
  // read before the dashboards wait unticked (waitingTick) and get their default tick only once the
  // dashboards are known and they aren't on one, so no row is shown ticked and then unticked.
  let waitingTick = new Set<string>();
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
      // Not a row the comparison with the earlier scan calls unchanged (fix round 2, R1): those are never
      // ticked for you, whichever answer came first (the diff unticks a default tick it finds).
      if (diff?.comparable && diff.states[r.id] === 'unchanged') continue;
      if (!isAlready(r) && r.curateState === 'pending' && !selected[r.id]) {
        selected[r.id] = true;
        autoTicked.add(r.id);
      }
    }
    waitingTick = new Set();
  });
  // For a file check: the file's own rows, and how many of them are already on your dashboards (a row
  // found by trying a path the file names isn't an address of the file).
  const fileRows = $derived(results.filter((r) => !isPathWordRow(r)).length);
  const fileRowsAlready = $derived(results.filter((r) => !isPathWordRow(r) && isAlready(r)).length);
  const allShownTicked = $derived(tickable.length > 0 && tickable.every((r) => selected[r.id]));
  const someShownTicked = $derived(visibleResults.some((r) => r.curateState !== 'promoted' && selected[r.id]));
  // "the 18 Nov 2026 scan"; one whose time HOPS didn't send reads "the earlier scan", never a blank.
  // A "From your file" scan is a check of the addresses in one file: it is called a check.
  const fromFile = $derived(isFileScan(scan));
  const scanWord = $derived(fromFile ? 'check' : 'scan');
  // The title names the job: a check's results are "Check results" (the browser tab too).
  const pageTitle = $derived(fromFile ? 'Check results' : 'Scan results');
  $effect(() => {
    pageTitleOverride.set(pageTitle);
    return () => pageTitleOverride.set(null);
  });
  // A file check's own counts and groups, kept with it (Tasks 126 and 142): what the file held and where
  // every address went (FileCheckGroups, below). Unreadable is said (LoadError), never shown as none.
  let fileNotes = $state<FileCheckNotes | null>(null);
  let fileNotesError = $state('');
  const fileSummary = $derived(fileNotes?.summary ?? null);
  const fileWarnings = $derived(fromFile ? fileWarningLines(fileNotes) : []);
  // Why Delete is off while the job runs (Task 119); '' once it has finished.
  const whyNoDelete = $derived(deleteWhyNot(scan));
  const scanOf = (ts?: string) => (isKnownTime(ts) ? `the ${formatDate(ts, 'date', $dateStyle)} ${scanWord}` : `the earlier ${scanWord}`);

  onMount(async () => {
    await waitForAuthChecked();
    if (!$isAuthenticated) {
      goto('/settings', { replaceState: true }); // logged out: Settings asks for the password in place
      return;
    }
    // The scan is read by the scanId effect below (once), alongside the dashboards: never twice.
    void loadCategories();
    await loadConfig();
  });

  onDestroy(() => {
    stopped = true;
    if (pollTimer) clearTimeout(pollTimer);
  });

  // SvelteKit reuses this component when navigating between
  // /settings/discovery/[id] URLs (e.g. after rescan creates a new scan
  // and we goto its page). `onMount` doesn't re-fire in that case, so
  // we need an effect that watches scanId and triggers a fresh load
  // when it changes. Without this, the URL updates but the page still
  // shows the previous scan's data.
  let lastLoadedScanId = '';
  $effect(() => {
    const id = scanId;
    if (!id || id === lastLoadedScanId) return;
    if (!$isAuthenticated) return;
    lastLoadedScanId = id;
    // Reset state from the previous scan before reloading.
    scan = null;
    results = [];
    recentHosts = [];
    phase = '';
    warnings = [];
    namesMissing = false;
    warningsNotKept = '';
    outOfTime = '';
    fileNotes = null;
    fileNotesError = '';
    lastResultTs = '';
    diff = null;
    diffError = '';
    diffLoadedFor = '';
    selected = {};
    alreadyOpen = {};
    autoTicked = new Set();
    waitingTick = new Set();
    nameDrafts = {};
    urlDrafts = {};
    urlCommitted = {};
    categoryDrafts = {};
    rowDrafts = {};
    editedRows = {};
    editingRow = null;
    listNotice = '';
    loading = true;
    loadError = '';
    stopped = false;
    if (pollTimer) {
      clearTimeout(pollTimer);
      pollTimer = null;
    }
    refresh();
  });

  /** Retry on the load error: read now, instead of waiting for the next poll. */
  async function retryLoad() {
    if (pollTimer) {
      clearTimeout(pollTimer);
      pollTimer = null;
    }
    if (!scan) loading = true;
    await refresh();
  }

  async function refresh() {
    // Capture scanId at the start of the call. By the time getScan
    // resolves, scanId may have changed (rapid navigation, rescan).
    // We compare on return and discard if it has — otherwise an
    // in-flight fetch for scan A would clobber the freshly-loaded
    // scan B's data + reschedule a poll against A.
    const inflightScanId = scanId;
    try {
      // Use the cursor on subsequent polls to fetch only new results.
      // First call (lastResultTs is "") returns the full set so the
      // page hydrates correctly on initial load and after navigation.
      let data = await getScan(inflightScanId, lastResultTs);
      if (inflightScanId !== scanId || stopped) {
        // Navigation happened (or onDestroy fired) while we were
        // awaiting — drop the response on the floor.
        return;
      }
      // The scan just finished: the whole list is read again and replaces the held one, so rows
      // removed meanwhile (or, for an old scan from before 3.2, replaced by the same service found
      // by its name on its home domain) are dropped; the delta can't say so.
      const full = lastResultTs === '' || isTerminal(data.scan);
      if (lastResultTs !== '' && isTerminal(data.scan)) {
        data = await getScan(inflightScanId, '');
        if (inflightScanId !== scanId || stopped) return;
      }
      scan = data.scan;
      // Merge delta into the existing array (by id, so duplicates from
      // a borderline timestamp collision are deduped). A full read
      // replaces the list (adoptFull).
      let carried: string[] = [];
      if (full) {
        carried = adoptFull(data.results, data.replaced);
      } else if (data.results.length > 0) {
        const seen = new Set(results.map((r) => r.id));
        for (const r of data.results) {
          if (!seen.has(r.id)) results.push(r);
        }
      }
      // Advance the cursor to the latest createdAt across the merged set.
      for (const r of results) {
        if (r.createdAt && r.createdAt > lastResultTs) lastResultTs = r.createdAt;
      }
      recentHosts = data.recentHosts ?? [];
      phase = data.phase ?? '';
      progressOf = data.progressOf ?? '';
      warnings = data.warnings ?? [];
      namesMissing = !!data.namesMissing;
      warningsNotKept = data.warningsNotKept ?? '';
      outOfTime = data.outOfTime ?? '';
      leftOutCount = data.leftOutCount ?? 0;
      leftOutError = data.leftOutError ?? '';
      // The groups come on a full read only: a delta read keeps the ones held.
      const notes = data.fileNotes ?? null;
      fileNotes = notes && !notes.groups && fileNotes?.groups && notes.summary ? { ...notes, groups: fileNotes.groups } : notes;
      fileNotesError = data.fileNotesError ?? '';

      hydrateDrafts();

      // Ticks and edits moved to a replacement row are saved on it.
      for (const id of carried) {
        const r = results.find((x) => x.id === id);
        if (r) void persistCurateState(r);
      }
      loadError = '';
      pollFailCount = 0;
      // If still running, schedule another poll. Short-poll every 1s
      // while running, matches what the plan committed to. The
      // scanId-equality recheck below is belt-and-braces against a
      // navigation that happens between the await and now.
      if (!stopped && scan && inflightScanId === scanId &&
          (scan.state === 'running' || scan.state === 'pending')) {
        pollTimer = setTimeout(refresh, 1000);
      }
    } catch (e) {
      if (inflightScanId !== scanId) return; // navigation already moved on
      // Don't freeze the progress UI on a single network blip. Keep
      // the last known scan + results visible, count the failure, and
      // retry with exponential backoff (1s, 2s, 4s, 8s, 15s cap)
      // instead of giving up. The user sees the previous progress bar
      // until a successful poll arrives.
      pollFailCount++;
      // Nothing shown yet: say so at once (never a blank page). While polling a scan already on show,
      // one blip is not mentioned; from the second, the scan stays on show, dimmed, under the error.
      if (!scan || pollFailCount > 1) loadError = errorReason(e);
      if (!stopped && scan && (scan.state === 'running' || scan.state === 'pending')) {
        const backoffMs = Math.min(15000, 1000 * Math.pow(2, pollFailCount - 1));
        pollTimer = setTimeout(refresh, backoffMs);
      }
    } finally {
      if (inflightScanId === scanId) loading = false;
    }
  }

  /** Fills each row's tick and drafts from the server, never over local edits. */
  function hydrateDrafts() {
    // Hydrate curate drafts from the server (don't overwrite local
    // edits the user already made — only fill blanks). New
    // high-confidence rows default to ticked; medium/low default to
    // unticked unless the server already says "selected". Already-
    // promoted rows stay unticked locally — their checkbox is locked
    // and they're excluded from any subsequent promote payload.
    for (const r of results) {
      if (selected[r.id] === undefined) {
        if (r.curateState === 'promoted') {
          selected[r.id] = false;
        } else if (r.curateState === 'selected') {
          selected[r.id] = true;
        } else if (r.curateState === 'pending' && r.confidence === 'high' && !dashboardsKnown) {
          selected[r.id] = false;
          waitingTick.add(r.id);
        } else if (r.curateState === 'pending' && r.confidence === 'high' && !isAlready(r)) {
          selected[r.id] = true;
          autoTicked.add(r.id);
        } else {
          selected[r.id] = false;
        }
      }
      if (nameDrafts[r.id] === undefined) {
        const ov = r.curateOverrides as Record<string, unknown> | undefined;
        nameDrafts[r.id] = (ov?.name as string) ?? r.suggestedName;
      }
      if (urlDrafts[r.id] === undefined) {
        const ov = r.curateOverrides as Record<string, unknown> | undefined;
        urlDrafts[r.id] = (ov?.url as string) ?? r.suggestedUrl;
        urlCommitted[r.id] = urlDrafts[r.id];
      }
      if (categoryDrafts[r.id] === undefined) {
        // A category that no longer exists shows as Other (the row's note says so); it is never re-saved until chosen.
        categoryDrafts[r.id] = r.categoryNote ? OTHER_CATEGORY : (r.category ?? OTHER_CATEGORY);
      }
      if (rowDrafts[r.id] === undefined) {
        const ov = r.curateOverrides as Record<string, unknown> | undefined;
        rowDrafts[r.id] = draftFromOverrides(ov);
        editedRows[r.id] = ov?.edited === true;
      }
  }
  }

  /**
   * Replaces the list with a full read: rows the scan removed leave the page with their ticks and
   * edits, which move to the row that replaced them (when there is one and it is untouched).
   * Returns the replacement rows that took a tick or edit (to save), and sets the notice when a
   * ticked row went.
   */
  function adoptFull(fresh: DiscoveryResult[], replaced: Record<string, DiscoveryReplacement> | undefined): string[] {
    const gone = vanishedRows(results, fresh, replaced);
    const carried: string[] = [];
    let ticked = 0;
    let moved = 0;
    let allKnown = true;
    for (const { row, by } of gone) {
      const wasTicked = !!selected[row.id];
      const wasEdited = !!editedRows[row.id];
      if (wasTicked) ticked++;
      if (wasTicked && !by) allKnown = false;
      // A name or address typed in the row's own inputs counts as a change too (as on the server).
      const typedName = nameDrafts[row.id] !== undefined && nameDrafts[row.id] !== row.suggestedName ? nameDrafts[row.id] : undefined;
      const typedUrl = urlDrafts[row.id] !== undefined && urlDrafts[row.id] !== row.suggestedUrl ? urlDrafts[row.id] : undefined;
      if (by && by.curateState !== 'promoted' && (wasTicked || wasEdited || typedName !== undefined || typedUrl !== undefined)) {
        if (wasTicked) {
          selected[by.id] = true;
          autoTicked.delete(by.id);
          moved++;
        }
        if (wasEdited && !editedRows[by.id]) {
          rowDrafts[by.id] = rowDrafts[row.id] ?? {};
          editedRows[by.id] = true;
        }
        // A typed name or address goes with it; otherwise the new row's own.
        if (typedName !== undefined) nameDrafts[by.id] = typedName;
        if (typedUrl !== undefined) urlDrafts[by.id] = urlCommitted[by.id] = typedUrl;
        carried.push(by.id);
      }
      delete selected[row.id];
      autoTicked.delete(row.id);
      delete nameDrafts[row.id];
      delete urlDrafts[row.id];
      delete urlCommitted[row.id];
      delete categoryDrafts[row.id];
      delete rowDrafts[row.id];
      delete editedRows[row.id];
      if (editingRow?.r.id === row.id) editingRow = null;
    }
    results = fresh;
    if (ticked > 0) listNotice = vanishedMessage(ticked, moved, allKnown);
    return carried;
  }

  /**
   * After a refusal: reads the whole list again. Returns how many held rows had vanished (and says
   * so, once); 0 when the refusal had another cause.
   */
  async function recheckRows(): Promise<number> {
    if (!scan) return 0;
    const id = scan.id;
    try {
      const data = await getScan(id, '');
      if (scan?.id !== id) return 0;
      const gone = vanishedRows(results, data.results, data.replaced);
      scan = data.scan;
      const carried = adoptFull(data.results, data.replaced);
      if (gone.length > 0 && !listNotice) listNotice = vanishedMessage(0, 0, gone.every((g) => g.by !== null), gone.length);
      hydrateDrafts();
      for (const cid of carried) {
        const r = results.find((x) => x.id === cid);
        if (r) await persistCurateState(r, true);
      }
      return gone.length;
    } catch {
      return 0; // the reload failed too: the caller says the original refusal
    }
  }

  function isTerminal(s: DiscoveryScan | null): boolean {
    if (!s) return false;
    return ['complete', 'cancelled', 'failed', 'promoted'].includes(s.state);
  }

  // Protocol-scheme URLs (postgres://, mongodb://, redis://, mysql://,
  // smb://, ssh://, etc.) aren't browser-clickable. They surface from
  // the TCP-port detector and the user is meant to copy-paste them into
  // a native client (pgAdmin, DBeaver, Finder, terminal). Render them
  // as a copy button instead of an open-in-new-tab link.
  function isCopyOnlyURL(url: string): boolean {
    if (!url) return false;
    const lower = url.toLowerCase();
    return !lower.startsWith('http://') && !lower.startsWith('https://');
  }


  // Rows where the bundled detectors didn't identify the service — the
  // bootstrap-detector affordance is most useful here, since the admin
  // can promote an unrecognized HTTP service to a recognized one with
  // a couple of clicks. Generic HTTP fallback rows are the canonical
  // case; we also surface it on name-on-domain rows of old scans (before
  // 3.2) that didn't match any specific detector (their matchedCore is "").
  function canBootstrapDetector(r: DiscoveryResult): boolean {
    if (r.detectorId === 'core/http-fallback' || r.detectorId === 'core/http-80' || r.detectorId === 'core/http-443') return true;
    if (r.detectorId === 'dns/forward') {
      const fp = r.rawFingerprint as Record<string, unknown> | undefined;
      const matched = (fp?.matchedCore as string) ?? '';
      return matched === '';
    }
    return false;
  }

  let bootstrapSeed = $state<DiscoveryDetector | null>(null);

  // Build a partial DiscoveryDetector to seed the modal from a curated
  // row. The modal accepts a DiscoveryDetector | null; passing one of
  // these makes the form open pre-populated with the result's data.
  // (id is empty so the modal treats it as creating new.)
  function seedFromResult(r: DiscoveryResult): DiscoveryDetector {
    const fp = (r.rawFingerprint ?? {}) as Record<string, unknown>;
    const server = typeof fp.server === 'string' ? fp.server : '';
    const headerKeys = server ? ['server'] : [];
    const faviconUrl = typeof fp.favicon_data_url === 'string' ? fp.favicon_data_url : '';
    return {
      id: '',
      name: r.suggestedName || `Service on ${r.host}`,
      icon: faviconUrl || '',
      category: r.categoryNote ? OTHER_CATEGORY : (r.category ?? OTHER_CATEGORY),
      description: '',
      ports: r.port ? [r.port] : [],
      paths: [],
      urlPath: '',
      bodyContains: [],
      titleContains: titleSignature(r),
      headerKeys,
      bodyPatterns: [],
      titlePatterns: [],
      headerPatterns: [],
      certNames: [],
      certPatterns: [],
      confidence: 'high',
      enabled: true,
      source: 'user',
    };
  }

  async function handleBootstrapSave(input: DiscoveryDetectorInput) {
    try {
      await createDetector(input);
      bootstrapSeed = null;
      toast.success(`Created "${input.name}". Re-scan to see it identified`);
    } catch (e) {
      toast.error(e instanceof Error ? e.message : "Couldn't create the detector");
    }
  }

  async function handleCancel() {
    if (!scan) return;
    try {
      const said = cancelToast(await cancelScan(scan.id), scanWord);
      toast[said.kind](said.text);
      await refresh();
    } catch (e) {
      toast.error(`Couldn't cancel the ${scanWord}: ${errorReason(e)}`);
    }
  }

  // "Edit & re-scan" — navigates to the New Scan form pre-filled with
  // this draft's targets, intensity, label and Your domain (and, for a scan from
  // before Task 110, its home domain, which the form uses as Your domain) so the
  // admin can tweak (e.g. add a !172.16.0.50 exclusion for that printer
  // that jams on probes) before kicking off a fresh scan. The current
  // draft is left in place; the admin can delete it after the new
  // scan is running if they want.
  function handleEditAndRescan() {
    if (!scan) return;
    const params = new URLSearchParams();
    params.set('targets', scan.cidr);
    if (scan.intensity) params.set('intensity', scan.intensity);
    if (scan.internalDomain) params.set('internalDomain', scan.internalDomain);
    if (scan.domainLinks) params.set('domain', scan.domainLinks);
    if (scan.label) params.set('label', scan.label);
    // Stop polling on the old scan before navigating away (same race
    // we fixed for handleRescan — the timer can interfere with goto).
    stopped = true;
    if (pollTimer) {
      clearTimeout(pollTimer);
      pollTimer = null;
    }
    goto(`/settings/discovery/new?${params.toString()}`);
  }

  async function handleRescan() {
    if (!scan || rescanning) return;
    rescanning = true;
    // The scan's own Your domain goes with it (Task 140). A scan from before Task 110 with a home domain
    // has that used as Your domain instead, and the toast says so.
    const oldHomeDomain = !scan.domainLinks && !!scan.internalDomain;
    const domain = scan.domainLinks || normaliseDomain(scan.internalDomain ?? '');
    // Safety net for the case where the underlying fetch hangs without
    // resolving (server restart mid-request, dropped connection that
    // never errors out): unstick the button after 15s with an explicit
    // error message rather than sitting on "Starting…" indefinitely.
    let resolved = false;
    const safety = setTimeout(() => {
      if (resolved) return;
      rescanning = false;
      toast.error(`The new scan didn't start in time. Click Re-scan again; ${IF_IT_KEEPS_HAPPENING}.`);
    }, 15_000);
    try {
      const fresh = await createScan({
        cidr: scan.cidr,
        intensity: scan.intensity,
        label: scan.label,
        domain,
      });
      resolved = true;
      clearTimeout(safety);
      // Stop the old-scan polling loop BEFORE navigating — otherwise
      // the 1s refresh timer can race with goto, kick off a fetch
      // mid-navigation, and leave the page stuck on "Starting…".
      stopped = true;
      if (pollTimer) {
        clearTimeout(pollTimer);
        pollTimer = null;
      }
      toast.success(oldHomeDomain ? `Started a new scan with the same settings. ${OLD_DOMAIN_NOTE}` : 'Started a new scan with the same settings');
      if (fresh.domainNotRemembered) toast.warning(fresh.domainNotRemembered);
      await goto(`/settings/discovery/${fresh.id}`);
      // Reset rescanning as a defensive fallback in case the page is
      // still mounted (goto resolved but the component didn't unmount).
      rescanning = false;
    } catch (e) {
      resolved = true;
      clearTimeout(safety);
      // A domain HOPS refuses (a home domain from an older HOPS): said, with where to change it.
      toast.error(
        e instanceof FieldError && e.field === 'domain'
          ? `Couldn't start the new scan: ${e.message} Click Edit & re-scan to change Your domain.`
          : `Couldn't start the new scan: ${errorReason(e)}`
      );
      rescanning = false;
    }
  }

  async function handleDelete() {
    if (!scan) return;
    const ok = await confirm(deleteScanQuestion(scan, fmtTime(scan.createdAt)));
    if (!ok) return;
    try {
      await deleteScan(scan.id);
      toast.success(`Deleted the ${scanWord}`);
      goto('/settings/discovery');
    } catch (e) {
      toast.error(`Couldn't delete the ${scanWord}: ${errorReason(e)}`);
    }
  }

  function toggleAll(state: boolean) {
    // Already-promoted rows are locked — bulk actions skip them so the
    // user can't accidentally untick the visual "this is on the dashboard"
    // marker or attempt to re-promote a row that already shipped.
    // They also act on the rows shown only; ticks on filtered-out rows stay as they are.
    // Rows already on your dashboards are never ticked by it: each is ticked by hand, if at all (unticking
    // all unticks them too).
    for (const r of visibleResults) {
      if (r.curateState === 'promoted') continue;
      if (state && isAlready(r)) continue;
      selected[r.id] = state;
      autoTicked.delete(r.id);
      waitingTick.delete(r.id);
    }
  }
  function selectAllHigh() {
    // A row already on your dashboards keeps its tick as it is: never ticked for you.
    for (const r of tickable) {
      selected[r.id] = r.confidence === 'high';
      autoTicked.delete(r.id);
    }
  }

  let promotedCount = $derived(
    results.reduce((n, r) => n + (r.curateState === 'promoted' ? 1 : 0), 0)
  );

  /** Saves the row's tick and tile fields; false (and said) when HOPS refused or couldn't be reached. */
  /** Why the last persistCurateState failed (null: it didn't). */
  let lastPersistError: unknown = null;
  /** Your domain's switch: the row's link becomes the other one (by name or by address), saved as a typed one is. */
  function useLink(r: DiscoveryResult, url: string) {
    urlDrafts[r.id] = url;
    void persistCurateState(r);
  }

  // A Tile address changed (typed, picked or switched) to one a tile has: the row's default tick goes,
  // as for any row already on your dashboards (Task 164). A tick given by hand stays.
  function dropDefaultTickIfTile(r: DiscoveryResult) {
    if (autoTicked.has(r.id) && isAlready(r)) selected[r.id] = false;
  }

  async function persistCurateState(r: DiscoveryResult, quiet = false): Promise<boolean> {
    lastPersistError = null;
    // Saving is committing: the mark follows the Tile address now held.
    if (urlDrafts[r.id] !== undefined) urlCommitted[r.id] = urlDrafts[r.id];
    // A default tick stays a default tick through other edits (a typed address, a name), so a later
    // commit to a tile's address can still drop it; only a tick given by hand is kept (the checkbox).
    dropDefaultTickIfTile(r);
    waitingTick.delete(r.id);
    if (!scan) return false;
    // Locked rows are read-only — the server rejects writes to them
    // anyway but skipping here avoids spurious error toasts on blur.
    if (r.curateState === 'promoted') return true;
    // The icon the row shows is sent too: it is the icon the tile gets.
    const overrides = rowOverrides(r, nameDrafts[r.id], urlDrafts[r.id], rowDrafts[r.id] ?? {}, !!editedRows[r.id]);
    const curateState = selected[r.id] ? 'selected' : 'pending';
    try {
      await updateScanResult(scan.id, r.id, { curateState, overrides });
      return true;
    } catch (e) {
      lastPersistError = e;
      if (quiet) return false;
      // The row is gone (the scan replaced it): the list is refreshed and that is said, once.
      if (e instanceof ResultsGoneError && (await recheckRows()) > 0) return false;
      toast.error(`The changes to "${nameDrafts[r.id] || r.suggestedName}" weren't saved: ${errorReason(e)}`);
      return false;
    }
  }

  /** Edit…'s Save: the dialog's values are the row's (shown, saved on the row, and what Add creates). */
  // Saved first; the row takes the values only when HOPS accepted them. A refusal (the server's
  // tile checks, in the dialog's words) shows in the dialog, which stays open.
  let rowEditError = $state('');
  let rowEditBusy = $state(false);
  async function finishRowEdit(r: DiscoveryResult, e: TileItem, extra: { size?: string }) {
    if (!scan || rowEditBusy) return;
    const out = draftFromEntry(e, extra, rowDrafts[r.id] ?? {});
    const overrides = rowOverrides(r, out.name, out.url, out.draft, true);
    rowEditError = '';
    rowEditBusy = true;
    try {
      await updateScanResult(scan.id, r.id, { curateState: selected[r.id] ? 'selected' : 'pending', overrides });
    } catch (err) {
      rowEditBusy = false;
      // The row is gone (the scan replaced it): the list is refreshed and that is said, once.
      if (err instanceof ResultsGoneError && (await recheckRows()) > 0) {
        editingRow = null;
        return;
      }
      rowEditError = err instanceof Error && err.message ? err.message : "HOPS couldn't save the row's settings. Try again.";
      return;
    }
    rowEditBusy = false;
    nameDrafts[r.id] = out.name;
    urlDrafts[r.id] = urlCommitted[r.id] = out.url;
    dropDefaultTickIfTile(r);
    autoTicked.delete(r.id);
    rowDrafts[r.id] = out.draft;
    editedRows[r.id] = true;
    editingRow = null;
  }

  // The category list, read afresh when the page opens. Until it is (or when it can't be: LoadError
  // above the table) each row shows its stored category, never a drop-down from an old copy.
  let catsReady = $state(false);
  async function loadCategories() {
    catsReady = !(await loadDiscoveryCategories());
  }

  async function persistCategory(r: DiscoveryResult) {
    if (!scan) return;
    if (r.curateState === 'promoted') return;
    const cat = categoryDrafts[r.id];
    if (!cat) return;
    try {
      await updateScanResult(scan.id, r.id, { category: cat });
      // Reflect the change in the local result so promote-preview
      // counts update without a refetch.
      results = results.map((x) => (x.id === r.id ? { ...x, category: cat, categoryNote: undefined } : x));
    } catch (e) {
      // The row is gone (the scan replaced it): the list is refreshed and that is said, once.
      if (e instanceof ResultsGoneError && (await recheckRows()) > 0) return;
      toast.error(`The category of "${nameDrafts[r.id] || r.suggestedName}" wasn't saved: ${errorReason(e)}`);
    }
  }

  // selectedCount excludes already-promoted rows so the "Promote N"
  // button reflects only what would actually be added on the next click.
  // Only rows shown by the current filter count; ticks on hidden rows are kept
  // but never promoted while hidden.
  let selectedCount = $derived(promotableRows(visibleResults, selected).length);
  let hiddenTicked = $derived(hiddenTickedCount(results, visibleResults, selected));

  // Categories that will become folders when the user presses Promote.
  // Preview shown in the modal so the admin sees the distribution
  // before committing.
  let categoriesInSelection = $derived.by(() => {
    // Named and iconned from the server's list, as the folders will be; a category that no longer
    // exists goes to Other (as the server files it).
    const counts = new Map<string, { label: string; icon: string; count: number }>();
    for (const r of promotableRows(visibleResults, selected)) {
      const c = categoryShown($discoveryCategories.list, categoryDrafts[r.id] ?? r.category);
      const cur = counts.get(c.slug);
      counts.set(c.slug, { label: c.name, icon: c.icon, count: (cur?.count ?? 0) + 1 });
    }
    return sortedCategories([...counts].map(([slug, v]) => ({ id: slug, name: v.label, ...v })), DISCOVERY_FIRST_CATEGORY_IDS)
      .map((c) => ({ slug: c.id, label: c.label, icon: c.icon, count: c.count }));
  });

  // A ticked row whose Tile address was emptied: said, and nothing is added (the server would otherwise
  // fall back to the row's first link, which may be a tile already). Task 164 follow-up.
  function noAddressRow(): DiscoveryResult | undefined {
    return promotableRows(visibleResults, selected).find((r) => urlDrafts[r.id] !== undefined && !urlDrafts[r.id].trim());
  }
  const noAddressText = (r: DiscoveryResult) =>
    `"${nameDrafts[r.id] || r.suggestedName || r.host}" has no Tile address. Type one, or untick it, then click Add again.`;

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
    const ids = rows.map((r) => r.id);
    // Push the latest overrides for selected rows so the server has them
    // before promoting. A row whose changes weren't saved stops the add (already said).
    for (const r of rows) {
      if (!(await persistCurateState(r, true))) {
        promoting = false;
        // Rows the scan replaced: the list is refreshed and that is said once (never a toast per row).
        if (lastPersistError instanceof ResultsGoneError && (await recheckRows()) > 0) {
          showPromote = false;
          return;
        }
        const why = errorReasonInline(lastPersistError);
        toast.error(`Nothing was added: the changes to "${nameDrafts[r.id] || r.suggestedName}" weren't saved (${why})`);
        return;
      }
    }
    try {
      const resp = await promoteScan(scan.id, target, ids);
      const dashName = target.newDashboard?.name ?? $dashboards.find((d) => d.id === target.dashboardId)?.name ?? '';
      const tiles = `${resp.promoted} tile${resp.promoted === 1 ? '' : 's'}`;
      toast.success(dashName ? `Added ${tiles} to "${dashName}"` : `Added ${tiles} to the dashboard`);
      if (resp.warning) showSaveWarning(resp.warning);
      // Take the committed document (a response without one marks the held
      // one stale and reloads it), so the pre-promote tiles never show as current.
      applySavedLayout(resp);
      // Take the user to where their new tiles now live.
      if (resp.dashboardPath) goto(dashboardHref(resp.dashboardPath));
      else goto('/settings/discovery');
    } catch (e) {
      promoting = false;
      // Being edited in another browser: already said, with Take over editing (editLease.ts).
      if (e instanceof EditLeaseError) return;
      // Only this refusal is about vanished rows; any other is shown as it is.
      if (e instanceof ResultsGoneError && (await recheckRows()) > 0) {
        showPromote = false;
        return;
      }
      toast.error(`Couldn't add the tiles: ${e instanceof Error && e.message ? e.message : NO_REASON}`);
    }
  }

  const fmtTime = (ts?: string) => formatDate(ts, 'dateTime', $dateStyle);
</script>

{#snippet resultsTable(rows: DiscoveryResult[], label: string)}
  <div class="table-scroll results-scroll"><table class="data-table results" aria-label={label}>
        <thead>
          <tr>
            <th class="check-col"></th>
            <th class="icon-col"></th>
            <th>Address</th>
            <th>Port</th>
            {#if diff?.comparable}<th>Since last {scanWord}</th>{/if}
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
          {@const isPromoted = r.curateState === 'promoted'}
          {@const shown = shownIcon(r)}
          {@const rowName = nameDrafts[r.id] || r.suggestedName || r.host}
          {@const addr = urlDrafts[r.id] || r.suggestedUrl}
          <tbody class="result row-group" class:selected={selected[r.id]} class:promoted={isPromoted} data-result-id={r.id}>
            <tr class="fields">
              <td>
                {#if isPromoted}
                  <Icon icon="mdi:check-circle-outline" width="20" class="promoted-icon" />
                {:else}
                  <input
                    type="checkbox"
                    bind:checked={selected[r.id]}
                    onchange={() => { autoTicked.delete(r.id); persistCurateState(r); }}
                  />
                {/if}
              </td>
              <!-- Exactly the icon the tile gets (the tile dialog's lookup rule, or the one chosen for the row). -->
              <td class="icon-cell" data-testid="row-icon" data-icon={shown.icon ?? ''} data-icon-url={shown.iconUrl ?? ''}>
                {#if shown.noIcon}
                  <span class="muted small" role="img" aria-label="No icon: the tile shows its name only" use:hoverCard={{ name: 'No icon: the tile shows its name only' }}>—</span>
                {:else if shown.iconUrl}
                  <img use:chosenIconOnError={shown.iconUrl} src={iconSrc(shown.iconUrl, $themeBackdrop)} alt="" class="row-icon" loading="lazy" decoding="async" />
                {:else if shown.icon}
                  <Icon icon={drawnIconName(shown.icon)} width="24" />
                {:else}
                  <span class="no-site-icon" role="img" aria-label={SITE_NO_ICON} use:hoverCard={{ name: SITE_NO_ICON }}><Icon icon="mdi:application-outline" width="24" class="muted-icon" /></span>
                {/if}
              </td>
              <td class:mono={!isFileRow(r)}>
                {#if isFileRow(r)}
                  <!-- From your file: the address in full, as the file wrote it, with its path. -->
                  <span class="file-address">{fileRowAddress(r)}</span>
                {:else if r.detectorId === 'dns/forward'}
                  <!-- Forward-enum hits live behind a reverse proxy:
                       the FQDN is the canonical "where", the resolved
                       IP is just the proxy door. Showing the IP as the
                       primary line implied the service ran there — it
                       doesn't. Swap the hierarchy so the row reads
                       correctly. -->
                  {r.hostname || r.host}
                  {#if r.hostname}<div class="muted small">via {r.host}</div>{/if}
                {:else}
                  {r.host}
                  {#if r.hostname}<div class="muted small">{r.hostname}</div>{/if}
                {/if}
                {#if r.gatewayNote}<div class="muted small" data-testid="gateway-note">{r.gatewayNote}</div>{/if}
                {#if behindNote(r)}<div class="muted small" data-testid="behind-note">{behindNote(r)}</div>{/if}
                {#if nameNoSiteNote(r)}<div class="muted small" data-testid="name-no-site-note">{nameNoSiteNote(r)}</div>{/if}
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
              <td class="mono">{r.port}</td>
              {#if diff?.comparable}
                {@const ds = diff.states[r.id]}
                <td data-testid="diff-state">
                  {#if ds === 'new'}<span class="badge badge--success">New</span>
                  {:else if ds === 'changed'}<span class="badge badge--warning" title="Was {diff.previous[r.id]?.suggestedName} in the last {scanWord}">Changed</span>
                  {:else}<span class="muted small">unchanged</span>{/if}
                </td>
              {/if}
              <td>
                {#if isPromoted}
                  <span class="badge badge--accent" title="This service is already a tile on one of your dashboards — it won't be added again.">Added</span>
                {:else}
                  <span class="badge badge--{r.confidence === 'high' ? 'success' : r.confidence === 'medium' ? 'warning' : 'neutral'}">{r.confidence.charAt(0).toUpperCase() + r.confidence.slice(1)}</span>
                {/if}
              </td>
              <td class="cat-cell">
                {#if isPromoted}
                  {@const catShown = categoryShown($discoveryCategories.list, r.category)}
                  <span class="cat-static">
                    <OneIcon icon={catShown.icon} size={14} />
                    {catShown.name}
                  </span>
                {:else if catsReady && !$discoveryCategories.error}
                  <CategorySelect
                    class="cat-select"
                    aria-label="Category of {nameDrafts[r.id] || r.suggestedName}"
                    categories={categoryOptions($discoveryCategories.list)}
                    firstIds={DISCOVERY_FIRST_CATEGORY_IDS}
                    bind:value={categoryDrafts[r.id]}
                    onchange={() => persistCategory(r)}
                  />
                {:else}
                  <span class="cat-static">{r.category ?? OTHER_CATEGORY}</span>
                {/if}
                {#if r.categoryNote}
                  <div class="muted small cat-note" data-testid="category-note">{isPromoted ? noteWithoutChoice(r.categoryNote) : r.categoryNote}</div>
                {/if}
              </td>
              <td>
                <input
                  class="inline-input"
                  type="text"
                  aria-label="Name of the tile for {r.host}:{r.port}"
                  bind:value={nameDrafts[r.id]}
                  onblur={() => persistCurateState(r)}
                  disabled={isPromoted}
                />
                {#if editedRows[r.id]}
                  <span class="badge badge--neutral edited-mark" data-testid="row-edited" title="Edited with Edit…: Add creates the tile with these settings">Edited</span>
                {/if}
              </td>
              <td>
                <InputWithIcon
                  class="inline-input mono"
                  ariaLabel={`Tile address for ${rowName}`}
                  bind:value={urlDrafts[r.id]}
                  onblur={() => persistCurateState(r)}
                  onenter={() => persistCurateState(r)}
                  disabled={isPromoted}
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
                {#if rowPaths(r).length > 0 && !isPromoted}
                  <!-- One row per site (Task 142): its other paths from the file, one click away (Your
                       domain's switch, below, does the same for the link by name). -->
                  {@const choices = [r.suggestedUrl, ...rowPaths(r)]}
                  {@const checkedPaths = rowPathsChecked(r)}
                  {@const unchecked = rowPaths(r).filter((c) => !checkedPaths.has(c)).length}
                  <!-- Never unverified as verified (fix round 1, I5): a path HOPS didn't check says so. -->
                  <div class="muted small path-choice" data-testid="path-choice">
                    <label>Other paths:
                      <select class="path-select" aria-label={`Path for ${rowName}`} value={choices.includes(addr) ? addr : ''}
                        onchange={(e) => { const v = (e.currentTarget as HTMLSelectElement).value; if (v) useLink(r, v); }}>
                        {#if !choices.includes(addr)}<option value="">(typed)</option>{/if}
                        {#each choices as c (c)}<option value={c}>{c === r.suggestedUrl || checkedPaths.has(c) ? c : `${c} (not checked)`}</option>{/each}
                      </select>
                    </label>
                    {#if unchecked > 0}
                      <div data-testid="paths-unchecked">HOPS stopped at the first path that answered, so the ones marked "not checked" weren't checked.</div>
                    {/if}
                  </div>
                {/if}
                {#if r.overridesUnreadable}
                  <!-- Task 161 (M3): never a quiet fall back to HOPS's suggestion. -->
                  <div class="muted small domain-note" data-testid="overrides-unreadable">{OVERRIDES_UNREADABLE}</div>
                {/if}
                {#if r.foundUnreadable}
                  <div class="muted small domain-note" data-testid="found-unreadable">{foundUnreadable(fromFile)}</div>
                {/if}
                {#if r.domainCheck}
                  <!-- Your domain (Task 138): what the scan found at the machine's link by name, and the other
                       link one click away (the address stays reachable). -->
                  {@const sw = isPromoted ? null : domainSwitch(r.domainCheck, addr)}
                  <div class="muted small domain-note" data-testid="domain-note">
                    {domainLine(r.domainCheck, addr)}
                    {#if sw}
                      <Button variant="secondary" size="small" ariaLabel={`${sw.label}, for ${rowName}`} onclick={() => useLink(r, sw.url)}>{sw.label}</Button>
                    {/if}
                  </div>
                {/if}
              </td>
            </tr>
            {#if !isPromoted}
            <tr class="actions-line">
              <td colspan={diff?.comparable ? 9 : 8}>
                {#if placesOf[r.id] && alreadyOpen[r.id]}
                  <!-- Each tile that uses this address, with the shared Locate (PlacesList, as the delete
                       question and HOPS helpers list places). -->
                  <div class="already-places" id={`already-${r.id}`} data-testid="already-places">
                    <PlacesList label={`Tiles that already use ${rowName}`} places={alreadyPlaces(placesOf[r.id])} />
                  </div>
                {/if}
                <!-- Create detector, then Edit…; left-aligned, wrapping. (Open and Copy sit inside the Tile address box.)
                     Names say which result each button belongs to. -->
                <div class="row-actions" role="group" aria-label={`Actions for ${rowName}`}>
                  {#if canBootstrapDetector(r) && !isPromoted}
                    <ActionButton
                      action="create"
                      small
                      label="Create detector"
                      ariaLabel={`Create detector from ${rowName}`}
                      onclick={() => (bootstrapSeed = seedFromResult(r))}
                      title="Create a detector from this — HOPS will identify this service in future scans"
                    />
                  {/if}
                  {#if !isPromoted}
                    <ActionButton action="edit" small class="edit-row" ariaLabel={`Edit ${rowName}`} onclick={() => editRow(r)}
                      title="Edit the tile this adds" />
                  {/if}
                </div>
              </td>
            </tr>
            {/if}
          </tbody>
    {/each}
  </table></div>
{/snippet}

<div class="page">
  <!-- Not in the sidebar: the way back to the Discovery list, at the top. -->
  <BackLink href="/settings/discovery" label="Discovery" />
  <header class="section-header">
    <div class="title-row">
      <div>
        <h2 class="section-title">{pageTitle}</h2>
        {#if scan}
          <div class="sub">
            {#if fromFile}
              <!-- Its label is "From your file" too: said once. -->
              From your file · {fmtTime(scan.createdAt)}
              {#if scan.label && scan.label !== 'From your file'}· {scan.label}{/if}
            {:else}
              <span class="mono">{scan.cidr}</span> · {SCAN_KIND[scan.intensity] ?? scan.intensity} · {fmtTime(scan.createdAt)}
              {#if scan.label}· {scan.label}{/if}
            {/if}
            {#if scan.internalDomain}· home domain {scan.internalDomain}{/if}
            {#if scan.domainLinks}· Your domain: {scan.domainLinks}{/if}
          </div>
        {/if}
      </div>
    </div>
    {#if scan}
      <div class="section-actions">
        <!-- Delete first: the destructive action sits at the left, as in every dialog. Off while the
             job runs, with why (Task 119: HOPS won't delete it until it has finished). -->
        <ActionButton action="delete" onclick={handleDelete} disabled={!!whyNoDelete} title={whyNoDelete || undefined}
          aria-describedby={whyNoDelete ? 'delete-why' : undefined} />
        {#if whyNoDelete}<span class="sr-only" id="delete-why">{whyNoDelete}</span>{/if}
        {#if scan.state === 'running' || scan.state === 'pending'}
          <!-- THE Cancel (ActionButton, as the Discovery list's row), with the job named (fix round 1, M7). -->
          <ActionButton action="cancel" label={fromFile ? 'Cancel check' : 'Cancel scan'} onclick={handleCancel} />
        {:else if fromFile}
          <!-- Only this file (Task 142): to check again, give HOPS the file again. -->
          <Button variant="secondary" icon="mdi:file-search-outline" data-testid="check-a-file" onclick={() => goto('/settings/discovery/file')}>Check a file</Button>
        {:else}
          <Button variant="secondary" icon="mdi:radar" onclick={handleRescan} disabled={rescanning}>
            {rescanning ? 'Starting…' : 'Re-scan'}
          </Button>
          <Button variant="secondary" icon="mdi:pencil-box-outline" onclick={handleEditAndRescan}>
            Edit & re-scan
          </Button>
        {/if}
      </div>
    {/if}
  </header>
  <p class="lede">
    {#if fromFile}What this check found. Tick the sites you want, then add them to a dashboard as tiles.
    {:else}What this scan found. Tick the devices and services you want, then add them to a dashboard as tiles.{/if}
  </p>

  {#if loading && !scan}
    <p class="muted">Loading…</p>
  {:else if loadError && !scan}
    <LoadError what="these results" error={loadError} onretry={retryLoad} />
  {:else if scan}

    {#if loadError}
      <LoadError
        what={`this ${scanWord}`}
        error={loadError}
        stale
        staleNote="What is shown below was loaded earlier and may be out of date."
        note={scan.state === 'running' || scan.state === 'pending' ? 'HOPS keeps trying by itself (reconnecting…).' : undefined}
        onretry={retryLoad}
      />
    {/if}
    <div class:stale-data={!!loadError}>

    {#if scan.state === 'running' || scan.state === 'pending'}
      <!-- One ProgressBar (rulebook 52): its words hold the count and the phase, read out as they change. -->
      <div class="progress" data-testid="scan-progress">
        <ProgressBar value={scan.progressDone} max={scan.progressTotal} label={fromFile ? 'Progress of the check' : 'Addresses scanned'}
          text={progressText(scan, phase, progressOf)} />
        {#if recentHosts.length > 0}
          <p class="recent muted small">Now: <span class="mono">{recentHosts.slice(0, 5).join(', ')}</span></p>
        {/if}
      </div>
    {:else if scan.state === 'failed'}
      <div class="alert-error scan-error" role="alert">Couldn't finish the {scanWord}{scan.errorMessage ? `: ${scan.errorMessage.replace(/\.$/, '')}` : ''}.</div>
    {/if}

    {#if warnings.length > 0 || outOfTime || fileWarnings.length > 0 || warningsLost}
      <div class="status-banner boxed lines warnings" role="alert">
        <Icon icon="mdi:alert-outline" width="20" />
        <div>
          <!-- THE group heading over its list (app.css .line-group; tenet 12): the same element and look as the notices'
               list and the Import dialog's groups, inside the banner's text as theirs are (round 9 of the 3.6c list
               fixes, item 4). -->
          <div class="line-group">
            <strong class="line-group-heading">{warningsHeading(scan.state, scanWord)}</strong>
            <ul>
              {#each warnings as w}<li>{w}</li>{/each}
              {#each fileWarnings as w}<li>{w}</li>{/each}
              {#if warningsLost}
                <!-- Task 161 follow-up (N10): a warning that couldn't be saved is a real failure: the warnings box. -->
                <li data-testid="warnings-lost">{warningsLost}</li>
              {/if}
              {#if outOfTime}
                <li data-testid="out-of-time-warning">
                  {outOfTime} See what HOPS couldn't finish in
                  <a href={`/settings/discovery/diagnostics?scan=${encodeURIComponent(scan.id)}#out-of-time`}>Discovery › Diagnostics</a>.
                </li>
              {/if}
            </ul>
          </div>
        </div>
      </div>
    {/if}

    {#if fileNotesError}
      <LoadError what="how many addresses this check found and skipped" error={fileNotesError} whole onretry={retryLoad} />
    {/if}
    {#if fromFile && fileSummary}
      <!-- Where every address of the file went (Task 142): groups that add up to the number found. -->
      <FileCheckGroups notes={fileNotes} rows={fileRows} alreadyRows={fileRowsAlready} {dashboardsKnown} />
    {/if}

    {#if warningsNotKept === 'older'}
      <!-- Task 161 fix round (I4): provenance, not a problem the scan had: the information note's look. -->
      <p class="status-banner boxed tone-info info-note" role="status" data-testid="warnings-not-kept">
        <Icon icon="mdi:information-outline" width="20" />
        <span>{warningsNotKeptText(warningsNotKept, scan)}</span>
      </p>
    {/if}

    {#if domainNote}
      <!-- Your domain (Task 138): the counts of what each named machine's link gave, the file note's look. -->
      <p class="status-banner boxed tone-info domain-summary" role="status" data-testid="domain-summary">
        <Icon icon="mdi:information-outline" width="20" />
        <span>{domainNote}</span>
      </p>
    {/if}

    {#if leftOutError}
      <LoadError what="the count of answers that weren't web pages" error={leftOutError} whole onretry={retryLoad} />
    {:else if leftOutCount > 0}
      <p class="status-banner boxed tone-info left-out-note" role="status" data-testid="left-out-note">
        <Icon icon="mdi:information-outline" width="20" />
        <span>
          {formatCount(leftOutCount)} other answer{leftOutCount === 1 ? " wasn't a web page, so it isn't" : "s weren't web pages, so they aren't"} listed.
          See {leftOutCount === 1 ? 'it' : 'them'} in <a href={`/settings/discovery/diagnostics?scan=${encodeURIComponent(scan.id)}#not-listed`}>Discovery › Diagnostics</a>.
        </span>
      </p>
    {/if}

    {#if finished && !fromFile}
      {#if diffError}
        <div class="alert-error diff-error" role="alert" data-testid="diff-error">
          Couldn't compare with the previous {scanWord}: {diffError.replace(/\.\s*$/, '')}. The list below is everything this {scanWord} found, not just what is new.
        </div>
      {:else if diff}
        <div class="diff-bar" data-testid="diff-bar">
          {#if diff.comparable && diff.baseline}
            <div class="diff-summary" data-testid="diff-summary">
              <strong>{formatCount(diff.counts.new)} new, {formatCount(diff.counts.gone)} gone</strong>{#if diff.counts.changed > 0}, {formatCount(diff.counts.changed)} changed{/if}
              since {scanOf(diff.baseline.createdAt)}{#if diff.baseline.label && !fromFile}{' '}({diff.baseline.label}){/if}
            </div>
            <div class="diff-filter filter-toggles" role="group" aria-label="Show">
              <button type="button" aria-pressed={diffFilter === 'new'} onclick={() => (diffFilter = 'new')}>New or changed <span class="count" aria-label={`${formatCount(diff.counts.new + diff.counts.changed)} in all`}>{formatCount(diff.counts.new + diff.counts.changed)}</span></button>
              <button type="button" aria-pressed={diffFilter === 'all'} onclick={() => (diffFilter = 'all')}>All <span class="count" aria-label={`${formatCount(results.length)} in all`}>{formatCount(results.length)}</span></button>
              <button type="button" aria-pressed={diffFilter === 'gone'} onclick={() => (diffFilter = 'gone')}>Gone <span class="count" aria-label={`${formatCount(diff.counts.gone)} in all`}>{formatCount(diff.counts.gone)}</span></button>
            </div>

          {:else}
            <div class="diff-summary" data-testid="diff-summary">{fromFile ? 'First check of the addresses from your file' : 'First scan of this range'} — nothing to compare.</div>
          {/if}
          {#each diff.ignored as ig (ig.id)}
            <div class="muted small" data-testid="diff-ignored">
              Not compared with {scanOf(ig.createdAt)}{fromFile ? '' : ' of this range'} — it {ig.state === 'failed' ? 'failed' : 'was cancelled'}, so its list is incomplete.
            </div>
          {/each}
        </div>
      {/if}
    {/if}

    {#if diff?.comparable && diffFilter === 'gone'}
      {#if diff.gone.length === 0}
        <EmptyState text={`Nothing has disappeared since ${scanOf(diff.baseline?.createdAt)}.`} clear={{ label: 'Clear filters', onclick: () => (diffFilter = 'all') }} data-testid="gone-empty" />
      {:else}
        <div class="table-scroll"><table class="data-table results gone-table" data-testid="gone-table">
          <thead><tr><th>Address</th><th>Port</th><th>Name</th><th>Tile address</th><th></th></tr></thead>
          <tbody>
            {#each diff.gone as g (g.host + ':' + g.port + ':' + g.detectorId + ':' + (g.address ?? ''))}
              <tr class="gone-row">
                <td class="mono">{#if g.address}<span class="file-address">{g.address}</span>{:else}{g.host}{/if}{#if g.hostname && !g.address}<div class="muted small">{g.hostname}</div>{/if}</td>
                <td class="mono">{g.port}</td>
                <td>{g.suggestedName}</td>
                <td class="mono small">{g.suggestedUrl}</td>
                <td>
                  {#if g.wasPromoted}
                    <span class="badge badge--danger" title="This is a tile on one of your dashboards, and it didn't answer this {scanWord}. Check it in Settings › Dashboards › Dead links.">Tile's service gone</span>
                  {:else}
                    <span class="badge badge--neutral">Gone</span>
                  {/if}
                </td>
              </tr>
            {/each}
          </tbody>
        </table></div>
      {/if}
    {:else if results.length === 0}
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
            {#if fileSummary}
              No address from your file became a site to add. The groups above say where each one went, and why.
            {:else}
              The check finished with no sites to add, and HOPS can't say why: the note above says what went wrong.
            {/if}
          {:else}
            The scan finished and found nothing at {scan.cidr}. Check the addresses, or scan again with Light or Thorough (Edit &amp; re-scan).
          {/if}
        </EmptyState>
      {:else if scan.state === 'failed'}
        <!-- Task 161 (L3): a failed job with no rows says it stopped, under the red banner above. -->
        <EmptyState icon="mdi:alert-circle-outline" data-testid="failed-empty" text={`The ${fromFile ? 'check' : 'scan'} stopped before it found anything.`} />
      {:else}
        <EmptyState text="No results yet." />
      {/if}
    {:else}
      <SearchField bind:value={resultQuery} bind:input={resultSearchBox} placeholder="Name, address or category…"
        found={visibleResults.length} total={results.length} narrowed={diffFilter !== 'all'} />
      {#if visibleResults.length === 0 && resultQuery.trim()}
        <EmptyState text={nothingMatches(resultQuery)} clear={{ label: clearLabel(), onclick: () => (resultQuery = ''), focus: () => resultSearchBox }} />
      {:else if visibleResults.length === 0}
        <EmptyState text={`Nothing new since ${scanOf(diff?.baseline?.createdAt)}.`} clear={{ label: 'Clear filters', onclick: () => (diffFilter = 'all') }} data-testid="nothing-new" />
      {/if}
      {#if listNotice}
        <div class="list-notice" role="alert" data-testid="list-notice">
          <span>{listNotice}</span>
          <PanelClose onclick={() => (listNotice = '')} />
        </div>
      {/if}
      <div class="curate-toolbar">
        <div class="bulk">
          <TickAll checked={allShownTicked} some={someShownTicked} filtered={resultsFiltered} disabled={tickable.length === 0} onchange={toggleAll} />
          <Button variant="secondary" size="small" onclick={selectAllHigh}>Tick all likely matches</Button>
        </div>
        <!-- Any scan, any narrowing (the search, or What's new): ticked rows it hides are said, never quiet. -->
        {#if hiddenTicked > 0}
          <p class="hint hidden-ticked" role="status" data-testid="hidden-ticked">{hiddenTickedMessage(hiddenTicked)} <Button variant="secondary" size="small" onclick={() => { diffFilter = 'all'; resultQuery = ''; }}>Show all</Button></p>
        {/if}
        <div class="bulk">
          {#if promotedCount > 0}
            <span class="muted">{formatCount(promotedCount)} already added ·</span>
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
    onSave={(e, extra) => finishRowEdit(r, e, extra)}
    onCancel={() => (editingRow = null)}
    saveError={rowEditError}
  />
{/if}

{#if bootstrapSeed}
  <DetectorEditModal
    detector={bootstrapSeed}
    onSave={handleBootstrapSave}
    onCancel={() => (bootstrapSeed = null)}
  />
{/if}

<style>
  /* Width, title and header-action layout come from the settings shell. */
  .page { color: var(--text-primary); }
  .sub { color: var(--text-secondary); font-size: var(--font-small); margin-top: 0.2rem; }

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
  .domain-summary, .info-note { margin: 0 0 1rem; }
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
  .icon-cell { padding: 0.4rem 0.5rem; vertical-align: middle; }
  .icon-cell .row-icon {
    width: 28px;
    height: 28px;
    object-fit: contain;
    display: block;
  }
  .icon-cell :global(.muted-icon) { color: var(--text-secondary); opacity: 0.6; }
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
  .diff-bar { display: flex; flex-wrap: wrap; gap: 8px 16px; align-items: center; margin: 0 0 12px; }
  .diff-summary { color: var(--text-primary); }
  .diff-error { margin-bottom: 12px; }
  table.results tbody.result.promoted { background: color-mix(in srgb, var(--color-accent-violet) 4%, transparent); }
  table.results tbody.result.promoted td { color: var(--text-secondary); }
  table.results tbody.result.promoted :global(.promoted-icon) { color: var(--color-success-text); }
  table.results tbody.result.promoted .inline-input:disabled {
    color: var(--text-secondary);
    cursor: not-allowed;
  }

</style>
