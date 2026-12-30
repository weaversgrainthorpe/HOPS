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
import OfflineBanner from './OfflineBanner.svelte';

describe('OfflineBanner', () => {
  beforeEach(() => {
    isAuthenticated.set(true); // the admin, who is told why (a visitor: visitorToldNoReason.test.ts)
    isOffline.set(false);
    showingKept.set(false);
    keptFailure.set(null);
    keptAt.set(null);
    pageUnsaved.set(false);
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

  it('speaks of the tiles below only when the page has dashboards to show', async () => {
    isOffline.set(true);
    configStore.config.set(null);
    render(OfflineBanner);
    expect(screen.getByRole('status').textContent).toContain("Can't reach the HOPS server");
    expect(screen.getByRole('status').textContent).not.toContain('Tiles below');
    configStore.config.set({ dashboards: [] } as unknown as Parameters<typeof configStore.config.set>[0]);
    await tick();
    expect(screen.getByRole('status').textContent).toContain('Tiles below show their last known status.');
    configStore.config.set(null);
  });

  it('shows nothing when online with data from the server', () => {
    render(OfflineBanner);
    expect(screen.queryByRole('status')).toBeNull();
  });

  it('a saved copy is still said when the server is back, until a fresh read lands', async () => {
    isOffline.set(true);
    showingKept.set(true);
    render(OfflineBanner);
    expect(screen.getByRole('status').textContent).toContain("Can't reach the HOPS server");
    isOffline.set(false);
    await tick();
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
