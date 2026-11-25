import { writable, readable, get } from 'svelte/store';
import { STATUS_BATCH_MAX, getStatus as apiGetStatus, getStatuses as apiGetStatuses } from '$lib/utils/api';
import { logError, errorReason } from '$lib/utils/errors';
import { formatTimeOrDateTime, hopsNow } from '$lib/utils/dateTime';

export interface StatusInfo {
  status: 'up' | 'down' | 'error' | 'unknown' | 'loading' | 'disabled';
  responseTime?: number;
  lastChecked?: string;
  /** Minutes between server-side probes, when the server reports it. */
  intervalMinutes?: number;
  /** Why the check failed (or what an accepted answer was), when the server says. */
  detail?: string;
  /** Set when the last status fetch failed: the values above are old data. */
  fetchError?: string;
  /** The level whose setting decided on/off: global | dashboard | tab | folder | tile | invalid. */
  source?: string;
  /** That level's id ("" for global). */
  sourceId?: string;
}

/**
 * Shared wall clock, ticking every 30s while anything subscribes, so
 * staleness is re-evaluated even when polling has stopped or failed. It is
 * HOPS's clock (hopsNow), since it is compared with the times HOPS sends
 * (tenet 13: never this browser's clock against HOPS's).
 */
export const NOW_TICK_MS = 30_000;
export const now = readable(hopsNow(), (set) => {
  set(hopsNow());
  const id = setInterval(() => set(hopsNow()), NOW_TICK_MS);
  return () => clearInterval(id);
});

/** Server-side default probe interval, used when the response has none. */
export const DEFAULT_INTERVAL_MINUTES = 5;

/**
 * The longest a failing (down / error) tile waits between server checks, in minutes: the checker's
 * back-off is capped at MaxBackoff (1 hour) or the tile's own interval, whichever is longer.
 */
export const MAX_BACKOFF_MINUTES = 60;

/**
 * A server time as a moment (ms), or NaN. HOPS sends "…Z"; a zone-less form ("2026-11-25 04:20:57",
 * what SQLite writes, from an older HOPS) is UTC, never this browser's local time (Task 162, I5).
 */
export function parseServerTime(s: string | undefined): number {
  if (!s) return NaN;
  const zoneless = /^(\d{4}-\d{2}-\d{2})[ T](\d{2}:\d{2}:\d{2}(?:\.\d+)?)$/.exec(s.trim());
  return Date.parse(zoneless ? `${zoneless[1]}T${zoneless[2]}Z` : s);
}

/**
 * True when a status must NOT be rendered as fresh (Task 162, H1/L7): the last fetch failed; an "up"
 * row's lastChecked is older than 2x its probe interval; a "down" / "error" row's is older than 2x the
 * longest back-off (max(interval, 1 hour)), so a red dot can't stand for hours after checks stopped
 * being saved; or the server's lastChecked can't be read at all (never treated as fresh).
 */
export function isStatusStale(info: StatusInfo, now: number = hopsNow()): boolean {
  if (info.fetchError) return true;
  if (!info.lastChecked) return false;
  if (info.status !== 'up' && info.status !== 'down' && info.status !== 'error') return false;
  const checked = parseServerTime(info.lastChecked);
  if (Number.isNaN(checked)) return true;
  const interval = info.intervalMinutes ?? DEFAULT_INTERVAL_MINUTES;
  const allowed = info.status === 'up' ? interval : Math.max(interval, MAX_BACKOFF_MINUTES);
  return now - checked > 2 * allowed * 60_000;
}

/** Human-readable reason a status is stale, for tooltips. */
export function staleReason(info: StatusInfo): string {
  if (info.fetchError) return `Status unavailable (${info.fetchError}) \u2014 showing the last known value.`;
  const checked = parseServerTime(info.lastChecked);
  if (Number.isNaN(checked)) {
    return "Status is out of date: HOPS couldn't read when it last checked this tile.";
  }
  const since = formatTimeOrDateTime(checked);
  const after = info.status === 'down' || info.status === 'error' ? ' It may have recovered.' : '';
  return `Status is out of date: HOPS hasn't checked this tile since ${since}.${after}`;
}

// Store for all entry statuses
const statusStore = writable<Map<string, StatusInfo>>(new Map());

// Polling interval in ms (30 seconds)
const POLL_INTERVAL = 30000;
let pollInterval: ReturnType<typeof setInterval> | null = null;
/**
 * The tiles being shown, with how many components show each (Task 34 fix round 1): the same tile can be
 * drawn twice (its full tile and a closed folder's preview, or a copy of the page mid-transition), and one
 * of them going must not stop polling for the other.
 */
const subscribers = new Map<string, number>();

/** A server answer as the tiles read it. */
function toInfo(data: Record<string, any>): StatusInfo {
  return {
    status: data.status || 'unknown',
    responseTime: data.responseTime,
    lastChecked: data.lastChecked,
    // The tile's resolved probe interval from the server; anything that
    // isn't a positive number falls back to the default in isStatusStale.
    intervalMinutes:
      typeof data.intervalMinutes === 'number' && data.intervalMinutes > 0 ? data.intervalMinutes : undefined,
    ...(typeof data.detail === 'string' && data.detail !== '' ? { detail: data.detail } : {}),
    ...(typeof data.source === 'string' ? { source: data.source } : {}),
    ...(typeof data.sourceId === 'string' ? { sourceId: data.sourceId } : {})
  };
}

