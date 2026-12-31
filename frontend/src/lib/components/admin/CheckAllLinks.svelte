<script lang="ts">
  import { dateStyle, hopsNow } from '#lib/utils/dateTime.ts';
  import { named } from '#lib/utils/untitled.ts';
  import ProgressBar from '#lib/components/shared/ProgressBar.svelte';
  import SearchField from '#lib/components/shared/SearchField.svelte';
  import { errorReason, errorReasonInline, errorReasonShort, notSaved, NO_REASON, NO_REASON_SHORT } from '#lib/utils/errors.ts';
  // Settings › Dashboards › Dead links › "Check all links now": a one-off probe of every link
  // tile's address, whatever its status-check settings at any level, run by the server with the
  // status checker's own probe and rules (timeout, tile rules; ssh:// by connecting to its port).
  // Only addresses HOPS never contacts (a fixed safety rule) are left out, as "blocked". It runs while this page asks for
  // its progress: Cancel stops it, and leaving the page stops it too. The server keeps the latest
  // check's results (until a new check or a restart), so coming back shows them with when they are
  // from, compared with the dashboards now (deleted, moved, another address). They are not failure
  // history. "Watch these" turns the ticked tiles' own status check On through the normal dashboard
  // save, so they then feed the dead links history; "Delete" ("Delete 3 tiles", the ticked row's words)
  // deletes them (one confirmation, which says how many the filters hide).
  // Each row has the reports' row actions (ReportRowActions: Locate, Edit…, Open address, Delete):
  // a deleted row goes, an edited one shows its new name, and a changed address says to check again.
  // The list can be filtered and sorted; the
  // filters are this browser's convenience (localStorage), and work without it.
  import { onDestroy, onMount, untrack } from 'svelte';
  import LoadError from '#lib/components/shared/LoadError.svelte';
  import EmptyState from '#lib/components/shared/EmptyState.svelte';
  import ActionButton from '#lib/components/shared/ActionButton.svelte';
  import Button from '#lib/components/shared/Button.svelte';
  import TickAll from '#lib/components/shared/TickAll.svelte';
  import { get } from 'svelte/store';
  import {
    startLinkCheck, getLinkCheck, getLastLinkCheck, cancelLinkCheck, saveDashboard, ConflictError,
    type LinkCheck, type LinkCheckFailure
  } from '#lib/utils/api.ts';
  import { config, applySavedLayout, showSaveWarning, loadConfig, findLayoutDashboard, ensureFullConfig } from '#lib/stores/config.ts';
  import { dashboardsBeingEdited, beingEditedMessage } from '#lib/stores/editSession.ts';
  import {
    summaryText, notCheckedText, watchTiles, watchable, provenanceText, reasonGroup, REASON_GROUPS, RESULT_SORTS,
    DEFAULT_VIEW, viewFrom, validView, filtering, filterRows, sortRows, dashboardOptions, tabOptions, folderOptions,
    reasonOptions, hiddenTickedText, type ResultView
  } from '#lib/utils/linkCheck.ts';
  import { countWords as count, formatCount } from '#lib/utils/formatCount.ts';
  import { toast } from '#lib/stores/toast.ts';
  import { tileSetting } from '#lib/editor/statusChecks.ts';
  import { deleteReportTiles, whereIsTile, reportPath } from '#lib/editor/reportActions.ts';
  import type { RowChange } from './ReportRowActions.svelte';
  import ReportRow from '#lib/components/shared/ReportRow.svelte';
  import { insideRefusedRow, insideRefusedText, insideSummaryText, insideUnknownRow, insideUnknownText } from '#lib/utils/frameCheck.ts';

  let { onwatched }: { onwatched?: () => void } = $props();

  /** How often the page asks for progress. The server stops a check nobody asks about. */
  const POLL_MS = 1000;
  /** Failed progress requests in a row before the page gives up and says so. */
  const MAX_POLL_FAILURES = 3;

  let check = $state<LinkCheck | null>(null);
  let startError = $state('');
  let starting = $state(false);
  let pollError = $state(''); // shown in brackets
  let pollFailures = $state(0);
  let lostContact = $state(false);
  let cancelling = $state(false);
  let timer: ReturnType<typeof setTimeout> | null = null;
  let destroyed = false;
  // Bumped by Cancel and Start: a progress answer from before is dropped, so an in-flight poll can't
  // bring back "running" after Cancel.
  let gen = 0;
  let polling = false;
  /**
   * This page started the check `check` holds. Only then does leaving the page cancel it: a running
   * check adopted on arrival (started in another tab or device) is left alone; once nothing asks for
   * its progress the server stops it on its own.
   */
  let startedHere = false;

  const running = $derived(check?.state === 'running' && !lostContact);
  const notChecked = $derived(check ? notCheckedText(check) : '');

  /** Why, for a message in which more words follow in the same breath (it is shown in brackets). */
  const whyInBrackets = (e: unknown) => errorReasonShort(errorReason(e, NO_REASON_SHORT));

  function stopPolling() {
    if (timer) clearTimeout(timer);
    timer = null;
  }

  function schedule() {
    stopPolling();
    if (destroyed) return;
    timer = setTimeout(poll, POLL_MS);
  }

  async function poll() {
    const c = check;
    if (!c || c.state !== 'running' || destroyed || polling || cancelling) return;
    const mine = gen;
    polling = true;
    try {
      const next = await getLinkCheck(c.id);
      if (destroyed || mine !== gen || check?.id !== c.id) return;
      check = next;
      if (next.state !== 'running') now = new Date(hopsNow());
      pollFailures = 0;
      pollError = '';
    } catch (e) {
      if (destroyed || mine !== gen || check?.id !== c.id) return;
      pollFailures += 1;
      pollError = whyInBrackets(e);
      if (pollFailures >= MAX_POLL_FAILURES) {
        lostContact = true;
        return;
      }
    } finally {
      polling = false;
    }
    if (mine === gen && check?.state === 'running') schedule();
  }

  // A background tab's timers are slowed or frozen by the browser; coming back asks at once, so the
  // progress is current and the server hears from the page again.
  function onVisible() {
    if (document.visibilityState === 'visible' && check?.state === 'running' && !lostContact) {
      stopPolling();
      void poll();
    }
  }
  // ---- the last check: the server keeps it until a new check replaces it or HOPS restarts.
  /** 'loading' until known; 'none': no check since HOPS started; 'failed': couldn't ask (said, with Retry). */
  let lastState = $state<'loading' | 'loaded' | 'none' | 'failed'>('loading');
  let lastError = $state('');
  /** The clock the "12 minutes ago" is measured against, moved on every 30 s. */
  let now = $state(new Date(hopsNow()));
  async function loadLast() {
    const mine = gen;
    lastState = 'loading';
    lastError = '';
    try {
      const last = await getLastLinkCheck();
      if (destroyed || mine !== gen || check) return; // a check started meanwhile wins
      now = new Date(hopsNow());
      if (!last) {
        lastState = 'none';
        return;
      }
      check = last;
      startedHere = false;
      lastState = 'loaded';
      if (last.state === 'running') schedule();
    } catch (e) {
      if (destroyed || mine !== gen || check) return;
      lastState = 'failed';
      lastError = errorReason(e);
    }
  }

  onMount(() => {
    document.addEventListener('visibilitychange', onVisible);
    void loadLast();
    const clock = setInterval(() => (now = new Date(hopsNow())), 30000);
    return () => {
      document.removeEventListener('visibilitychange', onVisible);
      clearInterval(clock);
    };
  });

  async function start() {
    if (starting || running) return;
    starting = true;
    startError = '';
    watchMsg = '';
    watchError = '';
    deleteMsg = '';
    deleteError = '';
    gen++;
    stopPolling();
    try {
      // Until HOPS has started one, the last results (and their ticks) stay as they are.
      check = await startLinkCheck();
      startedHere = true;
      pollError = '';
      pollFailures = 0;
      lostContact = false;
      ticked = {};
      now = new Date(hopsNow());
      if (check.state === 'running') schedule();
    } catch (e) {
      startError = errorReasonInline(e);
    } finally {
      starting = false;
    }
  }

  async function cancel() {
    const c = check;
    if (!c || cancelling) return;
    gen++;
    cancelling = true;
    stopPolling();
    try {
      check = await cancelLinkCheck(c.id);
      now = new Date(hopsNow());
    } catch (e) {
      pollError = whyInBrackets(e);
      toast.error(`Couldn't cancel the check: ${errorReasonInline(e)}.`);
    } finally {
      cancelling = false;
    }
    if (check?.state === 'running') schedule();
  }

  onDestroy(() => {
    destroyed = true;
    stopPolling();
    // Leaving the page stops the check now. Should this request fail, the server stops it anyway
    // once nothing asks for its progress.
    const c = check;
    if (c?.state === 'running' && startedHere) void Promise.resolve().then(() => cancelLinkCheck(c.id)).catch(() => undefined); // nsf: allow Should this fail, the server stops the check once nothing asks for its progress.
  });

  // ---- the list's filters and sort: this browser's convenience, remembered when it can be.
  const VIEW_KEY = 'hops.checkAllLinks.view';
  function readView(): ResultView {
    try {
      const raw = localStorage.getItem(VIEW_KEY);
      return raw ? viewFrom(JSON.parse(raw)) : { ...DEFAULT_VIEW };
    } catch {
      return { ...DEFAULT_VIEW };
    }
  }
  let view = $state<ResultView>(readView());
  $effect(() => {
    const v = JSON.stringify(view);
    try {
      localStorage.setItem(VIEW_KEY, v);
    } catch {
      // nsf: allow With no storage (a private window, or blocked), the filters still work but aren't remembered.
    }
  });
  const rows = $derived(check?.failed ?? []);
  // A remembered dashboard, tab or folder no row is in any more is dropped, never left hiding every row.
  const settledRows = $derived(check && check.state !== 'running' ? rows : null);
  $effect(() => {
    const r = settledRows;
    if (!r) return;
    untrack(() => {
      const ok = validView(view, r);
      if (ok.dashboard !== view.dashboard || ok.tab !== view.tab || ok.folder !== view.folder) view = ok;
    });
  });
  const shown = $derived(sortRows(filterRows(rows, view), view.sort));
  const dashOpts = $derived(dashboardOptions(rows));
  const tabOpts = $derived(view.dashboard ? tabOptions(rows, view.dashboard) : []);
  const folderOpts = $derived(view.tab ? folderOptions(rows, view.dashboard, view.tab) : []);
  const reasonOpts = $derived(reasonOptions(rows));
  const setView = (patch: Partial<ResultView>) => (view = { ...view, ...patch });
  const clearFilters = () => (view = { ...DEFAULT_VIEW, sort: view.sort });
  let searchBox = $state<HTMLInputElement>();
  const provenance = $derived(check && !running ? provenanceText(check, now, $dateStyle) : '');

  // ---- results: tick tiles, then Watch these
  let ticked = $state<Record<string, boolean>>({});
  let watching = $state(false);
  let watchMsg = $state('');
  let watchError = $state('');
  // A tile whose status checks a Disabled level stops can't be watched from here: turning its own
  // check On would change nothing visible, so it has no tickbox and says why instead. Nor can a tile
  // deleted since the check.
  const tickable = $derived(rows.filter(watchable));
  const tickedRows = $derived(tickable.filter((f) => ticked[f.id]));
  const shownTickable = $derived(shown.filter(watchable));
  const allTicked = $derived(shownTickable.length > 0 && shownTickable.every((f) => ticked[f.id]));
  const hiddenTicked = $derived.by(() => {
    const ids = new Set(shown.map((f) => f.id));
    return tickedRows.filter((f) => !ids.has(f.id)).length;
  });

  /** Tick all ticks (or unticks) only the rows shown; ticked rows the filters hide stay ticked. */
  function tickAll(on: boolean) {
    const next = { ...ticked };
    for (const f of shownTickable) {
      if (on) next[f.id] = true;
      else delete next[f.id];
    }
    ticked = next;
  }

  /** Why a deleted row's Locate, Edit… and Delete do nothing. */
  const goneWhy = (f: LinkCheckFailure) =>
    f.gone ? `"${named(f.name)}" was deleted after this check ran, so there is nothing to locate, edit or delete.` : '';

  /** Drop rows (deleted from here): from the results and the ticks. */
  function dropRows(ids: Iterable<string>) {
    const gone = new Set(ids);
    if (!check || gone.size === 0) return;
    const keep = (l: LinkCheckFailure[]) => l.filter((f) => !gone.has(f.id));
    check = {
      ...check,
      failed: keep(check.failed),
      insideHops: { ...check.insideHops, refused: keep(check.insideHops.refused), unknown: keep(check.insideHops.unknown) }
    };
    const next = { ...ticked };
    for (const id of gone) delete next[id];
    ticked = next;
  }

  /**
   * The rows compared with the dashboards as they are now (after a conflict, or a tile found gone): a
   * tile deleted since is marked Deleted, one moved says where it is now, a changed address says to
   * check again. The check's own results (what didn't answer) stay as they were.
   */
  function syncWithDashboards() {
    if (!check) return;
    const sameList = (a: string[], b: string[]) => a.length === b.length && a.every((x, i) => x === b[i]);
    const gone: string[] = [];
    const follow = (f: LinkCheckFailure): LinkCheckFailure => {
      if (f.gone) return f;
      const p = whereIsTile(f.id);
      if (!p) {
        gone.push(f.id);
        return { ...f, gone: true };
      }
      const moved = p.dashboard.id !== f.dashboardId || p.tabId !== f.tabId || !sameList(p.folderIds, f.folderIds);
      const url = p.tile.link?.url ?? '';
      return {
        ...f, name: p.tile.name ?? f.name, dashboardId: p.dashboard.id, dashboardName: p.dashboard.name,
        dashboardPath: p.dashboard.path, tabId: p.tabId, folderIds: p.folderIds, path: p.path,
        moved: f.moved || moved, nowUrl: url !== f.url ? url : undefined
      };
    };
    const followInside = (f: LinkCheckFailure): LinkCheckFailure => {
      const n = follow(f);
      return n.gone ? n : { ...n, notInside: whereIsTile(f.id)?.tile.link?.openMode !== 'iframe' };
    };
    const inside = check.insideHops;
    check = {
      ...check,
      failed: check.failed.map(follow),
      insideHops: { ...inside, refused: inside.refused.map(followInside), unknown: inside.unknown.map(followInside) }
    };
    if (gone.some((id) => ticked[id])) {
      const next = { ...ticked };
      for (const id of gone) delete next[id];
      ticked = next;
    }
  }

  /** A row's Edit… or Delete (or a tile found gone, or a conflict): the row follows, without checking again. */
  function rowChanged(c: RowChange) {
    if (!check) return;
    if (c.kind === 'deleted') return dropRows([c.id]);
    if (c.kind === 'gone' || c.kind === 'conflict') return syncWithDashboards();
    const after = c.after;
    // An Inside HOPS row follows the edit too: another address isn't tested yet; another way of opening is said.
    const editedInside = (f: LinkCheckFailure): LinkCheckFailure => {
      if (f.id !== c.id) return f;
      const url = after.link?.url ?? '';
      return { ...f, name: after.name ?? f.name, nowUrl: url !== f.url ? url : undefined, notInside: after.link?.openMode !== 'iframe' };
    };
    const i = check.insideHops;
    check = { ...check, insideHops: { ...i, refused: i.refused.map(editedInside), unknown: i.unknown.map(editedInside) } };
    check = {
      ...check,
      failed: check.failed.map((f) => {
        if (f.id !== c.id) return f;
        const url = c.after.link?.url ?? '';
        // A changed address hasn't been tested: the row says so ("Check again to test it").
        const nowUrl = url !== f.url ? url : undefined;
        const watched = !f.stoppedBy && tileSetting(c.after) === 'on';
        return { ...f, name: c.after.name ?? f.name, nowUrl, watched };
      })
    };
    if (ticked[c.id] && check.failed.some((f) => f.id === c.id && f.watched)) {
      const next = { ...ticked };
      delete next[c.id];
      ticked = next;
    }
  }

  // ---- Delete (the ticked tiles): the same delete as a row's Delete, for every ticked tile, after one confirmation.
  let deleting = $state(false);
  /** The delete's save is on its way (Deleting… shows; not while its question is open). */
  let deleteSent = $state(false);
  let deleteMsg = $state('');
  let deleteError = $state('');
  async function deleteTicked() {
    if (deleting || watching || tickedRows.length === 0) return;
    deleteMsg = '';
    deleteError = '';
    deleting = true;
    try {
      const r = await deleteReportTiles(tickedRows.map((f) => ({ ...f })), { hidden: hiddenTicked, sending: () => (deleteSent = true) });
      dropRows(r.deleted);
      // Ticked tiles no longer where the check found them, or a conflict: the rows catch up (named in the message).
      if (r.goneIds.length || (!r.ok && r.conflict)) syncWithDashboards();
      if (r.ok) {
        deleteMsg = r.message;
        toast.success(r.message);
      } else if (!r.cancelled) {
        deleteError = r.message;
      }
    } finally {
      deleting = false;
      deleteSent = false;
    }
  }

  const where = (f: LinkCheckFailure) => reportPath(f.path);
  const inside = $derived(check?.insideHops);
  const insideSummary = $derived(inside && check ? insideSummaryText(inside, check.state === 'done') : '');
  /** A tile in the "won't open" group won't for another reason than its site's own refusal: then each row says its reason. */
  const insideReasons = $derived(!!inside?.refused.some((f) => f.reason));

  function stoppedText(f: LinkCheckFailure): string {
    switch (f.stoppedBy) {
      case 'global':
        return "Its status check can't be turned on yet: status checks are turned off in Settings › Global settings › Status checks.";
      case 'dashboard':
      case 'tab':
      case 'folder':
        return `Its status check can't be turned on yet: status checks are Off for its ${f.stoppedBy}. Turn them On there first.`;
    }
    return '';
  }

  async function watchThese() {
    if (watching || tickedRows.length === 0) return;
    watchMsg = '';
    watchError = '';
    const picked = tickedRows;
    const byDash = new Map<string, LinkCheckFailure[]>();
    for (const f of picked) byDash.set(f.dashboardId, [...(byDash.get(f.dashboardId) ?? []), f]);

    const editing = dashboardsBeingEdited();
    const busy = [...byDash.values()].find((l) => editing.has(l[0].dashboardId));
    if (busy) {
      watchError = beingEditedMessage(busy[0].dashboardId, busy[0].dashboardName, 'Not changed', 'try again');
      return;
    }

    watching = true;
    const saved: string[] = [];
    const turnedOn = new Set<string>();
    const missing: LinkCheckFailure[] = [];
    try {
      await ensureFullConfig();
      for (const [dashId, list] of byDash) {
        const d = findLayoutDashboard(dashId, get(config));
        if (!d) {
          missing.push(...list);
          continue;
        }
        const { dashboard, found } = watchTiles(d, new Set(list.map((f) => f.id)));
        for (const f of list) if (!found.has(f.id)) missing.push(f);
        if (found.size === 0) continue;
        const resp = await saveDashboard(d.id, dashboard, d.revision);
        applySavedLayout(resp);
        if (resp.warning) showSaveWarning(resp.warning);
        saved.push(named(d.name));
        for (const id of found) turnedOn.add(id);
      }
    } catch (e) {
      const partial = saved.length ? ` Already saved before this failed: ${saved.map((n) => `"${n}"`).join(', ')}.` : '';
      if (e instanceof ConflictError) {
        watchError = `Not saved: a dashboard was changed somewhere else, so its status checks weren't turned on. Reloaded; tick the tiles and try again.${partial}`;
        void loadConfig({ background: true });
      } else {
        // A reason that already starts "Not saved:" (or ends in a full stop) is not doubled.
        const why = errorReasonInline(e).replace(/^Not saved:\s*/, '');
        watchError = notSaved(`${why}.${partial}`);
      }
    } finally {
      watching = false;
      if (check && turnedOn.size) {
        check = { ...check, failed: check.failed.map((f) => (turnedOn.has(f.id) ? { ...f, watched: true } : f)) };
        const next = { ...ticked };
        for (const id of turnedOn) delete next[id];
        ticked = next;
      }
    }
    if (turnedOn.size) {
      watchMsg = `Status checks turned on for ${count(turnedOn.size, 'tile')}. ${turnedOn.size === 1 ? "If it stays down, it'll" : "If they stay down, they'll"} be listed in the Dead links list below.`;
      toast.success(watchMsg);
      onwatched?.();
    }
    if (missing.length) {
      const names = missing.map((f) => `"${named(f.name)}"`).join(', ');
      const why = `${count(missing.length, 'ticked tile')} ${missing.length === 1 ? "isn't" : "aren't"} where the check found ${missing.length === 1 ? 'it' : 'them'} any more (moved or deleted: ${names}), so ${missing.length === 1 ? 'it was' : 'they were'} not changed. Run the check again.`;
      watchError = watchError ? `${watchError} ${why}` : why;
    }
  }

