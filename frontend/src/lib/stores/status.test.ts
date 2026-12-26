import { describe, it, expect, vi, beforeEach } from 'vitest';

vi.mock('$lib/utils/api', () => {
  const getStatus = vi.fn();
  // The batch read answers with what the single read's mock gives, so these tests drive both.
  const getStatuses = vi.fn(async (ids: string[]) => Object.fromEntries(await Promise.all(ids.map(async (id) => [id, await getStatus(id)]))));
  return { getStatus, getStatuses, STATUS_BATCH_MAX: 200 };
});
vi.mock('$lib/utils/errors', async (orig) => ({ ...(await orig<typeof import('$lib/utils/errors')>()), logError: vi.fn() }));

import { getStatus as apiGetStatus } from '$lib/utils/api';
import { fetchStatuses, statusStore, isStatusStale, staleReason, parseServerTime, type StatusInfo } from './status';

beforeEach(() => vi.clearAllMocks());

// One tile's read, as the batch read gives it; `previous` is what the tile showed before.
async function fetchOne(id: string, previous?: StatusInfo): Promise<StatusInfo> {
  statusStore.set(new Map(previous ? [[id, previous]] : []));
  try {
    return (await fetchStatuses([id])).get(id)!;
  } finally {
    statusStore.set(new Map());
  }
}

describe('reading a tile\'s status (fetchStatuses)', () => {
  it('returns fresh data on success', async () => {
    vi.mocked(apiGetStatus).mockResolvedValue({ status: 'up', responseTime: 5, lastChecked: 'x' });
    const r = await fetchOne('e1');
    expect(r.status).toBe('up');
    expect(r.fetchError).toBeUndefined();
  });

  it('marks the previous value with fetchError when the fetch fails (503)', async () => {
    vi.mocked(apiGetStatus).mockRejectedValue(new Error('Config unavailable'));
    const r = await fetchOne('e1', { status: 'up', lastChecked: 'old' });
    expect(r.status).toBe('up');
    expect(r.fetchError).toBe('Config unavailable');
    expect(isStatusStale(r)).toBe(true);
  });

  it('keeps the server-reported check interval so a 60-minute dashboard is not falsely stale', async () => {
    vi.mocked(apiGetStatus).mockResolvedValue({ status: 'up', lastChecked: '2026-10-19T11:00:00Z', intervalMinutes: 60 });
    const r = await fetchOne('e1');
    expect(r.intervalMinutes).toBe(60);
    // 40 minutes old: stale against the 5-minute default, fresh against 60.
    expect(isStatusStale(r, Date.parse('2026-10-19T11:40:00Z'))).toBe(false);
    expect(isStatusStale(r, Date.parse('2026-10-19T13:01:00Z'))).toBe(true);
  });

  it('ignores a missing or nonsensical interval and falls back to the default', async () => {
    for (const bad of [undefined, 0, -3, 'x']) {
      vi.mocked(apiGetStatus).mockResolvedValue({ status: 'up', lastChecked: 'x', intervalMinutes: bad });
      expect((await fetchOne('e1')).intervalMinutes).toBeUndefined();
    }
  });

  it('a failed first fetch yields unknown + fetchError, not loading', async () => {
    vi.mocked(apiGetStatus).mockRejectedValue(new Error('nope'));
    const r = await fetchOne('e1', { status: 'loading' });
    expect(r).toEqual({ status: 'unknown', fetchError: 'nope' });
  });
});

