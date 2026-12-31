import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { createDashboard, outcomeUnknown, reorderDashboards, saveDashboard } from './api';
import { HOPS_UNREACHABLE, notSaved, writeFailed } from './errors';
import type { TreeDashboard } from '#lib/types/layout.ts';

// HOPS said yes to a save, but its answer was cut off or can't be read: it may be saved, so it is never called "not
// saved". A HOPS that never answered stays "couldn't be reached", and a refusal stays a refusal.
const MAYBE = "HOPS may have saved your changes, but this page couldn't read its answer, so it can't tell. Reload the page to check.";
const caught = (p: Promise<unknown>) => p.then(() => { throw new Error('it worked'); }, (e: unknown) => e as Error);
const home = { id: 'd', name: 'Home', path: '/home', position: 0, adminOnly: false, revision: 3, tabs: [] } as unknown as TreeDashboard;
const cutOff = () =>
  new Response(new ReadableStream({ start(c) { c.enqueue(new TextEncoder().encode('{"revision":')); c.error(new TypeError('network error')); } }), { status: 200 });

beforeEach(() => vi.spyOn(console, 'warn').mockImplementation(() => {}));
afterEach(() => { vi.unstubAllGlobals(); vi.restoreAllMocks(); });

describe('a good answer to a save that this page could not read', () => {
  it.each([
    ['cut off part way', cutOff],
    ['not one of HOPS\'s', () => new Response('<html>hello</html>', { status: 200 })],
    ['without the saved version', () => new Response('{"status":"ok"}', { status: 200 })]
  ])('%s: HOPS may have saved it, and what to do', async (_how, answer) => {
    vi.stubGlobal('fetch', vi.fn(async () => answer()));
    const e = await caught(saveDashboard('d', home, 3));
    expect(e.message).toBe(MAYBE);
    expect(outcomeUnknown(e)).toBe(true);
    expect(notSaved(e.message)).toBe(MAYBE);
    expect(writeFailed('Not deleted', e.message)).toBe(MAYBE);
  });

  it('a new dashboard and the dashboards\' order say the same of themselves', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => cutOff()));
    expect((await caught(createDashboard('N', '/n'))).message).toBe("HOPS may have made the dashboard, but this page couldn't read its answer, so it can't tell. Reload the page to check.");
    expect((await caught(reorderDashboards(['d']))).message).toBe(MAYBE);
    // A reverse proxy's own page instead of HOPS's answer: the order was said as saved.
    vi.stubGlobal('fetch', vi.fn(async () => new Response('<html>hello</html>', { status: 200 })));
    expect((await caught(reorderDashboards(['d']))).message).toBe(MAYBE);
  });

  it("no answer at all is still can't be reached; a refusal is still not saved", async () => {
    vi.stubGlobal('fetch', vi.fn(async () => { throw new TypeError('Failed to fetch'); }));
    expect((await caught(saveDashboard('d', home, 3))).message).toBe(HOPS_UNREACHABLE);
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ error: 'The disk is full.' }), { status: 500 })));
    const full = await caught(saveDashboard('d', home, 3));
    expect(notSaved(full.message)).toBe('Not saved: The disk is full.');
    expect(writeFailed('Not deleted', full.message)).toBe('Not deleted: The disk is full.');
  });
});