</script>

<div class="check-all" data-testid="check-all-links">
  <div class="bar">
    {#if running}
      <ActionButton action="cancel" busy={cancelling} onclick={cancel} />
    {:else}
      <Button variant="primary" onclick={start} loading={starting} disabled={watching}>
        {starting ? 'Starting…' : check ? 'Check again' : 'Check all links now'}
      </Button>
    {/if}
    <span class="muted">
      Sends one request to every link tile's address (SSH tiles: a connection to their port), including tiles whose
      status checks are off, so a tile whose address does something when opened will do it. The latest results stay
      here until the next check or until HOPS restarts; they don't count towards the dead links history.
    </span>
  </div>

  {#if startError}
    <p class="error" role="alert" data-state="check-start-failed">Couldn't start the check: {startError}.</p>
  {/if}

  {#if !check}
    {#if lastState === 'loading'}
      <p class="muted" data-state="last-loading">Looking for the last check's results…</p>
    {:else if lastState === 'none'}
      <p class="muted" data-state="no-last-check">No check since HOPS started.</p>
    {:else if lastState === 'failed'}
      <div data-state="last-failed"><LoadError what="the last check's results" error={lastError} onretry={loadLast} /></div>
    {/if}
  {/if}

  {#if check}
    {#if provenance}<p class="provenance" data-provenance>{provenance}</p>{/if}
    {#if check.compareError && !running}
      <p class="error" role="alert" data-state="compare-failed">
        These results couldn't be compared with the dashboards now ({check.compareError}), so tiles deleted, moved or
        changed since the check aren't marked.
      </p>
    {/if}
    <!-- While it runs: one ProgressBar whose live words are the count (rulebook 52, as Discovery's
         pages); after it, the result line. One live region at a time. -->
    <div class="summary" role={running && check.total > 0 ? undefined : 'status'} aria-live={running && check.total > 0 ? undefined : 'polite'} data-check-state={lostContact ? 'lost' : check.state}>
      {#if running && check.total > 0}
        <ProgressBar value={check.checked} max={check.total} label="Links checked" text={summaryText(check)} />
      {:else}
        <p class="headline">{summaryText(check)}</p>
      {/if}
      {#if notChecked}<p class="muted" data-not-checked>{notChecked}</p>{/if}
      {#if check.notChecked.blocked > 0}
        <p class="muted" data-blocked-note>
          Blocked, not checked: {check.notChecked.blocked === 1 ? 'its address is one' : 'their addresses are ones'} HOPS never
          contacts (link-local, cloud metadata and similar), a fixed safety rule.
        </p>
      {/if}
    </div>
    {#if lostContact}
      <p class="error" role="alert" data-state="check-lost">
        Lost contact with the check ({pollError}), so these results are incomplete. The server stops a check nobody
        asks about.
        <Button variant="secondary" onclick={start}>Run it again</Button>
      </p>
    {:else if pollError && running}
      <p class="muted" role="status">Couldn't get the progress ({pollError}); trying again…</p>
    {/if}

    <!-- Outside the list: deleting the last rows still says so. -->
    {#if deleteError}<p class="error" role="alert" data-state="delete-failed">{deleteError}</p>{/if}
    {#if deleteMsg}<p class="ok-text" role="status" data-state="deleted">{deleteMsg}</p>{/if}
    {#if rows.length > 0}
      <div class="filters" data-results-filters>
        <label>
          <span>Dashboard</span>
          <select aria-label="Dashboard" value={view.dashboard} onchange={(e) => setView({ dashboard: e.currentTarget.value, tab: '', folder: '' })}>
            <option value="">All dashboards</option>
            {#each dashOpts as o (o.value)}<option value={o.value}>{o.label} ({formatCount(o.count)})</option>{/each}
          </select>
        </label>
        <label>
          <span>Tab</span>
          <select aria-label="Tab" value={view.tab} disabled={!view.dashboard} onchange={(e) => setView({ tab: e.currentTarget.value, folder: '' })}>
            <option value="">{view.dashboard ? 'All tabs' : 'Pick a dashboard first'}</option>
            {#each tabOpts as o (o.value)}<option value={o.value}>{o.label} ({formatCount(o.count)})</option>{/each}
          </select>
        </label>
        <label>
          <span>Folder</span>
          <select aria-label="Folder" value={view.folder} disabled={!view.tab || folderOpts.length === 0} onchange={(e) => setView({ folder: e.currentTarget.value })}>
            <option value="">{!view.tab ? 'Pick a tab first' : folderOpts.length ? 'All folders' : 'No folders'}</option>
            {#each folderOpts as o (o.value)}<option value={o.value}>{o.label} ({formatCount(o.count)})</option>{/each}
          </select>
        </label>
        <label>
          <span>Reason</span>
          <select aria-label="Reason" value={view.reason} onchange={(e) => setView({ reason: e.currentTarget.value as ResultView['reason'] })}>
            <option value="">Any reason</option>
            {#each REASON_GROUPS as [g, label] (g)}
              {@const o = reasonOpts.find((x) => x.value === g)}
              <option value={g}>{label} ({formatCount(o?.count ?? 0)})</option>
            {/each}
          </select>
        </label>
        <SearchField class="grow" value={view.text} bind:input={searchBox} placeholder="Name or address…" oninput={(t) => setView({ text: t })}
          found={shown.length} total={rows.length} narrowed={filtering(view)} />
        <label>
          <span>Sort by</span>
          <select aria-label="Sort by" value={view.sort} onchange={(e) => setView({ sort: e.currentTarget.value as ResultView['sort'] })}>
            {#each RESULT_SORTS as [k, label] (k)}<option value={k}>{label}</option>{/each}
          </select>
        </label>
        <label class="inline">
          <input type="checkbox" checked={view.watchableOnly} onchange={(e) => setView({ watchableOnly: e.currentTarget.checked })} />
          Only tiles that can be turned on
        </label>
      </div>
      <!-- The number found is beside the search box (SearchField, rulebook 47). -->
      {#if filtering(view)}
        <p class="showing"><Button variant="secondary" size="small" onclick={clearFilters}>Clear filters</Button></p>
      {/if}
      <div class="tools">
        {#if tickable.length > 0}
          <TickAll checked={allTicked} some={shownTickable.some((f) => ticked[f.id])} filtered={filtering(view)} disabled={watching || shownTickable.length === 0} onchange={tickAll} />
          <Button variant="primary" onclick={watchThese} disabled={watching || deleting || tickedRows.length === 0} data-watch-these>
            {watching ? 'Saving…' : tickedRows.length ? `Turn on status checks (${formatCount(tickedRows.length)}${hiddenTicked ? `, ${formatCount(hiddenTicked)} hidden` : ''})` : 'Turn on status checks'}
          </Button>
          <ActionButton
            action="delete"
            label={tickedRows.length > 1 ? `Delete ${count(tickedRows.length, 'tile')}` : 'Delete'}
            ariaLabel={tickedRows.length > 1 ? undefined : tickedRows.length ? 'Delete the ticked tile' : 'Delete the ticked tiles'}
            busy={deleteSent}
            disabled={watching || deleting || tickedRows.length === 0}
            onclick={deleteTicked}
            data-delete-ticked
          />
          <span class="muted"><strong>Turn on status checks</strong> gives the ticked tiles a status check, so a link that stays down shows up in the Dead links list below. <strong>Delete</strong> deletes the ticked tiles (it asks first).</span>
        {/if}
      </div>
      {#if hiddenTicked > 0}<p class="muted" data-hidden-ticked>{hiddenTickedText(hiddenTicked)}</p>{/if}
      {#if watchError}<p class="error" role="alert" data-state="watch-failed">{watchError}</p>{/if}
      {#if watchMsg}<p class="ok-text" role="status" data-state="watched">{watchMsg}</p>{/if}
      {#if shown.length === 0}
        <EmptyState data-state="none-shown" text="Nothing matches these filters." clear={{ label: 'Clear filters', onclick: clearFilters, focus: () => searchBox }} />
      {:else}
      <div class="report-group">
        <ul class="report-rows" aria-label="Links that aren't working">
          {#each shown as f (f.id)}
            <ReportRow
              name={f.name}
              path={where(f)}
              tile={f}
              address={f.url}
              gone={goneWhy(f)}
              onchanged={rowChanged}
              faded={!!f.gone}
              data-check-failed={f.id}
              data-reason-group={reasonGroup(f)}
            >
              {#snippet lead()}
                <!-- A tick box, or a gap of the same width, so every row's icon and name line up; the
                     reason a row has no tick box is its badge, on the line under the path. -->
                {#if f.gone || f.watched || f.stoppedBy}
                  <span class="tick-gap" aria-hidden="true"></span>
                {:else}
                  <input
                    type="checkbox"
                    class="tick"
                    aria-label={`Tick ${named(f.name)}`}
                    checked={!!ticked[f.id]}
                    disabled={watching}
                    onchange={(e) => (ticked = { ...ticked, [f.id]: e.currentTarget.checked })}
                  />
                {/if}
              {/snippet}
              {#if f.gone}
                <span class="detail"><span class="watched" title="Deleted after this check ran, so its status check can't be turned on">Deleted</span></span>
              {:else if f.watched}
                <span class="detail"><span class="watched" title="Its status check is on">Status check on</span></span>
              {:else if f.stoppedBy}
                <span class="detail"><span class="watched" title={stoppedText(f)}>Can't turn on</span></span>
              {/if}
              <span class="detail"><code>{f.url}</code></span>
              <span class="detail" data-reason>{f.reason || NO_REASON}{f.ssh ? ' (SSH port)' : ''}</span>
              {#if f.gone}
                <span class="note" data-gone>Deleted after this check ran: there is nothing to locate, edit, delete or turn on.</span>
              {/if}
              {#if f.moved && !f.gone}
                <span class="note" data-moved>Moved since the check: it is now in "{where(f)}", and Locate goes there.</span>
              {/if}
              {#if f.nowUrl !== undefined && !f.gone}
                <span class="note" data-now-url>
                  Its address changed since the check: now <code>{f.nowUrl || '(none)'}</code>. Check again to test it.
                </span>
              {/if}
              {#if !f.watched && f.stoppedBy && !f.gone}<span class="detail" data-stopped-by={f.stoppedBy}>{stoppedText(f)}</span>{/if}
            </ReportRow>
          {/each}
        </ul>
      </div>
      {/if}
    {/if}

    <!-- Tiles set to open Inside HOPS (R3.6-IH): the same request read the site's answer. Those whose site doesn't let
         other pages show it (or that can't open in this page for another reason, said on its row), then those HOPS
         couldn't tell about; each group only when it has a tile. -->
    {#if inside && inside.refused.length > 0}
      {@render insideGroup("Won't open inside HOPS", insideRefusedText(inside.refused.length, insideReasons), inside.refused, 'refused')}
    {/if}
    {#if inside && inside.unknown.length > 0}
      {@render insideGroup("Couldn't check whether these open inside HOPS", insideUnknownText(inside.unknown.length), inside.unknown, 'unknown')}
    {/if}
    {#if insideSummary}<p class="muted" data-inside-summary>{insideSummary}</p>{/if}
  {/if}
</div>

{#snippet insideGroup(title: string, explain: string, list: LinkCheckFailure[], kind: 'refused' | 'unknown')}
  <div class="report-group" data-inside-group={kind}>
    <div class="head"><strong>{title}</strong></div>
    <p class="muted">{explain}</p>
    <ul class="report-rows" aria-label={title}>
      {#each list as f (f.id)}
        <ReportRow name={f.name} path={where(f)} tile={f} address={f.url} gone={goneWhy(f)} onchanged={rowChanged} faded={!!f.gone}
          data-inside-row={f.id}>
          <span class="detail"><code>{f.url}</code></span>
          {#if kind === 'unknown'}<span class="detail" data-reason>{insideUnknownRow(f.reason)}</span>
          {:else if insideReasons}<span class="detail" data-reason>{insideRefusedRow(f.reason)}</span>{/if}
          {#if f.gone}
            <span class="note" data-gone>Deleted after this check ran: there is nothing to locate, edit or delete.</span>
          {/if}
          {#if f.moved && !f.gone}
            <span class="note" data-moved>Moved since the check: it is now in "{where(f)}", and Locate goes there.</span>
          {/if}
          {#if f.nowUrl !== undefined && !f.gone}
            <span class="note" data-now-url>Its address changed since the check: now <code>{f.nowUrl || '(none)'}</code>. Check again to test it.</span>
          {/if}
          {#if f.notInside && !f.gone}
            <span class="note" data-not-inside>It no longer opens Inside HOPS, so this doesn't affect it now: nothing to do.</span>
          {/if}
        </ReportRow>
      {/each}
    </ul>
  </div>
{/snippet}

<style>
  .check-all {
    margin: 0.75rem 0 1rem;
  }
  .bar,
  .tools {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.6rem;
  }
  .tools {
    margin-top: 0.5rem;
  }
  p {
    margin: 0.4rem 0;
    line-height: 1.45;
  }
  .muted {
    color: var(--text-secondary);
    font-size: var(--font-small);
  }
  .error {
    color: var(--color-error-text);
  }
  .ok-text {
    color: var(--color-success);
  }
  .summary {
    margin-top: 0.6rem;
    padding: 0.6rem 0.8rem;
    border: 1px solid var(--border);
    border-left: 3px solid var(--accent-solid);
    border-radius: 0.4rem;
  }
  .headline {
    font-weight: 600;
  }
  .head {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem 1rem;
    align-items: baseline;
  }
  .provenance {
    margin-top: 0.75rem;
    font-weight: 600;
  }
  .filters {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem 0.75rem;
    align-items: flex-end;
    margin-top: 0.75rem;
  }
  .filters label {
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
    min-width: 0;
    flex: 0 1 13rem;
  }
  .filters :global(label.grow) {
    flex: 1 1 12rem;
  }
  .filters label.inline {
    flex-direction: row;
    align-items: center;
    gap: 0.35rem;
    flex: 0 0 auto;
    padding-bottom: 0.4rem;
  }
  .filters select {
    width: 100%;
    min-width: 0;
  }
  @media (max-width: 480px) {
    .filters label,
    .filters :global(label.grow) {
      flex: 1 1 100%;
    }
  }
  .showing {
    color: var(--text-secondary);
    font-size: var(--font-small);
  }
  .tick,
  .tick-gap {
    flex: none;
    width: 1rem;
    height: 1rem;
    margin: 0.2rem 0 0;
  }
  .watched {
    display: inline-block;
    font-size: var(--font-tiny);
    padding: 0.05rem 0.4rem;
    border: 1px solid var(--border);
    border-radius: 0.3rem;
    color: var(--text-secondary);
  }
</style>
