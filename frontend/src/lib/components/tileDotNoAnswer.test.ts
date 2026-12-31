// R28-2 (the owner's first rule: can't reach, slow and failed are 3 different things): a tile's dot says what the top
// bar's dot and banner say. A link tile's dot and a remote script tile's use the same words (A29-11).
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render } from '@testing-library/svelte';
import { tick } from 'svelte';
import { writable } from 'svelte/store';

const { getStatuses } = vi.hoisted(() => ({ getStatuses: vi.fn() }));
vi.mock('#lib/utils/api.ts', async () => ({ ...(await vi.importActual<object>('#lib/utils/api.ts')), getStatuses }));
const dots = vi.hoisted(() => ({ store: null as unknown as ReturnType<typeof writable<Record<string, unknown>>> }));
vi.mock('#lib/helper/computerDots.ts', async () => {
  const actual = await vi.importActual<object>('#lib/helper/computerDots.ts');
  const { writable: w } = await import('svelte/store');
  dots.store = w({});
  return { ...actual, computerDots: () => ({ dots: dots.store, watch: () => () => {}, refreshAll: async () => {} }) };
});

import * as api from '#lib/utils/api.ts';
import StatusIndicator from './StatusIndicator.svelte';
import ScriptComputerDot from './ScriptComputerDot.svelte';
import { backendStatus } from '#lib/stores/backendStatus.ts';
import { isOffline } from '#lib/stores/network.ts';
import { isAuthenticated } from '#lib/stores/auth.ts';
import { statusStore } from '#lib/stores/status.ts';

/** The top bar's check of HOPS, as OfflineBanner.test.ts drives it; `isOffline` is this page's own, shorter one. */
async function hops(answer: 'online' | 'offline' | 'slow' | 'error', pageGaveUp = answer !== 'online') {
  isOffline.set(pageGaveUp);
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

beforeEach(async () => {
  backendStatus.reset();
  isAuthenticated.set(true);
  getStatuses.mockReset().mockResolvedValue({ t1: { status: 'up' } });
  dots.store.set({ d1: { tiles: { t1: { state: 'online', computer: 'h1', computerName: 'media-pc' } } } });
});
afterEach(() => { backendStatus.reset(); isOffline.set(false); statusStore.set(new Map()); });

const linkDot = async () => {
  const { container } = render(StatusIndicator, { entryId: 't1' });
  await vi.waitFor(() => expect(container.querySelector('[role="img"]')?.getAttribute('title')).toBe('Online'));
  return container;
};
const scriptDot = async () => {
  const { container } = render(ScriptComputerDot, { tile: { id: 't1', script: { signedInOnly: false, computer: 'h1' } }, dashboardId: 'd1' });
  await tick();
  return container;
};
const DOTS = [
  ['a link tile', linkDot, "so this tile's status isn't known.", ', '],
  ['a remote script tile', scriptDot, "so whether this tile's computer is connected isn't known.", ', ']
] as const;

describe.each(DOTS)("the dot of %s", (_kind, mount, rest, join) => {
  const img = (c: HTMLElement) => c.querySelector('[role="img"]')!;

  it("HOPS can't be reached", async () => {
    const c = await mount();
    await hops('offline');
    expect(img(c).getAttribute('aria-label')).toBe("Not known: the HOPS server can't be reached");
    expect(img(c).getAttribute('title')).toBe(`We can't reach the HOPS server right now${join}${rest}`);
  });
  it('HOPS is slow to answer: said as that, never as "can\'t reach"', async () => {
    const c = await mount();
    const before = img(c).getAttribute('aria-label');
    await hops('slow');
    expect(img(c).getAttribute('aria-label')).toBe('Not known: HOPS is slow to answer');
    expect(img(c).getAttribute('title')).toBe(`HOPS is slow to answer right now${join}${rest}`);
    await hops('online');
    expect(img(c).getAttribute('aria-label')).toBe(before); // back to its own words, with nothing asked again
  });
  it.each([['answers with an error', 'error'], ["answers, later than this page's own check waits", 'online']] as const)(
    'HOPS %s: the dot keeps its own words', async (_what, answer) => {
      const c = await mount();
      const before = [img(c).getAttribute('aria-label'), img(c).getAttribute('title')];
      expect(before[0]).toBeTruthy();
      await hops(answer, true);
      expect([img(c).getAttribute('aria-label'), img(c).getAttribute('title')]).toEqual(before);
    }
  );
});
