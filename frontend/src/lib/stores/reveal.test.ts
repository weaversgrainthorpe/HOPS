import { describe, it, expect, vi } from 'vitest';
import { get } from 'svelte/store';

// A search result's request to show one tile (moved from the removed pop-over store).
describe('reveal request lifetime', () => {
  it('expires after a short TTL with one visible notice', async () => {
    const { requestReveal, revealRequest, REVEAL_TTL_MS } = await import('./reveal');
    const { toast } = await import('./toast');
    vi.useFakeTimers();
    try {
      toast.clear();
      const spy = vi.spyOn(toast, 'error');
      requestReveal({ dashboardId: 'd1', tabId: 't1', folderIds: [], tileId: 'x' });
      vi.advanceTimersByTime(REVEAL_TTL_MS - 1);
      expect(get(revealRequest)).not.toBeNull();
      vi.advanceTimersByTime(1);
      expect(get(revealRequest)).toBeNull();
      vi.advanceTimersByTime(REVEAL_TTL_MS * 2);
      expect(spy).toHaveBeenCalledTimes(1);
      spy.mockRestore();
    } finally {
      vi.useRealTimers();
    }
  });

  it.each([[undefined, 'tile'], ['tile', 'tile'], ['folder', 'folder'], ['tab', 'tab']] as const)('its notice names what was asked for (%s)', async (kind, word) => {
    vi.useFakeTimers();
    const { requestReveal, REVEAL_TTL_MS } = await import('./reveal');
    const { toast } = await import('./toast');
    const said = vi.spyOn(toast, 'error').mockImplementation(() => '');
    try {
      requestReveal({ dashboardId: 'b', tabId: 't', folderIds: [], tileId: 'x', kind });
      vi.advanceTimersByTime(REVEAL_TTL_MS);
      expect(said.mock.calls).toEqual([[`Couldn't show that ${word}: its dashboard didn't open in time.`]]);
    } finally {
      said.mockRestore();
      vi.useRealTimers();
    }
  });

  it('is cleared by navigation elsewhere, kept by navigation to its dashboard, and consumed once', async () => {
    const { requestReveal, revealRequest, revealNavigation, takeReveal } = await import('./reveal');
    requestReveal({ dashboardId: 'd1', tabId: 't1', folderIds: [], tileId: 'x' });
    revealNavigation('d1');
    expect(get(revealRequest)?.dashboardId).toBe('d1');
    expect(takeReveal('d2')).toBeNull();
    expect(takeReveal('d1')?.tileId).toBe('x');
    expect(takeReveal('d1')).toBeNull();

    requestReveal({ dashboardId: 'd1', tabId: 't1', folderIds: [], tileId: 'x' });
    revealNavigation('d2');
    expect(get(revealRequest)).toBeNull();
    requestReveal({ dashboardId: 'd1', tabId: 't1', folderIds: [], tileId: 'x' });
    revealNavigation(null);
    expect(get(revealRequest)).toBeNull();
  });
});
