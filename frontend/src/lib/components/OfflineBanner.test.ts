import { describe, it, expect, beforeEach, vi } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import { tick } from 'svelte';
import { isOffline } from '#lib/stores/network.ts';
import * as configStore from '#lib/stores/config.ts';
import { keptAt, keptFailure, showingKept } from '#lib/stores/config.ts';
import { dateStyle, setHopsTimeZone, formatTimeOrDateTime, UNKNOWN_TIME, noteServerClock, forgetServerClock } from '#lib/utils/dateTime.ts';
import { pageUnsaved } from '#lib/stores/editSession.ts';
import { isAuthenticated } from '#lib/stores/auth.ts';
import * as network from '#lib/stores/network.ts';
import { backendStatus } from '#lib/stores/backendStatus.ts';
import * as api from '#lib/utils/api.ts';
import OfflineBanner from './OfflineBanner.svelte';

/** What HOPS's answer to the dot's check is: the bar and the dot both follow it. */
async function dotSays(answer: 'online' | 'offline' | 'slow' | 'error') {
  const probe = vi.spyOn(api, 'getBackendVersion');
  if (answer === 'online') probe.mockResolvedValue({ version: '3.2.0' });
  else probe.mockRejectedValue(
    answer === 'offline' ? new TypeError('Failed to fetch')
    : answer === 'slow' ? new api.ProbeTimeoutError()
    : new api.HttpStatusError('Server error (500)', 500)
  );
  await backendStatus.check();
  probe.mockRestore();
  await tick();
}

