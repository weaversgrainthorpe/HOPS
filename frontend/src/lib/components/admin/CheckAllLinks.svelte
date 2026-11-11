<script lang="ts">
  // Settings › Dashboards › Dead links › "Check all links now": a one-off probe of every link
  // tile's address, whatever its status-check settings at any level, run by the server with the
  // status checker's own probe and rules (timeout, tile rules; ssh:// by connecting to its port).
  // Only addresses HOPS never contacts (a fixed safety rule) are left out, as "blocked". It runs while this page asks for
  // its progress: Cancel stops it, and leaving the page stops it too. The results stay on this page
  // only; they are not failure history. "Watch these" turns the ticked tiles' own status check On
  // through the normal dashboard save, so they then feed the dead links history.
  import { onDestroy, onMount } from 'svelte';
  import { get } from 'svelte/store';
  import {
    startLinkCheck, getLinkCheck, cancelLinkCheck, saveDashboardV3, ConflictError,
    type LinkCheck, type LinkCheckFailure
  } from '$lib/utils/api';
  import { config, applySavedLayout, showSaveWarning, loadConfig, findLayoutDashboard, ensureFullConfig } from '$lib/stores/config';
  import { session, parkedDraft } from '$lib/stores/editSession';
  import { summaryText, notCheckedText, watchTiles, count } from '$lib/utils/linkCheck';
  import { showOnDashboard } from '$lib/utils/showIt';
  import { safeOpenUrl, isValidUrl } from '$lib/utils/url';
  import { isSshUrl, openSshInPlace } from '$lib/utils/ssh';
  import { toast } from '$lib/stores/toast';

  let { onwatched }: { onwatched?: () => void } = $props();

  /** How often the page asks for progress. The server stops a check nobody asks about. */
  const POLL_MS = 1000;
  /** Failed progress requests in a row before the page gives up and says so. */
  const MAX_POLL_FAILURES = 3;

  let check = $state<LinkCheck | null>(null);
  let startError = $state('');
  let starting = $state(false);
  let pollError = $state('');
  let pollFailures = $state(0);
  let lostContact = $state(false);
  let cancelling = $state(false);
  let timer: ReturnType<typeof setTimeout> | null = null;
  let destroyed = false;
  // Bumped by Cancel and Start: a progress answer from before is dropped, so an in-flight poll can't
  // bring back "running" after Cancel.
  let gen = 0;
  let polling = false;

  const running = $derived(check?.state === 'running' && !lostContact);
  const notChecked = $derived(check ? notCheckedText(check) : '');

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
      pollFailures = 0;
      pollError = '';
    } catch (e) {
      if (destroyed || mine !== gen || check?.id !== c.id) return;
      pollFailures += 1;
      pollError = e instanceof Error && e.message ? e.message : 'the request failed';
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
  onMount(() => {
    document.addEventListener('visibilitychange', onVisible);
    return () => document.removeEventListener('visibilitychange', onVisible);
  });

  async function start() {
    if (starting || running) return;
    starting = true;
    startError = '';
    pollError = '';
    pollFailures = 0;
    lostContact = false;
    watchMsg = '';
    watchError = '';
    ticked = {};
    gen++;
    stopPolling();
    try {
      check = await startLinkCheck();
      if (check.state === 'running') schedule();
    } catch (e) {
      check = null;
      startError = e instanceof Error && e.message ? e.message : 'the request failed';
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
    } catch (e) {
      pollError = e instanceof Error && e.message ? e.message : 'the request failed';
      toast.error(`Couldn't cancel the check: ${pollError}.`);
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
    if (c?.state === 'running') void Promise.resolve().then(() => cancelLinkCheck(c.id)).catch(() => undefined);
  });

  // ---- results: tick tiles, then Watch these
  let ticked = $state<Record<string, boolean>>({});
  let watching = $state(false);
  let watchMsg = $state('');
  let watchError = $state('');
  // A tile whose status checks a Disabled level stops can't be watched from here: turning its own
  // check On would change nothing visible, so it has no tickbox and says why instead.
  const unwatched = $derived((check?.failed ?? []).filter((f) => !f.watched && !f.stoppedBy));
  const tickedRows = $derived(unwatched.filter((f) => ticked[f.id]));
  const allTicked = $derived(unwatched.length > 0 && tickedRows.length === unwatched.length);

  function tickAll(on: boolean) {
    const next: Record<string, boolean> = {};
    if (on) for (const f of unwatched) next[f.id] = true;
    ticked = next;
  }

  const where = (f: LinkCheckFailure) => f.path.map((s) => s || '(no name)').join(' › ');

  function stoppedText(f: LinkCheckFailure): string {
    switch (f.stoppedBy) {
      case 'global':
        return 'Can’t be watched yet: status checks are turned off in Global settings.';
      case 'invalid':
        return 'Can’t be watched yet: its status-check setting (or one above it) is unreadable. Set it again in the dialog.';
      case 'dashboard':
      case 'tab':
      case 'folder':
        return `Can’t be watched yet: status checks are Disabled for its ${f.stoppedBy}. Enable them there first.`;
    }
    return '';
  }

  async function watchThese() {
    if (watching || tickedRows.length === 0) return;
    watchMsg = '';
    watchError = '';
    const rows = tickedRows;
    const byDash = new Map<string, LinkCheckFailure[]>();
    for (const f of rows) byDash.set(f.dashboardId, [...(byDash.get(f.dashboardId) ?? []), f]);

    const editing = new Set([get(session)?.dashboardId, get(parkedDraft)?.dashboardId].filter(Boolean));
    const busy = [...byDash.values()].find((l) => editing.has(l[0].dashboardId));
    if (busy) {
      watchError = `Not changed: "${busy[0].dashboardName}" is being edited (an edit session or unsaved draft is open). Save or discard that first, then try again.`;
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
        const resp = await saveDashboardV3(d.id, dashboard, d.revision);
        applySavedLayout(resp);
        if (resp.warning) showSaveWarning(resp.warning);
        saved.push(d.name || '(no name)');
        for (const id of found) turnedOn.add(id);
      }
    } catch (e) {
      const partial = saved.length ? ` Already saved before this failed: ${saved.join(', ')}.` : '';
      if (e instanceof ConflictError) {
        watchError = `Not saved: a dashboard was changed somewhere else, so its status checks weren't turned on. Reloaded; tick the tiles and try again.${partial}`;
        void loadConfig({ background: true });
      } else {
        watchError = `Not saved: ${e instanceof Error && e.message ? e.message : 'the request failed'}.${partial}`;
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
      watchMsg = `Status checks turned on for ${count(turnedOn.size, 'tile')}. ${turnedOn.size === 1 ? 'It now feeds' : 'They now feed'} the dead links history.`;
      toast.success(watchMsg);
      onwatched?.();
    }
    if (missing.length) {
      const names = missing.map((f) => `"${f.name || '(no name)'}"`).join(', ');
      const why = `${count(missing.length, 'ticked tile')} no longer ${missing.length === 1 ? 'exists' : 'exist'} (${names}), so ${missing.length === 1 ? 'it was' : 'they were'} not changed. Run the check again.`;
      watchError = watchError ? `${watchError} ${why}` : why;
    }
  }

  function openAddress(f: LinkCheckFailure) {
    if (isSshUrl(f.url) && isValidUrl(f.url)) {
      openSshInPlace(f.url);
      return;
    }
    if (!safeOpenUrl(f.url, '_blank')) toast.error(`Couldn't open "${f.url}": it isn't an address HOPS can open.`);
  }
</script>

<div class="check-all" data-testid="check-all-links">
  <div class="bar">
    {#if running}
      <button type="button" class="btn-secondary" onclick={cancel} disabled={cancelling}>{cancelling ? 'Cancelling…' : 'Cancel'}</button>
    {:else}
      <button type="button" class="btn-primary" onclick={start} disabled={starting || watching}>
        {starting ? 'Starting…' : 'Check all links now'}
      </button>
    {/if}
    <span class="muted">
      Sends one request to every link tile's address (SSH tiles: a connection to their port), including tiles whose
      status checks are off, so a tile whose address does something when opened will do it. The results show here
      only; they don't count towards the dead links history.
    </span>
  </div>

  {#if startError}
    <p class="error" role="alert" data-state="check-start-failed">Couldn't start the check: {startError}.</p>
  {/if}

  {#if check}
    <div class="summary" role="status" aria-live="polite" data-check-state={lostContact ? 'lost' : check.state}>
      {#if running && check.total > 0}
        <progress max={check.total} value={check.checked} aria-label="Links checked"></progress>
      {/if}
      <p class="headline">{summaryText(check)}</p>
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
        <button type="button" class="btn-secondary" onclick={start}>Run it again</button>
      </p>
    {:else if pollError && running}
      <p class="muted" role="status">Couldn't get the progress ({pollError}); trying again…</p>
    {/if}

    {#if check.failed.length > 0}
      <div class="tools">
        {#if unwatched.length > 0}
          <label class="all">
            <input type="checkbox" checked={allTicked} disabled={watching} onchange={(e) => tickAll(e.currentTarget.checked)} />
            Tick all
          </label>
          <button type="button" class="btn-primary" onclick={watchThese} disabled={watching || tickedRows.length === 0} data-watch-these>
            {watching ? 'Saving…' : tickedRows.length ? `Watch these (${tickedRows.length})` : 'Watch these'}
          </button>
          <span class="muted">Turns status checks on for the ticked tiles, so a link that stays down shows up in the Dead links list below.</span>
        {/if}
      </div>
      {#if watchError}<p class="error" role="alert" data-state="watch-failed">{watchError}</p>{/if}
      {#if watchMsg}<p class="ok-text" role="status" data-state="watched">{watchMsg}</p>{/if}
      <ul class="rows">
        {#each check.failed as f (f.id)}
          <li class="row" data-check-failed={f.id}>
            <div class="what">
              {#if f.watched}
                <span class="watched" title="Its status check is on">Watched</span>
              {:else if f.stoppedBy}
                <span class="watched" title={stoppedText(f)}>Not watchable</span>
              {:else}
                <input
                  type="checkbox"
                  aria-label={`Watch ${f.name || '(no name)'}`}
                  checked={!!ticked[f.id]}
                  disabled={watching}
                  onchange={(e) => (ticked = { ...ticked, [f.id]: e.currentTarget.checked })}
                />
              {/if}
              <div class="text">
                <div class="name">{f.name || '(no name)'}</div>
                <div class="path">{where(f)}</div>
                <div class="url"><code>{f.url}</code></div>
                <div class="reason">Didn't answer{f.ssh ? ' (SSH port)' : ''}: {f.reason || 'no reason given'}</div>
                {#if f.detail}<div class="detail">{f.detail}</div>{/if}
                {#if !f.watched && f.stoppedBy}<div class="detail" data-stopped-by={f.stoppedBy}>{stoppedText(f)}</div>{/if}
              </div>
            </div>
            <div class="actions">
              <button type="button" class="btn-secondary" onclick={() => showOnDashboard({ kind: 'tile', ...f })}>Show it</button>
              <button type="button" class="btn-secondary" onclick={() => openAddress(f)}>Open address</button>
            </div>
          </li>
        {/each}
      </ul>
    {/if}
  {/if}
</div>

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
    font-size: 0.9rem;
  }
  .error {
    color: var(--color-error, #ef4444);
  }
  .ok-text {
    color: var(--color-success);
  }
  .summary {
    margin-top: 0.6rem;
    padding: 0.6rem 0.8rem;
    border: 1px solid var(--border);
    border-left: 3px solid var(--accent);
    border-radius: 0.4rem;
  }
  .headline {
    font-weight: 600;
  }
  progress {
    width: 100%;
    accent-color: var(--accent);
  }
  .all {
    display: inline-flex;
    gap: 0.35rem;
    align-items: center;
  }
  .rows {
    list-style: none;
    margin: 0.5rem 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }
  .row {
    display: flex;
    flex-wrap: wrap;
    gap: 0.75rem;
    justify-content: space-between;
    padding: 0.6rem 0.8rem;
    border: 1px solid var(--border);
    border-left: 3px solid var(--color-warning);
    border-radius: 0.4rem;
  }
  .what {
    display: flex;
    gap: 0.6rem;
    align-items: flex-start;
    min-width: 0;
    flex: 1 1 18rem;
  }
  .what input {
    margin-top: 0.25rem;
  }
  .text {
    min-width: 0;
  }
  .name {
    font-weight: 600;
  }
  .path,
  .reason,
  .detail {
    color: var(--text-secondary);
    font-size: 0.85rem;
  }
  .detail {
    overflow-wrap: anywhere;
  }
  .watched {
    font-size: 0.75rem;
    padding: 0.05rem 0.4rem;
    border: 1px solid var(--border);
    border-radius: 0.3rem;
    color: var(--text-secondary);
  }
  .url code {
    font-size: 0.8rem;
    overflow-wrap: anywhere;
  }
  .actions {
    display: flex;
    gap: 0.5rem;
    align-items: flex-start;
    flex-wrap: wrap;
  }
</style>