/** The previous value marked as old data (never last status posing as current). */
function failed(previous: StatusInfo | undefined, message: string): StatusInfo {
  const base: StatusInfo = previous && previous.status !== 'loading' ? previous : { status: 'unknown' };
  return { ...base, fetchError: message };
}

/**
 * Fetch one entry's status. A failed fetch is NEVER hidden: it returns the
 * previous value (if any) marked with `fetchError`, so tiles can show a
 * degraded "unavailable/stale" state instead of last status posing as current.
 */
export async function fetchStatus(entryId: string, previous?: StatusInfo): Promise<StatusInfo> {
  try {
    return toInfo(await apiGetStatus(entryId));
  } catch (error) {
    logError('Status fetch', error);
    return failed(previous, errorReason(error));
  }
}

/**
 * The most bytes one batch read's query may take (fix round 2, I-B): a proxy in front of HOPS refuses a
 * long request line (nginx's default buffer is 8 KB), so a request stays well under that — about 80 tile
 * ids of today's length.
 */
export const STATUS_QUERY_BUDGET = 4000;

/** `ids` split into batch reads: at most STATUS_BATCH_MAX each, and each query within STATUS_QUERY_BUDGET. */
export function statusChunks(ids: string[]): string[][] {
  const chunks: string[][] = [];
  let cur: string[] = [];
  let bytes = 0;
  for (const id of ids) {
    const part = `id=${encodeURIComponent(id)}`.length + 1; // and its '&'
    if (cur.length > 0 && (cur.length >= STATUS_BATCH_MAX || bytes + part > STATUS_QUERY_BUDGET)) {
      chunks.push(cur);
      cur = [];
      bytes = 0;
    }
    cur.push(id);
    bytes += part;
  }
  if (cur.length) chunks.push(cur);
  return chunks;
}

/**
 * Fetch many entries' status, in batch reads (statusChunks) (one config read on the server each). A failed
 * request marks each of its tiles' previous value with `fetchError`; a tile the answer leaves out is
 * marked too (never quietly kept as it was).
 */
export async function fetchStatuses(ids: string[]): Promise<Map<string, StatusInfo>> {
  const out = new Map<string, StatusInfo>();
  await Promise.all(statusChunks(ids).map(async (chunk) => {
    try {
      const got = await apiGetStatuses(chunk);
      for (const id of chunk) {
        const data = got[id];
        out.set(id, data && typeof data === 'object' ? toInfo(data) : failed(getStatus(id), 'the server gave no answer for this tile'));
      }
    } catch (error) {
      logError('Status fetch', error);
      const message = errorReason(error);
      for (const id of chunk) out.set(id, failed(getStatus(id), message));
    }
  }));
  return out;
}

/**
 * Each read is numbered when it is sent; a tile keeps the answer of the newest read that has come back,
 * so an older read that is slower never overwrites a newer one (fix round 2, M-D).
 */
let readSeq = 0;
const appliedSeq = new Map<string, number>();
async function readAndStore(ids: string[]): Promise<void> {
  const seq = ++readSeq;
  const results = await fetchStatuses(ids);
  const fresh = [...results].filter(([id]) => (appliedSeq.get(id) ?? 0) < seq);
  if (fresh.length === 0) return;
  for (const [id] of fresh) appliedSeq.set(id, seq);
  statusStore.update((s) => {
    const next = new Map(s);
    for (const [id, info] of fresh) next.set(id, info);
    return next;
  });
}

/** Tiles newly shown in this turn: read together in one request, not one each. */
const pending = new Set<string>();
let flushQueued = false;
function readSoon(id: string) {
  pending.add(id);
  if (flushQueued) return;
  flushQueued = true;
  queueMicrotask(() => {
    flushQueued = false;
    const ids = [...pending].filter((x) => subscribers.has(x));
    pending.clear();
    if (ids.length) void readAndStore(ids);
  });
}

export function subscribeToStatus(entryId: string) {
  subscribers.set(entryId, (subscribers.get(entryId) ?? 0) + 1);

  // Set initial loading state
  statusStore.update(store => {
    const newStore = new Map(store);
    if (!newStore.has(entryId)) {
      newStore.set(entryId, { status: 'loading' });
    }
    return newStore;
  });

  // Read now (with every other tile shown in the same turn)
  readSoon(entryId);

  if (!pollInterval) pollInterval = setInterval(pollAllStatuses, POLL_INTERVAL);

  let done = false;
  return {
    unsubscribe: () => {
      if (done) return;
      done = true;
      const n = (subscribers.get(entryId) ?? 1) - 1;
      if (n > 0) subscribers.set(entryId, n);
      else subscribers.delete(entryId);
      // Only stop polling when nothing is shown at all
      if (subscribers.size === 0 && pollInterval) {
        clearInterval(pollInterval);
        pollInterval = null;
      }
    }
  };
}

/** How many components show `entryId` now (tests). */
export function statusSubscribersForTests(entryId: string): number {
  return subscribers.get(entryId) ?? 0;
}

/** Re-read every subscribed tile's status now (after a save changed the levels). */
export function refreshAllStatuses(): Promise<void> {
  if (subscribers.size === 0) return Promise.resolve();
  return pollAllStatuses();
}

async function pollAllStatuses() {
  await readAndStore([...subscribers.keys()]);
}

export function getStatus(entryId: string): StatusInfo | undefined {
  return get(statusStore).get(entryId);
}

export { statusStore };
