<script lang="ts">
  import { dateStyle } from '#lib/utils/dateTime.ts';
  import { LOG_FILE_WHERE } from '#lib/utils/reportWhere.ts';
  import { countWords, formatCount } from '#lib/utils/formatCount.ts';
  import Icon from '@iconify/svelte';
  import EmptyState from '#lib/components/shared/EmptyState.svelte';
  import CopyButton from '#lib/components/shared/CopyButton.svelte';
  import { downloadBlob } from '#lib/utils/download.ts';
  import { errorReason } from '#lib/utils/errors.ts';
  import { onMount, tick } from 'svelte';
  import Button from '#lib/components/shared/Button.svelte';
  import LoadError from '#lib/components/shared/LoadError.svelte';
  import { getLogs } from '#lib/utils/api.ts';
  import {
    LEVEL_OPTIONS,
    LIMIT_OPTIONS,
    downloadFilename,
    jsonFilename,
    logJson,
    syslogLine,
    SYSLOG_SETTINGS_LINK,
    emptyMessage,
    formatAttrs,
    formatTime,
    formatWhen,
    logNotices,
    logText,
    sinceLine,
    type LineLimit,
    type LogLevel,
    type LogsResponse
  } from '#lib/logs/logView.ts';

  // Settings › Logs: the most recent log lines this HOPS process has recorded (a small in-memory
  // buffer; the full log is in the system journal). Every gap is said in words: lines from before
  // this start, lines dropped when the buffer filled, levels the log level never records, lines
  // the filter or the line count hides. A failed fetch is an error, never an empty list; a failed
  // refresh keeps the earlier lines but says they may be out of date. Lines are text only.

  const AUTO_REFRESH_MS = 5000;

  let limit = $state<LineLimit>(500);
  let level = $state<LogLevel>('debug');
  let data = $state<LogsResponse | null>(null);
  // The controls the shown data was fetched with (the notices describe that, not a pending change).
  let dataLevel = $state<LogLevel>('debug');
  let dataLimit = $state<LineLimit>(500);
  // A load asked for while one is in flight (a Lines/Level change, Refresh, auto-refresh) runs
  // as soon as it ends, with the controls as they are then: never dropped.
  let queued = false;
  let error = $state<string | null>(null);
  let loading = $state(false);
  let autoRefresh = $state(false);
  let visible = $state(typeof document === 'undefined' ? true : !document.hidden);
  let box = $state<HTMLElement | null>(null);

  let notices = $derived(data ? logNotices(data, dataLevel) : []);
  let empty = $derived(data ? emptyMessage(data, dataLevel, (iso) => formatWhen(iso, $dateStyle)) : null);
  // The list shown was fetched for other Lines/Level than the controls show: say so until it matches.
  let behindControls = $derived(!!data && (dataLevel !== level || dataLimit !== limit));

  async function load() {
    if (loading) {
      queued = true;
      return;
    }
    loading = true;
    const wanted = { limit, level };
    // Keep following the newest line if the view was already at the bottom (or is new).
    const atBottom = !box || box.scrollHeight - box.scrollTop - box.clientHeight < 24;
    try {
      const resp = await getLogs(wanted);
      data = resp;
      dataLevel = wanted.level;
      dataLimit = wanted.limit;
      error = null;
      await tick();
      if (atBottom && box) box.scrollTop = box.scrollHeight;
    } catch (e) {
      error = errorReason(e);
    } finally {
      loading = false;
      if (queued) {
        queued = false;
        void load();
      }
    }
  }

  onMount(() => {
    void load();
    const onVisibility = () => {
      visible = !document.hidden;
      if (visible && autoRefresh) void load();
    };
    document.addEventListener('visibilitychange', onVisibility);
    return () => document.removeEventListener('visibilitychange', onVisibility);
  });

  // Auto-refresh: every 5 s while on and the page is visible; a hidden page stops polling.
  $effect(() => {
    if (!autoRefresh || !visible) return;
    const id = setInterval(() => void load(), AUTO_REFRESH_MS);
    return () => clearInterval(id);
  });


  function download() {
    if (!data) return;
    downloadBlob(new Blob([logText(data, dataLevel)], { type: 'text/plain;charset=utf-8' }), downloadFilename());
  }

  // The same lines as one JSON document (owner, 2026-12-08: a valid JSON file), for log tools and JSON viewers.
  function downloadJson() {
    if (!data) return;
    downloadBlob(new Blob([logJson(data, dataLevel)], { type: 'application/json;charset=utf-8' }), jsonFilename());
  }

  // Sending to the admin's syslog server, when it is on (from the same fetch as the lines).
  let syslog = $derived(data?.syslog ? syslogLine(data.syslog, (iso) => formatTime(iso, $dateStyle)) : null);