describe('isStatusStale', () => {
  const now = Date.parse('2026-10-19T12:00:00Z');
  it('fresh up row is not stale', () => {
    expect(isStatusStale({ status: 'up', lastChecked: '2026-10-19T11:58:00Z' }, now)).toBe(false);
  });
  it('up row older than 2x interval is stale', () => {
    expect(isStatusStale({ status: 'up', lastChecked: '2026-10-19T11:40:00Z' }, now)).toBe(true);
  });
  it('honours a reported interval', () => {
    const info = { status: 'up' as const, lastChecked: '2026-10-19T11:40:00Z', intervalMinutes: 30 };
    expect(isStatusStale(info, now)).toBe(false);
  });
  it('a down row within the longest back-off (2 x 1 hour) is not stale', () => {
    expect(isStatusStale({ status: 'down', lastChecked: '2026-10-19T10:30:00Z' }, now)).toBe(false);
  });
  it('Task 162 H1: a down or error row older than 2 x max(interval, 1 hour) is stale', () => {
    expect(isStatusStale({ status: 'down', lastChecked: '2026-10-19T08:00:00Z' }, now)).toBe(true);
    expect(isStatusStale({ status: 'error', lastChecked: '2026-10-19T08:00:00Z' }, now)).toBe(true);
    // A 3-hour interval: 4 hours old is still within 2 x 3 hours.
    expect(isStatusStale({ status: 'down', lastChecked: '2026-10-19T08:00:00Z', intervalMinutes: 180 }, now)).toBe(false);
  });
  it('Task 162 H1: the tooltip says when HOPS last checked and that a down tile may have recovered', () => {
    const r = staleReason({ status: 'down', lastChecked: '2026-10-19T08:00:00Z' }, true);
    expect(r).toMatch(/^Status is out of date: HOPS hasn't checked this tile since .+\. It may have recovered\.$/);
    expect(staleReason({ status: 'up', lastChecked: '2026-10-19T08:00:00Z' }, true)).not.toContain('recovered');
  });
  it('Task 162 L7: an unreadable lastChecked is stale, never fresh, and says so', () => {
    for (const status of ['up', 'down', 'error'] as const) {
      expect(isStatusStale({ status, lastChecked: 'not a time' }, now)).toBe(true);
    }
    expect(staleReason({ status: 'up', lastChecked: 'not a time' }, true)).toBe(
      "Status is out of date: HOPS couldn't read when it last checked this tile."
    );
  });
  it('explains why in the tooltip text', () => {
    expect(staleReason({ status: 'up', fetchError: 'Config unavailable' }, true)).toContain('Config unavailable');
  });
});

describe('Task 162 I5: times read the same in every timezone', () => {
  it('in Australia/Sydney, a down row checked 30 minutes ago is not stale, in the "Z" form or SQLite\'s zone-less UTC form', () => {
    const prev = process.env.TZ;
    process.env.TZ = 'Australia/Sydney';
    try {
      expect(new Date(Date.UTC(2026, 10, 25, 12)).getTimezoneOffset()).not.toBe(0); // the zone really changed
      const now = Date.parse('2026-11-25T12:00:00Z');
      expect(isStatusStale({ status: 'down', lastChecked: '2026-11-25T11:30:00Z' }, now)).toBe(false);
      expect(isStatusStale({ status: 'down', lastChecked: '2026-11-25 11:30:00' }, now)).toBe(false);
      expect(parseServerTime('2026-11-25 11:30:00')).toBe(Date.parse('2026-11-25T11:30:00Z'));
      // And an old one still goes out of date.
      expect(isStatusStale({ status: 'down', lastChecked: '2026-11-25 08:00:00' }, now)).toBe(true);
    } finally {
      if (prev === undefined) delete process.env.TZ;
      else process.env.TZ = prev;
    }
  });
});

describe('now tick store', () => {
  it('ticks every 30s while subscribed and stops after unsubscribe', async () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date('2026-10-19T12:00:00Z'));
    const { now, NOW_TICK_MS } = await import('./status');
    const seen: number[] = [];
    const unsub = now.subscribe((v) => seen.push(v));
    const first = seen.length;
    vi.advanceTimersByTime(NOW_TICK_MS * 2);
    expect(seen.length).toBe(first + 2);
    expect(seen[seen.length - 1]).toBeGreaterThan(seen[first - 1]);
    unsub();
    vi.advanceTimersByTime(NOW_TICK_MS * 2);
    expect(seen.length).toBe(first + 2);
    vi.useRealTimers();
  });

  it('an up row flips to stale once the clock passes 2x interval', () => {
    const info = { status: 'up' as const, lastChecked: '2026-10-19T12:00:00Z' };
    const t0 = Date.parse('2026-10-19T12:00:00Z');
    expect(isStatusStale(info, t0 + 60_000)).toBe(false);
    expect(isStatusStale(info, t0 + 11 * 60_000)).toBe(true);
  });
});

describe('refreshAllStatuses (no 30 s badge lag after a save)', () => {
  it('re-reads every subscribed tile now, so a changed level shows at once', async () => {
    const { subscribeToStatus, refreshAllStatuses, getStatus } = await import('./status');
    vi.mocked(apiGetStatus).mockResolvedValue({ status: 'disabled', source: 'dashboard', sourceId: 'd' });
    const sub = subscribeToStatus('t-refresh');
    await new Promise((r) => setTimeout(r, 0));
    expect(getStatus('t-refresh')?.status).toBe('disabled');
    vi.mocked(apiGetStatus).mockResolvedValue({ status: 'up', source: 'tab', sourceId: 't' });
    await refreshAllStatuses();
    expect(getStatus('t-refresh')).toMatchObject({ status: 'up', source: 'tab', sourceId: 't' });
    sub.unsubscribe();
  });

  it('nothing subscribed: no request', async () => {
    const { refreshAllStatuses } = await import('./status');
    vi.mocked(apiGetStatus).mockClear();
    await refreshAllStatuses();
    expect(apiGetStatus).not.toHaveBeenCalled();
  });
});