describe('OfflineBanner', () => {
  beforeEach(() => {
    isAuthenticated.set(true); // the admin, who is told why (a visitor: visitorToldNoReason.test.ts)
    isOffline.set(false);
    showingKept.set(false);
    keptFailure.set(null);
    keptAt.set(null);
    pageUnsaved.set(false);
    backendStatus.reset();
  });

  it('a lasting failure over a saved copy gives its reason and a Retry', async () => {
    const retry = vi.spyOn(configStore, 'retryLoadForPage').mockResolvedValue();
    showingKept.set(true);
    render(OfflineBanner);
    expect(screen.queryByRole('button', { name: 'Retry' })).toBeNull();
    keptFailure.set('the database is locked');
    await tick();
    expect(screen.getByRole('status').textContent).toContain("Couldn't update it: the database is locked.");
    await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
    expect(retry).toHaveBeenCalledOnce();
    retry.mockRestore();
  });

  it('no Retry over open edits: they are never re-read underneath', async () => {
    showingKept.set(true);
    keptFailure.set('the database is locked');
    pageUnsaved.set(true);
    render(OfflineBanner);
    expect(screen.getByRole('status').textContent).toContain('the database is locked');
    expect(screen.queryByRole('button', { name: 'Retry' })).toBeNull();
  });

  // A28-2: one check (the dot's) decides what both say; this page's own shorter one gives up after 5 seconds.
  it("a HOPS that takes longer than this page's own check never has \"Can't reach\" over a green dot", async () => {
    render(OfflineBanner);
    isOffline.set(true);
    await dotSays('online');
    expect(screen.queryByRole('status')).toBeNull();
  });

  it('an answer that is an error is not "Can\'t reach": the dot says what it is', async () => {
    render(OfflineBanner);
    isOffline.set(true);
    await dotSays('error');
    expect(screen.queryByRole('status')).toBeNull();
  });

  it('no answer in time: the bar says what the dot says, with Retry', async () => {
    render(OfflineBanner);
    isOffline.set(true);
    await dotSays('slow');
    expect(screen.getByRole('status')).toHaveTextContent('HOPS is slow to answer');
    expect(screen.getByRole('status')).not.toHaveTextContent("Can't reach");
    expect(screen.getByRole('button', { name: 'Retry' })).toBeInTheDocument();
  });

  it("the dot can't reach HOPS: the bar says so at once, before this page's own check has noticed", async () => {
    render(OfflineBanner);
    await dotSays('offline');
    expect(screen.getByRole('status')).toHaveTextContent("Can't reach the HOPS server");
  });

  it('speaks of the tiles below only when the page has dashboards to show', async () => {
    isOffline.set(true);
    await dotSays('offline');
    configStore.config.set(null);
    render(OfflineBanner);
    expect(screen.getByRole('status').textContent).toContain("Can't reach the HOPS server");
    expect(screen.getByRole('status').textContent).not.toContain('tiles below');
    configStore.config.set({ dashboards: [] } as unknown as Parameters<typeof configStore.config.set>[0]);
    await tick();
    // F9: what every tile's dot shows meanwhile ("Not known"), whether HOPS can't be reached or is slow.
    const NOT_KNOWN = "The statuses of the tiles below aren't known until HOPS answers.";
    expect(screen.getByRole('status').textContent).toContain(NOT_KNOWN);
    await dotSays('slow');
    expect(screen.getByRole('status').textContent).toContain('HOPS is slow to answer');
    expect(screen.getByRole('status').textContent).toContain(NOT_KNOWN);
    expect(screen.getByRole('status').textContent).not.toMatch(/last known/i);
    configStore.config.set(null);
  });

  it('shows nothing when online with data from the server', () => {
    render(OfflineBanner);
    expect(screen.queryByRole('status')).toBeNull();
  });

  it('a saved copy is still said when the server is back, until a fresh read lands', async () => {
    isOffline.set(true);
    await dotSays('offline');
    showingKept.set(true);
    render(OfflineBanner);
    expect(screen.getByRole('status').textContent).toContain("Can't reach the HOPS server");
    isOffline.set(false);
    await dotSays('online');
    expect(screen.getByRole('status').textContent).toContain('saved copy');
    showingKept.set(false);
    await tick();
    expect(screen.queryByRole('status')).toBeNull();
  });

  it('a saved copy is said before any probe has noticed', () => {
    showingKept.set(true);
    render(OfflineBanner);
    expect(screen.getByRole('status').textContent).toContain('saved copy');
  });

  // R3: a saved copy says when it was taken, in the HOPS time zone and the Date and time style (tenet 13: the one
  // shared formatter), and keeps its second sentence.
  it('a saved copy with a known time says when it was taken, in the shared formatter\'s words', async () => {
    const at = '2026-12-01T04:20:00.000Z';
    setHopsTimeZone('Asia/Tokyo');
    dateStyle.set('iso');
    keptAt.set(at);
    showingKept.set(true);
    render(OfflineBanner);
    const status = screen.getByRole('status');
    // The HOPS time zone (Tokyo, UTC+9) and the Date and time style (iso), never the browser's own.
    expect(status).toHaveTextContent('This is a saved copy from 2026-12-01 13:20, and may be out of date.');
    expect(status).toHaveTextContent('HOPS will update it when it can.');
    // The style changes the words, as everywhere the shared formatter is used.
    dateStyle.set('named');
    await tick();
    expect(status).toHaveTextContent(`This is a saved copy from ${formatTimeOrDateTime(at)}, and may be out of date.`);
    expect(status).toHaveTextContent('This is a saved copy from 1 Dec 2026, 13:20, and may be out of date.');
    setHopsTimeZone('UTC');
  });

  // The words follow the clock while the banner stays up: a copy from before midnight gives its date once
  // HOPS's day has turned (the shared minute store, one timer for the page).
  it('a saved copy\'s time gains its date when HOPS\'s day turns while it shows', async () => {
    vi.useFakeTimers();
    try {
      setHopsTimeZone('UTC');
      dateStyle.set('iso');
      vi.setSystemTime(new Date('2026-12-01T23:55:00.000Z'));
      noteServerClock(Date.now());
      keptAt.set('2026-12-01T23:50:00.000Z');
      showingKept.set(true);
      render(OfflineBanner);
      const status = screen.getByRole('status');
      expect(status).toHaveTextContent('This is a saved copy from 23:50, and may be out of date.');
      vi.advanceTimersByTime(10 * 60_000); // 00:05 on 2 Dec
      await tick();
      expect(status).toHaveTextContent('This is a saved copy from 2026-12-01 23:50, and may be out of date.');
    } finally {
      forgetServerClock();
      vi.useRealTimers();
    }
  });

  it('a saved copy with no time known says the sentence without one', () => {
    showingKept.set(true);
    render(OfflineBanner);
    const status = screen.getByRole('status');
    expect(status).toHaveTextContent('This is a saved copy, and may be out of date.');
    expect(status.textContent).not.toContain(UNKNOWN_TIME);
  });

  it('offline: Retry looks at once (the banner and the navbar dot together), busy until both answer (review M6)', async () => {
    await dotSays('offline');
    let probeDone!: () => void;
    let checkDone!: () => void;
    const probe = vi.spyOn(network, 'checkConnectionNow').mockImplementation(() => new Promise<void>((r) => (probeDone = r)));
    const check = vi.spyOn(backendStatus, 'check').mockImplementation(() => new Promise<void>((r) => (checkDone = r)) as never);
    isOffline.set(true);
    render(OfflineBanner);
    expect(screen.getByRole('status')).toHaveTextContent("Can't reach the HOPS server");
    await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
    expect(probe).toHaveBeenCalledOnce();
    expect(check).toHaveBeenCalledOnce();
    expect(screen.getByRole('button', { name: 'Retrying…' })).toBeDisabled();
    probeDone();
    await tick();
    expect(screen.getByRole('button', { name: 'Retrying…' })).toBeDisabled();
    checkDone();
    await vi.waitFor(() => expect(screen.getByRole('button', { name: 'Retry' })).not.toBeDisabled());
    probe.mockRestore();
    check.mockRestore();
  });
});