</script>

<header class="section-header">
  <h2 class="section-title">Logs</h2>
</header>
<p class="lede">
  What HOPS has noted since it last started (up to the last {formatCount(data?.capacity ?? 2000)} lines). HOPS hides the passwords and
  keys it recognises, but one in an unusual place can slip through, so read the log before you share it. The full log is
  kept on the computer running HOPS: {LOG_FILE_WHERE}.
</p>

<div class="controls">
  <label class="field">
    <span>Lines</span>
    <select bind:value={limit} onchange={() => void load()}>
      {#each LIMIT_OPTIONS as o (o.value)}
        <option value={o.value}>{o.label}</option>
      {/each}
    </select>
  </label>
  <label class="field">
    <span>Level</span>
    <select bind:value={level} onchange={() => void load()}>
      {#each LEVEL_OPTIONS as o (o.value)}
        <option value={o.value}>{o.label}</option>
      {/each}
    </select>
  </label>
  <div class="buttons">
    <!-- Its own icon: mdi:refresh means Retry (consistency audit 3 CA3-16). -->
    <Button variant="secondary" size="small" icon="mdi:sync" onclick={() => void load()} loading={loading}>Refresh</Button>
    <!-- A tick box with its On / Off word (rulebook 23). -->
    <span class="toggle">
      <span id="logs-auto-refresh">Auto-refresh every 5 seconds</span>
      <label><input type="checkbox" bind:checked={autoRefresh} aria-labelledby="logs-auto-refresh" /> {autoRefresh ? 'On' : 'Off'}</label>
    </span>
    <CopyButton
      text={() => (data ? logText(data, dataLevel) : '')}
      what="log"
      failExtra="Or click Download text to save the lines as a file."
      copiedText={() => { const n = data?.records.length ?? 0; return `Copied ${countWords(n, 'log line')}`; }}
      disabled={!data}
    />
    <!-- Two clear buttons, one per format (no download elsewhere offers a format choice to copy). -->
    <Button variant="secondary" size="small" icon="mdi:download" onclick={download} disabled={!data}>Download text</Button>
    <Button variant="secondary" size="small" icon="mdi:download" onclick={downloadJson} disabled={!data}>Download JSON</Button>
  </div>
</div>

{#if error}
  <LoadError
    what="the log lines"
    {error}
    stale={!!data}
    staleNote={data ? `The lines below were loaded at ${formatWhen(data.fetchedAt, $dateStyle)} and may be out of date${behindControls ? '; they are for the previous Lines/Level choice' : ''}.` : undefined}
    onretry={load}
  />
{/if}

{#if data}
  {#if behindControls && !error}
    <p class="updating" role="status">Updating to match the filter… the lines below are for the previous Lines/Level choice.</p>
  {/if}
  <div class="meta" class:stale-data={!!error || behindControls}>
    <p class="since">{sinceLine(data, (iso) => formatWhen(iso, $dateStyle))}</p>
    {#each notices as n, i (i)}
      <p class="notice">
        {n.text}{#if n.link}{' '}<a href={n.link.href}>{n.link.label}</a>.{/if}
      </p>
    {/each}
    {#if syslog}
      <p class="notice syslog" class:syslog-failing={syslog.failing} role="status" data-testid="syslog-status">
        {#if syslog.failing}<Icon icon="mdi:alert-outline" width="14" />{' '}{/if}{syslog.text}{#if syslog.detail}{' '}{syslog.detail}{/if}
        {' '}Change it in <a href={SYSLOG_SETTINGS_LINK.href}>{SYSLOG_SETTINGS_LINK.label}</a>.
      </p>
    {/if}
    {#if autoRefresh && !visible}
      <p class="notice">Auto-refresh is paused while this page is hidden.</p>
    {/if}
  </div>

  {#if empty}
    <div class:stale-data={!!error || behindControls}><EmptyState text={empty} /></div>
  {:else}
    <!-- The box is the log (and takes the focus, so the keys scroll it); the lines in it stay a list. -->
    <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
    <div class="log-box" role="log" aria-live="off" aria-label="Log lines, newest last" tabindex="0" class:stale-data={!!error || behindControls} bind:this={box}>
      <ol class="log-lines">
        {#each data.records as r, i (i)}
          <li class="line lvl-{r.level}"><span class="mark" aria-hidden="true">{#if r.level === 'warn'}<Icon icon="mdi:alert-outline" width="14" />{:else if r.level === 'error'}<Icon icon="mdi:alert-circle-outline" width="14" />{/if}</span><span class="t">{formatTime(r.time, $dateStyle)}</span> <span class="lvl">{r.level.toUpperCase().padEnd(5)}</span> <span class="msg">{r.message}</span>{#if r.attrs.length}{' '}<span class="attrs">{formatAttrs(r.attrs)}</span>{/if}</li>
        {/each}
      </ol>
    </div>
  {/if}
{:else if !error}
  <p class="muted">Loading…</p>
{/if}

<style>
  .controls {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    gap: 0.75rem 1.25rem;
    margin-bottom: 1rem;
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
  }

  .buttons {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem 0.75rem;
  }

  .toggle {
    display: inline-flex;
    align-items: center;
    gap: 0.75rem;
    color: var(--text-primary);
  }
  .toggle label {
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
    cursor: pointer;
  }

  .meta p {
    margin: 0 0 0.35rem;
    font-size: var(--font-small);
  }

  .meta {
    margin-bottom: 0.75rem;
  }

  .since {
    color: var(--text-primary);
  }

  .notice {
    color: var(--text-secondary);
  }

  /* Sending to a syslog server is failing: the log's own warning colour and icon. */
  .syslog-failing {
    color: var(--log-warn-text);
  }
  .syslog-failing :global(svg) {
    vertical-align: -2px;
  }

  .updating {
    margin: 0 0 0.5rem;
    font-size: var(--font-small);
    font-weight: 600;
    color: var(--text-primary);
  }

  .muted {
    color: var(--text-secondary);
  }

  .log-box {
    width: 100%;
    max-height: 70vh;
    overflow: auto;
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    background: var(--bg-secondary);
  }

  .log-lines {
    list-style: none;
    margin: 0;
    padding: 0.5rem 0.75rem;
    font-family: var(--font-mono);
    font-size: var(--font-tiny);
    line-height: 1.45;
  }

  .line {
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    color: var(--text-primary);
  }

  .t {
    color: var(--text-secondary);
  }

  .lvl {
    font-weight: 600;
  }

  .attrs {
    color: var(--text-secondary);
  }

  /* The icon's place: every line keeps it, so the time column lines up; only warnings and errors fill it. */
  .mark {
    display: inline-block;
    width: 14px;
    margin-right: 0.4rem;
    vertical-align: -2px;
  }

  .lvl-error {
    background: color-mix(in srgb, var(--color-error) 8%, transparent);
  }
  .lvl-error .lvl,
  .lvl-error .msg,
  .lvl-error .mark {
    color: var(--log-error-text);
  }

  .lvl-warn {
    background: color-mix(in srgb, var(--color-warning) 8%, transparent);
  }
  .lvl-warn .lvl,
  .lvl-warn .msg,
  .lvl-warn .mark {
    color: var(--log-warn-text);
  }

  .lvl-debug .lvl,
  .lvl-debug .msg {
    color: var(--log-muted-text);
  }
</style>