describe('Task 34 fix round 1: one read for many tiles; a tile shown twice keeps polling', () => {
  it('tiles shown in the same turn are read in ONE batch request', async () => {
    const api = await import('$lib/utils/api');
    const { subscribeToStatus, getStatus } = await import('./status');
    vi.mocked(apiGetStatus).mockResolvedValue({ status: 'up' });
    vi.mocked(api.getStatuses).mockClear();
    const subs = ['b1', 'b2', 'b3'].map((id) => subscribeToStatus(id));
    await new Promise((r) => setTimeout(r, 0));
    expect(api.getStatuses).toHaveBeenCalledTimes(1);
    expect(vi.mocked(api.getStatuses).mock.calls[0][0]).toEqual(['b1', 'b2', 'b3']);
    expect(getStatus('b2')?.status).toBe('up');
    subs.forEach((s) => s.unsubscribe());
  });
  it('a failed batch marks every tile in it as old data, never as current', async () => {
    const api = await import('$lib/utils/api');
    const { fetchStatuses } = await import('./status');
    vi.mocked(api.getStatuses).mockRejectedValueOnce(new Error('offline'));
    const r = await fetchStatuses(['x1', 'x2']);
    expect(r.get('x1')?.fetchError).toBe('offline');
    expect(r.get('x2')?.fetchError).toBe('offline');
    // A tile the answer leaves out is marked too.
    vi.mocked(api.getStatuses).mockResolvedValueOnce({ x1: { status: 'up' } });
    const r2 = await fetchStatuses(['x1', 'x2']);
    expect(r2.get('x1')?.status).toBe('up');
    expect(r2.get('x2')?.fetchError).toMatch(/no answer/);
  });
  it('a refused batch (too many checks) shows the server\'s words on each dot, marked as old data', async () => {
    const api = await import('$lib/utils/api');
    const { fetchStatuses } = await import('./status');
    const words = "Too many status checks from here in the last minute, so the status dots aren't up to date. They update again within a minute.";
    vi.mocked(api.getStatuses).mockRejectedValueOnce(new Error(words));
    const r = await fetchStatuses(['y1']);
    const info = r.get('y1')!;
    expect(isStatusStale(info)).toBe(true);
    expect(staleReason(info, true)).toContain(words);
  });
  it('the same tile shown twice: one going away leaves it polled for the other', async () => {
    const { subscribeToStatus, statusSubscribersForTests } = await import('./status');
    const a = subscribeToStatus('dup');
    const b = subscribeToStatus('dup');
    a.unsubscribe();
    a.unsubscribe(); // twice: counted once
    expect(statusSubscribersForTests('dup')).toBe(1);
    b.unsubscribe();
    expect(statusSubscribersForTests('dup')).toBe(0);
  });
});

describe('fix round 2 (I-B): a batch read stays short enough for a proxy', () => {
  it('200 tile ids of the real length are split into requests each well under 8 KB', async () => {
    const { statusChunks, STATUS_QUERY_BUDGET } = await import('./status');
    // Real ids are tile-<uuid> (41 characters).
    const ids = Array.from({ length: 200 }, (_, i) => `tile-${String(i).padStart(8, '0')}-1234-4abc-8def-0123456789ab`);
    expect(ids[0]).toHaveLength(41);
    const chunks = statusChunks(ids);
    expect(chunks.flat()).toEqual(ids);
    expect(chunks.length).toBeGreaterThan(2);
    for (const c of chunks) {
      const q = c.map((id) => `id=${encodeURIComponent(id)}`).join('&');
      expect(q.length).toBeLessThanOrEqual(STATUS_QUERY_BUDGET);
      expect(`GET /api/status?${q} HTTP/1.1`.length).toBeLessThan(8192);
    }
  });
  it('very long ids: one a request at worst, never dropped', async () => {
    const { statusChunks } = await import('./status');
    const ids = ['x'.repeat(5000), 'short'];
    expect(statusChunks(ids)).toEqual([[ids[0]], ['short']]);
  });
});

describe('fix round 2 (M-D): a slower, older read never overwrites a newer one', () => {
  it('the newest read sent wins, whatever order they come back in', async () => {
    const api = await import('$lib/utils/api');
    const { subscribeToStatus, refreshAllStatuses, getStatus } = await import('./status');
    let releaseOld: (v: Record<string, any>) => void = () => {};
    vi.mocked(api.getStatuses)
      .mockImplementationOnce(() => new Promise((r) => { releaseOld = r; })) // the first read: slow
      .mockImplementationOnce(async () => ({ race: { status: 'down' } })); // the refresh: answers first
    const sub = subscribeToStatus('race');
    await Promise.resolve(); // the first read is sent
    await refreshAllStatuses();
    expect(getStatus('race')?.status).toBe('down');
    releaseOld({ race: { status: 'up' } });
    await new Promise((r) => setTimeout(r, 0));
    expect(getStatus('race')?.status).toBe('down');
    sub.unsubscribe();
  });
});
