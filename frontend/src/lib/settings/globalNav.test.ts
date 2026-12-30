import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';

vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}) }));

import { get } from 'svelte/store';
import { globalNav, holdDeepLink, resetGlobalNavForTests } from './globalNav';

// A deep link (/settings/global#status-checks) moves to its group once; the page above it is still
// being drawn (the time zone map, the settings), so it grows and pushes the group down the window.
// holdDeepLink keeps the group at the top while the page settles, until you scroll yourself.
describe('holdDeepLink', () => {
  let resized: (() => void) | null;
  let disconnected: boolean;
  const scrolls = vi.fn();

  beforeEach(() => {
    resetGlobalNavForTests();
    resized = null;
    disconnected = false;
    scrolls.mockClear();
    vi.stubGlobal('ResizeObserver', class {
      constructor(cb: () => void) { resized = cb; }
      observe() {}
      disconnect() { disconnected = true; }
    });
    document.body.innerHTML = '<div id="groups"><section id="status-checks"><h3 data-group-heading tabindex="-1">Status checks</h3></section></div>';
    (document.getElementById('status-checks') as HTMLElement).scrollIntoView = scrolls;
  });
  afterEach(() => vi.unstubAllGlobals());

  it('moves to the group again each time the page above it changes size', () => {
    const stop = holdDeepLink('status-checks', document.getElementById('groups')!);
    expect(resized).not.toBeNull();
    resized!();
    resized!();
    expect(scrolls).toHaveBeenCalledTimes(2);
    expect(scrolls).toHaveBeenLastCalledWith({ behavior: 'auto', block: 'start' });
    expect(get(globalNav).active).toBe('status-checks');
    stop();
    expect(disconnected).toBe(true);
  });

  it('lets go as soon as you scroll yourself (a wheel, a touch, a key or a press)', () => {
    for (const ev of ['wheel', 'touchmove', 'keydown', 'pointerdown']) {
      scrolls.mockClear();
      disconnected = false;
      holdDeepLink('status-checks', document.getElementById('groups')!);
      window.dispatchEvent(new Event(ev));
      expect(disconnected, ev).toBe(true);
      resized!();
      expect(scrolls, ev).not.toHaveBeenCalled();
    }
  });

  it("lets go at a scroll it didn't make (a scrollbar drag), and keeps holding through its own", () => {
    let y = 0;
    Object.defineProperty(window, 'scrollY', { configurable: true, get: () => y });
    scrolls.mockImplementation(() => { y = 500; });
    disconnected = false;
    holdDeepLink('status-checks', document.getElementById('groups')!);
    resized!(); // the page grew: the hold moves back to the group (y = 500)
    window.dispatchEvent(new Event('scroll')); // its own scroll: still holding
    expect(disconnected).toBe(false);
    y = 820; // the scrollbar dragged
    window.dispatchEvent(new Event('scroll'));
    expect(disconnected).toBe(true);
    scrolls.mockClear();
    resized!();
    expect(scrolls).not.toHaveBeenCalled();
    scrolls.mockImplementation(() => {});
    Object.defineProperty(window, 'scrollY', { configurable: true, get: () => 0 });
  });

  it('does nothing for a group that is not on the page', () => {
    const stop = holdDeepLink('nowhere', document.getElementById('groups')!);
    resized?.();
    expect(scrolls).not.toHaveBeenCalled();
    stop();
  });
});
